package taskloop

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

var orchestratorContract = lang.Load("orchestrator.md")

type roundVerdict struct {
	ConflictAccepted bool `json:"conflict_accepted"`
	intervention
	base, tree    string
	FailureKeys   []string           `json:"failure_keys,omitempty"`
	Findings      []session.Finding  `json:"findings,omitempty"`
	Round         int                `json:"round"`
	Snapshot      string             `json:"snapshot"`
	Proposal      string             `json:"proposal"`
	CheckConflict string             `json:"check_conflict,omitempty"`
	Pass          bool               `json:"pass"`
	Reason        string             `json:"reason"`
	Failed        []gate.CheckResult `json:"failed_checks,omitempty"`
	Reviewed      bool               `json:"reviewed"`
	ReviewReason  string             `json:"review_reason,omitempty"`
	Flags         []gate.Flag        `json:"flags"`
	Changes       changeSummary      `json:"changes"`
}

// passTimes is the stored row for the next pass to compare against.
type passTimes struct {
	Times gate.CheckTimes `json:"current_check_times"`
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
	if err := r.event("", "harness", "round_start", r.current, ""); err != nil {
		return err
	}
	return r.saveLocked()
}
func (r *run) decide(kind, actor, situation, choice, reason string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.decideLocked(kind, actor, situation, choice, reason)
}

func (r *run) decideLocked(kind, actor, situation, choice, reason string) error {
	d := r.newDecision(kind, actor, situation, choice, reason)
	if err := r.opts.Store.Decision(r.task.ID, store.Decision(d)); err != nil {
		return err
	}
	r.decisions = append(r.decisions, d)
	r.notifyDecision(d)
	return r.saveLocked()
}

func (r *run) newDecision(kind, actor, situation, choice, reason string) gate.Decision {
	return gate.Decision{Kind: kind, Actor: actor, Situation: situation, Choice: choice, Reason: reason, Round: r.round, RecordedAt: time.Now().UTC().Format(time.RFC3339Nano)}
}

func (r *run) notifyDecision(d gate.Decision) {
	fmt.Fprintf(r.opts.Progress, "%s: %s (%s)\n", store.StateText(d.Actor), store.ChoiceText(d.Kind, d.Choice), d.Reason)
}

func (r *run) originBrief() (string, error) {
	origin, err := r.opts.Store.Origin(r.task.ID)
	if err != nil || origin == nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString(lang.Say("\n\n# 사람 원문(참고, 완료 기준은 명세가 정본)"))
	for _, word := range origin.Words {
		fmt.Fprintf(&b, "\n\n[%d · %s]\n%s", word.Seq, word.RecordedAt, word.Body)
	}
	return b.String(), nil
}

func (r *run) coordinate() (string, error) {
	brief, err := r.originBrief()
	if err != nil {
		return "", err
	}
	s := session.Session{Role: "orchestrator", Provider: r.opts.roles.Orchestrator, Contract: orchestratorContract.Text() + "\n" + changeRestrictions(), TaskBrief: r.task.brief(), Tools: session.Tools{Harness: r.tools()}}
	checkpoint := r.coordinator
	inbox := make(chan []session.Message, 2)
	if r.notice != "" {
		inbox <- []session.Message{{From: "harness", Text: r.notice}}
	}
	if r.previous != nil && r.previous.SpecNotice != "" {
		inbox <- []session.Message{{From: "harness", Instruction: true, Text: r.previous.SpecNotice}}
	}
	close(inbox)
	s.Inbox = inbox
	var replacedRound int
	for {
		r.mu.Lock()
		s.Brief = brief + lang.Say("\n\n# Handoff\n") + r.handoffTextLocked()
		r.mu.Unlock()
		res, err := r.session(r.ctx, "", s, nil, checkpoint)
		checkpoint = store.Checkpoint{}
		s.Inbox = nil
		if err != nil {
			return "", err
		}
		switch res.Reason {
		case "passed", "review_ready", "review_stale", "landing_failed":
			return string(res.Reason), nil
		case "round_no_progress":
			return "no_progress", nil
		case "round_handoff":
			continue
		case session.NoProgress:
			// A proposal can advance the round without ending the session.
			if replacedRound == r.round {
				r.noProgressDetail = lang.Say("%d회차에서 조율자 세션을 한 번 교체한 뒤에도 propose_done 판정 없이 무진전이 반복되어 Task를 멈춤", r.round)
				if err := r.decide("decision", "harness", store.StateText(string(res.Reason)), lang.Say("조율자 무진전으로 종료"), r.noProgressDetail); err != nil {
					return "", err
				}
				return "no_progress", nil
			}
			replacedRound = r.round
			fallthrough
		case session.ContextFull:
			if err := r.decide("decision", "harness", store.StateText(string(res.Reason)), lang.Say("조율자 세션 교체"), lang.Say("진행 중인 조각을 유지하고 Task와 핸드오프로 다시 시작함")); err != nil {
				return "", err
			}
		default:
			return "", lang.Errorf("orchestrator stopped: %s", res.Reason)
		}
	}
}

