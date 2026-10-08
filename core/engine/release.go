package engine

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) releasePath() string {
	return filepath.Join(e.deps.ProjectPath, ".theora", "worktrees", "release")
}

func (e *Engine) resetRelease(ctx context.Context) error {
	runs, err := e.deps.Store.RunningReleaseRuns(ctx)
	if err != nil {
		return err
	}
	for _, run := range runs {
		// A process may have died with its nested gate still open. Use the
		// recorded path: the configured project root may have a new spelling.
		children, err := e.deps.Store.Runs(ctx, graph.TaskRef{GoalID: run.GoalID, ID: run.TaskID}, nil)
		if err != nil {
			return err
		}
		for _, child := range children {
			if child.Stage == "gate" && child.Status == "running" && child.Worktree == run.Worktree {
				if err := e.deps.Store.FinishRun(ctx, child.ID, "interrupted", graph.Interrupted, child.Result, child.Usage, e.deps.Clock.Now()); err != nil {
					return err
				}
			}
		}
		if err := e.deps.Store.FinishRun(ctx, run.ID, "interrupted", graph.Interrupted, run.Result, run.Usage, e.deps.Clock.Now()); err != nil {
			return err
		}
	}
	e.releaseStartup = true
	return e.removeTaskTree(ctx, e.releasePath(), "")
}

// Observe every tick, including paused admission, rather than comparing only
// ticks that can start work. Pending triggers survive backoff and an active run.
func (e *Engine) observeReleaseGoals(ctx context.Context) (bool, bool, error) {
	goals, err := e.deps.Store.Goals(ctx)
	if err != nil {
		return false, false, err
	}
	finished := make(map[string]bool)
	all, grew := len(goals) > 0, false
	for _, goal := range goals {
		tasks, err := e.deps.Store.Tasks(ctx, goal.ID)
		if err != nil {
			return false, false, err
		}
		status := graph.GoalStatus(tasks)
		if status != "done" && status != "closed" {
			all = false
			continue
		}
		finished[goal.ID] = true
		if e.finishedGoals != nil && !e.finishedGoals[goal.ID] {
			grew = true
		}
	}
	e.finishedGoals = finished
	startup := e.releaseStartup
	e.releaseStartup = false
	if all && (grew || startup) {
		e.releasePending = true
	}
	e.releaseChanged = e.releaseChanged || grew
	if !all {
		e.releasePending, e.releaseChanged = false, false
	}
	return all, grew, nil
}

func (e *Engine) checkRelease(ctx context.Context) error {
	if e.deps.Hosting == nil || e.deps.ReleaseBranch == "" {
		return nil
	}
	all, _, err := e.observeReleaseGoals(ctx)
	if err != nil {
		return err
	}
	if !all || e.release != nil || !e.canStart() {
		return nil
	}
	last, err := e.deps.Store.LatestReleaseRun(ctx)
	if err != nil && !errors.Is(err, store.ErrRunNotFound) {
		return err
	}
	retry := (last.Failure == graph.ProviderUnavailable || last.Failure == graph.ProviderRejected) && last.ID != e.releaseRetried
	if !e.releasePending && !retry {
		return nil
	}
	return e.startRelease(ctx, last, e.releaseChanged)
}

func (e *Engine) startRelease(ctx context.Context, last store.Run, grew bool) error {
	task, err := e.deps.Store.LatestMergedTask(ctx)
	if errors.Is(err, store.ErrTaskNotFound) {
		e.releasePending, e.releaseChanged = false, false
		e.releaseRetried = last.ID
		e.deps.Logger.Info("release skipped: no merged Task", "stage", "release")
		return nil
	}
	if err != nil {
		return err
	}
	head, err := e.deps.Git.Head(ctx)
	if err != nil {
		return err
	}
	var prior releaseResult
	_ = json.Unmarshal([]byte(last.Result), &prior)
	e.releasePending, e.releaseChanged = false, false
	if !grew && prior.Head == head && prior.FixLimit {
		return nil
	}
	e.releaseRetried = last.ID
	workCtx, cancel := context.WithCancel(ctx)
	j := &maestroJob{cancel: cancel, done: make(chan error, 1)}
	e.release = j
	go func() {
		defer cancel()
		j.done <- e.runRelease(workCtx, task, head, j)
		e.Wake()
	}()
	return nil
}

func (e *Engine) collectRelease() error {
	if e.release == nil {
		return nil
	}
	select {
	case err := <-e.release.done:
		e.release = nil
		return err
	default:
		return nil
	}
}
