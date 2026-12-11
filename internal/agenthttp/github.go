package agenthttp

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

// github is the minimal REST client the runner needs: find or open a PR.
type github struct {
	base  string // e.g. https://api.github.com
	token string
	http  *http.Client
}

type pull struct {
	Number int `json:"number"`
}

func (g github) do(ctx context.Context, method, path string, body any, out any) error {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(g.base, "/")+path, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("Authorization", "Bearer "+g.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := g.http.Do(req)
	if err != nil {
		return fmt.Errorf("github %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		e := fmt.Errorf("github %s %s: %d %s", method, path, resp.StatusCode, strings.TrimSpace(string(raw)))
		if resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != http.StatusTooManyRequests {
			return nonRetryable("GitHubClientError", e)
		}
		return e
	}
	if out != nil {
		return json.Unmarshal(raw, out)
	}
	return nil
}

// ensurePR returns the open PR for branch, creating it if none exists (safe to retry).
func (g github) ensurePR(ctx context.Context, repo, branch, base, title, body string) (int, error) {
	owner := strings.SplitN(repo, "/", 2)[0]
	q := url.Values{"head": {owner + ":" + branch}, "state": {"open"}}
	var open []pull
	if err := g.do(ctx, http.MethodGet, "/repos/"+repo+"/pulls?"+q.Encode(), nil, &open); err != nil {
		return 0, err
	}
	if len(open) > 0 {
		return open[0].Number, nil
	}
	var created pull
	err := g.do(ctx, http.MethodPost, "/repos/"+repo+"/pulls",
		map[string]any{"title": title, "head": branch, "base": base, "body": body, "maintainer_can_modify": false}, &created)
	return created.Number, err
}
