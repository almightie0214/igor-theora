package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func checkAttemptChoiceQueue(t *testing.T) {
	for _, row := range []struct {
		name, mutation       string
		stop, stopped, valid bool
	}{
		{name: "current failure", valid: true},
		{name: "actual stop", stop: true, stopped: true},
		{name: "changed status after stop", stop: true, mutation: `UPDATE tasks SET status='ready',blocked_reason=NULL WHERE goal_id='g' AND id='a'`},
		{name: "changed failure", mutation: `UPDATE tasks SET blocked_reason='review_rejected' WHERE goal_id='g' AND id='a'`},
		{name: "different attempt", mutation: `UPDATE tasks SET attempt=attempt+1 WHERE goal_id='g' AND id='a'`},
		{name: "inactive after stop", stop: true, mutation: `UPDATE run_control SET attempt_choices_active=0 WHERE id=1`},
		{name: "source parse failure after stop", stop: true, mutation: `UPDATE runs SET result='{' WHERE stage='capture'`},
		{name: "SQL failure after stop", stop: true, mutation: `ALTER TABLE goals RENAME COLUMN design TO unavailable_design`},
		{name: "transition write failure", mutation: `CREATE TRIGGER deny_queue BEFORE UPDATE OF status ON tasks WHEN OLD.goal_id='g' AND OLD.id='a' BEGIN SELECT RAISE(ABORT,'queue write failed'); END`},
	} {
		t.Run(row.name, func(t *testing.T) {
			s, ref := newSplitStore(t, filepath.Join(t.TempDir(), "queue.sqlite3"), false)
			ctx := context.Background()
			source := newAttemptSource(t, s, ref, Run{Stage: "capture"}, "failed", graph.EmptyCandidate, `{}`)
			moveTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.EmptyCandidate, MaxAttempts: 1})
			if _, err := s.db.Exec(`UPDATE run_control SET attempt_choices_active=1 WHERE id=1`); err != nil {
				t.Fatal(err)
			}
			if row.stop {
				state, err := s.ExecutionControl(ctx)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := s.SelectExecution(ctx, ExecutionRequest{Action: "stop", Scope: "task", Target: "g/a", ExpectedGeneration: state.Generation}); err != nil {
					t.Fatal(err)
				}
			}
			if row.mutation != "" {
				if _, err := s.db.Exec(row.mutation); err != nil {
					t.Fatal(err)
				}
			}
			before := executionCommandSnapshot(t, s)
			err := s.QueueAttemptAdvice(ctx, ref, source, designAt())
			if row.valid {
				task, readErr := s.Task(ctx, ref)
				if err != nil || readErr != nil || task.Status != graph.ReadyStatus || task.Attempt != 1 {
					t.Fatal("queue did not retain failure attempt", task, err, readErr)
				}
				return
			}
			if err == nil || errors.Is(err, ErrTaskInputStopped) != row.stopped {
				t.Fatal("wrong queue error", err)
			}
			if before != executionCommandSnapshot(t, s) {
				t.Fatal("refused queue changed stored state")
			}
		})
	}
}
