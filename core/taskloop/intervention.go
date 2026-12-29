package taskloop

import (
	"fmt"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/session"
)

type intervention struct {
	PreviousCheckRound int      `json:"previous_check_round,omitempty"`
	Signals            []string `json:"signals,omitempty"`
	Count              int      `json:"repeat_count"`
	Stage              string   `json:"intervention_stage,omitempty"`
}

// The base is deliberately process-local. Resume, base changes, preparation
// errors and interrupted commands always get fresh checks.
func (h roundVerdict) previousFailure(history []roundVerdict) *roundVerdict {
	for i, w := range slices.Backward(history) {
		if w.base != h.base || w.tree != h.tree || w.Pass || w.PreviousCheckRound != 0 || w.ReviewReason != "" {
			continue
		}
		if h.CheckConflict != "" && !w.Reviewed && gate.OnlyCheckFailures(w.Failed) {
			continue
		}
		if !slices.ContainsFunc(w.Failed, func(c gate.CheckResult) bool {
			return c.Stage == "prepare" || c.Stopped != ""
		}) {
			return &history[i]
		}
	}
	return nil
}

func (h *roundVerdict) reuseFailure(prev *roundVerdict) gate.Verdict {
	h.PreviousCheckRound = prev.Round
	h.Reason = lang.Say("%d회차와 같은 작업본이어서 검사와 리뷰를 다시 실행하지 않았습니다. 당시 미달 사유는 %s입니다.", prev.Round, prev.Reason)
	h.Changes, h.Flags, h.Reviewed = prev.Changes, prev.Flags, prev.Reviewed
	h.Failed, h.Findings = prev.Failed, prev.Findings
	h.FailureKeys = slices.Clone(prev.FailureKeys)
	return gate.Verdict{Snapshot: h.Snapshot, Reason: h.Reason, Checks: h.Failed, Flags: h.Flags, Review: h.reviewResult()}
}

const changeRestrictions = "Task 원문·제약·제외 범위에 명시된 파일과 기존 테스트 기대값의 변경 금지는 일반 테스트 갱신 지침과 조율자 결정보다 항상 우선한다."

const checkConflict = "기존 필수 검사와 변경 금지 조건을 함께 지킬 수 있는지 확인한다. 양립할 수 없으면 검사를 빼거나 금지된 변경과 복원을 반복하지 말고 충돌하는 조건, 검사 위치와 재현 근거를 기록해 보고한다."

const conflictReview = "prepare가 통과하고 구현·보존 동작과 각 auto 기준의 회귀 테스트 통과를 확인했으며 checks 실패가 전부 명시적 변경 금지와 새 요구의 직접 충돌일 때만 조율자가 propose_done의 check_conflict로 최종 리뷰를 요청한다. 변경 금지가 명시되지 않은 일반 검사 실패에는 사용하지 않는다."

func checkExpectation(c gate.CheckResult) string {
	switch c.Stage {
	case "checks":
		return lang.Say("Task 원문·제약·제외 범위에 명시된 파일과 기존 테스트 기대값의 변경 금지는 일반 테스트 갱신 지침과 조율자 결정보다 항상 우선한다.") + " " + lang.Say("기존 필수 검사와 변경 금지 조건을 함께 지킬 수 있는지 확인한다. 양립할 수 없으면 검사를 빼거나 금지된 변경과 복원을 반복하지 말고 충돌하는 조건, 검사 위치와 재현 근거를 기록해 보고한다.") + " " + lang.Say("보존할 동작이 깨졌다면 구현을 고친다. 변경이 허용된 기대값 중 명시적으로 바뀐 요구와 충돌하는 부분만 갱신한다.") + " " + lang.Say("prepare가 통과하고 구현·보존 동작과 각 auto 기준의 회귀 테스트 통과를 확인했으며 checks 실패가 전부 명시적 변경 금지와 새 요구의 직접 충돌일 때만 조율자가 propose_done의 check_conflict로 최종 리뷰를 요청한다. 변경 금지가 명시되지 않은 일반 검사 실패에는 사용하지 않는다.")
	default:
		return lang.Say("준비 명령의 실패 원인과 실행 환경을 확인한다.")
	}
}

// Return the earlier attempt that triggered feedback, even across other failures.
func (h *roundVerdict) compare(history []roundVerdict, repeats int) roundVerdict {
	slices.Sort(h.FailureKeys)
	h.FailureKeys = slices.Compact(h.FailureKeys)
	if h.Pass || len(history) == 0 {
		return roundVerdict{}
	}
	last := len(history) - 1
	match := history[last]
	if len(h.FailureKeys) > 0 {
		for _, w := range slices.Backward(history) {
			if !w.Pass && slices.Equal(h.FailureKeys, w.FailureKeys) {
				match = w
				h.Signals = append(h.Signals, "same_failure")
				break
			}
		}
	}
	// The session validates reraises against the supplied final review.
	// A replay retains the original links but makes no new review claims.
	if h.PreviousCheckRound == 0 && slices.ContainsFunc(h.Findings, func(f session.Finding) bool {
		return f.FailureKey == "" && f.Reraises != 0
	}) {
		match = previousReview(history)
		h.Signals = append(h.Signals, lang.Say("최종 리뷰에서 같은 지적이 반복됨"))
	}
	if h.tree == history[last].tree {
		h.Signals = append(h.Signals, "no_diff")
	}
	for _, w := range slices.Backward(history[:last]) {
		if w.tree == h.tree {
			if match.tree != h.tree {
				match = w
			}
			h.Signals = append(h.Signals, "returned_to_tree")
			break
		}
	}
	if len(h.Signals) > 0 {
		stages := [...]string{"feedback", "new_session", "split", "stop"}
		h.Count = min(repeats, len(stages)-1) + 1
		h.Stage = stages[h.Count-1]
	}
	return match
}

