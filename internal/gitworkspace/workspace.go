package gitworkspace

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

type Workspace struct {
	Version     int      `json:"state_version"`
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Path        string   `json:"worktree_path"`
	Admin       string   `json:"git_dir"`
	Branch      string   `json:"branch"`
	Detached    bool     `json:"detached"`
	Base        string   `json:"base_ref"`
	Start       string   `json:"base_commit"`
	Initial     string   `json:"initial_commit,omitempty"`
	SyncID      string   `json:"sync_id,omitempty"`
	Default     *string  `json:"default_target"`
	State       string   `json:"state"`
	RemovalHead string   `json:"removal_head,omitempty"`
	Known       []string `json:"verified_commits,omitempty"`
}

var unsafeName = regexp.MustCompile(`[^a-zA-Z0-9_-]+`)

func (r *Repo) New(name, base, kind string, detach, fetch bool) (*Workspace, error) {
	if e := r.cwd.history(); e != nil {
		return nil, e
	}
	if kind == "" {
		kind = "dev"
	}
	switch kind {
	case "dev", "fix":
	case "review", "test":
		detach = true
	default:
		return nil, problem("invalid_argument", "unknown workspace type %q. Choose dev, fix, review or test", kind)
	}
	if fetch {
		if !detach {
			return nil, problem("invalid_argument", "--fetch requires --detach, --type review or --type test")
		}
		if e := r.cwd.do("fetch", "origin"); e != nil {
			return nil, e
		}
	}
	if base == "" {
		ref, e := r.cwd.symbolic("HEAD")
		if e != nil {
			return nil, e
		}
		if !strings.HasPrefix(ref, "refs/heads/") {
			return nil, problem("base_required", "HEAD is detached. Specify a starting point with --base")
		}
		base = ref
	}
	if strings.HasPrefix(base, "-") {
		return nil, problem("invalid_argument", "invalid ref %q", base)
	}
	start, e := r.cwd.rev(base + "^{commit}")
	if e != nil {
		return nil, r.cwd.baseError(base)
	}
	branch := strings.TrimPrefix(base, "refs/heads/")
	var target *string
	if !detach && !strings.HasPrefix(branch, "gws/") && !oidPattern.MatchString(base) {
		if head, e := r.cwd.direct(branch); e == nil && start == head {
			target = &branch
		}
	}
	if name == "" {
		name = branch
	}
	slug := strings.Trim(unsafeName.ReplaceAllString(name, "-"), "-")
	if slug == "" {
		slug = "workspace"
	}
	if len(slug) > 48 {
		slug = slug[:48]
	}
	id := ident(slug)
	w := &Workspace{Version: diskVersion, ID: id, Name: name, Type: kind, Base: branch, Start: start, Path: r.path("worktrees", id), Default: target, State: "creating", Detached: detach}
	args := []string{"worktree", "add", "--quiet"}
	if detach {
		args = append(args, "--detach")
	} else {
		w.Branch = "gws/" + id
		args = append(args, "-b", w.Branch)
	}
	if e = r.saveSpace(w); e != nil {
		return nil, e
	}
	if e = r.cwd.do(append(args, w.Path, start)...); e != nil {
		// post-checkout can reject an otherwise complete worktree.
		failure := Failure(e)
		failure.Details["workspace_ids"] = []string{w.ID}
		if err := r.reconcileCreation(w); err == nil {
			if w.State == "ready" {
				failure.Message = "Git reported a failure after creating the workspace"
				failure.Details["reason"] = "checkout_created"
				failure.Details["worktree_path"] = w.Path
			} else if err = r.forgetWorkspace(w); err != nil {
				return nil, err
			}
		}
		return nil, failure
	}
	c := checkout(w.Path)
	w.Admin, e = c.admin()
	if e != nil {
		return nil, e
	}
	w.State = "ready"
	got, e := r.head(w, false)
	if e != nil {
		return nil, e
	}
	if got != start {
		return nil, problem("source_changed", "HEAD changed during creation")
	}
	if e = r.saveSpace(w); e != nil {
		return nil, e
	}
	r.Spaces = append(r.Spaces, w)
	return w, nil
}

