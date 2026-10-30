package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type advisorJob struct {
	id             int64
	done           chan struct{}
	cancel         context.CancelFunc
	joined         bool
	err            error
	question, chat int64
}

type advisorQueue struct {
	engine   *Engine
	owner    attemptState
	jobs     []*advisorJob
	attached bool
}

func (e *Engine) runAdvised(ctx context.Context, a *attemptState, spec agent.Spec) (agent.Result, error) {
	if spec.Role != "implementer" {
		return agent.Run(ctx, spec)
	}
	q := e.bindAdvisors(&spec, a)
	active, err := e.deps.Store.TaskInputsActive(ctx)
	if err != nil {
		return agent.Result{}, err
	}
	if active {
		q.bindProducers(&spec)
		e.bindAnswerWait(&spec, a, q)
		spec.SubmitAnswer = func(ctx context.Context) (bool, string, error) {
			human, err := e.deps.Store.HasHumanQuestion(ctx, a.runID)
			if err != nil || !human {
				return false, "", err
			}
			expired, err := e.waitHumanAnswer(ctx, a)
			return expired, "답 또는 지시가 도착했다. 다음 요청의 Task 입력을 읽고 계속하라.", err
		}
		wait, err := e.deps.Store.TaskAnswerWait(ctx, ref(a.task))
		if err != nil {
			return agent.Result{}, err
		}
		human, err := e.deps.Store.HasHumanQuestion(ctx, a.runID)
		if err != nil {
			return agent.Result{}, err
		}
		if wait.ID != 0 && human {
			expired, err := e.continueAnswerWait(ctx, a, &spec)
			if err != nil {
				spec.Close()
				return agent.Result{}, err
			}
			if expired {
				spec.Close()
				return agent.Result{}, errAnswerWait
			}
			spec.PriorCache, err = e.priorCache(ctx, a)
			if err != nil {
				spec.Close()
				return agent.Result{}, err
			}
		}
	}
	result, err := agent.Run(ctx, spec)
	if result.Kind == "answer_wait" && err == nil {
		err = errAnswerWait
	}
	if recordErr := q.recordError(); recordErr != nil {
		err = &agent.RunError{Failure: string(graph.InternalError), Cause: errors.Join(recordErr, err)}
	}
	return result, err
}

func (e *Engine) bindAdvisors(spec *agent.Spec, a *attemptState) *advisorQueue {
	q := &advisorQueue{engine: e, owner: *a}
	spec.RequestAdvice = q.request
	join, closeRun := spec.Join, spec.Close
	spec.Join = func(ctx context.Context) (string, error) {
		var notice string
		var err error
		if join != nil {
			notice, err = join(ctx)
		}
		if err != nil {
			return notice, err
		}
		advice, err := q.join(ctx)
		return notice + advice, err
	}
	spec.Close = func() {
		q.close()
		if closeRun != nil {
			closeRun()
		}
	}
	return q
}

func (q *advisorQueue) request(ctx context.Context, request agent.AdviceRequest) (int64, error) {
	return q.requestFrom(ctx, q.owner.runID, request)
}

func (q *advisorQueue) requestFrom(ctx context.Context, parentID int64, request agent.AdviceRequest) (int64, error) {
	e := q.engine
	if request.Kind == "failure" {
		_, eligible, err := e.attemptAdviceSource(ctx, q.owner.task, parentID)
		if err != nil {
			return 0, err
		}
		if !eligible {
			return 0, fmt.Errorf("advisor source is not an attempt-ending failure")
		}
	}
	run, err := e.deps.Store.StartAdvisor(ctx, parentID, request.ID, request.Kind, request.Body, e.deps.Clock.Now())
	if err != nil {
		return 0, err
	}
	for _, job := range q.jobs {
		if job.id == run.ID {
			return run.ID, nil
		}
	}
	if run.Status != "running" {
		_, _, err := e.storeAdvisorResult(ctx, ref(q.owner.task), request, run.ID, run.Status, run.Failure, run.Result, run.Usage, run.FinishedAt)
		return run.ID, err
	}
	settings, err := e.modelSettings(ctx, "review")
	if err != nil {
		_, _, recordErr := e.finishAdvisor(ctx, ref(q.owner.task), run.ID, request, agent.Result{}, err)
		return 0, errors.Join(err, recordErr)
	}
	owner := q.owner
	owner.runID, owner.round, owner.task.Attempt = parentID, run.Round, run.Attempt
	owner.base, owner.worktree = run.BaseCommit, run.Worktree
	if request.Kind == "failure" {
		owner.feedback, err = e.attemptAdviceHistory(ctx, &owner)
		if err != nil {
			_, _, recordErr := e.finishAdvisor(ctx, ref(q.owner.task), run.ID, request, agent.Result{}, err)
			return 0, errors.Join(err, recordErr)
		}
	}
	if err := e.reviewDecisions(ctx, &owner); err != nil {
		_, _, recordErr := e.finishAdvisor(ctx, ref(q.owner.task), run.ID, request, agent.Result{}, err)
		return 0, errors.Join(err, recordErr)
	}
	child, cancel := context.WithCancel(ctx)
	job := &advisorJob{id: run.ID, done: make(chan struct{}), cancel: cancel}
	var previous <-chan struct{}
	if len(q.jobs) > 0 {
		previous = q.jobs[len(q.jobs)-1].done
	}
	spec := e.advisorSpec(child, &owner, run.ID, request, *settings)
	q.jobs = append(q.jobs, job)
	go q.run(child, job, spec, previous)
	return run.ID, nil
}

