package engine

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) answeredImplement(ctx context.Context, task graph.Task) (*attemptState, error) {
	runs, err := e.runsAfterRetry(ctx, task)
	if err != nil {
		return nil, err
	}
	runs = currentAttemptRuns(runs, task.Attempt)
	if len(runs) == 0 {
		return nil, nil
	}
	last := runs[len(runs)-1]
	source, err := e.grantedImplementSource(ctx, runs, last, false)
	if err != nil {
		return nil, err
	}
	if source == nil {
		return nil, nil
	}
	continued, err := e.restartAttempt(ctx, task)
	if err != nil {
		e.deps.Logger.Warn("answer entry reset", "task", task.GoalID+"/"+task.ID, "attempt", task.Attempt, "reason", err.Error())
		return nil, nil
	}
	return continued, nil
}

func (e *Engine) unansweredImplement(ctx context.Context, runs []store.Run) (*store.Run, error) {
	if len(runs) == 0 || runs[len(runs)-1].Stage != "implement" {
		return nil, nil
	}
	last := runs[len(runs)-1]
	events, err := e.deps.Store.Events(ctx, last.ID)
	if err != nil {
		return nil, err
	}
	main, err := hasMainRequest(events)
	if err != nil || main {
		return nil, err
	}
	return e.grantedImplementSource(ctx, runs, last, true)
}

// A compaction delta uses the same event kind but is not a main request (§4.7).
func hasMainRequest(events []store.Event) (bool, error) {
	requests, err := RunRequests(events)
	if err != nil {
		return false, err
	}
	index := 0
	for _, event := range events {
		if event.Kind != agent.ModelRequest {
			continue
		}
		if index >= len(requests) {
			return false, fmt.Errorf("request assembly length mismatch")
		}
		if !agent.CheckpointRequest(requests[index]) && !requests[index].Refresh {
			return true, nil
		}
		index++
	}
	return false, nil
}

func (e *Engine) grantedImplementSource(ctx context.Context, runs []store.Run, start store.Run, pending bool) (*store.Run, error) {
	seen := map[int64]bool{}
	current := start
	for {
		if budgetLimit(current) {
			ok, err := e.hasOperatorAnswer(ctx, current.ID)
			if err != nil {
				return nil, err
			}
			if ok {
				return &current, nil
			}
		}
		if pending {
			events, err := e.deps.Store.Events(ctx, current.ID)
			if err != nil {
				return nil, err
			}
			main, err := hasMainRequest(events)
			if err != nil || main {
				return nil, err
			}
		}
		id, err := e.answerLink(ctx, runs, current)
		if err != nil {
			return nil, err
		}
		if id == 0 || seen[id] {
			return nil, nil
		}
		seen[id] = true
		next := runByID(runs, id)
		if next == nil || next.Round != start.Round {
			return nil, nil
		}
		current = *next
	}
}

// Before the continuation note, adjacency supplies only the same-round source.
func (e *Engine) answerLink(ctx context.Context, runs []store.Run, current store.Run) (int64, error) {
	if id := continuedID(current); id != 0 {
		return id, nil
	}
	if current.Stage != "implement" || !sameAsInterrupted(current) {
		return 0, nil
	}
	events, err := e.deps.Store.Events(ctx, current.ID)
	if err != nil {
		return 0, err
	}
	main, err := hasMainRequest(events)
	if err != nil || main {
		return 0, err
	}
	for i := 1; i < len(runs); i++ {
		if runs[i].ID != current.ID {
			continue
		}
		j := i - 1
		for j > 0 && integrationGate(runs[j]) {
			j--
		}
		prev := runs[j]
		if prev.Round == current.Round && (budgetLimit(prev) || prev.Stage == "implement" && sameAsInterrupted(prev)) {
			return prev.ID, nil
		}
		break
	}
	return 0, nil
}

func continuedID(run store.Run) int64 {
	var value struct {
		ContinuedFrom int64 `json:"continued_from"`
	}
	if run.Result != "" && json.Unmarshal([]byte(run.Result), &value) == nil && value.ContinuedFrom != 0 {
		return value.ContinuedFrom
	}
	return 0
}

func runByID(runs []store.Run, id int64) *store.Run {
	for i := range runs {
		if runs[i].ID == id {
			return &runs[i]
		}
	}
	return nil
}

func (e *Engine) hasOperatorAnswer(ctx context.Context, runID int64) (bool, error) {
	events, err := e.deps.Store.Events(ctx, runID)
	if err != nil {
		return false, err
	}
	for _, event := range events {
		if event.Kind != "note" {
			continue
		}
		var note struct {
			Grant *struct{ Reason string } `json:"budget_grant"`
		}
		if json.Unmarshal([]byte(event.Payload), &note) == nil && note.Grant != nil {
			return true, nil
		}
	}
	return false, nil
}
