// Package skills installs the agent instructions bundled with gws.
package skills

import (
	"crypto/rand"
	_ "embed"
	"errors"
	"os"
	"path/filepath"
)

const Name = "git-workspace"
const file = "SKILL.md"

//go:embed git-workspace/SKILL.md
var content string

var ErrConflict = errors.New("the installed SKILL.md has different content")

// Install writes only git-workspace/SKILL.md under the caller's skills directory.
func Install(dir string, force bool) (string, error) {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	if err := root.Mkdir(Name, 0755); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	info, err := root.Lstat(Name)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errors.New("git-workspace must be a directory, not a symbolic link or file")
	}
	dest := filepath.Join(Name, file)
	state := "installed"
	if info, err := root.Lstat(dest); err == nil {
		if !info.Mode().IsRegular() {
			return "", errors.New("SKILL.md must be a regular file")
		}
		old, err := root.ReadFile(dest)
		if err != nil {
			return "", err
		}
		if string(old) == content {
			return "unchanged", nil
		}
		if !force {
			return "", ErrConflict
		}
		state = "updated"
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}

	// Publish a complete file. Link cannot overwrite a concurrent install.
	tmp := filepath.Join(Name, ".gws-"+rand.Text())
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return "", err
	}
	defer root.Remove(tmp)
	_, err = f.WriteString(content)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", err
	}
	if state == "updated" {
		err = root.Rename(tmp, dest)
	} else {
		err = root.Link(tmp, dest)
	}
	return state, err
}
