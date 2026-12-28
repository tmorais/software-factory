package api

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/workorder"
)

type decisionRunner struct {
	fakeRunner
	stateErr error
	auditErr error
	head     string
	events   []playbook.AuditEvent
}

func (f *decisionRunner) State(context.Context, string) (playbook.State, error) {
	return playbook.State{Status: workorder.StatusAwaitingHuman, HeadSHA: f.head}, f.stateErr
}
func (f *decisionRunner) Emit(_ context.Context, e playbook.AuditEvent) error {
	f.events = append(f.events, e)
	return f.auditErr
}

// spec: S69-4
// spec: S69-1
// spec: S69-2
// spec: S49-14
// spec: S114-14
// spec: S49-9
// spec: S114-9
func TestSelfDecision(t *testing.T) {
	owner, agent := strings.Repeat("a", 64), strings.Repeat("b", 64)
	digest := func(v string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(v))) }
	head, proof := strings.Repeat("c", 40), strings.Repeat("d", 64)
	for _, tc := range []struct {
		name, by, token, sha, proof string
		status                      int
	}{
		{"review", reviewer, agent, head, proof, 202},
		{"owner", "owner", owner, head, proof, 202},
		{"reject", "owner", owner, head, "", 202},
		{"reject basic", "owner", owner, head, "", 202},
		{"reject prose", "owner", owner, head, "", 202},
		{"spoof", reviewer, "", head, proof, 401},
		{"wrong", "owner", agent, head, proof, 403},
		{"unlisted", "mallory", owner, head, proof, 403},
		{"duplicate", "owner", owner, head, proof, 403},
		{"above ceiling", reviewer, agent, head, proof, 403},
		{"wrong class", reviewer, agent, head, proof, 403},
		{"stale", "owner", owner, strings.Repeat("0", 40), proof, 409},
		{"missing head", "owner", owner, "", proof, 400},
		{"missing proof", "owner", owner, head, "", 400},
		{"missing approve", "owner", owner, head, proof, 400},
		{"disabled", "owner", owner, head, proof, 403},
		{"state unavailable", "owner", owner, head, proof, 503},
		{"store behind", "owner", owner, head, proof, 409},
		{"store behind audit fails", "owner", owner, head, proof, 503},
		{"audit unavailable", "owner", "", head, proof, 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _, store := newServer()
			f := &decisionRunner{head: head}
			s.Runner = f
			s.DecisionAudit = f
			if tc.name == "audit unavailable" {
				s.DecisionAudit = nil
			}
			s.Decisions = DecisionAuth{digest(owner), digest(agent)}
			if tc.name == "disabled" {
				s.Decisions = DecisionAuth{}
			}
			if tc.name == "state unavailable" {
				f.stateErr = context.DeadlineExceeded
			}
			if tc.name == "duplicate" {
				s.Decisions.ReviewerSHA256 = digest(owner)
			}
			wo := workorder.WorkOrder{ID: "wo-2026-000123", Target: workorder.Target{Repo: "TMorais/Software-Factory"}, WorkClass: workorder.ClassFeature, AutonomyLevel: workorder.A2}
			if tc.name == "above ceiling" {
				wo.AutonomyLevel = workorder.A3
			}
			if tc.name == "wrong class" {
				wo.WorkClass = "migration"
			}
			_, err := store.Create(context.Background(), wo)
			require.NoError(t, err)
			status := workorder.StatusAwaitingHuman
			if strings.HasPrefix(tc.name, "store behind") {
				status = workorder.StatusRunning
			}
			if tc.name == "store behind audit fails" {
				f.auditErr = context.DeadlineExceeded
			}
			require.NoError(t, store.SetStatus(context.Background(), wo.ID, status, ""))
			approve := !strings.HasPrefix(tc.name, "reject")
			input := "ghp_plantedcredential123456789"
			switch tc.name {
			case "reject basic":
				input = "Basic\u00a0dXNlcjpwYXNz"
			case "reject prose":
				input = "missing basic tests"
			}
			body := fmt.Sprintf(`{"by":%q,"approve":%t,"head_sha":%q,"proof_ref":%q,"reason":%q}`, tc.by, approve, tc.sha, tc.proof, input)
			if tc.name == "missing approve" {
				body = strings.Replace(body, `"approve":true,`, "", 1)
			}
			req := httptest.NewRequest("POST", "/v1/workorders/"+wo.ID+"/decision", strings.NewReader(body))
			req.Header.Set("X-Forwarded-User", tc.by)
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			rr := httptest.NewRecorder()
			s.Handler().ServeHTTP(rr, req)
			require.Equal(t, tc.status, rr.Code, rr.Body.String())
			if tc.status == 202 {
				reason := ""
				if !approve {
					reason = "details redacted"
					if tc.name == "reject prose" {
						reason = input
					}
				}
				require.Equal(t, []playbook.HumanDecision{{Reason: reason, By: tc.by, Approve: approve, HeadSHA: head, ProofRef: tc.proof}}, f.decisions)
				require.Empty(t, f.events)
			} else {
				require.Empty(t, f.decisions)
				rec, err := store.Get(context.Background(), wo.ID)
				require.NoError(t, err)
				require.Equal(t, status, rec.Status)
				if tc.name != "audit unavailable" {
					require.Len(t, f.events, 1)
					require.Equal(t, "gate.human-denied", f.events[0].Type)
					require.Equal(t, wo.ID, f.events[0].WorkOrderID)
					require.NotContains(t, fmt.Sprint(f.events), "mallory")
					require.NotContains(t, fmt.Sprint(f.events), "plantedcredential")
				}
			}
		})
	}
}

