package engine

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

const watchDelay = 30 * time.Minute
const watchDuration = 10 * time.Minute

func watchRef() graph.TaskRef { return graph.TaskRef{GoalID: store.WatchGoal, ID: store.WatchTask} }

func (e *Engine) watchCallback(a *attemptState, outputDir string) func(context.Context, string, string) (string, error) {
	number := 0
	return func(ctx context.Context, trigger, trace string) (string, error) {
		s := e.settings()
		if s.Roles.Babysitter.Provider == "" {
			return "", nil
		}
		if e.afterWatchCheck != nil {
			e.afterWatchCheck()
		}
		number++
		w, err := e.openWatch(ctx, a, trigger)
		if err != nil || w == nil {
			return "", err
		}
		spec := e.agentSpecWith(ctx, w, "babysitter", s)
		spec.Provider = e.deps.Provider
		spec.Packet = watchPacket(a, trigger, trace, number)
		spec.CacheKey = fmt.Sprintf("%s/%s/a%d/babysitter", a.task.GoalID, a.task.ID, a.task.Attempt)
		spec.OutputDir = outputDir
		spec.Limits.MaxRunDuration = watchDuration
		result, err := agent.Run(ctx, spec)
		w.result = result.Watch
		w.usage = store.Usage{Input: result.Usage.Input, Output: result.Usage.Output, CachedInput: result.Usage.CachedInput}
		if err == nil && result.Watch == nil {
			err = &agent.RunError{Failure: string(graph.NoSubmit)}
		}
		if ctx.Err() != nil {
			err = &agent.RunError{Failure: string(graph.Interrupted), Cause: ctx.Err()}
		}
		writeCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		e.watchFailure(w, err)
		if closeErr := e.closeStage(writeCtx, w, err, ""); closeErr != nil {
			return "", closeErr
		}
		if err != nil {
			return "", err
		}
		if result.Watch.Action == "nudge" {
			return result.Watch.Text, nil
		}
		return "", nil
	}
}

// Watch admission uses its own mutex, not the scheduler mutex.
func (e *Engine) openWatch(ctx context.Context, a *attemptState, trigger string) (*attemptState, error) {
	e.watchMu.Lock()
	defer e.watchMu.Unlock()
	if e.deps.Clock.Now().Before(e.watchBackoffUntil) {
		return nil, e.writeNote(ctx, a.runID, map[string]any{"watch": map[string]string{"trigger": trigger, "skipped": e.watchBackoffReason}})
	}
	runs, err := e.deps.Store.Runs(ctx, watchRef(), nil)
	if err != nil {
		return nil, err
	}
	round := 1
	for _, run := range runs {
		if run.Stage == "watch" {
			round++
		}
	}
	task, err := e.deps.Store.Task(ctx, watchRef())
	if err != nil {
		return nil, err
	}
	w := &attemptState{task: task, stage: "watch", round: round, worktree: a.worktree, base: a.base}
	w.runID, err = e.deps.Store.StartRun(ctx, store.Run{GoalID: store.WatchGoal, TaskID: store.WatchTask, Stage: "watch", Round: round, Worktree: a.worktree, BaseCommit: a.base, StartedAt: e.deps.Clock.Now()})
	if err != nil {
		return nil, err
	}
	err = e.writeNote(ctx, w.runID, map[string]any{"watch_of": map[string]any{"run": a.runID, "task": a.task.GoalID + "/" + a.task.ID, "trigger": trigger}})
	if err != nil {
		writeCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		return nil, errors.Join(err, e.closeStage(writeCtx, w, err, ""))
	}
	return w, nil
}

func (e *Engine) watchFailure(w *attemptState, err error) {
	if err == nil {
		return
	}
	kind := failure(err)
	if kind != graph.ProviderUnavailable && kind != graph.ProviderRejected {
		return
	}
	e.watchMu.Lock()
	defer e.watchMu.Unlock()
	e.watchBackoffUntil = e.deps.Clock.Now().Add(watchDelay)
	e.watchBackoffReason = string(kind)
	e.deps.Logger.Warn("watch provider failed; direction checks paused", "task", store.WatchGoal+"/"+store.WatchTask, "run", w.runID, "stage", "watch", "provider", e.settings().Roles.Babysitter.Provider, "failure", kind, "until", e.watchBackoffUntil)
}

func watchPacket(a *attemptState, trigger, trace string, number int) string {
	return fmt.Sprintf("# Goal\n\nTitle: %s\n\n%s\n\n# Task\n\nID: %s\nTitle: %s\n\n%s\n\nTouches: %q\nAllowed: %q\nAttempt: %d\nRound: %d\n\n# Trigger\n\n%s\nCheck %d of at most 2 per run.\n\n# Trace\n\n%s\n\n# Finish\n\nCall nudge for a grounded deviation from the Task; otherwise call ok.\n", a.packet.GoalTitle, a.packet.GoalSpec, a.task.ID, a.task.Title, a.task.Spec, a.task.Touches, a.task.Allowed, a.task.Attempt, a.round, trigger, number, trace)
}

func (e *Engine) resetWatch(ctx context.Context) error {
	runs, err := e.deps.Store.Runs(ctx, watchRef(), nil)
	if err != nil {
		return err
	}
	for _, run := range runs {
		if run.Stage == "watch" && run.Status == "running" {
			err = e.deps.Store.FinishRun(ctx, run.ID, "interrupted", graph.Interrupted, run.Result, run.Usage, e.deps.Clock.Now())
			if err != nil && !errors.Is(err, store.ErrRunAlreadyFinished) {
				return err
			}
		}
	}
	return nil
}
