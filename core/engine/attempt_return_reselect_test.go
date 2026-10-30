package engine

import (
	"context"
	"fmt"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func checkAttemptReturnReselect(t *testing.T) {
	for _, entry := range []string{"entry", "request gap", "human"} {
		t.Run(entry, func(t *testing.T) { checkChoiceReselectRow(t, entry) })
	}
}

func checkChoiceReselectRow(t *testing.T, entry string) {
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"one"}}, {ID: "t2", Touches: []string{"two"}}}, nil)
	a, source := returnSource(t, f)
	if entry == "request gap" {
		scopeSQL(t, f, "UPDATE run_control SET attempt_choices_active=1 WHERE id=1")
	} else {
		_, err := f.db.RecordAttemptAdvice(f.ctx, ref(a.task), source, f.clock.Now())
		designOK(t, err)
	}
	returnReader(t, f)
	entered, release := make(chan struct{}, 4), make(chan struct{})
	if entry == "human" {
		f.e.afterAnswerJoin = func() {
			select {
			case entered <- struct{}{}:
			default:
			}
		}
		f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
			return response(attemptAdviceReply(flowRequestID(req), "human")), nil
		})
	} else {
		f.e.beforeAttempt = func() {
			entered <- struct{}{}
			select {
			case <-release:
			case <-f.waitCtx.Done():
			}
		}
	}
	designOK(t, f.e.start(f.ctx, ref(a.task)))
	old := f.e.active[taskKey{"g1", "t1"}]
	awaitSignal(t, f.waitCtx, entered)
	wait, err := f.db.TaskAnswerWait(f.ctx, ref(a.task))
	designOK(t, err)
	selectReturnTask(t, f, "stop")
	f.e.Wake()
	if entry != "human" {
		close(release)
	}
	out := awaitSignal(t, f.waitCtx, old.done)
	old.done <- out
	if old.userStop || out.err != nil || out.event.Failure != graph.Interrupted {
		t.Fatal("worker did not finish normal interruption before management", out, old.userStop)
	}
	if entry == "request gap" {
		events, err := f.db.Events(f.ctx, source)
		designOK(t, err)
		if countAttemptNotes(events, "attempt_advice") != 0 {
			t.Fatal("fixture did not stop before its first request", events)
		}
	}
	f.e.beforeAttempt = nil
	selectReturnTask(t, f, "start")
	state, err := f.db.TaskExecution(f.ctx, ref(a.task))
	designOK(t, err)
	continueEntered, finish := make(chan codex.Request, 1), make(chan struct{})
	f.provider.set("t1/reviewer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		continueEntered <- req
		select {
		case <-finish:
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
		return response(attemptAdviceReply(flowRequestID(req), "continue")), nil
	})
	f.tick()
	next := f.e.active[taskKey{"g1", "t1"}]
	if next == nil || next == old || next.state.choiceSource != source || next.state.choiceGeneration != state.Generation {
		t.Fatal("new start did not admit the same source with current authority", next)
	}
	checkReselectedChoice(t, f, source, entry, wait, entered, continueEntered)
	close(finish)
	awaitAttempt(f, next)
	designOK(t, f.e.collect(f.ctx))
	checkReselectedApplication(t, f, source, entry)
}

func checkReselectedChoice(t *testing.T, f *fixture, source int64, entry string, wait store.AnswerWait, entered <-chan struct{}, requests <-chan codex.Request) {
	if entry == "human" {
		awaitSignal(t, f.waitCtx, entered)
		again, err := f.db.TaskAnswerWait(f.ctx, ref(f.task("t1")))
		designOK(t, err)
		if wait.ID == 0 || again != wait || f.provider.count("t1/reviewer") != 1 {
			t.Fatal("reselection replaced the original human question or deadline", wait, again)
		}
	}
	f.until(func() bool { return f.task("t2").Status == graph.Done })
	if entry == "human" {
		designOK(t, f.db.Tell(f.ctx, ref(f.task("t1")), "keep the original result", "human"))
		f.e.Wake()
	}
	req := awaitSignal(t, f.waitCtx, requests)
	requireText(t, requestText(req), "Parent run: "+fmt.Sprint(source), "Kind: failure")
	if entry == "human" {
		requireText(t, requestText(req), "keep the original result")
	}
	if f.task("t1").Attempt != 1 || f.provider.count("t1/implementer") != 0 {
		t.Fatal("reselection bypassed failure judgment")
	}
}

func checkReselectedApplication(t *testing.T, f *fixture, source int64, entry string) {
	if task := f.task("t1"); task.Attempt != 2 || task.Status != graph.ReadyStatus {
		t.Fatal("same source did not apply exactly once", task)
	}
	returnReader(t, f)
	events, err := f.db.Events(f.ctx, source)
	designOK(t, err)
	if countAttemptNotes(events, "attempt_applied") != 1 {
		t.Fatal("reselection duplicated application", events)
	}
	decisions, err := f.db.Decisions(f.ctx, ref(f.task("t1")))
	designOK(t, err)
	want := 1
	if entry == "human" {
		want = 2
	}
	if len(decisions) != want || f.provider.count("t1/reviewer") != want || f.provider.count("t1/implementer") != 0 {
		t.Fatal("reselection duplicated decisions or implementation", decisions)
	}
	pending, err := f.db.PendingAttemptChoice(f.ctx, ref(f.task("t1")))
	designOK(t, err)
	if pending != 0 || countAttemptNotes(events, "model_cycle") > 1 {
		t.Fatal("applied source remained pending or repeated its first cycle", pending, events)
	}
}
