package cli

import (
	"fmt"
	"strings"
)

type flagSpec struct {
	name, value, description string
}

type commandSpec struct {
	name, summary string
	usage         []string
	flags         []flagSpec
	note          string
	examples      []string
}

func (c commandSpec) flag(name string) (flagSpec, bool) {
	for _, flag := range c.flags {
		if flag.name == name {
			return flag, true
		}
	}
	return flagSpec{}, false
}

var groups = []struct {
	title    string
	commands []commandSpec
}{
	{"Workspaces", []commandSpec{
		{
			name: "new", summary: "Create an isolated workspace",
			usage: []string{"new [NAME] [options]"},
			flags: []flagSpec{
				{"--base", "REF", "Start from a branch, tag or commit"},
				{"--type", "TYPE", "dev (default), fix, review or test"},
				{"--detach", "", "Create a read-only workspace"},
				{"--fetch", "", "Fetch origin for a read-only workspace"},
				{"--no-enter", "", "Stay in the current shell"},
			},
			note:     "Start from the current branch unless --base is set.\nLocal edits stay in the original checkout.\nReview and test workspaces are read-only.",
			examples: []string{"new feature", "new fix-login --base release --no-enter"},
		},
		{name: "ls", summary: "List workspaces and delivery jobs", usage: []string{"ls"}, examples: []string{"ls --json"}},
		{name: "use", summary: "Open a shell in a workspace", usage: []string{"use [ID]"}, note: "Run exit to return to your original shell.", examples: []string{"use feature"}},
		{name: "path", summary: "Print the workspace directory", usage: []string{"path [ID]"}, examples: []string{"path feature"}},
		{name: "show", summary: "Show the base, branch and default target", usage: []string{"show [ID]"}, examples: []string{"show feature"}},
		{name: "status", summary: "Check local changes, target and job status", usage: []string{"status [ID]"}, examples: []string{"status feature"}},
	}},
	{"Development", []commandSpec{
		{
			name: "diff", summary: "Compare files with the workspace base",
			usage: []string{"diff [ID] [--stat] [--staged | --uncommitted]"},
			flags: []flagSpec{
				{"--stat", "", "Show a summary by file"},
				{"--staged", "", "Compare the index with HEAD"},
				{"--uncommitted", "", "Compare working files with the index"},
			},
			examples: []string{"diff feature --stat", "diff --staged"},
		},
		{
			name: "log", summary: "List commits since the workspace base",
			usage: []string{"log [ID] [-n COUNT] [--stat]"},
			flags: []flagSpec{
				{"-n", "COUNT", "Limit the number of commits"},
				{"--stat", "", "Show a file summary for each commit"},
			},
			examples: []string{"log feature -n 3"},
		},
		{
			name: "commit", summary: "Commit staged changes in this workspace",
			usage: []string{"commit [-a] -m MESSAGE"},
			flags: []flagSpec{
				{"-m", "MESSAGE", "Set the commit message (required)"},
				{"-a", "", "Stage all changes, including new files"},
			},
			note:     "Use -m=--text for a message starting with --.",
			examples: []string{`commit -m "Fix login"`},
		},
	}},
	{"Delivery", []commandSpec{
		{
			name: "apply", summary: "Apply one or more workspaces to a branch",
			usage: []string{
				"apply [ID ...] [options]",
				"apply --continue JOB [--accept-plan HASH [--dry-run]]",
				"apply --verify JOB",
				"apply --abort JOB [--keep-integration]",
			},
			flags: []flagSpec{
				{"--into", "BRANCH", "Choose one local target branch"},
				{"--dry-run", "", "Preview without writing the target"},
				{"--stage", "", "Stage files without creating a commit"},
				{"--ff-only", "", "Require a fast-forward, no replay"},
				{"--accept-plan", "HASH", "Approve a reviewed plan"},
				{"--continue", "JOB", "Resume or confirm a staged delivery"},
				{"--verify", "JOB", "Inspect a staged delivery (read-only)"},
				{"--abort", "JOB", "Stop a job and preserve staged files"},
				{"--keep-integration", "", "Keep the unpublished worktree on abort"},
			},
			note:     "By default, replay as needed, without a merge commit.\nUse --stage or --ff-only, never both.\nThe target must be checked out for --stage.",
			examples: []string{"apply feature --dry-run", "apply api docs --into main --stage", "apply --continue job-42"},
		},
		{
			name: "finish", summary: "Apply one workspace and clean it up",
			usage:    []string{"finish [ID] [--into BRANCH]"},
			flags:    []flagSpec{{"--into", "BRANCH", "Choose a local target branch"}},
			note:     "Cleanup runs only after delivery is confirmed.",
			examples: []string{"finish feature"},
		},
	}},
	{"Cleanup and diagnostics", []commandSpec{
		{
			name: "rm", summary: "Remove a workspace", usage: []string{"rm ID [--force]"},
			flags: []flagSpec{{"--force", "", "Discard local edits and unpublished commits"}},
			note:  "Active jobs still block removal.", examples: []string{"rm feature"},
		},
		{name: "doctor", summary: "Inspect workspaces and integration jobs", usage: []string{"doctor"}, examples: []string{"doctor --json"}},
		{
			name: "gc", summary: "Clean up temporary integration worktrees", usage: []string{"gc [--dry-run]"},
			flags:    []flagSpec{{"--dry-run", "", "List candidates without removing them"}},
			examples: []string{"gc --dry-run"},
		},
		{name: "capabilities", summary: "Show supported features and JSON version", usage: []string{"capabilities"}, examples: []string{"capabilities --json"}},
	}},
}

