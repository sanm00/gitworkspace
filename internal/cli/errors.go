package cli

import (
	"fmt"
	"io"
	"maps"
	"strings"
	"unicode"
	"unicode/utf8"

	gw "github.com/sanm00/gitworkspace/internal/gitworkspace"
)

// Keep human guidance separate from the codes and job fields used by scripts.
func describeError(o options, err error) *gw.Error {
	failure := *gw.Failure(err)
	failure.Details = maps.Clone(failure.Details)
	if failure.Details == nil {
		failure.Details = gw.Fields{}
	}
	d := failure.Details
	msg := failure.Message
	switch failure.Code {
	case "target_dirty":
		msg = "the target checkout has local changes. " + sentence(msg)
	case "workspace_dirty":
		msg = "the source workspace has local changes. " + sentence(msg)
	case "delivery_overlap":
		msg = "another delivery already includes some of these commits"
	case "merge_conflict":
		msg = "the changes conflict in the integration workspace"
		if o.command == "sync" {
			msg = "the changes conflict in the sync checkout"
		} else if d["job_id"] == nil {
			msg = "the preview found conflicts"
		}
	case "source_review_required":
		msg = "some commits need your approval before delivery"
	case "plan_changed":
		msg = "the delivery plan changed. The previous approval no longer applies"
	case "target_required":
		if d["reason"] == nil {
			msg = "the selected workspaces have no common default target"
		}
	case "non_fast_forward":
		msg = "the selected commits cannot be fast-forwarded in this order"
	case "workspace_required":
		if o.command == "commit" && d["reason"] != "no_workspaces" {
			msg = "gws commit must run inside a writable workspace"
		}
	case "stage_unconfirmed":
		switch d["verification"] {
		case "pending_commit":
			msg = "the changes are staged but have not been committed"
		case "diverged":
			msg = "the target does not contain the expected single commit"
		case "unknown":
			msg = "there is not enough evidence to confirm this delivery"
		}
	}
	failure.Message = sentence(msg)
	d["hint"] = nextStep(o, &failure)
	return &failure
}

func sentence(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "The operation could not be completed."
	}
	first, size := utf8.DecodeRuneInString(s)
	if !strings.HasPrefix(s, "gws ") {
		s = string(unicode.ToUpper(first)) + s[size:]
	}
	if !strings.HasSuffix(s, ".") {
		s += "."
	}
	return s
}

