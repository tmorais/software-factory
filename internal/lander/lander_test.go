package lander

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"

	"github.com/tmorais/software-factory/internal/forge"
	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/workorder"
)

var (
	sha1 = strings.Repeat("a", 40)
	sha2 = strings.Repeat("b", 40)
)

// ghPR is the fake GitHub's state for one pull request.
type ghPR struct {
	state, base string
	merged      bool
	head        string
	behind      int    // commits of base the head lacks
	updateTo    string // head after update-branch (async: appears after updateLag polls)
	updateLag   int    // GETs before the new head shows
	updateCode  int    // non-zero: update-branch answers this status
	updateBody  string
	mergeQueue  []mergeReply // replies to successive merge calls; empty = 200
	mergeSHA    string
	onQueued    func(*ghPR) // runs (locked) when a queued merge reply is served: "base moved"

	pendingUpdate bool
	lagLeft       int
	updateCalls   int
	mergeCalls    []string // the sha precondition of each merge call
}

type mergeReply struct {
	code int
	body string
}

type ghFake struct {
	unknown  bool
	optional bool
	red      bool
	t        *testing.T
	srv      *httptest.Server
	mu       sync.Mutex
	prs      map[string]*ghPR // "owner/repo#n"

	mergeDelay time.Duration
	inMerge    map[string]int
	maxInMerge map[string]int
	maxAll     int
	inAll      int
}

