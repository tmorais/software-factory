package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/killswitch"
	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/playbook/fakes"
	"github.com/tmorais/software-factory/internal/workorder"
)

// richRunner is fakeRunner plus the optional visibility and health capabilities.
type richRunner struct {
	fakeRunner
	runs    []RunInfo
	runsErr error
	state   playbook.State
	healthy error
}

func (r *richRunner) State(context.Context, string) (playbook.State, error) { return r.state, nil }
func (r *richRunner) ListRuns(context.Context, int) ([]RunInfo, error)      { return r.runs, r.runsErr }
func (r *richRunner) Health(context.Context) error                          { return r.healthy }

func consoleServer(t *testing.T) (*Server, *richRunner, *fakes.Audit) {
	t.Helper()
	st := workorder.NewMemoryStore()
	rr := &richRunner{
		state: playbook.State{Status: workorder.StatusLanded, SpentUSD: 4.5, Branch: "factory/wo-1", PRNumber: 42,
			HeadSHA: "abcdef1234567890", Risk: workorder.RiskLow, Approver: "policy", MergeSHA: "fedcba0987654321"},
	}
	au := &fakes.Audit{}
	s := &Server{Store: st, Runner: rr, Audit: au, Kill: killswitch.Static{Classes: map[string]bool{"bugfix": true}},
		TemporalUIURL: "http://localhost:8233", Namespace: "default"}
	return s, rr, au
}

func seed(t *testing.T, s *Server, id, repo string, class workorder.WorkClass) {
	t.Helper()
	var wo workorder.WorkOrder
	require.NoError(t, json.Unmarshal(example(t), &wo))
	wo.ID, wo.Target.Repo, wo.WorkClass = id, repo, class
	_, err := s.Store.Create(context.Background(), wo)
	require.NoError(t, err)
	time.Sleep(2 * time.Millisecond)
}

func get(h http.Handler, path string) *httptest.ResponseRecorder { return do(h, "GET", path, nil) }

func TestListJSONFiltersPagesAndJoinsTemporal(t *testing.T) {
	s, rr, _ := consoleServer(t)
	seed(t, s, "wo-1", "acme/one", workorder.ClassDependencyUpgrade)
	seed(t, s, "wo-2", "acme/two", workorder.ClassBugfix)
	seed(t, s, "wo-3", "acme/one", workorder.ClassBugfix)
	require.NoError(t, s.Store.SetStatus(context.Background(), "wo-1", workorder.StatusLanded, "run-1"))
	rr.runs = []RunInfo{{WorkflowID: "wo-1", RunID: "run-1", Status: "COMPLETED", StartTime: time.Now()}}
	h := s.Handler()

	rec := get(h, "/v1/workorders")
	require.Equal(t, http.StatusOK, rec.Code)
	var pg ListPage
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &pg))
	require.Equal(t, "ok", pg.TemporalVisibility)
	require.Len(t, pg.Items, 3)
	require.Equal(t, "wo-1", pg.Items[0].ID) // newest update first
	require.Equal(t, "COMPLETED", pg.Items[0].Temporal.Status)
	require.Nil(t, pg.Items[1].Temporal)
	require.Empty(t, pg.NextCursor)

	// Pagination: limit 2 gives a cursor that leads to the rest.
	rec = get(h, "/v1/workorders?limit=2")
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &pg))
	require.Len(t, pg.Items, 2)
	require.NotEmpty(t, pg.NextCursor)
	rec = get(h, "/v1/workorders?limit=2&cursor="+pg.NextCursor)
	var pg2 ListPage
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &pg2))
	require.Len(t, pg2.Items, 1)
	require.Equal(t, "wo-2", pg2.Items[0].ID)

	rec = get(h, "/v1/workorders?class=bugfix&repo=acme/one")
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &pg))
	require.Len(t, pg.Items, 1)
	require.Equal(t, "wo-3", pg.Items[0].ID)

	rr.runsErr = errors.New("visibility down")
	rec = get(h, "/v1/workorders?status=landed")
	require.Equal(t, http.StatusOK, rec.Code)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &pg))
	require.Equal(t, "error", pg.TemporalVisibility, "visibility failure degrades, not fails")
	require.Len(t, pg.Items, 1)
}

func TestListRejectsBadQuery(t *testing.T) {
	s, _, _ := consoleServer(t)
	h := s.Handler()
	for _, q := range []string{"status=nope", "class=nope", "repo=..%2F..", "since=yesterday", "limit=0", "limit=100000", "limit=x", "cursor=!!"} {
		require.Equal(t, http.StatusBadRequest, get(h, "/v1/workorders?"+q).Code, q)
		require.Equal(t, http.StatusBadRequest, get(h, "/console/?"+q).Code, q)
	}
}

