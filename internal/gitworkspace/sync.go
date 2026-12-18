package gitworkspace

import (
	"path/filepath"
	"slices"
	"strings"
)

// Sync builds the replay in an isolated checkout. No Git rebase state or
// conflict markers are installed in the developer's working directory.
func (r *Repo) Sync(key string, resume, abort, keep bool) (Fields, error) {
	if err := r.cwd.history(); err != nil {
		return nil, err
	}
	w, err := r.Resolve(key)
	if err != nil {
		return nil, err
	}
	var j *Job
	if resume || abort {
		if w.State != "syncing" {
			return nil, problem("invalid_argument", "no sync in progress for %s", w.ID)
		}
		j = &Job{}
		if err = readRecord(r.path("integrations", w.SyncID, "state.json"), j); err != nil {
			return nil, err
		}
		if !j.validRecord(w.SyncID) || len(j.Plan.Sources) != 1 || !j.includes(w.ID) || j.Plan.Repo != r.common || j.Plan.Sources[0].Start != w.Start || w.Default == nil || j.Plan.Target != *w.Default {
			return nil, problem("workspace_unverified", "invalid sync record for %s", w.ID)
		}
	} else {
		if w.State == "syncing" {
			return nil, problem("sync_busy", "a sync is already in progress for %s", w.ID)
		}
		for _, job := range r.Jobs {
			if job.active() && job.includes(w.ID) {
				return nil, problem("workspace_busy", "delivery %s still uses %s", job.ID, w.ID)
			}
		}
		p, t, e := r.inputs(Request{IDs: []string{w.ID}})
		if e != nil {
			return nil, e
		}
		if t.Head == w.Start {
			return Fields{"id": w.ID, "state": "up_to_date", "head": p.Sources[0].Head}, nil
		}
		if ok, e := r.cwd.ancestor(w.Start, t.Head); e != nil || !ok {
			return nil, problem("target_changed", "the target no longer contains the workspace base")
		}
		if _, e = r.plan(&p, ""); e != nil {
			return nil, e
		}
		j = &Job{Version: diskVersion, ID: ident("sync"), Plan: p, Generation: 1, Digest: p.Digest(), State: "planned"}
		if err = r.createJob(j); err != nil {
			return nil, err
		}
		if err = r.cwd.do("update-ref", "--no-deref", recoveryRef(w, j), p.Sources[0].Head, ""); err != nil {
			return nil, err
		}
		w.State, w.SyncID = "syncing", j.ID
		if err = r.saveSpace(w); err != nil {
			return nil, err
		}
	}
	if r.inside(string(r.integration(j))) {
		return nil, problem("sync_busy", "leave the integration directory before continuing or aborting")
	}
	if abort {
		if j.State == "publishing" {
			return nil, problem("sync_busy", "sync publication has started, use --continue to verify it")
		}
		if !keep {
			if j.Manual {
				return nil, problem("sync_busy", "save your resolution or abort with --keep-integration")
			}
			if err = r.cleanup(j); err != nil {
				return nil, problem("sync_busy", "preserve changes in %s with --abort --keep-integration", r.integration(j))
			}
		}
		w.State, w.SyncID = "ready", ""
		d := Fields{"id": w.ID, "state": "aborted"}
		if err = r.saveSpace(w); err != nil {
			return nil, err
		}
		if keep {
			d["integration_path"] = string(r.integration(j))
			j.State, j.Kept = "aborted", true
			if err = r.saveJob(j); err != nil {
				d["warning"] = Failure(err).Message
			}
		}
		return d, nil
	}
	switch j.State {
	case "planned", "integrating", "conflict", "prepared":
		if err = r.integrate(j); err != nil {
			e := Failure(err)
			e.Details["integration_path"] = string(r.integration(j))
			e.Details["conflicts"] = j.Conflicts
			e.Details["sync_state"] = j.State
			e.Details["workspace_ids"] = []string{w.ID}
			return nil, e
		}
	case "ready", "publishing":
	default:
		return nil, problem("workspace_unverified", "unexpected sync state")
	}
	data, err := r.publishSync(w, j)
	if err != nil {
		failure := Failure(err)
		failure.Details["sync_state"] = j.State
		failure.Details["workspace_ids"] = []string{w.ID}
		failure.Details["worktree_path"] = w.Path
		failure.Details["recovery_ref"] = recoveryRef(w, j)
		return nil, failure
	}
	return data, nil
}

func recoveryRef(w *Workspace, j *Job) string {
	return "refs/gws/recovery/" + w.ID + "/" + j.ID
}

