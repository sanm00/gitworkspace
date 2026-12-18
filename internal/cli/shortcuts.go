package cli

import (
	"fmt"
	"strings"
	"unicode"
)

var aliases = map[string]map[string]string{
	"new":    {"-b": "--base", "-n": "--no-enter"},
	"apply":  {"-s": "--stage", "-t": "--into", "-n": "--dry-run"},
	"finish": {"-t": "--into"},
	"ls":     {"-v": "--verbose"},
}

func display(s string) string {
	if strings.IndexFunc(s, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
		return fmt.Sprintf("%q", s)
	}
	return s
}