func TestTimelineRedactsAndDegrades(t *testing.T) {
	s, _, au := consoleServer(t)
	seed(t, s, "wo-1", "acme/one", workorder.ClassBugfix)
	require.NoError(t, au.Emit(context.Background(), playbook.AuditEvent{WorkOrderID: "wo-1", Type: "agent.done", SHA: "abc", At: time.Now(),
		Attrs: map[string]string{"cost": "1.2", "prompt": "do evil", "api_key": "sk-123", "long": strings.Repeat("x", 600)}}))
	require.NoError(t, au.Emit(context.Background(), playbook.AuditEvent{WorkOrderID: "other", Type: "x", At: time.Now()}))
	h := s.Handler()

	rec := get(h, "/v1/workorders/wo-1/timeline")
	require.Equal(t, http.StatusOK, rec.Code)
	var tl Timeline
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &tl))
	require.Equal(t, "audit", tl.Source)
	require.Len(t, tl.Events, 1)
	require.Equal(t, "[redacted]", tl.Events[0].Attrs["prompt"])
	require.Equal(t, "[redacted]", tl.Events[0].Attrs["api_key"])
	require.Equal(t, "1.2", tl.Events[0].Attrs["cost"])
	require.Len(t, []rune(tl.Events[0].Attrs["long"]), maxAttrRunes+1)
	require.NotContains(t, rec.Body.String(), "sk-123")

	require.Equal(t, http.StatusNotFound, get(h, "/v1/workorders/missing/timeline").Code)

	s.Audit = nil
	rec = get(h, "/v1/workorders/wo-1/timeline")
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &tl))
	require.Equal(t, "unavailable", tl.Source)
	require.Empty(t, tl.Events)
}

func TestSystemJSON(t *testing.T) {
	s, rr, _ := consoleServer(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) }))
	defer up.Close()
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) }))
	defer down.Close()
	s.Probes = []Probe{{Name: "agent", URL: up.URL}, {Name: "ci-runner", URL: down.URL}}
	rr.healthy = errors.New("boom")

	rec := get(s.Handler(), "/v1/system")
	require.Equal(t, http.StatusOK, rec.Code)
	var sys System
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &sys))
	require.Len(t, sys.KillSwitch, len(workorder.MaxAutonomy))
	for _, k := range sys.KillSwitch {
		require.Equal(t, k.WorkClass == workorder.ClassBugfix, k.Killed, k.WorkClass)
	}
	byName := map[string]Component{}
	for _, c := range sys.Components {
		byName[c.Name] = c
	}
	require.True(t, byName["flagd"].OK)
	require.False(t, byName["temporal"].OK)
	require.True(t, byName["agent"].OK)
	require.False(t, byName["ci-runner"].OK)
	require.Equal(t, "HTTP 503", byName["ci-runner"].Detail)
	require.NotContains(t, rec.Body.String(), up.URL, "probe URLs are not exposed")
}

type failingKill struct{}

func (failingKill) Killed(context.Context, string) (bool, string, error) {
	return true, "flag unreadable (fail-closed)", errors.New("flagd down")
}

func TestSystemShowsFlagdFailClosed(t *testing.T) {
	s, _, _ := consoleServer(t)
	s.Kill = failingKill{}
	var sys System
	require.NoError(t, json.Unmarshal(get(s.Handler(), "/v1/system").Body.Bytes(), &sys))
	require.True(t, sys.KillSwitch[0].Killed)
	require.False(t, sys.Components[0].OK)
	require.Equal(t, "flagd", sys.Components[0].Name)
}

func TestConsolePagesRenderReadModel(t *testing.T) {
	s, _, au := consoleServer(t)
	seed(t, s, "wo-1", "acme/one", workorder.ClassBugfix)
	require.NoError(t, s.Store.SetStatus(context.Background(), "wo-1", workorder.StatusLanded, "run-1"))
	require.NoError(t, au.Emit(context.Background(), playbook.AuditEvent{WorkOrderID: "wo-1", Type: "gate.decided", SHA: "abcdef1234567890", At: time.Now(),
		Attrs: map[string]string{"outcome": "land"}}))
	h := s.Handler()

	rec := get(h, "/console")
	require.Equal(t, http.StatusFound, rec.Code)
	require.Equal(t, "/console/", rec.Header().Get("Location"))

	rec = get(h, "/console/")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Header().Get("Content-Type"), "text/html")
	require.Contains(t, rec.Header().Get("Content-Security-Policy"), "default-src 'none'")
	body := rec.Body.String()
	require.Contains(t, body, `href="/console/workorders/wo-1"`)
	require.Contains(t, body, "acme/one")
	require.Contains(t, body, "landed")

	rec = get(h, "/console/workorders/wo-1")
	require.Equal(t, http.StatusOK, rec.Code)
	body = rec.Body.String()
	for _, want := range []string{"gate.decided", "outcome", "land", "abcdef12", "factory/wo-1", "$4.50",
		"http://localhost:8233/namespaces/default/workflows/wo-1", "https://github.com/acme/one/pull/42", "policy"} {
		require.Contains(t, body, want)
	}
	require.NotContains(t, body, "<script", "no JS")

	rec = get(h, "/console/system")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), "KILLED")
	require.Contains(t, rec.Body.String(), "bugfix")

	rec = get(h, "/console/style.css")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Header().Get("Content-Type"), "text/css")

	require.Equal(t, http.StatusNotFound, get(h, "/console/workorders/missing").Code)
	require.Equal(t, http.StatusMethodNotAllowed, do(h, "POST", "/console/", nil).Code, "console is read-only")
}

