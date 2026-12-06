package taskloop

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/snapshot"
	"github.com/almightie0214/igor-theora/core/store"
)

//go:embed orchestrator.md
var orchestratorContract string

type roundVerdict struct {
	intervention
	tree        string
	FailureKeys []string           `json:"failure_keys,omitempty"`
	Round       int                `json:"round"`
	Snapshot    string             `json:"snapshot"`
	Proposal    string             `json:"proposal"`
	Pass        bool               `json:"pass"`
	Reason      string             `json:"reason"`
	Failed      []gate.CheckResult `json:"failed_checks,omitempty"`
	Review      gate.ReviewResult  `json:"review"`
	Flags       []gate.Flag        `json:"flags"`
	Changes     []snapshot.Change  `json:"changes"`
}

func (r *run) factsLocked() any {
	var latest intervention
	if n := len(r.verdicts); n > 0 {
		latest = r.verdicts[n-1].intervention
	}
	if r.repeats == 0 {
		latest.Stage = ""
	}
	return map[string]any{"verdicts": r.verdicts, "pieces": r.pieces, "decisions": r.decisions,
		"intervention_stage": latest.Stage, "repeat_count": r.repeats}
}
func (r *run) handoffTextLocked() string {
	return jsonText(map[string]any{"round": r.round, "facts": r.factsLocked(), "interpretation": r.interpretation})
}

func (r *run) saveLocked() error {
	if r.round == 0 {
		return nil
	}
	return r.opts.Store.Handoff(r.task.ID, r.round, r.factsLocked(), r.interpretation)
}
func (r *run) nextRound() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	next := r.round + 1
	if err := r.opts.Store.StartRound(r.task.ID, next); err != nil {
		return err
	}
	r.round = next
	fmt.Fprintf(r.opts.Progress, "round %d\n", r.round)
	if err := r.event("", "harness", "round_start", r.current, ""); err != nil {
		return err
	}
	return r.saveLocked()
}
func (r *run) decide(kind, actor, situation, choice, reason string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.decisionLocked(kind, actor, situation, choice, reason); err != nil {
		return err
	}
	return r.saveLocked()
}
func (r *run) decisionLocked(kind, actor, situation, choice, reason string) error {
	d := r.newDecision(kind, actor, situation, choice, reason)
	if err := r.opts.Store.Decision(r.task.ID, store.Decision(d)); err != nil {
		return err
	}
	r.decisions = append(r.decisions, d)
	r.notifyDecision(d)
	return nil
}

func (r *run) newDecision(kind, actor, situation, choice, reason string) gate.Decision {
	return gate.Decision{Kind: kind, Actor: actor, Situation: situation, Choice: choice, Reason: reason, Round: r.round, RecordedAt: time.Now().UTC().Format(time.RFC3339Nano)}
}

func (r *run) notifyDecision(d gate.Decision) {
	fmt.Fprintf(r.opts.Progress, "%s: %s (%s)\n", d.Actor, d.Choice, d.Reason)
}