func newFake(t *testing.T) *ghFake {
	f := &ghFake{t: t, prs: map[string]*ghPR{}, inMerge: map[string]int{}, maxInMerge: map[string]int{}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *ghFake) add(repo string, n int, p ghPR) *ghPR {
	if p.state == "" {
		p.state = "open"
	}
	if p.base == "" {
		p.base = "main"
	}
	if p.mergeSHA == "" {
		p.mergeSHA = strings.Repeat("c", 40)
	}
	f.prs[fmt.Sprintf("%s#%d", repo, n)] = &p
	return &p
}

func (f *ghFake) reply(w http.ResponseWriter, code int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	switch b := body.(type) {
	case string:
		_, _ = w.Write([]byte(fmt.Sprintf(`{"message":%q}`, b)))
	default:
		_ = json.NewEncoder(w).Encode(b)
	}
}

func (f *ghFake) serve(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/graphql" {
		var req struct {
			Variables struct {
				IDs []string
				PR  int
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Variables.PR != 1 || len(req.Variables.IDs) != 1 {
			f.reply(w, 400, "invalid lookup")
			return
		}
		if f.unknown {
			f.reply(w, 200, map[string]any{"errors": []any{"unavailable"}})
			return
		}
		name := "verify"
		if f.optional {
			name = "docs"
		}
		node := map[string]any{"id": name + "-id", "name": name, "status": "COMPLETED", "conclusion": "FAILURE", "isRequired": !f.optional, "checkSuite": map[string]any{"commit": map[string]any{"oid": sha2}}}
		f.reply(w, 200, map[string]any{"data": map[string]any{"nodes": []any{node}}})
		return
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/") // repos/o/r/...
	if len(parts) < 5 || parts[0] != "repos" {
		f.reply(w, 404, "not found")
		return
	}
	repo := parts[1] + "/" + parts[2]
	switch {
	case parts[3] == "compare":
		f.mu.Lock()
		defer f.mu.Unlock()
		head := strings.SplitN(parts[4], "...", 2)[1]
		behind := 0
		for k, p := range f.prs {
			if strings.HasPrefix(k, repo+"#") && p.head == head {
				behind = p.behind
			}
		}
		f.reply(w, 200, map[string]any{"behind_by": behind})
	case parts[3] == "commits" && parts[5] == "check-runs":
		if f.optional {
			f.reply(w, 200, map[string]any{"check_runs": []any{map[string]any{"name": "verify", "status": "in_progress"}, map[string]any{"name": "docs", "node_id": "docs-id", "status": "completed", "conclusion": "failure"}}})
			return
		}
		if f.red {
			f.reply(w, 200, map[string]any{"check_runs": []any{map[string]any{"name": "verify", "node_id": "verify-id", "status": "completed", "conclusion": "failure"}}})
			return
		}
		f.reply(w, 200, map[string]any{"check_runs": []any{map[string]any{"name": "verify", "status": "in_progress"}}})
	case parts[3] == "pulls":
		var n int
		_, _ = fmt.Sscanf(parts[4], "%d", &n)
		f.mu.Lock()
		p := f.prs[fmt.Sprintf("%s#%d", repo, n)]
		if p == nil {
			f.mu.Unlock()
			f.reply(w, 404, "no such PR")
			return
		}
		switch {
		case len(parts) == 5 && r.Method == http.MethodGet:
			if p.pendingUpdate {
				if p.lagLeft > 0 {
					p.lagLeft--
				} else {
					p.head, p.pendingUpdate, p.behind = p.updateTo, false, 0
				}
			}
			out := map[string]any{"number": n, "state": p.state, "merged": p.merged, "merge_commit_sha": p.mergeSHA,
				"head": map[string]any{"sha": p.head}, "base": map[string]any{"ref": p.base}}
			f.mu.Unlock()
			f.reply(w, 200, out)
		case parts[5] == "update-branch":
			p.updateCalls++
			if p.updateCode != 0 {
				code, body := p.updateCode, p.updateBody
				f.mu.Unlock()
				f.reply(w, code, body)
				return
			}
			p.pendingUpdate, p.lagLeft = true, p.updateLag
			f.mu.Unlock()
			f.reply(w, 202, map[string]any{"message": "Updating pull request branch."})
		case parts[5] == "merge":
			var body struct {
				SHA, Method string
			}
			var raw map[string]any
			_ = json.NewDecoder(r.Body).Decode(&raw)
			body.SHA, _ = raw["sha"].(string)
			body.Method, _ = raw["merge_method"].(string)
			p.mergeCalls = append(p.mergeCalls, body.SHA)
			if body.Method != "squash" {
				f.mu.Unlock()
				f.reply(w, 400, "want squash")
				return
			}
			if len(p.mergeQueue) > 0 {
				rep := p.mergeQueue[0]
				p.mergeQueue = p.mergeQueue[1:]
				if p.onQueued != nil {
					p.onQueued(p)
				}
				f.mu.Unlock()
				f.reply(w, rep.code, rep.body)
				return
			}
			if body.SHA != p.head {
				f.mu.Unlock()
				f.reply(w, 409, "Head branch was modified. Review and try the merge again.")
				return
			}
			f.inMerge[repo]++
			f.inAll++
			f.maxInMerge[repo] = max(f.maxInMerge[repo], f.inMerge[repo])
			f.maxAll = max(f.maxAll, f.inAll)
			f.mu.Unlock()
			time.Sleep(f.mergeDelay)
			f.mu.Lock()
			f.inMerge[repo]--
			f.inAll--
			p.merged, p.state = true, "closed"
			f.mu.Unlock()
			f.reply(w, 200, map[string]any{"sha": p.mergeSHA, "merged": true})
		default:
			f.mu.Unlock()
			f.reply(w, 404, "no route")
		}
	default:
		f.reply(w, 404, "no route")
	}
}

type fakeCI struct {
	wrongHead bool
	calls     []string
	passed    bool
	err       error
}

func (c *fakeCI) ChecksForUpdate(ctx context.Context, req playbook.LandRequest, sha string) (playbook.ChecksResult, error) {
	return c.Checks(ctx, req.WorkOrder, sha)
}

func (c *fakeCI) Checks(_ context.Context, _ workorder.WorkOrder, sha string) (playbook.ChecksResult, error) {
	c.calls = append(c.calls, sha)
	if c.wrongHead {
		sha = sha1
	}
	if c.err != nil {
		return playbook.ChecksResult{}, c.err
	}
	if !c.passed {
		return playbook.ChecksResult{HeadSHA: sha, Failures: []string{"verify"}}, nil
	}
	return playbook.ChecksResult{HeadSHA: sha, Passed: true}, nil
}

type killer struct{ killed bool }

func (k killer) Killed(context.Context, string) (bool, string, error) { return k.killed, "test", nil }

func newLander(f *ghFake, ci playbook.CI) (*Lander, *[]Metrics) {
	var mu sync.Mutex
	var ms []Metrics
	l := &Lander{
		GitHubAPI: f.srv.URL, Tokens: forge.StaticToken("t"), CI: ci, Locker: &MemLocker{},
		Heartbeat: func(context.Context) {}, PollEvery: time.Millisecond, UpdateTimeout: time.Second, ChecksTimeout: 200 * time.Millisecond,
		Observe: func(_ context.Context, m Metrics) { mu.Lock(); ms = append(ms, m); mu.Unlock() },
	}
	return l, &ms
}

func req(repo string, n int, sha string) playbook.LandRequest {
	return playbook.LandRequest{
		WorkOrder: workorder.WorkOrder{ID: fmt.Sprintf("wo-%d", n), WorkClass: workorder.WorkClass("bugfix"), Target: workorder.Target{Repo: repo, BaseBranch: "main"}},
		PRNumber:  n, HeadSHA: sha, Approver: "policy",
	}
}

func errTypeOf(t *testing.T, err error) (string, bool) {
	t.Helper()
	var ae *temporal.ApplicationError
	require.True(t, errors.As(err, &ae), "want a temporal application error, got %v", err)
	return ae.Type(), ae.NonRetryable()
}

func TestLandHappyPathMergesPinnedSHA(t *testing.T) {
	f := newFake(t)
	p := f.add("o/r", 1, ghPR{head: sha1})
	l, ms := newLander(f, &fakeCI{passed: true})

	res, err := l.Land(context.Background(), req("o/r", 1, sha1))
	require.NoError(t, err)
	require.Equal(t, strings.Repeat("c", 40), res.MergeSHA)
	require.Equal(t, sha1, res.LandedSHA)
	require.False(t, res.BranchUpdated)
	require.Equal(t, []string{sha1}, p.mergeCalls, "merge must carry the verified sha")
	require.Zero(t, p.updateCalls, "up to date: no update-branch")
	require.Len(t, *ms, 1)
	require.Equal(t, "landed", (*ms)[0].Outcome)
	require.GreaterOrEqual(t, res.LandMS, res.SlotWaitMS)
}

func TestLandUpdateBranchNewSHAIsReverifiedThenMerged(t *testing.T) {
	f := newFake(t)
	p := f.add("o/r", 1, ghPR{head: sha1, behind: 2, updateTo: sha2, updateLag: 2})
	ci := &fakeCI{passed: true}
	l, _ := newLander(f, ci)

	res, err := l.Land(context.Background(), req("o/r", 1, sha1))
	require.NoError(t, err)
	require.True(t, res.BranchUpdated)
	require.Equal(t, sha2, res.LandedSHA)
	require.Equal(t, []string{sha2}, ci.calls, "the new head must be verified by the CI port")
	require.Equal(t, []string{sha2}, p.mergeCalls)
}

// spec: S68-1
func TestLandRedChecksAfterUpdateNeverMerge(t *testing.T) {
	f := newFake(t)
	p := f.add("o/r", 1, ghPR{head: sha1, behind: 1, updateTo: sha2})
	l, ms := newLander(f, &fakeCI{passed: false})

	_, err := l.Land(context.Background(), req("o/r", 1, sha1))
	typ, nonRetry := errTypeOf(t, err)
	require.Equal(t, "ChecksRedAfterUpdate", typ)
	require.True(t, nonRetry)
	require.Empty(t, p.mergeCalls)
	require.Equal(t, "ChecksRedAfterUpdate", (*ms)[0].Outcome)
}

func TestLandWithoutVerifierRefusesChangedHead(t *testing.T) {
	f := newFake(t)
	p := f.add("o/r", 1, ghPR{head: sha1, behind: 1, updateTo: sha2})
	l, _ := newLander(f, nil)

	_, err := l.Land(context.Background(), req("o/r", 1, sha1))
	typ, _ := errTypeOf(t, err)
	require.Equal(t, "NoVerifier", typ)
	require.Empty(t, p.mergeCalls)
}

func TestLandFailureModes(t *testing.T) {
	tests := []struct {
		name     string
		pr       ghPR
		wantType string
	}{
		{"update-branch conflict", ghPR{head: sha1, behind: 1, updateCode: 422, updateBody: "merge conflict between base and head"}, "MergeConflict"},
		{"merge 405 conflict", ghPR{head: sha1, mergeQueue: []mergeReply{{405, "Pull Request is not mergeable: merge conflict"}}}, "MergeConflict"},
		{"base protection 405", ghPR{head: sha1, mergeQueue: []mergeReply{{405, "At least 1 approving review is required by reviewers with write access."}}}, "BaseProtection"},
		{"closed externally", ghPR{head: sha1, state: "closed"}, "PRClosed"},
		{"merged externally with other head", ghPR{head: sha2, merged: true, state: "closed"}, "MergedExternally"},
		{"head moved", ghPR{head: sha2}, "HeadMoved"},
		{"head moved at merge (409)", ghPR{head: sha1, mergeQueue: []mergeReply{{409, "Head branch was modified. Review and try the merge again."}}}, "HeadMoved"},
		{"required checks never pass", ghPR{head: sha1, mergeQueue: repeat(mergeReply{405, "Required status check \"verify\" is expected."}, 10000)}, "ChecksTimeout"},
		{"merge 422", ghPR{head: sha1, mergeQueue: []mergeReply{{422, "Validation Failed"}}}, "MergeRejected"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake(t)
			f.add("o/r", 1, tc.pr)
			l, _ := newLander(f, &fakeCI{passed: true})
			_, err := l.Land(context.Background(), req("o/r", 1, sha1))
			require.Error(t, err)
			typ, nonRetry := errTypeOf(t, err)
			require.Equal(t, tc.wantType, typ, err.Error())
			require.True(t, nonRetry, "a human decision is needed, retrying cannot help")
		})
	}
}

func repeat(r mergeReply, n int) []mergeReply {
	out := make([]mergeReply, n)
	for i := range out {
		out[i] = r
	}
	return out
}

func TestLandMergedByUsAlreadyIsIdempotent(t *testing.T) {
	f := newFake(t)
	f.add("o/r", 1, ghPR{head: sha1, merged: true, state: "closed"})
	l, _ := newLander(f, &fakeCI{passed: true})
	res, err := l.Land(context.Background(), req("o/r", 1, sha1))
	require.NoError(t, err)
	require.Equal(t, strings.Repeat("c", 40), res.MergeSHA)
}

func TestLandPollsPendingChecksThenMerges(t *testing.T) {
	f := newFake(t)
	p := f.add("o/r", 1, ghPR{head: sha1, mergeQueue: []mergeReply{
		{405, "Required status check \"verify\" is expected."}, {405, "Required status checks have not succeeded."},
	}})
	l, _ := newLander(f, &fakeCI{passed: true})
	_, err := l.Land(context.Background(), req("o/r", 1, sha1))
	require.NoError(t, err)
	require.Len(t, p.mergeCalls, 3)
}

func TestLandBaseMovedRebasesAndReverifies(t *testing.T) {
	f := newFake(t)
	p := f.add("o/r", 1, ghPR{head: sha1, updateTo: sha2, mergeQueue: []mergeReply{{409, "Base branch was modified. Review and try the merge again."}}})
	ci := &fakeCI{passed: true}
	l, _ := newLander(f, ci)
	p.onQueued = func(p *ghPR) { p.behind = 1 } // the base gained a commit under us
	res, err := l.Land(context.Background(), req("o/r", 1, sha1))
	require.NoError(t, err)
	require.Equal(t, 1, res.Rebases)
	require.Equal(t, sha2, res.LandedSHA)
	require.Equal(t, []string{sha2}, ci.calls)
}

func TestLandKillSwitchBeforeMerge(t *testing.T) {
	f := newFake(t)
	p := f.add("o/r", 1, ghPR{head: sha1})
	l, _ := newLander(f, &fakeCI{passed: true})
	l.Kill = killer{killed: true}
	_, err := l.Land(context.Background(), req("o/r", 1, sha1))
	typ, nonRetry := errTypeOf(t, err)
	require.Equal(t, "KillSwitch", typ)
	require.True(t, nonRetry)
	require.Empty(t, p.mergeCalls)
}

func TestLandBadRequests(t *testing.T) {
	l, _ := newLander(newFake(t), nil)
	for _, r := range []playbook.LandRequest{req("", 1, sha1), req("o/r", 0, sha1), req("o/r", 1, "abc")} {
		_, err := l.Land(context.Background(), r)
		_, nonRetry := errTypeOf(t, err)
		require.True(t, nonRetry)
	}
}

func TestLandHeartbeatsWhileQueued(t *testing.T) {
	f := newFake(t)
	f.add("o/r", 1, ghPR{head: sha1})
	l, _ := newLander(f, &fakeCI{passed: true})
	var beats atomic.Int32
	l.Heartbeat = func(context.Context) { beats.Add(1) }
	l.HeartbeatEvery = 5 * time.Millisecond
	lk := &MemLocker{}
	l.Locker = lk
	hold, err := lk.Acquire(context.Background(), "o/r")
	require.NoError(t, err)
	go func() { time.Sleep(60 * time.Millisecond); hold() }()

	res, err := l.Land(context.Background(), req("o/r", 1, sha1))
	require.NoError(t, err)
	require.GreaterOrEqual(t, beats.Load(), int32(3), "must heartbeat while waiting for the slot")
	require.GreaterOrEqual(t, res.SlotWaitMS, int64(40), "queue wait is reported")
}

func TestLandSlotTimeoutIsRetryable(t *testing.T) {
	f := newFake(t)
	f.add("o/r", 1, ghPR{head: sha1})
	l, _ := newLander(f, &fakeCI{passed: true})
	lk := &MemLocker{}
	l.Locker, l.SlotTimeout = lk, 20*time.Millisecond
	hold, _ := lk.Acquire(context.Background(), "o/r")
	defer hold()
	_, err := l.Land(context.Background(), req("o/r", 1, sha1))
	require.Error(t, err)
	var ae *temporal.ApplicationError
	require.False(t, errors.As(err, &ae), "a queue timeout is retryable")
}

func TestSameRepoLandsSerializeDifferentReposDoNot(t *testing.T) {
	f := newFake(t)
	f.mergeDelay = 40 * time.Millisecond
	f.add("o/a", 1, ghPR{head: sha1})
	f.add("o/a", 2, ghPR{head: sha2})
	f.add("o/b", 1, ghPR{head: sha1})
	l, _ := newLander(f, &fakeCI{passed: true})

	var wg sync.WaitGroup
	results := make([]playbook.LandResult, 3)
	for i, r := range []playbook.LandRequest{req("o/a", 1, sha1), req("o/a", 2, sha2), req("o/b", 1, sha1)} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := l.Land(context.Background(), r)
			require.NoError(t, err)
			results[i] = res
		}()
	}
	wg.Wait()
	require.Equal(t, 1, f.maxInMerge["o/a"], "two PRs of one repo must never merge at once")
	require.Equal(t, 1, f.maxInMerge["o/b"])
	require.Equal(t, 2, f.maxAll, "different repos land in parallel")
	waited := results[0].SlotWaitMS + results[1].SlotWaitMS
	require.GreaterOrEqual(t, waited, int64(30), "the second PR of o/a reports the queue wait")
	require.Less(t, results[2].SlotWaitMS, int64(30), "o/b did not queue behind o/a")
}

