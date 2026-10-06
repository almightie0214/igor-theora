package engine

import (
	"context"
	"errors"
	"os/exec"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
)

type mergeResult struct {
	HeadsTried  []string `json:"heads_tried"`
	ExpectedOld string   `json:"expected_old"`
	New         string   `json:"new"`
	Reason      string   `json:"reason,omitempty"`
}

func (e *Engine) merge(ctx context.Context, a *attemptState) error {
	if err := e.mergeLocked(ctx, a); err != nil {
		return err
	}
	// Network latency must not hold up another task's local integration.
	e.pushAfterMerge(ctx, a)
	return nil
}

func (e *Engine) pushAfterMerge(ctx context.Context, a *attemptState) {
	remote, ok, err := e.deps.Git.Upstream(ctx, e.deps.Branch)
	message := "upstream lookup failed"
	if err == nil {
		if !ok {
			return
		}
		err = e.deps.Git.Push(ctx, remote, e.deps.Branch)
		message = "push failed"
	}
	e.statePush(err != nil)
	if err != nil {
		code := -1
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			code = exit.ExitCode()
		}
		// Never log the error string: Git stderr may contain credentials.
		e.deps.Logger.Warn(message, "task", a.task.GoalID+"/"+a.task.ID, "run", a.runID, "stage", "merge", "remote", remote, "branch", e.deps.Branch, "exit_code", code)
	}
}

func (e *Engine) mergeLocked(ctx context.Context, a *attemptState) error {
	e.mergeMu.Lock()
	defer e.mergeMu.Unlock()
	result := &mergeResult{}
	a.result = result
	if a.restartedMerge {
		a.restartedMerge = false
		head, err := e.deps.Git.Head(ctx)
		if err != nil {
			return err
		}
		applied, err := e.deps.Git.IsAncestor(ctx, a.candidate, head)
		if err != nil {
			return err
		}
		if applied {
			a.merged = head
			result.ExpectedOld, result.New = head, head
			return nil
		}
	}
	var dirtySince time.Time
	races := 0
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		head, err := e.deps.Git.Head(ctx)
		if err != nil {
			return err
		}
		result.HeadsTried = append(result.HeadsTried, head)
		result.ExpectedOld = head
		next, err := e.integrationCandidate(ctx, a, head)
		if err != nil {
			return err
		}
		result.New = next
		err = e.advance(ctx, next, head)
		if err == nil {
			a.merged = next
			return nil
		}
		if errors.Is(err, gitops.ErrMainCheckoutDirty) {
			if err := e.waitDirty(ctx, a, &dirtySince); err != nil {
				if a.dirtyExpired {
					result.Reason = "main_checkout_dirty"
				}
				return err
			}
			continue
		}
		var moved *gitops.ErrBranchMoved
		if !errors.As(err, &moved) {
			return err
		}
		races++
		if races > 3 {
			return err
		}
	}
}

func (e *Engine) integrationCandidate(ctx context.Context, a *attemptState, head string) (string, error) {
	if head == a.base {
		return a.candidate, nil
	}
	path, err := e.deps.Git.PrepareIntegration(ctx)
	if err != nil {
		return "", err
	}
	commit, err := e.deps.Git.Merge(ctx, path, head, a.candidate)
	if err != nil {
		return "", err
	}
	// The merge run remains open while a distinct gate row describes this tree.
	outer := *a
	a.worktree = path
	err = e.stage(ctx, a, "gate", func() error { return e.gate(ctx, a, path, head, true) })
	if err != nil {
		err = errors.Join(err, e.closeStage(context.WithoutCancel(ctx), a, err, ""))
	}
	*a = outer
	return commit, err
}

func (e *Engine) advance(ctx context.Context, next, expected string) error {
	path, checked, tidy, err := e.deps.Git.PrimaryCheckout(ctx)
	if err != nil {
		return err
	}
	if checked {
		if !tidy {
			return gitops.ErrMainCheckoutDirty
		}
		err = e.deps.Git.FastForwardCheckout(ctx, path, next, expected)
	} else {
		err = e.deps.Git.UpdateBranch(ctx, next, expected)
	}
	return err
}

func (e *Engine) waitDirty(ctx context.Context, a *attemptState, since *time.Time) error {
	if since.IsZero() {
		*since = e.deps.Clock.Now()
		if err := e.deps.Store.AppendEvent(ctx, a.runID, "note", `{"message":"main_checkout_dirty"}`, *since); err != nil {
			return err
		}
		e.deps.Logger.Warn("main_checkout_dirty", "task", a.task.GoalID+"/"+a.task.ID, "run", a.runID, "stage", "merge")
	}
	remaining := e.deps.Limits.DirtyWaitLimit - e.deps.Clock.Now().Sub(*since)
	if remaining <= 0 {
		a.dirtyExpired = true
		return &agent.RunError{Failure: string(graph.InternalError), Cause: gitops.ErrMainCheckoutDirty}
	}
	return e.deps.Clock.Wait(ctx, min(e.deps.Limits.DirtyPollInterval, remaining))
}