type attempt struct {
	Round       int               `json:"round"`
	Snapshot    string            `json:"snapshot"`
	FailureKeys []string          `json:"failure_keys"`
	Findings    []session.Finding `json:"findings,omitempty"`
	Pieces      []string          `json:"pieces"`
}

func (r *run) attemptsLocked(history []roundVerdict) []attempt {
	pieces := make(map[int][]string)
	for _, p := range r.pieces {
		for _, n := range p.Rounds {
			pieces[n] = append(pieces[n], p.ID)
		}
	}
	attempts := make([]attempt, 0, len(history))
	latest := history[len(history)-1]
	for _, w := range history {
		a := attempt{Round: w.Round, Snapshot: w.Snapshot, FailureKeys: w.FailureKeys, Pieces: pieces[w.Round]}
		if w.Round != latest.Round && w.Round != latest.PreviousCheckRound && w.PreviousCheckRound == 0 {
			a.Findings = w.reviewResult().Findings
		}
		attempts = append(attempts, a)
	}
	return attempts
}

func (r *run) interveneLocked(h, match roundVerdict) (toolResult, *gate.Decision) {
	summary := struct {
		roundVerdict
		Attempts    []attempt `json:"attempts,omitempty"`
		Instruction string    `json:"instruction,omitempty"`
	}{roundVerdict: h}
	var end session.Reason
	var reason string
	switch h.Stage {
	case "feedback":
		summary.Attempts = r.attemptsLocked([]roundVerdict{match, h})
		reason = lang.Say("후보와 실패 근거, 담당 조각 번호를 함께 돌려주어 이전 시도를 다시 검토하게 함")
	case "piece_fix":
		summary.Instruction = lang.Say("계속된 지적은 담당 조각에 fix로 돌려보내라.")
		reason = lang.Say("담당 조각이 처리 보고를 냈지만 같은 지적이 이어져 해당 조각에서 수정을 계속함")
	case "new_session":
		end = "round_handoff"
		reason = lang.Say("피드백 강화 뒤에도 무진전이 이어져 Task와 핸드오프로 새 세션을 엶")
	case "split":
		summary.Attempts = r.attemptsLocked(r.verdicts)
		summary.Instruction = lang.Say("독립된 원인별로 조각을 나눠라. 같은 원인의 지적은 맡았던 조각에서 다른 접근으로 고쳐라.")
		reason = lang.Say("새 세션에서도 무진전이 이어져 다른 분할을 지시함")
	case "stop":
		end = "round_no_progress"
		reason = lang.Say("분할 뒤에도 무진전이 이어져 Task를 멈춤")
		r.noProgressDetail = reason
	}
	if h.PreviousCheckRound != 0 && end == "" {
		summary.Instruction = strings.TrimSpace(summary.Instruction + " " + lang.Say("이전 판정의 지적을 확인하고 변경 금지 조건을 지켜라. 변경 없이 재실행할 새 근거가 있으면 retry_reason에 적어라."))
	}
	choice := h.Stage
	if h.Count == 0 && r.repeats > 0 {
		choice, reason = "reset", lang.Say("연속 무진전이 끝나 개입 단계를 초기화함")
	}
	if h.Pass {
		end = "passed"
	}
	result := toolResult{text: jsonText(summary), end: end}
	if h.ConflictAccepted {
		return result, r.conflictPassDecision(h, reason)
	}
	if choice == "" {
		return result, nil
	}
	situation := fmt.Sprintf("signals=[%s], repeat_count=%d", strings.Join(h.Signals, ", "), h.Count)
	return result, new(r.newDecision("intervention", "harness", situation, choice, reason))
}

func (r *run) conflictPassDecision(h roundVerdict, reset string) *gate.Decision {
	var failed []string
	for _, c := range h.Failed {
		failed = append(failed, fmt.Sprintf("%s (exit %d, %s)", c.Command, c.Exit, strings.Join(c.Keys, ", ")))
	}
	approval := lang.Say("최종 리뷰에서 변경 금지 충돌 확인 후 통과")
	reason := lang.Say("%s · 실패한 checks: %s", h.CheckConflict, strings.Join(failed, " · "))
	if reset != "" {
		return new(r.newDecision("intervention", "harness", approval, "reset", reset+" · "+reason))
	}
	return new(r.newDecision("decision", "harness", lang.Say("기존 검사와 Task 요구의 충돌"), approval, reason))
}

// Route the session replacement to the piece only when this verdict reaches
// its two-attempt threshold. The round still records every no-progress signal.
func (r *run) pieceRetryDueLocked(h roundVerdict) bool {
	review := h.pieceReview(r.verdicts)
	review.Findings = h.Findings
	for _, p := range r.pieces {
		if p.Report == nil {
			continue
		}
		history := p.Report.Reviews
		if prior := review.repeatedParent(history); prior >= 0 && len(history[prior].Dispositions) > 0 {
			return true
		}
	}
	return false
}
