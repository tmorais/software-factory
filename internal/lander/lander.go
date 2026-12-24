// Package lander is the factory's serial merge queue (ADR-0014 step 6; ADR-0004, ADR-0008).
//
// Land takes one per-repo slot, then: update the PR branch from its base, re-verify when that
// produced a new head SHA, and squash-merge pinned to the verified SHA. GitHub's native merge
// queue needs Enterprise Cloud on private repos, so this queue sits behind the same
// playbook.Lander port and the native queue stays a future `aws` adapter.
//
// Fail closed: a SHA the factory did not verify is never merged. Anything the Lander cannot
// decide on its own (conflict, closed PR, moved head, protection rule, red checks, kill switch)
// is a non-retryable error that fails the Work Order with the PR left open for a human.
package lander

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"go.temporal.io/sdk/temporal"

	"github.com/tmorais/software-factory/internal/forge"
	"github.com/tmorais/software-factory/internal/killswitch"
	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/queueview"
)

// Metrics describes one Land call (ADR-0004 capacity SLOs: queue wait, land time).
type Metrics struct {
	WorkOrderID string
	Repo        string
	PR          int
	SlotWait    time.Duration // waiting for the per-repo slot
	Total       time.Duration // whole call, wait included
	Updated     bool          // base was merged into the PR branch
	Rebases     int           // extra update rounds after the first (base moved under us)
	Outcome     string        // landed | error type
}

// Lander implements playbook.Lander against the GitHub REST API.
type Lander struct {
	GitHubAPI string
	Tokens    forge.TokenSource
	HTTP      *http.Client

	// CI re-verifies the new head when update-branch changed it. Required: without it a changed
	// SHA cannot be verified, so Land refuses to merge it.
	CI playbook.CI
	// Locker is the per-repo slot; nil means an in-process MemLocker.
	Locker Locker
	// Kill is re-checked right before the merge, because queueing and CI can take minutes
	// after the workflow's own check. Nil skips it (tests).
	Kill killswitch.Checker
	// Queue, when set, records who holds and who waits for each slot, for the read-only queue
	// view (ADR-0015). It never affects landing order. Nil skips it.
	Queue *queueview.Tracker

	Log *slog.Logger
	// Observe receives one Metrics per Land call. Default: a slog line. Step 11 plugs the OTel
	// histograms (factory.lander.slot_wait, factory.lander.land_duration) in here.
	Observe func(context.Context, Metrics)

	Heartbeat      func(context.Context) // nil: activity.RecordHeartbeat
	HeartbeatEvery time.Duration
	Wait           func(context.Context, time.Duration) error // rate-limit wait; nil: a real timer

	SlotTimeout   time.Duration // max wait for the slot; default 30m (ADR-0004 p90 threshold)
	UpdateTimeout time.Duration // wait for GitHub's async update-branch; default 2m
	ChecksTimeout time.Duration // wait for required checks before merge; default 20m
	PollEvery     time.Duration // default 5s
	MaxRounds     int           // update+merge rounds when base keeps moving; default 3
}

var _ playbook.Lander = (*Lander)(nil)

var (
	fullSHA        = regexp.MustCompile(`^[0-9a-f]{40}$`)
	errBaseMoved   = errors.New("base branch was modified")
	locker         = &MemLocker{}
	conflictHint   = regexp.MustCompile(`(?i)conflict`)
	statusCheckHit = regexp.MustCompile(`(?i)status check`)
)

