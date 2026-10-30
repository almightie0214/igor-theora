package engine

import (
	"context"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func stopAtAdviceClock(f *fixture) (*adviceCutClock, <-chan error) {
	stopped := make(chan error, 1)
	clock := &adviceCutClock{Clock: f.clock, target: 1}
	clock.cut = func() {
		control, err := f.db.ExecutionControl(f.ctx)
		if err == nil {
			_, err = f.db.SelectExecution(f.ctx, store.ExecutionRequest{Action: "stop", Scope: "task", Target: "g1/t1", ExpectedGeneration: control.Generation})
		}
		stopped <- err
	}
	f.e.deps.Clock = clock
	return clock, stopped
}

func checkAttemptReturnBeginWaitStop(t *testing.T) {
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"one"}}, {ID: "t2", Touches: []string{"two"}}}, nil)
	a, source := returnSource(t, f)
	_, err := f.db.RecordAttemptAdvice(f.ctx, ref(a.task), source, f.clock.Now())
	designOK(t, err)
	returnReader(t, f)
	before, err := f.db.Events(f.ctx, source)
	designOK(t, err)
	clock, stopped := stopAtAdviceClock(f)
	posted := make(chan error, 1)
	f.e.afterAdviceResult = func(err error) { posted <- err; clock.armed.Store(true) }
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		return response(attemptAdviceReply(flowRequestID(req), "human")), nil
	})
	designOK(t, f.e.start(f.ctx, ref(a.task)))
	job := f.e.active[taskKey{"g1", "t1"}]
	designOK(t, awaitSignal(t, f.waitCtx, posted))
	designOK(t, awaitSignal(t, f.waitCtx, stopped))
	awaitAttempt(f, job)
	if job.userStop {
		t.Fatal("management canceled before wait writer saw stop")
	}
	f.e.afterAdviceResult = nil
	f.tick()
	if task := f.task("t1"); task.Status != graph.Paused || task.PauseReason != graph.UserStop || task.Attempt != 1 {
		t.Fatal(task)
	}
	f.until(func() bool { return f.task("t2").Status == graph.Done })
	after, err := f.db.Events(f.ctx, source)
	designOK(t, err)
	questions, err := f.db.HumanQuestions(f.ctx, ref(a.task))
	designOK(t, err)
	wait, err := f.db.TaskAnswerWait(f.ctx, ref(a.task))
	designOK(t, err)
	if !reflect.DeepEqual(before, after) || len(questions) != 1 || wait.ID != 0 {
		t.Fatal("wait stop lost source/question or created a wait", after, questions, wait)
	}
	if f.provider.count("t1/reviewer") != 1 || f.provider.count("t1/implementer") != 0 {
		t.Fatal("wait stop dispatched new work")
	}
}

func checkAttemptReturnQueueStop(t *testing.T) {
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"one"}}, {ID: "t2", Touches: []string{"two"}}}, nil)
	a, source := returnSource(t, f)
	designOK(t, f.e.transition(f.ctx, a.task, graph.Event{Kind: graph.AttemptFailed, Failure: graph.EmptyCandidate, MaxAttempts: 1}))
	returnReader(t, f)
	scopeSQL(t, f, `UPDATE run_control SET attempt_choices_active=1 WHERE id=1`)
	before, err := f.db.Events(f.ctx, source)
	designOK(t, err)
	clock, stopped := stopAtAdviceClock(f)
	clock.armed.Store(true)
	designOK(t, f.e.schedule(f.ctx))
	designOK(t, awaitSignal(t, f.waitCtx, stopped))
	if task := f.task("t1"); task.Status != graph.Blocked || task.Attempt != 1 || task.BlockedReason != string(graph.EmptyCandidate) {
		t.Fatal(task)
	}
	f.until(func() bool { return f.task("t2").Status == graph.Done })
	after, err := f.db.Events(f.ctx, source)
	designOK(t, err)
	children, err := f.db.LaneRuns(f.ctx, source)
	designOK(t, err)
	if !reflect.DeepEqual(before, after) || len(children) != 0 || f.provider.count("t1/reviewer") != 0 || f.provider.count("t1/implementer") != 0 {
		t.Fatal("queue stop changed source or dispatched work", after, children)
	}
	state, err := f.db.TaskExecution(f.ctx, ref(a.task))
	designOK(t, err)
	if state.Selected {
		t.Fatal("queue reselected stopped Task")
	}
}
