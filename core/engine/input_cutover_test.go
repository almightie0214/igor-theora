package engine

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// The prepared engine has initialized but has no activation call of its own.
func preparedInputConsumer(t *testing.T, f *fixture) {
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	taskInputSQL(t, f, `UPDATE run_control SET task_inputs_active=0 WHERE id=1`)
}

func TestInputCutover(t *testing.T) {
	t.Run("prepared consumer and reopened writers", checkInputCutoverConsumers)
	t.Run("reset failure stops admission", checkInputCutoverResetFailure)
}

func checkInputCutoverConsumers(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	ref := graph.TaskRef{GoalID: "g1", ID: "t1"}
	if err := f.db.Tell(f.ctx, ref, "not started", "human"); !errors.Is(err, store.ErrTellNotStarted) {
		t.Fatal("Open activated inputs", err)
	}
	_, a := seedTaskImplementRun(t, f, "t1")
	tellTaskInput(t, f, "prepared instruction")
	if inputs, err := f.db.PendingTaskInputs(f.ctx, a.runID); err != nil || len(inputs) != 0 {
		t.Fatal("prepared consumer changed behavior", inputs, err)
	}
	if err := f.db.FinishRun(f.ctx, a.runID, "interrupted", graph.Interrupted, "{}", store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(f.dir, ".theora", "data", "core.sqlite3")
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	if err := old.PingContext(f.ctx); err != nil {
		t.Fatal(err)
	}
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	writeCutoverInput(t, f, old, a.runID, "already open writer")
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	old, err = sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	writeCutoverInput(t, f, old, a.runID, "reopened old writer")
	consumeCutoverInputs(t, f, a, path)
}

func consumeCutoverInputs(t *testing.T, f *fixture, a *attemptState, path string) {
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}
	opened, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	f.db = opened
	f.deps.Store = f.db
	// The prepared consumer reads the durable bit through its existing hooks; no Reset activates it here.
	f.e = New(f.deps)
	a.task = f.task("t1")
	a.runID, err = f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Stage: "implement", Attempt: a.task.Attempt, Round: 1, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		assertTaskInputBodies(t, req, "prepared instruction", "already open writer", "reopened old writer")
		return response(laneTerminal("submit")), nil
	})
	if _, err := agent.Run(f.ctx, taskInputSpec(f, a)); err != nil {
		t.Fatal(err)
	}
	if inputs, err := f.db.PendingTaskInputs(f.ctx, a.runID); err != nil || len(inputs) != 0 {
		t.Fatal("prepared consumer did not persist delivery", inputs, err)
	}
}

func writeCutoverInput(t *testing.T, f *fixture, db *sql.DB, run int64, body string) {
	if _, err := db.ExecContext(f.ctx, `INSERT INTO events(run_id,at,kind,payload) VALUES(?,?,'note',json_object('operator_message',json_object('text',?,'by','human')))`, run, f.clock.Now().Format("2006-01-02T15:04:05Z07:00"), body); err != nil {
		t.Fatal(err)
	}
}

func checkInputCutoverResetFailure(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	taskInputSQL(t, f, `CREATE TRIGGER reject_cutover BEFORE UPDATE OF task_inputs_active ON run_control BEGIN SELECT RAISE(ABORT,'phase failure'); END`)
	if err := f.e.Tick(f.ctx); err == nil || !strings.Contains(err.Error(), "phase failure") {
		t.Fatal("activation failure did not stop tick", err)
	}
	if f.e.reset || len(f.runs("t1")) != 0 || f.provider.requestCount() != 0 {
		t.Fatal("failed activation admitted work")
	}
	taskInputSQL(t, f, `DROP TRIGGER reject_cutover`)
	f.done()
	if active, err := f.db.TaskInputsActive(f.ctx); err != nil || !active {
		t.Fatal("retry did not activate", active, err)
	}
}