// Land implements playbook.Lander.
func (l *Lander) Land(ctx context.Context, req playbook.LandRequest) (res playbook.LandResult, err error) {
	repo := req.WorkOrder.Target.Repo
	if repo == "" || req.PRNumber <= 0 {
		return res, forge.NonRetryable("BadLandRequest", fmt.Errorf("land needs a repo and a PR number, got %q #%d", repo, req.PRNumber))
	}
	if !fullSHA.MatchString(req.HeadSHA) {
		return res, forge.NonRetryable("BadSHA", fmt.Errorf("head sha %q is not a full commit id", req.HeadSHA))
	}
	self := strings.EqualFold(repo, killswitch.DefaultSelfRepo)
	if self && !req.Decision.Approves(req.HeadSHA, req.Approver) {
		return res, forge.NonRetryable("InvalidDecision", errors.New("self-hosted landing requires approval and proof for the verified head"))
	}
	stop := forge.Beat(ctx, l.Heartbeat, l.HeartbeatEvery)
	defer stop()

	start := time.Now()
	m := Metrics{WorkOrderID: req.WorkOrder.ID, Repo: repo, PR: req.PRNumber, Outcome: "landed"}
	defer func() {
		m.Total = time.Since(start)
		if err != nil {
			m.Outcome = errType(err)
		}
		res.SlotWaitMS, res.LandMS = m.SlotWait.Milliseconds(), m.Total.Milliseconds()
		res.BranchUpdated, res.Rebases = m.Updated, m.Rebases
		l.observe(ctx, m)
	}()

	ticket := l.Queue.Enter(repo, req.WorkOrder.ID, req.PRNumber) // read-only queue view; nil Queue is a no-op
	release, err := l.acquire(ctx, repo)
	m.SlotWait = time.Since(start)
	if err != nil {
		l.Queue.Leave(ticket)
		return res, err
	}
	l.Queue.Acquired(ticket)
	inner := release
	release = func() { l.Queue.Leave(ticket); inner() }
	defer release()

	gh := l.gh()
	gh.BeforeResend = func(ctx context.Context) error { return l.checkKill(ctx, req) }
	verified := req.HeadSHA
	for round := 0; round < l.maxRounds(); round++ {
		pr, err := gh.PullRequest(ctx, repo, req.PRNumber)
		if err != nil {
			return res, err
		}
		if pr.Merged {
			return l.alreadyMerged(res, pr, verified)
		}
		if pr.State != "open" {
			return res, forge.NonRetryable("PRClosed", fmt.Errorf("PR #%d is %s, not open: closed outside the factory", pr.Number, pr.State))
		}
		if pr.Head.SHA != verified {
			return res, forge.NonRetryable("HeadMoved", fmt.Errorf("PR #%d head is %s, factory verified %s: someone pushed; a human must re-approve", pr.Number, pr.Head.SHA, verified))
		}

		behind, err := gh.BehindBy(ctx, repo, pr.Base.Ref, verified)
		if err != nil {
			return res, err
		}
		if behind > 0 {
			if err := l.checkKill(ctx, req); err != nil { // update-branch is a write too (S111-2)
				return res, err
			}
			newSHA, err := l.updateBranch(ctx, gh, repo, pr.Number, verified)
			if err != nil {
				return res, err
			}
			m.Updated = true
			if err := l.reverify(ctx, req, newSHA); err != nil {
				return res, err
			}
			if self {
				return res, forge.NonRetryable("HeadMoved", fmt.Errorf("updated head %s requires fresh approval", newSHA))
			}
			verified = newSHA
		}

		sha, err := l.merge(ctx, gh, repo, pr.Base.Ref, req, verified)
		if errors.Is(err, errBaseMoved) {
			m.Rebases++
			continue
		}
		if err != nil {
			return res, err
		}
		if sha == "" { // applied but unattributable: a retry reconciles it from the PR's merge commit
			return res, fmt.Errorf("github merged PR #%d at %s without a squash commit sha", req.PRNumber, verified)
		}
		res.MergeSHA, res.LandedSHA = sha, verified
		return res, nil
	}
	return res, forge.NonRetryable("QueueContention", fmt.Errorf("base branch of %s moved %d times while landing PR #%d", repo, l.maxRounds(), req.PRNumber))
}

func (l *Lander) acquire(ctx context.Context, repo string) (func(), error) {
	lk := l.Locker
	if lk == nil {
		lk = locker
	}
	wctx, cancel := context.WithTimeout(ctx, orDur(l.SlotTimeout, 30*time.Minute))
	defer cancel()
	release, err := lk.Acquire(wctx, repo)
	if err != nil {
		if ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("lander: waited %s for the %s slot", orDur(l.SlotTimeout, 30*time.Minute), repo) // retryable once
		}
		return nil, err
	}
	return release, nil
}

// updateBranch merges base into the PR branch and returns the new head SHA. GitHub answers 202
// and performs the merge asynchronously, so it polls for the head to move.
func (l *Lander) updateBranch(ctx context.Context, gh forge.GitHub, repo string, n int, from string) (string, error) {
	if err := gh.UpdateBranch(ctx, repo, n, from); err != nil {
		var he *forge.HTTPError
		if errors.As(err, &he) {
			switch {
			case conflictHint.MatchString(he.Body):
				return "", forge.NonRetryable("MergeConflict", fmt.Errorf("PR #%d conflicts with its base: needs a human or a rebase: %s", n, he.Body))
			case he.Status == http.StatusUnprocessableEntity || he.Status == http.StatusConflict:
				return "", forge.NonRetryable("UpdateBranchRejected", err)
			}
		}
		return "", err
	}
	deadline := time.Now().Add(orDur(l.UpdateTimeout, 2*time.Minute))
	for {
		pr, err := gh.PullRequest(ctx, repo, n)
		if err != nil {
			return "", err
		}
		if pr.Head.SHA != from {
			return pr.Head.SHA, nil
		}
		if time.Now().After(deadline) {
			return "", fmt.Errorf("lander: update-branch on PR #%d accepted but head did not move in %s", n, orDur(l.UpdateTimeout, 2*time.Minute))
		}
		if err := sleep(ctx, l.poll()); err != nil {
			return "", err
		}
	}
}