func nextStep(o options, e *gw.Error) string {
	d := e.Details
	job, _ := d["job_id"].(string)
	if state, ok := d["sync_state"].(string); ok {
		id := d["workspace_ids"].([]string)[0]
		resume := "gws sync " + id + " --continue"
		switch d["reason"] {
		case "sync_cwd":
			return "Return to the workspace root and run " + resume
		case "ignore_change":
			return "Move the file outside the workspace, then run " + resume + " or gws sync " + id + " --abort"
		}
		if state == "prepared" {
			return "Check the commit hook and preserve any edits in the sync checkout. Retry with " + resume + " or gws sync " + id + " --abort --keep-integration"
		}
		if state == "publishing" {
			return "Keep the index and files intact. Check Git locks and hooks, then verify the update with " + resume
		}
		if state == "conflict" {
			return "Resolve and stage conflicts in the sync checkout. Return to the original checkout and run " + resume + " or gws sync " + id + " --abort"
		}
		return "Check the workspace and preserve local files. After addressing the error, run " + resume + " or gws sync " + id + " --abort"
	}
	switch d["reason"] {
	case "sync_checkout":
		id := d["workspace_ids"].([]string)[0]
		return "Return to the original checkout and use gws sync " + id + " --continue or gws sync " + id + " --abort."
	case "not_git_repository":
		return "Open an existing Git checkout. For a new project, run git init first."
	case "git_missing":
		return "Install Git or add it to PATH, then run git --version."
	case "identity_missing":
		return "Set your Git identity in this repository, then try again.\n  git config user.name \"Your Name\"\n  git config user.email \"you@example.com\""
	case "repository_owner":
		return "Check who owns this checkout before using Git here."
	case "access_denied":
		return "Check your access to the repository and its working directory."
	case "disk_full":
		return "Free disk space, then inspect the saved state with gws doctor."
	case "missing_path":
		return "Check the path and run git worktree list to locate the checkout."
	case "checkout_created":
		return "Inspect this workspace and the post-checkout hook with git status and gws doctor before creating another workspace."
	case "worktree_locked":
		return "Check git worktree list --verbose and the lock reason. Only unlock the worktree if it is safe to remove."
	case "different_delivery_target":
		return "Check the existing delivery. Use gws rm ID for cleanup alone, or choose a target explicitly with gws finish ID --into BRANCH."
	case "current_workspace":
		return "Return to the original checkout (exit the workspace shell), then retry gws rm ID."
	case "shell_failed":
		return "Check SHELL or open the workspace directory directly."
	case "unborn_branch":
		if d["has_other_refs"] == true {
			return "Choose an existing branch or tag as the starting point.\n  git branch --all\n  git tag --list\n  gws new --base REF"
		}
		if d["empty_worktree"] == true {
			return "Create the first commit, then retry gws new.\nTo start with an empty commit, run\n  git commit --allow-empty -m \"Initial commit\""
		}
		return "Create the first commit with the files you choose.\nReplace FILE with a path from git status.\n  git status --short\n  git add -- FILE\n  git diff --cached\n  git commit -m \"Initial commit\"\nThen retry gws new."
	case "no_workspaces":
		return "Create a workspace first with gws new feature."
	}
	if job != "" && d["integration_path"] != nil && (e.Code == "workspace_unverified" || e.Code == "target_changed" || e.Code == "source_changed") {
		return "Inspect the integration directory. To close the job and keep its files, run gws apply --abort " + job + " --keep-integration."
	}
	switch e.Code {
	case "skill_exists":
		return "Review the existing file. Use gws skill install DIR --force to replace it."
	case "skill_install_failed":
		return "Check the skills directory, permissions and symbolic links, then retry."
	case "git_failed":
		if job != "" && d["state"] == "pending" {
			return "Inspect Git permissions, locks and hooks. Retry with gws apply --continue " + job + " or cancel with gws apply --abort " + job + "."
		}
	case "invalid_argument":
		cmd, ok := lookupCommand(o.command)
		if !ok {
			return "Run gws --help to list commands."
		}
		return "Run gws help " + cmd.name + " for examples.\n  gws " + cmd.usage[0]
	case "unsupported_repository":
		return "Run gws from a non-bare Git checkout."
	case "base_required":
		return "Use the detached commit with gws new --base HEAD, or choose a branch."
	case "git_ref_not_found":
		return "List available branches and tags, then choose a valid base.\n  git branch --all\n  git tag --list\n  gws new --base REF"
	case "history_incomplete":
		return "Use a complete clone or fetch the missing history with git fetch --unshallow."
	case "git_history_override":
		return "Inspect git replace -l and any grafts. Use a checkout with unmodified history."
	case "workspace_required", "workspace_not_found", "workspace_ambiguous":
		if o.command == "commit" {
			return "Run gws ls, then enter the workspace with gws use ID."
		}
		return "Run gws ls -v and use the workspace ID from the first column."
	case "workspace_read_only":
		return "Create a writable workspace with gws new NAME --type dev."
	case "workspace_dirty":
		if o.command == "rm" {
			return "Check git status --ignored in this workspace. Save local files before removal."
		}
		return "Review git status in the source workspace and commit the intended changes."
	case "nothing_staged":
		return "Check your changes, stage the intended files, then retry the commit.\n  git status --short\n  git add -- FILE"
	case "workspace_busy", "target_busy":
		return "Check git status in the affected checkout and gws doctor for active jobs."
	case "workspace_unverified":
		return "Keep local files in place. Compare git worktree list with gws doctor."
	case "workspace_unpublished":
		return "Review the commits with gws log ID and confirm delivery before removal."
	case "target_required", "target_ref_invalid":
		return "Run git branch --list and specify one local target with --into BRANCH."
	case "target_checkout_required":
		return "Check git worktree list and open the target in a worktree before staging."
	case "target_dirty":
		return "Review git status in the target checkout and save your work first."
	case "target_path_collision":
		return "Move the conflicting local file or directory to a safe location first."
	case "target_changed":
		return "Check the target history with git log and inspect the job with gws doctor."
	case "source_changed":
		return "Check the source commits with gws log ID and review the original job before retrying."
	case "source_history_unsupported":
		return "Inspect gws log ID. Select a linear series of commits without merges."
	case "non_fast_forward":
		return "Preview a linear replay without --ff-only using gws apply ID --dry-run."
	case "delivery_overlap":
		return "Inspect the listed jobs with gws doctor before applying another batch."
	case "source_review_required", "plan_changed":
		if job != "" {
			return "Review the new plan before confirming it with gws apply --continue " + job + " --accept-plan HASH."
		}
		return "Review the commits below. If you approve, repeat the request with --accept-plan HASH."
	case "stage_unconfirmed":
		if d["verification"] == "pending_commit" {
			return "Review git diff --cached in the target checkout. After committing, run\n  gws apply --continue " + job
		}
		if job != "" {
			return "Check the batch with gws apply --verify " + job + " before confirming it."
		}
		return "Check the original staged batch with gws doctor."
	case "merge_conflict":
		if job == "" {
			return "Run gws apply without --dry-run to resolve conflicts in an isolated worktree."
		}
		return "Resolve the conflicts in the integration directory and stage the resolved files."
	case "integration_busy":
		return "Inspect git status in the integration directory. Preserve any manual edits."
	case "sync_busy":
		return "Check gws status ID, then use gws sync ID --continue or gws sync ID --abort."
	case "job_ambiguous":
		return "Select a workspace or use gws apply --" + o.command + " JOB with the full job ID."
	case "editor_failed":
		return "Set GWS_EDITOR to an editor executable or use gws path ID."
	case "job_not_found":
		return "Run gws doctor to find the job ID, then retry with that ID."
	case "empty_commit":
		return "Compare the source commit with the target before making a new plan."
	case "git_policy_conflict":
		if job != "" && d["state"] == "pending" {
			return "Check the repository policy. Retry with gws apply --continue " + job + " or cancel with gws apply --abort " + job + "."
		}
		return "Check the checkout, Git configuration and file attributes before retrying."
	case "hook_rejected":
		return "Check the repository's commit hooks and signing settings."
	case "recovery_required":
		if job != "" && (d["state"] == "recovery_required" || d["state"] == "publishing") {
			return "Inspect gws doctor and the affected branches. To verify the saved result, run gws apply --continue " + job + "."
		}
		return "Run gws doctor and verify the target before retrying or cleaning up."
	case "state_version_unsupported":
		return "Preserve the state files. Check the gws version and your metadata backup."
	case "state_lock_timeout":
		return "Wait for other gws commands to finish. Check gws doctor before retrying."
	case "finish_cleanup_failed":
		return "Delivery is complete. Check gws status ID, save local files, then run gws rm ID."
	}
	switch d["operation"] {
	case "fetch":
		return "Check git remote -v and access to origin, then retry the fetch."
	case "commit":
		return "Check git status, commit hooks and signing settings in the workspace."
	case "worktree":
		return "Inspect git worktree list and gws doctor before trying again."
	case "add":
		return "Run git status in the workspace and check file permissions."
	}
	if o.command == "doctor" {
		return "Check git status, git worktree list and access to the Git directory."
	}
	return "Check git status and gws doctor before retrying."
}

