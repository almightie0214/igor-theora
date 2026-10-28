package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestInputCutover(t *testing.T) {
	t.Run("writer serialization", checkInputCutoverWriter)
	for _, phase := range []string{"positions", "activation"} {
		t.Run(phase+" rollback", func(t *testing.T) { checkInputCutoverFailure(t, phase) })
	}
}

func cutoverHistory(t *testing.T) (*Store, string, int64, int64) {
	s, path := newExecutionStore(t)
	ref := addTasks(t, s)
	source := actionRun(t, s, ref, "implement", "")
	seq := inputEvent(t, s.db, source, "processed by old consumer")
	maestro := actionRun(t, s, ref, "maestro", "")
	if err := s.RecordMaestroTrigger(context.Background(), maestro, "message", seq, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	inputEvent(t, s.db, maestro, "pending after success")
	return s, path, source, maestro
}

func checkInputCutoverWriter(t *testing.T) {
	s, path, source, maestro := cutoverHistory(t)
	other := writerWaitDB(t, path)
	const write = `INSERT INTO events(run_id,at,kind,payload) VALUES(?,'2026-01-01T00:00:00Z','note','{"operator_message":{"text":"concurrent old writer"}}')`
	attempted := false
	var collision error
	wrapWriterWait(t, s, path, nil, func() {
		attempted = true
		_, collision = other.Exec(write, source)
	})
	if err := s.ActivateTaskInputs(context.Background()); err != nil {
		t.Fatal(err)
	}
	var coded interface{ Code() int }
	if !attempted || !errors.As(collision, &coded) || coded.Code()&255 != 5 {
		t.Fatalf("activation did not own writer lock: %t %v", attempted, collision)
	}
	if _, err := other.Exec(write, source); err != nil {
		t.Fatal(err)
	}
	inputCount(t, s.db, `SELECT task_inputs_active FROM run_control`, 1)
	inputCount(t, s.db, `SELECT COUNT(*) FROM task_inputs`, 3)
	inputCount(t, s.db, `SELECT maestro_run FROM task_inputs WHERE body='processed by old consumer'`, maestro)
	inputCount(t, s.db, `SELECT COUNT(*) FROM task_inputs WHERE maestro_run IS NULL AND delivered_run IS NULL`, 2)
	inputCount(t, s.db, `SELECT COUNT(*) FROM task_inputs WHERE delivered_run IS NOT NULL`, 0)
	// A saved success after activation must not be reinterpreted by another activation or Open.
	seq := inputEvent(t, other, source, "active pending")
	if err := s.RecordMaestroTrigger(context.Background(), maestro, "message", seq, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if err := s.ActivateTaskInputs(context.Background()); err != nil {
		t.Fatal(err)
	}
	opened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	inputCount(t, opened.db, `SELECT COUNT(*) FROM task_inputs WHERE maestro_run IS NULL AND delivered_run IS NULL`, 3)
	if err := opened.Tell(context.Background(), graph.TaskRef{GoalID: "g", ID: "b"}, "first run", "human"); err != nil {
		t.Fatal(err)
	}
}

func checkInputCutoverFailure(t *testing.T, phase string) {
	s, path, _, maestro := cutoverHistory(t)
	before := taskInputHistoryText(t, s.db)
	trigger := `CREATE TRIGGER reject_cutover BEFORE UPDATE OF maestro_run ON task_inputs BEGIN SELECT RAISE(ABORT,'phase failure'); END`
	if phase == "activation" {
		trigger = `CREATE TRIGGER reject_cutover BEFORE UPDATE OF task_inputs_active ON run_control BEGIN SELECT RAISE(ABORT,'phase failure'); END`
	}
	if _, err := s.db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	if err := s.ActivateTaskInputs(context.Background()); err == nil || !strings.Contains(err.Error(), "phase failure") {
		t.Fatal("phase failure lost", err)
	}
	inputCount(t, s.db, `SELECT task_inputs_active FROM run_control`, 0)
	inputCount(t, s.db, `SELECT COUNT(*) FROM task_inputs WHERE maestro_run IS NULL AND delivered_run IS NULL`, 2)
	if before != taskInputHistoryText(t, s.db) {
		t.Fatal("activation changed source events")
	}
	if _, err := s.db.Exec(`DROP TRIGGER reject_cutover`); err != nil {
		t.Fatal(err)
	}
	if err := s.ActivateTaskInputs(context.Background()); err != nil {
		t.Fatal(err)
	}
	opened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	inputCount(t, opened.db, `SELECT task_inputs_active FROM run_control`, 1)
	inputCount(t, opened.db, `SELECT maestro_run FROM task_inputs WHERE body='processed by old consumer'`, maestro)
	inputCount(t, opened.db, `SELECT COUNT(*) FROM task_inputs WHERE maestro_run IS NULL AND delivered_run IS NULL`, 1)
}
