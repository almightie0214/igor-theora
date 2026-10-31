package engine

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func returnSource(t *testing.T, f *fixture) (*attemptState, int64) {
	f.write(".theora/roles/advisor/agent.md", strings.Repeat("Read only, keep the original result. ", 120))
	f.write(".theora/roles/advisor/tools.md", "Read only; end with submit_advice.")
	f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	a := f.e.newAttempt(f.task("t1"), nil)
	designOK(t, f.e.stage(f.ctx, a, "prepare", func() error { return f.e.prepare(f.ctx, a) }))
	designOK(t, f.e.openStage(f.ctx, a, "capture"))
	source := a.runID
	designOK(t, f.db.FinishRun(f.ctx, source, "failed", graph.EmptyCandidate, `{}`, store.Usage{}, f.clock.Now()))
	return a, source
}

func checkAttemptReturnCompare(t *testing.T) {
	f := newCompareFixture(t, "t1")
	a, source := returnSource(t, f)
	designOK(t, f.e.Reset(f.ctx))
	before := a.task.Compare
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		return response(attemptAdviceReply(flowRequestID(req), "continue")), nil
	})
	a.choiceSource = source
	out := f.e.returnAttempt(f.ctx, a)
	designOK(t, out.err)
	if !out.choice || f.task("t1").Compare != before || f.task("t1").Attempt != 2 {
		t.Fatal(out, f.task("t1"))
	}
	activationReader(t, f)
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		return passPacketReview(req), nil
	})
	seen := make(chan codex.Request, 1)
	f.provider.set("t1/arm-a", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		seen <- req
		return writeSubmit("t1.txt", "new answer"), nil
	})
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	out = f.e.attempt(f.ctx, f.task("t1"), nil)
	if out.err != nil || out.event.Kind != graph.ReviewPassed {
		t.Fatal(out)
	}
	req := awaitSignal(t, f.waitCtx, seen)
	if req.Model != "arm-a" || !strings.Contains(req.CacheKey, "a2") || strings.Contains(requestText(req), "# Restart") {
		t.Fatal("compare lost fixed fresh attempt", req)
	}
	designOK(t, f.e.applyCompleted(f.ctx, f.task("t1"), out))
	returnReader(t, f)
	if task := f.task("t1"); task.Compare != before || task.Status != graph.Done || task.Attempt != 2 {
		t.Fatal("new initialization changed completed fixed comparison", task)
	}
	cycles, err := f.db.ModelCycles(f.ctx)
	designOK(t, err)
	if len(cycles) != 0 {
		t.Fatal("compare cycled", cycles)
	}
}

func checkAttemptReturnBlocked(t *testing.T) {
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"one"}}, {ID: "t2", Touches: []string{"two"}}}, nil)
	a, _ := returnSource(t, f)
	f.transition("t1", graph.Event{Kind: graph.AttemptFailed, Failure: graph.EmptyCandidate})
	designOK(t, f.e.Reset(f.ctx))
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if flowRequestID(req) == 0 {
			return passPacketReview(req), nil
		}
		return response(attemptAdviceReply(flowRequestID(req), "continue")), nil
	})
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if !strings.Contains(req.CacheKey, "a2") {
			t.Error("past failure ran old implementation")
		}
		return writeSubmit("t1.txt", "fresh"), nil
	})
	returnReader(t, f)
	f.until(func() bool {
		task := f.task("t1")
		if task.Status == graph.Running && f.e.active[taskKey{"g1", "t1"}] == nil && f.e.continued[taskKey{"g1", "t1"}] == nil {
			t.Fatalf("orphaned judgment: %+v\n%s", task, f.log.String())
		}
		return task.Status == graph.Done && f.task("t2").Status == graph.Done
	})
	if f.task("t1").Attempt != a.task.Attempt+1 || f.provider.count("t1/reviewer") != 2 {
		t.Fatal("past failure was retried or rejudged", f.task("t1"))
	}
}

func checkAttemptReturnPastRound(t *testing.T, stage string) {
	f, _, source := attemptRoundSource(t, stage, 1)
	scopeSQL(t, f, `UPDATE runs SET result=json_remove(result,'$.attempt_end') WHERE id=?`, source.ID)
	f.transition("t1", graph.Event{Kind: graph.AttemptFailed, Failure: source.Failure})
	selectReturnTask(t, f, "stop")
	f.deps.Limits.MaxFixRounds = 3
	returnReader(t, f)
	before := f.provider.count("t1/reviewer")
	f.tick()
	if f.task("t1").Status != graph.Blocked || f.provider.count("t1/reviewer") != before {
		t.Fatal("initialization selected past failure")
	}
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if id := flowRequestID(req); id != 0 {
			requireText(t, requestText(req), "Parent run: "+fmt.Sprint(source.ID), string(source.Failure))
			return response(attemptAdviceReply(id, "continue")), nil
		}
		return passPacketReview(req), nil
	})
	if stage == "gate" {
		f.setGate(gateArgs("pass"))
	}
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return writeSubmit("t1.txt", "new approach"), nil
	})
	selectReturnTask(t, f, "start")
	f.tick()
	job := f.e.active[taskKey{"g1", "t1"}]
	if job == nil {
		t.Fatal("past terminal source did not enter judgment", f.task("t1"), f.log.String())
	}
	awaitAttempt(f, job)
	designOK(t, f.e.collect(f.ctx))
	if task := f.task("t1"); task.Status != graph.ReadyStatus || task.Attempt != source.Attempt+1 {
		t.Fatal("past terminal source did not continue once", task, f.log.String())
	}
	checkActivationSource(t, f, source.ID)
	returnReader(t, f)
	f.done()
	checkActivationSource(t, f, source.ID)
	if f.task("t1").Attempt != source.Attempt+1 {
		t.Fatal("reopening reapplied the old source")
	}
}

func checkAttemptReturnIsolation(t *testing.T) {
	for _, state := range []graph.Status{graph.Running, graph.ReadyStatus, graph.Paused} {
		t.Run(string(state), func(t *testing.T) { checkChoiceIsolationRow(t, state) })
	}
}

func checkChoiceIsolationRow(t *testing.T, state graph.Status) {
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"one"}}, {ID: "t2", Touches: []string{"two"}}}, nil)
	f.deps.Limits.MaxParallelTasks, f.e.deps.Limits.MaxParallelTasks = 1, 1
	_, source := returnSource(t, f)
	designOK(t, f.db.AppendEvent(f.ctx, source, "note", `{"attempt_advice":42}`, f.clock.Now()))
	if state != graph.Running {
		scopeSQL(t, f, "UPDATE tasks SET status=?,pause_reason=CASE WHEN ?='paused' THEN 'user_stop' ELSE '' END WHERE goal_id='g1' AND id='t1'", state, state)
	}
	returnReader(t, f)
	f.until(func() bool { return f.task("t2").Status == graph.Done })
	if f.task("t1").Status != state || f.provider.count("t1/implementer") != 0 || f.provider.count("t1/reviewer") != 0 {
		t.Fatal("broken choice bypassed or blocked independent task")
	}
}
