package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type attemptEnd struct {
	MaxFixRounds   int  `json:"max_fix_rounds"`
	OrdinaryRounds int  `json:"ordinary_rounds"`
	Consuming      bool `json:"consuming"`
}

func attemptEndResult(data []byte, end *attemptEnd) ([]byte, error) {
	if end == nil {
		return data, nil
	}
	var result map[string]json.RawMessage
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, err
	}
	if result == nil {
		result = map[string]json.RawMessage{}
	}
	result["attempt_end"], _ = json.Marshal(end)
	return json.Marshal(result)
}

func (e *Engine) attemptAdviceRecorded(ctx context.Context, run store.Run) (bool, error) {
	_, err := e.deps.Store.LatestAttemptAdvice(ctx, graph.TaskRef{GoalID: run.GoalID, ID: run.TaskID}, run.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (e *Engine) attemptAdviceRound(ctx context.Context, run store.Run, before, after []store.Run) (bool, error) {
	recorded, err := e.attemptAdviceRecorded(ctx, run)
	if err != nil {
		return false, err
	}
	var result struct {
		End json.RawMessage `json:"attempt_end"`
	}
	if err := json.Unmarshal(normalizeResult(run.Result), &result); err != nil {
		return false, err
	}
	if len(result.End) == 0 {
		if recorded {
			return false, nil
		}
		ended, err := e.pastBlockedRound(ctx, run, after)
		if ended || err != nil {
			return false, err
		}
	}
	var end attemptEnd
	if len(result.End) != 0 {
		if err := json.Unmarshal(result.End, &end); err != nil {
			return false, err
		}
	}
	ordinary, _ := roundCounts(taskAttemptRuns(append([]store.Run(nil), before...)), run.Round)
	if end.MaxFixRounds < 1 || end.OrdinaryRounds != ordinary || end.Consuming != (ordinary >= end.MaxFixRounds) {
		return false, fmt.Errorf("run %d missing or invalid terminal round decision", run.ID)
	}
	return !end.Consuming, nil
}

// A blocked lifecycle already records exhaustion without consulting today's round limit.
func (e *Engine) pastBlockedRound(ctx context.Context, run store.Run, after []store.Run) (bool, error) {
	for _, next := range after {
		if store.AttemptExecutionRoot(next) {
			return false, nil
		}
	}
	task, err := e.deps.Store.Task(ctx, graph.TaskRef{GoalID: run.GoalID, ID: run.TaskID})
	if err != nil {
		return false, err
	}
	return task.Status == graph.Blocked && task.Attempt == run.Attempt && task.BlockedReason == string(run.Failure), nil
}
