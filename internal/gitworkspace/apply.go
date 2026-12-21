package gitworkspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
)

func (r *Repo) Apply(q Request) (Fields, error) {
	if e := r.cwd.history(); e != nil {
		return nil, e
	}
	if q.Abort != "" || q.Verify != "" || q.Resume != "" {
		j, e := r.findJob(q.Abort + q.Verify + q.Resume)
		if e != nil {
			return nil, e
		}
		return r.resume(j, q)
	}
	p, t, e := r.inputs(q)
	if e != nil {
		return nil, e
	}
	match, e := r.plan(&p, "")
	if e != nil {
		return nil, e
	}
	if match != nil {
		if !q.Dry {
			return r.resume(match, q)
		}
		if match.State == "staged" {
			return nil, r.jobError(match, problem("stage_unconfirmed", "verify %s", match.ID))
		}
	}
	if q.Accept != "" && q.Accept != p.Digest() {
		return nil, reviewError(p, "plan_changed")
	}
	if len(p.Commits) == 0 {
		state := "no_changes"
		if len(p.Existing) > 0 {
			state = "already_applied"
		}
		d := p.result(state)
		if q.Dry {
			d["state"] = "dry_run"
			d["planned_result"] = state
		}
		if q.Finish && state == "already_applied" {
			return r.finish(p, d)
		}
		return d, nil
	}
	if p.Strategy == "stage" && t.Path == "" {
		return nil, problem("target_checkout_required", "check out %s first", t.Branch)
	}
	if p.review() && q.Accept == "" {
		if q.Dry {
			return p.result("review_required"), nil
		}
		return nil, reviewError(p, "source_review_required")
	}
	j := &Job{Version: diskVersion, ID: ident("job"), Plan: p, Destination: t, Generation: 1, State: "planned", Approved: q.Accept != "", Digest: p.Digest()}
	if q.Dry {
		return r.preview(j, t)
	}
	if e = r.createJob(j); e != nil {
		return nil, e
	}
	lock, e := r.jobLock(j)
	if e != nil {
		return nil, e
	}
	defer lock.Close()
	return r.execute(j, t, q)
}
func reviewError(p Plan, code string) *Error {
	e := problem(code, "review commits and confirm the plan with --accept-plan")
	e.Details = p.result("review_required")
	e.Details["next_action"] = "review_plan"
	return e
}
func (r *Repo) jobLock(j *Job) (*os.File, error) {
	return lockFile(r.path("integrations", j.ID, "job.lock"), 0)
}
func (r *Repo) preview(j *Job, t Target) (data Fields, err error) {
	tmp := &Job{ID: ident("preview"), Preview: true, Plan: j.Plan, Digest: j.Digest, Generation: j.Generation, State: "planned"}
	if err = ensureDir(r.path("integrations", tmp.ID)); err != nil {
		return nil, err
	}
	defer func() {
		if e := r.dropPreview(tmp); e != nil {
			err = problem("workspace_unverified", "the preview directory could not be safely removed: %q", r.integration(tmp))
		}
	}()
	if err = r.integrate(tmp); err == nil {
		err = r.publish(tmp, t)
	}
	if err != nil {
		if e, ok := err.(*Error); ok && e.Code == "merge_conflict" {
			e.Message = "preview found conflicts; run apply without --dry-run to resolve them"
		}
		return nil, r.jobError(tmp, err)
	}
	d := tmp.Plan.result("dry_run")
	d["can_apply"] = tmp.State != "no_net_changes"
	if tmp.State == "no_net_changes" {
		d["planned_result"] = tmp.State
	}
	if j.State == "awaiting_review" {
		d["job_id"] = j.ID
	}
	return d, nil
}
func (r *Repo) execute(j *Job, t Target, q Request) (Fields, error) {
	if j.State == "planned" || j.State == "conflict" || j.State == "integrating" {
		// The job lock protects its worktree while other jobs prepare independently.
		r.Close()
		err := r.integrate(j)
		if e := r.acquire(context.Background()); e != nil {
			return nil, e
		}
		if e := r.reload(); e != nil {
			return nil, e
		}
		if err != nil {
			if j.State == "integrating" {
				j.State = "failed"
				if e := r.saveJob(j); e != nil {
					return nil, e
				}
			}
			return nil, r.jobError(j, err)
		}
	}
	err := r.publish(j, t)
	if err != nil {
		if j.State == "ready" {
			j.State = "pending"
		}
		if j.State == "publishing" || j.State == "applied" || j.State == "staged" {
			j.State = "recovery_required"
			err = problem("recovery_required", "could not save the delivery result for %q", t.Branch)
		}
		if e := r.saveJob(j); e != nil {
			return nil, problem("recovery_required", "could not save the state of job %s", j.ID)
		}
		var failure *Error
		if j.State == "pending" && !q.replanned && !j.Manual && errors.As(err, &failure) && failure.Code == "target_changed" {
			current, check := r.target(j.Plan.Target)
			if check == nil && current.Head != j.Plan.Before && current.Path == t.Path && current.Admin == t.Admin {
				q.replanned = true
				return r.continueLocked(j, q)
			}
		}
		return nil, r.jobError(j, err)
	}
	d := r.report(j)
	d["target_updated"] = j.State == "applied"
	d["index_updated"] = j.State == "staged"
	if j.State == "applied" || j.State == "no_net_changes" {
		if e := r.cleanup(j); e != nil {
			d["warning"] = Failure(e).Message
		}
	}
	if q.Finish && j.State == "applied" {
		return r.finish(j.Plan, d)
	}
	return d, nil
}
func (r *Repo) resume(j *Job, q Request) (Fields, error) {
	lock, e := r.jobLock(j)
	if e != nil {
		return nil, e
	}
	defer lock.Close()
	if q.Verify != "" {
		if j.State != "staged" {
			return nil, problem("invalid_argument", "only staged jobs support --verify")
		}
		return r.verify(j, false)
	}
	if q.Resume != "" && (q.Accept != "" || q.Dry) && j.State != "awaiting_review" {
		return nil, problem("invalid_argument", "no pending plan review")
	}
	if j.State == "publishing" || j.State == "recovery_required" {
		return r.recoverPublication(j, q)
	}
	if q.Abort != "" {
		return r.abort(j, q.KeepIntegration)
	}
	switch j.State {
	case "integrating":
		if q.Resume == "" || j.Snapshot == "" || r.checkIntegration(j) != nil {
			return nil, r.jobError(j, problem("recovery_required", "verify the interrupted step of %s", j.ID))
		}
		if actual, err := r.integration(j).fingerprint(); err != nil || actual != j.Snapshot {
			return nil, r.jobError(j, problem("recovery_required", "unconfirmed changes since step %d", j.Step))
		}
	case "staged":
		if q.Resume == "" {
			report, e := r.verify(j, false)
			if e != nil {
				return nil, e
			}
			if report["verification"] == "pending_commit" {
				return report, nil
			}
		}
		return r.verify(j, true)
	case "conflict":
		if q.Resume == "" {
			return nil, r.jobError(j, problem("merge_conflict", "continue %s", j.ID))
		}
	case "ready", "pending", "planned", "awaiting_review":
	case "applied", "already_applied":
		return r.report(j), nil
	default:
		return nil, r.jobError(j, problem("recovery_required", "inspect %s before continuing", j.ID))
	}
	return r.continueLocked(j, q)
}

