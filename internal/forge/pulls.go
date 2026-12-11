package forge

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

// PullRequest is the subset of a GitHub pull request the Lander reads.
type PullRequest struct {
	Number         int    `json:"number"`
	State          string `json:"state"` // open | closed
	Merged         bool   `json:"merged"`
	Draft          bool   `json:"draft"`
	MergeCommitSHA string `json:"merge_commit_sha"`
	Head           struct {
		SHA string `json:"sha"`
	} `json:"head"`
	Base struct {
		Ref string `json:"ref"`
	} `json:"base"`
}

// PullRequest fetches one pull request.
func (g GitHub) PullRequest(ctx context.Context, repo string, n int) (PullRequest, error) {
	var pr PullRequest
	err := g.do(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/pulls/%d", repo, n), nil, &pr)
	return pr, err
}

// BehindBy returns how many commits of base head (a SHA) lacks.
func (g GitHub) BehindBy(ctx context.Context, repo, base, head string) (int, error) {
	var out struct {
		BehindBy int `json:"behind_by"`
	}
	path := fmt.Sprintf("/repos/%s/compare/%s...%s?per_page=1", repo, url.PathEscape(base), url.PathEscape(head))
	err := g.do(ctx, http.MethodGet, path, nil, &out)
	return out.BehindBy, err
}

// UpdateBranch asks GitHub to merge base into the PR branch. GitHub answers 202 and does the
// merge asynchronously, so callers poll PullRequest for the new head. expectedHead makes the
// call fail (422) if the branch moved since the caller looked.
func (g GitHub) UpdateBranch(ctx context.Context, repo string, n int, expectedHead string) error {
	return g.do(ctx, http.MethodPut, fmt.Sprintf("/repos/%s/pulls/%d/update-branch", repo, n),
		map[string]any{"expected_head_sha": expectedHead}, nil)
}

// MergePR squash-merges the PR only if its head is still sha (409 otherwise) and returns the
// merge commit SHA.
func (g GitHub) MergePR(ctx context.Context, repo string, n int, sha, title string) (string, error) {
	var out struct {
		SHA    string `json:"sha"`
		Merged bool   `json:"merged"`
	}
	err := g.do(ctx, http.MethodPut, fmt.Sprintf("/repos/%s/pulls/%d/merge", repo, n),
		map[string]any{"merge_method": "squash", "sha": sha, "commit_title": title}, &out)
	if err != nil {
		return "", err
	}
	if !out.Merged {
		return "", fmt.Errorf("github merge PR %d: response says not merged", n)
	}
	return out.SHA, nil
}
