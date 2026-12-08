package taskloop

import (
	"fmt"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/session"
)

type intervention struct {
	Signals []string `json:"signals,omitempty"`
	Count   int      `json:"repeat_count"`
	Stage   string   `json:"intervention_stage,omitempty"`
}

const noProgressDetail = "분할 뒤에도 무진전이 이어져 Task를 멈춤"

func (h *roundVerdict) compare(history []roundVerdict, repeats int) {
	slices.Sort(h.NewFailures)
	h.NewFailures = slices.Compact(h.NewFailures)
	if h.Pass || h.Review.AcceptanceWrong != nil || len(history) == 0 {
		return
	}
	last := len(history) - 1
	prev := history[last]
	if len(h.NewFailures) > 0 && slices.Equal(h.NewFailures, prev.NewFailures) {
		h.Signals = append(h.Signals, "same_failure")
	}
	if h.tree == prev.tree {
		h.Signals = append(h.Signals, "no_diff")
	}
	if slices.ContainsFunc(history[:last], func(w roundVerdict) bool { return w.tree == h.tree }) {
		h.Signals = append(h.Signals, "returned_to_tree")
	}
	if len(h.Signals) > 0 {
		h.Count = repeats + 1
		h.Stage = [...]string{"feedback", "new_session", "split", "stop"}[h.Count-1]
	}
}

type attempt struct {
	Round       int               `json:"round"`
	Snapshot    string            `json:"snapshot"`
	NewFailures []string          `json:"new_failures"`
	Review      gate.ReviewResult `json:"review"`
	Pieces      []*piece          `json:"pieces"`
}

func (r *run) attemptsLocked(history []roundVerdict) []attempt {
	pieces := make(map[int][]*piece)
	for _, p := range r.pieces {
		pieces[p.Round] = append(pieces[p.Round], p)
	}
	attempts := make([]attempt, 0, len(history))
	for _, w := range history {
		attempts = append(attempts, attempt{w.Round, w.Snapshot, w.NewFailures, w.Review, pieces[w.Round]})
	}
	return attempts
}

func (r *run) interveneLocked(h roundVerdict) (toolResult, *gate.Decision) {
	if issue := h.Review.AcceptanceWrong; issue != nil {
		return r.stopAcceptance(*issue), nil
	}
	summary := struct {
		roundVerdict
		Attempts    []attempt `json:"attempts,omitempty"`
		Instruction string    `json:"instruction,omitempty"`
	}{roundVerdict: h}
	var end session.Reason
	var reason string
	switch h.Stage {
	case "feedback":
		summary.Attempts = r.attemptsLocked(r.verdicts[len(r.verdicts)-2:])
		reason = "후보와 실패 근거, 조각 결과를 함께 돌려주어 이전 시도를 다시 검토하게 함"
	case "piece_fix":
		summary.Instruction = "계속된 지적은 담당 조각에 fix로 돌려보내라."
		reason = "직전 gate 지적을 맡은 조각이 처리 보고를 냈지만 같은 지적이 이어져 담당 조각에서 수정을 계속함"
	case "new_session":
		end = "round_handoff"
		reason = "피드백 강화 뒤에도 무진전이 이어져 Task와 핸드오프로 새 세션을 엶"
	case "split":
		summary.Attempts = r.attemptsLocked(r.verdicts)
		summary.Instruction = "독립된 원인별로 조각을 나눠라. 같은 원인의 지적은 맡았던 조각에서 다른 접근으로 고쳐라."
		reason = "새 세션에서도 무진전이 이어져 다른 분할을 지시함"
	case "stop":
		end = "round_no_progress"
		reason = noProgressDetail
	}
	choice := h.Stage
	if h.Count == 0 && r.repeats > 0 {
		choice, reason = "reset", "연속 무진전이 끝나 개입 단계를 초기화함"
	}
	if h.Pass {
		end = "passed"
	}
	result := toolResult{text: jsonText(summary), end: end}
	if choice == "" {
		return result, nil
	}
	situation := fmt.Sprintf("signals=[%s], repeat_count=%d", strings.Join(h.Signals, ", "), h.Count)
	return result, new(r.newDecision("intervention", "harness", situation, choice, reason))
}

// Route the session replacement to the piece only when this verdict reaches
// its two-attempt threshold. The round still records every no-progress signal.
func (r *run) pieceRetryDueLocked(h roundVerdict) bool {
	review := pieceReview{GateRound: h.Round, reviewEvidence: reviewEvidence{Findings: h.Findings}}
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
