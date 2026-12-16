package cli

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestHelpPages(t *testing.T) {
	checkLayout := func(page string) {
		t.Helper()
		for _, line := range strings.Split(page, "\n") {
			if utf8.RuneCountInString(line) > 60 || strings.TrimRight(line, " \t") != line {
				t.Errorf("check help layout: %q", line)
			}
		}
	}
	index := helpText("")
	checkLayout(index)
	for _, group := range groups {
		for _, cmd := range group.commands {
			t.Run(cmd.name, func(t *testing.T) {
				if !strings.Contains(index, "  "+cmd.name+" ") {
					t.Error("missing command in overview")
				}
				page := helpText(cmd.name)
				checkLayout(page)
				for _, args := range [][]string{{"help", cmd.name}, {cmd.name, "--help"}, {cmd.name, "-h"}} {
					o, err := parse(args)
					if err != nil || !o.help || o.command != cmd.name {
						t.Errorf("help for %v: %+v, %v", args, o, err)
					}
				}
				for _, flag := range cmd.flags {
					if !strings.Contains(page, "  "+flag.label()+" ") {
						t.Errorf("missing flag %s", flag.name)
					}
				}
				for _, section := range []string{"Usage\n  gws " + cmd.name, "Options\n", "Examples\n  gws " + cmd.name} {
					if !strings.Contains(page, section) {
						t.Errorf("missing %q", section)
					}
				}
			})
		}
	}
}

func TestHelpRouting(t *testing.T) {
	for _, args := range [][]string{nil, {"help"}, {"--help"}, {"-h"}} {
		o, err := parse(args)
		if err != nil || !o.help || o.command != "" {
			t.Errorf("overview for %v: %+v, %v", args, o, err)
		}
	}
	if _, err := parse([]string{"help", "unknown"}); err == nil {
		t.Error("unknown help topic accepted")
	}
	for _, args := range [][]string{{"commit", "-m=--help"}, {"new", "help"}, {"new", "--base", "-h"}} {
		o, err := parse(args)
		if err != nil || o.help {
			t.Errorf("help interpreted inside %v", args)
		}
	}
}
