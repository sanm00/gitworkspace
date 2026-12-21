package gitworkspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestIndirectRebaseReservation(t *testing.T) {
	dir := t.TempDir()
	op := filepath.Join(dir, "rebase-merge")
	if err := os.Mkdir(op, 0700); err != nil {
		t.Fatal(err)
	}
	write := func(file, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(op, file), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("head-name", "refs/heads/topic\n")
	for _, n := range []int{40, 64} {
		pair := strings.Repeat("1", n) + "\n" + strings.Repeat("0", n) + "\n"
		write("update-refs", "refs/heads/b\n"+pair+"refs/heads/c\n"+pair)
		got, err := reservations(dir, "")
		if err != nil || !reflect.DeepEqual(got, []string{"refs/heads/topic", "refs/heads/b", "refs/heads/c"}) {
			t.Fatal(got, err)
		}
	}
	write("update-refs", "refs/heads/b\nbad\n")
	if _, err := reservations(dir, ""); err == nil {
		t.Fatal("incomplete record accepted")
	}
}
func TestRequestIdentityAndApproval(t *testing.T) {
	p := Plan{Repo: "repo", Strategy: "stage", Before: "old", Target: "a", Sources: []Source{{ID: "one", Start: "start", Head: "head"}, {ID: "two", Head: "other"}}}
	q := p
	q.Before = "new"
	if !p.same(q) || p.Digest() == q.Digest() {
		t.Fatal("must find prior job but invalidate old approval")
	}
	q = p
	q.Sources = []Source{p.Sources[1], p.Sources[0]}
	if p.same(q) || p.Digest() == q.Digest() {
		t.Fatal("order not bound")
	}
	q = p
	q.Revision = "job/2"
	if p.Digest() == q.Digest() {
		t.Fatal("generation not bound")
	}
}
func TestLockDoesNotSteal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lock")
	lock, err := lockFile(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err = lockContext(ctx, path, time.Second); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("waiting for lock: %v", err)
	}
	if _, err = lockFile(path, time.Millisecond); err == nil {
		t.Fatal("lock stolen")
	}
}
func TestStatePathSymlink(t *testing.T) {
	root := t.TempDir()
	link := filepath.Join(root, "metadata")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	if err := save(filepath.Join(link, "file.json"), map[string]int{"a": 1}); err == nil {
		t.Fatal("write through symlink")
	}
	if _, err := os.Stat(filepath.Join(root, "file.json")); !os.IsNotExist(err) {
		t.Fatal("unexpected file")
	}
}
