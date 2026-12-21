package sdk_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sanm00/gitworkspace/sdk"
)

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func code(t *testing.T, err error, want string) {
	t.Helper()
	var e *sdk.Error
	if !errors.As(err, &e) || e.Code != want {
		t.Fatalf("want %s, got %#v", want, err)
	}
}
func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
	b, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, b)
	}
	return strings.TrimSpace(string(b))
}
func repo(t *testing.T) (*sdk.Client, string) {
	t.Helper()
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "config", "user.name", "SDK Test")
	git(t, dir, "config", "user.email", "sdk@example.invalid")
	git(t, dir, "commit", "-qm", "initial", "--allow-empty")
	c, err := sdk.Open(dir)
	check(t, err)
	return c, dir
}
func create(t *testing.T, c *sdk.Client, name string) sdk.Workspace {
	t.Helper()
	w, err := c.Create(t.Context(), sdk.CreateOptions{Name: name, Base: "main"})
	check(t, err)
	check(t, os.WriteFile(filepath.Join(w.Path, name), []byte(name+"\n"), 0600))
	return w
}

func TestLifecycle(t *testing.T) {
	ctx := t.Context()
	c, dir := repo(t)
	cwd, err := os.Getwd()
	check(t, err)
	w := create(t, c, "feature")
	got, err := c.Get(ctx, w.Name)
	check(t, err)
	if got != w {
		t.Fatal(got)
	}
	path, err := c.Path(ctx, w.ID)
	check(t, err)
	if path != w.Path {
		t.Fatal(path)
	}
	before, err := c.Status(ctx, w.ID)
	check(t, err)
	if !before.Dirty || before.Error != "" {
		t.Fatal(before)
	}
	_, err = c.Commit(ctx, w.ID, sdk.CommitOptions{All: true})
	code(t, err, "invalid_argument")
	if git(t, path, "diff", "--cached", "--name-only") != "" {
		t.Fatal("staged without a message")
	}
	head, err := c.Commit(ctx, w.ID, sdk.CommitOptions{Message: "add feature", All: true})
	check(t, err)
	status, err := c.Status(ctx, w.ID)
	check(t, err)
	if status.Dirty || status.Commits != 1 || status.Head != head || head == "" {
		t.Fatal(status)
	}
	patch, err := c.Diff(ctx, w.ID, sdk.DiffOptions{})
	check(t, err)
	log, err := c.Log(ctx, w.ID, 1)
	check(t, err)
	if !strings.Contains(patch, "+feature") || !strings.Contains(log, "add feature") {
		t.Fatal(patch, log)
	}
	code(t, c.Remove(ctx, w.ID, sdk.RemoveOptions{}), "workspace_unpublished")
	opts := sdk.ApplyOptions{IDs: []string{w.ID}, Strategy: sdk.FastForwardOnly, DryRun: true}
	plan, err := c.Apply(ctx, opts)
	check(t, err)
	if !plan.CanApply || plan.PlanDigest == "" || len(plan.Commits) != 1 || git(t, dir, "rev-parse", "HEAD") != w.Start {
		t.Fatal(plan)
	}
	opts.DryRun = false
	opts.AcceptPlan = "stale"
	_, err = c.Apply(ctx, opts)
	code(t, err, "plan_changed")
	opts.AcceptPlan = plan.PlanDigest
	result, err := c.Apply(ctx, opts)
	check(t, err)
	if result.State != "applied" || result.TargetAfter != head || git(t, dir, "rev-parse", "HEAD") != head {
		t.Fatal(result)
	}
	check(t, c.Remove(ctx, w.ID, sdk.RemoveOptions{}))
	spaces, err := c.List(ctx)
	check(t, err)
	if len(spaces) != 0 {
		t.Fatal(spaces)
	}
	now, err := os.Getwd()
	check(t, err)
	if now != cwd {
		t.Fatal(now)
	}
}

func TestStagedBatch(t *testing.T) {
	ctx := t.Context()
	c, dir := repo(t)
	var ids []string
	for _, name := range []string{"first", "second"} {
		w := create(t, c, name)
		_, err := c.Commit(ctx, w.ID, sdk.CommitOptions{Message: name, All: true})
		check(t, err)
		ids = append(ids, w.ID)
	}
	d, err := c.Apply(ctx, sdk.ApplyOptions{IDs: ids, Strategy: sdk.Stage})
	check(t, err)
	if d.State != "staged" || d.JobID == "" || len(d.Sources) != 2 {
		t.Fatal(d)
	}
	v, err := c.Verify(ctx, d.JobID)
	check(t, err)
	if v.Verification != "pending_commit" {
		t.Fatal(v)
	}
	git(t, dir, "commit", "-qm", "batch")
	v, err = c.Continue(ctx, d.JobID, sdk.ContinueOptions{})
	check(t, err)
	if v.State != "applied" {
		t.Fatal(v)
	}
}

