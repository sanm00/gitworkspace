package gitworkspace

import (
	"crypto/sha1"
	"crypto/sha256"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

var oidPattern = regexp.MustCompile(`^([a-f0-9]{40}|[a-f0-9]{64})$`)

type entry struct{ mode, oid string }
type files map[string]entry

func (c checkout) files(tree string) (files, error) {
	var data string
	var err error
	if tree == "" {
		data, err = c.git("ls-files", "--stage", "-z")
	} else {
		data, err = c.git("ls-tree", "-rz", tree)
	}
	if err != nil {
		return nil, err
	}
	result := files{}
	for _, line := range splitZ(data) {
		meta, name, ok := strings.Cut(line, "\t")
		f := strings.Fields(meta)
		if !ok || len(f) != 3 || !utf8.ValidString(name) || !filepath.IsLocal(name) || f[0] == "160000" {
			return nil, problem("workspace_unverified", "unsupported path %q", name)
		}
		oid := f[2]
		if tree == "" {
			if f[2] != "0" {
				return nil, problem("workspace_busy", "unmerged path %q", name)
			}
			oid = f[1]
		}
		result[name] = entry{f[0], oid}
	}
	return result, nil
}
func blob(path string, info fs.FileInfo, sha256Repo bool) (entry, error) {
	var h hash.Hash = sha1.New()
	if sha256Repo {
		h = sha256.New()
	}
	mode := "100644"
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		target, e := os.Readlink(path)
		if e != nil {
			return entry{}, e
		}
		mode = "120000"
		fmt.Fprintf(h, "blob %d\x00%s", len(target), target)
	case info.Mode().IsRegular():
		if info.Mode()&0100 != 0 {
			mode = "100755"
		}
		file, e := os.Open(path)
		if e != nil {
			return entry{}, e
		}
		defer file.Close()
		fmt.Fprintf(h, "blob %d\x00", info.Size())
		if _, e = io.Copy(h, file); e != nil {
			return entry{}, e
		}
	default:
		return entry{}, fmt.Errorf("unsupported file %s", path)
	}
	return entry{mode, fmt.Sprintf("%x", h.Sum(nil))}, nil
}

// Read actual bytes rather than trusting index stat data or skip-worktree bits.
func (c checkout) inspect(expected, next, dirty string, protectAll bool) error {
	if err := c.inspectFiles(expected, next, dirty, protectAll); err != nil {
		return err
	}
	if !protectAll && dirty == "workspace_dirty" {
		s, e := c.git("ls-files", "--others", "--exclude-standard", "-z")
		if e != nil {
			return e
		}
		if s != "" {
			return problem(dirty, "untracked files in %s", c)
		}
	}
	return nil
}

// Publication recovery can verify the applied tree even when a new ignore
// rule makes a preserved local file visible to Git.
func (c checkout) inspectFiles(expected, next, dirty string, protectAll bool) error {
	index, e := c.files("")
	if e != nil {
		return e
	}
	if expected != "" {
		want, e := c.files(expected)
		if e != nil {
			return e
		}
		if len(want) != len(index) {
			return problem(dirty, "the index contains staged changes")
		}
		for p, b := range want {
			if index[p] != b {
				return problem(dirty, "the index has a different version of %q", p)
			}
		}
	}
	future := files{}
	if next != "" {
		future, e = c.files(next)
		if e != nil {
			return e
		}
	}
	affected := map[string]bool{}
	parents := map[string]bool{}
	for p, b := range future {
		if index[p] == b {
			continue
		}
		affected[strings.ToLower(p)] = true
		for d := filepath.Dir(p); d != "."; d = filepath.Dir(d) {
			parents[strings.ToLower(d)] = true
		}
	}
	root := string(c)
	e = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == root {
			return nil
		}
		name, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if name == ".git" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		lower := strings.ToLower(name)
		if d.IsDir() {
			if affected[lower] {
				return problem("target_path_collision", "directory in the way: %q", name)
			}
			return nil
		}
		expected, ok := index[name]
		if !ok {
			if affected[lower] || parents[lower] {
				return problem("target_path_collision", "local path %q would be overwritten", name)
			}
			if protectAll {
				return problem(dirty, "local file %q must be preserved", name)
			}
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		actual, err := blob(path, info, len(expected.oid) == 64)
		if err != nil {
			return err
		}
		if actual != expected {
			return problem(dirty, "local file %q differs from the index", name)
		}
		delete(index, name)
		return nil
	})
	if e != nil {
		if _, ok := e.(*Error); ok {
			return e
		}
		return problem("workspace_unverified", "cannot inspect files in %q", c)
	}
	if len(index) != 0 {
		return problem(dirty, "missing tracked files")
	}
	return nil
}
func (c checkout) verifyRepo(r *Repo, admin string) error {
	path, e := canonical(string(c))
	if e != nil || path != string(c) {
		return problem("workspace_unverified", "the worktree directory is missing or has moved: %q", c)
	}
	top, e := c.git("rev-parse", "--show-toplevel")
	if e != nil || top != path {
		return problem("workspace_unverified", "unexpected worktree root %q", top)
	}
	actual, e := c.admin()
	if e != nil || actual != admin {
		return problem("workspace_unverified", "git directory changed at %s", c)
	}
	if admin != r.common {
		link, err := os.ReadFile(filepath.Join(admin, "gitdir"))
		back := strings.TrimSuffix(string(link), "\n")
		if !filepath.IsAbs(back) {
			back = filepath.Join(admin, back)
		}
		if err != nil || filepath.Clean(back) != filepath.Join(path, ".git") {
			return problem("workspace_unverified", "registration mismatch for %s", c)
		}
	}
	common, e := c.common()
	if e != nil || common != r.common {
		return problem("workspace_unverified", "repository changed at %s", c)
	}
	if sparse, err := c.git("config", "--bool", "core.sparseCheckout"); sparse == "true" || (err != nil && !exited(err, 1)) {
		return problem("git_policy_conflict", "sparse checkout is unsupported")
	}
	return nil
}