func TestConsoleEscapesEverything(t *testing.T) {
	s, _, au := consoleServer(t)
	evil := `<script>alert(1)</script>`
	// Straight into the store: validation would refuse these, escaping must not depend on it.
	wo := workorder.WorkOrder{ID: "wo-x", Tenant: workorder.Tenant{Org: evil}, Target: workorder.Target{Repo: evil, BaseBranch: evil},
		WorkClass: workorder.ClassBugfix, Plan: workorder.Plan{VerificationCommand: evil}}
	_, err := s.Store.Create(context.Background(), wo)
	require.NoError(t, err)
	require.NoError(t, au.Emit(context.Background(), playbook.AuditEvent{WorkOrderID: "wo-x", Type: evil, At: time.Now(),
		Attrs: map[string]string{evil: evil}}))
	rr := s.Runner.(*richRunner)
	rr.state.Reason, rr.state.Branch = evil, evil
	h := s.Handler()

	for _, p := range []string{"/console/", "/console/workorders/wo-x", "/console/?repo=" + "%3Cscript%3E"} {
		rec := get(h, p)
		require.NotContains(t, rec.Body.String(), "<script>", p)
	}
	rec := get(h, "/console/workorders/wo-x")
	require.Contains(t, rec.Body.String(), "&lt;script&gt;")
	require.NotContains(t, rec.Body.String(), "github.com/", "non owner/name repo gets no PR link")
}

func TestConsoleDegradesWithoutOptionalParts(t *testing.T) {
	st := workorder.NewMemoryStore()
	s := &Server{Store: st, Runner: &fakeRunner{}} // no Audit, Kill, Probes, UI URL, RunLister
	seed(t, s, "wo-1", "acme/one", workorder.ClassBugfix)
	h := s.Handler()
	for _, p := range []string{"/console/", "/console/workorders/wo-1", "/console/system", "/v1/workorders", "/v1/system"} {
		require.Equal(t, http.StatusOK, get(h, p).Code, p)
	}
	require.Contains(t, get(h, "/console/workorders/wo-1").Body.String(), "Audit read path unavailable")
	require.Contains(t, get(h, "/console/").Body.String(), "Temporal visibility: unavailable")
}

func TestConsoleListLimitLinksToNextPage(t *testing.T) {
	s, _, _ := consoleServer(t)
	for i := range 3 {
		seed(t, s, fmt.Sprintf("wo-%d", i), "acme/one", workorder.ClassBugfix)
	}
	body := get(s.Handler(), "/console/?limit=2&class=bugfix").Body.String()
	require.Contains(t, body, "Older")
	require.Contains(t, body, "cursor=")
	require.Contains(t, body, "class=bugfix")
}

// spec: S96-1, S96-2
func TestConsoleParity(t *testing.T) {
	s, r, _ := consoleServer(t)
	s.JaegerQueryURL = "http://internal:16686"
	s.JaegerUIURL = "http://localhost:16686"
	seed(t, s, "wo-1", "acme/widget", "bugfix")
	h := s.Handler()
	var detail getResponse
	require.NoError(t, json.Unmarshal(get(h, "/v1/workorders/wo-1").Body.Bytes(), &detail))
	page := get(h, "/console/workorders/wo-1").Body.String()
	require.Equal(t, r.state.Status, detail.Run.Status)
	for _, value := range []string{detail.TemporalURL, html.EscapeString(detail.JaegerURL), string(detail.Run.Status), string(detail.WorkOrder.Policy.Budget.Tier)} {
		require.NotEmpty(t, value)
		require.Contains(t, page, value)
	}
	var sys System
	require.NoError(t, json.Unmarshal(get(h, "/v1/system").Body.Bytes(), &sys))
	require.False(t, sys.CheckedAt.IsZero())
	require.Equal(t, s.TemporalUIURL, sys.TemporalUI)
	s.TemporalUIURL = "http://localhost:8233@external.invalid"
	s.JaegerUIURL = "http://other.invalid"
	for _, path := range []string{"/v1/system", "/v1/workorders/wo-1"} {
		require.NotContains(t, get(h, path).Body.String(), ".invalid")
	}
}
