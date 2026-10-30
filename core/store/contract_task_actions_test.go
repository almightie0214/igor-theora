package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/graph"
	"path/filepath"
	"strings"
	"testing"
)

func TestTaskActions(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"StoreWritesRecordBy", checkStoreWritesRecordBy},
		{"StoreActionsRejectInvalidArguments", checkStoreActionsRejectInvalidArguments},
		{"StoreActionsRollBackNoteFailure", checkStoreActionsRollBackNoteFailure},
		{"HistoricalBlockedRestart", checkHistoricalBlockedRestart},
		{"ContextFailurePolicy", checkContextFailurePolicy},
		{"ContextFailureChoice", checkContextFailureChoice},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkStoreWritesRecordBy(t *testing.T) {
	for _, by := range []string{"human", "maestro"} {
		t.Run(by, func(t *testing.T) {
			s := newStore(t)
			ref, firstRun := askedTask(t, s)
			ctx := context.Background()
			if err := s.Retry(ctx, ref, by); err != nil {
				t.Fatal(err)
			}
			latest := actionRun(t, s, ref, "gate", graph.GateFailed)
			moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
			moveTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.GateFailed, MaxAttempts: 1})
			if err := s.Retry(ctx, ref, by); err != nil {
				t.Fatal(err)
			}
			checkActionNote(t, s, latest, "operator_action", map[string]any{"by": by, "action": "retry"}, 1)
			if n, err := s.CloseGoal(ctx, "g", "replaced", by); err != nil || n != 3 {
				t.Fatalf("close: %d %v", n, err)
			}
			checkActionNote(t, s, latest, "operator_action", map[string]any{"by": by, "action": "close_goal", "reason": "replaced"}, 2)
			// Keep one unexecuted Task open while editing the Goal card.
			if err := s.Retry(ctx, graph.TaskRef{GoalID: "g", ID: "b"}, by); err != nil {
				t.Fatal(err)
			}
			data := `{"id":"g","goal":{"spec":"changed goal"}}`
			if n, err := s.UpdateGoal(ctx, []byte(data), by); err != nil || n != 1 {
				t.Fatalf("update: %d %v", n, err)
			}
			moveTask(t, s, graph.TaskRef{GoalID: "g", ID: "b"}, graph.Event{Kind: graph.Close, Reason: "replaced"})
			checkActionNote(t, s, latest, "operator_action", map[string]any{"by": by, "action": "update_goal"}, 3)
			events, err := s.Events(ctx, latest)
			if err != nil || !strings.Contains(events[2].Payload, `"changed":{"goal":{"spec":"changed goal","title":"goal"}}`) {
				t.Fatalf("update changed data: %+v %v", events, err)
			}
			checkActionNote(t, s, firstRun, "operator_action", map[string]any{"by": by, "action": "retry"}, 1)
			t.Run("tasks without runs", func(t *testing.T) {
				tasks, err := s.Tasks(ctx, "g")
				if err != nil || tasks[0].Attempt != 0 || tasks[1].Status != graph.Blocked {
					t.Fatalf("tasks: %+v %v", tasks, err)
				}
				if err := s.Retry(ctx, graph.TaskRef{GoalID: "g", ID: "b"}, by); err != nil {
					t.Fatal(err)
				}
				task, err := s.Task(ctx, graph.TaskRef{GoalID: "g", ID: "b"})
				if err != nil || task.Status != graph.Pending || task.Attempt != 0 {
					t.Fatalf("retry without run: %+v %v", task, err)
				}
				var notes int
				if err := s.db.QueryRow("SELECT COUNT(*) FROM events").Scan(&notes); err != nil || notes != 4 {
					t.Fatalf("tasks without runs must not get notes: %d %v", notes, err)
				}
			})
		})
	}
}

func checkStoreActionsRejectInvalidArguments(t *testing.T) {
	s := newStore(t)
	ref, _ := askedTask(t, s)
	ctx := context.Background()
	before := goalUpdateSnapshot(t, s)
	for _, by := range []string{"", "worker", " human"} {
		calls := []error{s.Retry(ctx, ref, by)}
		_, closeErr := s.CloseGoal(ctx, "g", "why", by)
		_, updateErr := s.UpdateGoal(ctx, []byte(updateOriginal), by)
		calls = append(calls, closeErr, updateErr)
		for _, err := range calls {
			if !errors.Is(err, ErrInvalidBy) {
				t.Fatalf("invalid by %q: %v", by, err)
			}
		}
	}
	if before != goalUpdateSnapshot(t, s) {
		t.Fatal("invalid arguments changed data")
	}
}

func checkStoreActionsRollBackNoteFailure(t *testing.T) {
	for _, action := range []string{"retry", "close", "update"} {
		t.Run(action, func(t *testing.T) {
			s := newStore(t)
			ref, _ := askedTask(t, s)
			if _, err := s.db.Exec(`CREATE TRIGGER reject_note BEFORE INSERT ON events BEGIN SELECT RAISE(ABORT,'note refused'); END`); err != nil {
				t.Fatal(err)
			}
			before := goalUpdateSnapshot(t, s)
			ctx := context.Background()
			var err error
			switch action {
			case "retry":
				err = s.Retry(ctx, ref, "human")
			case "close":
				_, err = s.CloseGoal(ctx, "g", "why", "human")
			case "update":
				data := `{"id":"g","goal":{"spec":"new goal"},"update":[{"id":"a","spec":"new task"}]}`
				_, err = s.UpdateGoal(ctx, []byte(data), "human")
			}
			if err == nil || before != goalUpdateSnapshot(t, s) {
				t.Fatalf("note failure partially applied: %v", err)
			}
		})
	}
}

