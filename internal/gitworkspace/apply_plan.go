package gitworkspace

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

type Request struct {
	IDs                                           []string
	Into, Strategy, Accept, Resume, Abort, Verify string
	Dry, Finish, KeepIntegration                  bool
	replanned                                     bool
}
type Source struct {
	ID      string   `json:"workspace_id"`
	Start   string   `json:"base"`
	Head    string   `json:"head"`
	Commits []string `json:"commits"`
}
type Change struct {
	ID     string `json:"id"`
	Parent string `json:"parent"`
	Action string `json:"action"`
	Review string `json:"review,omitempty"`
}
type Plan struct {
	Repo     string   `json:"repository"`
	Target   string   `json:"target_branch"`
	Before   string   `json:"target_head"`
	Strategy string   `json:"strategy"`
	Sources  []Source `json:"sources"`
	Commits  []Change `json:"commits"`
	Existing []string `json:"already_present,omitempty"`
	Revision string   `json:"revision,omitempty"`
}

func (p Plan) Digest() string { b, _ := json.Marshal(p); return fmt.Sprintf("%x", sha256.Sum256(b)) }
func (p Plan) review() bool {
	return slices.ContainsFunc(p.Commits, func(c Change) bool { return c.Review != "" })
}
func (p Plan) result(state string) Fields {
	return Fields{"state": state, "job_id": nil, "plan_digest": p.Digest(), "strategy": p.Strategy, "target_branch": p.Target, "target_head": p.Before, "sources": p.Sources, "commits": p.Commits, "already_present": p.Existing, "target_updated": false, "index_updated": false, "can_apply": false}
}

func (p Plan) same(q Plan) bool {
	if p.Target != q.Target || p.Strategy != q.Strategy || len(p.Sources) != len(q.Sources) {
		return false
	}
	for i, s := range p.Sources {
		b := q.Sources[i]
		if s.ID != b.ID || s.Head != b.Head || s.Start != b.Start {
			return false
		}
	}
	return true
}
func (r *Repo) inputs(req Request) (Plan, Target, error) {
	p := Plan{Repo: r.common, Target: req.Into, Strategy: req.Strategy}
	var t Target
	if p.Strategy == "" {
		p.Strategy = "linear"
	}
	if e := r.cwd.history(); e != nil {
		return p, t, e
	}
	ids := req.IDs
	if len(ids) == 0 {
		ids = []string{""}
	}
	var missing []string
	for _, id := range ids {
		w, e := r.Resolve(id)
		if e != nil {
			return p, t, e
		}
		for _, s := range p.Sources {
			if s.ID == w.ID {
				return p, t, problem("invalid_argument", "duplicate workspace %s", w.ID)
			}
		}
		if req.Into == "" {
			if w.Default == nil {
				missing = append(missing, w.ID)
			} else if p.Target != "" && p.Target != *w.Default {
				return p, t, problem("target_required", "different defaults; select one target with --into")
			} else {
				p.Target = *w.Default
			}
		}
		if req.Finish && req.Into == "" {
			for _, j := range r.Jobs {
				if j.Plan.Target == p.Target || !j.includes(w.ID) || !(j.active() || j.State == "applied" || j.State == "closed_unverified") {
					continue
				}
				e := problem("target_required", "job %s targets %q, but the default is %q", j.ID, j.Plan.Target, p.Target)
				e.Details = Fields{"reason": "different_delivery_target", "job_id": j.ID, "target_branch": j.Plan.Target, "workspace_ids": []string{w.ID}}
				return p, t, e
			}
		}
		head, e := r.head(w, true)
		if e != nil {
			return p, t, e
		}
		c := checkout(w.Path)
		if e = c.inspect(head, "", "workspace_dirty", false); e != nil {
			failure := Failure(e)
			failure.Details["worktree_path"] = w.Path
			failure.Details["workspace_ids"] = []string{w.ID}
			return p, t, failure
		}
		if ok, e := c.ancestor(w.Start, head); e != nil || !ok {
			return p, t, problem("source_changed", "baseline no longer reachable in %s", w.ID)
		}
		p.Sources = append(p.Sources, Source{ID: w.ID, Start: w.Start, Head: head})
	}
	if len(missing) > 0 {
		e := problem("target_required", "select a local branch with --into")
		e.Details["workspace_ids"] = missing
		return p, t, e
	}
	var e error
	t, e = r.target(p.Target)
	if e != nil {
		return p, t, e
	}
	p.Before = t.Head
	return p, t, nil
}
func (r *Repo) plan(p *Plan, exclude string) (*Job, error) {
	history, err := r.deliveryHistory(p.Target, exclude)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	tip := p.Before
	for i, s := range p.Sources {
		w, e := r.Resolve(s.ID)
		if e != nil {
			return nil, e
		}
		list, e := r.cwd.git("rev-list", "--parents", "--reverse", "--topo-order", s.Start+".."+s.Head)
		if e != nil {
			return nil, e
		}
		for _, line := range strings.Split(list, "\n") {
			if line == "" {
				continue
			}
			pair := strings.Fields(line)
			if len(pair) != 2 {
				return nil, problem("source_history_unsupported", "expected one parent for %s", pair[0])
			}
			id := pair[0]
			p.Sources[i].Commits = append(p.Sources[i].Commits, id)
			if seen[id] {
				continue
			}
			seen[id] = true
			already, e := r.cwd.ancestor(id, p.Before)
			if e != nil {
				return nil, e
			}
			if !already && history.delivered[id] != nil {
				if err := r.checkDelivery(history.delivered[id], p.Before); err != nil {
					return nil, err
				}
				already = true
			}
			if already {
				p.Existing = append(p.Existing, id)
				continue
			}
			c := Change{ID: id, Parent: pair[1], Action: "replay"}
			if !slices.Contains(w.Known, id) {
				c.Review = "unknown_origin"
			}
			if prior := history.closed[id]; prior != "" {
				c.Review = "closed_unverified:" + prior
			}
			if p.Strategy == "stage" {
				c.Action = "stage"
			} else if c.Parent == tip {
				c.Action = "reuse"
				tip = id
			} else {
				tip = ""
			}
			p.Commits = append(p.Commits, c)
		}
	}
	var blocks []Fields
	for _, j := range r.Jobs {
		if j.ID == exclude || !j.active() || j.Plan.Target != p.Target {
			continue
		}
		if exclude == "" && j.Plan.same(*p) {
			return j, nil
		}
		var overlap []string
		for _, c := range j.Plan.Commits {
			if seen[c.ID] {
				overlap = append(overlap, c.ID)
			}
		}
		if len(overlap) > 0 {
			next := "continue"
			if j.State == "staged" {
				next = "verify"
			}
			blocks = append(blocks, Fields{"job_id": j.ID, "source_commits": overlap, "state": j.State, "next_action": next})
		}
	}
	if len(blocks) > 0 {
		e := problem("delivery_overlap", "review existing jobs before applying this batch")
		e.Details = Fields{"job_id": nil, "blocking_jobs": blocks, "target_branch": p.Target, "target_updated": false, "index_updated": false, "retryable": false, "next_action": "review_jobs"}
		return nil, e
	}
	if p.Strategy == "ff-only" {
		for _, c := range p.Commits {
			if c.Action != "reuse" {
				return nil, problem("non_fast_forward", "%s requires replay", c.ID)
			}
		}
	}
	return nil, nil
}