func TestMemLockerContextCancel(t *testing.T) {
	lk := &MemLocker{}
	rel, err := lk.Acquire(context.Background(), "k")
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	_, err = lk.Acquire(ctx, "K") // keys are case-insensitive like repo names
	require.ErrorIs(t, err, context.DeadlineExceeded)
	rel()
	rel() // idempotent
	rel2, err := lk.Acquire(context.Background(), "k")
	require.NoError(t, err)
	rel2()
}

// spec: S68-1
func TestUpdatedRequiredChecks(t *testing.T) {
	f := newFake(t)
	f.red = true
	f.add("o/r", 1, ghPR{head: sha1, behind: 1, updateTo: sha2, mergeQueue: []mergeReply{{405, "Required status checks have not succeeded."}}})
	l, _ := newLander(f, &fakeCI{passed: true})
	_, err := l.Land(context.Background(), req("o/r", 1, sha1))
	var ae *temporal.ApplicationError
	require.ErrorAs(t, err, &ae)
	require.Equal(t, playbook.ChecksRedAfterUpdate, ae.Type())
	var ch playbook.ChecksResult
	require.NoError(t, ae.Details(&ch))
	require.Equal(t, sha2, ch.HeadSHA)
	require.Equal(t, []string{"gh:verify"}, ch.Failures)
}

