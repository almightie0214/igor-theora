package engine

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestBlockedInput(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"review retry", "budget grant", "automatic limit", "stored limit"} {
		t.Run(mode, func(t *testing.T) { checkBlockedInputRun(t, mode) })
	}
	for _, boundary := range []string{"before action", "after action", "rollback", "cause changed", "closed", "deselected"} {
		t.Run(boundary, func(t *testing.T) { checkBlockedInputAction(t, boundary) })
	}
	t.Run("late input", checkBlockedInputLate)
	t.Run("tell failure limit", checkBlockedInputLimit)
	t.Run("ordinary tell", checkBlockedInputOrdinary)
	t.Run("admission changed", checkBlockedInputAdmission)
	t.Run("retry cap", checkBlockedRetryCap)
	t.Run("old read-only source", checkBlockedInputOldRead)
}

func blockedFixture(t *testing.T, budget bool) (*fixture, int64) {
	f := newFixture(t, oneTask(), nil)
	taskInputSQL(t, f, "UPDATE run_control SET task_inputs_active=1")
	if budget {
		_, a := seedRestartAttempt(t, f)
		return f, stopBudget(t, f, a)
	}
	f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	run := inboxFailRun(f, "t1", "review", graph.ReviewRejected)
	f.transition("t1", graph.Event{Kind: graph.AttemptFailed, Failure: graph.ReviewRejected, MaxAttempts: 1})
	return f, run
}

func blockedHandover(t *testing.T, f *fixture, mode string) {
	if mode == "automatic limit" || mode == "stored limit" {
		for range 10 {
			id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Stage: "maestro", Attempt: 1, Round: 1, StartedAt: f.clock.Now()})
			if err != nil {
				t.Fatal(err)
			}
			if err := f.db.RecordMaestroTrigger(f.ctx, id, "automatic", 0, f.clock.Now()); err != nil {
				t.Fatal(err)
			}
			if err := f.db.FinishRun(f.ctx, id, "failed", graph.NoSubmit, "{}", store.Usage{}, f.clock.Now()); err != nil {
				t.Fatal(err)
			}
		}
		c, err := f.e.selectMaestro(f.ctx)
		if err != nil || c != nil {
			t.Fatalf("limit: %+v %v", c, err)
		}
		seq, err := f.db.MaestroLimitSeq(f.ctx, ref(f.task("t1")))
		if err != nil || seq == 0 {
			t.Fatalf("missing limit %d %v", seq, err)
		}
	} else {
		if err := f.e.startMaestro(f.ctx); err != nil {
			t.Fatal(err)
		}
		f.waitJobs()
		if err := collectBackground(&f.e.maestro); err != nil {
			t.Fatal(err)
		}
		wantHanded(t, f, "t1", true)
	}
}

func checkBlockedInputRun(t *testing.T, mode string) {
	var f *fixture
	var blocking int64
	var bodies []string
	stored := mode == "budget grant" || mode == "stored limit"
	if stored {
		f, blocking = storedBlockedFixture(t)
		bodies = append(bodies, "큐 답 원문")
	} else {
		f, blocking = blockedFixture(t, false)
	}
	if mode == "review retry" {
		tellTaskInput(t, f, "ordinary before handover")
		bodies = append(bodies, "ordinary before handover")
		f.provider.set("t1/maestro", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
			if strings.Contains(requestText(req), "ordinary before handover") {
				t.Error("ordinary tell reached automatic judgment")
			}
			return response(toolCall("escalate", map[string]any{"reason": "Human choice", "to": "human"})), nil
		})
	}
	blockedHandover(t, f, mode)
	if stored {
		tellBlockedReader(t, f, "use the recorded direction")
	} else {
		tellTaskInput(t, f, "use the recorded direction")
	}
	bodies = append(bodies, "use the recorded direction")
	if f.task("t1").Status != graph.Blocked {
		t.Fatal("tell acted as grant")
	}
	first := f.provider.count("t1/maestro")
	f.provider.set("t1/maestro", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		requireText(t, requestText(req), "# Blocked Task input", fmt.Sprintf("Blocking run: %d", blocking), "use the recorded direction")
		if strings.Contains(requestText(req), "ordinary before handover") {
			t.Error("ordinary tell reached reply judgment")
		}
		if stored {
			return response(toolCall("grant_budget", map[string]any{"reason": "Concrete remaining work"})), nil
		}
		if n == first {
			return response(toolCall("update_goal", map[string]any{"goal": map[string]any{"id": "g1", "update": []any{map[string]any{"id": "t1", "spec": "Apply the recorded direction"}}}})), nil
		}
		if f.task("t1").Spec != "Apply the recorded direction" {
			t.Error("retry before registration update")
		}
		return response(toolCall("retry", map[string]any{"reason": "Different approach"})), nil
	})
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if stored {
			checkAnsweredInputRequest(t, f, req)
		}
		var got []string
		for _, item := range req.Items {
			if strings.HasPrefix(item.Text, "# Task input ") {
				_, body, _ := strings.Cut(item.Text, "\n\n")
				if item.Role != "user" {
					t.Error("input is not a user message")
				}
				if strings.Contains(item.Text, "(human_answer)") {
					body = answeredInputBody(t, body)
				}
				got = append(got, body)
			}
		}
		if strings.Join(got, "|") != strings.Join(bodies, "|") || strings.Count(requestText(req), "use the recorded direction") != 1 {
			t.Errorf("구현 요청 입력=%q 기대=%q; 원문=%s", got, bodies, requestText(req))
		}
		return writeSubmit("t1.txt", "complete"), nil
	})
	checkBlockedReaderAction(t, f)
	f.done()
	f.waitJobs()
	processed, delivered := blockedInputPositions(t, f)
	if processed == 0 || delivered == 0 || processed == delivered {
		t.Fatalf("positions %d %d", processed, delivered)
	}
	if stored && f.task("t1").Attempt != 1 {
		t.Fatal("grant changed attempt")
	}
	before := len(runsAt(f.runs("t1"), "maestro"))
	f.tick()
	f.tick()
	if len(runsAt(f.runs("t1"), "maestro")) != before {
		t.Fatal("duplicate wake repeated judgment")
	}
}

func bindBlockedInput(t *testing.T, f *fixture, blocking int64) (int64, int64) {
	input, err := f.db.BlockedTaskInput(f.ctx, ref(f.task("t1")), blocking)
	if err != nil || input == nil {
		t.Fatalf("input=%+v err=%v", input, err)
	}
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Stage: "maestro", Attempt: 1, Round: 2, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.BindBlockedInput(f.ctx, id, input.ID, blocking, input.Reason, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	return id, input.ID
}

func blockedInputPositions(t *testing.T, f *fixture) (int64, int64) {
	db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var processed, delivered int64
	if err := db.QueryRowContext(f.waitCtx, `SELECT COALESCE(maestro_run,0),COALESCE(delivered_run,0) FROM task_inputs WHERE goal_id='g1' AND task_id='t1' ORDER BY id DESC LIMIT 1`).Scan(&processed, &delivered); err != nil {
		t.Fatal(err)
	}
	return processed, delivered
}
