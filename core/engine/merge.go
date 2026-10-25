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
		select {
		case e.curateDue <- struct{}{}:
		default:
		}
		e.Wake()
	}
	return err
}

func (e *Engine) mergeLocked(ctx context.Context, a *attemptState) (err error) {
	e.mergeMu.Lock()
	defer e.unlockMerge()
	result := &mergeResult{}
	a.result = result
	defer func() {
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
				result.PublicationUnknown = true
				result.Continue = nil
				err = &agent.RunError{Failure: string(graph.Interrupted), Cause: readErr}
			}
		}
		if err == nil && a.merged != "" {
			e.advanceLocal(context.WithoutCancel(ctx))
			e.recordLessons(context.WithoutCancel(ctx), a)
		}
	}()
	remote, err := e.mainRemote(ctx)
	if err != nil {
		return err
	}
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
