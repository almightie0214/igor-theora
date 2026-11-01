package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// The attempt job owns this call; the failure-recording timeout must not own a model run.
func (e *Engine) attemptAdvice(ctx context.Context, a *attemptState, sourceID int64) (store.Run, error) {
	_, eligible, err := e.attemptAdviceSource(ctx, a.task, sourceID)
	if err != nil || !eligible {
		return store.Run{}, err
	}
	event, err := e.deps.Store.RecordAttemptAdvice(ctx, ref(a.task), sourceID, e.deps.Clock.Now())
	if err != nil {
		return store.Run{}, err
	}
	return e.attemptAdviceRequest(ctx, a, sourceID, event)
}

func (e *Engine) attemptAdviceRequest(ctx context.Context, a *attemptState, sourceID int64, advice store.AttemptAdvice) (out store.Run, err error) {
	source, eligible, err := e.attemptAdviceSource(ctx, a.task, sourceID)
	if err != nil || !eligible {
		return store.Run{}, err
	}
	owner := *a
	owner.runID, owner.round = source.ID, source.Round
	owner.worktree, owner.base = source.Worktree, source.BaseCommit
	q := &advisorQueue{engine: e, owner: owner}
	defer func() {
		q.close()
		err = errors.Join(err, q.recordError())
	}()
	body, err := json.Marshal(advice)
	if err != nil {
		return store.Run{}, err
	}
	id, err := q.request(ctx, agent.AdviceRequest{ID: advice.SourceRun, Kind: "failure", Body: string(body)})
	if err != nil {
		return store.Run{}, err
	}
	if _, err := q.join(ctx); err != nil {
		return store.Run{}, err
	}
	children, err := e.deps.Store.LaneRuns(ctx, sourceID)
	if err != nil {
		return store.Run{}, err
	}
	for _, child := range children {
		if child.ID != id {
			continue
		}
		if child.Status != "succeeded" {
			return child, &agent.RunError{Failure: string(child.Failure), Cause: errors.New(child.Result)}
		}
		return child, nil
	}
	return store.Run{}, fmt.Errorf("attempt advice child %d not found", id)
}

func (e *Engine) attemptAdviceSource(ctx context.Context, task graph.Task, sourceID int64) (store.Run, bool, error) {
	runs, err := e.runsAfterRetry(ctx, task)
	if err != nil {
		return store.Run{}, false, err
	}
	runs = currentAttemptRuns(runs, task.Attempt)
	for i, run := range runs {
		if run.ID != sourceID {
			continue
		}
		if !store.AttemptExecutionRoot(run) || run.Status != "failed" || run.FinishedAt.IsZero() {
			return run, false, fmt.Errorf("attempt advice requires its terminated main failure run")
		}
		var result struct {
			Budget             string `json:"budget"`
			PublicationUnknown bool   `json:"publication_unknown"`
		}
		if err := json.Unmarshal(normalizeResult(run.Result), &result); err != nil {
			return run, false, err
		}
		if !graph.ConsumesAttempt(run.Failure, run.Stage == "implement" && result.Budget == "limit") || result.PublicationUnknown {
			return run, false, nil
		}
		continued, err := e.attemptAdviceContinuation(ctx, run, runs[:i+1], runs[i+1:])
		return run, !continued && err == nil, err
	}
	return store.Run{}, false, fmt.Errorf("attempt advice source does not belong to this Task execution")
}

func (e *Engine) attemptAdviceContinuation(ctx context.Context, run store.Run, before, after []store.Run) (bool, error) {
	if run.Failure == graph.GateFailed || run.Failure == graph.ReviewRejected {
		return e.attemptAdviceRound(ctx, run, before, after)
	}
	a := &attemptState{}
	if conflictContinue(run) != nil {
		if err := applyConflictNext(a, run); err != nil {
			return false, err
		}
		return true, nil
	}
	if mergeContinue(run) == nil {
		return false, nil
	}
	var gates []store.Run
	for _, candidate := range after {
		if !integrationGate(candidate) {
			break
		}
		gates = append(gates, candidate)
	}
	if err := applyMergedNext(a, run, gates); err != nil {
		return false, err
	}
	return true, nil
}

func (e *Engine) attemptAdviceHistory(ctx context.Context, a *attemptState) (string, error) {
	if a.packet.TaskID == "" {
		if err := e.taskPacket(ctx, a); err != nil {
			return "", err
		}
	}
	runs, err := e.runsAfterRetry(ctx, a.task)
	if err != nil {
		return "", err
	}
	var text strings.Builder
	var target codex.TargetAccount
	for _, run := range currentAttemptRuns(runs, a.task.Attempt) {
		fmt.Fprintf(&text, "run %d / parent %d / stage %s / round %d / %s / %s\nworktree: %s\nbase: %s\ncandidate: %s\nresult: %s\n\n", run.ID, run.ParentRun, run.Stage, run.Round, run.Status, run.Failure, run.Worktree, run.BaseCommit, run.CandidateCommit, run.Result)
		events, err := e.deps.Store.Events(ctx, run.ID)
		if err != nil {
			return "", err
		}
		if run.Stage == "implement" && run.ParentRun == 0 {
			target = lastResponseTarget(events, target)
		}
		for _, event := range events {
			if event.Kind == agent.Note {
				fmt.Fprintf(&text, "event %d / run %d: %s\n", event.Seq, run.ID, event.Payload)
			}
		}
	}
	model, _, _ := e.attemptRole(a, e.settings(), "implementer")
	fmt.Fprintf(&text, "\nImplementation chain: %+v\nLast sent target: %+v\n", model, target)
	return text.String(), nil
}

func (e *Engine) storeAdvisorResult(ctx context.Context, task graph.TaskRef, request agent.AdviceRequest, id int64, status string, fail graph.Failure, result string, at time.Time) (question, chat int64, err error) {
	if request.Kind != "failure" || status != "succeeded" {
		return e.storeTaskAdvice(ctx, id, status, fail, result, at)
	}
	err = e.withDecisionLock(ctx, task, func() error {
		question, chat, err = e.storeTaskAdvice(ctx, id, status, fail, result, at)
		if err != nil {
			return err
		}
		_, err = e.publishDecisions(ctx, task)
		return err
	})
	return question, chat, err
}
