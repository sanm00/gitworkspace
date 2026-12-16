package cli

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	gw "github.com/sanm00/gitworkspace/internal/gitworkspace"
)

func value(v any) string {
	if v == nil {
		return "-"
	}
	return fmt.Sprint(v)
}

func defaultTarget(row gw.Fields) string {
	if name, _ := row["default_target"].(*string); name != nil {
		return *name
	}
	return "-"
}

func renderList(out io.Writer, rows []gw.Fields) {
	if len(rows) == 0 {
		fmt.Fprintln(out, "No workspaces yet. Create one with gws new feature.")
		return
	}
	table := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(table, "ID\tBASE\tTARGET\tCOMMITS\tDIRTY\tJOBS")
	for _, row := range rows {
		var jobs []string
		for _, j := range row["jobs"].([]gw.Fields) {
			jobs = append(jobs, fmt.Sprintf("%s:%s", j["job_id"], j["state"]))
		}
		fmt.Fprintf(table, "%v\t%v\t%s\t%s\t%s\t%s\n", row["id"], row["base_ref"], defaultTarget(row), value(row["commits"]), value(row["dirty"]), strings.Join(jobs, ", "))
	}
	table.Flush()
	for _, row := range rows {
		renderIssues(out, row)
	}
}

func renderIssues(out io.Writer, d gw.Fields) {
	if msg, ok := d["error"].(string); ok {
		fmt.Fprintf(out, "Warning  %v: %s\nNext     Check git worktree list and the workspace path.\n", d["id"], sentence(msg))
	}
	if msg, ok := d["target_error"].(string); ok {
		fmt.Fprintf(out, "Warning  %v: %s\nNext     Check git branch --list and git status in the target checkout.\n", d["id"], sentence(msg))
	}
}

func renderStatus(out io.Writer, d gw.Fields) {
	fmt.Fprintf(out, "Workspace  %v (%v)\nPath       %v\nBase       %v @ %v\nTarget     %s\n", d["id"], d["state"], d["worktree_path"], d["base_ref"], d["base_commit"], defaultTarget(d))
	if d["head"] != nil {
		fmt.Fprintf(out, "Head       %v\nCommits    %s\nDirty      %s\n", d["head"], value(d["commits"]), value(d["dirty"]))
	}
	if target, ok := d["target"].(gw.Target); ok {
		fmt.Fprintf(out, "Target tip %s\n", target.Head)
		if target.Path != "" {
			fmt.Fprintf(out, "Checkout   %s\n", target.Path)
		}
	}
	if counts, ok := d["behind_ahead"].([]string); ok && len(counts) == 2 {
		fmt.Fprintf(out, "History    %s behind, %s ahead\n", counts[0], counts[1])
	}
	renderIssues(out, d)
	for _, job := range d["jobs"].([]gw.Fields) {
		renderJob(out, job)
	}
}

func renderJob(out io.Writer, d gw.Fields) {
	id := d["job_id"]
	fmt.Fprintf(out, "Job      %v  %v → %v  (%v)\n", id, d["workspace_ids"], d["target_branch"], d["state"])
	switch d["state"] {
	case "staged":
		fmt.Fprintf(out, "Next     Check the batch with gws apply --verify %v\n", id)
	case "pending":
		fmt.Fprintf(out, "Next     After fixing the blocker, run gws apply --continue %v\n", id)
	case "conflict":
		fmt.Fprintf(out, "Next     Resolve and stage files in %v\n         gws apply --continue %v\n", d["integration_path"], id)
	case "awaiting_review":
		fmt.Fprintf(out, "Next     Review the revised plan with gws apply --continue %v\n", id)
	case "publishing", "recovery_required":
		if v, ok := d["publication"].(string); ok {
			fmt.Fprintf(out, "Target   %s  expected %v  observed %v\n", v, value(d["expected_head"]), value(d["observed_head"]))
			if v != "unknown" {
				fmt.Fprintf(out, "Next     Recheck the recorded result with gws apply --continue %v\n", id)
				break
			}
		}
		fmt.Fprintln(out, "Next     Verify the target history and local files before retrying.")
	case "aborted":
		if d["integration_kept"] == true {
			fmt.Fprintf(out, "Kept     %v\n", d["integration_path"])
		}
	case "failed", "closed_unverified":
		fmt.Fprintln(out, "Next     Check the target history before reapplying these changes.")
	}
}

func renderDiagnostics(out io.Writer, o options, d gw.Fields) {
	jobs := d["jobs"].([]gw.Fields)
	if o.command == "doctor" {
		spaces := d["workspaces"].([]*gw.Workspace)
		issues, _ := d["workspace_issues"].(map[string]string)
		fmt.Fprintf(out, "Workspaces  %d\nJobs        %d\n", len(spaces), len(jobs))
		if records, ok := d["record_issues"].(map[string]string); ok {
			for path, msg := range records {
				fmt.Fprintf(out, "Warning  %s\nPath     %s\n", sentence(msg), path)
			}
			fmt.Fprintln(out, "Next     Preserve these files and compare them with your metadata backup before making changes.")
		}
		for _, w := range spaces {
			if issue, ok := issues[w.ID]; ok {
				fmt.Fprintf(out, "Warning  %s: %s\n", w.ID, sentence(issue))
				if w.State == "removing" || w.State == "creating" {
					fmt.Fprintf(out, "Next     Inspect git worktree list. To retry cleanup, run gws rm %s\n", w.ID)
				} else {
					fmt.Fprintln(out, "Next     Check git worktree list before modifying this workspace.")
				}
			} else {
				fmt.Fprintf(out, "  %s  %s  %s\n", w.ID, w.State, w.Path)
			}
		}
		for _, j := range jobs {
			renderJob(out, j)
		}
		return
	}
	count := 0
	for _, j := range jobs {
		if j["action"] == nil {
			continue
		}
		count++
		switch {
		case j["error"] != nil:
			fmt.Fprintf(out, "Warning  Cleanup stopped for %v. %v\nNext     Preserve local files and inspect gws doctor.\n", j["job_id"], j["error"])
		case o.has("--dry-run"):
			fmt.Fprintf(out, "Candidate  %v (requires verification)\n", j["job_id"])
		default:
			fmt.Fprintf(out, "Cleaned  %v\n", j["job_id"])
		}
	}
	if count == 0 {
		fmt.Fprintln(out, "No temporary worktrees need cleanup.")
	}
}
