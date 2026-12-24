package lander

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	"github.com/tmorais/software-factory/internal/killswitch"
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

	mu *sync.Mutex // the fake's lock; guards the recorded fields above for test-side reads

	pendingUpdate bool
	lagLeft       int
	updateCalls   int
	mergeCalls    []string    // the sha precondition of each merge call
	puts          []putRecord // every PUT the lander issued, in order, with its decoded body
	loseMergeResp bool        // apply the next merge, then drop the connection (lost response)
}

// putRecord is one PUT request the fake received (S111-1, S111-2).
type putRecord struct {
	path string
	body map[string]any
}

// putsSnap, calls and updates read the fake's recorded state under its lock,
// because the HTTP handler goroutine writes them.
func (p *ghPR) putsSnap() []putRecord {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]putRecord(nil), p.puts...)
}

func (p *ghPR) calls() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.mergeCalls...)
}

func (p *ghPR) updates() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.updateCalls
}

func (p *ghPR) mergePuts() (n int) {
	for _, r := range p.putsSnap() {
		if strings.HasSuffix(r.path, "/merge") {
			n++
		}
	}
	return n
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

	// onCompare runs (locked) before each compare is answered; a non-nil reply replaces the answer.
	onCompare func() *mergeReply

	// limit, when set and true for a request, answers it with a secondary rate limit.
	limit func(*http.Request) bool
	// tooMany answers a request with a 429 that names no wait.
	tooMany func(*http.Request) bool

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
	p.mu = &f.mu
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
	if f.limit != nil && f.limit(r) {
		rep := limitedMerge()[0]
		f.reply(w, rep.code, rep.body)
		return
	}
	if f.tooMany != nil && f.tooMany(r) {
		f.reply(w, http.StatusTooManyRequests, "slow down")
		return
	}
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
		if f.onCompare != nil {
			if rep := f.onCompare(); rep != nil {
				f.reply(w, rep.code, rep.body)
				return
			}
		}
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
		if r.Method == http.MethodPut {
			var raw map[string]any
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &raw)
			r.Body = io.NopCloser(bytes.NewReader(b))
			p.puts = append(p.puts, putRecord{path: r.URL.Path, body: raw})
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
			lose := p.loseMergeResp
			p.loseMergeResp = false
			f.mu.Unlock()
			if lose {
				conn, _, _ := w.(http.Hijacker).Hijack()
				_ = conn.Close() // GitHub applied the squash; the answer never arrived
				return
			}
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
	require.Equal(t, []string{sha1}, p.calls(), "merge must carry the verified sha")
	require.Zero(t, p.updates(), "up to date: no update-branch")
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
	require.Equal(t, []string{sha2}, p.calls())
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
	require.Empty(t, p.calls())
	require.Equal(t, "ChecksRedAfterUpdate", (*ms)[0].Outcome)
}

