package engine

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
)

var errAnswerWait = errors.New("human answer wait expired")

func (e *Engine) readAnswerCandidates(ctx context.Context, tasks []graph.Task, answers map[taskKey]int64) error {
	for i, task := range tasks {
		if task.Status != graph.Paused || task.PauseReason != graph.AnswerWait {
			continue
		}
		id, err := e.deps.Store.AnswerWaitInput(ctx, ref(task))
		if err != nil {
			return err
		}
		answers[taskKey{task.GoalID, task.ID}] = id
		if id == 0 {
			tasks[i].Status = graph.Blocked
		}
	}
	return nil
}

func (e *Engine) answerSignal() <-chan struct{} {
	e.answerMu.Lock()
	defer e.answerMu.Unlock()
	return e.answerChanged
}

func (e *Engine) notifyAnswers() {
	e.answerMu.Lock()
	defer e.answerMu.Unlock()
	close(e.answerChanged)
	e.answerChanged = make(chan struct{})
}

func (e *Engine) bindAnswerWait(spec *agent.Spec, a *attemptState, q *advisorQueue) {
	join := spec.Join
	spec.WaitAnswer = func(ctx context.Context) (bool, error) {
		inputs, err := e.deps.Store.PendingTaskInputs(ctx, a.runID)
		if err != nil || len(inputs) > 0 {
			return false, err
		}
		reviewerPending := false
		for _, job := range q.jobs {
			reviewerPending = reviewerPending || !job.joined
		}
		if join != nil {
			if _, err := join(ctx); err != nil {
				return false, err
			}
		}
		inputs, err = e.deps.Store.PendingTaskInputs(ctx, a.runID)
		if err != nil || len(inputs) > 0 {
			return false, err
		}
		human, err := e.deps.Store.HasHumanQuestion(ctx, a.runID)
		if err != nil || (!human && reviewerPending) {
			return false, err
		}
		return e.waitHumanAnswer(ctx, a)
	}
}

func (e *Engine) waitHumanAnswer(ctx context.Context, a *attemptState) (bool, error) {
	wait, err := e.deps.Store.BeginAnswerWait(ctx, a.runID, e.deps.Clock.Now(), e.attemptSettings(ctx, a).Limits.HumanWait)
	if errors.Is(err, sql.ErrNoRows) {
		return false, agent.ErrAnswerRequestAbsent
	}
	if err != nil || wait.ID == 0 {
		return false, err
	}
	e.setAnswerWaiting(a, true)
	defer e.setAnswerWaiting(a, false)
	deadline, cancel := e.deps.Clock.WithTimeout(ctx, max(0, wait.Deadline.Sub(e.deps.Clock.Now())))
	defer cancel()
	for {
		changed := e.answerSignal()
		inputs, err := e.deps.Store.PendingTaskInputs(ctx, a.runID)
		if err != nil || ctx.Err() != nil {
			return false, errors.Join(err, ctx.Err())
		}
		if len(inputs) > 0 {
			return false, nil
		}
		if !e.deps.Clock.Now().Before(wait.Deadline) {
			return true, nil
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-deadline.Done():
		case <-changed:
		}
	}
}

func (e *Engine) continueAnswerWait(ctx context.Context, a *attemptState, spec agent.Spec) (bool, error) {
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	if err != nil {
		return false, err
	}
	cache, err := e.latestImplementCache(ctx, a.task, runs, a.runID)
	if err != nil {
		return false, err
	}
	join := e.startCache(ctx, cache, time.Time{})
	defer join()
	return spec.WaitAnswer(ctx)
}

func (e *Engine) setAnswerWaiting(a *attemptState, waiting bool) {
	if a.job == nil {
		return
	}
	e.stageMu.Lock()
	a.job.mu.Lock()
	a.job.answerWaiting = waiting
	a.job.mu.Unlock()
	e.stageMu.Unlock()
	if waiting {
		e.Wake()
	}
}

func (e *Engine) finishAnswerWait(parent context.Context, a *attemptState) outcome {
	ctx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(parent), 30*time.Second)
	defer cancel()
	a.result = map[string]bool{"answer_wait": true}
	if err := e.closeStage(ctx, a, &agent.RunError{Failure: string(graph.Interrupted)}, ""); err != nil {
		return outcome{err: err}
	}
	return outcome{event: graph.Event{Kind: graph.AnswerWaitExpired}}
}

// The writer checks selection again; stop can commit after this tick read it.
func (e *Engine) applyAnswerWait(ctx context.Context, task graph.Task) error {
	err := e.transition(ctx, task, graph.Event{Kind: graph.AnswerWaitExpired})
	if errors.Is(err, graph.ErrTransitionNotAllowed) {
		current, readErr := e.deps.Store.Task(ctx, ref(task))
		if readErr != nil {
			return readErr
		}
		selected, readErr := e.executionSelected(ctx, ref(task))
		if readErr != nil {
			return readErr
		}
		if !selected && current.Status == graph.Running {
			return e.transition(ctx, current, graph.Event{Kind: graph.UserStopped})
		}
	}
	return err
}
