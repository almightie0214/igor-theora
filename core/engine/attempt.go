package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type attemptState struct {
	task                                      graph.Task
	worktree, branch, base, candidate, merged string
	round                                     int
	packet                                    agent.PacketInput
	conversation                              *agent.Conversation
	submit                                    *agent.Submit
	findings                                  []agent.Finding
	reviewDispositions                        []agent.Disposition
	feedback, gateOutput, question            string
	runID                                     int64
	stage                                     string
	result                                    any
	usage                                     store.Usage
	dirtyExpired                              bool
	continuedFrom                             int64
	spentTokens                               int
	spentDuration                             time.Duration
	packetContext                             string
	fromReview                                bool
}

func (e *Engine) attempt(ctx context.Context, task graph.Task, prior *attemptState) outcome {
	path, branch := e.taskTree(task, task.Attempt)
	a := &attemptState{task: task, round: 1, worktree: path, branch: branch}
	var err error
	if prior != nil {
		a = prior
	} else {
		err = e.stage(ctx, a, "prepare", func() error { return e.prepare(ctx, a) })
	}
	if err == nil {
		err = e.rounds(ctx, a)
	}
	if err == nil {
		err = e.stage(ctx, a, "merge", func() error { return e.merge(ctx, a) })
	}
	if err == nil {
		err = e.finish(ctx, a)
	}
	if a.merged != "" {
		return outcome{event: graph.Event{Kind: graph.AttemptMerged, Commit: a.merged}, err: err}
	}
	if err == nil {
		return outcome{event: graph.Event{Kind: graph.AttemptMerged, Commit: a.merged}}
	}
	if ctx.Err() != nil {
		err = &agent.RunError{Failure: string(graph.Interrupted), Cause: ctx.Err()}
	}
	return e.fail(ctx, a, err)
}

func (e *Engine) taskTree(task graph.Task, attempt int) (string, string) {
	name := fmt.Sprintf("%s--%s--a%d", task.GoalID, task.ID, attempt)
	path := filepath.Join(e.deps.ProjectPath, ".theora", "worktrees", name)
	branch := fmt.Sprintf("theora/%s/%s/a%d", task.GoalID, task.ID, attempt)
	return path, branch
}

func (e *Engine) rounds(ctx context.Context, a *attemptState) error {
	fromReview := a.fromReview
	for {
		if err := e.stage(ctx, a, "implement", func() error { return e.implement(ctx, a) }); err != nil {
			return err
		}
		previous := a.candidate
		if err := e.stage(ctx, a, "capture", func() error { return e.capture(ctx, a) }); err != nil {
			return err
		}
		var err error
		// An unchanged review fix returns directly to review; changed candidates
		// and gate fixes must run the gate before review.
		if !fromReview || a.candidate != previous {
			err = e.stage(ctx, a, "gate", func() error { return e.gate(ctx, a, a.worktree, a.base, false) })
		}
		if err == nil {
			err = e.stage(ctx, a, "review", func() error { return e.review(ctx, a) })
		}
		if err == nil {
			return nil
		}
		kind := failure(err)
		if (kind != graph.GateFailed && kind != graph.ReviewRejected) || a.round >= e.deps.Limits.MaxFixRounds {
			return err
		}
		if closeErr := e.closeStage(ctx, a, err, ""); closeErr != nil {
			return closeErr
		}
		a.round++
		a.continuedFrom, a.spentTokens, a.spentDuration = 0, 0, 0
		fromReview = kind == graph.ReviewRejected
		if kind == graph.GateFailed {
			if len(a.findings) > 0 && len(a.submit.Dispositions) > 0 {
				a.reviewDispositions = append([]agent.Disposition(nil), a.submit.Dispositions...)
			}
			a.packet.PriorFindings, a.packet.Dispositions = nil, nil
			a.feedback = agent.BuildRoundMessage(a.round, a.gateOutput, nil)
		} else {
			a.feedback = agent.BuildRoundMessage(a.round, "", a.findings)
		}
	}
}

