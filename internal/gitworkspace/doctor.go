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