func checkHistoricalBlockedRestart(t *testing.T) {
	for _, reason := range []string{"budget_exhausted: tokens=5/5", "line_budget: core_lines=8"} {
		t.Run(reason, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "history.sqlite3")
			s, ref := newSplitStore(t, path, false)
			if _, err := s.db.Exec(`UPDATE tasks SET status='blocked',blocked_reason=?,execution_selected=0 WHERE goal_id=? AND id=?`, reason, ref.GoalID, ref.ID); err != nil {
				t.Fatal(err)
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			s, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			ctx := context.Background()
			before, err := s.Task(ctx, ref)
			if err != nil || before.BlockedReason != reason || before.Status != graph.Blocked {
				t.Fatal("history changed on open", before, err)
			}
			control, err := s.ExecutionControl(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.SelectExecution(ctx, ExecutionRequest{Scope: "task", Action: "restart", Target: ref.GoalID + "/" + ref.ID, ExpectedGeneration: control.Generation}); err != nil {
				t.Fatal(err)
			}
			after, err := s.Task(ctx, ref)
			if err != nil || after.Status != graph.ReadyStatus || after.Attempt != 0 || after.BlockedReason != "" {
				t.Fatal("historical restart", after, err)
			}
			execution, err := s.TaskExecution(ctx, ref)
			if err != nil || !execution.Selected {
				t.Fatal(execution, err)
			}
		})
	}
}

func checkContextFailurePolicy(t *testing.T) {
	for _, limit := range []int{1, 3} {
		t.Run(fmt.Sprint(limit), func(t *testing.T) {
			s, ref := newSplitStore(t, filepath.Join(t.TempDir(), "policy.sqlite3"), false)
			ctx := context.Background()
			newAttemptSource(t, s, ref, Run{Stage: "implement"}, "failed", graph.ContextOverflow, "{}")
			moveTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.ContextOverflow, MaxAttempts: limit})
			task, err := s.Task(ctx, ref)
			if err != nil {
				t.Fatal(err)
			}
			if limit == 1 {
				if task.Status != graph.Blocked || task.Attempt != 1 || task.BlockedReason != "context_overflow" {
					t.Fatal(task)
				}
				if err := s.Retry(ctx, ref, "human"); err != nil {
					t.Fatal(err)
				}
				task, err = s.Task(ctx, ref)
				if err != nil || task.Status != graph.ReadyStatus || task.Attempt != 0 {
					t.Fatal(task, err)
				}
			} else if task.Status != graph.ReadyStatus || task.Attempt != 2 || task.BlockedReason != "" {
				t.Fatal(task)
			}
			inputCount(t, s.db, `SELECT attempt_choices_active FROM run_control WHERE id=1`, 0)
		})
	}
}

func checkContextFailureChoice(t *testing.T) {
	for _, active := range []bool{false, true} {
		t.Run(fmt.Sprint(active), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "choice.sqlite3")
			s, ref := newSplitStore(t, path, false)
			if active {
				if _, err := s.db.Exec(`UPDATE run_control SET attempt_choices_active=1`); err != nil {
					t.Fatal(err)
				}
			}
			source := newAttemptSource(t, s, ref, Run{Stage: "implement"}, "failed", graph.ContextOverflow, "{}")
			checkContextChoiceStored(t, s, ref, source, path)
		})
	}
}

func checkContextChoiceStored(t *testing.T, s *Store, ref graph.TaskRef, source int64, path string) {
	ctx := context.Background()
	event, err := s.RecordAttemptAdvice(ctx, ref, source, designAt())
	if err != nil {
		t.Fatal(err)
	}
	child, err := s.StartAdvisor(ctx, source, event.Seq, "failure", event.Payload, designAt())
	if err != nil || child.ParentRun != source {
		t.Fatal(child, err)
	}
	data, _ := json.Marshal(advisorValue{RequestID: event.Seq, Verdict: "continue", CallID: "context-submit", Reason: "reduce context", Instruction: "keep original result"})
	if err := s.FinishAdvisor(ctx, child.ID, "succeeded", "", string(data), Usage{}, designAt()); err != nil {
		t.Fatal(err)
	}
	items, err := s.Decisions(ctx, ref)
	if err != nil || len(items) != 1 {
		t.Fatal(items, err)
	}
	execution, err := s.TaskExecution(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	plan := ModelTurn{SourceRun: source, DecisionSeq: items[0].Seq, Attempt: 2, Generation: execution.Generation,
		Chain: json.RawMessage(`[{"Provider":"p","Model":"m"}]`), BasisIndex: 0, SelectedIndex: 0, Cycle: true}
	before, err := s.Task(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyAttemptContinue(ctx, ref, source, items[0].Seq, plan, designAt()); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	checkAttemptContinueStored(t, s, ref, before, plan)
}
