package gitworkspace

import (
	"slices"
	"strings"
)

type Job struct {
	Version                           int
	ID, State, Digest                 string
	Plan                              Plan
	Generation, Step                  int
	Preview, Approved, Manual, Kept   bool
	Admin, Tip, Tree, After, Previous string
	Results                           []string
	Trees                             []string
	Conflicts                         []string
	OtherIndex, Snapshot              string
	Destination                       Target
	ObservedRef                       string
}

func (j *Job) isSync() bool { return strings.HasPrefix(j.ID, "sync-") }

func (j *Job) active() bool {
	switch j.State {
	case "synced", "applied", "aborted", "closed_unverified", "no_net_changes", "failed", "already_applied":
		return false
	}
	return true
}
func (j *Job) includes(id string) bool {
	return slices.ContainsFunc(j.Plan.Sources, func(s Source) bool { return s.ID == id })
}

func (r *Repo) abort(j *Job, keep bool) (Fields, error) {
	if !j.active() && j.State != "failed" {
		return nil, problem("invalid_argument", "job already closed")
	}
	if keep {
		if j.State == "staged" || j.Admin == "" {
			return nil, problem("invalid_argument", "only unpublished jobs with an integration worktree can be kept")
		}
		if err := r.integration(j).verifyRepo(r, j.Admin); err != nil {
			return nil, err
		}
		j.Kept = true
		j.State = "aborted"
	} else if j.State == "staged" {
		j.State = "closed_unverified"
	} else {
		if j.Manual {
			return nil, r.jobError(j, problem("workspace_unverified", "preserve the manual resolution at %s", r.integration(j)))
		}
		if err := r.discard(j); err != nil {
			return nil, r.jobError(j, err)
		}
		j.State = "aborted"
	}
	if err := r.saveJob(j); err != nil {
		return nil, err
	}
	d := r.report(j)
	if !keep {
		if j.State == "closed_unverified" {
			if err := r.discard(j); err != nil {
				d["warning"] = Failure(err).Message
			}
		} else if err := r.releasePins(j); err != nil {
			d["warning"] = Failure(err).Message
		}
	}
	return d, nil
}

func (j *Job) collectible() bool {
	if j.Kept {
		return false
	}
	switch j.State {
	case "failed":
		return !j.Manual && j.Snapshot != ""
	case "applied", "aborted", "no_net_changes":
		return true
	}
	return false
}

func (j *Job) validRecord(name string) bool {
	if j.Version != diskVersion || j.ID != name || !validID.MatchString(j.ID) || j.Generation < 1 ||
		j.Step < 0 || j.Step > len(j.Plan.Commits) || len(j.Plan.Sources) == 0 || j.Plan.Digest() != j.Digest || j.Preview {
		return false
	}
	if j.Kept && j.State != "aborted" {
		return false
	}
	switch j.State {
	case "synced":
		return j.isSync() && j.Step == len(j.Plan.Commits) && j.After == j.Tip && oidPattern.MatchString(j.Tip)
	case "prepared":
		return j.isSync() && j.Step < len(j.Plan.Commits) && j.Plan.Commits[j.Step].Action == "replay" && j.Snapshot != ""
	case "applied":
		return oidPattern.MatchString(j.After)
	case "planned", "awaiting_review", "integrating", "conflict", "ready", "pending", "publishing",
		"recovery_required", "staged", "closed_unverified", "failed", "aborted", "already_applied", "no_net_changes":
		return true
	}
	return false
}
