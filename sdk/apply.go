package sdk

import (
	"context"

	gw "github.com/sanm00/gitworkspace/internal/gitworkspace"
)

// Strategy selects the delivery mode. The zero value means Linear.
type Strategy string

const (
	Linear          Strategy = "linear"
	FastForwardOnly Strategy = "ff-only"
	Stage           Strategy = "stage"
)

// ApplyOptions delivers IDs in order, using their common default target
// unless Into is set. AcceptPlan must be a digest reviewed by the caller.
type ApplyOptions struct {
	IDs        []string
	Into       string
	Strategy   Strategy
	DryRun     bool
	AcceptPlan string
}

// ContinueOptions can preview or approve a revised plan.
type ContinueOptions struct {
	AcceptPlan string
	DryRun     bool
}

// AbortOptions allows retaining a manually resolved integration worktree.
type AbortOptions struct{ KeepIntegration bool }

// Source describes a workspace included in a delivery plan.
type Source = gw.Source

// Change describes a planned commit and any review requirement.
type Change = gw.Change

// Result describes a delivery, preview or recovery operation. A nil error
// does not imply delivery: inspect State. On failure the result may still
// carry a JobID, a plan to review or a conflict resolution directory.
type Result struct {
	State, JobID, PlanDigest, NextAction   string
	TargetBranch, TargetHead, TargetAfter  string
	IntegrationPath, Verification, Warning string
	CanApply                               bool // meaningful for previews
	Sources                                []Source
	Commits                                []Change
	Details                                Fields
}

func result(d Fields) Result {
	out := Result{Details: d}
	out.State, _ = d["state"].(string)
	out.JobID, _ = d["job_id"].(string)
	out.PlanDigest, _ = d["plan_digest"].(string)
	out.NextAction, _ = d["next_action"].(string)
	out.TargetBranch, _ = d["target_branch"].(string)
	out.TargetHead, _ = d["target_head"].(string)
	out.TargetAfter, _ = d["target_after"].(string)
	out.IntegrationPath, _ = d["integration_path"].(string)
	out.Verification, _ = d["verification"].(string)
	out.Warning, _ = d["warning"].(string)
	out.CanApply, _ = d["can_apply"].(bool)
	out.Sources, _ = d["sources"].([]Source)
	out.Commits, _ = d["commits"].([]Change)
	return out
}

func (c *Client) deliver(ctx context.Context, q gw.Request) (Result, error) {
	return run(ctx, c, func(r *gw.Repo) (Result, error) {
		d, err := r.Apply(q)
		if err != nil && d == nil {
			d = gw.Failure(err).Details
		}
		return result(d), err
	})
}

// Apply previews or delivers one or more workspaces without prompting.
// Omitting IDs selects the current managed workspace.
func (c *Client) Apply(ctx context.Context, o ApplyOptions) (Result, error) {
	switch o.Strategy {
	case "", Linear, FastForwardOnly, Stage:
	default:
		return Result{}, invalid("unsupported delivery strategy")
	}
	for _, key := range o.IDs {
		if key == "" {
			return Result{}, invalid("empty workspace ID")
		}
	}
	return c.deliver(ctx, gw.Request{IDs: o.IDs, Into: o.Into, Strategy: string(o.Strategy), Dry: o.DryRun, Accept: o.AcceptPlan})
}

// Finish delivers one workspace and removes it after confirmed delivery.
// An empty target uses the workspace default.
func (c *Client) Finish(ctx context.Context, key, into string) (Result, error) {
	if key == "" {
		return Result{}, invalid("a workspace ID or name is required")
	}
	return c.deliver(ctx, gw.Request{IDs: []string{key}, Into: into, Finish: true})
}

// Continue resumes a job, including confirmation of a staged delivery.
func (c *Client) Continue(ctx context.Context, job string, o ContinueOptions) (Result, error) {
	if job == "" {
		return Result{}, invalid("a job ID is required")
	}
	if o.DryRun && o.AcceptPlan == "" {
		return Result{}, invalid("a revised preview requires a plan digest")
	}
	return c.deliver(ctx, gw.Request{Resume: job, Dry: o.DryRun, Accept: o.AcceptPlan})
}

// Verify checks a staged delivery without confirming it.
func (c *Client) Verify(ctx context.Context, job string) (Result, error) {
	if job == "" {
		return Result{}, invalid("a job ID is required")
	}
	return c.deliver(ctx, gw.Request{Verify: job})
}

// Abort stops a job. For staged jobs it leaves the target index untouched.
func (c *Client) Abort(ctx context.Context, job string, o AbortOptions) (Result, error) {
	if job == "" {
		return Result{}, invalid("a job ID is required")
	}
	return c.deliver(ctx, gw.Request{Abort: job, KeepIntegration: o.KeepIntegration})
}
