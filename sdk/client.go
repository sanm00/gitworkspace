// Package sdk manages Git workspaces in process. It requires Git on PATH,
// but no gws executable. Use only trusted repositories: Git can run hooks.
//
// Each call reads current repository state. Context cancellation is honored
// before dispatch and while waiting for the initial state lock. Once started,
// a Git operation runs to completion so its outcome can be reported accurately.
package sdk

import (
	"context"
	"path/filepath"

	gw "github.com/sanm00/gitworkspace/internal/gitworkspace"
)

// Client is bound to a checkout directory. It is safe for concurrent use and
// holds no persistent locks or open files. Construct it with Open.
type Client struct{ path string }

// Error exposes a machine-readable Code, Message and optional Details.
// Use errors.As with *sdk.Error and errors.Is for context cancellation.
type Error = gw.Error

// Fields holds operation-specific diagnostics using the CLI's JSON field names.
type Fields = gw.Fields

func invalid(message string) error {
	return &Error{Code: "invalid_argument", Message: message}
}

// Open resolves path once and checks for a non-bare Git repository. It
// allows damaged workspace records so Doctor can still diagnose them.
func Open(path string) (*Client, error) {
	if path == "" {
		return nil, invalid("a repository path is required")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, gw.Failure(err)
	}
	dir, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, gw.Failure(err)
	}
	r, err := gw.OpenForDoctor(dir)
	if err != nil {
		return nil, gw.Failure(err)
	}
	r.Close()
	return &Client{path: dir}, nil
}

func run[T any](ctx context.Context, c *Client, fn func(*gw.Repo) (T, error)) (T, error) {
	var zero T
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	if c == nil || c.path == "" {
		return zero, invalid("use sdk.Open to initialize a client")
	}
	r, err := gw.OpenContext(ctx, c.path)
	if err != nil {
		if ctx.Err() != nil {
			return zero, ctx.Err()
		}
		return zero, gw.Failure(err)
	}
	defer r.Close()
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	value, err := fn(r)
	if err != nil {
		return value, gw.Failure(err)
	}
	return value, nil
}

// Report contains the workspaces and jobs found by Doctor or GC.
type Report struct {
	Workspaces                    []Workspace
	Jobs                          []Fields
	RecordIssues, WorkspaceIssues map[string]string
}

func report(r *gw.Repo, gc, dry bool) (Report, error) {
	d, err := r.Doctor(gc, dry)
	if err != nil {
		return Report{}, err
	}
	var out Report
	for _, w := range r.Spaces {
		out.Workspaces = append(out.Workspaces, workspace(w))
	}
	out.Jobs, _ = d["jobs"].([]Fields)
	out.RecordIssues, _ = d["record_issues"].(map[string]string)
	out.WorkspaceIssues, _ = d["workspace_issues"].(map[string]string)
	return out, nil
}

// Doctor inspects records without creating metadata, repairing or locking.
func (c *Client) Doctor(ctx context.Context) (Report, error) {
	if err := ctx.Err(); err != nil {
		return Report{}, err
	}
	if c == nil || c.path == "" {
		return Report{}, invalid("use sdk.Open to initialize a client")
	}
	r, err := gw.OpenForDoctor(c.path)
	if err != nil {
		return Report{}, gw.Failure(err)
	}
	defer r.Close()
	return report(r, false, false)
}

// GC checks collectible integration worktrees. Set dryRun to preview only.
// Inspect each job's error field for individual cleanup failures.
func (c *Client) GC(ctx context.Context, dryRun bool) (Report, error) {
	return run(ctx, c, func(r *gw.Repo) (Report, error) { return report(r, true, dryRun) })
}
