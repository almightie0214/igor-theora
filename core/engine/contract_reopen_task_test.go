package engine

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"testing/synctest"
)

func TestTaskReopen(t *testing.T) {
	t.Parallel()
	for _, pending := range []bool{false, true} {
		name := "ready"
		if pending {
			name = "pending"
		}
		t.Run(name, parallelFixtureBubble(func(t *testing.T) {

			checkReopenAdmission(t, pending)
		}))
	}
	t.Run("stale failure judgment", checkReopenJudgment)
	t.Run("fresh conversation with carried tree", checkReopenTalkScope)
	t.Run("old model plan", checkReopenModelPlan)
	t.Run("model basis", checkReopenModelBasis)
	t.Run("cache scope", checkReopenCacheScope)
	t.Run("round scope", checkReopenRoundScope)
	t.Run("submit scope", checkReopenSubmitScope)
}

func checkReopenAdmission(t *testing.T, pending bool) {
	tasks := controlTasks("T-1", "T-2")
	var edges []graph.Edge
	if pending {
		tasks = append(tasks, controlTasks("T-3")...)
		edges = []graph.Edge{{From: "T-3", To: "T-1"}}
	}
	f := newFixture(t, tasks, edges)
	f.transition("T-1", graph.Event{Kind: graph.Close, Reason: "not needed"})
	// Closed rows written before selection cleanup can retain their old selection.
	executionSQL(t, f, "UPDATE tasks SET execution_selected=1 WHERE goal_id='G-1' AND id='T-1'")
	before, err := f.db.ExecutionControl(f.ctx)
	designOK(t, err)
	designOK(t, f.db.Reopen(f.ctx, ref(f.task("T-1")), "human"))
	turnOpenAgain(t, f)
	f.e = New(f.deps)
	designOK(t, f.e.Reset(f.ctx))
	want := graph.ReadyStatus
	if pending {
		want = graph.Pending
	}
	if task := f.task("T-1"); task.Status != want || task.Attempt != 0 {
		t.Fatal("reopen lost dependency state", task)
	}
	state, err := f.db.TaskExecution(f.ctx, ref(f.task("T-1")))
	designOK(t, err)
	if state.Selected || state.Generation != before.Generation+1 {
		t.Fatal("reopen retained old execution authority", state, before)
	}
	other, releaseOther := holdVacant(f, "T-2")
	prep, releasePrep := holdControlTask(f, "T-3")
	seen := make(chan codex.Request, 1)
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		seen <- req
		return writeSubmit("t1.txt", "reopened\n"), nil
	})
	f.e.Wake()
	f.tick()
	otherCtx := awaitSignal(t, f.waitCtx, other)
	if pending {
		awaitSignal(t, f.waitCtx, prep)
		job := f.e.active[taskKey{"G-1", "T-3"}]
		releasePrep <- struct{}{}
		awaitAttempt(f, job)
		f.tick()
		if f.task("T-3").Status != graph.Done {
			t.Fatal("prerequisite did not complete", f.task("T-3"))
		}
		f.tick()
	}
	checkReopenIdle(t, f)
	checkVacantWorker(t, f, "G-1", "T-2", otherCtx)
	_, err = f.db.SelectExecution(f.ctx, store.ExecutionRequest{Scope: "task", Action: "start", Target: "G-1/T-1", ExpectedGeneration: before.Generation})
	if !errors.Is(err, store.ErrExecutionGeneration) {
		t.Fatal("stale start was accepted", err)
	}
	f.tick()
	checkReopenIdle(t, f)
	selectExecution(t, f, "task", "start", "G-1/T-1")
	f.tick()
	req := awaitSignal(t, f.waitCtx, seen)
	if !strings.Contains(req.CacheKey, "G-1/T-1/a1/") || packetValue(req.Items[0].Text, "ID: ") != "T-1" {
		t.Fatal("fresh start did not make a new first attempt", req)
	}
	f.until(func() bool { return f.task("T-1").Status == graph.Done })
	checkVacantWorker(t, f, "G-1", "T-2", otherCtx)
	releaseOther <- struct{}{}
	f.done()
}

