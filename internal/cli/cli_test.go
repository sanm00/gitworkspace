package cli

import "testing"

func TestApplyOptions(t *testing.T) {
	for _, args := range [][]string{
		{"apply", "x", "--stage", "--ff-only"},
		{"apply", "--continue", "j", "--dry-run"},
		{"apply", "--abort", "j", "--accept-plan", "hash"},
		{"apply", "--verify", "j", "--into", "a"},
		{"apply", "x", "--continue", "j"},
		{"apply", "--continue", "a", "--abort", "b"},
		{"apply", "--stage", "--stage"},
		{"finish", "--stage"},
		{"finish", "x", "y"},
		{"rm", "--force"},
		{"commit", "-a"},
		{"commit", "-m", "--json"},
		{"commit", "-m", "-a"},
		{"apply", "one", "--keep-integration"},
		{"apply", "--continue", "j", "--keep-integration"},
		{"new", "--snapshot"},
		{"new", "-b", "-n"},
		{"apply", "-t", "-s"},
		{"apply", "-s", "--stage"},
		{"apply", "-n", "--dry-run"},
		{"commit", "-a", "-am", "message"},
		{"sync", "--continue", "--abort"},
		{"sync", "--keep-integration"},
		{"continue", "one", "two"},
		{"apply", "--into"},
		{"apply", "--check"},
	} {
		if _, err := parse(args); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
	for _, args := range [][]string{
		{"apply", "--continue", "j", "--accept-plan", "new", "--dry-run"},
		{"apply", "api", "docs", "--into=b", "--stage", "--json"},
		{"new", "task", "--base", "b", "--no-enter"},
		{"apply", "--abort", "j", "--keep-integration"},
		{"commit", "-m=--json"},
		{"--json", "commit", "-m", "hello", "-a"},
	} {
		if _, err := parse(args); err != nil {
			t.Errorf("%v: %v", args, err)
		}
	}
}
