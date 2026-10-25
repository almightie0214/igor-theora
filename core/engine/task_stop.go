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

// Selection is already durable before this tick signals a worker; do not use switching, because process replacement leaves running Tasks for startup.
func (e *Engine) stopTasks(ctx context.Context) error {
	control, err := e.deps.Store.ExecutionControl(ctx)
	if err != nil || control.Contract != 1 {
		return err
	}
	for _, j := range e.active {
		if j.userStop {
			continue
		}
		state, err := e.deps.Store.TaskExecution(ctx, ref(j.task))
		if err != nil {
			return err
		}
		if !state.Selected {
			e.stageMu.Lock()
			j.mu.Lock()
			j.userStop = true
			j.mu.Unlock()
			e.stageMu.Unlock()
			j.cancel()
		}
	}
	return e.stopContinued(ctx)
}

// A process replacement can leave a joined worker waiting for admission; a durable deselection must not leave that Task running indefinitely.
func (e *Engine) stopContinued(ctx context.Context) error {
	for key, a := range e.continued {
		if e.active[key] != nil {
			continue
		}
		task, err := e.deps.Store.Task(ctx, ref(a.task))
		if err != nil {
			return err
		}
		state, err := e.deps.Store.TaskExecution(ctx, ref(task))
		if err != nil {
			return err
		}
		if state.Selected || task.Status != graph.Running {
			continue
		}
		out := outcome{event: graph.Event{Kind: graph.AttemptFailed, Failure: graph.Interrupted}}
		if err := e.stoppedResult(ctx, &job{task: task, userStop: true}, &out); err != nil {
			return err
		}
		if err := e.applyCompleted(ctx, task, out); err != nil {
			return err
		}
		delete(e.continued, key) // Restart reconstructs from the durable runs on demand.
	}
	return nil
}

// Only after the worker has joined its stage work; never change selection or generation here, because a start during shutdown belongs to the next job.
func (e *Engine) stoppedResult(parent context.Context, j *job, out *outcome) error {
	if !j.userStop || out.err != nil || out.event.Failure != graph.Interrupted {
		return nil
	}
	ctx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(parent), 30*time.Second)
	defer cancel()
	runs, err := e.deps.Store.Runs(ctx, ref(j.task), &j.task.Attempt)
	if err != nil {
		return err
	}
	commit, err := e.stoppedPublication(ctx, j.task, runs)
	if err != nil {
		return fmt.Errorf("task stop publication check: %w", err)
	}
	if commit != "" {
		out.event = graph.Event{Kind: graph.AttemptMerged, Commit: commit}
		return nil
	}
	open, err := e.deps.Store.OpenRuns(ctx, ref(j.task))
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
	out.event = graph.Event{Kind: graph.UserStopped}
	return nil
}

// Durable success is final even before the Task transition.
// Otherwise check every recorded intent: process death can leave an empty result, and a later failed confirmation must not hide the original evidence.
func (e *Engine) stoppedPublication(ctx context.Context, task graph.Task, runs []store.Run) (string, error) {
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
		events, err := e.deps.Store.Events(ctx, run.ID)
		if err != nil {
			return "", err
		}
		notes, err := readMergeValidated(events)
		if err != nil {
			return "", err
		}
		validated = append(validated, notes...)
		if run.Status == "succeeded" && result.New != "" {
			if hasPullIntent(validated) {
				return e.checkStoppedPublication(ctx, task, run, validated)
			}
			return result.New, nil
		}
	}
	if len(validated) == 0 {
		if unknown {
			return "", fmt.Errorf("unknown publication has no recorded intent")
		}
		return "", nil
	}
	return e.checkStoppedPublication(ctx, task, last, validated)
}

func (e *Engine) closeStoppedMerge(ctx context.Context, run store.Run) error {
	data, err := withBoolField(normalizeResult(run.Result), "publication_unknown")
	if err != nil {
		return err
	}
	return e.deps.Store.FinishRun(ctx, run.ID, "interrupted", graph.Interrupted, string(data), run.Usage, e.deps.Clock.Now())
}

func (e *Engine) checkStoppedPublication(ctx context.Context, task graph.Task, run store.Run, validated []mergeValidated) (string, error) {
	e.mergeMu.Lock()
	defer e.unlockMerge()
	remote, err := e.mainRemote(ctx)
	if err == nil {
		_, err = e.refreshMergeMain(ctx, remote)
	}
	if err != nil {
		return "", err
	}
	a := e.newAttempt(task, nil)
	a.round, a.base, a.candidate = run.Round, run.BaseCommit, run.CandidateCommit
	a.validated, a.result, a.runID = validated, &mergeResult{}, run.ID
	if err := e.disableAttemptPulls(ctx, a); err != nil {
		return "", err
	}
	// 꺼짐을 확인한 무변경 성공도 열린 PR을 남길 수 있다.
	if run.Status == "succeeded" {
		var result mergeResult
		if err := json.Unmarshal(normalizeResult(run.Result), &result); err != nil {
			return "", err
		}
		if result.New != "" {
			return result.New, nil
		}
	}
	if hasPullIntent(validated) {
		if _, err := e.refreshMergeMain(ctx, remote); err != nil {
			return "", err
		}
	}
	head, err := e.mergeGateHead(ctx, a)
	if err != nil {
		return "", err
	}
	for _, v := range validated {
		_, _, included, err := e.publishedIntent(ctx, a.runID, v, head)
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