func (r *Repo) publishSync(w *Workspace, j *Job) (Fields, error) {
	original := j.Plan.Sources[0].Head
	next := *w
	next.State, next.SyncID = "ready", ""
	c := checkout(w.Path)
	head, err := r.head(&next, true)
	if err != nil {
		return nil, err
	}
	if saved, e := c.rev(recoveryRef(w, j)); e != nil || saved != original {
		return nil, problem("workspace_unverified", "missing sync recovery reference")
	}
	if len(j.Results) != len(j.Plan.Commits) || !oidPattern.MatchString(j.Tip) || !oidPattern.MatchString(j.Tree) {
		return nil, problem("workspace_unverified", "incomplete sync result")
	}
	if path, admin, e := r.owner(w.Branch); e != nil || path != w.Path || admin != w.Admin {
		return nil, problem("workspace_busy", "cannot verify exclusive ownership of %s", w.Branch)
	}
	if tree, e := c.rev(j.Tip + "^{tree}"); e != nil || tree != j.Tree {
		return nil, problem("workspace_unverified", "sync result does not match the candidate tree")
	}
	if err = r.checkIntegration(j); err != nil {
		return nil, err
	}
	if sig, e := r.integration(j).fingerprint(); e != nil || sig != j.Snapshot {
		return nil, problem("integration_busy", "sync candidate changed")
	}
	if j.State == "ready" {
		t, e := r.target(j.Plan.Target)
		if e != nil {
			return nil, e
		}
		if t.Head != j.Plan.Before {
			return nil, problem("sync_busy", "target moved, abort the sync and retry")
		}
		if head != original {
			return nil, problem("source_changed", "workspace moved during sync")
		}
	}
	// After a failed ref update the candidate may already be installed.
	// Only run the preflight against the original index before read-tree.
	writeFiles := head == original && head != j.Tip && (j.State == "ready" || c.inspectFiles(j.Tree, "", "workspace_dirty", false) != nil)
	if writeFiles {
		if err = c.inspect(original, j.Tree, "workspace_dirty", false); err != nil {
			return nil, err
		}
		if err = r.checkSyncPaths(c, original, j); err != nil {
			return nil, err
		}
	}
	if j.State == "ready" {
		j.State = "publishing"
		if err = r.saveJob(j); err != nil {
			return nil, err
		}
	}
	// On interruption distinguish the original index, an already updated
	// index and a completed ref update. Never force a checkout or reset.
	if head == original && head != j.Tip {
		if writeFiles {
			if err = c.do("read-tree", "-m", "-u", original, j.Tip); err != nil {
				return nil, err
			}
		}
		if err = c.inspectFiles(j.Tree, "", "workspace_dirty", false); err != nil {
			return nil, err
		}
		if err = c.do("update-ref", "--no-deref", "refs/heads/"+w.Branch, j.Tip, original); err != nil {
			return nil, err
		}
	}
	if head, e := r.head(&next, true); e != nil || head != j.Tip || c.inspectFiles(j.Tree, "", "workspace_dirty", false) != nil {
		return nil, problem("sync_busy", "check the workspace and recovery reference before continuing")
	}
	if next.Initial == "" {
		next.Initial = w.Start
	}
	next.Start = j.Plan.Before
	next.Known = nil
	for i, ch := range j.Plan.Commits {
		if !j.Manual && ch.Review == "" && slices.Contains(w.Known, ch.ID) {
			next.Known = append(next.Known, j.Results[i])
		}
	}
	if err = r.saveSpace(&next); err != nil {
		return nil, err
	}
	*w = next
	d := Fields{"id": w.ID, "state": "synced", "head": j.Tip, "base_commit": w.Start, "recovery_ref": recoveryRef(w, j)}
	// Record completion only after the workspace points at the new base.
	// A locked checkout can then be reclaimed even after further commits.
	j.State, j.After = "synced", j.Tip
	if err = r.saveJob(j); err == nil {
		err = r.cleanup(j)
	}
	if err != nil {
		d["warning"] = Failure(err).Message
		d["integration_path"] = string(r.integration(j))
	}
	return d, nil
}

// Check the caller's directory and local ignored files before publication
// becomes irreversible. Git may prune directories when removing a path.
func (r *Repo) checkSyncPaths(c checkout, original string, j *Job) error {
	if err := r.checkSyncDirectory(c, original, j.Tree); err != nil {
		return err
	}
	return c.checkSyncIgnores(original, j.Tree, r.integration(j))
}

func (r *Repo) checkSyncDirectory(c checkout, original, tree string) error {
	cwd, err := canonical(string(r.cwd))
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(string(c), cwd)
	if err != nil {
		return err
	}
	if rel == "." || !filepath.IsLocal(rel) {
		return nil
	}
	old, err := c.git("ls-tree", "-rz", "--name-only", original, "--", rel)
	if err != nil || old == "" {
		return err
	}
	next, err := c.git("ls-tree", "-rz", "--name-only", tree, "--", rel)
	if err != nil {
		return err
	}
	// Even a replacement directory can leave the caller in a deleted
	// inode if every original path is removed.
	paths := make(map[string]bool)
	for _, p := range splitZ(next) {
		paths[p] = true
	}
	for _, p := range splitZ(old) {
		if paths[p] {
			return nil
		}
	}
	e := problem("sync_busy", "sync could remove the current directory %q", cwd)
	e.Details["reason"] = "sync_cwd"
	return e
}

func (c checkout) checkSyncIgnores(original, tree string, candidate checkout) error {
	changes, err := c.git("diff", "--no-renames", "--name-only", "-z", original, tree, "--")
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(splitZ(changes), func(p string) bool { return filepath.Base(p) == ".gitignore" }) {
		return nil
	}
	ignored, err := c.git("ls-files", "--others", "--ignored", "--exclude-standard", "-z")
	if err != nil || ignored == "" {
		return err
	}
	// check-ignore does not accept literal pathspec magic. Prefix each
	// filename with ./ so a leading colon is always part of the filename.
	paths := splitZ(ignored)
	var input strings.Builder
	for _, p := range paths {
		input.WriteString("./" + p)
		input.WriteByte(0)
	}
	out, err := candidate.run(input.String(), "--no-literal-pathspecs", "check-ignore", "--no-index", "--stdin", "-z")
	if err != nil && !exited(err, 1) {
		return err
	}
	stillIgnored := map[string]bool{}
	for _, p := range splitZ(out) {
		stillIgnored[strings.TrimPrefix(p, "./")] = true
	}
	for _, p := range paths {
		if !stillIgnored[p] {
			e := problem("workspace_dirty", "sync would expose ignored file %q as untracked", p)
			e.Details["reason"], e.Details["path"] = "ignore_change", p
			return e
		}
	}
	return nil
}
