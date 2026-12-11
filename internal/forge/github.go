package forge

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// GitHub is the minimal REST client the factory needs.
type GitHub struct {
	Base  string // e.g. https://api.github.com
	Token string
	HTTP  *http.Client
}

func (g GitHub) do(ctx context.Context, method, path string, body any, out any) error {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(g.Base, "/")+path, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("Authorization", "Bearer "+g.Token)
	if body != nil {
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
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		e := fmt.Errorf("github %s %s: %d %s", method, path, resp.StatusCode, strings.TrimSpace(string(raw)))
		if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusNotFound {
			if need := resp.Header.Get("X-Accepted-GitHub-Permissions"); need != "" {
				e = fmt.Errorf("github %s %s: %d: token lacks permission (GitHub accepts: %s)", method, path, resp.StatusCode, need)
			}
		}
		if resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != http.StatusTooManyRequests {
			return NonRetryable("GitHubClientError", e)
		}
		return e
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

// CheckRun is one GitHub check run on a commit.
type CheckRun struct {
	Name       string `json:"name"`
	Status     string `json:"status"`     // queued | in_progress | completed | ...
	Conclusion string `json:"conclusion"` // success | failure | neutral | skipped | cancelled | timed_out | action_required | ...
}

// CheckRuns lists the check runs on sha.
func (g GitHub) CheckRuns(ctx context.Context, repo, sha string) ([]CheckRun, error) {
	var out struct {
		CheckRuns []CheckRun `json:"check_runs"`
	}
	err := g.do(ctx, http.MethodGet, "/repos/"+repo+"/commits/"+sha+"/check-runs?per_page=100", nil, &out)
	return out.CheckRuns, err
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
		switch r.Conclusion {
		case "success", "neutral", "skipped":
		default:
			failed = append(failed, "gh:"+r.Name)
		}
	}
	return done, failed
}