func TestConflictAndAbort(t *testing.T) {
	ctx := t.Context()
	c, dir := repo(t)
	w := create(t, c, "file")
	_, err := c.Commit(ctx, w.ID, sdk.CommitOptions{Message: "source", All: true})
	check(t, err)
	check(t, os.WriteFile(filepath.Join(dir, "file"), []byte("target\n"), 0600))
	git(t, dir, "add", "file")
	git(t, dir, "commit", "-qm", "target")
	result, err := c.Apply(ctx, sdk.ApplyOptions{IDs: []string{w.ID}})
	code(t, err, "merge_conflict")
	if result.IntegrationPath == "" || result.JobID == "" {
		t.Fatal(result)
	}
	report, err := c.Doctor(ctx)
	check(t, err)
	if len(report.Jobs) != 1 || len(report.Workspaces) != 1 {
		t.Fatal(report)
	}
	_, err = c.Abort(ctx, result.JobID, sdk.AbortOptions{})
	check(t, err)
	if _, err = os.Stat(result.IntegrationPath); !os.IsNotExist(err) {
		t.Fatal("integration not cleaned up")
	}
	_, err = c.GC(ctx, true)
	check(t, err)
}

func TestGuards(t *testing.T) {
	c, dir := repo(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := c.Create(ctx, sdk.CreateOptions{Name: "cancelled"})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	_, err = c.Doctor(t.Context())
	check(t, err)
	if _, err = os.Stat(filepath.Join(dir, ".git", "gws")); !os.IsNotExist(err) {
		t.Fatal("unexpected metadata")
	}
	_, err = c.Apply(t.Context(), sdk.ApplyOptions{Strategy: "other"})
	code(t, err, "invalid_argument")
	_, err = c.Abort(t.Context(), "", sdk.AbortOptions{})
	code(t, err, "invalid_argument")
	_, err = c.Get(t.Context(), "missing")
	code(t, err, "workspace_not_found")
}

func TestConcurrentClients(t *testing.T) {
	c, dir := repo(t)
	other, err := sdk.Open(dir)
	check(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	errs := make(chan error, 2)
	for _, client := range []*sdk.Client{c, other} {
		go func() { _, err := client.Create(ctx, sdk.CreateOptions{Name: "same"}); errs <- err }()
	}
	for range 2 {
		check(t, <-errs)
	}
	spaces, err := c.List(ctx)
	check(t, err)
	if len(spaces) != 2 {
		t.Fatal(spaces)
	}
	_, err = c.Get(ctx, "same")
	code(t, err, "workspace_ambiguous")
}

func TestExternalReview(t *testing.T) {
	c, dir := repo(t)
	ctx := t.Context()
	w := create(t, c, "external")
	git(t, w.Path, "add", "external")
	git(t, w.Path, "commit", "-qm", "external")
	opts := sdk.ApplyOptions{IDs: []string{w.ID}}
	plan, err := c.Apply(ctx, opts)
	code(t, err, "source_review_required")
	if plan.PlanDigest == "" || len(plan.Commits) != 1 || plan.Commits[0].Review == "" || git(t, dir, "rev-parse", "HEAD") != w.Start {
		t.Fatal(plan)
	}
	opts.AcceptPlan = plan.PlanDigest
	delivered, err := c.Apply(ctx, opts)
	check(t, err)
	if delivered.State != "applied" {
		t.Fatal(delivered)
	}
}

func TestFinish(t *testing.T) {
	c, _ := repo(t)
	ctx := t.Context()
	w := create(t, c, "finish")
	_, err := c.Commit(ctx, w.ID, sdk.CommitOptions{Message: "done", All: true})
	check(t, err)
	result, err := c.Finish(ctx, w.ID, "main")
	check(t, err)
	if result.State != "applied" || result.Details["cleanup"] != "removed" {
		t.Fatal(result)
	}
	_, err = c.Get(ctx, w.ID)
	code(t, err, "workspace_not_found")
}

func TestProtectCallerDirectory(t *testing.T) {
	c, _ := repo(t)
	w := create(t, c, "current")
	t.Chdir(w.Path)
	code(t, c.Remove(t.Context(), w.ID, sdk.RemoveOptions{Force: true}), "workspace_busy")
}
