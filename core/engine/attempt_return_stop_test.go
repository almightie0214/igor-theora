package engine

import (
	"context"
	"errors"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func checkAttemptReturnStop(t *testing.T) {
	for _, entry := range []string{"entry", "human"} {
		t.Run(entry, func(t *testing.T) { checkChoiceStopRow(t, entry) })
	}
	for _, row := range []struct {
		name     string
		record   error
		canceled bool
	}{
		{"stop with record error", errors.New("choice record failed"), false},
		{"stop with independent write interrupt", workerError(tickDBError(9)), true},
	} {
		t.Run(row.name, func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			ctx := f.ctx
			if row.canceled {
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			stopped := &agent.RunError{Failure: string(graph.Interrupted), Cause: store.ErrTaskInputStopped}
			combined := errors.Join(stopped, row.record)
			out := f.e.choiceOutcome(ctx, combined)
			if out.err != combined || !errors.Is(out.err, row.record) || out.event.Failure == graph.Interrupted {
				t.Fatal("stop hid actual record error", out)
			}
		})
	}
}

func checkChoiceStopRow(t *testing.T, entry string) {
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"one"}}, {ID: "t2", Touches: []string{"two"}}}, nil)
	a, source := returnSource(t, f)
	_, err := f.db.RecordAttemptAdvice(f.ctx, ref(a.task), source, f.clock.Now())
	designOK(t, err)
	returnReader(t, f)
	entered, release := make(chan struct{}, 4), make(chan struct{})
	if entry == "entry" {
		f.e.beforeAttempt = func() {
			entered <- struct{}{}
			select {
			case <-release:
			case <-f.waitCtx.Done():
			}
		}
	} else {
		f.e.afterAnswerJoin = func() { entered <- struct{}{} }
		f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
			return response(attemptAdviceReply(flowRequestID(req), "human")), nil
		})
	}
	designOK(t, f.e.start(f.ctx, ref(a.task)))
	job := f.e.active[taskKey{"g1", "t1"}]
	awaitSignal(t, f.waitCtx, entered)
	var wait store.AnswerWait
	if entry == "human" {
		wait, err = f.db.TaskAnswerWait(f.ctx, ref(a.task))
		designOK(t, err)
	}
	selectReturnTask(t, f, "stop")
	f.e.Wake()
	if entry == "entry" {
		close(release)
	}
	awaitAttempt(f, job)
	if job.userStop {
		t.Fatal("management stop ran before the worker observed deselection")
	}
	f.e.beforeAttempt = nil
	f.tick()
	if task := f.task("t1"); task.Status != graph.Paused || task.PauseReason != graph.UserStop || task.Attempt != 1 {
		t.Fatal("normal stop was not collected as paused", task)
	}
	f.until(func() bool { return f.task("t2").Status == graph.Done })
	if entry == "human" {
		again, err := f.db.TaskAnswerWait(f.ctx, ref(a.task))
		designOK(t, err)
		if again != wait || wait.ID == 0 || f.provider.count("t1/reviewer") != 1 {
			t.Fatal("stop changed the question or deadline", again, wait)
		}
	}
	events, err := f.db.Events(f.ctx, source)
	designOK(t, err)
	if countAttemptNotes(events, "attempt_applied") != 0 || f.provider.count("t1/implementer") != 0 {
		t.Fatal("stop applied or dispatched failure choice")
	}
	children, err := f.db.OpenLaneRuns(f.ctx, []int64{source})
	designOK(t, err)
	if len(children) != 0 {
		t.Fatal("stop left a child open", children)
	}
}
