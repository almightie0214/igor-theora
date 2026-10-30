package engine

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func checkBlockedInputAction(t *testing.T, boundary string) {
	f, blocking := blockedFixture(t, false)
	inboxMaestro(f, "t1", `{"action":"escalate","to":"human","reason":"Choose an approach"}`)
	tellTaskInput(t, f, "finish safely")
	run, input := bindBlockedInput(t, f, blocking)
	a := maestroActions{ctx: f.ctx, engine: f.e, task: ref(f.task("t1")), runID: run, inputID: input}
	a = prepareBlockedAction(t, f, a, blocking, boundary)
	if boundary == "cause changed" || boundary == "closed" {
		checkStaleBlockedAction(t, f, a)
		return
	}
	if err := a.Retry("Different approach"); err != nil {
		t.Fatal(err)
	}
	if boundary == "after action" {
		if err := a.Retry("Different approach"); err != nil {
			t.Fatal("committed action was not idempotent", err)
		}
		state := &attemptState{task: f.task("t1"), runID: a.runID, stage: "maestro"}
		if err := f.e.finishBlockedInput(f.ctx, state, a.inputID, context.Canceled); err != nil {
			t.Fatal("committed action lost on cancellation", err)
		}
	}
	p, d := blockedInputPositions(t, f)
	if p != a.runID || d != 0 {
		t.Fatalf("action/delivery not independent %d %d", p, d)
	}
	checkBlockedActionReset(t, f, boundary)
}

func prepareBlockedAction(t *testing.T, f *fixture, a maestroActions, blocking int64, boundary string) maestroActions {
	switch boundary {
	case "before action":
		checkBlockedInputClaim(t, f, blocking, a.inputID)
		ctx, cancel := context.WithCancel(f.ctx)
		cancel()
		a.ctx = ctx
		if err := a.Retry("Different approach"); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		resetBlockedStore(t, f)
		c, err := f.e.selectMaestro(f.ctx)
		if err != nil || c == nil || c.input == nil || c.input.ID != a.inputID {
			t.Fatalf("input lost: %+v %v", c, err)
		}
		a.runID, a.inputID = bindBlockedInput(t, f, blocking)
		a.ctx, a.engine = f.ctx, f.e
	case "rollback":
		checkBlockedRollback(t, f, a)
	case "cause changed":
		if err := f.db.Retry(f.ctx, a.task, "human"); err != nil {
			t.Fatal(err)
		}
		f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
		inboxFailRun(f, "t1", "review", graph.ReviewRejected)
		f.transition("t1", graph.Event{Kind: graph.AttemptFailed, Failure: graph.ReviewRejected, MaxAttempts: 1})
	case "closed":
		if _, err := f.db.CloseGoal(f.ctx, "g1", "No longer needed", "human"); err != nil {
			t.Fatal(err)
		}
	case "deselected":
		blockedSelection(t, f, "stop")
	}
	return a
}

func checkBlockedRollback(t *testing.T, f *fixture, a maestroActions) {
	taskInputSQL(t, f, `CREATE TRIGGER input_fail BEFORE UPDATE OF maestro_run ON task_inputs BEGIN SELECT RAISE(ABORT,'input write failed'); END`)
	if err := a.Retry("Different approach"); err == nil {
		t.Fatal("storage failure accepted")
	}
	if f.task("t1").Status != graph.Blocked {
		t.Fatal("action escaped rollback")
	}
	count, err := f.db.CountMaestroRetries(f.ctx, a.task)
	if err != nil || count != 0 {
		t.Fatalf("rollback action count %d %v", count, err)
	}
	taskInputSQL(t, f, "DROP TRIGGER input_fail")
}

func checkStaleBlockedAction(t *testing.T, f *fixture, a maestroActions) {
	before := f.task("t1")
	if err := a.Retry("Must not apply"); err == nil {
		t.Fatal("stale input action accepted")
	}
	if got := f.task("t1"); got.Status != before.Status || got.BlockedReason != before.BlockedReason {
		t.Fatal("stale answer changed task")
	}
	p, d := blockedInputPositions(t, f)
	if p != 0 || d != 0 {
		t.Fatalf("stale input consumed %d %d", p, d)
	}
	if !strings.HasPrefix(before.BlockedReason, "closed: ") {
		if err := f.db.Retry(f.ctx, a.task, "human"); err != nil {
			t.Fatal(err)
		}
		resetBlockedStore(t, f)
		f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
			assertTaskInputBodies(t, req, "finish safely")
			return writeSubmit("t1.txt", "done"), nil
		})
		f.done()
	}
}

func checkBlockedActionReset(t *testing.T, f *fixture, boundary string) {
	resetBlockedStore(t, f)
	rows := runsAt(f.runs("t1"), "maestro")
	if last := rows[len(rows)-1]; last.Status != "succeeded" || !strings.Contains(last.Result, "retry") {
		t.Fatal("action lost at reset", last)
	}
	count, err := f.db.CountMaestroRetries(f.ctx, ref(f.task("t1")))
	if err != nil || count != 1 {
		t.Fatalf("repeated action %d %v", count, err)
	}
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		assertTaskInputBodies(t, req, "finish safely")
		return writeSubmit("t1.txt", "done"), nil
	})
	if boundary == "deselected" {
		f.tick()
		f.tick()
		state, err := f.db.TaskExecution(f.ctx, ref(f.task("t1")))
		if err != nil || state.Selected || f.provider.count("t1/implementer") != 0 {
			t.Fatal("reply reselected work", err)
		}
		blockedSelection(t, f, "start")
	}
	f.done()
}

func resetBlockedStore(t *testing.T, f *fixture) {
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}
	var err error
	f.db, err = store.Open(filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	f.deps.Store = f.db
	f.e = New(f.deps)
	if err := f.e.resetMaestro(f.ctx); err != nil {
		t.Fatal(err)
	}
	prepareAttemptChoices(t, f)
}

func blockedSelection(t *testing.T, f *fixture, action string) {
	control, err := f.db.ExecutionControl(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.SelectExecution(f.ctx, store.ExecutionRequest{Scope: "task", Target: "g1/t1", Action: action, ExpectedGeneration: control.Generation}); err != nil {
		t.Fatal(err)
	}
}
