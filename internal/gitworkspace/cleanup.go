package gitworkspace

import (
	"os"
	"path/filepath"
	"slices"
)

func (r *Repo) cleanup(j *Job) error {
	if err := r.discard(j); err != nil {
		return err
	}
	return r.releasePins(j)
}
func (r *Repo) finish(p Plan, d Fields) (Fields, error) {
	w, e := r.Resolve(p.Sources[0].ID)
	if e == nil {
		head, err := r.head(w, true)
		if err != nil || head != p.Sources[0].Head {
			e = problem("source_changed", "check %s", w.ID)
		} else if r.inside(w.Path) {
			d["cleanup"] = "deferred"
			d["cleanup_id"] = w.ID
			return d, nil
		} else {
			e = r.Remove(w, false, p.Target)
		}
	}
	if e != nil {
		err := problem("finish_cleanup_failed", "delivery succeeded but cleanup stopped. %s", Failure(e).Message)
		err.Details = d
		return nil, err
	}
	d["cleanup"] = "removed"
	return d, nil
}

// SDK callers can open a checkout other than the process working directory.
// Protect both locations when removing worktrees.
func (r *Repo) inside(path string) bool {
	for _, dir := range []string{string(r.cwd), "."} {
		cwd, err := canonical(dir)
		if err != nil {
			return true
		}
		rel, err := filepath.Rel(path, cwd)
		if err != nil || filepath.IsLocal(rel) {
			return true
		}
		if dir == "." {
			break
		}
	}
	return false
}

func (r *Repo) Remove(w *Workspace, force bool, into string) error {
	if r.inside(w.Path) {
		e := problem("workspace_busy", "leave this workspace before removing it")
		e.Details = Fields{"reason": "current_workspace", "worktree_path": w.Path}
		return e
	}
	if e := r.cwd.history(); e != nil {
		return e
	}
	for _, j := range r.Jobs {
		if j.active() && j.includes(w.ID) {
			return problem("workspace_busy", "workspace %q is still needed by job %s", w.ID, j.ID)
		}
	}
	if w.State == "creating" && force {
		return problem("workspace_unverified", "inspect this incomplete workspace before using ordinary removal")
	}
	if w.State == "creating" {
		if err := r.reconcileCreation(w); err != nil {
			return err
		}
		if w.State == "creating" {
			return r.forgetWorkspace(w)
		}
	}
	if w.State == "removing" {
		if _, err := os.Lstat(w.Path); os.IsNotExist(err) {
			return r.completeRemoval(w)
		}
		if err := r.restoreWorkspace(w); err != nil {
			return err
		}
	}
	head, e := r.head(w, false)
	if e != nil {
		return e
	}
	if err := checkUnlocked(w.Admin, w.Path); err != nil {
		return err
	}
	c := checkout(w.Path)
	var before string
	if force {
		before, e = c.fingerprint()
		if e != nil {
			return problem("workspace_unverified", "cannot verify all files in %q", w.Path)
		}
	}
	if e = c.inspect(head, "", "workspace_dirty", true); e != nil {
		x, ok := e.(*Error)
		if !force || !ok || x.Code != "workspace_dirty" {
			return e
		}
	}
	if !w.Detached {
		path, _, e := r.owner(w.Branch)
		if e != nil || path != w.Path {
			return problem("workspace_busy", "cannot verify exclusive ownership of %s", w.Branch)
		}
	}
	if !force && head != w.Start {
		ok := false
		for _, j := range r.Jobs {
			if j.State != "applied" || (into != "" && j.Plan.Target != into) {
				continue
			}
			for _, s := range j.Plan.Sources {
				if s.ID != w.ID || s.Head != head {
					continue
				}
				tip, err := c.direct(j.Plan.Target)
				if err != nil {
					continue
				}
				if yes, err := c.ancestor(j.After, tip); err == nil && yes {
					ok = true
				}
			}
		}
		if !ok && w.Default != nil && (into == "" || into == *w.Default) {
			if tip, err := c.direct(*w.Default); err == nil {
				ok, _ = c.ancestor(head, tip)
			}
		}
		if !ok {
			return problem("workspace_unpublished", "workspace %q has commits with no confirmed delivery", w.ID)
		}
	}
	if again, e := r.head(w, false); e != nil || again != head {
		return problem("source_changed", "workspace changed before cleanup")
	}
	if force {
		if now, err := c.fingerprint(); err != nil || before != now {
			return problem("source_changed", "workspace changed before removal")
		}
	} else {
		if e = c.inspect(head, "", "workspace_dirty", true); e != nil {
			return e
		}
	}
	args := []string{"worktree", "remove"}
	if force {
		args = append(args, "--force")
	}
	w.RemovalHead = head
	w.State = "removing"
	if e = r.saveSpace(w); e != nil {
		return e
	}
	if e = checkout(r.common).do(append(args, w.Path)...); e != nil {
		if err := r.restoreWorkspace(w); err != nil {
			return err
		}
		return e
	}
	return r.completeRemoval(w)
}

func checkUnlocked(admin, path string) error {
	if _, err := os.Lstat(filepath.Join(admin, "locked")); !os.IsNotExist(err) {
		e := problem("workspace_busy", "the worktree at %q is locked or its lock cannot be checked", path)
		e.Details["reason"] = "worktree_locked"
		e.Details["worktree_path"] = path
		return e
	}
	return nil
}

func (r *Repo) restoreWorkspace(w *Workspace) error {
	original := *w
	original.State = "ready"
	head, err := r.head(&original, false)
	if err != nil || w.RemovalHead != "" && head != w.RemovalHead {
		return problem("workspace_unverified", "check the interrupted removal of %s", w.ID)
	}
	original.RemovalHead = ""
	if err = r.saveSpace(&original); err != nil {
		return err
	}
	*w = original
	return nil
}

func (r *Repo) completeRemoval(w *Workspace) error {
	if !oidPattern.MatchString(w.RemovalHead) || w.State != "removing" || w.Admin == "" {
		return problem("workspace_unverified", "missing removal evidence for %s", w.ID)
	}
	for _, p := range []string{w.Path, w.Admin} {
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			return problem("workspace_unverified", "check %q before finishing removal", p)
		}
	}
	if !w.Detached {
		// The caller may have just removed its own current directory.
		common := checkout(r.common)
		repo := *r
		repo.cwd = common
		if path, _, err := repo.owner(w.Branch); err != nil || path != "" {
			return problem("workspace_busy", "cannot verify exclusive ownership of %s", w.Branch)
		}
		ref := "refs/heads/" + w.Branch
		if err := common.do("show-ref", "--verify", "--quiet", ref); !exited(err, 1) {
			head, err := common.direct(w.Branch)
			if err != nil || head != w.RemovalHead {
				return problem("source_changed", "check %s before finishing removal", w.ID)
			}
			if err = common.do("update-ref", "--no-deref", "-d", ref, head); err != nil {
				return err
			}
		}
	}
	return r.forgetWorkspace(w)
}

func (r *Repo) forgetWorkspace(w *Workspace) error {
	if e := os.Remove(filepath.Join(r.root, "workspaces", w.ID+".json")); e != nil {
		return e
	}
	r.Spaces = slices.DeleteFunc(r.Spaces, func(v *Workspace) bool { return v.ID == w.ID })
	return nil
}

func (r *Repo) collect(j *Job) error {
	lock, err := r.jobLock(j)
	if err != nil {
		return err
	}
	defer lock.Close()
	return r.cleanup(j)
}
