package gitworkspace

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// StructuredInspect uses Git's NUL-delimited output, never the human patch or log.
func (r *Repo) StructuredInspect(key, cmd string, stat, staged, working bool, n int) (Fields, error) {
	w, err := r.Resolve(key)
	if err != nil {
		return nil, err
	}
	head, err := r.head(w, false)
	if err != nil {
		return nil, err
	}
	c := checkout(w.Path)
	data := Fields{"id": w.ID, "base": w.Start, "head": head}
	if cmd == "log" {
		args := []string{"log", "--no-show-signature", "--no-notes", "--no-color", "--encoding=UTF-8", "-z", "--format=%x00%H%x00%an%x00%ae%x00%aI%x00%s"}
		if stat {
			args = append(args, "--numstat", "--find-renames", "--no-ext-diff", "--no-textconv")
		}
		if n > 0 {
			args = append(args, "-n", strconv.Itoa(n))
		}
		out, err := c.run("", append(args, w.Start+".."+head, "--")...)
		if err != nil {
			return nil, err
		}
		commits, err := parseCommits(splitZ(out), stat)
		if err != nil {
			return nil, err
		}
		data["commits"] = commits
		return data, nil
	}
	args := []string{"diff", "--no-ext-diff", "--no-textconv", "--find-renames", "-z"}
	switch {
	case staged:
		data["scope"] = "staged"
		args = append(args, "--cached", head)
	case working:
		data["scope"] = "uncommitted"
	default:
		data["scope"] = "base"
		args = append(args, w.Start)
	}
	if stat {
		raw, e := c.run("", append(args, "--numstat", "--")...)
		if e != nil {
			return nil, e
		}
		stats, rest, e := parseStats(splitZ(raw))
		if e != nil {
			return nil, e
		}
		if len(rest) > 0 {
			return nil, problem("command_failed", "unexpected Git diff statistics")
		}
		data["stats"] = stats
	}
	out, err := c.run("", append(args, "--name-status", "--")...)
	if err != nil {
		return nil, err
	}
	files, err := parseNameStatus(out)
	if err != nil {
		return nil, err
	}
	if !staged {
		out, err = c.run("", "ls-files", "--others", "--exclude-standard", "-z")
		if err != nil {
			return nil, err
		}
		if !utf8.ValidString(out) {
			return nil, problem("invalid_path_encoding", "untracked path is not UTF-8")
		}
		for _, path := range splitZ(out) {
			files = append(files, Fields{"status": "?", "path": path})
		}
	}
	data["files"] = files
	return data, nil
}

func parseNameStatus(out string) ([]Fields, error) {
	if !utf8.ValidString(out) {
		return nil, problem("invalid_path_encoding", "changed path is not UTF-8")
	}
	parts := splitZ(out)
	files := make([]Fields, 0, len(parts)/2)
	for len(parts) > 0 {
		if len(parts) < 2 || parts[0] == "" {
			return nil, problem("command_failed", "unexpected Git diff format")
		}
		status := parts[0]
		parts = parts[1:]
		entry := Fields{"status": status[:1]}
		if strings.HasPrefix(status, "R") || strings.HasPrefix(status, "C") {
			if len(parts) < 2 {
				return nil, problem("command_failed", "missing Git destination path")
			}
			entry["old_path"] = parts[0]
			parts = parts[1:]
		}
		entry["path"] = parts[0]
		files = append(files, entry)
		parts = parts[1:]
	}
	return files, nil
}

// Each commit begins with an empty NUL field. Read its five fields before
// looking for the next marker, since a subject can itself be empty.
func parseCommits(parts []string, stat bool) ([]Fields, error) {
	commits := []Fields{}
	for len(parts) > 0 {
		if len(parts) < 6 || parts[0] != "" {
			return nil, problem("command_failed", "unexpected Git log format")
		}
		commit := Fields{"id": parts[1], "author_name": parts[2], "author_email": parts[3], "authored_at": parts[4], "subject": parts[5]}
		parts = parts[6:]
		if stat {
			stats, remaining, err := parseStats(parts)
			if err != nil {
				return nil, err
			}
			commit["stats"] = stats
			parts = remaining
		}
		commits = append(commits, commit)
	}
	return commits, nil
}

// Git --numstat -z uses an empty path followed by two separate paths for a rename.
func parseStats(parts []string) ([]Fields, []string, error) {
	stats := []Fields{}
	for len(parts) > 0 && parts[0] != "" {
		line := strings.TrimPrefix(parts[0], "\n")
		parts = parts[1:]
		fields := strings.SplitN(line, "\t", 3)
		if len(fields) != 3 {
			return nil, nil, problem("command_failed", "invalid Git statistics")
		}
		path := fields[2]
		row := Fields{"added": nil, "deleted": nil}
		if fields[0] != "-" || fields[1] != "-" {
			a, e1 := strconv.Atoi(fields[0])
			d, e2 := strconv.Atoi(fields[1])
			if e1 != nil || e2 != nil {
				return nil, nil, problem("command_failed", "invalid Git line counts")
			}
			row["added"], row["deleted"] = a, d
		}
		if path == "" {
			if len(parts) < 2 {
				return nil, nil, problem("command_failed", "missing Git rename paths")
			}
			if !utf8.ValidString(parts[0]) {
				return nil, nil, problem("invalid_path_encoding", "old path is not UTF-8")
			}
			row["old_path"], path = parts[0], parts[1]
			parts = parts[2:]
		}
		if !utf8.ValidString(path) {
			return nil, nil, problem("invalid_path_encoding", "path is not UTF-8")
		}
		row["path"] = path
		stats = append(stats, row)
	}
	return stats, parts, nil
}
