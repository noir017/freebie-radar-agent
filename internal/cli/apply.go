package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"strings"

	"github.com/noir017/freebie-radar-agent/internal/radar"
)

// Decision is one reviewed item, as written by an agent.
type Decision struct {
	ID       int64  `json:"id"`
	Kind     string `json:"kind,omitempty"`
	Category string `json:"category,omitempty"`
	Action   string `json:"action,omitempty"` // keep (default) | star | ignore
	Note     string `json:"note,omitempty"`
}

// Result reports what apply did (or would do) for one decision.
type Result struct {
	ID       int64    `json:"id"`
	OK       bool     `json:"ok"`
	Action   string   `json:"action"`
	Changes  []string `json:"changes,omitempty"`
	Error    string   `json:"error,omitempty"`
	Skipped  bool     `json:"skipped,omitempty"`
	WasTitle string   `json:"title,omitempty"`
}

// parseDecisions accepts a JSON array, {"decisions": [...]}, or JSON lines.
func parseDecisions(data []byte) ([]Decision, error) {
	data = bytes.TrimSpace(data)
	if len(data) == 0 {
		return nil, usagef("no decisions on stdin")
	}
	var ds []Decision
	switch data[0] {
	case '[':
		if err := json.Unmarshal(data, &ds); err != nil {
			return nil, usagef("decisions: %v", err)
		}
	case '{':
		var wrapped struct {
			Decisions []Decision `json:"decisions"`
		}
		if json.Unmarshal(data, &wrapped) == nil && wrapped.Decisions != nil {
			ds = wrapped.Decisions
			break
		}
		dec := json.NewDecoder(bytes.NewReader(data))
		for dec.More() {
			var d Decision
			if err := dec.Decode(&d); err != nil {
				return nil, usagef("decisions (JSON lines): %v", err)
			}
			ds = append(ds, d)
		}
	default:
		return nil, usagef("decisions must be JSON (array or lines)")
	}
	seen := map[int64]bool{}
	for i := range ds {
		d := &ds[i]
		d.Action = strings.ToLower(strings.TrimSpace(d.Action))
		if d.Action == "" {
			d.Action = "keep"
		}
		if d.ID <= 0 {
			return nil, usagef("decision %d: missing id", i+1)
		}
		if seen[d.ID] {
			return nil, usagef("decision %d: id %d appears twice", i+1, d.ID)
		}
		seen[d.ID] = true
		switch d.Action {
		case "keep", "star", "ignore":
		default:
			return nil, usagef("decision for %d: action must be keep, star or ignore", d.ID)
		}
	}
	return ds, nil
}

func (a *app) apply(args []string) error {
	var dry bool
	var inline string
	pos, err := flags("apply", args, func(fs *flag.FlagSet) {
		fs.BoolVar(&dry, "dry-run", false, "validate and show the plan without writing")
		fs.StringVar(&inline, "json", "", "decisions as a JSON argument instead of stdin")
	})
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return usagef("apply takes decisions from --json or stdin, not positional arguments")
	}
	var data []byte
	if inline != "" {
		data = []byte(inline)
	} else if data, err = a.stdinData(); err != nil {
		return err
	}
	ds, err := parseDecisions(data)
	if err != nil {
		return err
	}
	tax, err := a.client.Taxonomy(a.ctx)
	if err != nil {
		return err
	}
	for _, d := range ds {
		if d.Kind != "" && !tax.HasKind(d.Kind) {
			return usagef("decision for %d: unknown kind %q (see fradar taxonomy)", d.ID, d.Kind)
		}
		if d.Category != "" && !tax.HasCategory(d.Category) {
			return usagef("decision for %d: unknown category %q (see fradar taxonomy)", d.ID, d.Category)
		}
	}

	results := make([]Result, 0, len(ds))
	var ignoreIDs, doneIDs []int64
	failed := 0
	for _, d := range ds {
		r := a.applyOne(d, dry)
		if r.OK && !r.Skipped {
			doneIDs = append(doneIDs, d.ID)
			if d.Action == "ignore" {
				ignoreIDs = append(ignoreIDs, d.ID)
			}
		}
		if !r.OK {
			failed++
		}
		results = append(results, r)
	}
	if !dry {
		if err := a.client.Batch(a.ctx, ignoreIDs, "ignore"); err != nil {
			return fmt.Errorf("ignore %v: %w", ignoreIDs, err)
		}
		if err := a.client.Batch(a.ctx, doneIDs, "read"); err != nil {
			return fmt.Errorf("mark done %v: %w", doneIDs, err)
		}
	}
	out := map[string]any{"dry_run": dry, "applied": len(doneIDs), "failed": failed, "results": results}
	if err := a.emit(out); err != nil {
		return err
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d decisions failed (see results)", failed, len(ds))
	}
	return nil
}

// applyOne diffs a decision against the item and writes classification and star.
// Ignore and "done" are batched by the caller.
func (a *app) applyOne(d Decision, dry bool) Result {
	r := Result{ID: d.ID, Action: d.Action}
	it, err := a.client.GetItem(a.ctx, d.ID)
	if err != nil {
		if errors.Is(err, radar.ErrNotFound) {
			r.Error = "item not found"
		} else {
			r.Error = err.Error()
		}
		return r
	}
	r.WasTitle = clip(it.Title, 40)

	var kind, category *string
	if d.Kind != "" && d.Kind != it.Kind {
		kind = &d.Kind
		r.Changes = append(r.Changes, fmt.Sprintf("kind %s→%s", it.Kind, d.Kind))
	}
	if d.Category != "" && d.Category != it.Category {
		category = &d.Category
		r.Changes = append(r.Changes, fmt.Sprintf("category %s→%s", it.Category, d.Category))
	}
	if d.Action == "star" && !bool(it.Starred) {
		r.Changes = append(r.Changes, "star")
	}
	if d.Action == "ignore" && it.Status != "ignored" {
		r.Changes = append(r.Changes, "ignore")
	}
	if dry {
		r.OK = true
		return r
	}
	if kind != nil || category != nil {
		if err := a.client.Classify(a.ctx, d.ID, kind, category, d.Note); err != nil {
			r.Error = "classify: " + err.Error()
			return r
		}
	}
	if d.Action == "star" && !bool(it.Starred) {
		if err := a.client.SetStarred(a.ctx, d.ID, true); err != nil {
			r.Error = "star: " + err.Error()
			return r
		}
	}
	r.OK = true
	return r
}
