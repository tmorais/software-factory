package api_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/api"
	"github.com/tmorais/software-factory/internal/intake"
	"github.com/tmorais/software-factory/internal/intake/intaketest"
)

func tokenDigest(token string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(token))) }

var ownerToken, reviewerToken = strings.Repeat("o", 64), strings.Repeat("r", 64)

func intakeAPI(t *testing.T, env *intaketest.Env) http.Handler {
	t.Helper()
	s := &api.Server{
		Decisions:     api.DecisionAuth{OwnerSHA256: tokenDigest(ownerToken), ReviewerSHA256: tokenDigest(reviewerToken)},
		DecisionAudit: env.Audit,
		Log:           slog.New(slog.NewTextHandler(io.Discard, nil)),
		Intake:        env.Service,
	}
	return s.Handler()
}

func call(h http.Handler, method, path, token, body string) (int, string) {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func signalBody(externalID, extra string) string {
	return fmt.Sprintf(`{"source":"manual","external_id":%q,"target_repo":%q,"title":"Export fails","text":"SENSITIVE detail"%s}`,
		externalID, intaketest.Target, extra)
}

func TestIntakeOnlyTheOwner(t *testing.T) { // spec: S278-6
	env := intaketest.NewEnv(intake.NewMemory(), nil)
	h := intakeAPI(t, &env)
	id := env.Record(t, intaketest.Signal("e1", ""))
	endpoints := []struct{ method, path, body string }{
		{"POST", "/v1/signals", signalBody("e2", "")},
		{"GET", "/v1/candidates", ""},
		{"GET", "/v1/candidates/" + id, ""},
		{"POST", "/v1/candidates/" + id + "/decision", `{"action":"decline","revision":1,"reason":"no"}`},
	}
	for token, want := range map[string]int{"": 401, "short": 401, strings.Repeat("x", 64): 403, reviewerToken: 403} {
		for _, ep := range endpoints {
			status, body := call(h, ep.method, ep.path, token, ep.body)
			require.Equal(t, want, status, "%s %s", ep.method, ep.path)
			require.NotContains(t, body, "Export fails")
			require.NotContains(t, body, "raw feedback")
		}
	}
	c, _ := env.Candidate(t, id)
	require.Equal(t, intake.StateNew, c.State)
	require.Len(t, env.Audit.Events("intake.denied"), 2, "one per status in a window")

	// While nothing could be recorded, no window opens: every request gets 503.
	h = intakeAPI(t, &env)
	env.Audit.Down.Store(true)
	for range 2 {
		status, _ := call(h, "POST", "/v1/candidates/"+id+"/decision", reviewerToken, `{}`)
		require.Equal(t, 503, status)
	}

	// A caller-supplied ID never reaches the audit log.
	env.Audit.Down.Store(false)
	call(h, "POST", "/v1/candidates/SENSITIVE/decision", "", `{}`)
	denied := env.Audit.Events("intake.denied")
	require.Equal(t, "invalid", denied[len(denied)-1].Attrs["candidate"])
}

func TestIntakeDenialsAreBounded(t *testing.T) { // spec: S278-24
	env := intaketest.NewEnv(intake.NewMemory(), nil)
	h := intakeAPI(t, &env)
	id := env.Record(t, intaketest.Signal("e1", ""))
	path := "/v1/candidates/" + id + "/decision"
	for range 50 {
		status, _ := call(h, "POST", path, "", `{}`)
		require.Equal(t, 401, status, "every request is still refused")
		status, _ = call(h, "POST", path, reviewerToken, `{}`)
		require.Equal(t, 403, status)
	}
	require.Len(t, env.Audit.Events("intake.denied"), 2)

	// The owner's own refused decisions are all recorded.
	for range 3 {
		status, _ := call(h, "POST", path, ownerToken, `{`)
		require.Equal(t, 400, status)
	}
	require.Len(t, env.Audit.Events("intake.denied"), 5)
}

func TestIntakeAPI(t *testing.T) {
	env := intaketest.NewEnv(intake.NewMemory(), nil)
	h := intakeAPI(t, &env)
	post := func(path, body string) (int, string) { return call(h, "POST", path, ownerToken, body) }

	status, body := post("/v1/signals", signalBody("e1", "")) // spec: S278-1
	require.Equal(t, 201, status, body)
	var created struct {
		ID string `json:"candidate_id"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &created))
	status, body = post("/v1/signals", signalBody("e1", "")) // spec: S278-2
	require.Equal(t, 200, status)
	require.Contains(t, body, created.ID)

	status, body = call(h, "GET", "/v1/candidates?state=new&limit=1", ownerToken, "")
	require.Equal(t, 200, status)
	require.Contains(t, body, created.ID)
	status, body = call(h, "GET", "/v1/candidates/"+created.ID, ownerToken, "")
	require.Equal(t, 200, status)
	require.Contains(t, body, "SENSITIVE detail")

	decision := "/v1/candidates/" + created.ID + "/decision"
	approve := func(revision int, title, target string) string {
		return fmt.Sprintf(`{"action":"approve","revision":%d,"title":%q,"body":"SENSITIVE body","work_class":"bugfix","target_repo":%q}`,
			revision, title, target)
	}
	big := strings.Repeat("x", intake.MaxText+1)
	for name, tc := range map[string]struct {
		path, body string
		want       int
	}{
		"malformed":      {"/v1/signals", `{"source":"SENSITIVE`, 400},
		"unknown field":  {"/v1/signals", signalBody("e9", `,"SENSITIVE":1`), 400},
		"unknown source": {"/v1/signals", `{"source":"SENSITIVE"}`, 400},
		"trailing data":  {"/v1/signals", signalBody("e9", "") + "{}", 400},
		"text too large": {"/v1/signals", strings.Replace(signalBody("e9", ""), "SENSITIVE detail", big, 1), 413},
		"body too large": {"/v1/signals", strings.Repeat(" ", 2<<20), 413},
		"unknown id":     {"/v1/candidates/cand-0000000000000000/decision", `{"action":"decline","revision":1,"reason":"x"}`, 404},
		"stale":          {decision, approve(9, "Fix", intaketest.Target), 409},
		"unknown action": {decision, `{"action":"SENSITIVE","revision":1}`, 400},
		"foreign target": {decision, approve(1, "Fix", "other/repo"), 422},
		"secret":         {decision, approve(1, "sk-ant-SENSITIVE", intaketest.Target), 422},
	} {
		status, body := post(tc.path, tc.body)
		require.Equal(t, tc.want, status, "%s: %s", name, body)
		require.NotContains(t, body, "SENSITIVE", name)
	}

	for i := range intake.MaxNewPerDay - 1 {
		env.Record(t, intaketest.Signal(fmt.Sprint("cap", i), ""))
	}
	status, _ = post("/v1/signals", signalBody("over", "")) // spec: S278-19
	require.Equal(t, 429, status)

	status, body = post(decision, approve(1, "Fix", intaketest.Target))
	require.Equal(t, 202, status, body)
	require.Contains(t, body, `"state":"approved"`)
	status, _ = post(decision, approve(2, "Fix", intaketest.Target))
	require.Equal(t, 409, status, "already approved")
}

type downStore struct{ intake.Store }

func (downStore) Get(context.Context, string, string) (intake.Item, error) {
	return intake.Item{}, errors.New("SENSITIVE connection refused")
}

func TestIntakeStoreUnavailable(t *testing.T) {
	env := intaketest.NewEnv(downStore{intake.NewMemory()}, nil)
	status, body := call(intakeAPI(t, &env), "POST", "/v1/signals", ownerToken, signalBody("e1", ""))
	require.Equal(t, 503, status)
	require.NotContains(t, body, "SENSITIVE")
}

func TestIntakeOffHasNoRoutes(t *testing.T) {
	h := (&api.Server{}).Handler()
	for _, ep := range [][2]string{{"POST", "/v1/signals"}, {"GET", "/v1/candidates"}, {"GET", "/v1/candidates/x"}, {"POST", "/v1/candidates/x/decision"}} {
		status, _ := call(h, ep[0], ep[1], ownerToken, "{}")
		require.Equal(t, 404, status, ep)
	}
}