func renderError(out io.Writer, e *gw.Error) {
	d := e.Details
	fmt.Fprintln(out, "Error ", e.Message)
	for _, field := range []struct{ label, key string }{
		{"Path", "path"}, {"Worktree", "worktree_path"}, {"Target", "target_branch"}, {"Job", "job_id"}, {"Integration", "integration_path"},
		{"Recovery", "recovery_ref"}, {"Expected", "expected_ref"}, {"Observed", "observed_head_ref"},
	} {
		if v := d[field.key]; v != nil {
			fmt.Fprintf(out, "  %-12s%v\n", field.label, v)
		}
	}
	if ids, ok := d["workspace_ids"].([]string); ok && len(ids) > 0 {
		fmt.Fprintln(out, "  Workspaces ", strings.Join(ids, ", "))
	}
	if files, ok := d["conflicts"].([]string); ok && len(files) > 0 {
		fmt.Fprintf(out, "  Conflicts   %q\n", files)
	}
	if jobs, ok := d["blocking_jobs"].([]gw.Fields); ok {
		for _, job := range jobs {
			if job["workspace_ids"] != nil {
				fmt.Fprintf(out, "  Candidate   %v  %v → %v (%v)\n", job["job_id"], job["workspace_ids"], job["target_branch"], job["state"])
			} else {
				fmt.Fprintf(out, "  Blocked by  %v (%v)\n", job["job_id"], job["state"])
			}
		}
	}
	fmt.Fprintf(out, "\nNext   %s\n", strings.ReplaceAll(d["hint"].(string), "\n", "\n       "))
	if job, ok := d["job_id"].(string); ok && job != "" {
		switch e.Code {
		case "target_dirty", "target_path_collision", "merge_conflict", "target_busy", "target_checkout_required":
			fmt.Fprintf(out, "       gws apply --continue %s\n", job)
		}
	}
	if e.Code == "source_review_required" || e.Code == "plan_changed" {
		fmt.Fprintln(out)
		renderPlan(out, d)
	}
}