// Return the verdict through Temporal error details so the slot is released
// before the workflow starts Auto-Fix. Never retry Land on the old head.
func redAfterUpdate(ch playbook.ChecksResult) error {
	return temporal.NewNonRetryableApplicationError(fmt.Sprintf("checks on updated head %s: failed %v", ch.HeadSHA, ch.Failures), playbook.ChecksRedAfterUpdate, nil, ch)
}

func (l *Lander) reverify(ctx context.Context, req playbook.LandRequest, sha string) error {
	if l.CI == nil {
		return forge.NonRetryable("NoVerifier", errors.New("update-branch produced a new head and no CI is configured to verify it"))
	}
	ch, err := l.CI.ChecksForUpdate(ctx, req, sha)
	if err != nil {
		return err
	}
	if ch.HeadSHA != sha {
		return forge.NonRetryable("HeadMismatch", errors.New("CI did not verify updated head"))
	}
	if !ch.Passed {
		return redAfterUpdate(ch)
	}
	return nil
}

// checkKill is the fail-closed gate before every world-changing PUT: the global and class flags
// through Checker, and the self-hosting flag through TargetChecker. A Work Order that targets
// the factory's own repo and cannot be checked against the self flag is refused.
func (l *Lander) checkKill(ctx context.Context, req playbook.LandRequest) error {
	repo := req.WorkOrder.Target.Repo
	tc, hasSelf := l.Kill.(killswitch.TargetChecker)
	if l.Kill == nil || !hasSelf {
		if strings.EqualFold(repo, killswitch.DefaultSelfRepo) {
			return forge.NonRetryable("KillSwitch", fmt.Errorf("kill switch cannot be evaluated before merge: no %s checker for %s (fail-closed)", killswitch.SelfHostingFlag, repo))
		}
		if l.Kill == nil {
			return nil
		}
	}
	killed, reason, err := l.Kill.Killed(ctx, string(req.WorkOrder.WorkClass))
	if err != nil || killed {
		return forge.NonRetryable("KillSwitch", fmt.Errorf("kill switch on before merge: reason=%q err=%v", reason, err))
	}
	if hasSelf {
		killed, reason, err = tc.KilledForRepo(ctx, repo)
		if err != nil || killed {
			return forge.NonRetryable("KillSwitch", fmt.Errorf("kill switch on before merge: reason=%q err=%v", reason, err))
		}
	}
	return nil
}

