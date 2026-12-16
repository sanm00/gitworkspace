package gitworkspace

type publication int

const (
	uncertain publication = iota
	unchanged
	complete
)

func (r *Repo) publicationStatus(j *Job) publication {
	before := j.Destination
	if !oidPattern.MatchString(j.Tree) || !oidPattern.MatchString(j.Tip) || before.Branch == "" || before.Branch != j.Plan.Target || before.Head != j.Plan.Before || r.cwd.history() != nil {
		return uncertain
	}
	var dest checkout
	if before.Path != "" {
		dest = checkout(before.Path)
		if dest.verifyRepo(r, before.Admin) != nil {
			return uncertain
		}
		if j.ObservedRef != "" && j.ObservedRef != "refs/heads/"+before.Branch {
			return uncertain
		}
		ref, err := dest.symbolic("HEAD")
		if err != nil || ref != "refs/heads/"+before.Branch {
			j.ObservedRef = ref
			return uncertain
		}
	}
	actual, err := r.target(before.Branch)
	if err != nil {
		return uncertain
	}
	after := before
	after.Head = j.Tip
	if actual == after && (dest == "" || dest.inspect(j.Tree, "", "target_dirty", false) == nil) {
		return complete
	}
	if actual == before && (dest == "" || dest.inspect(before.Head, j.Tree, "target_dirty", false) == nil) {
		return unchanged
	}
	return uncertain
}

func (r *Repo) confirmPublished(j *Job) error {
	if j.Plan.Strategy == "stage" {
		j.State = "staged"
		return r.saveJob(j)
	}
	return r.record(j, j.Tip)
}

func (r *Repo) recoverPublication(j *Job, q Request) (Fields, error) {
	if q.Resume != "" {
		previous := j.ObservedRef
		switch r.publicationStatus(j) {
		case uncertain:
			if previous != j.ObservedRef {
				j.State = "recovery_required"
				if err := r.saveJob(j); err != nil {
					return nil, err
				}
			}
		case complete:
			if err := r.confirmPublished(j); err != nil {
				return nil, err
			}
			d := r.report(j)
			if j.State == "applied" {
				if err := r.cleanup(j); err != nil {
					d["warning"] = Failure(err).Message
				}
			}
			return d, nil
		case unchanged:
			// Restoring a pending job must never issue a second write in the
			// same invocation that inspected an interrupted publication.
			j.State = "pending"
			if err := r.saveJob(j); err != nil {
				return nil, err
			}
			return nil, r.jobError(j, problem("git_failed", "the target still matches its pre-publication state"))
		}
	}
	return nil, r.jobError(j, problem("recovery_required", "cannot verify the delivery to %q", j.Plan.Target))
}
