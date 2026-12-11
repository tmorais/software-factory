package rules

import (
	"context"

	"github.com/tmorais/software-factory/internal/forge"
)

// GitHubDiff reads the diff from the GitHub compare API. Compare is keyed by the exact head SHA
// (the one CI verified), needs no clone on the risk side and no PR number.
type GitHubDiff struct {
	GH forge.GitHub
}

var _ DiffSource = GitHubDiff{}

func (g GitHubDiff) Diff(ctx context.Context, repo, base, head string) (Diff, error) {
	cmp, err := g.GH.Compare(ctx, repo, base, head)
	if err != nil {
		return Diff{}, err
	}
	d := Diff{Truncated: cmp.Truncated}
	for _, f := range cmp.Files {
		d.Files = append(d.Files, File{
			Path: f.Filename, PreviousPath: f.PreviousFilename, Status: f.Status,
			Additions: f.Additions, Deletions: f.Deletions, Patch: f.Patch,
		})
	}
	return d, nil
}
