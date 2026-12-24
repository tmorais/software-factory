package api

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/workorder"
)

const (
	testID     = "wo-2026-000123"
	submitPath = "/v1/workorders"
	decidePath = "/v1/workorders/" + testID + "/decision"
)

var testOwner, testReviewer = strings.Repeat("a", 64), strings.Repeat("b", 64)

func testDigest(token string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(token))) }

type auditLog struct {
	events []playbook.AuditEvent
	err    error
}

func (a *auditLog) Emit(_ context.Context, e playbook.AuditEvent) error {
	if a.err == nil {
		a.events = append(a.events, e)
	}
	return a.err
}

// send makes one request with the given Authorization header values.
func send(h http.Handler, path, body string, authorization ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", path, strings.NewReader(body))
	for _, v := range authorization {
		req.Header.Add("Authorization", v)
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func authServer() (*Server, *fakeRunner, *workorder.MemoryStore, *auditLog) {
	s, fr, st := newServer()
	audit := &auditLog{}
	s.Decisions = DecisionAuth{OwnerSHA256: testDigest(testOwner), ReviewerSHA256: testDigest(testReviewer)}
	s.DecisionAudit = audit
	return s, fr, st, audit
}

func waiting(t *testing.T, st *workorder.MemoryStore, class workorder.WorkClass, level workorder.AutonomyLevel) {
	t.Helper()
	wo := workorder.WorkOrder{ID: testID, Target: workorder.Target{Repo: "acme/service"}, WorkClass: class, AutonomyLevel: level}
	_, err := st.Create(t.Context(), wo)
	require.NoError(t, err)
	require.NoError(t, st.SetStatus(t.Context(), testID, workorder.StatusAwaitingHuman, ""))
}

var refusedHeaders = []struct {
	name    string
	headers []string
	status  int
}{
	{"missing", nil, 401},
	{"not bearer", []string{"Basic " + testOwner}, 401},
	{"short", []string{"Bearer short"}, 401},
	{"repeated", []string{"Bearer " + testOwner, "Bearer " + testOwner}, 401},
	{"unknown", []string{"Bearer " + strings.Repeat("x", 64)}, 403},
}

func TestSubmitByOwner(t *testing.T) { // spec: S320-1
	s, fr, _, audit := authServer()
	rr := send(s.Handler(), submitPath, string(example(t)), "Bearer "+testOwner)
	require.Equal(t, http.StatusAccepted, rr.Code, rr.Body.String())
	require.Equal(t, []string{testID}, fr.started)
	require.Empty(t, audit.events)
}

func TestSubmitRefused(t *testing.T) { // spec: S320-2
	for _, tc := range refusedHeaders {
		t.Run(tc.name, func(t *testing.T) {
			s, fr, st, _ := authServer()
			rr := send(s.Handler(), submitPath, string(example(t)), tc.headers...)
			require.Equal(t, tc.status, rr.Code, rr.Body.String())
			require.Empty(t, fr.started)
			_, err := st.Get(t.Context(), testID)
			require.ErrorIs(t, err, workorder.ErrNotFound)
		})
	}
}

func TestSubmitByReviewerWithinScope(t *testing.T) { // spec: S320-10
	for _, tc := range []struct {
		class  workorder.WorkClass
		level  workorder.AutonomyLevel
		status int
	}{
		{workorder.ClassFeature, workorder.A1, 202},
		{workorder.ClassRefactor, workorder.A0, 202},
		{workorder.ClassBugfix, workorder.A2, 202},
		{workorder.ClassBugfix, workorder.A3, 403},
		{workorder.ClassDependencyUpgrade, workorder.A2, 403},
	} {
		t.Run(fmt.Sprintf("%s %s", tc.class, tc.level), func(t *testing.T) {
			s, fr, st, audit := authServer()
			wo := selfFixture(tc.class, tc.level)
			wo.ID, wo.Target.Repo = testID, "acme/service"
			body, err := json.Marshal(wo)
			require.NoError(t, err)
			rr := send(s.Handler(), submitPath, string(body), "Bearer "+testReviewer)
			require.Equal(t, tc.status, rr.Code, rr.Body.String())
			if tc.status == 202 {
				require.Equal(t, []string{testID}, fr.started)
				return
			}
			require.Empty(t, fr.started)
			_, err = st.Get(t.Context(), testID)
			require.ErrorIs(t, err, workorder.ErrNotFound)
			require.Len(t, audit.events, 1)
			require.Equal(t, "workorder.denied", audit.events[0].Type)
		})
	}
}

func TestDecisionIdentityAndScope(t *testing.T) { // spec: S320-3
	for _, tc := range []struct {
		name, token, by string
		class           workorder.WorkClass
		level           workorder.AutonomyLevel
		status          int
	}{
		{"owner", testOwner, "owner", workorder.ClassDependencyUpgrade, workorder.A4, 202},
		{"reviewer", testReviewer, reviewer, workorder.ClassBugfix, workorder.A2, 202},
		{"reviewer above scope", testReviewer, reviewer, workorder.ClassBugfix, workorder.A3, 403},
		{"reviewer other class", testReviewer, reviewer, workorder.ClassDependencyUpgrade, workorder.A2, 403},
		{"owner under another name", testOwner, reviewer, workorder.ClassBugfix, workorder.A2, 403},
		{"reviewer under another name", testReviewer, "owner", workorder.ClassBugfix, workorder.A2, 403},
		{"no name", testOwner, "", workorder.ClassBugfix, workorder.A2, 403},
		{"no token", "", "owner", workorder.ClassBugfix, workorder.A2, 401},
		{"unknown token", strings.Repeat("x", 64), "owner", workorder.ClassBugfix, workorder.A2, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, fr, st, _ := authServer()
			waiting(t, st, tc.class, tc.level)
			var headers []string
			if tc.token != "" {
				headers = []string{"Bearer " + tc.token}
			}
			rr := send(s.Handler(), decidePath, fmt.Sprintf(`{"approve":true,"by":%q}`, tc.by), headers...)
			require.Equal(t, tc.status, rr.Code, rr.Body.String())
			if tc.status == 202 {
				require.Equal(t, []playbook.HumanDecision{{By: tc.by, Approve: true}}, fr.decisions)
			} else {
				require.Empty(t, fr.decisions)
			}
		})
	}
}

func TestNoUsableDigestRefuses(t *testing.T) { // spec: S320-4
	for name, auth := range map[string]DecisionAuth{
		"none":  {},
		"equal": {OwnerSHA256: testDigest(testOwner), ReviewerSHA256: testDigest(testOwner)},
	} {
		t.Run(name, func(t *testing.T) {
			s, fr, st, _ := authServer()
			s.Decisions = auth
			rr := send(s.Handler(), submitPath, string(example(t)), "Bearer "+testOwner)
			require.Equal(t, http.StatusForbidden, rr.Code, rr.Body.String())
			waiting(t, st, workorder.ClassBugfix, workorder.A2)
			rr = send(s.Handler(), decidePath, `{"approve":true,"by":"owner"}`, "Bearer "+testOwner)
			require.Equal(t, http.StatusForbidden, rr.Code, rr.Body.String())
			require.Empty(t, fr.started)
			require.Empty(t, fr.decisions)
		})
	}
}

func TestTokenCheckedFirst(t *testing.T) { // spec: S320-5
	for _, tc := range refusedHeaders {
		t.Run(tc.name, func(t *testing.T) {
			s, _, _, _ := authServer()
			s.Store = struct{ workorder.Store }{} // any use panics
			h := s.Handler()
			for _, path := range []string{submitPath, decidePath, "/v1/workorders/wo-2026-999999/decision"} {
				rr := send(h, path, `{`, tc.headers...)
				require.Equal(t, tc.status, rr.Code, "%s: %s", path, rr.Body.String())
			}
		})
	}
}

func TestRefusalRecordsAreBounded(t *testing.T) { // spec: S320-6
	s, _, _, audit := authServer()
	h := s.Handler()
	for range 3 {
		send(h, submitPath, `{}`)
		send(h, decidePath, `{}`)
		send(h, "/v1/workorders/SENSITIVE/decision", `{}`)
	}
	require.Len(t, audit.events, 2)
	require.Equal(t, "workorder.denied", audit.events[0].Type)
	require.Empty(t, audit.events[0].WorkOrderID)
	require.Equal(t, "gate.human-denied", audit.events[1].Type)
	require.Equal(t, testID, audit.events[1].WorkOrderID)
	require.NotContains(t, fmt.Sprint(audit.events), "SENSITIVE")

	// A recognised token's refusals are each recorded, whatever the window holds. The example order and the
	// waiting one are both outside the reviewer's scope.
	for path, body := range map[string]string{submitPath: string(example(t)), decidePath: `{}`} {
		s, _, st, audit := authServer()
		waiting(t, st, workorder.ClassDependencyUpgrade, workorder.A2)
		h := s.Handler()
		require.Equal(t, http.StatusForbidden, send(h, path, body, "Bearer "+strings.Repeat("x", 64)).Code, path)
		for range 2 {
			require.Equal(t, http.StatusForbidden, send(h, path, body, "Bearer "+testReviewer).Code, path)
		}
		var actors []string
		for _, ev := range audit.events {
			actors = append(actors, ev.Attrs["actor"])
		}
		require.Equal(t, []string{"unknown", reviewer, reviewer}, actors, path)
	}

	s, _, _, audit = authServer()
	audit.err = errors.New("down")
	h = s.Handler()
	for _, path := range []string{submitPath, decidePath} {
		require.Equal(t, http.StatusServiceUnavailable, send(h, path, `{}`).Code, path)
		require.Equal(t, http.StatusServiceUnavailable, send(h, path, `{}`).Code, "no window opens without a record")
	}
}

func TestReadAndValidateNeedNoToken(t *testing.T) { // spec: S320-7
	s, _, st, _ := authServer()
	waiting(t, st, workorder.ClassBugfix, workorder.A2)
	h := s.Handler()
	require.Equal(t, http.StatusOK, send(h, "/v1/workorders:validate", string(example(t))).Code)
	for _, path := range []string{submitPath, submitPath + "/" + testID} {
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, httptest.NewRequest("GET", path, nil))
		require.Equal(t, http.StatusOK, rr.Code, path)
	}
}
