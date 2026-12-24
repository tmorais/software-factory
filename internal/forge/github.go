package forge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"go.temporal.io/sdk/temporal"
)

// HTTPError is a non-2xx GitHub response. Callers that must tell 405 from 409 from 422
// (the Lander) recover it with errors.As; it survives the NonRetryable wrapper.
type HTTPError struct {
	Method, Path string
	Status       int
	Body         string
	Msg          string
}

func (e *HTTPError) Error() string { return e.Msg }

// GitHub is the minimal REST client the factory needs.
type GitHub struct {
	Base   string      // e.g. https://api.github.com
	Tokens TokenSource // per-call credential (static token or GitHub App installation)
	HTTP   *http.Client
	// Wait sleeps through a rate limit (spec 292). nil uses a timer that ends with ctx.
	Wait func(ctx context.Context, d time.Duration) error
	// BeforeResend runs after a rate-limit wait and before the request is sent again; its error ends
	// the request. Writers set it to their kill check, so no write relies on a check older than the wait.
	BeforeResend func(ctx context.Context) error
}

// do sends one request. A rate-limited request was rejected, so it is safe to send again: do waits and
// resends while the context deadline leaves room, else returns the RateLimitedType error for Temporal.
func (g GitHub) do(ctx context.Context, method, path string, body any, out any) error {
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return err
		}
	}
	wait := g.Wait
	if wait == nil {
		wait = sleepContext
	}
	var last time.Duration
	for resends := 0; ; resends++ {
		err := g.send(ctx, method, path, payload, out)
		var limited *temporal.ApplicationError
		if !errors.As(err, &limited) || limited.Type() != RateLimitedType {
			return err
		}
		d := max(limited.NextRetryDelay(), 2*last) // back off further if GitHub limits us again
		deadline, ok := ctx.Deadline()
		if resends >= maxRateLimitResends || !ok || d >= maxRateLimitWait || time.Until(deadline) < d+rateLimitMargin {
			return err
		}
		if err := wait(ctx, d); err != nil {
			return err
		}
		if g.BeforeResend != nil {
			if err := g.BeforeResend(ctx); err != nil {
				return err
			}
		}
		last = d
	}
}

