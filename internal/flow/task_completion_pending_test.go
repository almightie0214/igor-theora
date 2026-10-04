package flow

import (
	"errors"
	"testing"
)

func TestTaskCompletionSameStartResumeRemainsExactAndIdempotent(t *testing.T) {
	r, q := settlementFixture(t)
	result := successResult(q)
	result.Class, result.Outcome, result.Outputs = "parked", "", nil
	result.Checkpoint, result.RemainingWork = []byte("checkpoint"), "remaining work"
	if _, err := r.Settle(t.Context(), result); err != nil {
		t.Fatal(err)
	}
	command := ResumeParkedCommand{Project: q.Project, CommandID: "same-start-resume", ExpectedRun: q.RunID}
	first, err := r.ResumeParked(t.Context(), command)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := r.ResumeParked(t.Context(), command)
	if err != nil || replay != first {
		t.Fatal(replay, err)
	}
	next, err := r.Claim(t.Context(), ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "same-start-next"})
	if err != nil || next.Request == nil {
		t.Fatal(next, err)
	}
	if next.Request.WorkflowRun != q.WorkflowRun || next.Request.WorkUnit != q.WorkUnit || next.Request.ContinuationRun != q.RunID || next.Request.FreshRecovery != nil {
		t.Fatal("same Start continuation changed", next)
	}
}

func TestTaskCompletionSameStartResumeCannotBypassUnknownOrBudget(t *testing.T) {
	for _, class := range []string{"effect_unknown", "budget_exhausted"} {
		t.Run(class, func(t *testing.T) {
			r, q := settlementFixture(t)
			result := successResult(q)
			result.Class, result.Outcome, result.Outputs = class, "", nil
			result.Checkpoint, result.RemainingWork, result.BudgetEvidence = []byte("checkpoint"), "remaining", "spent"
			if class == "effect_unknown" {
				result.EffectState = "unknown"
			}
			if _, err := r.Settle(t.Context(), result); err != nil {
				t.Fatal(err)
			}
			before := developmentCounts(t, r)
			_, err := r.ResumeParked(t.Context(), ResumeParkedCommand{Project: q.Project, CommandID: "unproven", ExpectedRun: q.RunID})
			if !errors.Is(err, ErrResumeDenied) {
				t.Fatal("unproven resume accepted", err)
			}
			after := developmentCounts(t, r)
			if string(canonicalJSON(before)) != string(canonicalJSON(after)) {
				t.Fatal("rejected resume changed work")
			}
		})
	}
}
