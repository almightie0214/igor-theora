package engine

import (
	"context"
	"errors"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
)

type mergeResult struct {
	HeadsTried         []string    `json:"heads_tried"`
	ExpectedOld        string      `json:"expected_old"`
	New                string      `json:"new"`
	Reason             string      `json:"reason,omitempty"`
	Files              []string    `json:"files"`
	Continue           *mergedNext `json:"continue,omitempty"`
	PushError          *int        `json:"push_error,omitempty"`
	PublicationUnknown bool        `json:"publication_unknown,omitempty"`
	Gate               string      `json:"gate,omitempty"`
}

func (e *Engine) merge(ctx context.Context, a *attemptState) error {
	err := e.mergeLocked(ctx, a)
	if err == nil && a.merged != "" {
		e.lessonsDue()
	}
	return err
}

func (e *Engine) mergeLocked(ctx context.Context, a *attemptState) (err error) {
	result := &mergeResult{}
	a.result = result
	err = e.lockAttemptMerge(ctx, a)
	if err != nil {
		if len(a.validated) == 0 {
			return err
		}
		if !e.tryLockMerge(e.attemptMergeOwner(a)) {
			result.PublicationUnknown, result.Continue = true, nil
			return &agent.RunError{Failure: string(graph.Interrupted), Cause: err}
		}
	}
	defer e.unlockMerge()
	defer func() { err = e.finishDirectMerge(ctx, a, result, err) }()
	if err != nil {
		return err
	}
	remote, err := e.mainRemote(ctx)
	if err != nil {
		return err
	}
	return e.publishDirect(ctx, a, remote, result)
}

func (e *Engine) publishDirect(ctx context.Context, a *attemptState, remote string, result *mergeResult) error {
	gateRerun := false
	for tries := 0; tries < 4; tries++ {
		if err := e.refreshMain(ctx, remote); err != nil {
			return err
		}
		head, err := e.mergeGateHead(ctx, a)
		if err != nil {
			return err
		}
		if included, err := e.finishPublished(ctx, a, head); included || err != nil {
			return err
		}
		result.HeadsTried = append(result.HeadsTried, head)
		result.ExpectedOld = head
		if a.candidate == a.base {
			included, err := e.deps.Git.IsAncestor(ctx, a.candidate, head)
			if err != nil {
				return err
			}
			if included && !a.mergedGateDue {
				a.merged, result.New = head, head
				return nil
			}
		}
		next, err := e.integrationCandidate(ctx, a, head, &gateRerun)
		if err != nil {
			return err
		}
		result.New = next
		if published, err := e.publishMerge(ctx, a, remote, head, next); published || err != nil {
			return err
		}
	}
	return &agent.RunError{Failure: string(graph.MergeRaced)}
}

func (e *Engine) finishDirectMerge(ctx context.Context, a *attemptState, result *mergeResult, err error) error {
	if err != nil && len(a.validated) > 0 {
		check, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		remote, readErr := e.mainRemote(check)
		if readErr == nil {
			readErr = e.refreshMain(check, remote)
		}
		if readErr == nil {
			var head string
			head, readErr = e.mergeGateHead(check, a)
			if readErr == nil {
				var included bool
				included, readErr = e.finishPublished(check, a, head)
				if included && readErr == nil {
					err = nil
				}
			}
		}
		if readErr != nil {
			result.PublicationUnknown, result.Continue = true, nil
			err = &agent.RunError{Failure: string(graph.Interrupted), Cause: readErr}
		}
	}
	if err == nil && a.merged != "" {
		e.advanceLocal(context.WithoutCancel(ctx))
		e.recordLessons(ctx, a)
	}
	return err
}

// A waiter never holds stageMu while acquiring mergeMu; the decision uses the same stage snapshot.
func (e *Engine) holdAttempt(a *attemptState, held bool) {
	if a.job == nil {
		return
	}
	e.stageMu.Lock()
	a.job.mu.Lock()
	a.job.held = held
	a.job.mu.Unlock()
	e.stageMu.Unlock()
	if held {
		e.Wake()
	}
}

func (e *Engine) lockAttemptMerge(ctx context.Context, a *attemptState) error {
	e.holdAttempt(a, true)
	if err := e.lockMerge(ctx, e.attemptMergeOwner(a)); err != nil {
		return err
	}
	if a.job == nil {
		return nil
	}
	e.stageMu.Lock()
	a.job.mu.Lock()
	held := e.pendingSwitch() || ctx.Err() != nil
	a.job.held = held
	a.job.mu.Unlock()
	e.stageMu.Unlock()
	if !held {
		return nil
	}
	e.unlockMerge()
	<-ctx.Done()
	return ctx.Err()
}

func (e *Engine) attemptMergeOwner(a *attemptState) mergeLockOwner {
	return taskMergeOwner(a.task, a.runID)
}

func taskMergeOwner(task graph.Task, run int64) mergeLockOwner {
	return mergeLockOwner{Holder: task.GoalID + "/" + task.ID, Run: run}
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