func (r *run) coordinate() (string, error) {
	brief := r.task.brief()
	origin, err := r.opts.Store.Origin(r.task.ID)
	if err != nil {
		return "", err
	}
	if origin != nil {
		var b strings.Builder
		b.WriteString("\n\n# 사람 원문(참고, 완료 기준은 명세가 정본)")
		for _, word := range origin.Words {
			fmt.Fprintf(&b, "\n\n[%d · %s]\n%s", word.Seq, word.RecordedAt, word.Body)
		}
		brief += b.String()
	}
	s := session.Session{Role: "orchestrator", Provider: r.opts.Orchestrator, Contract: orchestratorContract, Tools: session.Tools{Harness: r.tools()}}
	checkpoint := r.coordinator
	if r.notice != "" {
		inbox := make(chan session.Message, 1)
		inbox <- session.Message{From: "harness", Text: r.notice}
		s.Inbox = inbox
	}
	for {
		r.mu.Lock()
		s.Brief = brief + "\n\n# Handoff\n" + r.handoffTextLocked()
		r.mu.Unlock()
		res, err := r.session(r.ctx, "", s, nil, checkpoint)
		checkpoint = store.Checkpoint{}
		s.Inbox = nil
		if err != nil {
			return "", err
		}
		switch res.Reason {
		case "passed", "landing_failed":
			return string(res.Reason), nil
		case "round_no_progress":
			return "no_progress", nil
		case "round_handoff":
			continue
		case session.NoProgress, session.ContextFull:
			if err := r.decide("decision", "harness", string(res.Reason), "조율자 세션 교체", "진행 중인 조각을 유지하고 Task와 핸드오프로 다시 시작함"); err != nil {
				return "", err
			}
		default:
			return "", fmt.Errorf("orchestrator stopped: %s", res.Reason)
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
	if r.task.needsAcceptance() && acceptance == nil {
		return reject("acceptance tests have not been pinned")
	}
	return r.proposalLoop(ctx, reason, false)
}

func (r *run) judge(ctx context.Context, reason string) toolResult {
	acceptance := r.acceptance
	candidate, err := r.store.Snapshot(ctx)
	if err != nil {
		return output("", err)
	}
	r.mu.Lock()
	decisions := slices.Clone(r.decisions)
	r.mu.Unlock()
	in := gate.Input{Outcome: r.task.Outcome, Criteria: r.task.Criteria, OutOfScope: r.task.OutOfScope, Constraints: r.task.Constraints, Base: r.base,
		Candidate: candidate, Definition: r.definition, Decisions: decisions, Acceptance: acceptance}
	data, err := r.opts.Store.LatestPairMetrics(filepath.Base(r.project))
	if err != nil {
		return output("", err)
	}
	if data != nil {
		var previous gate.PairMetrics
		if err := json.Unmarshal(data, &previous); err != nil {
			return output("", err)
		}
		in.PreviousTimes = &previous.Times
	}
	v, err := gate.Run(ctx, in, r.gateDeps())
	if err != nil {
		return output("", err)
	}
	result := r.recordVerdict(ctx, reason, v)
	if result.err == nil && (result.end == "" || result.end == "round_handoff") {
		result.err = r.nextRound()
	}
	return result
}

func (r *run) recordVerdict(ctx context.Context, reason string, v gate.Verdict) toolResult {
	diff, err := r.store.Diff(ctx, r.base, v.Snapshot, 0)
	if err != nil {
		return output("", err)
	}
	tree, err := r.store.TreeID(ctx, v.Snapshot)
	if err != nil {
		return output("", err)
	}
	h := roundVerdict{Round: r.round, Snapshot: v.Snapshot, tree: tree, Proposal: reason, Pass: v.Pass, Reason: v.Reason, Review: v.Review, Flags: v.Flags, Changes: diff.Changes}
	for _, c := range v.Checks {
		if len(c.Keys) > 0 {
			h.Failed = append(h.Failed, c)
			h.FailureKeys = append(h.FailureKeys, c.Keys...)
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	h.compare(r.verdicts, r.repeats)
	r.verdicts = append(r.verdicts, h)
	result, decision := r.interveneLocked(h)
	r.repeats = h.Count
	record := store.RoundResult{Snapshot: v.Snapshot, Stage: h.Stage, Verdict: struct {
		gate.Verdict
		intervention
	}{v, h.intervention}}
	if decision != nil {
		r.decisions = append(r.decisions, *decision)
		record.Decision = new(store.Decision(*decision))
	}
	record.Facts, record.Interpretation = r.factsLocked(), r.interpretation
	if v.Pass {
		record.Project, record.PairMetrics = filepath.Base(r.project), v.Pairs
	}
	if err := r.opts.Store.FinishRound(r.task.ID, r.round, record); err != nil {
		return output("", err)
	}
	if decision != nil {
		r.notifyDecision(*decision)
	}
	if err := r.event("", "harness", "gate_verdict", fmt.Sprintf("pass=%t %s", v.Pass, v.Reason), ""); err != nil {
		return output("", err)
	}
	r.current = v.Snapshot
	return result
}