func (q *advisorQueue) run(ctx context.Context, job *advisorJob, spec agent.Spec, previous <-chan struct{}) {
	defer close(job.done)
	defer job.cancel()
	if previous != nil {
		select {
		case <-previous:
		case <-ctx.Done():
		}
	}
	var result agent.Result
	err := ctx.Err()
	if err == nil {
		result, err = agent.Run(ctx, spec)
	}
	job.question, job.chat, job.err = q.engine.finishAdvisor(ctx, ref(q.owner.task), job.id, *spec.AdviceRequest, result, err)
	if errors.Is(err, store.ErrTaskInputStopped) || err != nil && spec.AdviceRequest.Kind == "failure" && ctx.Err() != nil && failure(err) == graph.InternalError {
		job.err = errors.Join(err, job.err)
	}
	q.engine.Wake()
}

func (e *Engine) finishAdvisor(parent context.Context, task graph.TaskRef, id int64, request agent.AdviceRequest, result agent.Result, cause error) (question, chat int64, err error) {
	defer func() {
		if err != nil {
			endErr := e.closeAdvisorError(parent, id, request.ID, result, err)
			if endErr == nil && parent.Err() != nil && !errors.Is(err, store.ErrTaskInputStopped) && choiceInterrupted(parent, err) {
				err = nil
				return
			}
			err = errors.Join(err, endErr)
		}
	}()
	cause = advisorCause(parent, request, result, cause)
	if cause == nil && result.Advice.Verdict == "human" {
		data, err := json.Marshal(result.Advice)
		if err != nil {
			return 0, 0, err
		}
		question, chat, err = e.storeAdvisorResult(parent, task, request, id, "succeeded", "", string(data), store.Usage{Input: result.Usage.Input, Output: result.Usage.Output, CachedInput: result.Usage.CachedInput}, e.deps.Clock.Now())
		if e.afterAdviceResult != nil {
			e.afterAdviceResult(err)
		}
		return question, chat, err
	}
	return 0, 0, e.recordAdvisorEnd(parent, task, id, request, result, cause)
}

func advisorCause(parent context.Context, request agent.AdviceRequest, result agent.Result, cause error) error {
	if request.Kind == "failure" && cause != nil && choiceInterrupted(parent, cause) {
		cause = &agent.RunError{Failure: string(graph.Interrupted), Cause: cause}
	}
	if (result.Advice == nil || result.Advice.Verdict == "human") && parent.Err() != nil {
		if request.Kind != "failure" || cause == nil || choiceInterrupted(parent, cause) {
			cause = &agent.RunError{Failure: string(graph.Interrupted), Cause: parent.Err()}
		}
	}
	if cause == nil && result.Advice == nil {
		cause = &agent.RunError{Failure: string(graph.NoSubmit)}
	}
	return cause
}

func (e *Engine) recordAdvisorEnd(parent context.Context, task graph.TaskRef, id int64, request agent.AdviceRequest, result agent.Result, cause error) error {
	status, kind := "succeeded", graph.Failure("")
	if cause != nil {
		status, kind = "failed", failure(cause)
		if kind == graph.Interrupted {
			status = "interrupted"
		}
	}
	data, err := json.Marshal(result.Advice)
	if cause != nil {
		data, err = json.Marshal(map[string]any{"request_id": request.ID})
		if err == nil {
			data, err = withErrorField(data, cause)
		}
	}
	ctx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(parent), 30*time.Second)
	defer cancel()
	if err != nil {
		return err
	}
	_, _, err = e.storeAdvisorResult(ctx, task, request, id, status, kind, string(data), store.Usage{Input: result.Usage.Input, Output: result.Usage.Output, CachedInput: result.Usage.CachedInput}, e.deps.Clock.Now())
	return workerError(err)
}

func (q *advisorQueue) join(ctx context.Context) (string, error) {
	var notice strings.Builder
	for _, job := range q.jobs {
		select {
		case <-job.done:
		case <-ctx.Done():
			return notice.String(), ctx.Err()
		}
		if job.err != nil {
			return notice.String(), job.err
		}
		if !job.joined {
			fmt.Fprintf(&notice, "검토자 자식 run %d 판단이 저장되었다. Task 입력의 답·지시를 확인한다.\n", job.id)
			if job.question != 0 {
				fmt.Fprintf(&notice, "사람 질문 seq %d · 대화 %d에 게시했다.\n", job.question, job.chat)
			}
			job.joined = true
		}
	}
	return notice.String(), ctx.Err()
}

func (q *advisorQueue) close() {
	for _, job := range q.jobs {
		job.cancel()
	}
	for _, job := range q.jobs {
		<-job.done
	}
}

func (q *advisorQueue) recordError() error {
	var err error
	for _, job := range q.jobs {
		err = errors.Join(err, job.err)
	}
	return err
}
