package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

var errMergeLockBusy = errors.New("merge lock busy")

// Selection is already durable before this tick signals a worker; do not use switching, because process replacement leaves running Tasks for startup.
func (e *Engine) stopTasks(ctx context.Context) error {
	e.stopDeferred = nil
	tasks, err := e.deps.Store.RunningTasks(ctx)
	if err != nil {
		return err
	}
	for _, task := range tasks {
		j := e.active[taskKey{task.GoalID, task.ID}]
		if j == nil || j.userStop || j.restartStop {
			continue
		}
		state, err := e.deps.Store.TaskExecution(ctx, ref(j.task))
		if err != nil {
			return err
		}
		missing, err := e.prerequisitesMissing(ctx, j.task)
		if err != nil {
			return err
		}
		restart := missing || task.ClaimRestart
		if !state.Selected || restart {
			e.stageMu.Lock()
			j.mu.Lock()
			j.userStop, j.restartStop = !state.Selected, restart
			j.mu.Unlock()
			e.stageMu.Unlock()
			j.cancel()
		}
	}
	return e.stopIdleTasks(ctx, tasks)
}

// A joined worker can be waiting for admission; a durable deselection must not leave that Task running indefinitely.
func (e *Engine) stopIdleTasks(ctx context.Context, tasks []graph.Task) error {
	for _, task := range tasks {
		if e.active[taskKey{task.GoalID, task.ID}] != nil {
			continue
		}
		state, err := e.deps.Store.TaskExecution(ctx, ref(task))
		if err != nil {
			return err
		}
		missing, err := e.prerequisitesMissing(ctx, task)
		if err != nil {
			return err
		}
		restart := missing || task.ClaimRestart
		if state.Selected && !restart {
			continue
		}
		out := outcome{event: graph.Event{Kind: graph.AttemptFailed, Failure: graph.Interrupted}}
		if err := e.stoppedResult(ctx, &job{task: task, userStop: !state.Selected, restartStop: restart}, &out); err != nil {
			if errors.Is(err, errMergeLockBusy) {
				if e.stopDeferred == nil {
					e.stopDeferred = map[taskKey]bool{}
				}
				e.stopDeferred[taskKey{task.GoalID, task.ID}] = true
				continue
			}
			return err
		}
		if err := e.applyCompleted(ctx, task, out); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) collectStopped(ctx context.Context, j *job, result *outcome) (bool, error) {
	err := e.stoppedResult(ctx, j, result)
	if errors.Is(err, errMergeLockBusy) {
		return true, nil
	}
	return err != nil, err
}

// Collection's ordinary failure write can discover a claim committed after the
// stop snapshot. Keep ownership until the same stop finalizer settles it.
func (e *Engine) collectJob(ctx context.Context, j *job, result *outcome) (bool, error) {
	if result.restartStop {
		j.restartStop = true // The joined worker no longer reads the stop reason.
	}
	if retain, err := e.collectStopped(ctx, j, result); retain {
		return true, err
	}
	if result.err != nil && result.event.Kind != graph.AttemptMerged && result.event.Kind != graph.ReviewPassed {
		return j.userStop || j.restartStop, workerError(result.err)
	}
	if result.event.Kind == "" {
		return false, nil // A lifecycle writer already settled this result.
	}
	if e.stopping && result.event.Failure == graph.Interrupted && !j.userStop {
		return false, nil // Keep running state for startup continuation or reset.
	}
	err := e.applyCompleted(ctx, j.task, *result)
	if err == store.ErrClaimRestart {
		j.restartStop = true
		if retain, err := e.collectStopped(ctx, j, result); retain {
			return true, err
		}
		err = e.applyCompleted(ctx, j.task, *result)
	}
	// Final lifecycle application keeps ordinary collection semantics: success
	// may already be durable when post-transition cleanup fails; do not replay it.
	return false, err
}

// Only after the worker has joined its stage work; never change selection or generation here, because a start during shutdown belongs to the next job.
func (e *Engine) stoppedResult(parent context.Context, j *job, out *outcome) error {
	// A restart stop owns any unapplied failure, even one returned before
	// cancellation. Empty events belong to a choice writer; successes stay final.
	if out.err != nil || (out.event.Kind != graph.AttemptFailed && out.event.Kind != graph.AnswerWaitExpired) {
		return nil
	}
	if !j.restartStop && (!j.userStop || (out.event.Failure != graph.Interrupted && out.event.Kind != graph.AnswerWaitExpired)) {
		return nil
	}
	ctx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(parent), 30*time.Second)
	defer cancel()
	runs, err := e.deps.Store.Runs(ctx, ref(j.task), &j.task.Attempt)
	if err != nil {
		return err
	}
	commit, err := e.stoppedPublicationWith(ctx, j.task, runs, false)
	if err != nil {
		if errors.Is(err, errMergeLockBusy) {
			return errMergeLockBusy
		}
		return fmt.Errorf("task stop publication check: %w", err)
	}
	if commit != "" {
		out.event = graph.Event{Kind: graph.AttemptMerged, Commit: commit}
		return nil
	}
	if err := e.cleanStoppedRuns(ctx, j.task, runs); err != nil {
		return err
	}
	if j.restartStop {
		if err := e.deps.Store.RestartAttempt(ctx, ref(j.task), j.task.Attempt, e.deps.Clock.Now()); err != nil {
			return err
		}
		out.event = graph.Event{} // RestartAttempt settled the lifecycle atomically, including a concurrent user stop.
	} else {
		out.event = graph.Event{Kind: graph.UserStopped}
	}
	return nil
}

