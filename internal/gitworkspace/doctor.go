package gitworkspace

import (
	"errors"
	"os"
	"path/filepath"
)

func (r *Repo) Doctor(gc, dry bool) (Fields, error) {
	var jobs []Fields
	for _, j := range r.Jobs {
		var d Fields
		if !gc && (j.State == "publishing" || j.State == "recovery_required") {
			status := r.publicationStatus(j)
			d = r.report(j)
			d["publication"] = map[publication]string{complete: "complete", unchanged: "unchanged", uncertain: "unknown"}[status]
			d["expected_head"] = j.Tip
			d["target_path"] = j.Destination.Path
			if head, err := r.cwd.direct(j.Plan.Target); err == nil {
				d["observed_head"] = head
			}
		} else {
			d = r.report(j)
		}
		if gc {
			if !j.collectible() {
				continue
			}
			if _, e := os.Lstat(filepath.Join(r.jobPath(j), "worktree")); errors.Is(e, os.ErrNotExist) {
				continue
			}
			d["action"] = "check temporary worktree"
			if !dry {
				if e := r.collect(j); e != nil {
					d["error"] = Failure(e).Message
				}
			}
		}
		jobs = append(jobs, d)
	}
	for _, id := range r.syncIDs {
		d, err := r.inspectSync(id, gc, dry)
		if err != nil {
			if r.RecordIssues != nil {
				r.RecordIssues[r.path("integrations", id, "state.json")] = Failure(err).Message
			}
			continue
		}
		if d != nil {
			jobs = append(jobs, d)
		}
	}
	report := Fields{"jobs": jobs, "workspaces": r.Spaces}
	if !gc {
		if len(r.RecordIssues) > 0 {
			report["record_issues"] = r.RecordIssues
		}
		issues := map[string]string{}
		for _, w := range r.Spaces {
			if _, err := r.head(w, false); err != nil {
				issues[w.ID] = Failure(err).Message
			}
		}
		if len(issues) > 0 {
			report["workspace_issues"] = issues
		}
	}
	return report, nil
}

func (r *Repo) inspectSync(id string, gc, dry bool) (Fields, error) {
	path := r.path("integrations", id, "gen-1", "worktree")
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var j Job
	if err := readRecord(r.path("integrations", id, "state.json"), &j); err != nil {
		return nil, err
	}
	if !j.validRecord(id) || j.Generation != 1 || len(j.Plan.Sources) != 1 || j.Plan.Repo != r.common {
		return nil, problem("workspace_unverified", "invalid sync record for %s", id)
	}
	source := j.Plan.Sources[0]
	for _, w := range r.Spaces {
		if w.SyncID == id && gc {
			return nil, nil
		}
		// Older releases left completed syncs in publishing. Require
		// independent evidence of completion before removing a checkout.
		if w.ID == source.ID && w.State == "ready" && w.SyncID == "" && w.Initial != "" &&
			j.State == "publishing" && w.Start == j.Plan.Before && j.Step == len(j.Plan.Commits) {
			head, err := r.head(w, true)
			saved, refErr := r.cwd.rev(recoveryRef(w, &j))
			if err == nil && refErr == nil && head == j.Tip && saved == source.Head {
				j.State = "synced"
			}
		}
	}
	d := Fields{"kind": "sync", "job_id": id, "workspace_ids": []string{source.ID},
		"state": j.State, "integration_path": path, "integration_kept": j.Kept}
	if gc {
		if j.State != "synced" || j.Kept {
			return nil, nil
		}
		d["action"] = "check temporary worktree"
		if !dry {
			if err := r.collect(&j); err != nil {
				d["error"] = Failure(err).Message
			}
		}
	}
	return d, nil
}
