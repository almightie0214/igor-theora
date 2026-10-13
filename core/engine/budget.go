package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func currentAttemptRuns(runs []store.Run, attempt int) []store.Run {
	out := make([]store.Run, 0, len(runs))
	for _, run := range runs {
		if run.Attempt == attempt && run.Stage != "maestro" {
			out = append(out, run)
		}
	}
	return out
}

type budgetNote struct {
	Grant  *struct{ By, Reason string }     `json:"budget_grant"`
	Action *struct{ Action, Reason string } `json:"operator_action"`
}

func budgetLimit(run store.Run) bool {
	var value struct {
		Budget string `json:"budget"`
	}
	return run.Stage == "implement" && run.Failure == graph.BudgetExhausted && json.Unmarshal([]byte(run.Result), &value) == nil && value.Budget == "limit"
}

// Retry reuses attempt numbers. Only runs created after its note belong to the
// new execution; the note may be attached to a Maestro row.
func (e *Engine) runsAfterRetry(ctx context.Context, task graph.Task) ([]store.Run, error) {
	runs, err := e.deps.Store.Runs(ctx, ref(task), nil)
	if err != nil {
		return nil, err
	}
	start := 0
	for i, run := range runs {
		events, err := e.deps.Store.Events(ctx, run.ID)
		if err != nil {
			return nil, err
		}
		for _, event := range events {
			var note budgetNote
			if event.Kind == "note" && json.Unmarshal([]byte(event.Payload), &note) == nil && note.Action != nil && note.Action.Action == "retry" {
				start = i + 1
			}
		}
	}
	return runs[start:], nil
}

func (e *Engine) implementBudget(ctx context.Context, a *attemptState) error {
	if implementRole(a.task.GoalID) != "implementer" {
		return nil
	}
	runs, err := e.runsAfterRetry(ctx, a.task)
	if err != nil {
		return err
	}
	a.budgetGrants = 0
	for _, run := range currentAttemptRuns(runs, a.task.Attempt) {
		if run.Stage != "implement" || run.Round != a.round || run.ID == a.runID {
			continue
		}
		events, err := e.deps.Store.Events(ctx, run.ID)
		if err != nil {
			return err
		}
		for _, event := range events {
			var note budgetNote
			if event.Kind == "note" && json.Unmarshal([]byte(event.Payload), &note) == nil && note.Grant != nil {
				a.budgetGrants++
			}
		}
	}
	// The existing continuation table decides which completed requests carry
	// usage. Empty first-input and reset fallback entries retain that contract.
	if a.continuedFrom == 0 {
		return nil
	}
	a.spentTokens, a.spentDuration, a.budgetTarget = 0, 0, codex.TargetAccount{}
	return e.carryEarlierBudget(ctx, a, currentAttemptRuns(runs, a.task.Attempt))
}

func (e *Engine) budgetReason(ctx context.Context, a *attemptState) (string, error) {
	events, err := e.deps.Store.Events(ctx, a.runID)
	if err != nil {
		return "", err
	}
	run := store.Run{ID: a.runID, StartedAt: e.deps.Clock.Now()}
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), nil)
	if err != nil {
		return "", err
	}
	if recorded := runByID(runs, a.runID); recorded != nil {
		run = *recorded
	}
	target := a.budgetTarget
	tokens, duration, err := implementSpent(run, events, a.continuedFrom != 0 || a.outputOnly, &target)
	if err != nil {
		return "", err
	}
	l := e.settings().Limits
	return fmt.Sprintf("tokens=%d/%d duration=%s/%s", a.spentTokens+tokens, (1+a.budgetGrants)*l.MaxTotalTokens, a.spentDuration+duration, time.Duration(1+a.budgetGrants)*l.MaxRunDuration), nil
}

func (e *Engine) restartReady(ctx context.Context, a *attemptState, last store.Run, found, chain bool) error {
	// Publication is judged before requiring a worktree; it may already be removed.
	if a.entry != "merge" || len(a.validated) == 0 {
		if err := e.checkRestartTree(ctx, a); err != nil {
			return err
		}
	}
	if a.entry == "implement" && (found || chain || budgetLimit(last)) {
		return e.implementBudget(ctx, a)
	}
	return nil
}

func applyBudgetOperator(a *attemptState, sourceID int64) {
	applyOperator(a, sourceID)
	reason := ""
	if a.packet.Operator != nil {
		reason = a.packet.Operator.Answer
	}
	a.feedback = "# Operator\n\nOperator: budget granted — " + reason + "\nworktree는 그대로다. 계속하라."
	if a.fromReview && len(a.findings) > 0 {
		a.feedback += "\n" + agent.BuildRoundMessage(a.round, "", a.findings)
	}
}
