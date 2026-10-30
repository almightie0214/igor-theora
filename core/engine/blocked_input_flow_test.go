package engine

import (
	"context"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func checkBlockedInputLate(t *testing.T) {
	f, blocking := blockedFixture(t, false)
	inboxMaestro(f, "t1", `{"action":"escalate","to":"human","reason":"Choose"}`)
	tellTaskInput(t, f, "first reply")
	f.provider.set("t1/maestro", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			requireText(t, requestText(req), "first reply")
			tellTaskInput(t, f, "late reply")
			return response(toolCall("reply", map[string]any{"text": "Need more direction"})), nil
		}
		requireText(t, requestText(req), "late reply")
		return response(toolCall("retry", map[string]any{"reason": "Use both replies"})), nil
	})
	if err := f.e.startMaestro(f.ctx); err != nil {
		t.Fatal(err)
	}
	if err := f.e.startMaestro(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.waitJobs()
	if err := collectBackground(&f.e.maestro); err != nil {
		t.Fatal(err)
	}
	c, err := f.e.selectMaestro(f.ctx)
	if err != nil || c == nil || c.input == nil || c.input.Body != "late reply" || c.input.BlockingRun != blocking {
		t.Fatalf("late reply lost: %+v %v", c, err)
	}
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		assertTaskInputBodies(t, req, "first reply", "late reply")
		return writeSubmit("t1.txt", "done"), nil
	})
	f.done()
	if f.provider.count("t1/maestro") != 2 {
		t.Fatal("duplicate wake or late reply repeated", f.runs("t1"))
	}
}

func checkBlockedInputLimit(t *testing.T) {
	f, blocking := blockedFixture(t, false)
	inboxMaestro(f, "t1", `{"action":"escalate","to":"human","reason":"Choose"}`)
	tellTaskInput(t, f, "bad direction")
	for i, cause := range []graph.Failure{graph.Interrupted, graph.ProviderUnavailable, graph.ProviderRejected, graph.NoSubmit, graph.NoSubmit, graph.NoSubmit} {
		run, _ := bindBlockedInput(t, f, blocking)
		if err := f.db.FinishRun(f.ctx, run, "failed", cause, "{}", store.Usage{}, f.clock.Now()); err != nil {
			t.Fatal(err)
		}
		if i < 5 {
			c, err := f.e.selectMaestro(f.ctx)
			if err != nil || c == nil {
				t.Fatal("exempt failures or remaining tries blocked input", i, err)
			}
		}
	}
	c, err := f.e.selectMaestro(f.ctx)
	if err != nil || c != nil {
		t.Fatalf("tell failure cap: %+v %v", c, err)
	}
	seq, err := f.db.MaestroLimitSeq(f.ctx, ref(f.task("t1")))
	if err != nil || seq == 0 {
		t.Fatal("tell limit missing", err)
	}
	tellTaskInput(t, f, "new direction")
	c, err = f.e.selectMaestro(f.ctx)
	if err != nil || c == nil || c.input == nil || c.input.Body != "new direction" {
		t.Fatalf("new tell hidden by cap: %+v %v", c, err)
	}
}

func checkBlockedInputOrdinary(t *testing.T) {
	for _, state := range []string{"ready", "running", "paused", "needs_input", "closed", "done"} {
		t.Run(state, func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			taskInputSQL(t, f, "UPDATE run_control SET task_inputs_active=1")
			switch state {
			case "ready":
				f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
			case "running", "paused", "done":
				seedTaskImplementRun(t, f, "t1")
				if state == "paused" {
					f.transition("t1", graph.Event{Kind: graph.UserStopped})
				}
				if state == "done" {
					f.transition("t1", graph.Event{Kind: graph.AttemptMerged, Commit: f.base})
				}
			case "needs_input":
				blockForMaestro(f, "t1")
				taskInputSQL(t, f, `UPDATE tasks SET blocked_reason='needs_input: Historical question' WHERE goal_id='g1' AND id='t1'`)
				taskInputSQL(t, f, `UPDATE runs SET failure='needs_input' WHERE goal_id='g1' AND task_id='t1'`)
			case "closed":
				f.transition("t1", graph.Event{Kind: graph.Close, Reason: "Finished"})
			}
			tellTaskInput(t, f, "ordinary instruction")
			c, err := f.e.selectMaestro(f.ctx)
			if err != nil || c != nil {
				t.Fatalf("%s tell routed to maestro: %+v %v", state, c, err)
			}
		})
	}
}

func checkBlockedInputClaim(t *testing.T, f *fixture, blocking, input int64) {
	other, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Stage: "maestro", Attempt: 1, Round: 3, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.BindBlockedInput(f.ctx, other, input, blocking, f.task("t1").BlockedReason, f.clock.Now()); err == nil {
		t.Fatal("two runs claimed the same input")
	}
	if err := f.db.FinishRun(f.ctx, other, "interrupted", graph.Interrupted, "{}", store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if c, err := f.e.selectMaestro(f.ctx); err != nil || c != nil {
		t.Fatal("running input selected twice", c, err)
	}
}
