package intake_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/open-feature/go-sdk/openfeature"
	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/forge"
	"github.com/tmorais/software-factory/internal/intake"
	"github.com/tmorais/software-factory/internal/intake/intaketest"
	"github.com/tmorais/software-factory/internal/killswitch"
	"github.com/tmorais/software-factory/internal/killswitch/flagdprovider"
	"github.com/tmorais/software-factory/internal/killswitch/flagdtest"
)

const appLogin = "factory-app"

type issue struct {
	Number      int               `json:"number"`
	Title       string            `json:"title"`
	Body        string            `json:"body"`
	Labels      []string          `json:"-"`
	User        map[string]string `json:"user"`
	PullRequest map[string]string `json:"pull_request,omitempty"`
}

// fakeGitHub serves the calls the publisher makes, as a token user.
type fakeGitHub struct {
	mu          sync.Mutex
	issues      []issue
	posts       int
	createFail  int  // status to answer the next create with
	rateLimit   bool // the failed create names a rate limit
	labelFails  bool
	afterCreate func()
	updated     time.Time // when set, the list honours `since` against it
}

func (f *fakeGitHub) client(t *testing.T) *intake.GitHubIssues {
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return &intake.GitHubIssues{GH: forge.GitHub{Base: srv.URL, Tokens: forge.StaticToken("test")}}
}

