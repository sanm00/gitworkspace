package cli

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"

	gw "github.com/sanm00/gitworkspace/internal/gitworkspace"
)

type options struct {
	command string
	help    bool
	args    []string
	flags   map[string]string
}

func invalid(msg string) error { return &gw.Error{Code: "invalid_argument", Message: msg} }
func parse(argv []string) (options, error) {
	var o options
	o.flags = map[string]string{}
	var command commandSpec
	o.help = len(argv) == 0
	for i := 0; i < len(argv); i++ {
		arg := argv[i]
		if arg == "--json" {
			o.flags[arg] = "1"
			continue
		}
		if arg == "--help" || arg == "-h" || arg == "help" && o.command == "" {
			o.help = true
			continue
		}
		if o.command == "" {
			o.command = arg
			var ok bool
			if command, ok = lookupCommand(arg); !ok {
				return o, invalid(fmt.Sprintf("unknown command %q", arg))
			}
			continue
		}
		if !strings.HasPrefix(arg, "-") {
			o.args = append(o.args, arg)
			continue
		}
		key, val, has := strings.Cut(arg, "=")
		flag, ok := command.flag(key)
		if !ok {
			return o, invalid(fmt.Sprintf("gws %s does not support %q", o.command, key))
		}
		if o.has(key) {
			return o, invalid("use " + key + " only once")
		}
		if flag.value != "" {
			if !has {
				i++
				if i == len(argv) || strings.HasPrefix(argv[i], "--") || (key == "-m" && (argv[i] == "-a" || argv[i] == "-h")) {
					return o, invalid("missing value for " + flag.label())
				}
				val = argv[i]
			}
			if val == "" {
				return o, invalid("missing value for " + flag.label())
			}
		} else {
			if has {
				return o, invalid(key + " does not take a value")
			}
			val = "1"
		}
		o.flags[key] = val
	}
	if o.help {
		return o, nil
	}
	n := len(o.args)
	switch o.command {
	case "":
		return o, invalid("missing command")
	case "apply":
		count := 0
		for _, k := range []string{"--continue", "--abort", "--verify"} {
			if o.has(k) {
				count++
			}
		}
		changesPlan := n != 0 || o.has("--into") || o.has("--stage") || o.has("--ff-only")
		invalidReview := o.has("--accept-plan") && !o.has("--continue") || o.has("--dry-run") && !o.has("--accept-plan")
		switch {
		case o.has("--stage") && o.has("--ff-only"):
			return o, invalid("choose either --stage or --ff-only")
		case o.has("--keep-integration") && !o.has("--abort"):
			return o, invalid("--keep-integration requires --abort JOB")
		case count > 1:
			return o, invalid("choose one of --continue, --abort or --verify")
		case count > 0 && changesPlan:
			return o, invalid("an existing job already has its sources, target and strategy")
		case count > 0 && invalidReview:
			return o, invalid("preview a revised job with --continue JOB --accept-plan HASH --dry-run")
		}
	case "ls", "commit", "doctor", "gc", "capabilities":
		if n != 0 {
			return o, invalid("gws " + o.command + " takes no positional arguments")
		}
	case "rm":
		if n != 1 {
			return o, invalid("gws rm needs exactly one workspace ID or name")
		}
	default:
		if n > 1 {
			return o, invalid("gws " + o.command + " accepts only one workspace at a time")
		}
	}
	if o.command == "commit" && !o.has("-m") {
		return o, invalid("a commit message is required. Use -m MESSAGE")
	}
	if o.has("--staged") && o.has("--uncommitted") {
		return o, invalid("choose either --staged or --uncommitted")
	}
	if o.has("-n") {
		if n, e := strconv.Atoi(o.flags["-n"]); e != nil || n <= 0 {
			return o, invalid("-n needs a positive commit count")
		}
	}
	return o, nil
}
func (o options) has(k string) bool { return o.flags[k] != "" }
func terminal() bool {
	for _, f := range []*os.File{os.Stdin, os.Stdout} {
		s, e := f.Stat()
		if e != nil || s.Mode()&os.ModeCharDevice == 0 {
			return false
		}
	}
	return true
}
func (o options) execute(r *gw.Repo) (any, error) {
	key := ""
	if len(o.args) > 0 {
		key = o.args[0]
	}
	f := o.flags
	switch o.command {
	case "new", "use":
		var w *gw.Workspace
		var e error
		if o.command == "new" {
			w, e = r.New(key, f["--base"], f["--type"], o.has("--detach"), o.has("--fetch"))
		} else {
			w, e = r.Resolve(key)
			if e == nil {
				_, e = r.CheckedPath(w)
			}
		}
		if e != nil {
			return nil, e
		}
		if o.has("--json") || o.has("--no-enter") || !terminal() {
			return w, nil
		}
		r.Close()
		shell := os.Getenv("SHELL")
		if shell == "" {
			shell = "/bin/sh"
		}
		fmt.Printf("%s  %s\n", w.ID, w.Path)
		cmd := exec.Command(shell, "-i")
		cmd.Dir = w.Path
		cmd.Stdin = os.Stdin
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return nil, &gw.Error{Code: "command_failed", Message: "the workspace shell did not exit successfully", Details: gw.Fields{"reason": "shell_failed", "worktree_path": w.Path}}
		}
		return "", nil
	case "ls":
		result := []gw.Fields{}
		for _, w := range r.Spaces {
			result = append(result, r.Status(w))
		}
		return result, nil
	case "show", "status", "path", "rm":
		w, e := r.Resolve(key)
		if e != nil {
			return nil, e
		}
		switch o.command {
		case "show":
			return w, nil
		case "status":
			return r.Status(w), nil
		case "path":
			return r.CheckedPath(w)
		}
		return gw.Fields{"id": w.ID, "state": "removed"}, r.Remove(w, o.has("--force"), "")
	case "commit":
		return r.Commit(f["-m"], o.has("-a"))
	case "diff", "log":
		n, _ := strconv.Atoi(f["-n"])
		return r.Inspect(key, o.command, o.has("--stat"), o.has("--staged"), o.has("--uncommitted"), n)
	case "apply", "finish":
		q := gw.Request{IDs: o.args, Into: f["--into"], Accept: f["--accept-plan"], Resume: f["--continue"], Abort: f["--abort"], Verify: f["--verify"], Dry: o.has("--dry-run"), KeepIntegration: o.has("--keep-integration"), Finish: o.command == "finish"}
		if o.has("--stage") {
			q.Strategy = "stage"
		} else if o.has("--ff-only") {
			q.Strategy = "ff-only"
		}
		return r.Apply(q)
	default:
		return r.Doctor(o.command == "gc", o.has("--dry-run"))
	}
}
func Run(argv []string) int {
	if len(argv) > 0 && argv[0] == "--version" {
		fmt.Println("gws", buildVersion())
		return 0
	}
	o, err := parse(argv)
	var data any
	if err == nil && o.help {
		data = helpText(o.command)
		if o.command == "" {
			o.command = "help"
		}
	} else if err == nil && o.command == "capabilities" {
		data = gw.Fields{"schema_version": 3, "strategies": []string{"linear", "ff-only", "stage"}, "batch": true, "dry_run": true, "continue": true, "verify": true, "abort": true, "keep_integration": true}
	} else if err == nil {
		for {
			open := gw.Open
			if o.command == "doctor" {
				open = gw.OpenForDoctor
			}
			r, e := open(".")
			if e != nil {
				err = e
				break
			}
			data, err = o.execute(r)
			r.Close()
			var failure *gw.Error
			if !errors.As(err, &failure) || failure.Code != "source_review_required" || o.command != "apply" || o.has("--json") || o.has("--accept-plan") || !terminal() {
				break
			}
			render(o, failure.Details)
			fmt.Print("Approve the listed commits for this target? [y/N] ")
			line, e := bufio.NewReader(os.Stdin).ReadString('\n')
			if e != nil || !strings.EqualFold(strings.TrimSpace(line), "y") {
				break
			}
			o.flags["--accept-plan"] = failure.Details["plan_digest"].(string)
		}
	}
	var failure *gw.Error
	if err != nil {
		data = nil
		failure = describeError(o, err)
	}
	if o.has("--json") || err != nil && strings.Contains(" "+strings.Join(argv, " ")+" ", " --json ") {
		if e := json.NewEncoder(os.Stdout).Encode(gw.Fields{"schema_version": 3, "command": o.command, "data": data, "error": failure}); e != nil {
			return 1
		}
	} else if failure != nil {
		renderError(os.Stderr, failure)
	} else {
		render(o, data)
	}
	if err != nil {
		return 1
	}
	return 0
}
func render(o options, data any) {
	if d, ok := data.(gw.Fields); ok && renderPlan(os.Stdout, d) {
		return
	}
	switch d := data.(type) {
	case string:
		if d != "" {
			fmt.Println(d)
		}
	case *gw.Workspace:
		target := "(specify --into)"
		if d.Default != nil {
			target = *d.Default
		}
		fmt.Printf("%s  %s\nBase    %s @ %s\nTarget  %s\n", d.ID, d.Path, d.Base, d.Start, target)
	case []gw.Fields:
		renderList(os.Stdout, d)
	case gw.Fields:
		switch o.command {
		case "status":
			renderStatus(os.Stdout, d)
		case "doctor", "gc":
			renderDiagnostics(os.Stdout, o, d)
		default:
			b, _ := json.MarshalIndent(d, "", "  ")
			fmt.Println(string(b))
		}
	}
}

