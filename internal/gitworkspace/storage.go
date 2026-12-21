package gitworkspace

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

const diskVersion = 2

var validID = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

func ident(prefix string) string {
	var b [8]byte
	rand.Read(b[:])
	return prefix + "-" + hex.EncodeToString(b[:])
}

type Repo struct {
	cwd          checkout
	common, root string
	lock         *os.File
	Spaces       []*Workspace
	Jobs         []*Job
	syncIDs      []string
	RecordIssues map[string]string
}

func Open(path string) (*Repo, error)          { return OpenContext(context.Background(), path) }
func OpenForDoctor(path string) (*Repo, error) { return openRepo(context.Background(), path, true) }

// OpenContext limits the initial wait for the repository lock. A later
// reacquisition during publication must complete even after cancellation.
func OpenContext(ctx context.Context, path string) (*Repo, error) {
	return openRepo(ctx, path, false)
}

func openRepo(ctx context.Context, path string, diagnose bool) (*Repo, error) {
	cwd := checkout(path)
	common, e := cwd.common()
	if e != nil {
		return nil, e
	}
	if bare, e := cwd.git("rev-parse", "--is-bare-repository"); e != nil || bare != "false" {
		return nil, problem("unsupported_repository", "this repository has no working tree")
	}
	r := &Repo{cwd: cwd, common: common, root: filepath.Join(common, "gws")}
	if diagnose {
		r.RecordIssues = map[string]string{}
		if _, err := os.Lstat(r.root); os.IsNotExist(err) {
			return r, nil
		}
		for _, name := range []string{"", "workspaces", "integrations"} {
			p := r.path(name)
			if actual, err := canonical(p); err != nil || actual != p {
				r.RecordIssues[p] = "missing or unsafe state directory"
				return r, nil
			}
		}
		if err := r.reload(); err != nil {
			return nil, err
		}
		return r, nil
	}
	for _, name := range []string{"", "locks", "workspaces", "worktrees", "integrations", "deliveries"} {
		if e := ensureDir(r.path(name)); e != nil {
			return nil, e
		}
	}
	if e := r.acquire(ctx); e != nil {
		return nil, e
	}
	if e := r.reload(); e != nil {
		r.Close()
		return nil, e
	}
	return r, nil
}

