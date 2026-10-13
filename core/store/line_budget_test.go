package store

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func checkLineGrantRollback(t *testing.T, s *Store, ref graph.TaskRef) {
	ctx := context.Background()
	before := goalUpdateSnapshot(t, s)
	for _, trigger := range []string{`CREATE TRIGGER reject_grant BEFORE UPDATE ON tasks BEGIN SELECT RAISE(ABORT,'refused'); END`, `CREATE TRIGGER reject_grant BEFORE INSERT ON events BEGIN SELECT RAISE(ABORT,'refused'); END`} {
		if _, err := s.db.Exec(trigger); err != nil {
			t.Fatal(err)
		}
		if err := s.GrantBudget(ctx, ref, "required", "human"); err == nil || before != goalUpdateSnapshot(t, s) {
			t.Fatal("line grant not atomic", err)
		}
		if _, err := s.db.Exec("DROP TRIGGER reject_grant"); err != nil {
			t.Fatal(err)
		}
	}
}

func checkLineOver(t *testing.T, s *Store, id int64) {
	events, err := s.Events(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	var note struct {
		Grant struct {
			Over map[string]int `json:"over"`
		} `json:"line_grant"`
	}
	if err := json.Unmarshal([]byte(events[0].Payload), &note); err != nil {
		t.Fatal(err)
	}
	if len(note.Grant.Over) != 2 || note.Grant.Over["core_lines"] != 10 || note.Grant.Over["sqlite_tables"] != 1 {
		t.Fatal(note)
	}
}

func TestLineGrantAtomic(t *testing.T) {
	for _, result := range []string{`null`, `{"line_budget":{"stage":"candidate","over":{}}}`, `{"line_budget":{"stage":"merged","over":{"unknown":1}}}`, `{"line_budget":{"stage":"candidate","over":{"core_lines":-1}}}`, `{"line_budget":{"stage":"candidate","over":{"core_lines":10,"sqlite_tables":1}}}`} {
		t.Run(result, func(t *testing.T) {
			s := newStore(t)
			ref := seedUpdateGoal(t, s)
			moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
			moveTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.LineBudgetExceeded, Reason: "core_lines 110/100", MaxAttempts: 3})
			ctx := context.Background()
			gate := actionRun(t, s, ref, "gate", graph.LineBudgetExceeded)
			if _, err := s.db.Exec(`UPDATE runs SET result=? WHERE id=?`, result, gate); err != nil {
				t.Fatal(err)
			}
			implement := actionRun(t, s, ref, "implement", "")
			maestro := actionRun(t, s, ref, "maestro", "")
			before := goalUpdateSnapshot(t, s)
			valid := result == `{"line_budget":{"stage":"candidate","over":{"core_lines":10,"sqlite_tables":1}}}`
			if !valid {
				if err := s.GrantBudget(ctx, ref, "required", "human"); err == nil || before != goalUpdateSnapshot(t, s) {
					t.Fatal("invalid gate grant mutated state", err)
				}
				return
			}
			checkLineGrantRollback(t, s, ref)
			if err := s.GrantBudget(ctx, ref, "required", "human"); err != nil {
				t.Fatal(err)
			}
			checkActionNote(t, s, gate, "line_grant", map[string]any{"by": "human", "reason": "required"}, 1)
			checkLineOver(t, s, gate)
			for _, id := range []int64{implement, maestro} {
				if events, err := s.Events(ctx, id); err != nil || len(events) != 0 {
					t.Fatal("grant on non-gate run", events, err)
				}
			}
			task, err := s.Task(ctx, ref)
			if err != nil || task.Status != graph.ReadyStatus || task.Attempt != 1 {
				t.Fatal(task, err)
			}
		})
	}
}
