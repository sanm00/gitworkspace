package gitworkspace

import (
	"fmt"
	"slices"
)

type deliveryHistory struct {
	delivered map[string]*Job
	closed    map[string]string
}

func (r *Repo) deliveryHistory(target, exclude string) (deliveryHistory, error) {
	h := deliveryHistory{map[string]*Job{}, map[string]string{}}
	for _, j := range r.Jobs {
		if j.ID == exclude {
			continue
		}
		if j.State == "publishing" || j.State == "recovery_required" {
			if r.blocksPublication(j, target) {
				err := problem("recovery_required", "verify %s before publishing", j.ID)
				err.Details["blocking_jobs"] = []Fields{{"job_id": j.ID, "state": j.State}}
				err.Details["retryable"] = false
				return h, err
			}
		}
		if j.Plan.Target != target {
			continue
		}
		for _, c := range j.Plan.Commits {
			switch j.State {
			case "applied":
				h.delivered[c.ID] = j
			case "closed_unverified":
				h.closed[c.ID] = j.ID
			}
		}
	}
	return h, nil
}

func (r *Repo) checkDelivery(j *Job, head string) error {
	valid, err := r.cwd.ancestor(j.After, head)
	if err != nil || !valid {
		return problem("target_changed", "previous delivery %s is no longer reachable", j.ID)
	}
	return nil
}

// Integration releases the repository lock. Rebuild the commit selection
// under that lock even if another job left the target at the same commit.
func (r *Repo) checkDeliveryPlan(j *Job) error {
	p := j.Plan
	p.Sources = slices.Clone(p.Sources)
	for i := range p.Sources {
		p.Sources[i].Commits = nil
	}
	p.Existing = nil
	p.Commits = nil
	if _, err := r.plan(&p, j.ID); err != nil {
		return err
	}
	if p.Digest() != j.Digest || p.review() && !j.Approved {
		return reviewError(p, "plan_changed")
	}
	return nil
}

func (r *Repo) record(j *Job, after string) error {
	j.After = after
	j.State = "applied"
	file := r.path("deliveries", fmt.Sprintf("%s-%d.json", j.ID, j.Generation))
	if e := save(file, j); e != nil {
		return e
	}
	return r.saveJob(j)
}

// A crash may leave just the write intent, before a hook-induced HEAD switch
// could be recorded. Also protect the branch now occupying that checkout.
func (r *Repo) blocksPublication(j *Job, target string) bool {
	ref := "refs/heads/" + target
	if j.Plan.Target == target || j.ObservedRef == ref {
		return true
	}
	if j.Destination.Path == "" || j.ObservedRef != "" {
		return false
	}
	dest := checkout(j.Destination.Path)
	if dest.verifyRepo(r, j.Destination.Admin) != nil {
		return false
	}
	actual, err := dest.symbolic("HEAD")
	return err == nil && actual == ref
}