// merge squash-merges pinned to sha. Pending required checks (405) are polled until
// ChecksTimeout; red ones, protection rules and conflicts end the land.
func (l *Lander) merge(ctx context.Context, gh forge.GitHub, repo, base string, req playbook.LandRequest, sha string) (string, error) {
	// The PUT pins the head, not the base, and a rate-limit wait can be long: before resending, check that
	// base has not moved (spec 292). The kill check stays last, as the base check can itself wait.
	// stopped keeps the hook's error apart from GitHub's answer to the PUT, whose status is read below.
	var stopped error
	put := gh
	put.BeforeResend = func(ctx context.Context) error {
		behind, err := gh.BehindBy(ctx, repo, base, sha)
		switch {
		case err != nil:
			stopped = err
		case behind > 0:
			stopped = errBaseMoved
		default:
			stopped = l.checkKill(ctx, req)
		}
		return stopped
	}
	title := fmt.Sprintf("%s (#%d)", req.WorkOrder.ID, req.PRNumber)
	deadline := time.Now().Add(orDur(l.ChecksTimeout, 20*time.Minute))
	for {
		if err := l.checkKill(ctx, req); err != nil { // before every PUT, so a kill during polling stops the next one
			return "", err
		}
		// Taken before the requests, which can wait out a rate limit: ChecksTimeout ends only an attempt
		// that began after it (spec 292).
		asked := time.Now()
		merged, err := put.MergePR(ctx, repo, req.PRNumber, sha, title)
		if err == nil {
			return merged, nil
		}
		if stopped != nil {
			return "", stopped
		}
		var he *forge.HTTPError
		if !errors.As(err, &he) {
			return "", err
		}
		body := he.Body
		switch he.Status {
		case http.StatusConflict:
			if strings.Contains(strings.ToLower(body), "base branch") {
				return "", errBaseMoved
			}
			return "", forge.NonRetryable("HeadMoved", fmt.Errorf("merge refused, head is no longer %s: %s", sha, body))
		case http.StatusMethodNotAllowed:
			switch {
			case statusCheckHit.MatchString(body):
				// A rate limit on either read is returned with its delay, so it cannot end as ChecksTimeout.
				runs, cerr := gh.CheckRuns(ctx, repo, sha)
				if forge.IsRateLimited(cerr) {
					return "", cerr
				}
				if cerr == nil {
					if sha != req.HeadSHA {
						failed, err := gh.RequiredFailures(ctx, req.PRNumber, sha, runs)
						if forge.IsRateLimited(err) {
							return "", err
						}
						if err == nil && len(failed) > 0 {
							return "", redAfterUpdate(playbook.ChecksResult{HeadSHA: sha, Failures: failed})
						}
					} else if _, failed := forge.Summarize(runs); len(failed) > 0 {
						return "", forge.NonRetryable("ChecksRed", fmt.Errorf("required checks failed on %s: %v", sha, failed))
					}
				}
				if asked.After(deadline) {
					return "", forge.NonRetryable("ChecksTimeout", fmt.Errorf("required checks did not pass on %s in %s: %s", sha, orDur(l.ChecksTimeout, 20*time.Minute), body))
				}
				if err := sleep(ctx, l.poll()); err != nil {
					return "", err
				}
				continue
			case conflictHint.MatchString(body):
				return "", forge.NonRetryable("MergeConflict", fmt.Errorf("PR #%d cannot merge: %s", req.PRNumber, body))
			}
			return "", forge.NonRetryable("BaseProtection", fmt.Errorf("base branch rules refuse the merge (review, signed commits, ...): %s", body))
		case http.StatusUnprocessableEntity:
			return "", forge.NonRetryable("MergeRejected", err)
		}
		return "", err
	}
}

// alreadyMerged handles a retried Land whose first attempt merged but lost the response, and a
// PR merged by someone else. Only a merge of the verified head counts as ours.
func (l *Lander) alreadyMerged(res playbook.LandResult, pr forge.PullRequest, verified string) (playbook.LandResult, error) {
	if pr.Head.SHA == verified && pr.MergeCommitSHA != "" {
		res.MergeSHA, res.LandedSHA = pr.MergeCommitSHA, verified
		return res, nil
	}
	return res, forge.NonRetryable("MergedExternally", fmt.Errorf("PR #%d is already merged with head %s, not the verified %s", pr.Number, pr.Head.SHA, verified))
}

func (l *Lander) observe(ctx context.Context, m Metrics) {
	if l.Observe != nil {
		l.Observe(ctx, m)
		return
	}
	l.LogMetrics(ctx, m)
}

// LogMetrics is the default Observe: one slog line per Land call.
func (l *Lander) LogMetrics(ctx context.Context, m Metrics) {
	log := l.Log
	if log == nil {
		log = slog.Default()
	}
	log.InfoContext(ctx, "land", "work_order", m.WorkOrderID, "repo", m.Repo, "pr", m.PR,
		"slot_wait_ms", m.SlotWait.Milliseconds(), "land_ms", m.Total.Milliseconds(),
		"branch_updated", m.Updated, "rebases", m.Rebases, "outcome", m.Outcome)
}

func (l *Lander) gh() forge.GitHub {
	api := l.GitHubAPI
	if api == "" {
		api = "https://api.github.com"
	}
	h := l.HTTP
	if h == nil {
		h = &http.Client{Timeout: 30 * time.Second}
	}
	return forge.GitHub{Base: api, Tokens: l.Tokens, HTTP: h, Wait: l.Wait}
}

func (l *Lander) poll() time.Duration { return orDur(l.PollEvery, 5*time.Second) }

func (l *Lander) maxRounds() int {
	if l.MaxRounds > 0 {
		return l.MaxRounds
	}
	return 3
}

func orDur(d, def time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return def
}

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// errType names an error for the metrics outcome: the Temporal application error type when set.
func errType(err error) string {
	type typed interface{ Type() string }
	var t typed
	if errors.As(err, &t) && t.Type() != "" {
		return t.Type()
	}
	return "error"
}
