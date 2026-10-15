package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// Selection is already durable before this tick signals a worker. Do not use
// switching: automatic process replacement leaves running Tasks for startup.
func (e *Engine) stopTasks(ctx context.Context) error {
	control, err := e.deps.Store.ExecutionControl(ctx)
	if err != nil || control.Contract != 1 {
		return err
	}
	for _, j := range e.active {
		if j.task.Compare != "" || j.userStop {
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

// A process replacement can leave a joined worker waiting for admission. A
// user's durable deselection must not leave that Task running indefinitely.
func (e *Engine) stopContinued(ctx context.Context) error {
	for key, a := range e.continued {
		if e.active[key] != nil || a.task.Compare != "" {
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

// Called only after the worker has joined all of its stage work. Never change
// selection or generation here: a start during shutdown belongs to the next job.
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
	if len(open) != 0 {
		return fmt.Errorf("task stop has %d open runs", len(open))
	}
	if err := e.clearTaskTemp(runs); err != nil {
		return fmt.Errorf("task stop cleanup: %w", err)
	}
	out.event = graph.Event{Kind: graph.UserStopped}
	return nil
}

// An interrupted merge normally confirms publication in mergeLocked's bounded
// final check. If that check failed, retain running occupancy until a fresh read
// can decide. This path may finalize a publication, but must never publish one.
func (e *Engine) stoppedPublication(ctx context.Context, task graph.Task, runs []store.Run) (string, error) {
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		if run.Stage == "maestro" || integrationGate(run) {
			continue
		}
		if run.Stage != "merge" {
			return "", nil
		}
		var result mergeResult
		if err := json.Unmarshal(normalizeResult(run.Result), &result); err != nil {
			return "", err
		}
		if !result.PublicationUnknown {
			return "", nil
		}
		return e.checkStoppedPublication(ctx, task, run)
	}
	return "", nil
}

func (e *Engine) checkStoppedPublication(ctx context.Context, task graph.Task, run store.Run) (string, error) {
	events, err := e.deps.Store.Events(ctx, run.ID)
	if err != nil {
		return "", err
	}
	validated, err := readMergeValidated(events)
	if err != nil {
		return "", err
	}
	e.mergeMu.Lock()
	defer e.mergeMu.Unlock()
	remote, err := e.mainRemote(ctx)
	if err == nil {
		_, err = e.refreshMergeMain(ctx, remote)
	}
	if err != nil {
		return "", err
	}
	a := e.newAttempt(task, nil)
	a.round, a.base, a.candidate = run.Round, run.BaseCommit, run.CandidateCommit
	a.validated, a.result = validated, &mergeResult{}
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
			result := a.result
			err := e.stage(ctx, a, "merge", func() error {
				a.result = result
				_, err := e.finishPublished(ctx, a, head)
				return err
			})
			return a.merged, err
		}
	}
	return "", nil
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
