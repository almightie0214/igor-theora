package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// MergeRange distinguishes published Tasks from reviews completed without a merge.
func MergeRange(ctx context.Context, s *store.Store, task graph.Task) (agent.DiffRange, bool, error) {
	runs, err := s.Runs(ctx, ref(task), nil)
	if err != nil {
		return agent.DiffRange{}, false, err
	}
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		if run.Stage != "merge" || run.Status != "succeeded" {
			continue
		}
		var value mergeResult
		if err := json.Unmarshal([]byte(run.Result), &value); err != nil {
			return agent.DiffRange{}, false, err
		}
		if len(value.ExpectedOld) != 40 || len(value.New) != 40 || value.New != task.MergedCommit {
			return agent.DiffRange{}, false, fmt.Errorf("Task %s merge %d lacks its main range", task.ID, run.ID)
		}
		return agent.DiffRange{From: value.ExpectedOld, To: value.New}, true, nil
	}
	return agent.DiffRange{}, false, nil
}

func (e *Engine) revertStart(ctx context.Context, target string) (string, string, error) {
	goal, id, _ := strings.Cut(target, "/")
	task, err := e.deps.Store.Task(ctx, graph.TaskRef{GoalID: goal, ID: id})
	if err != nil {
		return "", "", err
	}
	span, found, err := MergeRange(ctx, e.deps.Store, task)
	if err != nil {
		return "", "", err
	}
	if !found {
		return "", "", fmt.Errorf("Task %s has no successful merge range", target)
	}
	head, err := e.deps.Git.RevertCommit(ctx, span.From, span.To, "Revert "+target)
	return span.To, head, err
}