func (e *Engine) stage(ctx context.Context, a *attemptState, stage string, execute func() error) error {
	a.stage, a.result, a.usage = stage, nil, store.Usage{}
	id, err := e.deps.Store.StartRun(ctx, store.Run{GoalID: a.task.GoalID, TaskID: a.task.ID,
		Attempt: a.task.Attempt, Round: a.round, Stage: stage, StartedAt: e.deps.Clock.Now(),
		Worktree: a.worktree, BaseCommit: a.base, CandidateCommit: a.candidate})
	if err != nil {
		return err
	}
	a.runID = id
	e.deps.Logger.Info("stage started", "task", a.task.GoalID+"/"+a.task.ID, "run", id, "stage", stage)
	if err := execute(); err != nil {
		return err
	}
	writeCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	return e.closeStage(writeCtx, a, nil, "")
}

func (e *Engine) closeStage(ctx context.Context, a *attemptState, cause error, patch string) error {
	if a.runID == 0 {
		return nil
	}
	data, err := json.Marshal(a.result)
	if err != nil {
		return fmt.Errorf("encode stage result: %w", err)
	}
	if a.stage == "implement" && a.continuedFrom != 0 {
		data, err = stageContinuation(data, a.continuedFrom)
		if err != nil {
			return err
		}
	}
	if patch != "" {
		var value map[string]json.RawMessage
		if err := json.Unmarshal(data, &value); err != nil {
			return err
		}
		if value == nil {
			value = make(map[string]json.RawMessage)
		}
		value["salvage_patch"], err = json.Marshal(patch)
		if err != nil {
			return err
		}
		data, err = json.Marshal(value)
		if err != nil {
			return err
		}
	}
	status, kind := "succeeded", graph.Failure("")
	if cause != nil {
		status, kind = "failed", failure(cause)
		if kind == graph.Interrupted {
			status = "interrupted"
		}
	}
	if err := e.deps.Store.FinishRun(ctx, a.runID, status, kind, string(data), a.usage, e.deps.Clock.Now()); err != nil {
		return err
	}
	a.runID = 0
	return nil
}

// failure is the single translation from component errors to graph failure enums.
func failure(err error) graph.Failure {
	var run *agent.RunError
	var conflict *gitops.ErrMergeConflict
	var moved *gitops.ErrBranchMoved
	switch {
	case errors.As(err, &run):
		return graph.Failure(run.Failure)
	case errors.Is(err, context.Canceled):
		return graph.Interrupted
	case errors.Is(err, gitops.ErrNothingToCommit):
		return graph.EmptyCandidate
	case errors.As(err, &conflict):
		return graph.MergeConflict
	case errors.As(err, &moved):
		return graph.MergeRaced
	default:
		return graph.InternalError
	}
}

func (e *Engine) fail(parent context.Context, a *attemptState, cause error) outcome {
	ctx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(parent), 30*time.Second)
	defer cancel()
	kind := failure(cause)
	failedRun := a.runID
	event := graph.Event{Kind: graph.AttemptFailed, Failure: kind, MaxAttempts: e.deps.Limits.MaxAttempts, Question: a.question}
	if a.dirtyExpired {
		event = graph.Event{Kind: graph.DirtyWaitExceeded}
	}
	tr, err := graph.Next(a.task, event)
	if err != nil {
		return outcome{err: err}
	}
	patch := ""
	// Interrupted work stays available for startup continuation, without repair carry.
	if kind != graph.Interrupted {
		patch, err = e.salvage(ctx, a)
	}
	err = errors.Join(err, e.closeStage(ctx, a, cause, patch))
	if err == nil && tr.To != graph.Blocked && kind != graph.Interrupted {
		err = e.removeTaskTree(ctx, a.worktree, a.branch)
	}
	if kind == graph.ProviderRejected {
		e.providerMu.Lock()
		e.pauseAuth(a.task.GoalID+"/"+a.task.ID, failedRun, a.stage, cause)
		e.providerMu.Unlock()
	}
	return outcome{event: event, err: err}
}

func (e *Engine) finish(ctx context.Context, a *attemptState) error {
	// advance confirmed the ref while holding the merge mutex. Another task
	// may legitimately advance it again before this task's cleanup finishes.
	cleanup, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	return e.removeTaskTree(cleanup, a.worktree, a.branch)
}
