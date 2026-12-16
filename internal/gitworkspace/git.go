package gitworkspace

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

type Fields map[string]any
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Details Fields `json:"details,omitempty"`
	cause   error
}

func (e *Error) Error() string { return e.Message }
func (e *Error) Unwrap() error { return e.cause }
func problem(code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...), Details: Fields{}}
}

// Failure keeps subprocess and filesystem diagnostics out of user-facing output.
func Failure(err error) *Error {
	var known *Error
	if errors.As(err, &known) {
		return known
	}
	e := problem("command_failed", "the operation could not be completed")
	e.cause = err
	var file *os.PathError
	if errors.As(err, &file) {
		e.Details["path"] = file.Path
	}
	switch {
	case errors.Is(err, os.ErrPermission), errors.Is(err, syscall.EROFS):
		e.Message = "gws cannot access a required file or directory"
		e.Details["reason"] = "access_denied"
	case errors.Is(err, syscall.ENOSPC):
		e.Message = "there is not enough disk space to save changes"
		e.Details["reason"] = "disk_full"
	case errors.Is(err, os.ErrNotExist):
		e.Message = "a required file or directory is missing"
		e.Details["reason"] = "missing_path"
	}
	return e
}

func gitFailure(op, stderr string, err error) *Error {
	e := Failure(err)
	e.Details["operation"] = op
	switch {
	case errors.Is(err, exec.ErrNotFound):
		e.Message = "gws could not find Git"
		e.Details["reason"] = "git_missing"
	case strings.Contains(stderr, "fatal: not a git repository"):
		e.Message = "the current directory is outside a Git repository"
		e.Details["reason"] = "not_git_repository"
	case strings.Contains(stderr, "detected dubious ownership"):
		e.Message = "Git could not verify the repository owner"
		e.Details["reason"] = "repository_owner"
	case strings.Contains(stderr, "identity unknown"), strings.Contains(stderr, "unable to auto-detect email address"), strings.Contains(stderr, "empty ident name"):
		e.Message = "Git needs a name and email address to create a commit"
		e.Details["reason"] = "identity_missing"
	case strings.Contains(stderr, "Permission denied"):
		e.Message = "Git was denied access to a required resource"
		e.Details["reason"] = "access_denied"
	case e.Details["reason"] == nil:
		switch op {
		case "fetch":
			e.Message = "Git could not fetch from origin"
		case "commit":
			e.Message = "Git could not create the commit"
		case "worktree":
			e.Message = "Git could not update the worktree"
		case "add":
			e.Message = "Git could not stage the workspace changes"
		default:
			e.Message = "Git could not complete the repository operation"
		}
	}
	return e
}

type checkout string

// Preserve NUL-delimited paths and patches verbatim. Only scalar queries strip a trailing LF.
func (c checkout) run(input string, args ...string) (string, error) {
	return c.runIndex("", input, args...)
}

func (c checkout) runIndex(index, input string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"--no-replace-objects", "-c", "rerere.enabled=false", "-c", "core.fsmonitor=false"}, args...)...)
	cmd.Dir = string(c)
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		switch key {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_NAMESPACE", "GIT_PREFIX", "GIT_OPTIONAL_LOCKS", "GIT_QUARANTINE_PATH", "GIT_SHALLOW_FILE", "GIT_LITERAL_PATHSPECS", "LC_ALL":
			continue
		}
		cmd.Env = append(cmd.Env, kv)
	}
	cmd.Env = append(cmd.Env, "LC_ALL=C", "GIT_OPTIONAL_LOCKS=0", "GIT_LITERAL_PATHSPECS=1", "GIT_TERMINAL_PROMPT=0")
	if index != "" {
		cmd.Env = append(cmd.Env, "GIT_INDEX_FILE="+index)
	}
	cmd.Stdin = strings.NewReader(input)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", gitFailure(args[0], stderr.String(), err)
	}
	return string(out), nil
}
func (c checkout) git(args ...string) (string, error) {
	out, e := c.run("", args...)
	return strings.TrimSuffix(out, "\n"), e
}
func (c checkout) do(args ...string) error { _, err := c.git(args...); return err }
func exited(err error, n int) bool {
	var e *exec.ExitError
	return errors.As(err, &e) && e.ExitCode() == n
}
func (c checkout) rev(ref string) (string, error) {
	return c.git("rev-parse", "--verify", "--end-of-options", ref)
}
func (c checkout) ancestor(a, b string) (bool, error) {
	e := c.do("merge-base", "--is-ancestor", a, b)
	if exited(e, 1) {
		return false, nil
	}
	return e == nil, e
}
func (c checkout) symbolic(ref string) (string, error) {
	s, e := c.git("symbolic-ref", "--no-recurse", "-q", ref)
	if exited(e, 1) {
		return "", nil
	}
	return s, e
}
func canonical(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}
func (c checkout) admin() (string, error) {
	p, e := c.git("rev-parse", "--absolute-git-dir")
	if e != nil {
		return "", e
	}
	return canonical(p)
}
func (c checkout) common() (string, error) {
	p, e := c.git("rev-parse", "--path-format=absolute", "--git-common-dir")
	if e != nil {
		return "", e
	}
	return canonical(p)
}
func (c checkout) history() error {
	refs, e := c.git("for-each-ref", "--format=%(refname)", "refs/replace")
	if e != nil || refs != "" || os.Getenv("GIT_REPLACE_REF_BASE") != "" || os.Getenv("GIT_GRAFT_FILE") != "" {
		return problem("git_history_override", "cannot trust replacement refs or grafts")
	}
	p, e := c.git("rev-parse", "--path-format=absolute", "--git-path", "info/grafts")
	if e != nil {
		return e
	}
	if fi, err := os.Stat(p); !os.IsNotExist(err) && (err != nil || fi.Size() > 0) {
		return problem("git_history_override", "check %s", p)
	}
	if shallow, err := c.git("rev-parse", "--is-shallow-repository"); err != nil || shallow != "false" {
		return problem("history_incomplete", "a complete history is required")
	}
	return nil
}
func splitZ(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\x00"), "\x00")
}
