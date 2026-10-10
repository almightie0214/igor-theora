package release

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type taskAddition struct {
	Task   graph.Task  `json:"task"`
	Result Result      `json:"result"`
	Usage  store.Usage `json:"usage"`
}

// Complete recorded additions before admission, including a closed result whose
// Task insertion did not finish. Every operation remains idempotent on reset.
func (rn *Runner) completeTasks(ctx context.Context) error {
	runs, err := rn.Store.RunningReleaseRuns(ctx)
	if err != nil {
		return err
	}
	for _, run := range runs {
		if err := rn.completeTask(ctx, run); err != nil {
			return err
		}
	}
	goals, err := rn.Store.Goals(ctx)
	if err != nil {
		return err
	}
	for _, goal := range goals {
		if err := rn.completeGoalTasks(ctx, goal.ID); err != nil {
			return err
		}
	}
	return nil
}

func (rn *Runner) completeGoalTasks(ctx context.Context, goal string) error {
	before := int64(1<<63 - 1)
	for {
		run, err := rn.Store.PriorLandRun(ctx, before, goal)
		if errors.Is(err, store.ErrRunNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		before = run.ID
		if err := rn.completeTask(ctx, run); err != nil {
			return err
		}
	}
}

func (rn *Runner) completeTask(ctx context.Context, run store.Run) error {
	addedTask := ""
	if run.Status != "running" {
		if run.Result == "" {
			return nil
		}
		var value Result
		if err := json.Unmarshal([]byte(run.Result), &value); err != nil {
			return err
		}
		if value.AddedTask == "" {
			return nil
		}
		_, err := rn.Store.Task(ctx, graph.TaskRef{GoalID: run.GoalID, ID: value.AddedTask})
		if err == nil {
			return nil
		}
		if !errors.Is(err, store.ErrTaskNotFound) {
			return err
		}
		addedTask = value.AddedTask
	}
	addition, err := rn.taskAddition(ctx, run)
	if err != nil {
		return err
	}
	if addition == nil {
		if addedTask != "" {
			return fmt.Errorf("land run %d has no recorded Task addition", run.ID)
		}
		return nil
	}
	if addedTask != "" && addition.Task.ID != addedTask {
		return fmt.Errorf("land run %d has mismatched Task addition", run.ID)
	}
	return rn.publishTask(ctx, run, addition)
}

func (rn *Runner) publishTask(ctx context.Context, run store.Run, addition *taskAddition) error {
	if run.Status == "running" {
		data, err := json.Marshal(addition.Result)
		if err != nil {
			return err
		}
		if err := rn.Store.FinishRun(ctx, run.ID, "interrupted", graph.Interrupted, string(data), addition.Usage, rn.Clock.Now()); err != nil {
			return err
		}
	}
	_, err := rn.Store.Task(ctx, graph.TaskRef{GoalID: run.GoalID, ID: addition.Task.ID})
	if err == nil {
		return nil
	}
	if !errors.Is(err, store.ErrTaskNotFound) {
		return err
	}
	return rn.Store.AddTask(ctx, run.GoalID, addition.Task)
}

func (rn *Runner) taskAddition(ctx context.Context, run store.Run) (*taskAddition, error) {
	events, err := rn.Store.Events(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	for _, event := range events {
		if event.Kind != "note" {
			continue
		}
		var note struct {
			Addition *taskAddition `json:"land_addition"`
		}
		if err := json.Unmarshal([]byte(event.Payload), &note); err != nil {
			return nil, err
		}
		if note.Addition == nil {
			continue
		}
		a := note.Addition
		if a.Task.GoalID != run.GoalID || a.Result.Goal != run.GoalID || a.Task.ID == "" || a.Result.AddedTask != a.Task.ID || (a.Result.Needs != "fix" && a.Result.Needs != "sync") {
			return nil, fmt.Errorf("land run %d has invalid Task addition", run.ID)
		}
		return a, nil
	}
	return nil, nil
}
