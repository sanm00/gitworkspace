package gitworkspace

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type Target struct {
	Branch string `json:"target_branch"`
	Head   string `json:"target_head"`
	Path   string `json:"worktree_path,omitempty"`
	Admin  string `json:"git_dir,omitempty"`
}

func operation(dir string) (string, error) {
	for _, name := range []string{"MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "rebase-merge", "rebase-apply", "BISECT_START", "sequencer", "index.lock"} {
		if _, e := os.Lstat(filepath.Join(dir, name)); e == nil {
			return name, nil
		} else if !os.IsNotExist(e) {
			return "", e
		}
	}
	return "", nil
}
func busy(path, op string, refs []string) *Error {
	e := problem("target_busy", "%s in %q reserves the target or cannot be verified", op, path)
	e.Details = Fields{"operation": op, "worktree_path": path, "reserved_refs": refs}
	return e
}
func reservations(admin, branch string) ([]string, error) {
	var refs []string
	if branch != "" {
		refs = append(refs, branch)
	}
	for _, op := range []string{"rebase-merge", "rebase-apply", "BISECT_START"} {
		base := filepath.Join(admin, op)
		if _, e := os.Lstat(base); os.IsNotExist(e) {
			continue
		} else if e != nil {
			return nil, e
		}
		p := base
		if op != "BISECT_START" {
			p = filepath.Join(base, "head-name")
		}
		b, e := os.ReadFile(p)
		if e != nil {
			return nil, e
		}
		head := strings.TrimSuffix(string(b), "\n")
		if op == "BISECT_START" && !strings.HasPrefix(head, "refs/heads/") {
			head = "refs/heads/" + head
		}
		if strings.HasPrefix(head, "refs/heads/") {
			refs = append(refs, head)
		} else if head != "detached HEAD" {
			return nil, fmt.Errorf("unknown head")
		}
		if op != "rebase-merge" {
			continue
		}
		b, e = os.ReadFile(filepath.Join(base, "update-refs"))
		if os.IsNotExist(e) {
			continue
		}
		if e != nil {
			return nil, e
		}
		if len(b) == 0 {
			continue
		}
		lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
		if len(lines)%3 != 0 {
			return nil, fmt.Errorf("invalid update-refs")
		}
		for n := 0; n < len(lines); n += 3 {
			if !strings.HasPrefix(lines[n], "refs/") || !oidPattern.MatchString(lines[n+1]) || !oidPattern.MatchString(lines[n+2]) {
				return nil, fmt.Errorf("invalid update-refs")
			}
			refs = append(refs, lines[n])
		}
	}
	return refs, nil
}
func (r *Repo) target(name string) (Target, error) {
	t := Target{Branch: name}
	if strings.HasPrefix(name, "gws/") || strings.HasPrefix(name, "refs/") {
		return t, problem("target_ref_invalid", "target must be an ordinary local branch")
	}
	head, e := r.cwd.direct(name)
	if e != nil {
		return t, e
	}
	t.Head = head
	if err := r.cwd.do("show-ref", "--verify", "--quiet", "refs/tags/"+name); !exited(err, 1) {
		return t, problem("target_ref_invalid", "ambiguous target %q", name)
	}
	dir, admin, e := r.owner(name)
	t.Path = dir
	t.Admin = admin
	return t, e
}
func (r *Repo) owner(name string) (string, string, error) {
	data, e := r.cwd.git("worktree", "list", "--porcelain", "-z")
	if e != nil {
		return "", "", e
	}
	var found, gitdir string
	ref := "refs/heads/" + name
	for _, s := range splitZ(data) {
		path, ok := strings.CutPrefix(s, "worktree ")
		if !ok {
			continue
		}
		w := checkout(path)
		common, e := w.common()
		if e != nil || common != r.common {
			return "", "", busy(path, "unverified worktree", nil)
		}
		admin, e := w.admin()
		if e != nil {
			return "", "", busy(path, "missing git directory", nil)
		}
		branch, e := w.symbolic("HEAD")
		if e != nil {
			return "", "", busy(path, "unverified HEAD", nil)
		}
		if branch != "" {
			actual, e := w.git("symbolic-ref", "HEAD")
			if e != nil || actual != branch {
				return "", "", busy(path, "indirect HEAD", nil)
			}
		}
		reserved, e := reservations(admin, branch)
		if e != nil {
			return "", "", busy(path, "unknown operation", nil)
		}
		for _, held := range reserved {
			if held != ref {
				if strings.EqualFold(held, ref) {
					return "", "", busy(path, "ambiguous branch spelling", reserved)
				}
				continue
			}
			op, e := operation(admin)
			if e != nil || op != "" {
				return "", "", busy(path, op, reserved)
			}
			if branch != ref || found != "" {
				return "", "", busy(path, "multiple owners", reserved)
			}
			found = path
			gitdir = admin
		}
	}
	return found, gitdir, nil
}