// An unborn branch and a misspelled ref both fail rev-parse. Only suggest
// making a commit when the requested branch really is the unborn HEAD.
func (c checkout) baseError(base string) error {
	head, err := c.symbolic("HEAD")
	if err != nil {
		return err
	}
	branch := strings.TrimPrefix(head, "refs/heads/")
	if branch != "" && (base == head || base == branch || base == "HEAD") &&
		exited(c.do("show-ref", "--verify", "--quiet", head), 1) {
		ref, err := c.git("for-each-ref", "--count=1", "--format=%(refname)", "refs/heads", "refs/remotes", "refs/tags")
		if err != nil {
			return err
		}
		e := problem("git_ref_not_found", "branch %q has no commits yet", branch)
		e.Details["branch"] = branch
		e.Details["reason"] = "unborn_branch"
		e.Details["has_other_refs"] = ref != ""
		if ref == "" {
			if files, err := c.git("status", "--porcelain", "-z", "--untracked-files=normal"); err == nil && files == "" {
				e.Details["empty_worktree"] = true
			}
		}
		return e
	}
	e := problem("git_ref_not_found", "cannot find a commit for base %q", base)
	e.Details["base"] = base
	return e
}
func (r *Repo) Resolve(key string) (*Workspace, error) {
	var matches []*Workspace
	if key == "" {
		top, e := r.cwd.git("rev-parse", "--show-toplevel")
		if e != nil {
			return nil, e
		}
		for _, w := range r.Spaces {
			if w.Path == top {
				return w, nil
			}
		}
		if len(r.Spaces) == 0 {
			e := problem("workspace_required", "this repository has no gws workspaces yet")
			e.Details["reason"] = "no_workspaces"
			return nil, e
		}
		return nil, problem("workspace_required", "the current directory is outside a managed workspace")
	}
	for _, w := range r.Spaces {
		if key == w.ID {
			return w, nil
		}
		if key == w.Name {
			matches = append(matches, w)
		}
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	if len(matches) > 1 {
		e := problem("workspace_ambiguous", "more than one workspace is named %q", key)
		var ids []string
		for _, w := range matches {
			ids = append(ids, w.ID)
		}
		e.Details["workspace_ids"] = ids
		return nil, e
	}
	return nil, problem("workspace_not_found", "no workspace matches %q", key)
}
func (r *Repo) head(w *Workspace, write bool) (string, error) {
	if w.State == "syncing" {
		return "", problem("sync_busy", "sync in progress for %s", w.ID)
	}
	if w.State != "ready" {
		return "", problem("workspace_unverified", "%s is %s", w.ID, w.State)
	}
	c := checkout(w.Path)
	if e := c.verifyRepo(r, w.Admin); e != nil {
		return "", e
	}
	ref, e := c.symbolic("HEAD")
	if e != nil {
		return "", e
	}
	if write && w.Detached {
		return "", problem("workspace_read_only", "%s is read-only", w.ID)
	}
	if (w.Detached && ref != "") || (!w.Detached && ref != "refs/heads/"+w.Branch) {
		return "", problem("workspace_unverified", "unexpected branch at %s", w.Path)
	}
	if op, e := operation(w.Admin); op != "" || e != nil {
		return "", problem("workspace_busy", "cannot use %q during a Git operation (%s)", w.Path, op)
	}
	if w.Detached {
		return c.rev("HEAD")
	}
	return c.direct(w.Branch)
}
func (r *Repo) Commit(message string, all bool) (Fields, error) {
	return r.CommitWorkspace("", message, all)
}
func (r *Repo) CommitWorkspace(key, message string, all bool) (Fields, error) {
	if e := r.cwd.history(); e != nil {
		return nil, e
	}
	w, e := r.Resolve(key)
	if e != nil {
		return nil, e
	}
	before, e := r.head(w, true)
	if e != nil {
		return nil, e
	}
	c := checkout(w.Path)
	if all {
		if e = c.do("add", "-A"); e != nil {
			return nil, e
		}
	}
	if e = c.do("commit", "-m", message); e != nil {
		if exited(e, 1) && c.do("diff", "--cached", "--quiet", "--exit-code", "--") == nil {
			return nil, problem("nothing_staged", "there are no staged changes to commit")
		}
		return nil, e
	}
	after, e := r.head(w, true)
	if e != nil {
		return nil, e
	}
	parents, e := c.git("show", "-s", "--format=%P", after)
	if e != nil || parents != before {
		return nil, problem("source_changed", "review commit %s", after)
	}
	w.Known = append(w.Known, after)
	return Fields{"id": w.ID, "head": after}, r.saveSpace(w)
}

// List skips destination inspection for the compact view. Publishing always
// rechecks branch ownership and files under the repository lock.
func (r *Repo) List(full bool) []Fields {
	rows := make([]Fields, len(r.Spaces))
	current, _ := r.Resolve("")
	var heads map[string]string
	if !full {
		heads = r.listHeads()
	}
	workers := make(chan struct{}, 6)
	var wg sync.WaitGroup
	for i, w := range r.Spaces {
		workers <- struct{}{}
		wg.Go(func() {
			defer func() { <-workers }()
			rows[i] = r.status(w, heads)
			rows[i]["current"] = current == w
		})
	}
	wg.Wait()
	return rows
}

func (r *Repo) Status(w *Workspace) Fields {
	return r.status(w, nil)
}

// A single read-only snapshot replaces repeated ownership scans. A missing
// entry falls back to the usual checks for a specific diagnostic.
func (r *Repo) listHeads() map[string]string {
	out, err := r.cwd.git("worktree", "list", "--porcelain", "-z")
	heads := map[string]string{}
	if err != nil {
		return heads
	}
	for block := range strings.SplitSeq(out, "\x00\x00") {
		lines := splitZ(block)
		if len(lines) < 3 {
			continue
		}
		path, _ := strings.CutPrefix(lines[0], "worktree ")
		head, _ := strings.CutPrefix(lines[1], "HEAD ")
		if oidPattern.MatchString(head) {
			heads[path+"\x00"+lines[2]] = head
		}
	}
	return heads
}

func (r *Repo) status(w *Workspace, heads map[string]string) Fields {
	full := heads == nil
	d := Fields{"id": w.ID, "name": w.Name, "worktree_path": w.Path, "base_ref": w.Base, "base_commit": w.Start, "default_target": w.Default, "state": w.State}
	if w.SyncID != "" {
		d["sync_id"] = w.SyncID
		d["integration_path"] = r.path("integrations", w.SyncID, "gen-1", "worktree")
	}
	var jobs []Fields
	for _, j := range r.Jobs {
		if j.includes(w.ID) && (full || j.active()) {
			jobs = append(jobs, r.report(j))
		}
	}
	d["jobs"] = jobs
	c := checkout(w.Path)
	branch := "branch refs/heads/" + w.Branch
	if w.Detached {
		branch = "detached"
	}
	head := heads[w.Path+"\x00"+branch]
	if head != "" {
		// Never run status in a replacement directory or its parent checkout.
		root, err := c.git("rev-parse", "--show-toplevel", "--absolute-git-dir")
		op, opErr := operation(w.Admin)
		if w.State != "ready" || err != nil || root != w.Path+"\n"+w.Admin || op != "" || opErr != nil {
			head = ""
		}
	}
	if head == "" {
		var e error
		head, e = r.head(w, false)
		if e != nil {
			d["error"] = Failure(e).Message
			return d
		}
	}
	d["head"] = head
	if head == w.Start {
		d["commits"] = "0"
	} else if n, e := c.git("rev-list", "--count", w.Start+".."+head); e == nil {
		d["commits"] = n
	} else {
		d["error"] = "cannot read the workspace history"
	}
	if s, e := c.git("-c", "core.quotePath=false", "status", "--porcelain", "--untracked-files=normal"); e == nil {
		d["dirty"] = s != ""
		d["changes"] = 0
		if s != "" {
			lines := strings.Split(s, "\n")
			d["changes"] = len(lines)
			if full {
				d["files"] = lines
			}
		}
	} else {
		d["error"] = Failure(e).Message
	}
	if !full {
		return d
	}
	if files, err := c.git("ls-files", "--others", "--ignored", "--exclude-standard", "--directory", "-z"); err == nil && files != "" {
		d["ignored_paths"] = splitZ(files)
	}
	if w.Default != nil {
		t, e := r.target(*w.Default)
		if e != nil {
			d["target_error"] = Failure(e).Message
		} else {
			d["target"] = t
			if n, e := c.git("rev-list", "--left-right", "--count", t.Head+"..."+head); e == nil {
				d["behind_ahead"] = strings.Fields(n)
			} else {
				d["target_error"] = "cannot compare the workspace with its target"
			}
		}
	}
	return d
}
func (r *Repo) Inspect(key, cmd string, stat, staged, working bool, n int) (string, error) {
	w, e := r.Resolve(key)
	if e != nil {
		return "", e
	}
	if _, e = r.head(w, false); e != nil {
		return "", e
	}
	args := []string{cmd, "--no-ext-diff"}
	if stat {
		args = append(args, "--stat")
	}
	if cmd == "log" {
		args = append(args, "--oneline", w.Start+"..HEAD")
		if n > 0 {
			args = append(args, "-n", strconv.Itoa(n))
		}
	} else if staged {
		args = append(args, "--cached")
	} else if !working {
		args = append(args, w.Start)
	}
	return checkout(w.Path).git(append(args, "--")...)
}
func (r *Repo) Untracked(key string) ([]string, error) {
	w, e := r.Resolve(key)
	if e != nil {
		return nil, e
	}
	s, e := checkout(w.Path).git("ls-files", "--others", "--exclude-standard", "-z")
	return splitZ(s), e
}

// Subject lines are for display only. The full commit IDs bind the review.
func (r *Repo) Subjects(changes []Change) map[string]string {
	result := map[string]string{}
	for _, change := range changes {
		if s, err := r.cwd.git("show", "-s", "--format=%s", change.ID); err == nil {
			result[change.ID] = s
		}
	}
	return result
}

func (r *Repo) CheckedPath(w *Workspace) (string, error) {
	return w.Path, checkout(w.Path).verifyRepo(r, w.Admin)
}

// A creating record may predate all Git writes or follow a successful
// checkout. Never infer ownership from a branch name alone.
func (r *Repo) reconcileCreation(w *Workspace) error {
	unverified := problem("workspace_unverified", "inspect the incomplete workspace %s before cleanup", w.ID)
	if _, err := os.Lstat(w.Path); os.IsNotExist(err) {
		entries, err := r.cwd.git("worktree", "list", "--porcelain", "-z")
		if err != nil || slices.Contains(splitZ(entries), "worktree "+w.Path) {
			return unverified
		}
		if !w.Detached {
			ref := "refs/heads/" + w.Branch
			if sym, err := r.cwd.symbolic(ref); err != nil || sym != "" || !exited(r.cwd.do("show-ref", "--verify", "--quiet", ref), 1) {
				return unverified
			}
		}
		return nil
	}
	if w.Detached && w.Admin == "" {
		return unverified
	}
	admin, err := checkout(w.Path).admin()
	if err != nil || filepath.Dir(admin) != filepath.Join(r.common, "worktrees") || (w.Admin != "" && admin != w.Admin) {
		return unverified
	}
	ready := *w
	ready.Admin = admin
	ready.State = "ready"
	if head, err := r.head(&ready, false); err != nil || head != w.Start {
		return unverified
	}
	if err = r.saveSpace(&ready); err != nil {
		return err
	}
	*w = ready
	return nil
}