type proposal struct {
	reason, retry, conflict string
}

func (r *run) propose(ctx context.Context, p proposal) toolResult {
	r.mu.Lock()
	active := r.activeLocked()
	r.mu.Unlock()
	if active {
		return reject(lang.Say("pieces are still running or waiting for answers"))
	}
	return r.proposalLoop(ctx, p, false)
}

func (r *run) judge(ctx context.Context, p proposal) toolResult {
	result := r.evaluate(ctx, p)
	if result.err == nil && (result.end == "" || result.end == "round_handoff") {
		result.err = r.nextRound()
	}
	return result
}

func (r *run) evaluate(ctx context.Context, p proposal) toolResult {
	candidate, err := r.store.Snapshot(ctx)
	if err != nil {
		return output("", err)
	}
	trees, err := r.store.TreeIDs(ctx, candidate)
	if err != nil {
		return output("", err)
	}
	h := roundVerdict{Round: r.round, Snapshot: candidate, base: r.base, tree: trees[0], Proposal: p.reason, CheckConflict: p.conflict}
	ownDefinition := false
	if r.resolvedGate != nil {
		// A resumed run restores only the resolution. The parent may still contain conflict markers.
		data, err := r.git.run(ctx, r.exportDir(), nil, "cat-file", "blob", r.parent+":"+gate.Filename)
		if err != nil {
			return output("", err)
		}
		base, err := gate.ParseDefinition(gate.Filename, data)
		ownDefinition = err != nil || jsonText(base) != jsonText(r.resolvedGate)
	}
	r.mu.Lock()
	previous := h.previousFailure(r.verdicts)
	r.mu.Unlock()
	if previous != nil {
		if p.retry == "" {
			v := h.reuseFailure(previous)
			v.OwnDefinition = ownDefinition
			return r.recordVerdict(h, v)
		}
		if err := r.decide("decision", "orchestrator", lang.Say("%d회차와 같은 작업본", previous.Round), lang.Say("검사 재실행"), p.retry); err != nil {
			return output("", err)
		}
	}
	v, err := r.runGate(ctx, candidate, p.conflict)
	if err != nil {
		return output("", err)
	}
	// The gate can restart on a different snapshot if the workspace changed.
	if v.Snapshot != candidate {
		trees, err := r.store.TreeIDs(ctx, v.Snapshot)
		if err != nil {
			return output("", err)
		}
		h.Snapshot, h.tree = v.Snapshot, trees[0]
	}
	diff, err := r.store.Diff(ctx, r.base, v.Snapshot, 0)
	if err != nil {
		return output("", err)
	}
	v.OwnDefinition = ownDefinition
	h.ConflictAccepted = v.ConflictAccepted
	h.Pass, h.Reason = v.Pass, v.Reason
	h.Reviewed, h.ReviewReason, h.Flags = v.Review.Findings != nil, v.Review.Reason, v.Flags
	h.Changes = summarize(diff.Changes)
	h.addFindings(v)
	return r.recordVerdict(h, v)
}

// The combined list stores review findings first, followed by check failures.
func (h roundVerdict) reviewResult() gate.ReviewResult {
	result := gate.ReviewResult{Reason: h.ReviewReason}
	if h.Reviewed {
		result.Findings = []session.Finding{}
		for _, f := range h.Findings {
			if f.FailureKey == "" {
				result.Findings = append(result.Findings, f)
			}
		}
	}
	return result
}

// Only a completed final review defines a new namespace for finding numbers.
func previousReview(history []roundVerdict) roundVerdict {
	for _, w := range slices.Backward(history) {
		if w.PreviousCheckRound == 0 && w.Reviewed {
			return w
		}
	}
	return roundVerdict{}
}