func checkReopenIdle(t *testing.T, f *fixture) {
	state, err := f.db.TaskExecution(f.ctx, ref(f.task("T-1")))
	designOK(t, err)
	task := f.task("T-1")
	if state.Selected || task.Attempt != 0 || (task.Status != graph.ReadyStatus && task.Status != graph.Pending) || len(f.runs("T-1")) != 0 || f.provider.count("T-1/implementer") != 0 {
		t.Fatal("wake, reset or dependency completion admitted reopened task", state, f.task("T-1"), f.runs("T-1"))
	}
}

func checkReopenJudgment(t *testing.T) { synctest.Test(t, bubblecheckReopenJudgment) }

func bubblecheckReopenJudgment(t *testing.T) {
	f := newFixture(t, controlTasks("T-1", "T-2"), nil)
	f.write(".theora/roles/advisor/agent.md", strings.Repeat("Write only the smaller prerequisite tasks. ", 110))
	f.write(".theora/roles/advisor/tools.md", "Read only; end with submit_advice.")
	a, source := returnSource(t, f)
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		return response(attemptAdviceReply(flowRequestID(req), "split")), nil
	})
	if _, err := f.e.attemptAdvice(f.ctx, a, source); err != nil {
		t.Fatal(err)
	}
	decisions, err := f.db.Decisions(f.ctx, ref(a.task))
	if err != nil || len(decisions) != 1 {
		t.Fatal("missing saved split decision", decisions, err)
	}
	old, err := f.e.resume(f.ctx, a.task)
	designOK(t, err)
	if old == nil {
		t.Fatal("missing saved judgment")
	}
	f.transition("T-1", graph.Event{Kind: graph.UserStopped})
	f.transition("T-1", graph.Event{Kind: graph.Close, Reason: "reconsider"})
	designOK(t, f.db.Reopen(f.ctx, ref(f.task("T-1")), "human"))
	before := f.provider.requestCount()
	out := f.e.returnAttempt(f.ctx, old)
	if out.err == nil && out.event.Failure != graph.Interrupted {
		t.Fatal("old judgment retained authority after reopen", out)
	}
	if err := f.e.applyAttemptSplit(f.ctx, ref(f.task("T-1")), source, decisions[0].Seq); err == nil {
		t.Fatal("confirmed old judgment applied after reopen")
	}
	if f.provider.requestCount() != before || f.task("T-1").Attempt != 0 {
		t.Fatal("stale judgment dispatched or advanced attempt")
	}
	returnReader(t, f)
	other, releaseOther := holdVacant(f, "T-2")
	f.e.Wake()
	f.tick()
	otherCtx := awaitSignal(t, f.waitCtx, other)
	if f.provider.count("T-1/implementer") != 0 || f.provider.count("T-1/reviewer") != 1 {
		t.Fatal("reset dispatched old judgment or implementation")
	}
	selectExecution(t, f, "task", "start", "G-1/T-1")
	out = f.e.returnAttempt(f.ctx, old)
	if out.err == nil {
		t.Fatal("fresh start renewed old judgment authority", out)
	}
	seen := make(chan codex.Request, 1)
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		seen <- req
		return writeSubmit("t1.txt", "fresh after close\n"), nil
	})
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if flowRequestID(req) != 0 {
			t.Error("new start reused closed attempt judgment")
		}
		return passPacketReview(req), nil
	})
	f.tick()
	req := awaitSignal(t, f.waitCtx, seen)
	if !strings.Contains(req.CacheKey, "G-1/T-1/a1/") {
		t.Fatal("reopened task reused old execution", req)
	}
	f.until(func() bool { return f.task("T-1").Status == graph.Done })
	checkVacantWorker(t, f, "G-1", "T-2", otherCtx)
	if countAttemptAdvice(t, f, source, true) != 0 {
		t.Fatal("old failure choice was applied")
	}
	releaseOther <- struct{}{}
	f.done()
}
