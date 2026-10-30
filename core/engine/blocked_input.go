package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) blockedInputTarget(ctx context.Context, task graph.Task, runs []store.Run) (*maestroCandidate, error) {
	if task.Status != graph.Blocked || strings.HasPrefix(task.BlockedReason, "closed: ") || strings.HasPrefix(task.BlockedReason, "needs_input: ") {
		return nil, nil
	}
	choice, err := e.attemptChoiceTarget(ctx, task)
	if err != nil || choice {
		return nil, err
	}
	blocking := MaestroBlockingRun(runs)
	input, err := e.deps.Store.BlockedTaskInput(ctx, ref(task), blocking.ID)
	if err != nil {
		return nil, err
	}
	if input == nil {
		return e.automaticMaestroTarget(ctx, task, runs)
	}
	c := &maestroCandidate{task: task, runs: runs, blockedRun: blocking, input: input, round: 1, waitingAt: input.At,
		message: store.Event{Seq: input.SourceEvent}}
	for _, run := range runs {
		if run.Stage != "maestro" {
			continue
		}
		c.round++
		events, err := e.deps.Store.Events(ctx, run.ID)
		if err != nil {
			return nil, err
		}
		if blockedTriggerInput(events) != input.ID {
			continue
		}
		if run.Status == "running" {
			return nil, nil
		}
		if maestroFailureCounted(run) {
			c.counted++
		}
	}
	if c.counted >= 3 {
		return nil, e.maestroLimit(ctx, blocking, input.SourceEvent)
	}
	return c, nil
}

func maestroFailureCounted(run store.Run) bool {
	return run.Failure != "" && run.Failure != graph.ProviderUnavailable && run.Failure != graph.ProviderRejected && run.Failure != graph.Interrupted
}

func blockedTriggerInput(events []store.Event) int64 {
	for _, event := range events {
		var note struct {
			Trigger struct {
				ID int64 `json:"input_id"`
			} `json:"maestro_trigger"`
		}
		if event.Kind == "note" && json.Unmarshal([]byte(event.Payload), &note) == nil && note.Trigger.ID != 0 {
			return note.Trigger.ID
		}
	}
	return 0
}

func (a maestroActions) blockedAction(action, reason string, data []byte) error {
	return a.apply(func() error {
		if err := a.checkAttemptChoice(); err != nil {
			return err
		}
		return a.engine.deps.Store.ApplyBlockedInput(a.ctx, a.runID, a.inputID, action, reason, data)
	})
}

func (a maestroActions) checkAttemptChoice() error {
	task, err := a.engine.deps.Store.Task(a.ctx, a.task)
	if err != nil {
		return err
	}
	choice, err := a.engine.attemptChoiceTarget(a.ctx, task)
	if err != nil {
		return err
	}
	if choice {
		return fmt.Errorf("failed attempt is owned by its failure choice")
	}
	return nil
}

func blockedInputPacket(input store.BlockedInput) string {
	return fmt.Sprintf("\n# Blocked Task input %d\n\nBlocking run: %d\nCurrent blockage: %s\nHuman reply:\n%s\n\nReassess this blockage using existing actions. This input is not a budget grant or permission to change the requested outcome. Update the registered Goal before retrying when its specification must change. Do not answer an implementation question or change execution selection. The reply remains queued for the next implementation.\n", input.ID, input.BlockingRun, input.Reason, input.Body)
}

func (e *Engine) blockedInputResult(ctx context.Context, run store.Run) (*agent.MaestroResult, error) {
	if run.Result == "" || run.Result == "{}" {
		return nil, nil
	}
	events, err := e.deps.Store.Events(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	if blockedTriggerInput(events) == 0 {
		return nil, nil
	}
	var result agent.MaestroResult
	if err := json.Unmarshal([]byte(run.Result), &result); err != nil {
		return nil, err
	}
	if result.Action == "" {
		return nil, nil
	}
	return &result, nil
}

func (e *Engine) finishBlockedInput(ctx context.Context, a *attemptState, inputID int64, cause error) error {
	if result, ok := a.result.(*agent.MaestroResult); cause == nil && ok && result != nil && (result.Action == "reply" || result.Action == "escalate") {
		text := result.Reason
		if result.Action == "reply" {
			text = result.Text
		}
		cause = e.deps.Store.ApplyBlockedInput(ctx, a.runID, inputID, result.Action, text, nil)
	}
	run, err := e.deps.Store.LastRun(ctx, ref(a.task), "maestro")
	if err != nil {
		return errors.Join(cause, err)
	}
	if run.ID != a.runID {
		return errors.Join(cause, fmt.Errorf("blocked input run changed"))
	}
	result, err := e.blockedInputResult(ctx, run)
	if err != nil {
		return errors.Join(cause, err)
	}
	if result != nil {
		a.result = result
		return nil
	}
	return cause
}
