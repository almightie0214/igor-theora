package goalloop

import (
	"context"
	_ "embed"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/snapshot"
)

//go:embed orchestrator.md
var orchestratorContract string

type wheelVerdict struct {
	Wheel    int                `json:"wheel"`
	Snapshot string             `json:"snapshot"`
	Proposal string             `json:"proposal"`
	Pass     bool               `json:"pass"`
	Reason   string             `json:"reason"`
	Failed   []gate.CheckResult `json:"failed_checks,omitempty"`
	Review   gate.ReviewResult  `json:"review"`
	Flags    []gate.Flag        `json:"flags"`
	Changes  []snapshot.Change  `json:"changes"`
}

func (r *run) factsLocked() any {
	return map[string]any{"verdicts": r.verdicts, "pieces": r.pieces, "decisions": r.decisions}
}
func (r *run) handoffTextLocked() string {
	return jsonText(map[string]any{"wheel": r.wheel, "facts": r.factsLocked(), "interpretation": r.interpretation})
}

func (r *run) saveLocked() error {
	if r.wheel == 0 {
		return nil
	}
	return r.opts.Store.Handoff(r.goal.ID, r.wheel, r.factsLocked(), r.interpretation)
}
func (r *run) nextWheel() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	next := r.wheel + 1
	if err := r.opts.Store.StartWheel(r.goal.ID, next); err != nil {
		return err
	}
	r.wheel = next
	fmt.Fprintf(r.opts.Progress, "wheel %d\n", r.wheel)
	if err := r.event("", "harness", "wheel_start", r.current, ""); err != nil {
		return err
	}
	return r.saveLocked()
}
func (r *run) decide(actor, situation, choice, reason string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.decisionLocked(actor, situation, choice, reason); err != nil {
		return err
	}
	return r.saveLocked()
}
func (r *run) decisionLocked(actor, situation, choice, reason string) error {
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	err := r.opts.Store.Decision(r.goal.ID, r.wheel, actor, situation, choice, reason, stamp)
	if err != nil {
		return err
	}
	d := gate.Decision{Actor: actor, Situation: situation, Choice: choice, Reason: reason, Wheel: r.wheel, RecordedAt: stamp}
	r.decisions = append(r.decisions, d)
	fmt.Fprintf(r.opts.Progress, "%s: %s (%s)\n", actor, choice, reason)
	return nil
}

func (r *run) coordinate() error {
	s := session.Session{Role: "orchestrator", Provider: r.opts.Orchestrator, Contract: orchestratorContract, Tools: session.Tools{Harness: r.tools()}}
	for {
		r.mu.Lock()
		s.Brief = r.goal.brief() + "\n\n# Handoff\n" + r.handoffTextLocked()
		r.mu.Unlock()
		res, err := r.session(r.ctx, "", s, nil)
		if err != nil {
			return err
		}
		switch res.Reason {
		case "passed":
			return nil
		case session.NoProgress, session.ContextFull:
			if err := r.decide("harness", string(res.Reason), "조율자 세션 교체", "진행 중인 조각을 유지하고 Goal과 핸드오프로 다시 시작함"); err != nil {
				return err
			}
		default:
			return fmt.Errorf("orchestrator stopped: %s", res.Reason)
		}
	}
}
func (r *run) propose(ctx context.Context, reason string) toolResult {
	r.mu.Lock()
	active := r.activeLocked()
	acceptance := r.acceptance
	r.mu.Unlock()
	if active {
		return reject("pieces are still running or waiting for answers")
	}
	if r.goal.needsAcceptance() && acceptance == nil {
		return reject("acceptance tests have not been pinned")
	}
	candidate, err := r.store.Snapshot(ctx)
	if err != nil {
		return output("", err)
	}
	in := gate.Input{Outcome: r.goal.Outcome, Criteria: r.goal.Criteria, OutOfScope: r.goal.OutOfScope, Constraints: r.goal.Constraints, Base: r.base,
		Candidate: candidate, Definition: r.definition, Decisions: r.decisions, Acceptance: acceptance}
	v, err := gate.Run(ctx, in, r.gateDeps())
	if err != nil {
		return output("", err)
	}
	summary, err := r.recordVerdict(ctx, reason, v)
	if err != nil {
		return output("", err)
	}
	if v.Pass {
		return toolResult{text: summary, end: "passed"}
	}
	return output(summary, r.nextWheel())
}
func (r *run) recordVerdict(ctx context.Context, reason string, v gate.Verdict) (string, error) {
	diff, err := r.store.Diff(ctx, r.base, v.Snapshot, 0)
	if err != nil {
		return "", err
	}
	h := wheelVerdict{Wheel: r.wheel, Snapshot: v.Snapshot, Proposal: reason, Pass: v.Pass, Reason: v.Reason, Review: v.Review, Flags: v.Flags, Changes: diff.Changes}
	for _, c := range v.Checks {
		if len(c.Keys) > 0 {
			h.Failed = append(h.Failed, c)
		}
	}
	if err := r.opts.Store.FinishWheel(r.goal.ID, r.wheel, v.Snapshot, v); err != nil {
		return "", err
	}
	if err := r.event("", "harness", "gate_verdict", fmt.Sprintf("pass=%t %s", v.Pass, v.Reason), ""); err != nil {
		return "", err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.current = v.Snapshot
	r.verdicts = append(r.verdicts, h)
	return jsonText(h), r.saveLocked()
}