func lookupCommand(name string) (commandSpec, bool) {
	for _, group := range groups {
		for _, command := range group.commands {
			if command.name == name {
				return command, true
			}
		}
	}
	return commandSpec{}, false
}

func helpText(name string) string {
	var b strings.Builder
	if name == "" {
		b.WriteString("gws — Isolated Git workspaces\n\nUsage\n  gws <command> [options]\n  gws help <command>\n")
		for _, group := range groups {
			fmt.Fprintf(&b, "\n%s\n", group.title)
			for _, cmd := range group.commands {
				fmt.Fprintf(&b, "  %-14s%s\n", cmd.name, cmd.summary)
			}
		}
		b.WriteString(`
Options
  -h, --help    Show help for gws or a command
  --version     Print the gws version
  --json        Print machine-readable output

Examples
  gws new feature --base main --no-enter
  gws apply feature --dry-run
  gws apply --help`)
		return b.String()
	}

	cmd, _ := lookupCommand(name)
	fmt.Fprintf(&b, "gws %s — %s\n\nUsage\n", name, cmd.summary)
	for _, usage := range cmd.usage {
		fmt.Fprintf(&b, "  gws %s\n", usage)
	}
	if strings.Contains(cmd.usage[0], "[ID") {
		b.WriteString("\nOmit the ID or unique name to use the current workspace.\n")
	} else if name == "rm" {
		b.WriteString("\nUse a workspace ID or unique name.\n")
	}
	if cmd.note != "" {
		fmt.Fprintf(&b, "\n%s\n", cmd.note)
	}
	b.WriteString("\nOptions\n")
	flags := append([]flagSpec{}, cmd.flags...)
	flags = append(flags, flagSpec{"--json", "", "Print machine-readable output"}, flagSpec{"-h, --help", "", "Show this help"})
	width := 0
	for _, f := range flags {
		width = max(width, len(f.label()))
	}
	for _, f := range flags {
		fmt.Fprintf(&b, "  %-*s  %s\n", width, f.label(), f.description)
	}
	b.WriteString("\nExamples\n")
	for _, example := range cmd.examples {
		fmt.Fprintf(&b, "  gws %s\n", example)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func (f flagSpec) label() string {
	return strings.TrimSpace(f.name + " " + f.value)
}