// spec: S49-7
// spec: S114-7
func TestRejectedDecisionReplayAndSupersession(t *testing.T) {
	s, _, store := newServer()
	head, token := strings.Repeat("c", 40), strings.Repeat("b", 64)
	f := &decisionRunner{head: head}
	s.Runner, s.DecisionAudit, s.Adapters = f, f, realAdapters
	s.Decisions.ReviewerSHA256 = fmt.Sprintf("%x", sha256.Sum256([]byte(token)))
	h := s.Handler()
	w := selfFixture(workorder.ClassFeature, workorder.A2)
	submit := func(order workorder.WorkOrder) {
		b, err := json.Marshal(order)
		require.NoError(t, err)
		rr := do(h, "POST", "/v1/workorders", b)
		require.Equal(t, 202, rr.Code, rr.Body.String())
	}
	submit(w)
	require.NoError(t, store.SetStatus(t.Context(), w.ID, workorder.StatusRejected, ""))
	// Even a stale runner still reporting the waiting head cannot reopen the stored rejection.
	body := fmt.Sprintf(`{"by":%q,"approve":true,"head_sha":%q,"proof_ref":%q}`, reviewer, head, strings.Repeat("d", 64))
	req := httptest.NewRequest("POST", "/v1/workorders/"+w.ID+"/decision", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	require.Equal(t, 409, rr.Code, rr.Body.String())
	require.Contains(t, rr.Body.String(), "rejected")
	require.Empty(t, f.decisions)
	replacement := w
	replacement.ID = "wo-2026-000158"
	replacement.Evidence.AuditShards = []string{"supersedes:" + w.ID}
	submit(replacement)
	require.Equal(t, []string{w.ID, replacement.ID}, f.started)
	old, err := store.Get(t.Context(), w.ID)
	require.NoError(t, err)
	require.Equal(t, workorder.StatusRejected, old.Status)
	next, err := store.Get(t.Context(), replacement.ID)
	require.NoError(t, err)
	require.Equal(t, []string{"supersedes:" + old.WorkOrder.ID}, next.WorkOrder.Evidence.AuditShards)
}
