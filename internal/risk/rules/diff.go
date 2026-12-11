package rules

import "context"

// File is one changed file between the base branch and the head SHA.
type File struct {
	Path         string
	PreviousPath string // set on renames
	Status       string // added | modified | removed | renamed | copied | changed
	Additions    int
	Deletions    int
	Patch        string // unified hunks; empty for binary or very large files
}

// Diff is the change a Work Order's head SHA makes relative to its base branch.
type Diff struct {
	Files []File
	// Truncated means the source could not list every changed file. The scorer fails closed.
	Truncated bool
}

// DiffSource returns the diff of head against base for a repo ("owner/name").
type DiffSource interface {
	Diff(ctx context.Context, repo, base, head string) (Diff, error)
}
