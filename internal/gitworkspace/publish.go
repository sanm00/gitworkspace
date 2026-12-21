package gitworkspace

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Run the identical patch against a private index before touching the target.
func (c checkout) rehearse(dir, base, tree, patch string) error {
	tmp, e := os.MkdirTemp(dir, "index-")
	if e != nil {
		return e
	}
	defer os.Remove(tmp)
	index := filepath.Join(tmp, "index")
	defer os.Remove(index)
	if _, e = c.runIndex(index, "", "read-tree", base); e != nil {
		return e
	}
	if _, e = c.runIndex(index, patch, "-c", "apply.ignoreWhitespace=no", "apply", "--cached", "--whitespace=nowarn"); e != nil {
		return e
	}
	got, e := c.runIndex(index, "", "write-tree")
	if e != nil {
		return e
	}
	if strings.TrimSpace(got) != tree {
		return problem("git_policy_conflict", "patch does not reproduce the candidate tree")
	}
	return nil
}

func (r *Repo) validate(j *Job, t Target) error {
	if e := r.cwd.history(); e != nil {
		return e
	}
	for _, s := range j.Plan.Sources {
		w, e := r.Resolve(s.ID)
		if e != nil {
			return e
		}
		head, e := r.head(w, true)
		if e != nil {
			return e
		}
		if head != s.Head || w.Start != s.Start {
			return problem("source_changed", "source %s moved", s.ID)
		}
		if err := checkout(w.Path).inspect(head, "", "workspace_dirty", false); err != nil {
			return problem("source_changed", "workspace %q changed during integration", s.ID)
		}
	}
	actual, e := r.target(t.Branch)
	if e != nil {
		return e
	}
	if actual != t || t.Head != j.Plan.Before {
		return problem("target_changed", "%s changed during integration", t.Branch)
	}
	if e = r.checkIntegration(j); e != nil {
		return e
	}
	c := r.integration(j)
	if sig, e := c.fingerprint(); e != nil || sig != j.Snapshot {
		return problem("integration_busy", "candidate changed")
	}
	if e = c.inspect(j.Tree, "", "integration_busy", true); e != nil {
		return e
	}
	if t.Path == "" {
		if j.Plan.Strategy == "stage" {
			return problem("target_checkout_required", "check out %s in a worktree", t.Branch)
		}
		return nil
	}
	dest := checkout(t.Path)
	if e = dest.verifyRepo(r, t.Admin); e != nil {
		return e
	}
	if err := dest.inspect(t.Head, j.Tree, "target_dirty", false); err != nil {
		failure := Failure(err)
		failure.Details["worktree_path"] = t.Path
		return failure
	}
	return nil
}

