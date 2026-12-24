package intake

import (
	"context"
	"sync"
	"time"

	"github.com/tmorais/software-factory/internal/forge"
)

// GitHubIssues publishes through the factory's GitHub client.
type GitHubIssues struct {
	GH forge.GitHub

	mu    sync.Mutex
	login string
}

func (g *GitHubIssues) author(ctx context.Context) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.login == "" {
		login, err := g.GH.Login(ctx)
		if err != nil {
			return "", err
		}
		g.login = login
	}
	return g.login, nil
}

// Find implements Issues: only an issue the factory's own account wrote counts.
func (g *GitHubIssues) Find(ctx context.Context, repo, marker string, since time.Time) (int, bool, error) {
	author, err := g.author(ctx)
	if err != nil {
		return 0, false, err
	}
	return g.GH.FindIssue(ctx, repo, author, marker, since)
}

// Create implements Issues.
func (g *GitHubIssues) Create(ctx context.Context, repo, title, body string) (int, error) {
	return g.GH.CreateIssue(ctx, repo, title, body)
}

// Label implements Issues.
func (g *GitHubIssues) Label(ctx context.Context, repo string, n int, label string) error {
	return g.GH.AddLabel(ctx, repo, n, label)
}
