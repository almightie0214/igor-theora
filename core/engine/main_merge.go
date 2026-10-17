package engine

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"time"

	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type mergeValidated struct {
	Head    string       `json:"head"`
	Commit  string       `json:"commit"`
	Measure *lineMeasure `json:"measure,omitempty"`
}

func (e *Engine) finishPublished(ctx context.Context, a *attemptState, head string) (bool, error) {
	for i := len(a.validated) - 1; i >= 0; i-- {
		v := a.validated[i]
		included, err := e.deps.Git.IsAncestor(ctx, v.Commit, head)
		if err != nil {
			return false, err
		}
		if included {
			// This run also needs durable evidence if its result write is interrupted.
			if err := e.writeNote(ctx, a.runID, map[string]any{"merge_validated": v}); err != nil {
				return false, err
			}
			if err := e.publishLineSteps(ctx, a.runID, head); err != nil {
				return false, err
			}
			result := a.result.(*mergeResult)
			result.ExpectedOld, result.New, result.Continue = v.Head, v.Commit, nil
			result.PublicationUnknown = false
			a.merged = v.Commit
			remote, err := e.mainRemote(ctx)
			if err != nil {
				return false, err
			}
			if remote != "" {
				e.statePush(false)
			}
			return true, nil
		}
	}
	return false, nil
}

// Catch-up races use the merge loop's existing limit. Final publication checks
// only need the fresh head, so they can inspect it even if catch-up raced.
func (e *Engine) refreshMergeMain(ctx context.Context, remote string) (bool, error) {
	err := e.refreshMain(ctx, remote)
	var moved *mainCatchUpRace
	if remote == "" && errors.As(err, &moved) {
		return true, nil
	}
	return false, err
}

// Publication intent must be durable before the atomic push or engine-ref CAS.
func (e *Engine) publishMerge(ctx context.Context, a *attemptState, remote, head, next string) (bool, error) {
	if err := e.publishLineSteps(ctx, a.runID, head); err != nil {
		return false, err
	}
	note := mergeValidated{Head: head, Commit: next, Measure: landingMeasure(a.lineMeasure)}
	if err := e.writeNote(ctx, a.runID, map[string]any{"merge_validated": note}); err != nil {
		return false, err
	}
	a.validated = append(a.validated, note)
	if err := e.publishMain(ctx, remote, next, head); err != nil {
		if remote != "" {
			code := pushExitCode(err)
			a.result.(*mergeResult).PushError = &code
			e.statePush(true)
		}
		return false, nil // The merge loop retries publication within its four tries.
	}
	a.merged = next
	if remote != "" {
		e.statePush(false)
	}
	return true, e.publishLineSteps(ctx, a.runID, next)
}

func readMergeValidated(events []store.Event) ([]mergeValidated, error) {
	var values []mergeValidated
	for _, event := range events {
		if event.Kind != "note" {
			continue
		}
		var note struct {
			Validated *mergeValidated `json:"merge_validated"`
		}
		if err := json.Unmarshal([]byte(event.Payload), &note); err != nil {
			return nil, err
		}
		if note.Validated != nil {
			values = append(values, *note.Validated)
		}
	}
	return values, nil
}

func pushExitCode(err error) int {
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode()
	}
	return -1
}

// Local main is a convenience, never the publication decision. No fetch here.
func (e *Engine) advanceLocal(parent context.Context) {
	if !e.retryReady("main") {
		return
	}
	ctx, cancel := e.deps.Clock.WithTimeout(parent, 30*time.Second)
	defer cancel()
	remote, err := e.mainRemote(ctx)
	if err == nil && remote == "" {
		err = e.refreshMain(ctx, remote)
	}
	if err != nil {
		e.retryLater("main")
		e.deps.Logger.Warn("main refresh failed", "stage", "main", "exit_code", pushExitCode(err))
		return
	}
	head, err := e.goalHead(ctx, "")
	if err != nil {
		e.retryLater("main")
		e.deps.Logger.Warn("main tracking head unavailable", "stage", "main", "exit_code", pushExitCode(err))
		return
	}
	local, exists, err := e.deps.Git.BranchHead(ctx, e.deps.Branch)
	if err != nil {
		e.retryLater("main")
		e.deps.Logger.Warn("local main unavailable", "stage", "main", "exit_code", pushExitCode(err))
		return
	}
	if head == local {
		return
	}
	if exists {
		forward, err := e.deps.Git.IsAncestor(ctx, local, head)
		if err != nil {
			e.retryLater("main")
			e.deps.Logger.Warn("local main is not behind tracking head", "stage", "main")
			return
		}
		if !forward {
			if remote != "" {
				e.deps.Logger.Warn("local main is not behind tracking head", "stage", "main")
			}
			return
		}
	}
	if _, err := e.deps.Git.AdvanceBranch(ctx, e.deps.Branch, head, local); err != nil {
		if errors.Is(err, gitops.ErrBranchNotCheckedOut) {
			e.stateUncheckedBranch(head)
			return
		}
		e.retryLater("main")
		e.deps.Logger.Warn("local main not advanced", "stage", "main", "exit_code", pushExitCode(err))
		return
	}
	e.Wake()
}

func (e *Engine) pendingMerge(ctx context.Context, task graph.Task) (*attemptState, error) {
	runs, err := e.deps.Store.Runs(ctx, ref(task), &task.Attempt)
	if err != nil {
		return nil, err
	}
	runs = taskAttemptRuns(runs)
	for i := len(runs) - 1; i >= 0; i-- {
		if integrationGate(runs[i]) {
			continue
		}
		if runs[i].Stage != "merge" || runs[i].Failure != graph.Interrupted {
			return nil, nil
		}
		return e.restartAttempt(ctx, task)
	}
	return nil, nil
}