func TestLandWithoutVerifierRefusesChangedHead(t *testing.T) {
	f := newFake(t)
	p := f.add("o/r", 1, ghPR{head: sha1, behind: 1, updateTo: sha2})
	l, _ := newLander(f, nil)

	_, err := l.Land(context.Background(), req("o/r", 1, sha1))
	typ, _ := errTypeOf(t, err)
	require.Equal(t, "NoVerifier", typ)
	require.Empty(t, p.calls())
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
	require.Len(t, p.calls(), 3)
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

// spec: S49-5
// spec: S114-5
func TestLandKillSwitchBeforeMerge(t *testing.T) {
	f := newFake(t)
	p := f.add("o/r", 1, ghPR{head: sha1})
	l, _ := newLander(f, &fakeCI{passed: true})
	l.Kill = killer{killed: true}
	_, err := l.Land(context.Background(), req("o/r", 1, sha1))
	typ, nonRetry := errTypeOf(t, err)
	require.Equal(t, "KillSwitch", typ)
	require.True(t, nonRetry)
	require.Empty(t, p.calls())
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

// flagKill is a Checker whose verdict a test can flip between merge attempts.
type flagKill struct {
	on  atomic.Bool
	err error
}

func (k *flagKill) Killed(context.Context, string) (bool, string, error) {
	if k.err != nil {
		return true, "flag factory-kill-global unreadable (fail-closed)", k.err
	}
	return k.on.Load(), "flag factory-kill-global is on", nil
}

func selfReq(n int, sha string) playbook.LandRequest {
	r := req(killswitch.DefaultSelfRepo, n, sha)
	r.Approver = "reviewer"
	r.Decision = &playbook.DecisionEvidence{Approve: true, By: r.Approver, HeadSHA: sha, ProofRef: strings.Repeat("d", 64)}
	return r
}

func mergeShas(p *ghPR) (out []any) {
	for _, r := range p.putsSnap() {
		if strings.HasSuffix(r.path, "/merge") {
			out = append(out, r.body["sha"])
		}
	}
	return out
}

// spec: S111-1
// spec: S163-1
func TestPinnedMergeRetry(t *testing.T) {
	ctx := context.Background()
	t.Run("pending then pass pins every request", func(t *testing.T) {
		f := newFake(t)
		p := f.add("o/r", 1, ghPR{head: sha1, mergeQueue: []mergeReply{
			{405, "Required status check \"verify\" is expected."}, {405, "Required status checks have not succeeded."},
		}})
		l, _ := newLander(f, &fakeCI{passed: true})
		res, err := l.Land(ctx, req("o/r", 1, sha1))
		require.NoError(t, err)
		require.Equal(t, []any{sha1, sha1, sha1}, mergeShas(p))
		for _, r := range p.putsSnap() {
			require.Equal(t, "squash", r.body["merge_method"])
		}
		require.Equal(t, sha1, res.LandedSHA)
		require.NotEmpty(t, res.MergeSHA)
	})
	t.Run("push before entry causes zero PUTs", func(t *testing.T) {
		f := newFake(t)
		p := f.add("o/r", 1, ghPR{head: sha2})
		l, _ := newLander(f, &fakeCI{passed: true})
		_, err := l.Land(ctx, req("o/r", 1, sha1))
		typ, nonRetry := errTypeOf(t, err)
		require.Equal(t, "HeadMoved", typ)
		require.True(t, nonRetry)
		require.Empty(t, p.putsSnap())
	})
	t.Run("head conflict ends HeadMoved without trying the new head", func(t *testing.T) {
		f := newFake(t)
		p := f.add("o/r", 1, ghPR{head: sha1, mergeQueue: []mergeReply{{409, "Head branch was modified. Review and try the merge again."}}})
		l, _ := newLander(f, &fakeCI{passed: true})
		_, err := l.Land(ctx, req("o/r", 1, sha1))
		typ, nonRetry := errTypeOf(t, err)
		require.Equal(t, "HeadMoved", typ)
		require.True(t, nonRetry)
		require.Equal(t, []any{sha1}, mergeShas(p))
	})
	t.Run("lost response then retry reconciles without another PUT and reuses the slot", func(t *testing.T) {
		f := newFake(t)
		p := f.add("o/r", 1, ghPR{head: sha1, loseMergeResp: true})
		l, _ := newLander(f, &fakeCI{passed: true})
		_, err := l.Land(ctx, req("o/r", 1, sha1))
		require.Error(t, err)
		require.Equal(t, 1, p.mergePuts())
		res, err := l.Land(ctx, req("o/r", 1, sha1)) // same Locker: the first Land must have released it
		require.NoError(t, err)
		require.Equal(t, 1, p.mergePuts(), "reconcile must not PUT again")
		require.Equal(t, sha1, res.LandedSHA)
		require.Equal(t, strings.Repeat("c", 40), res.MergeSHA)
	})
	t.Run("merged at another head or without a squash sha fails", func(t *testing.T) {
		f := newFake(t)
		other := f.add("o/r", 1, ghPR{head: sha2, merged: true})
		l, _ := newLander(f, &fakeCI{passed: true})
		_, err := l.Land(ctx, req("o/r", 1, sha1))
		typ, nonRetry := errTypeOf(t, err)
		require.Equal(t, "MergedExternally", typ)
		require.True(t, nonRetry)
		require.Empty(t, other.putsSnap())

		noSHA := f.add("o/r", 2, ghPR{head: sha1, merged: true})
		noSHA.mergeSHA = ""
		_, err = l.Land(ctx, req("o/r", 2, sha1))
		typ, _ = errTypeOf(t, err)
		require.Equal(t, "MergedExternally", typ)
		require.Empty(t, noSHA.putsSnap())
	})
	t.Run("merged response without a squash sha is not success", func(t *testing.T) {
		f := newFake(t)
		p := f.add("o/r", 1, ghPR{head: sha1, mergeSHA: "x"})
		p.mergeSHA = ""
		l, _ := newLander(f, &fakeCI{passed: true})
		res, err := l.Land(ctx, req("o/r", 1, sha1))
		require.Error(t, err)
		require.Empty(t, res.MergeSHA)
		require.Equal(t, 1, p.mergePuts())
	})
}

// spec: S111-2
// spec: S163-2
func TestKillBeforeEachMerge(t *testing.T) {
	ctx := context.Background()
	pending := []mergeReply{{405, "Required status check \"verify\" is expected."}, {405, "Required status check \"verify\" is expected."}}

	t.Run("flag flipped while polling stops before the next PUT", func(t *testing.T) {
		f := newFake(t)
		p := f.add("o/r", 1, ghPR{head: sha1, mergeQueue: pending})
		k := &flagKill{}
		p.onQueued = func(*ghPR) { k.on.Store(true) }
		l, _ := newLander(f, &fakeCI{passed: true})
		l.Kill = k
		_, err := l.Land(ctx, req("o/r", 1, sha1))
		typ, nonRetry := errTypeOf(t, err)
		require.Equal(t, "KillSwitch", typ)
		require.True(t, nonRetry)
		require.ErrorContains(t, err, "factory-kill-global")
		require.Equal(t, 1, p.mergePuts(), "exactly the PUT before the flip")
	})
	t.Run("kill before update-branch writes nothing", func(t *testing.T) {
		f := newFake(t)
		p := f.add("o/r", 1, ghPR{head: sha1, behind: 1, updateTo: sha2})
		l, _ := newLander(f, &fakeCI{passed: true})
		l.Kill = killswitch.Static{Global: true}
		_, err := l.Land(ctx, req("o/r", 1, sha1))
		typ, _ := errTypeOf(t, err)
		require.Equal(t, "KillSwitch", typ)
		require.Empty(t, p.putsSnap())
	})
	t.Run("evaluation error fails closed before the first PUT", func(t *testing.T) {
		f := newFake(t)
		p := f.add("o/r", 1, ghPR{head: sha1})
		l, _ := newLander(f, &fakeCI{passed: true})
		l.Kill = &flagKill{err: errors.New("flagd down")}
		_, err := l.Land(ctx, req("o/r", 1, sha1))
		typ, nonRetry := errTypeOf(t, err)
		require.Equal(t, "KillSwitch", typ)
		require.True(t, nonRetry)
		require.Empty(t, p.putsSnap())
	})
	t.Run("class kill", func(t *testing.T) {
		f := newFake(t)
		p := f.add("o/r", 1, ghPR{head: sha1})
		l, _ := newLander(f, &fakeCI{passed: true})
		l.Kill = killswitch.Static{Classes: map[string]bool{"bugfix": true}}
		_, err := l.Land(ctx, req("o/r", 1, sha1))
		typ, _ := errTypeOf(t, err)
		require.Equal(t, "KillSwitch", typ)
		require.ErrorContains(t, err, "factory-kill-bugfix")
		require.Empty(t, p.putsSnap())
	})
	t.Run("self kill stops a self Work Order, not another repository", func(t *testing.T) {
		f := newFake(t)
		self := f.add(killswitch.DefaultSelfRepo, 1, ghPR{head: sha1})
		other := f.add("o/r", 1, ghPR{head: sha1})
		l, _ := newLander(f, &fakeCI{passed: true})
		l.Kill = killswitch.Static{SelfHosting: true}
		_, err := l.Land(ctx, selfReq(1, sha1))
		typ, nonRetry := errTypeOf(t, err)
		require.Equal(t, "KillSwitch", typ)
		require.True(t, nonRetry)
		require.ErrorContains(t, err, killswitch.SelfHostingFlag)
		require.Empty(t, self.putsSnap())
		_, err = l.Land(ctx, req("o/r", 1, sha1))
		require.NoError(t, err)
		require.Equal(t, 1, other.mergePuts())
	})
	t.Run("healthy self checker lands a self Work Order", func(t *testing.T) {
		f := newFake(t)
		self := f.add(killswitch.DefaultSelfRepo, 1, ghPR{head: sha1})
		l, _ := newLander(f, &fakeCI{passed: true})
		l.Kill = killswitch.Static{}
		_, err := l.Land(ctx, selfReq(1, sha1))
		require.NoError(t, err)
		require.Equal(t, 1, self.mergePuts())
	})
	t.Run("self Work Order without a self checker fails closed", func(t *testing.T) {
		f := newFake(t)
		self := f.add(killswitch.DefaultSelfRepo, 1, ghPR{head: sha1})
		l, _ := newLander(f, &fakeCI{passed: true})
		for _, k := range []killswitch.Checker{nil, killer{}} {
			l.Kill = k
			_, err := l.Land(ctx, selfReq(1, sha1))
			typ, nonRetry := errTypeOf(t, err)
			require.Equal(t, "KillSwitch", typ)
			require.True(t, nonRetry)
			require.Empty(t, self.putsSnap())
		}
	})
	t.Run("slot is released after a kill", func(t *testing.T) {
		f := newFake(t)
		f.add("o/r", 1, ghPR{head: sha1})
		l, _ := newLander(f, &fakeCI{passed: true})
		l.Kill = killswitch.Static{Global: true}
		_, err := l.Land(ctx, req("o/r", 1, sha1))
		require.Error(t, err)
		l.Kill = killswitch.Static{}
		_, err = l.Land(ctx, req("o/r", 1, sha1))
		require.NoError(t, err)
	})
}

// spec: S111-2
// spec: S163-2
func TestProtectionStopsMerge(t *testing.T) {
	f := newFake(t)
	p := f.add("o/r", 1, ghPR{head: sha1, mergeQueue: []mergeReply{
		{405, "Pull request is not mergeable: 1 approving review is required by reviewers with write access."},
	}})
	l, _ := newLander(f, &fakeCI{passed: true})
	_, err := l.Land(context.Background(), req("o/r", 1, sha1))
	typ, nonRetry := errTypeOf(t, err)
	require.Equal(t, "BaseProtection", typ)
	require.True(t, nonRetry)
	require.Equal(t, 1, p.mergePuts(), "no retry, bypass or fix")
	require.Zero(t, p.updates())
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
	require.Empty(t, p.calls())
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
	require.Equal(t, []string{sha2, sha2}, p.calls())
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

// spec: S111-3
// spec: S164-1
func TestLandingEvidence(t *testing.T) {
	f := newFake(t)
	p := f.add(killswitch.DefaultSelfRepo, 1, ghPR{head: sha1})
	l, _ := newLander(f, &fakeCI{passed: true})
	l.Kill = killswitch.Static{}
	for _, merged := range []bool{false, true} {
		if merged {
			res, err := l.Land(t.Context(), selfReq(1, sha1))
			require.NoError(t, err)
			require.Equal(t, sha1, res.LandedSHA)
			require.NotEqual(t, sha1, res.MergeSHA)
		}
		for _, change := range []func(*playbook.LandRequest){
			func(r *playbook.LandRequest) { r.Decision = nil },
			func(r *playbook.LandRequest) { r.Decision.Approve = false },
			func(r *playbook.LandRequest) { r.Decision.HeadSHA = sha2 },
			func(r *playbook.LandRequest) { r.Decision.By = "other" },
			func(r *playbook.LandRequest) { r.Decision.ProofRef = "bad" },
		} {
			r := selfReq(1, sha1)
			change(&r)
			_, err := l.Land(t.Context(), r)
			typ, nr := errTypeOf(t, err)
			require.True(t, nr)
			require.Equal(t, "InvalidDecision", typ)
		}
		if !merged {
			require.Empty(t, p.putsSnap())
		}
	}
	require.Equal(t, []any{sha1}, mergeShas(p))
}

// spec: S111-4
// spec: S164-2
// spec: S49-13
// spec: S114-13
// spec: S49-9
// spec: S114-9
func TestUpdatedHeadNeedsApproval(t *testing.T) {
	t.Run("concurrent push", func(t *testing.T) {
		f := newFake(t)
		p := f.add(killswitch.DefaultSelfRepo, 1, ghPR{head: sha2})
		l, _ := newLander(f, &fakeCI{passed: true})
		l.Kill = killswitch.Static{}
		_, err := l.Land(t.Context(), selfReq(1, sha1))
		typ, nr := errTypeOf(t, err)
		require.True(t, nr)
		require.Equal(t, "HeadMoved", typ)
		require.Empty(t, p.putsSnap())
	})
	t.Run("other repo", func(t *testing.T) {
		f := newFake(t)
		p := f.add("o/r", 1, ghPR{head: sha1, behind: 1, updateTo: sha2})
		l, _ := newLander(f, &fakeCI{passed: true})
		_, err := l.Land(t.Context(), req("o/r", 1, sha1))
		require.NoError(t, err)
		require.Equal(t, []any{sha2}, mergeShas(p))
	})
	for _, late := range []bool{false, true} {
		t.Run(fmt.Sprintf("late=%t", late), func(t *testing.T) {
			f := newFake(t)
			pr := ghPR{head: sha1, behind: 1, updateTo: sha2}
			if late {
				pr.behind = 0
				pr.mergeQueue = []mergeReply{{409, "Base branch was modified. Review and try the merge again."}}
				pr.onQueued = func(p *ghPR) { p.behind = 1 }
			}
			p := f.add(killswitch.DefaultSelfRepo, 1, pr)
			ci := &fakeCI{passed: true}
			l, _ := newLander(f, ci)
			l.Kill = killswitch.Static{}
			l.SlotTimeout = time.Second
			for range 2 {
				_, err := l.Land(t.Context(), selfReq(1, sha1))
				typ, nr := errTypeOf(t, err)
				require.True(t, nr)
				require.Equal(t, "HeadMoved", typ)
			}
			require.Equal(t, []string{sha2}, ci.calls)
			puts := p.putsSnap()
			require.Equal(t, sha1, puts[len(puts)-1].body["expected_head_sha"])
			require.Equal(t, 1, p.updates())
			if late {
				require.Equal(t, []any{sha1}, mergeShas(p))
			} else {
				require.Empty(t, mergeShas(p))
			}
			res, err := l.Land(t.Context(), selfReq(1, sha2))
			require.NoError(t, err)
			require.Equal(t, sha2, res.LandedSHA)
		})
	}
}

// limitedMerge queues one rate-limited answer to the merge PUT.
func limitedMerge() []mergeReply {
	return []mergeReply{{403, "You have exceeded a secondary rate limit."}}
}

// requireDelayed asserts what Temporal records for a rate limit: retryable, with the delay.
func requireDelayed(t *testing.T, err error) {
	t.Helper()
	info := temporal.GetDefaultFailureConverter().ErrorToFailure(err).GetApplicationFailureInfo()
	require.Equal(t, forge.RateLimitedType, info.GetType(), "%v", err)
	require.False(t, info.GetNonRetryable())
	require.Positive(t, info.GetNextRetryDelay().AsDuration())
}

// spec: S292-5
// spec: S292-6
// spec: S292-9
// spec: S292-10
func TestRateLimitedMerge(t *testing.T) {
	long := func(t *testing.T) context.Context {
		ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
		t.Cleanup(cancel)
		return ctx
	}
	setup := func(t *testing.T, during func()) (*ghPR, *Lander) {
		f := newFake(t)
		p := f.add("o/r", 1, ghPR{head: sha1, mergeQueue: limitedMerge()})
		l, _ := newLander(f, &fakeCI{passed: true})
		l.Wait = func(context.Context, time.Duration) error { during(); return nil }
		return p, l
	}
	t.Run("waited out, merged once", func(t *testing.T) {
		waits := 0
		p, l := setup(t, func() { waits++ })
		res, err := l.Land(long(t), req("o/r", 1, sha1))
		require.NoError(t, err)
		require.Equal(t, sha1, res.LandedSHA)
		require.Equal(t, 1, waits)
		require.Equal(t, []any{sha1, sha1}, mergeShas(p), "one rejected PUT, one applied")
		require.True(t, p.merged)
	})
	t.Run("too long for the deadline, the activity retry merges once", func(t *testing.T) {
		p, l := setup(t, func() { t.Fatal("must not wait") })
		_, err := l.Land(context.Background(), req("o/r", 1, sha1))
		requireDelayed(t, err) // not BaseProtection
		require.False(t, p.merged)

		res, err := l.Land(context.Background(), req("o/r", 1, sha1))
		require.NoError(t, err)
		require.Equal(t, sha1, res.LandedSHA)
		require.Len(t, mergeShas(p), 2)
	})
	t.Run("heartbeats continue while waiting", func(t *testing.T) {
		ctx := long(t)
		beats := make(chan struct{})
		_, l := setup(t, nil)
		l.HeartbeatEvery = time.Millisecond
		l.Heartbeat = func(context.Context) {
			select {
			case beats <- struct{}{}: // delivered only while the wait below is receiving
			default:
			}
		}
		beatDuringWait := false
		l.Wait = func(context.Context, time.Duration) error {
			select {
			case <-beats:
				beatDuringWait = true
			case <-time.After(5 * time.Second):
			}
			return nil
		}
		_, err := l.Land(ctx, req("o/r", 1, sha1))
		require.NoError(t, err)
		require.True(t, beatDuringWait)
	})
	t.Run("rate limit from re-verification reaches Temporal", func(t *testing.T) {
		f := newFake(t)
		f.add("o/r", 1, ghPR{head: sha1, behind: 1})
		limited := temporal.NewApplicationErrorWithOptions("limited", forge.RateLimitedType,
			temporal.ApplicationErrorOptions{NextRetryDelay: time.Minute})
		l, _ := newLander(f, &fakeCI{err: limited})
		_, err := l.Land(long(t), req("o/r", 1, sha1))
		requireDelayed(t, err)
	})
	// spec: S292-15
	t.Run("the slot is held through the wait", func(t *testing.T) {
		var l *Lander
		waited := false
		_, l = setup(t, func() {
			waited = true
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
			defer cancel()
			_, err := l.Locker.Acquire(ctx, "o/r")
			require.ErrorIs(t, err, context.DeadlineExceeded)
		})
		_, err := l.Land(long(t), req("o/r", 1, sha1))
		require.NoError(t, err)
		require.True(t, waited)
	})
	t.Run("kill switch turned on during the wait", func(t *testing.T) {
		kill := &flagKill{}
		p, l := setup(t, func() { kill.on.Store(true) })
		l.Kill = kill
		_, err := l.Land(long(t), req("o/r", 1, sha1))
		typ, _ := errTypeOf(t, err)
		require.Equal(t, "KillSwitch", typ)
		require.Len(t, mergeShas(p), 1, "no second PUT")
		require.False(t, p.merged)
	})
}

// spec: S292-11
func TestBaseIsCheckedAgainAfterARateLimitedMerge(t *testing.T) {
	// setup rate limits the first merge PUT and runs during inside the wait, holding the fake's lock.
	setup := func(t *testing.T, repo string, during func(f *ghFake, p *ghPR)) (context.Context, *ghFake, *ghPR, *fakeCI, *Lander) {
		f := newFake(t)
		p := f.add(repo, 1, ghPR{head: sha1, updateTo: sha2, mergeQueue: limitedMerge()})
		ci := &fakeCI{passed: true}
		l, _ := newLander(f, ci)
		var once sync.Once
		l.Wait = func(context.Context, time.Duration) error {
			once.Do(func() {
				f.mu.Lock()
				defer f.mu.Unlock()
				during(f, p)
			})
			return nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
		t.Cleanup(cancel)
		return ctx, f, p, ci, l
	}
	baseMoves := func(_ *ghFake, p *ghPR) { p.behind = 1 }

	t.Run("moved base is updated, reverified and merged once", func(t *testing.T) {
		ctx, _, p, ci, l := setup(t, "o/r", baseMoves)
		res, err := l.Land(ctx, req("o/r", 1, sha1))
		require.NoError(t, err)
		require.Equal(t, []any{sha1, sha2}, mergeShas(p), "the old head is not resent")
		require.Equal(t, 1, p.updateCalls)
		require.Equal(t, []string{sha2}, ci.calls)
		require.Equal(t, sha2, res.LandedSHA)
	})
	t.Run("unmoved base is merged once", func(t *testing.T) {
		compares := 0
		ctx, _, p, ci, l := setup(t, "o/r", func(f *ghFake, _ *ghPR) {
			f.onCompare = func() *mergeReply { compares++; return nil }
		})
		_, err := l.Land(ctx, req("o/r", 1, sha1))
		require.NoError(t, err)
		require.Equal(t, 1, compares, "the base is checked before the resend")
		require.Equal(t, []any{sha1, sha1}, mergeShas(p))
		require.Zero(t, p.updateCalls)
		require.Empty(t, ci.calls)
	})
	t.Run("kill switch turned on during the base check", func(t *testing.T) {
		kill := &flagKill{}
		ctx, _, p, _, l := setup(t, "o/r", func(f *ghFake, _ *ghPR) {
			f.onCompare = func() *mergeReply { kill.on.Store(true); return nil }
		})
		l.Kill = kill
		_, err := l.Land(ctx, req("o/r", 1, sha1))
		typ, _ := errTypeOf(t, err)
		require.Equal(t, "KillSwitch", typ)
		require.Len(t, mergeShas(p), 1, "no second PUT")
	})
	t.Run("rate-limited base check keeps its delay", func(t *testing.T) {
		ctx, _, p, _, l := setup(t, "o/r", func(f *ghFake, _ *ghPR) {
			f.onCompare = func() *mergeReply { return &limitedMerge()[0] }
		})
		_, err := l.Land(ctx, req("o/r", 1, sha1))
		requireDelayed(t, err)
		require.Len(t, mergeShas(p), 1, "no second PUT")
	})
	// 422 and 409 on the merge PUT mean something else; from the base check they keep their own type.
	for _, code := range []int{http.StatusConflict, http.StatusUnprocessableEntity, http.StatusInternalServerError} {
		t.Run(fmt.Sprintf("base check answers %d", code), func(t *testing.T) {
			ctx, _, p, _, l := setup(t, "o/r", func(f *ghFake, _ *ghPR) {
				f.onCompare = func() *mergeReply { return &mergeReply{code, "compare failed"} }
			})
			_, err := l.Land(ctx, req("o/r", 1, sha1))
			var he *forge.HTTPError
			require.ErrorAs(t, err, &he)
			require.Equal(t, code, he.Status)
			require.Contains(t, he.Path, "/compare/")
			var ae *temporal.ApplicationError
			if errors.As(err, &ae) {
				require.Equal(t, "GitHubClientError", ae.Type())
			}
			require.Len(t, mergeShas(p), 1, "no second PUT")
		})
	}
	t.Run("self-hosted landing with a moved base needs fresh approval", func(t *testing.T) {
		ctx, _, p, _, l := setup(t, killswitch.DefaultSelfRepo, baseMoves)
		l.Kill = killswitch.Static{}
		_, err := l.Land(ctx, selfReq(1, sha1))
		typ, _ := errTypeOf(t, err)
		require.Equal(t, "HeadMoved", typ)
		require.Equal(t, []any{sha1}, mergeShas(p))
		require.False(t, p.merged)
	})
}

// The reads that explain a 405 must not turn a rate limit into ChecksTimeout.
//
// spec: S292-14
func TestRateLimitedReadsAfterARefusedMergeStayRetryable(t *testing.T) {
	refused := []mergeReply{{405, "Required status check is expected."}}
	for _, tc := range []struct {
		name, suffix string
		behind       int
	}{
		{"check runs", "/check-runs", 0},
		{"required checks on the updated head", "/graphql", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake(t)
			f.red = true
			p := f.add("o/r", 1, ghPR{head: sha1, behind: tc.behind, updateTo: sha2, mergeQueue: refused})
			f.limit = func(r *http.Request) bool { return strings.HasSuffix(r.URL.Path, tc.suffix) }
			l, _ := newLander(f, &fakeCI{passed: true})
			_, err := l.Land(context.Background(), req("o/r", 1, sha1))
			requireDelayed(t, err)
			require.Len(t, p.calls(), 1, "not polled again")
		})
	}
}

// A wait spent on the check-runs read must not by itself use up ChecksTimeout.
//
// spec: S292-16
func TestRateLimitWaitAfterARefusedMergeIsFollowedByAnotherAttempt(t *testing.T) {
	f := newFake(t)
	p := f.add("o/r", 1, ghPR{head: sha1, mergeQueue: []mergeReply{{405, "Required status check is expected."}}})
	limited := false
	f.limit = func(r *http.Request) bool {
		hit := !limited && strings.HasSuffix(r.URL.Path, "/check-runs")
		limited = limited || hit
		return hit
	}
	l, _ := newLander(f, &fakeCI{passed: true})
	l.ChecksTimeout = 200 * time.Millisecond
	l.Wait = func(context.Context, time.Duration) error { time.Sleep(2 * l.ChecksTimeout); return nil }
	ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
	defer cancel()

	res, err := l.Land(ctx, req("o/r", 1, sha1))
	require.NoError(t, err)
	require.Equal(t, sha1, res.LandedSHA)
	require.Len(t, p.calls(), 2)
}

// A 429 that names no wait is not waited out, so the polling after a 405 reads again.
//
// spec: S292-14
func TestBareTooManyRequestsAfterARefusedMergeIsPolledAgain(t *testing.T) {
	for _, tc := range []struct {
		name, suffix string
		behind       int
		head         string
	}{
		{"check runs", "/check-runs", 0, sha1},
		{"required checks on the updated head", "/graphql", 1, sha2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake(t)
			f.optional = tc.behind > 0 // the red check on the updated head is not a required one
			p := f.add("o/r", 1, ghPR{head: sha1, behind: tc.behind, updateTo: sha2,
				mergeQueue: []mergeReply{{405, "Required status check is expected."}}})
			limited := false
			f.tooMany = func(r *http.Request) bool {
				hit := !limited && strings.HasSuffix(r.URL.Path, tc.suffix)
				limited = limited || hit
				return hit
			}
			l, _ := newLander(f, &fakeCI{passed: true})
			res, err := l.Land(context.Background(), req("o/r", 1, sha1))
			require.NoError(t, err)
			require.True(t, limited)
			require.Equal(t, tc.head, res.LandedSHA)
			require.Len(t, p.calls(), 2)
		})
	}
}