func (r *Repo) continueLocked(j *Job, q Request) (Fields, error) {
	req := Request{Into: j.Plan.Target, Strategy: j.Plan.Strategy}
	for _, s := range j.Plan.Sources {
		req.IDs = append(req.IDs, s.ID)
	}
	p, t, e := r.inputs(req)
	if e != nil {
		return nil, r.jobError(j, e)
	}
	if original := j.Destination; original.Branch != "" && (t.Path != original.Path || t.Admin != original.Admin) {
		return nil, r.jobError(j, problem("target_changed", "the checkout for %q changed since planning", t.Branch))
	}
	if !p.same(j.Plan) {
		return nil, r.jobError(j, problem("source_changed", "source moved; preserve or abort %s", j.ID))
	}
	if _, err := r.deliveryHistory(j.Plan.Target, j.ID); err != nil {
		return nil, r.jobError(j, err)
	}
	if p.Before != j.Plan.Before {
		q.replanned = true
		if ok, err := r.cwd.ancestor(j.Plan.Before, p.Before); !ok || err != nil || j.State == "conflict" || j.Manual || q.Dry {
			return nil, r.jobError(j, problem("target_changed", "target moved; review previous work"))
		}
		if _, e = r.plan(&p, j.ID); e != nil {
			return nil, e
		}
		if j.Admin != "" {
			if e = r.cleanup(j); e != nil {
				return nil, e
			}
		}
		old := j.Plan.Before
		gen := j.Generation + 1
		p.Revision = fmt.Sprintf("%s/%d", j.ID, gen)
		*j = Job{Version: diskVersion, ID: j.ID, Previous: old, Generation: gen, Plan: p, Destination: t, Digest: p.Digest(), State: "planned", Approved: j.Approved || p.review()}
		if j.Approved {
			j.State = "awaiting_review"
		}
		if e = r.saveJob(j); e != nil {
			return nil, e
		}
	}
	if j.State == "awaiting_review" {
		if q.Accept != j.Digest || q.Resume == "" {
			return nil, r.jobError(j, problem("plan_changed", "review generation %d", j.Generation))
		}
		if q.Dry {
			return r.preview(j, t)
		}
		j.State = "planned"
	} else if q.Accept != "" && q.Accept != j.Digest {
		return nil, r.jobError(j, problem("plan_changed", "plan changed"))
	}
	if len(j.Plan.Commits) == 0 {
		j.State = "already_applied"
		return r.report(j), r.saveJob(j)
	}
	if j.State == "pending" {
		j.State = "ready"
	}
	return r.execute(j, t, q)
}
func (r *Repo) verify(j *Job, confirm bool) (Fields, error) {
	d := r.report(j)
	status := "unknown"
	t, e := r.target(j.Plan.Target)
	var matched string
	if e == nil {
		ok, err := r.cwd.ancestor(j.Plan.Before, t.Head)
		if ok && err == nil {
			status = "diverged"
			lines, err := r.cwd.git("log", "--format=%H %T %P", j.Plan.Before+".."+t.Head)
			if err != nil {
				return nil, err
			}
			for _, line := range strings.Split(lines, "\n") {
				f := strings.Fields(line)
				if len(f) == 3 && f[1] == j.Tree && f[2] == j.Plan.Before {
					matched = f[0]
					status = "exact"
					break
				}
			}
			if t.Head == j.Plan.Before && t.Path != "" && checkout(t.Path).inspect(j.Tree, "", "target_dirty", false) == nil {
				status = "pending_commit"
			}
			d["expected"], _ = r.cwd.git("diff", "--stat", j.Plan.Before, j.Tree)
			d["different"], _ = r.cwd.git("diff", "--stat", j.Tree, t.Head)
			if t.Path != "" {
				d["uncommitted"], _ = checkout(t.Path).git("status", "--short")
			}
		}
	}
	d["verification"] = status
	d["matched"] = matched
	if !confirm {
		return d, nil
	}
	if status != "exact" {
		err := problem("stage_unconfirmed", "cannot confirm the staged changes as a single commit")
		err.Details = d
		return nil, err
	}
	if e = r.record(j, matched); e != nil {
		return nil, e
	}
	d = r.report(j)
	if e = r.cleanup(j); e != nil {
		d["warning"] = Failure(e).Message
	}
	return d, nil
}