func (r *run) runGate(ctx context.Context, candidate, conflict string) (gate.Verdict, error) {
	r.mu.Lock()
	decisions := slices.Clone(r.decisions)
	previous := previousReview(r.verdicts)
	evidence := r.gateEvidenceLocked(previous.Round)
	r.mu.Unlock()
	in := gate.Input{
		TaskBrief: r.task.brief(), CheckConflict: conflict,
		Base: r.base, Candidate: candidate, Definition: r.definition,
		Decisions: decisions, PreviousFindings: previous.reviewResult().Findings, PieceReports: jsonText(evidence),
	}
	if conflict != "" {
		origin, err := r.originBrief()
		if err != nil {
			return gate.Verdict{}, err
		}
		in.TaskBrief += origin
	}
	data, err := r.opts.Store.LatestCheckTimes(filepath.Base(r.project))
	if err != nil {
		return gate.Verdict{}, err
	}
	if data != nil {
		var times passTimes
		if err := json.Unmarshal(data, &times); err != nil {
			return gate.Verdict{}, err
		}
		in.PreviousTimes = &times.Times
	}
	return gate.Run(ctx, in, r.gateDeps(lang.Say("후보 판정"), atChecks))
}

// Retain batches from the preceding gate and final review and the latest local
// findings per implementation piece.
func (r *run) gateEvidenceLocked(reviewRound int) map[string][]pieceReview {
	evidence := map[string][]pieceReview{}
	for _, p := range r.pieces {
		if p.Report == nil {
			continue
		}
		var local bool
		for _, rev := range slices.Backward(p.Report.Reviews) {
			if len(rev.Findings) == 0 {
				continue
			}
			if rev.GateRound == 0 && !local {
				local = true
			} else if rev.GateRound == 0 || (rev.GateRound != r.round-1 && rev.GateRound != reviewRound) {
				continue
			}
			if rev.GateRound != 0 && rev.GateRound == reviewRound {
				// Only review findings already appear in previous_findings.
				rev.Findings = slices.DeleteFunc(slices.Clone(rev.Findings), func(f session.Finding) bool { return f.FailureKey == "" })
				if len(rev.Findings) == 0 {
					rev.Findings = nil
				}
			}
			evidence[p.ID] = append(evidence[p.ID], rev)
		}
		slices.Reverse(evidence[p.ID])
	}
	return evidence
}

func (r *run) recordVerdict(h roundVerdict, v gate.Verdict) toolResult {
	r.mu.Lock()
	defer r.mu.Unlock()
	match := h.compare(r.verdicts, r.repeats)
	if h.Stage == "new_session" && r.pieceRetryDueLocked(h) {
		h.Stage = "piece_fix"
	}
	r.verdicts = append(r.verdicts, h)
	result, decision := r.interveneLocked(h, match)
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
		record.Project, record.CheckTimes = filepath.Base(r.project), passTimes{v.Times}
	}
	if err := r.opts.Store.FinishRound(r.task.ID, r.round, record); err != nil {
		return output("", err)
	}
	if decision != nil {
		r.notifyDecision(*decision)
	}
	if err := r.event("", "harness", "gate_verdict", lang.Say("pass=%t %s", v.Pass, v.Reason), ""); err != nil {
		return output("", err)
	}
	r.current = v.Snapshot
	return result
}

func (h *roundVerdict) addFindings(v gate.Verdict) {
	h.Findings = slices.Clone(v.Review.Findings)
	// Review numbers need not be contiguous. Keep them stable for reraises.
	reserved := make(map[int]bool, len(h.Findings))
	for _, f := range h.Findings {
		reserved[f.Number] = true
	}
	number := 0
	nextNumber := func() int {
		number++
		for reserved[number] {
			number++
		}
		return number
	}
	seen := map[string]bool{}
	for _, c := range v.Checks {
		if len(c.Keys) == 0 {
			continue
		}
		h.Failed = append(h.Failed, c)
		if v.Pass {
			continue
		}
		for _, key := range c.Keys {
			if seen[key] {
				continue
			}
			seen[key] = true
			h.FailureKeys = append(h.FailureKeys, key)
			h.Findings = append(h.Findings, session.Finding{
				Number: nextNumber(), FailureKey: key, Location: c.Command,
				Observation: lang.Say("%s (%s, exit %d)\n%s", key, c.Stage, c.Exit, c.Tail),
				Expected:    checkExpectation(c),
			})
		}
	}
}
