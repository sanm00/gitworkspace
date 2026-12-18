package gitworkspace

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func (r *Repo) integration(j *Job) checkout { return checkout(filepath.Join(r.jobPath(j), "worktree")) }
func (c checkout) otherIndex(conflicts []string) (string, error) {
	listing, e := c.git("ls-files", "--stage", "-z")
	if e != nil {
		return "", e
	}
	h := sha256.New()
	for _, line := range splitZ(listing) {
		_, path, _ := strings.Cut(line, "\t")
		if !slices.Contains(conflicts, path) {
			fmt.Fprintf(h, "%s\x00", line)
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
func (c checkout) fingerprint() (string, error) {
	index, e := c.otherIndex(nil)
	if e != nil {
		return "", e
	}
	h := sha256.New()
	h.Write([]byte(index))
	root := string(c)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if d.IsDir() || path == filepath.Join(root, ".git") {
			return nil
		}
		info, e := d.Info()
		if e != nil {
			return e
		}
		b, e := blob(path, info, true)
		if e != nil {
			return e
		}
		fmt.Fprintf(h, "%s\x00%s%s", path, b.mode, b.oid)
		return nil
	})
	return hex.EncodeToString(h.Sum(nil)), err
}
func (r *Repo) checkIntegration(j *Job) error {
	c := r.integration(j)
	if e := c.verifyRepo(r, j.Admin); e != nil {
		return e
	}
	if branch, e := c.symbolic("HEAD"); e != nil || branch != "" {
		return problem("integration_busy", "integration must be detached")
	}
	if head, e := c.rev("HEAD"); e != nil || head != j.Tip {
		return problem("integration_busy", "unexpected integration HEAD at %s", c)
	}
	if op, e := operation(j.Admin); e != nil || op != "" {
		return problem("integration_busy", "unexpected operation %s at %s", op, c)
	}
	return nil
}
func (r *Repo) discard(j *Job) error {
	c := r.integration(j)
	if _, e := os.Lstat(string(c)); os.IsNotExist(e) {
		return nil
	}
	if e := r.checkIntegration(j); e != nil {
		return e
	}
	if err := checkUnlocked(j.Admin, string(c)); err != nil {
		return err
	}
	sig, e := c.fingerprint()
	if e != nil || sig != j.Snapshot || sig == "" {
		return problem("workspace_unverified", "preserved changed integration %s", c)
	}
	if r.inside(string(c)) {
		// A confirmed result is already reachable. The caller's checkout
		// can be collected later without holding the job's private refs.
		if j.State == "applied" {
			if err := r.releasePins(j); err != nil {
				return err
			}
		}
		return problem("integration_busy", "leave %s before cleanup, then run gws gc", c)
	}
	// A forced removal is allowed only for our verified temporary index and files.
	return checkout(r.common).do("worktree", "remove", "--force", string(c))
}
func (r *Repo) pin(j *Job, kind, id string) error {
	if j.Preview {
		return nil
	}
	ref := fmt.Sprintf("refs/gws/integrations/%s/%d/%s", j.ID, j.Generation, kind)
	return r.cwd.do("update-ref", "--no-deref", ref, id, "")
}
func (r *Repo) begin(j *Job) error {
	if e := ensureDir(r.jobPath(j)); e != nil {
		return e
	}
	if !j.Preview {
		if e := save(filepath.Join(r.jobPath(j), "plan.json"), j.Plan); e != nil {
			return e
		}
		if e := r.pin(j, "target", j.Plan.Before); e != nil {
			return e
		}
		for i, s := range j.Plan.Sources {
			if e := r.pin(j, fmt.Sprintf("input-%d", i), s.Head); e != nil {
				return e
			}
		}
	}
	j.State = "integrating"
	j.Tip = j.Plan.Before
	if e := r.saveJob(j); e != nil {
		return e
	}
	c := r.integration(j)
	if e := r.cwd.do("worktree", "add", "--quiet", "--detach", string(c), j.Tip); e != nil {
		return e
	}
	var e error
	j.Admin, e = c.admin()
	if e != nil {
		return e
	}
	if e = r.checkIntegration(j); e != nil {
		return e
	}
	if e = c.inspect(j.Tip, "", "integration_busy", true); e != nil {
		return e
	}
	j.Tree, e = c.rev("HEAD^{tree}")
	if e != nil {
		return e
	}
	j.Snapshot, e = c.fingerprint()
	if e != nil {
		return e
	}
	return r.saveJob(j)
}
func (r *Repo) integrate(j *Job) error {
	c := r.integration(j)
	if j.State == "planned" {
		if e := r.begin(j); e != nil {
			return e
		}
	}
	if e := r.checkIntegration(j); e != nil {
		return e
	}
	for j.Step < len(j.Plan.Commits) {
		change := j.Plan.Commits[j.Step]
		if j.State == "prepared" {
			// A failed commit left the replay staged. Only retry the exact
			// index and files verified before the hook was invoked.
			if sig, err := c.fingerprint(); err != nil || sig != j.Snapshot {
				return problem("integration_busy", "prepared sync files changed in %s", c)
			}
		} else if j.State == "conflict" {
			remaining, e := c.git("ls-files", "-u", "-z")
			if e != nil {
				return e
			}
			if remaining != "" {
				return problem("merge_conflict", "resolve files at %s", c)
			}
			other, e := c.otherIndex(j.Conflicts)
			if e != nil || other != j.OtherIndex {
				return problem("integration_busy", "non-conflicting paths changed in %s", c)
			}
			if e = c.inspect("", "", "integration_busy", true); e != nil {
				return e
			}
			j.Manual = true
		} else {
			if sig, e := c.fingerprint(); e != nil || sig != j.Snapshot {
				return problem("integration_busy", "unexpected changes in %s", c)
			}
			if change.Action == "reuse" {
				if change.Parent != j.Tip {
					return problem("non_fast_forward", "parent mismatch")
				}
				if e := c.do("switch", "--quiet", "--detach", change.ID); e != nil {
					return e
				}
				j.Tip = change.ID
			} else if e := c.do("cherry-pick", "--no-commit", change.ID); e != nil {
				unmerged, err := c.git("diff", "--name-only", "--diff-filter=U", "-z")
				if err != nil || unmerged == "" {
					return e
				}
				j.State = "conflict"
				j.Conflicts = splitZ(unmerged)
				j.OtherIndex, err = c.otherIndex(j.Conflicts)
				if err != nil {
					return err
				}
				if extra, err := c.git("ls-files", "--others", "-z"); err == nil && extra == "" {
					j.Snapshot, err = c.fingerprint()
					if err != nil {
						return err
					}
				}
				if err = r.saveJob(j); err != nil {
					return err
				}
				return problem("merge_conflict", "resolve and stage conflicts in %s", c)
			}
		}
		if e := r.checkIntegration(j); e != nil {
			return e
		}
		if e := c.inspect("", "", "integration_busy", true); e != nil {
			return e
		}
		tree, e := c.git("write-tree")
		if e != nil {
			return e
		}
		if tree == j.Tree {
			orig, e := c.rev(change.ID + "^{tree}")
			if e != nil {
				return e
			}
			parent, e := c.rev(change.Parent + "^{tree}")
			if e != nil {
				return e
			}
			if orig != parent {
				return problem("empty_commit", "%s became empty; review the batch", change.ID)
			}
		}
		if change.Action == "replay" {
			// A rejecting hook may leave the prepared index intact or modify
			// files. Only the pre-hook contents are safe to reclaim later.
			j.Snapshot, e = c.fingerprint()
			if e != nil {
				return e
			}
			if j.isSync() && j.State != "prepared" {
				j.State = "prepared"
				if e = r.saveJob(j); e != nil {
					return e
				}
			}
			if e = c.do("commit", "--allow-empty", "--allow-empty-message", "--cleanup=verbatim", "-C", change.ID); e != nil {
				failure := Failure(e)
				if failure.Details["reason"] != nil {
					return failure
				}
				return problem("hook_rejected", "Git could not commit the integrated changes")
			}
			head, err := c.rev("HEAD")
			if err != nil {
				return err
			}
			actual, err := c.rev("HEAD^{tree}")
			if err != nil || actual != tree {
				return problem("integration_busy", "commit tree changed")
			}
			parent, err := c.git("show", "-s", "--format=%P", head)
			if err != nil || parent != j.Tip {
				return problem("integration_busy", "commit parent changed")
			}
			j.Tip = head
		}
		if j.Plan.Strategy != "stage" {
			j.Results = append(j.Results, j.Tip)
		}
		j.Tree = tree
		j.Trees = append(j.Trees, tree)
		j.Step++
		j.Conflicts = nil
		j.State = "integrating"
		if e = r.pin(j, fmt.Sprintf("tree-%d", j.Step), tree); e != nil {
			return e
		}
		j.Snapshot, e = c.fingerprint()
		if e != nil {
			return e
		}
		if e = r.saveJob(j); e != nil {
			return e
		}
	}
	j.State = "ready"
	return r.saveJob(j)
}
func (r *Repo) dropPreview(j *Job) error {
	if e := r.discard(j); e != nil {
		return e
	}
	for _, path := range []string{r.jobPath(j), r.path("integrations", j.ID)} {
		if e := os.Remove(path); e != nil && !os.IsNotExist(e) {
			return e
		}
	}
	return nil
}
func (r *Repo) releasePins(j *Job) error {
	ids := map[string]string{"target": j.Plan.Before}
	for i, tree := range j.Trees {
		ids[fmt.Sprintf("tree-%d", i+1)] = tree
	}
	for i, s := range j.Plan.Sources {
		ids[fmt.Sprintf("input-%d", i)] = s.Head
	}
	prefix := fmt.Sprintf("refs/gws/integrations/%s/%d/", j.ID, j.Generation)
	// A user can run --continue from the just-removed integration checkout.
	common := checkout(r.common)
	out, e := common.git("for-each-ref", "--format=%(refname) %(objectname)", prefix)
	if e != nil {
		return e
	}
	for _, line := range strings.Split(out, "\n") {
		ref, oid, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		name := strings.TrimPrefix(ref, prefix)
		if ids[name] != oid {
			continue
		}
		if e = common.do("update-ref", "--no-deref", "-d", ref, oid); e != nil {
			return e
		}
	}
	return nil
}