func (g GitHub) send(ctx context.Context, method, path string, payload []byte, out any) error {
	var rdr io.Reader
	if payload != nil {
		rdr = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(g.Base, "/")+path, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	tok, err := tokenOf(ctx, g.Tokens)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := g.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("github %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if resp.StatusCode >= 300 {
		e := error(&HTTPError{Method: method, Path: path, Status: resp.StatusCode, Body: strings.TrimSpace(string(raw)),
			Msg: fmt.Sprintf("github %s %s: %d %s", method, path, resp.StatusCode, strings.TrimSpace(string(raw)))})
		_, limited := rateLimitWait(resp.StatusCode, resp.Header, raw, time.Now())
		if !limited && (resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusNotFound) {
			if need := resp.Header.Get("X-Accepted-GitHub-Permissions"); need != "" {
				e = &HTTPError{Method: method, Path: path, Status: resp.StatusCode, Body: strings.TrimSpace(string(raw)),
					Msg: fmt.Sprintf("github %s %s: %d: token lacks permission (GitHub accepts: %s)", method, path, resp.StatusCode, need)}
			}
		}
		return statusError("GitHubClientError", resp.StatusCode, resp.Header, raw, e)
	}
	if out != nil {
		return json.Unmarshal(raw, out)
	}
	return nil
}

// EnsurePR returns the open PR for branch, creating it if none exists (safe to retry).
func (g GitHub) EnsurePR(ctx context.Context, repo, branch, base, title, body string) (int, error) {
	owner := strings.SplitN(repo, "/", 2)[0]
	q := url.Values{"head": {owner + ":" + branch}, "state": {"open"}}
	var open []struct {
		Number int `json:"number"`
	}
	if err := g.do(ctx, http.MethodGet, "/repos/"+repo+"/pulls?"+q.Encode(), nil, &open); err != nil {
		return 0, err
	}
	if len(open) > 0 {
		return open[0].Number, nil
	}
	var created struct {
		Number int `json:"number"`
	}
	err := g.do(ctx, http.MethodPost, "/repos/"+repo+"/pulls",
		map[string]any{"title": title, "head": branch, "base": base, "body": body, "maintainer_can_modify": false}, &created)
	return created.Number, err
}

// HasActiveWorkflows reports whether the repo has any active GitHub Actions workflow.
// Zero check runs on a fresh SHA means "not started yet" unless the repo has none.
func (g GitHub) HasActiveWorkflows(ctx context.Context, repo string) (bool, error) {
	var out struct {
		Workflows []struct {
			State string `json:"state"`
		} `json:"workflows"`
	}
	if err := g.do(ctx, http.MethodGet, "/repos/"+repo+"/actions/workflows?per_page=100", nil, &out); err != nil {
		return false, err
	}
	for _, w := range out.Workflows {
		if w.State == "active" {
			return true, nil
		}
	}
	return false, nil
}

// CompareFile is one file in a base...head comparison.
type CompareFile struct {
	Filename         string `json:"filename"`
	PreviousFilename string `json:"previous_filename"`
	Status           string `json:"status"` // added | removed | modified | renamed | copied | changed | unchanged
	Additions        int    `json:"additions"`
	Deletions        int    `json:"deletions"`
	Patch            string `json:"patch"` // absent for binary or very large files
}

// CompareResult is the file list of base...head.
type CompareResult struct {
	Files []CompareFile
	// Truncated is true when GitHub's cap (compareFilesCap) was reached: files may be missing.
	Truncated bool
}

// compareFilesCap is the most files the compare endpoint will ever list.
const compareFilesCap = 300

// Compare lists the files changed by head (a SHA) relative to the merge base with base (a branch),
// following pagination up to GitHub's cap.
func (g GitHub) Compare(ctx context.Context, repo, base, head string) (CompareResult, error) {
	const perPage = 50
	var res CompareResult
	for page := 1; ; page++ {
		var out struct {
			Files []CompareFile `json:"files"`
		}
		path := fmt.Sprintf("/repos/%s/compare/%s...%s?per_page=%d&page=%d", repo, url.PathEscape(base), url.PathEscape(head), perPage, page)
		if err := g.do(ctx, http.MethodGet, path, nil, &out); err != nil {
			return res, err
		}
		res.Files = append(res.Files, out.Files...)
		if len(out.Files) < perPage {
			break
		}
		if len(res.Files) >= compareFilesCap {
			res.Truncated = true
			break
		}
	}
	return res, nil
}

// CheckRun is one GitHub check run on a commit.
type CheckRun struct {
	NodeID     string `json:"node_id"`
	Name       string `json:"name"`
	Status     string `json:"status"`     // queued | in_progress | completed | ...
	Conclusion string `json:"conclusion"` // success | failure | neutral | skipped | cancelled | timed_out | action_required | ...
	CheckSuite struct {
		ID int64 `json:"id"`
	} `json:"check_suite"`
}

// WorkflowRun is one GitHub Actions workflow run.
type WorkflowRun struct {
	Name         string `json:"name"`
	Status       string `json:"status"`     // queued | pending | waiting | requested | in_progress | completed
	Conclusion   string `json:"conclusion"` // action_required: waiting for approval, no jobs yet
	CheckSuiteID int64  `json:"check_suite_id"`
	// The repository the run belongs to and the one its head commit came from; the latter is
	// null once that repository is deleted.
	Repository     *runRepository `json:"repository"`
	HeadRepository *runRepository `json:"head_repository"`
}

type runRepository struct {
	ID int64 `json:"id"`
}

// Finished reports whether the run will produce no further check runs.
func (r WorkflowRun) Finished() bool {
	return r.Status == "completed" && r.Conclusion != "action_required"
}

// Succeeded reports whether the run concluded without a failure.
func (r WorkflowRun) Succeeded() bool { return passing(r.Conclusion) }

// FailureShownBy reports whether checks carry the run's failure: the run concluded "failure"
// and a check run of its own check suite did not pass.
func (r WorkflowRun) FailureShownBy(checks []CheckRun) bool {
	return r.Conclusion == "failure" && r.CheckSuiteID != 0 && slices.ContainsFunc(checks, func(c CheckRun) bool {
		return c.CheckSuite.ID == r.CheckSuiteID && !passing(c.Conclusion)
	})
}

func passing(conclusion string) bool {
	return conclusion == "success" || conclusion == "neutral" || conclusion == "skipped"
}

// WorkflowRuns lists this repository's Actions workflow runs on sha, for every event. A run
// whose head commit came from another repository is left out.
func (g GitHub) WorkflowRuns(ctx context.Context, repo, sha string) ([]WorkflowRun, error) {
	all, err := listAll[WorkflowRun](ctx, g, "/repos/"+repo+"/actions/runs?head_sha="+url.QueryEscape(sha), "workflow_runs", sha)
	if err != nil {
		return nil, err
	}
	var own []WorkflowRun
	for _, r := range all {
		if r.Repository == nil || r.Repository.ID == 0 {
			return nil, NonRetryable("ChecksRepositoryUnknown", fmt.Errorf("workflow run %q on %s names no repository", r.Name, sha))
		}
		// Ids, not names: a name changes with a rename and varies in letter case.
		if r.HeadRepository != nil && r.HeadRepository.ID == r.Repository.ID {
			own = append(own, r)
		}
	}
	return own, nil
}

// A listing must end with a short page within maxPages pages of perPage items.
const perPage, maxPages = 100, 10

// listAll reads every page of a {"total_count": n, "<field>": [...]} listing. It errors when
// every page up to the bound is full or the listing returns fewer items than it counts.
func listAll[T any](ctx context.Context, g GitHub, path, field, sha string) ([]T, error) {
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	var all []T
	for page := 1; ; page++ {
		var out map[string]json.RawMessage
		if err := g.do(ctx, http.MethodGet, fmt.Sprintf("%s%sper_page=%d&page=%d", path, sep, perPage, page), nil, &out); err != nil {
			return nil, err
		}
		var total int
		var items []T
		for key, into := range map[string]any{"total_count": &total, field: &items} {
			if raw, ok := out[key]; ok {
				if err := json.Unmarshal(raw, into); err != nil {
					return nil, fmt.Errorf("decode %s on %s: %w", key, sha, err)
				}
			}
		}
		all = append(all, items...)
		// Only a short page ends the listing: total_count may be capped or absent.
		short := len(items) < perPage
		if short && len(all) >= total {
			return all, nil
		}
		if short || page == maxPages {
			return nil, NonRetryable("ChecksTruncated", fmt.Errorf("%d %s on %s, only %d read", total, field, sha, len(all)))
		}
	}
}

// CheckRuns lists the check runs on sha.
func (g GitHub) CheckRuns(ctx context.Context, repo, sha string) ([]CheckRun, error) {
	return listAll[CheckRun](ctx, g, "/repos/"+repo+"/commits/"+sha+"/check-runs", "check_runs", sha)
}

// Summarize returns (allDone, failedNames). success, neutral and skipped pass.
func Summarize(runs []CheckRun) (bool, []string) {
	done := true
	var failed []string
	for _, r := range runs {
		if r.Status != "completed" {
			done = false
			continue
		}
		if !passing(r.Conclusion) {
			failed = append(failed, "gh:"+r.Name)
		}
	}
	return done, failed
}

// RequiredFailures confirms which failed runs from the SHA-scoped REST
// response actually block this PR. A merge 405 alone identifies no check.
func (g GitHub) RequiredFailures(ctx context.Context, pr int, sha string, runs []CheckRun) ([]string, error) {
	var ids []string
	for _, run := range runs {
		if run.Status == "completed" && run.Conclusion != "success" && run.Conclusion != "skipped" && run.Conclusion != "neutral" {
			if run.NodeID == "" || run.Conclusion != "failure" {
				return nil, fmt.Errorf("inconclusive check %q on %s", run.Name, sha)
			}
			ids = append(ids, run.NodeID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	const query = `query($ids:[ID!]!, $pr:Int!) {
 nodes(ids:$ids) {
   ... on CheckRun {
     id name status conclusion isRequired(pullRequestNumber:$pr)
     checkSuite { commit { oid } }
   }
 }
}`
	var result struct {
		Errors []json.RawMessage
		Data   struct {
			Nodes []struct {
				ID, Name, Status, Conclusion string
				IsRequired                   *bool
				CheckSuite                   struct{ Commit struct{ OID string } }
			}
		}
	}
	body := map[string]any{"query": query, "variables": map[string]any{"ids": ids, "pr": pr}}
	if err := g.do(ctx, http.MethodPost, "/graphql", body, &result); err != nil {
		return nil, err
	}
	if len(result.Errors) > 0 || len(result.Data.Nodes) != len(ids) {
		return nil, fmt.Errorf("could not confirm required checks for PR #%d", pr)
	}
	var failed []string
	for i, node := range result.Data.Nodes {
		if node.ID != ids[i] || node.CheckSuite.Commit.OID != sha || node.IsRequired == nil || node.Status != "COMPLETED" || node.Conclusion != "FAILURE" || node.Name == "" {
			return nil, fmt.Errorf("inconclusive required check for PR #%d on %s", pr, sha)
		}
		if *node.IsRequired {
			failed = append(failed, "gh:"+node.Name)
		}
	}
	return failed, nil
}