func (f *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	reply := func(code int, v any) {
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}
	base := "/repos/" + intaketest.Target + "/issues"
	switch {
	case r.URL.Path == "/user":
		reply(200, map[string]string{"login": appLogin})
	case r.Method == http.MethodGet && r.URL.Path == base:
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if since, err := time.Parse(time.RFC3339, r.URL.Query().Get("since")); err == nil && !f.updated.IsZero() && f.updated.Before(since) {
			reply(200, []issue{})
			return
		}
		from := min((page-1)*100, len(f.issues))
		reply(200, f.issues[from:min(from+100, len(f.issues))])
	case r.Method == http.MethodPost && r.URL.Path == base:
		f.posts++
		if f.createFail != 0 {
			if f.rateLimit {
				w.Header().Set("Retry-After", "1")
			}
			reply(f.createFail, map[string]string{"message": "no"})
			f.createFail = 0
			return
		}
		var in issue
		_ = json.NewDecoder(r.Body).Decode(&in)
		in.Number, in.User = len(f.issues)+1, map[string]string{"login": appLogin}
		f.issues = append(f.issues, in)
		if f.afterCreate != nil {
			f.afterCreate()
		}
		reply(201, in)
	case strings.HasSuffix(r.URL.Path, "/labels"):
		if f.labelFails {
			reply(404, map[string]string{"message": "no label"})
			return
		}
		var in struct {
			Labels []string `json:"labels"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		n, _ := strconv.Atoi(strings.Split(strings.TrimPrefix(r.URL.Path, base+"/"), "/")[0])
		f.issues[n-1].Labels = append(f.issues[n-1].Labels, in.Labels...)
		reply(200, []any{})
	default:
		reply(404, map[string]string{"message": "not found"})
	}
}

func (f *fakeGitHub) snapshot() ([]issue, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]issue(nil), f.issues...), f.posts
}

func approved(t *testing.T, e intaketest.Env) string {
	t.Helper()
	id := e.Record(t, intaketest.Signal("e1", "export"))
	require.Equal(t, intake.StateApproved, e.Act(t, id, intaketest.Approval()).State)
	return id
}

func requireState(t *testing.T, e intaketest.Env, id string, state intake.State, n int) {
	t.Helper()
	c, _ := e.Candidate(t, id)
	require.Equal(t, state, c.State)
	require.Equal(t, n, c.Issue)
}

func TestApprovePublishesTheExactText(t *testing.T) { // spec: S278-4
	gh := &fakeGitHub{}
	e := intaketest.NewEnv(intake.NewMemory(), gh.client(t))
	id := approved(t, e)
	require.NoError(t, e.Tick(context.Background()))
	require.NoError(t, e.Tick(context.Background()))

	issues, posts := gh.snapshot()
	require.Equal(t, 1, posts)
	require.Equal(t, "Fix the export", issues[0].Title)
	require.Equal(t, intaketest.Approval().Body+"\n\n"+intake.Marker(id), issues[0].Body)
	require.Equal(t, []string{"bugfix"}, issues[0].Labels)
	requireState(t, e, id, intake.StatePromoted, 1)

	decided := e.Audit.Events("intake.decided")
	published := e.Audit.Events("intake.published")
	require.Len(t, decided, 1)
	require.Len(t, published, 1)
	require.Equal(t, decided[0].Attrs["sha256"], published[0].Attrs["sha256"])
	for _, ev := range e.Audit.Events("") {
		require.Empty(t, ev.WorkOrderID)
		b, _ := json.Marshal(ev)
		require.NotContains(t, string(b), "export", "events hold no feedback text")
	}
}

func TestMissingLabelDoesNotFailPublication(t *testing.T) {
	gh := &fakeGitHub{labelFails: true}
	e := intaketest.NewEnv(intake.NewMemory(), gh.client(t))
	id := approved(t, e)
	require.NoError(t, e.Tick(context.Background()))
	requireState(t, e, id, intake.StatePromoted, 1)
}

func TestTargetRemovedAfterApprovalIsNotPublished(t *testing.T) { // spec: S278-11
	mem := intake.NewMemory()
	gh := &fakeGitHub{}
	issues := gh.client(t)
	first := intaketest.NewEnv(mem, issues)
	id := approved(t, first)
	second := intaketest.NewEnv(mem, issues) // restarted with another target list
	second.Targets = []string{"tmorais/other"}
	require.NoError(t, second.Tick(context.Background()))
	_, posts := gh.snapshot()
	require.Zero(t, posts)
	requireState(t, second, id, intake.StateApproved, 0)
}

// crashStore fails the writes that would record the publication, like a process that died.
type crashStore struct {
	intake.Store
	crashed bool
}

func (s *crashStore) Write(ctx context.Context, items ...intake.Item) error {
	if s.crashed {
		return errors.New("process died")
	}
	return s.Store.Write(ctx, items...)
}

func TestCrashAfterCreateDoesNotCreateAgain(t *testing.T) { // spec: S278-7
	mem := intake.NewMemory()
	store := &crashStore{Store: mem}
	gh := &fakeGitHub{}
	gh.afterCreate = func() { store.crashed = true }
	issues := gh.client(t)
	first := intaketest.NewEnv(store, issues)
	id := approved(t, first)
	require.Error(t, first.Tick(context.Background()))
	gh.afterCreate = nil

	second := intaketest.NewEnv(mem, issues) // a new process over the same data
	requireState(t, second, id, intake.StateApproved, 0)
	second.Clock.Advance(time.Hour) // past the dead publisher's lease
	require.NoError(t, second.Tick(context.Background()))
	requireState(t, second, id, intake.StatePromoted, 1)
	_, posts := gh.snapshot()
	require.Equal(t, 1, posts)
}

func TestConcurrentPublishersCreateOneIssue(t *testing.T) {
	mem := intake.NewMemory()
	gh := &fakeGitHub{}
	issues := gh.client(t)
	a := intaketest.NewEnv(mem, issues)
	id := approved(t, a)
	b := intaketest.NewEnv(mem, issues)
	var wg sync.WaitGroup
	for _, e := range []intaketest.Env{a, b, a, b} {
		wg.Add(1)
		go func() { defer wg.Done(); _ = e.Tick(context.Background()) }()
	}
	wg.Wait()
	_, posts := gh.snapshot()
	require.Equal(t, 1, posts)
	requireState(t, a, id, intake.StatePromoted, 1)
}

func TestCreateOutcomes(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		wait   time.Duration
	}{
		"refused, for example no Issues permission": {403, 10 * time.Minute},
		"unknown outcome": {502, 2 * time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			gh := &fakeGitHub{createFail: tc.status}
			e := intaketest.NewEnv(intake.NewMemory(), gh.client(t))
			id := approved(t, e)
			require.NoError(t, e.Tick(context.Background()))
			require.NoError(t, e.Tick(context.Background()))
			_, posts := gh.snapshot()
			require.Equal(t, 1, posts, "no immediate retry")
			requireState(t, e, id, intake.StateApproved, 0)
			e.Clock.Advance(tc.wait)
			require.NoError(t, e.Tick(context.Background()))
			requireState(t, e, id, intake.StatePromoted, 1)
		})
	}
}

// The shared client waits out a rate limit and resends (spec 292). A create must not: the resend would go out
// behind the publisher's last kill and private checks (spec 278, publishing limit). The approval survives.
func TestRateLimitedCreateIsNotResent(t *testing.T) {
	gh := &fakeGitHub{createFail: http.StatusForbidden, rateLimit: true}
	e := intaketest.NewEnv(intake.NewMemory(), gh.client(t))
	id := approved(t, e)
	require.NoError(t, e.Tick(context.Background()))
	require.NoError(t, e.Tick(context.Background()))
	_, posts := gh.snapshot()
	require.Equal(t, 1, posts, "no resend and no immediate retry")
	requireState(t, e, id, intake.StateApproved, 0)
	e.Clock.Advance(10 * time.Minute)
	require.NoError(t, e.Tick(context.Background()))
	requireState(t, e, id, intake.StatePromoted, 1)
}

func TestCopiedMarkerIsIgnored(t *testing.T) { // spec: S278-8
	gh := &fakeGitHub{}
	e := intaketest.NewEnv(intake.NewMemory(), gh.client(t))
	id := approved(t, e)
	gh.issues = []issue{
		{Number: 1, Body: "copied\n\n" + intake.Marker(id), User: map[string]string{"login": "someone-else"}},
		{Number: 2, Body: intake.Marker(id), User: map[string]string{"login": appLogin}, PullRequest: map[string]string{"url": "x"}},
	}
	require.NoError(t, e.Tick(context.Background()))
	requireState(t, e, id, intake.StatePromoted, 3)
}

func TestKillSwitchStopsPublishing(t *testing.T) { // spec: S278-9
	flags := flagdtest.New(t)
	provider, err := flagdprovider.New("127.0.0.1", flags.Port())
	require.NoError(t, err)
	require.NoError(t, openfeature.SetNamedProviderAndWait(t.Name(), provider))
	checker := killswitch.NewOpenFeatureChecker(openfeature.NewClient(t.Name()))
	for name, set := range map[string][2]func(){
		"intake flag": {func() { flags.Set("factory-kill-intake", true) }, func() { flags.Set("factory-kill-intake", false) }},
		"global flag": {func() { flags.Set(killswitch.GlobalFlag, true) }, func() { flags.Set(killswitch.GlobalFlag, false) }},
		"unreadable":  {flags.Hang, flags.Resume},
	} {
		t.Run(name, func(t *testing.T) {
			gh := &fakeGitHub{}
			e := intaketest.NewEnv(intake.NewMemory(), gh.client(t))
			e.Kill = checker
			set[0]()
			id := approved(t, e)
			require.NoError(t, e.Tick(context.Background()))
			_, posts := gh.snapshot()
			require.Zero(t, posts)
			requireState(t, e, id, intake.StateApproved, 0)
			set[1]()
			require.Eventually(t, func() bool {
				require.NoError(t, e.Tick(context.Background()))
				c, _ := e.Candidate(t, id)
				return c.State == intake.StatePromoted
			}, 10*time.Second, 100*time.Millisecond)
			_, posts = gh.snapshot()
			require.Equal(t, 1, posts)
		})
	}
}

func TestAuditUnavailableBlocksPublishing(t *testing.T) { // spec: S278-10
	gh := &fakeGitHub{}
	e := intaketest.NewEnv(intake.NewMemory(), gh.client(t))
	id := e.Record(t, intaketest.Signal("e1", ""))
	e.Audit.Down.Store(true)
	e.Act(t, id, intaketest.Approval())
	require.Error(t, e.Tick(context.Background()))
	_, posts := gh.snapshot()
	require.Zero(t, posts)
	requireState(t, e, id, intake.StateApproved, 0)
	require.Empty(t, e.Audit.Events("intake.decided"))

	e.Audit.Down.Store(false)
	require.NoError(t, e.Tick(context.Background()))
	requireState(t, e, id, intake.StatePromoted, 1)
	require.Len(t, e.Audit.Events("intake.decided"), 1)
}

func TestRejectedContentAndPrivate(t *testing.T) {
	ctx := context.Background()
	gh := &fakeGitHub{}
	e := intaketest.NewEnv(intake.NewMemory(), gh.client(t))
	id := e.Record(t, intaketest.Signal("e1", ""))
	token := "ghp_" + strings.Repeat("a", 36)
	for name, tc := range map[string]struct {
		edit func(*intake.Decision)
		rule string
	}{ // spec: S278-11
		"secret in body":  {func(d *intake.Decision) { d.Body = "token " + token }, "github-token"},
		"secret in title": {func(d *intake.Decision) { d.Title = "leak " + token }, "github-token"},
		"foreign target":  {func(d *intake.Decision) { d.TargetRepo = "tmorais/software-factory" }, "target-allow-list"},
		"control bytes":   {func(d *intake.Decision) { d.Body = "a\x1bb" }, "control-characters"},
		"planted marker":  {func(d *intake.Decision) { d.Body = intake.Marker("cand-0000000000000000") }, "intake-marker"},
		"too long":        {func(d *intake.Decision) { d.Body = strings.Repeat("x", 70000) }, "issue-body-limit"},
	} {
		t.Run(name, func(t *testing.T) {
			c, _ := e.Candidate(t, id)
			d := intaketest.Approval()
			d.Revision = c.Revision
			tc.edit(&d)
			_, err := e.Decide(ctx, id, d)
			var rejected intake.RejectedError
			require.ErrorAs(t, err, &rejected)
			require.Equal(t, tc.rule, rejected.Rule)
			require.NotContains(t, err.Error(), token)
		})
	}

	private := intaketest.Signal("p1", "")
	private.Private = true // spec: S278-12
	pid := e.Record(t, private)
	c, _ := e.Candidate(t, pid)
	d := intaketest.Approval()
	d.Revision = c.Revision
	_, err := e.Decide(ctx, pid, d)
	require.ErrorIs(t, err, intake.ErrPrivate)

	require.NoError(t, e.Tick(ctx))
	_, posts := gh.snapshot()
	require.Zero(t, posts)
}

// conflictOnce loses the first write the way a transaction conflict does.
type conflictOnce struct {
	intake.Store
	done bool
}

func (s *conflictOnce) Write(ctx context.Context, items ...intake.Item) error {
	if !s.done {
		s.done = true
		return intake.ErrConflict
	}
	return s.Store.Write(ctx, items...)
}

func TestConflictIsRetriedAndCountedOnce(t *testing.T) { // spec: S278-18
	store := &conflictOnce{Store: intake.NewMemory()}
	e := intaketest.NewEnv(store, nil)
	id := e.Record(t, intaketest.Signal("e1", "export"))
	require.True(t, store.done)
	c, ev := e.Candidate(t, id)
	require.Equal(t, 1, c.Signals)
	require.Len(t, ev, 1)
}
