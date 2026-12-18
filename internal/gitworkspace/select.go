package gitworkspace

import (
	"errors"
	"strings"
)

// SelectJob narrows by workspace first. A batch is one job regardless of
// its source count. Never pick a job by age or directory iteration order.
func (r *Repo) SelectJob(key, action string) (string, error) {
	var integrationID string
	w, err := r.Resolve(key)
	if err != nil {
		var e *Error
		if key != "" || !errors.As(err, &e) || e.Code != "workspace_required" {
			return "", err
		}
		// Only the primary checkout can select across the repository.
		// Sync, retained and unrelated linked checkouts must never fall
		// back to the repository's only pending delivery.
		admin, err := r.cwd.admin()
		if err != nil {
			return "", err
		}
		if admin != r.common {
			top, err := r.cwd.git("rev-parse", "--show-toplevel")
			if err != nil {
				return "", err
			}
			for _, space := range r.Spaces {
				if space.SyncID != "" && top == r.path("integrations", space.SyncID, "gen-1", "worktree") {
					failure := problem("sync_busy", "this checkout belongs to a sync for %s", space.ID)
					failure.Details = Fields{"reason": "sync_checkout", "workspace_ids": []string{space.ID}}
					return "", failure
				}
			}
			for _, j := range r.Jobs {
				if j.Admin == admin && top == string(r.integration(j)) {
					integrationID = j.ID
					break
				}
			}
			if integrationID == "" {
				return "", problem("workspace_required", "cannot select a delivery from this checkout")
			}
		}
	}
	var matches []Fields
	for _, j := range r.Jobs {
		if (integrationID != "" && j.ID != integrationID) || !j.active() || (w != nil && !j.includes(w.ID)) || (action == "verify" && j.State != "staged") {
			continue
		}
		matches = append(matches, Fields{"job_id": j.ID, "state": j.State, "target_branch": j.Plan.Target, "workspace_ids": r.report(j)["workspace_ids"]})
	}
	if len(matches) == 0 {
		return "", problem("job_not_found", "no matching active delivery")
	}
	if len(matches) > 1 {
		e := problem("job_ambiguous", "multiple deliveries match")
		e.Details["blocking_jobs"] = matches
		return "", e
	}
	return matches[0]["job_id"].(string), nil
}

func (r *Repo) ActiveIDs() []string {
	var ids []string
	for _, j := range r.Jobs {
		if j.active() {
			ids = append(ids, j.ID)
		}
	}
	return ids
}

func (r *Repo) Branches() []string {
	out, err := r.cwd.git("for-each-ref", "--format=%(refname:strip=2)", "refs/heads/")
	if err != nil {
		return nil
	}
	var names []string
	for name := range strings.SplitSeq(out, "\n") {
		if name != "" && !strings.HasPrefix(name, "gws/") {
			names = append(names, name)
		}
	}
	return names
}