func (r *Repo) publish(j *Job, t Target) error {
	stage := j.Plan.Strategy == "stage"
	var patch string
	c := checkout(t.Path)
	if stage {
		base, e := r.cwd.rev(t.Head + "^{tree}")
		if e != nil {
			return e
		}
		if j.Tree == base {
			j.State = "no_net_changes"
			return r.saveJob(j)
		}
	} else if ok, e := r.cwd.ancestor(t.Head, j.Tip); e != nil || !ok {
		return problem("non_fast_forward", "candidate diverged")
	}
	if e := r.validate(j, t); e != nil {
		return e
	}
	if stage {
		var e error
		patch, e = r.cwd.run("", "diff", "--binary", "--full-index", "--no-ext-diff", "--no-textconv", "--no-renames", "--src-prefix=a/", "--dst-prefix=b/", t.Head, j.Tree, "--")
		if e != nil {
			return e
		}
		if _, e = c.run(patch, "-c", "apply.ignoreWhitespace=no", "apply", "--check", "--index", "--whitespace=nowarn"); e != nil {
			return problem("git_policy_conflict", "the combined changes cannot be staged safely on %q", t.Branch)
		}
		if e = c.rehearse(r.jobPath(j), t.Head, j.Tree, patch); e != nil {
			return e
		}
	} else if t.Path != "" {
		if verify, err := c.git("config", "--bool", "--get", "merge.verifySignatures"); err != nil && !exited(err, 1) {
			return err
		} else if verify == "true" && c.do("verify-commit", j.Tip) != nil {
			return problem("git_policy_conflict", "Git requires a verified signature on the candidate commit")
		}
		if opt, e := c.git("config", "--get", "branch."+t.Branch+".mergeOptions"); e == nil {
			for _, f := range strings.Fields(opt) {
				if f != "--squash" && f != "--no-ff" && f != "--ff-only" {
					return problem("git_policy_conflict", "unsupported branch merge options")
				}
			}
		} else if !exited(e, 1) {
			return e
		}
	}
	if j.Preview {
		return nil
	}
	j.Destination = t
	j.State = "publishing"
	if e := r.saveJob(j); e != nil {
		return e
	}
	if e := r.validate(j, t); e != nil {
		j.State = "ready"
		return e
	}
	var writeErr error
	switch {
	case stage:
		_, writeErr = c.run(patch, "-c", "apply.ignoreWhitespace=no", "apply", "--index", "--whitespace=nowarn")
	case t.Path == "":
		writeErr = r.cwd.do("update-ref", "--no-deref", "refs/heads/"+t.Branch, j.Tip, t.Head)
	default:
		writeErr = c.do("merge", "--ff-only", "--no-squash", "--no-autostash", "--no-overwrite-ignore", j.Tip)
	}
	switch r.publicationStatus(j) {
	case complete:
		return r.confirmPublished(j)
	case unchanged:
		if writeErr != nil {
			j.State = "pending"
			return problem("git_failed", "Git rejected the update to %q. The target is unchanged", t.Branch)
		}
	}
	j.State = "recovery_required"
	return problem("recovery_required", "cannot verify the result on %q", t.Branch)
}
func (r *Repo) report(j *Job) Fields {
	d := j.Plan.result(j.State)
	delete(d, "can_apply")
	if j.Preview {
		d["can_apply"] = false
	}
	d["generation"] = j.Generation
	d["job_id"] = j.ID
	d["target_before"] = j.Plan.Before
	var ids []string
	for _, s := range j.Plan.Sources {
		ids = append(ids, s.ID)
	}
	d["workspace_ids"] = ids
	if j.State == "applied" {
		d["target_after"] = j.After
		var mapping []Fields
		for i, c := range j.Plan.Commits {
			id := j.After
			if i < len(j.Results) {
				id = j.Results[i]
			}
			mapping = append(mapping, Fields{"source": c.ID, "result": id})
		}
		d["commit_map"] = mapping
	}
	if j.State == "publishing" || j.State == "recovery_required" {
		d["target_updated"] = nil
		d["index_updated"] = nil
		d["retryable"] = false
		d["expected_ref"] = "refs/heads/" + j.Plan.Target
		d["observed_head_ref"] = nil
		d["affected_refs"] = nil
		if j.ObservedRef != "" {
			d["observed_head_ref"] = j.ObservedRef
			if j.ObservedRef != d["expected_ref"] {
				d["affected_refs"] = []string{"refs/heads/" + j.Plan.Target, j.ObservedRef}
			}
		}
	}
	if j.State == "awaiting_review" {
		d["previous_target"] = j.Previous
		d["next_action"] = "review_plan"
	}
	if j.State == "pending" {
		d["next_action"] = "continue"
		d["retryable"] = true
	}
	if j.State == "conflict" {
		d["conflicts"] = j.Conflicts
		d["next_action"] = "resolve"
	}
	if j.Kept {
		d["integration_kept"] = true
	}
	if j.Admin != "" && (j.active() || j.Kept || j.State == "failed" && j.Snapshot != "") {
		d["integration_path"] = string(r.integration(j))
	}
	if j.Preview {
		d["job_id"] = nil
		delete(d, "integration_path")
		delete(d, "next_action")
	}
	return d
}
func (r *Repo) jobError(j *Job, err error) error {
	var e *Error
	if !errors.As(err, &e) {
		e = Failure(err)
	}
	if e.Code == "command_failed" {
		e.Code = "git_failed"
	}
	for k, v := range r.report(j) {
		if _, ok := e.Details[k]; !ok {
			e.Details[k] = v
		}
	}
	return e
}