func renderPlan(out io.Writer, d gw.Fields) bool {
	sources, ok := d["sources"].([]gw.Source)
	if !ok {
		return false
	}
	names := make([]string, 0, len(sources))
	for _, s := range sources {
		names = append(names, s.ID)
	}
	fmt.Fprintf(out, "%s → %v  (%v)\nState    %v\n", strings.Join(names, ", "), d["target_branch"], d["strategy"], d["state"])
	job, _ := d["job_id"].(string)
	if job != "" {
		fmt.Fprintf(out, "Job      %s\n", job)
	}
	if d["target_after"] != nil {
		fmt.Fprintf(out, "Head     %v\n", d["target_after"])
	}
	if d["cleanup"] != nil {
		fmt.Fprintf(out, "Cleanup  %v\n", d["cleanup"])
	}
	if d["warning"] != nil {
		fmt.Fprintf(out, "Warning  %v\nNext     Inspect gws doctor before cleaning up.\n", d["warning"])
	}
	if d["conflicts"] != nil {
		fmt.Fprintf(out, "Conflicts  %q\n", d["conflicts"])
	}
	if v, ok := d["verification"].(string); ok {
		for _, key := range []string{"expected", "different", "uncommitted"} {
			if text, _ := d[key].(string); text != "" {
				fmt.Fprintf(out, "%s\n%s\n", sentence(key), text)
			}
		}
		switch v {
		case "exact":
			fmt.Fprintf(out, "Matched  %v\nNext     Confirm delivery with gws apply --continue %s\n", d["matched"], job)
		case "pending_commit":
			fmt.Fprintf(out, "The changes are staged. Review git diff --cached in the target checkout.\nAfter committing, run gws apply --continue %s\n", job)
		case "diverged":
			fmt.Fprintln(out, "No single commit matches this batch. Review git log and the differences before closing the job.")
		default:
			fmt.Fprintln(out, "Delivery could not be verified. Check the target history and gws doctor.")
		}
		return true
	}
	switch d["state"] {
	case "review_required", "awaiting_review", "dry_run":
		fmt.Fprintf(out, "Base     %v\n", d["target_head"])
		if d["previous_target"] != nil {
			fmt.Fprintf(out, "Previous %v\n", d["previous_target"])
		}
		changes, _ := d["commits"].([]gw.Change)
		for _, c := range changes {
			fmt.Fprintf(out, "%-8s %s %s\n", c.Action, c.ID, c.Review)
		}
		if existing, _ := d["already_present"].([]string); len(existing) > 0 {
			fmt.Fprintf(out, "Present  %v\n", existing)
		}
		if d["planned_result"] != nil {
			fmt.Fprintf(out, "Result   %v\n", d["planned_result"])
		}
		fmt.Fprintf(out, "Plan     %v\n", d["plan_digest"])
		if d["state"] == "review_required" && d["next_action"] == nil {
			fmt.Fprintln(out, "Next     Review the commits. To approve this plan, add --accept-plan HASH using the plan hash above.")
		}
	case "conflict":
		if job != "" {
			fmt.Fprintf(out, "Resolve and stage in %v\nThen run gws apply --continue %s\n", d["integration_path"], job)
		}
	case "pending":
		fmt.Fprintf(out, "After resolving the blocker, run gws apply --continue %s\n", job)
	case "aborted":
		if d["integration_kept"] == true {
			fmt.Fprintf(out, "Kept     %v\nNext     Save the resolution before starting a new job.\n", d["integration_path"])
		}
	case "staged":
		fmt.Fprintf(out, "Review and commit in the target checkout, then run gws apply --continue %s\n", job)
	case "recovery_required", "publishing":
		fmt.Fprintln(out, "Inspect the worktrees and run gws doctor before retrying.")
	}
	return true
}
