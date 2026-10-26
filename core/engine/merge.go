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
	Question           string      `json:"question,omitempty"`
}

func (e *Engine) autoPull(ctx context.Context, a *attemptState, pr gitops.Pull, commit string) error {
	records, err := e.deps.Pulls.AutoMerge(ctx, pr.Number, commit)
	if noteErr := e.pullCommands(ctx, a.runID, records, nil); noteErr != nil {
		return noteErr
	}
	return pullRequestFailure(ctx, "pr merge --auto", pr.URL, records, err)
}

func (e *Engine) merge(ctx context.Context, a *attemptState) error {
	var err error
	if e.deps.Pulls != nil || hasPullIntent(a.validated) {
		err = e.mergePull(ctx, a)
	} else {
		err = e.mergeLocked(ctx, a)
	}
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
		e.mergeMu.Lock() // Confirm an earlier publication before returning.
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
		raced, err := e.refreshMergeMain(ctx, remote)
		if err != nil {
			return err
		}
		if raced {
			continue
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
			_, readErr = e.refreshMergeMain(check, remote)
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

func (e *Engine) mergePull(ctx context.Context, a *attemptState) (err error) {
	a.result = &mergeResult{}
	err = e.lockAttemptMerge(ctx, a)
	if err != nil {
		if len(a.validated) == 0 {
			return err
		}
		e.mergeMu.Lock() // Existing PR intent must be disabled and checked before returning.
	}
	defer e.unlockMerge()
	defer func() {
		if err != nil && len(a.validated) > 0 {
			err = e.leavePull(ctx, a, err)
		}
		var checks *pullCheckFailure
		var request *pullRequestError
		if errors.As(err, &checks) && ctx.Err() == nil {
			err = e.remoteGate(ctx, a, checks)
		} else if errors.As(err, &request) {
			a.question = request.Error()
			a.result.(*mergeResult).Question = a.question
			err = &agent.RunError{Failure: string(graph.NeedsInput), Cause: err}
		}
		if err == nil && a.merged != "" {
			a.question = ""
			e.advanceLocal(context.WithoutCancel(ctx))
			e.recordLessons(ctx, a)
			// 대기에서 돌아온 성공 결과도 게시 잠금 안에서 저장한다.
			write, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
			err = e.closeStage(write, a, nil, "")
			cancel()
		}
	}()
	if err != nil {
		return err
	}
	remote, err := e.mainRemote(ctx)
	if err != nil {
		return err
	}
	warned := map[string]bool{}
	rerun := false
	for {
		if err := e.pullStage(ctx, a, remote, &rerun); err != nil {
			return err
		}
		if a.merged != "" {
			return nil
		}
		e.holdAttempt(a, true)
		e.unlockMerge()
		waitErr := e.waitPull(ctx, a, remote, warned)
		if err := e.lockAttemptMerge(ctx, a); err != nil {
			e.mergeMu.Lock() // Cleanup must still serialize with publication.
			return err
		}
		if waitErr != nil || a.merged != "" {
			return waitErr
		}
	}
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
	e.mergeMu.Lock()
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

func (e *Engine) integrationCandidate(ctx context.Context, a *attemptState, head string, gateRerun *bool) (string, error) {
	fast := head == a.base && !a.mergedGateDue
	if fast {
		grants, err := e.lineGrants(ctx, a.task)
		if err != nil {
			return "", err
		}
		if len(grants) == 0 {
			return a.candidate, nil
		}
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
	commit, err = e.commitLineBudget(ctx, a, repo, path, head, commit, fast, gateRerun)
	if err != nil || fast {
		return commit, err
	}
	err = e.mergedGate(ctx, a, path, head, commit, gateRerun, nil)
	if err == nil {
		a.mergedGateDue = false
	}
	return commit, err
}