func (e *Engine) cleanStoppedRuns(ctx context.Context, task graph.Task, runs []store.Run) error {
	open, err := e.deps.Store.OpenRuns(ctx, ref(task))
	if err != nil {
		return err
	}
	ids := make([]int64, 0, len(runs))
	for _, run := range runs {
		ids = append(ids, run.ID)
	}
	lanes, err := e.deps.Store.OpenLaneRuns(ctx, ids)
	if err != nil {
		return err
	}
	open = append(open, lanes...)
	if len(open) != 0 {
		return fmt.Errorf("task stop has %d open runs", len(open))
	}
	if err := e.clearTaskTemp(runs); err != nil {
		return fmt.Errorf("task stop cleanup: %w", err)
	}
	return nil
}

// Durable success is final even before the Task transition.
// Otherwise check every recorded intent: process death can leave an empty result, and a later failed confirmation must not hide the original evidence.
func (e *Engine) stoppedPublication(ctx context.Context, task graph.Task, runs []store.Run) (string, error) {
	return e.stoppedPublicationWith(ctx, task, runs, true)
}

func (e *Engine) stoppedPublicationWith(ctx context.Context, task graph.Task, runs []store.Run, wait bool) (string, error) {
	var validated []mergeValidated
	var last store.Run
	unknown := false
	for _, run := range runs {
		if run.Stage != "merge" {
			continue
		}
		last = run
		var result mergeResult
		if err := json.Unmarshal(normalizeResult(run.Result), &result); err != nil {
			return "", err
		}
		if run.Status == "running" {
			// Only joined workers enter here; retry a failed close before opening another confirmation, without discarding its intent.
			if err := e.closeStoppedMerge(ctx, run); err != nil {
				return "", err
			}
			unknown = true
		}
		unknown = unknown || result.PublicationUnknown
		events, err := e.deps.Store.Events(ctx, run.ID, "note")
		if err != nil {
			return "", err
		}
		notes, err := readMergeValidated(events)
		if err != nil {
			return "", err
		}
		validated = append(validated, notes...)
		if run.Status == "succeeded" && result.New != "" {
			return result.New, nil
		}
	}
	if len(validated) == 0 {
		if unknown {
			return "", fmt.Errorf("unknown publication has no recorded intent")
		}
		return "", nil
	}
	return e.checkStoppedPublication(ctx, task, last, validated, wait)
}

func (e *Engine) closeStoppedMerge(ctx context.Context, run store.Run) error {
	data, err := withBoolField(normalizeResult(run.Result), "publication_unknown")
	if err != nil {
		return err
	}
	return e.deps.Store.FinishRun(ctx, run.ID, "interrupted", graph.Interrupted, string(data), e.deps.Clock.Now())
}

func (e *Engine) checkStoppedPublication(ctx context.Context, task graph.Task, run store.Run, validated []mergeValidated, wait bool) (string, error) {
	owner := taskMergeOwner(task, run.ID)
	if wait {
		if err := e.lockMerge(ctx, owner); err != nil {
			return "", err
		}
	} else if !e.tryLockMerge(owner) {
		return "", errMergeLockBusy
	}
	defer e.unlockMerge()
	remote, err := e.mainRemote(ctx)
	if err == nil {
		err = e.refreshMain(ctx, remote)
	}
	if err != nil {
		return "", err
	}
	a := e.newAttempt(task, nil)
	a.round, a.base, a.candidate = run.Round, run.BaseCommit, run.CandidateCommit
	a.validated, a.result, a.runID = validated, &mergeResult{}, run.ID
	head, err := e.mergeGateHead(ctx, a)
	if err != nil {
		return "", err
	}
	for _, v := range validated {
		included, err := e.deps.Git.IsAncestor(ctx, v.Commit, head)
		if err != nil {
			return "", err
		}
		if included {
			return e.recordStoppedPublication(ctx, a, head)
		}
	}
	return "", nil
}

func (e *Engine) recordStoppedPublication(ctx context.Context, a *attemptState, head string) (string, error) {
	result := a.result.(*mergeResult)
	err := e.stage(ctx, a, "merge", func() error {
		a.result = result
		_, err := e.finishPublished(ctx, a, head)
		return err
	})
	if err == nil {
		return a.merged, nil
	}
	// A failed stage stays open, so a failed confirmation must close too, even after cancellation or a transient FinishRun failure.
	// Leave it explicitly uncertain so the next tick can check the saved inputs.
	writeCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	a.result, a.merged, result.PublicationUnknown = result, "", true
	return "", errors.Join(err, e.closeStage(writeCtx, a, context.Canceled, ""))
}

func (e *Engine) clearTaskTemp(runs []store.Run) error {
	info, err := os.Stat(filepath.Join(e.deps.ProjectPath, ".theora", "tmp"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("run temp root is not a directory")
	}
	for _, run := range runs {
		role := run.Stage
		switch role {
		case "implement":
			role = "implementer"
		case "review":
			role = "reviewer"
		case "gate":
		default:
			continue
		}
		if err := os.RemoveAll(e.runTemp(run.ID, role)); err != nil {
			return err
		}
	}
	return nil
}