func (r *Repo) path(parts ...string) string {
	return filepath.Join(append([]string{r.root}, parts...)...)
}
func ensureDir(path string) error {
	if e := os.Mkdir(path, 0700); e != nil && !os.IsExist(e) {
		return e
	}
	if p, e := canonical(path); e != nil || p != path {
		return problem("workspace_unverified", "unsafe directory %q", path)
	}
	fi, e := os.Lstat(path)
	if e != nil || !fi.IsDir() {
		return problem("workspace_unverified", "not a directory %s", path)
	}
	return nil
}
func lockFile(path string, wait time.Duration) (*os.File, error) {
	return lockContext(context.Background(), path, wait)
}
func lockContext(ctx context.Context, path string, wait time.Duration) (*os.File, error) {
	f, e := os.OpenFile(path, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if e != nil {
		return nil, e
	}
	deadline := time.Now().Add(wait)
	for {
		e = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if e == nil {
			return f, nil
		}
		if !errors.Is(e, syscall.EWOULDBLOCK) || time.Now().After(deadline) {
			f.Close()
			return nil, problem("state_lock_timeout", "another gws operation holds the lock")
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, ctx.Err()
		case <-time.After(25 * time.Millisecond):
		}
	}
}
func (r *Repo) acquire(ctx context.Context) error {
	f, e := lockContext(ctx, r.path("locks", "state.lock"), 10*time.Second)
	r.lock = f
	return e
}
func (r *Repo) Close() {
	if r.lock != nil {
		r.lock.Close()
		r.lock = nil
	}
}

func readRecord(path string, v any) error {
	p, e := canonical(path)
	if e != nil || p != path {
		return problem("workspace_unverified", "cannot verify %s", path)
	}
	b, e := os.ReadFile(p)
	if e != nil {
		return e
	}
	if e = json.Unmarshal(b, v); e != nil {
		return problem("state_version_unsupported", "cannot read the saved state in %q", p)
	}
	return nil
}
func save(path string, v any) error {
	dir := filepath.Dir(path)
	if e := ensureDir(dir); e != nil {
		return e
	}
	b, e := json.MarshalIndent(v, "", "  ")
	if e != nil {
		return e
	}
	f, e := os.CreateTemp(dir, ".pending-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if _, e = f.Write(append(b, '\n')); e == nil {
		e = f.Sync()
	}
	if closeErr := f.Close(); e == nil {
		e = closeErr
	}
	if e != nil {
		return e
	}
	if e = os.Rename(f.Name(), path); e != nil {
		return e
	}
	return syncDirectory(dir)
}
func syncDirectory(dir string) error {
	d, e := os.Open(dir)
	if e != nil {
		return e
	}
	defer d.Close()
	if e = d.Sync(); errors.Is(e, syscall.EINVAL) {
		return nil
	}
	return e
}
func (r *Repo) reload() error {
	r.Spaces = nil
	r.Jobs = nil
	r.syncIDs = nil
	entries, e := os.ReadDir(r.path("workspaces"))
	if e != nil {
		return e
	}
	for _, item := range entries {
		if !strings.HasSuffix(item.Name(), ".json") {
			continue
		}
		var w Workspace
		file := r.path("workspaces", item.Name())
		if e = readRecord(file, &w); e == nil && !r.validWorkspace(&w, item.Name()) {
			e = problem("state_version_unsupported", "unrecognized workspace, preserved %s", file)
		}
		if e != nil {
			if r.RecordIssues == nil {
				return e
			}
			r.RecordIssues[file] = Failure(e).Message
			continue
		}
		r.Spaces = append(r.Spaces, &w)
	}
	entries, e = os.ReadDir(r.path("integrations"))
	if e != nil {
		return e
	}
	for _, item := range entries {
		if strings.HasPrefix(item.Name(), "sync-") {
			// Sync checkouts are inspected on demand by doctor and gc.
			// They must never participate in delivery selection.
			r.syncIDs = append(r.syncIDs, item.Name())
			continue
		}
		if !strings.HasPrefix(item.Name(), "job-") {
			continue
		}
		var j Job
		file := r.path("integrations", item.Name(), "state.json")
		if e = readRecord(file, &j); e == nil && !j.validRecord(item.Name()) {
			e = problem("state_version_unsupported", "invalid integration %s", file)
		}
		if e != nil {
			if r.RecordIssues == nil {
				return e
			}
			r.RecordIssues[file] = Failure(e).Message
			continue
		}
		r.Jobs = append(r.Jobs, &j)
	}
	return nil
}
func (r *Repo) saveSpace(w *Workspace) error { return save(r.path("workspaces", w.ID+".json"), w) }
func (r *Repo) saveJob(j *Job) error {
	if j.Preview {
		return nil
	}
	if err := save(r.path("integrations", j.ID, "state.json"), j); err != nil {
		return err
	}
	if j.isSync() {
		return nil
	}
	for i, known := range r.Jobs {
		if known.ID == j.ID {
			r.Jobs[i] = j
			return nil
		}
	}
	r.Jobs = append(r.Jobs, j)
	return nil
}
func (r *Repo) jobPath(j *Job) string {
	return r.path("integrations", j.ID, fmt.Sprintf("gen-%d", j.Generation))
}
func (r *Repo) findJob(id string) (*Job, error) {
	for _, j := range r.Jobs {
		if j.ID == id {
			return j, nil
		}
	}
	return nil, problem("job_not_found", "unknown job %q", id)
}

// Publish the initial record and directory together so a crash before the
// first save cannot expose a job without a state file.
func (r *Repo) createJob(j *Job) error {
	root := r.path("integrations")
	tmp, err := os.MkdirTemp(root, ".pending-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	file := filepath.Join(tmp, "state.json")
	defer os.Remove(file)
	if err = save(file, j); err != nil {
		return err
	}
	if err = os.Rename(tmp, r.path("integrations", j.ID)); err != nil {
		return err
	}
	if j.isSync() {
		r.syncIDs = append(r.syncIDs, j.ID)
	} else {
		r.Jobs = append(r.Jobs, j)
	}
	return syncDirectory(root)
}

func (r *Repo) validWorkspace(w *Workspace, file string) bool {
	return w.Version == diskVersion && validID.MatchString(w.ID) && w.ID+".json" == file &&
		w.Path == r.path("worktrees", w.ID) && oidPattern.MatchString(w.Start) &&
		(w.Detached && w.Branch == "" || !w.Detached && w.Branch == "gws/"+w.ID) &&
		(w.State == "ready" || w.State == "creating" || w.State == "removing" || (w.State == "syncing" && validID.MatchString(w.SyncID) && strings.HasPrefix(w.SyncID, "sync-")))
}
