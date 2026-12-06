package goalloop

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

func (h *wheelVerdict) compare(history []wheelVerdict) {
	slices.Sort(h.FailureKeys)
	h.FailureKeys = slices.Compact(h.FailureKeys)
	if h.Pass || len(history) == 0 {
		return
	}
	last := len(history) - 1
	prev := history[last]
	if len(h.FailureKeys) > 0 && slices.Equal(h.FailureKeys, prev.FailureKeys) {
		h.Signals = append(h.Signals, "same_failure")
	}
	if h.tree == prev.tree {
		h.Signals = append(h.Signals, "no_diff")
	}
	if slices.ContainsFunc(history[:last], func(w wheelVerdict) bool { return w.tree == h.tree }) {
		h.Signals = append(h.Signals, "returned_to_tree")
	}
	if len(h.Signals) > 0 {
		h.Count = prev.Count + 1
		h.Stage = [...]string{"feedback", "new_session", "split", "stop"}[h.Count-1]
	}
}

type attempt struct {
	Wheel       int               `json:"wheel"`
	Snapshot    string            `json:"snapshot"`
	FailureKeys []string          `json:"failure_keys"`
	Review      gate.ReviewResult `json:"review"`
	Pieces      []*piece          `json:"pieces"`
}

func (r *run) attemptsLocked(history []wheelVerdict) []attempt {
	pieces := make(map[int][]*piece)
	for _, p := range r.pieces {
		pieces[p.Wheel] = append(pieces[p.Wheel], p)
	}
	attempts := make([]attempt, 0, len(history))
	for _, w := range history {
		attempts = append(attempts, attempt{w.Wheel, w.Snapshot, w.FailureKeys, w.Review, pieces[w.Wheel]})
	}
	return attempts
}

func (r *run) interveneLocked(h wheelVerdict) (toolResult, *gate.Decision) {
	summary := struct {
		wheelVerdict
		Attempts    []attempt `json:"attempts,omitempty"`
		Instruction string    `json:"instruction,omitempty"`
	}{wheelVerdict: h}
	var end session.Reason
	var reason string
	switch h.Stage {
	case "feedback":
		summary.Attempts = r.attemptsLocked(r.verdicts[len(r.verdicts)-2:])
		reason = "후보와 실패 근거, 조각 결과를 함께 돌려주어 이전 시도를 다시 검토하게 함"
	case "new_session":
		end = "wheel_handoff"
		reason = "피드백 강화 뒤에도 무진전이 이어져 Goal과 핸드오프로 새 세션을 엶"
	case "split":
		summary.Attempts = r.attemptsLocked(r.verdicts)
		summary.Instruction = "앞 바퀴들과 다르게 조각을 나눠라."
		reason = "새 세션에서도 무진전이 이어져 다른 분할을 지시함"
	case "stop":
		end = "wheel_no_progress"
		reason = "분할 뒤에도 무진전이 이어져 Goal을 멈춤"
	}
	choice := h.Stage
	if h.Count == 0 && len(r.verdicts) > 1 && r.verdicts[len(r.verdicts)-2].Count > 0 {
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
	return result, new(r.newDecision("harness", situation, choice, reason))
}
