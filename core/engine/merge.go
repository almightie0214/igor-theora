package engine

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
)

type mergeResult struct {
	HeadsTried  []string    `json:"heads_tried"`
	ExpectedOld string      `json:"expected_old"`
	New         string      `json:"new"`
	Reason      string      `json:"reason,omitempty"`
	Files       []string    `json:"files"`
	Continue    *mergedNext `json:"continue,omitempty"`
}

func (e *Engine) merge(ctx context.Context, a *attemptState) error {
	if err := e.mergeLocked(ctx, a); err != nil {
		return err
	}
	// Network latency must not hold up another task's local integration.
	if a.merged != "" {
		e.pushAfterMerge(ctx, a)
	}
	return nil
}

func (e *Engine) pushAfterMerge(ctx context.Context, a *attemptState) {
	remote, ok, err := e.deps.Git.Upstream(ctx, e.deps.Branch)
	message := "upstream lookup failed"
	branch := e.deps.Branch
	if err == nil {
		if !ok {
			return
		}
		branch, err = goalRef(a.task.GoalID)
		if err == nil {
			err = e.deps.Git.Push(ctx, remote, branch)
			message = "push failed"
		}
	}
	e.statePush(err != nil)
	if err != nil {
		code := -1
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			code = exit.ExitCode()
		}
		// Never log the error string: Git stderr may contain credentials.
		e.deps.Logger.Warn(message, "task", a.task.GoalID+"/"+a.task.ID, "run", a.runID, "stage", "merge", "remote", remote, "branch", branch, "exit_code", code)
	}
}

func (e *Engine) mergeLocked(ctx context.Context, a *attemptState) error {
	e.mergeMu.Lock()
	defer e.mergeMu.Unlock()
	defer func() {
		if a.merged != "" {
			e.recordLessons(context.WithoutCancel(ctx), a)
		}
	}()
	result := &mergeResult{}
	a.result = result
	if a.restartedMerge {
		a.restartedMerge = false
		head, err := e.goalHead(ctx, a.task.GoalID)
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
	if err := e.stashAnswer(ctx, a); err != nil {
		return err
	}
	races := 0
	gateRerun := false
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		head, err := e.goalHead(ctx, a.task.GoalID)
		if err != nil {
			return err
		}
		result.HeadsTried = append(result.HeadsTried, head)
		result.ExpectedOld = head
		next, err := e.integrationCandidate(ctx, a, head, &gateRerun)
		if err != nil {
			return err
		}
		result.New = next
		name, err := goalRef(a.task.GoalID)
		if err != nil {
			return err
		}
		err = e.advance(ctx, name, next, head)
		if err == nil {
			a.merged = next
			return nil
		}
		var dirty *gitops.ErrDirtyCheckout
		if errors.As(err, &dirty) {
			result.Reason, result.Files = "main_checkout_dirty", dirty.Files
			a.question = "main checkout dirty: " + strings.Join(dirty.Files, ", ") + ". 정리한 뒤 아무 답이나, 또는 stash"
			return &agent.RunError{Failure: string(graph.NeedsInput), Cause: err}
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

func (e *Engine) integrationCandidate(ctx context.Context, a *attemptState, head string, gateRerun *bool) (string, error) {
	if head == a.base && !a.mergedGateDue {
		return a.candidate, nil
	}
	repo, err := e.goalRepo(ctx, a.task.GoalID)
	if err != nil {
		return "", err
	}
	path, err := repo.PrepareIntegration(ctx)
	if err != nil {
		return "", err
	}
	commit, err := repo.Merge(ctx, path, head, a.candidate)
	if err != nil {
		var conflict *gitops.ErrMergeConflict
		if errors.As(err, &conflict) {
			return "", e.openConflict(ctx, a, head, conflict.Files, nil)
		}
		return "", err
	}
	// Merge's fast-forward path returns the commit without checking it out.
	// The gate must consume that tree, not PrepareIntegration's starting head.
	if commit == a.candidate {
		if _, err := repo.Local(ctx, path, "checkout", "--detach", commit); err != nil {
			return "", err
		}
	}
	err = e.mergedGate(ctx, a, path, head, commit, gateRerun)
	if err == nil {
		a.mergedGateDue = false
	}
	return commit, err
}

// advance moves a Goal branch with compare-and-swap. The primary checkout
// judgment applies only to project.branch, which a user may have checked out.
func (e *Engine) advance(ctx context.Context, branch, next, expected string) error {
	if branch != e.deps.Branch {
		return e.deps.Git.CasBranch(ctx, branch, next, expected)
	}
	path, checked, err := e.deps.Git.PrimaryCheckout(ctx)
	if err != nil {
		return err
	}
	if checked {
		err = e.deps.Git.FastForwardCheckout(ctx, path, next, expected)
	} else {
		err = e.deps.Git.UpdateBranch(ctx, next, expected)
	}
	return err
}

func (e *Engine) stashAnswer(ctx context.Context, a *attemptState) error {
	if !a.stashCheckout {
		return nil
	}
	message := fmt.Sprintf("theora %s/%s a%d", a.task.GoalID, a.task.ID, a.task.Attempt)
	if err := e.deps.Git.StashCheckout(ctx, message); err != nil {
		return err
	}
	// Persist success even if cancellation arrived after Git completed. Startup
	// must not stash later user edits just because the merge was interrupted.
	writeCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if err := e.deps.Store.AppendEvent(writeCtx, a.runID, "note", `{"stash_checkout_done":true}`, e.deps.Clock.Now()); err != nil {
		return err
	}
	a.stashCheckout = false
	return nil
}
