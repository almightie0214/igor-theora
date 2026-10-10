package release

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type Runner struct {
	Store                              *store.Store
	Git                                Git
	Hosting                            Hosting
	Clock                              Clock
	Logger                             *slog.Logger
	Host                               Host
	ProjectPath, Branch, ReleaseBranch string
	State                              *State
	Wake                               func()
}

type State struct {
	finishedGoals             map[string]bool
	pending, changed, startup bool
	align                     bool
	retried                   int64
}

type Target struct {
	Task  graph.Task
	Head  string
	Align bool
}

func (rn *Runner) Path() string {
	return filepath.Join(rn.ProjectPath, ".theora", "worktrees", "release")
}

func (rn *Runner) Reset(ctx context.Context) error {
	runs, err := rn.Store.RunningReleaseRuns(ctx)
	if err != nil {
		return err
	}
	for _, run := range runs {
		// A process may have died with its nested gate still open. Use the
		// recorded path: the configured project root may have a new spelling.
		children, err := rn.Store.Runs(ctx, graph.TaskRef{GoalID: run.GoalID, ID: run.TaskID}, nil)
		if err != nil {
			return err
		}
		for _, child := range children {
			if child.Stage == "gate" && child.Status == "running" && child.Worktree == run.Worktree {
				if err := rn.Store.FinishRun(ctx, child.ID, "interrupted", graph.Interrupted, child.Result, child.Usage, rn.Clock.Now()); err != nil {
					return err
				}
			}
		}
		if err := rn.Store.FinishRun(ctx, run.ID, "interrupted", graph.Interrupted, run.Result, run.Usage, rn.Clock.Now()); err != nil {
			return err
		}
	}
	rn.State.startup = true
	return rn.Host.RemoveTree(ctx, rn.Path())
}

// Observe every tick, including paused admission, rather than comparing only
// ticks that can start work. Pending triggers survive backoff and an active run.
func (rn *Runner) observeReleaseGoals(ctx context.Context) (bool, bool, error) {
	goals, err := rn.Store.Goals(ctx)
	if err != nil {
		return false, false, err
	}
	finished := make(map[string]bool)
	all, grew := len(goals) > 0, false
	for _, goal := range goals {
		tasks, err := rn.Store.Tasks(ctx, goal.ID)
		if err != nil {
			return false, false, err
		}
		status := graph.GoalStatus(tasks)
		if status != "done" && status != "closed" {
			all = false
			continue
		}
		finished[goal.ID] = true
		if rn.State.finishedGoals != nil && !rn.State.finishedGoals[goal.ID] {
			grew = true
		}
	}
	rn.State.finishedGoals = finished
	startup := rn.State.startup
	rn.State.startup = false
	if all && (grew || startup) {
		rn.State.pending = true
	}
	if all && startup {
		rn.State.align = true
	}
	rn.State.changed = rn.State.changed || grew
	if !all {
		rn.State.pending, rn.State.changed, rn.State.align = false, false, false
	}
	return all, grew, nil
}

func (rn *Runner) Next(ctx context.Context, busy bool) (Target, bool, error) {
	if rn.Hosting == nil || rn.ReleaseBranch == "" {
		return Target{}, false, nil
	}
	all, _, err := rn.observeReleaseGoals(ctx)
	if err != nil {
		return Target{}, false, err
	}
	if !all || busy || !rn.Host.CanStart() {
		return Target{}, false, nil
	}
	last, err := rn.Store.LatestReleaseRun(ctx)
	if err != nil && !errors.Is(err, store.ErrRunNotFound) {
		return Target{}, false, err
	}
	retry := (last.Failure == graph.ProviderUnavailable || last.Failure == graph.ProviderRejected) && last.ID != rn.State.retried
	if !rn.State.pending && !retry {
		return Target{}, false, nil
	}
	return rn.next(ctx, last, rn.State.changed)
}

func (rn *Runner) next(ctx context.Context, last store.Run, grew bool) (Target, bool, error) {
	task, err := rn.Store.LatestMergedTask(ctx)
	if errors.Is(err, store.ErrTaskNotFound) {
		rn.State.pending, rn.State.changed = false, false
		rn.State.retried = last.ID
		rn.Logger.Info("release skipped: no merged Task", "stage", "release")
		return Target{}, false, nil
	}
	if err != nil {
		return Target{}, false, err
	}
	head, err := rn.Git.Head(ctx)
	if err != nil {
		return Target{}, false, err
	}
	var prior Result
	_ = json.Unmarshal([]byte(last.Result), &prior)
	rn.State.pending, rn.State.changed = false, false
	if !grew && prior.Head == head && prior.FixLimit {
		return Target{}, false, nil
	}
	rn.State.retried = last.ID
	align := rn.State.align
	rn.State.align = false
	return Target{Task: task, Head: head, Align: align}, true, nil
}
