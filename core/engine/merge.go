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
	defer e.mergeMu.Unlock()
	result := &mergeResult{}
	a.result = result
	defer func() {
		if err != nil && len(a.validated) > 0 {
			check, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
			defer cancel()
			remote, readErr := e.mainRemote(check)
			if readErr == nil {
				_, readErr = e.deps.Git.Fetch(check, remote, e.deps.Branch)
			}
			if readErr == nil {
				var head string
				head, readErr = e.goalHead(check, a.task.GoalID)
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
		if _, err := e.deps.Git.Fetch(ctx, remote, e.deps.Branch); err != nil {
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
		if err := e.publishLineSteps(ctx, a.runID, head); err != nil {
			return err
		}
		note := mergeValidated{Head: head, Commit: next, Measure: landingMeasure(a.lineMeasure)}
		if err := e.writeNote(ctx, a.runID, map[string]any{"merge_validated": note}); err != nil {
			return err
		}
		a.validated = append(a.validated, note)
		if err := e.deps.Git.PushCommit(ctx, remote, next, e.deps.Branch); err == nil {
			a.merged = next
			e.statePush(false)
			return e.publishLineSteps(ctx, a.runID, next)
		} else {
			code := pushExitCode(err)
			result.PushError = &code
			e.statePush(true)
		}
	}
	return &agent.RunError{Failure: string(graph.MergeRaced)}
}

func (e *Engine) integrationCandidate(ctx context.Context, a *attemptState, head string, gateRerun *bool) (string, error) {
	fast := head == a.base && !a.mergedGateDue
	if fast {
		if err := e.fastLineMeasure(ctx, a); err != nil {
			return "", err
		}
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
