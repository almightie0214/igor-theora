package goalloop

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/snapshot"
)

//go:embed contract.md
var implementerContract string

type handoff struct {
	Wheel          int                `json:"wheel"`
	Role           string             `json:"role,omitempty"`
	SessionEnd     session.Reason     `json:"session_end"`
	Status         string             `json:"report_status,omitempty"`
	Interpretation string             `json:"interpretation,omitempty"`
	Snapshot       string             `json:"snapshot"`
	Changes        []snapshot.Change  `json:"changes"`
	Failed         []gate.CheckResult `json:"failed_checks,omitempty"`
	Review         string             `json:"review,omitempty"`
	Decision       string             `json:"decision"`
	Detail         string             `json:"detail,omitempty"`
}

func (h handoff) text() string {
	if h.Wheel == 0 {
		return ""
	}
	data, _ := json.Marshal(h)
	return string(data)
}

func (r *run) saveHandoff(h handoff, suffix string) error {
	return jsonFile(filepath.Join(r.dir, fmt.Sprintf("wheel-%03d%s.json", h.Wheel, suffix)), h)
}

func (r *run) take(ctx context.Context) error {
	id, err := r.store.Snapshot(ctx)
	if err == nil {
		r.current = id
	}
	return err
}

func (r *run) session(ctx context.Context, role string, s session.Session) (session.Result, error) {
	start := r.current
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s.Tools.Stall = r.opts.Stall
	s.Compact = r.opts.Compact
	s.Provider = r.opts.Implementer
	if role == "reviewer" {
		s.Provider = r.opts.Reviewer
	}
	s.Record = func(e session.Event) {
		var kind string
		var value any
		switch {
		case e.Request != nil:
			kind, value = "model_request", e.Request
		case e.Response != nil:
			kind, value = "model_response", e.Response
		case e.Window != nil:
			kind, value = "window_refresh", e.Window
		case e.Compaction != nil:
			kind, value = "compaction", e.Compaction
		default:
			kind, value = e.Item.Kind, e.Item
		}
		if e.Memo {
			kind = "memo_" + kind
		}
		data := map[string]any{"role": role, "value": value}
		if e.Err != nil {
			data["error"] = e.Err.Error()
		}
		if err := r.event(kind, data); err != nil {
			cancel()
		}
	}
	if role == "implementer" {
		s.AfterTool = func(call, _ codex.Item) error {
			if err := r.take(ctx); err != nil {
				return err
			}
			return r.event("snapshot", map[string]string{"role": role, "call_id": call.CallID, "snapshot": r.current})
		}
	}
	brief := s.Brief
	for n := 1; ; n++ {
		r.sessionNumber++
		s.Transcript = filepath.Join(r.dir, fmt.Sprintf("transcript-%s-%03d.jsonl", role, r.sessionNumber))
		res, err := session.Run(ctx, s)
		if res.Reason != session.ContextFull || err != nil || r.logErr != nil {
			return res, errors.Join(err, r.logErr)
		}
		h := handoff{Wheel: r.wheel, Role: role, SessionEnd: res.Reason, Decision: "continue"}
		if err := r.changes(ctx, start, &h); err != nil {
			return res, err
		}
		if err := r.saveHandoff(h, fmt.Sprintf("-%s-%03d", role, n)); err != nil {
			return res, err
		}
		s.Brief = brief + "\n\n# Handoff\n" + h.text()
	}
}

func (r *run) changes(ctx context.Context, start string, h *handoff) error {
	h.Snapshot = r.current
	if r.current == start {
		h.Changes = nil
		return nil
	}
	diff, err := r.store.Diff(ctx, start, r.current, 0)
	h.Changes = diff.Changes
	return err
}

func (r *run) implement(ctx context.Context, last handoff, h *handoff) (err error) {
	e, err := r.startWorker(ctx, r.work, r.cache, false)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, e.Close()) }()
	start := r.current
	brief := "# Goal\n" + r.goal.Goal
	if previous := last.text(); previous != "" {
		brief += "\n\n# Handoff\n" + previous
	}
	s := session.Session{Role: "implementer", Tools: session.Tools{Executor: e}, Contract: implementerContract, Brief: brief, AgentsMD: r.agents, ClaudeMD: r.claude}
	res, err := r.session(ctx, "implementer", s)
	h.SessionEnd = res.Reason
	if res.Report != nil {
		h.Status, h.Interpretation = res.Report.Status, res.Report.Summary
	}
	if err != nil || h.Status != "done" {
		h.Decision = string(res.Reason)
		if h.Status != "" {
			h.Decision = h.Status
		}
		return errors.Join(err, r.changes(ctx, start, h))
	}
	return nil
}

func (r *run) turn(ctx context.Context, last handoff) (handoff, error) {
	h := handoff{Wheel: r.wheel, Decision: "error"}
	start := r.current
	if err := r.implement(ctx, last, &h); err != nil || h.Status != "done" {
		return h, err
	}
	if err := r.take(ctx); err != nil {
		return h, err
	}
	v, err := gate.Run(ctx, gate.Input{Goal: r.goal.Goal, Base: r.base, Candidate: r.current, Definition: r.definition}, r.gateDeps())
	if err != nil {
		return h, err
	}
	r.current = v.Snapshot
	if err = r.event("gate_verdict", v); err != nil {
		return h, err
	}
	if err = r.changes(ctx, start, &h); err != nil {
		return h, err
	}
	h.Review = v.Review.Reason
	h.Decision, h.Detail = "retry", v.Reason
	for _, c := range v.Checks {
		if len(c.Keys) > 0 {
			h.Failed = append(h.Failed, c)
		}
	}
	keys := failedKeys(h)
	switch {
	case len(h.Changes) == 0:
		h.Decision, h.Detail = "no_progress", "wheel made no tree changes"
	case len(keys) > 0 && maps.Equal(keys, failedKeys(last)):
		h.Decision, h.Detail = "no_progress", "repeated check failures: "+strings.Join(slices.Sorted(maps.Keys(keys)), ", ")
	case v.Pass:
		h.Decision = "pass"
	}
	return h, nil
}

func failedKeys(h handoff) map[string]bool {
	keys := make(map[string]bool)
	for _, c := range h.Failed {
		for _, key := range c.Keys {
			keys[key] = true
		}
	}
	return keys
}
