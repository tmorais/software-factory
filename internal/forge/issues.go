package forge

import (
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
)

// Login is the account this client writes as: the App's bot user, or the token's user.
func (g GitHub) Login(ctx context.Context) (string, error) {
	if app, ok := g.Tokens.(*AppTokenSource); ok {
		return app.botLogin(ctx)
	}
	var u struct {
		Login string `json:"login"`
	}
	if err := g.do(ctx, http.MethodGet, "/user", nil, &u); err != nil {
		return "", err
	}
	if u.Login == "" {
		return "", errors.New("github: no login for this credential")
	}
	return u.Login, nil
}

// botLogin asks GitHub for the App's slug, authenticating as the App itself (GET /app).
func (a *AppTokenSource) botLogin(ctx context.Context) (string, error) {
	jwt, err := a.JWT()
	if err != nil {
		return "", err
	}
	base := a.Base
	if base == "" {
		base = "https://api.github.com"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/app", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+jwt)
	client := a.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("github GET /app: %w", err)
	}
	defer resp.Body.Close()
	var app struct {
		Slug string `json:"slug"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&app) != nil || app.Slug == "" {
		return "", fmt.Errorf("github GET /app: %d", resp.StatusCode)
	}
	return app.Slug + "[bot]", nil
}

// FindIssue returns the number of an issue (open or closed, updated at or after since) that author
// wrote and that has marker on a line of its body. Pull requests never match.
func (g GitHub) FindIssue(ctx context.Context, repo, author, marker string, since time.Time) (int, bool, error) {
	q := url.Values{"state": {"all"}, "since": {since.UTC().Format(time.RFC3339)}, "per_page": {"100"}}
	for page := 1; ; page++ {
		q.Set("page", fmt.Sprint(page))
		var issues []struct {
			Number      int             `json:"number"`
			Body        string          `json:"body"`
			PullRequest json.RawMessage `json:"pull_request"`
			User        struct {
				Login string `json:"login"`
			} `json:"user"`
		}
		if err := g.do(ctx, http.MethodGet, "/repos/"+repo+"/issues?"+q.Encode(), nil, &issues); err != nil {
			return 0, false, err
		}
		for _, is := range issues {
			lines := strings.Split(strings.ReplaceAll(is.Body, "\r\n", "\n"), "\n")
			if is.PullRequest == nil && strings.EqualFold(is.User.Login, author) && slices.Contains(lines, marker) {
				return is.Number, true, nil
			}
		}
		if len(issues) < 100 {
			return 0, false, nil
		}
	}
}

// noRedirect is g refusing redirects, so an issue is written only to the repository named. A redirect comes back
// as an HTTPError with its 3xx status.
func (g GitHub) noRedirect() GitHub {
	c := http.Client{}
	if g.HTTP != nil {
		c = *g.HTTP
	}
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	g.HTTP = &c
	return g
}

// CreateIssue opens an issue and returns its number.
func (g GitHub) CreateIssue(ctx context.Context, repo, title, body string) (int, error) {
	var created struct {
		Number int `json:"number"`
	}
	err := g.noRedirect().do(ctx, http.MethodPost, "/repos/"+repo+"/issues", map[string]any{"title": title, "body": body}, &created)
	return created.Number, err
}

// AddLabel adds one label to an issue.
func (g GitHub) AddLabel(ctx context.Context, repo string, n int, label string) error {
	return g.noRedirect().do(ctx, http.MethodPost, fmt.Sprintf("/repos/%s/issues/%d/labels", repo, n), map[string]any{"labels": []string{label}}, nil)
}
