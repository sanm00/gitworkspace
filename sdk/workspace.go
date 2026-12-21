package sdk

import (
	"context"
	"strconv"
	"strings"

	gw "github.com/sanm00/gitworkspace/internal/gitworkspace"
)

// Workspace is a snapshot. Use ID instead of Name when names may repeat.
type Workspace struct {
	ID, Name, Type, Path, Branch, Base, Start, State string
	Detached                                         bool
	DefaultTarget                                    string
}

func workspace(w *gw.Workspace) Workspace {
	out := Workspace{ID: w.ID, Name: w.Name, Type: w.Type, Path: w.Path, Branch: w.Branch, Base: w.Base, Start: w.Start, State: w.State, Detached: w.Detached}
	if w.Default != nil {
		out.DefaultTarget = *w.Default
	}
	return out
}

// CreateOptions defaults to the current branch and type dev. The review and
// test types imply Detach. Fetch requires a detached workspace.
type CreateOptions struct {
	Name, Base, Type string
	Detach, Fetch    bool
}

// Create creates a worktree without changing the process working directory.
func (c *Client) Create(ctx context.Context, o CreateOptions) (Workspace, error) {
	return run(ctx, c, func(r *gw.Repo) (Workspace, error) {
		w, err := r.New(o.Name, o.Base, o.Type, o.Detach, o.Fetch)
		if err != nil {
			return Workspace{}, err
		}
		return workspace(w), nil
	})
}

// List returns recorded workspaces, including incomplete ones.
func (c *Client) List(ctx context.Context) ([]Workspace, error) {
	return run(ctx, c, func(r *gw.Repo) ([]Workspace, error) {
		out := make([]Workspace, 0, len(r.Spaces))
		for _, w := range r.Spaces {
			out = append(out, workspace(w))
		}
		return out, nil
	})
}

// Get looks up a workspace by ID or unique name. An empty key selects the
// managed workspace containing the client's directory.
func (c *Client) Get(ctx context.Context, key string) (Workspace, error) {
	return run(ctx, c, func(r *gw.Repo) (Workspace, error) {
		w, err := r.Resolve(key)
		if err != nil {
			return Workspace{}, err
		}
		return workspace(w), nil
	})
}

// Path verifies the worktree identity before returning its directory.
func (c *Client) Path(ctx context.Context, key string) (string, error) {
	return run(ctx, c, func(r *gw.Repo) (string, error) {
		w, err := r.Resolve(key)
		if err != nil {
			return "", err
		}
		return r.CheckedPath(w)
	})
}

// Status includes the last observed HEAD and related delivery jobs.
// Check Error before relying on Dirty or Commits, and TargetError for
// problems inspecting the default target.
type Status struct {
	Workspace
	Head, Error, TargetError string
	Dirty                    bool
	Commits                  int
	Jobs                     []Fields
	Details                  Fields
}

// Status inspects a workspace by ID or unique name.
func (c *Client) Status(ctx context.Context, key string) (Status, error) {
	return run(ctx, c, func(r *gw.Repo) (Status, error) {
		w, err := r.Resolve(key)
		if err != nil {
			return Status{}, err
		}
		d := r.Status(w)
		s := Status{Workspace: workspace(w), Details: d}
		s.Head, _ = d["head"].(string)
		s.Error, _ = d["error"].(string)
		s.TargetError, _ = d["target_error"].(string)
		s.Dirty, _ = d["dirty"].(bool)
		s.Jobs, _ = d["jobs"].([]Fields)
		if n, ok := d["commits"].(string); ok {
			s.Commits, err = strconv.Atoi(n)
		}
		return s, err
	})
}

// DiffOptions selects changes since the baseline by default. Staged compares
// the index with HEAD. Uncommitted compares the working tree with the index.
type DiffOptions struct{ Stat, Staged, Uncommitted bool }

// Diff returns a Git patch or summary.
func (c *Client) Diff(ctx context.Context, key string, o DiffOptions) (string, error) {
	if o.Staged && o.Uncommitted {
		return "", invalid("choose staged or uncommitted changes")
	}
	return run(ctx, c, func(r *gw.Repo) (string, error) {
		return r.Inspect(key, "diff", o.Stat, o.Staged, o.Uncommitted, 0)
	})
}

// Log returns one line per commit since the baseline. Zero means no limit.
func (c *Client) Log(ctx context.Context, key string, limit int) (string, error) {
	if limit < 0 {
		return "", invalid("limit must be nonnegative")
	}
	return run(ctx, c, func(r *gw.Repo) (string, error) {
		return r.Inspect(key, "log", false, false, false, limit)
	})
}

// CommitOptions controls commit creation. All stages all changes first.
type CommitOptions struct {
	Message string
	All     bool
}

// Commit records a workspace commit and returns its object ID.
func (c *Client) Commit(ctx context.Context, key string, o CommitOptions) (string, error) {
	if strings.TrimSpace(o.Message) == "" {
		return "", invalid("a commit message is required")
	}
	return run(ctx, c, func(r *gw.Repo) (string, error) {
		d, err := r.CommitWorkspace(key, o.Message, o.All)
		head, _ := d["head"].(string)
		return head, err
	})
}

// RemoveOptions.Force permits discarding unpublished work and local files.
type RemoveOptions struct{ Force bool }

// Remove deletes a workspace by explicit ID or unique name.
func (c *Client) Remove(ctx context.Context, key string, o RemoveOptions) error {
	if key == "" {
		return invalid("a workspace ID or name is required")
	}
	_, err := run(ctx, c, func(r *gw.Repo) (struct{}, error) {
		w, err := r.Resolve(key)
		if err != nil {
			return struct{}{}, err
		}
		return struct{}{}, r.Remove(w, o.Force, "")
	})
	return err
}