// spec: S68-3
func TestUpdatedCheckMismatchIsNotFixable(t *testing.T) {
	f := newFake(t)
	p := f.add("o/r", 1, ghPR{head: sha1, behind: 1, updateTo: sha2})
	l, _ := newLander(f, &fakeCI{wrongHead: true})
	_, err := l.Land(context.Background(), req("o/r", 1, sha1))
	var ae *temporal.ApplicationError
	require.ErrorAs(t, err, &ae)
	require.Equal(t, "HeadMismatch", ae.Type())
	require.Empty(t, p.mergeCalls)
}

// spec: S68-3
// spec: S68-5
func TestUpdatedPendingRequiredWithOptionalFailure(t *testing.T) {
	f := newFake(t)
	f.optional = true
	p := f.add("o/r", 1, ghPR{head: sha1, behind: 1, updateTo: sha2, mergeQueue: []mergeReply{{405, "Required status check \"verify\" is expected."}}})
	l, _ := newLander(f, &fakeCI{passed: true})
	_, err := l.Land(context.Background(), req("o/r", 1, sha1))
	require.NoError(t, err)
	require.Equal(t, []string{sha2, sha2}, p.mergeCalls)
}

// spec: S68-3
func TestUnknownRequiredStatusTimesOut(t *testing.T) {
	f := newFake(t)
	f.red, f.unknown = true, true
	f.add("o/r", 1, ghPR{head: sha1, behind: 1, updateTo: sha2, mergeQueue: repeat(mergeReply{405, "Required status checks have not succeeded."}, 10000)})
	l, _ := newLander(f, &fakeCI{passed: true})
	_, err := l.Land(context.Background(), req("o/r", 1, sha1))
	var ae *temporal.ApplicationError
	require.ErrorAs(t, err, &ae)
	require.Equal(t, "ChecksTimeout", ae.Type())
}
