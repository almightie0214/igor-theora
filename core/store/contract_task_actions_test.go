package store

import (
	"context"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/graph"
	"math"
	"path/filepath"
	"reflect"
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
		{"ContextFailureChoice", checkContextFailureChoice},
		{"Reopen", checkTaskReopenStored},
		{"ReopenErrors", checkTaskReopenErrors},
		{"ReopenRace", checkTaskReopenRace},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkStoreWritesRecordBy(t *testing.T) {
	for _, by := range []string{"human", "designer"} {
		t.Run(by, func(t *testing.T) {
			s := newStore(t)
			ref, _ := askedTask(t, s)
			ctx := context.Background()
			latest := actionRun(t, s, ref, "gate", graph.Failure("needs_input"))
			if n, err := s.CloseGoal(ctx, "G-1", "replaced", by); err != nil || n != 3 {
				t.Fatalf("close: %d %v", n, err)
			}
			checkActionNote(t, s, latest, "operator_action", map[string]any{"by": by, "action": "close_goal", "reason": "replaced"}, 1)
			// Keep one unexecuted Task open while editing the Goal card.
			if err := s.Reopen(ctx, graph.TaskRef{GoalID: "G-1", ID: "T-2"}, by); err != nil {
				t.Fatal(err)
			}
			data := `{"id":"G-1","goal":{"spec":"changed goal"}}`
			if n, err := s.UpdateGoal(ctx, []byte(data), by); err != nil || n != 1 {
				t.Fatalf("update: %d %v", n, err)
			}
			moveTask(t, s, graph.TaskRef{GoalID: "G-1", ID: "T-2"}, graph.Event{Kind: graph.Close, Reason: "replaced"})
			checkActionNote(t, s, latest, "operator_action", map[string]any{"by": by, "action": "update_goal"}, 2)
			events, err := s.Events(ctx, latest)
			if err != nil || !strings.Contains(events[1].Payload, `"changed":{"goal":{"spec":"changed goal","title":"goal"}}`) {
				t.Fatalf("update changed data: %+v %v", events, err)
			}
			t.Run("tasks without runs", func(t *testing.T) {
				tasks, err := s.Tasks(ctx, "G-1")
				if err != nil || tasks[1].Status != graph.Blocked {
					t.Fatalf("tasks: %+v %v", tasks, err)
				}
				if err := s.Reopen(ctx, graph.TaskRef{GoalID: "G-1", ID: "T-2"}, by); err != nil {
					t.Fatal(err)
				}
				task, err := s.Task(ctx, graph.TaskRef{GoalID: "G-1", ID: "T-2"})
				if err != nil || task.Status != graph.Pending || task.Attempt != 0 {
					t.Fatalf("reopen without run: %+v %v", task, err)
				}
				var notes int
				if err := s.db.QueryRow("SELECT COUNT(*) FROM events").Scan(&notes); err != nil || notes != 2 {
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
		calls := []error{s.Reopen(ctx, ref, by)}
		_, closeErr := s.CloseGoal(ctx, "G-1", "why", by)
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
	for _, action := range []string{"close", "update"} {
		t.Run(action, func(t *testing.T) {
			s := newStore(t)
			askedTask(t, s)
			if _, err := s.db.Exec(`CREATE TRIGGER reject_note BEFORE INSERT ON events BEGIN SELECT RAISE(ABORT,'note refused'); END`); err != nil {
				t.Fatal(err)
			}
			before := goalUpdateSnapshot(t, s)
			ctx := context.Background()
			var err error
			switch action {
			case "close":
				_, err = s.CloseGoal(ctx, "G-1", "why", "human")
			case "update":
				data := `{"id":"G-1","goal":{"spec":"new goal"},"update":[{"id":"T-1","spec":"new task"}]}`
				_, err = s.UpdateGoal(ctx, []byte(data), "human")
			}
			if err == nil || before != goalUpdateSnapshot(t, s) {
				t.Fatalf("note failure partially applied: %v", err)
			}
		})
	}
}

func checkContextFailureChoice(t *testing.T) {
	path := filepath.Join(t.TempDir(), "choice.sqlite3")
	s, ref := newSplitStore(t, path, false)
	source := newAttemptSource(t, s, ref, Run{Stage: "implement"}, "failed", graph.ContextOverflow, "{}")
	checkContextChoiceStored(t, s, ref, source, path)
}

func checkContextChoiceStored(t *testing.T, s *Store, ref graph.TaskRef, source int64, path string) {
	ctx := context.Background()
	if _, err := s.RecordAttemptAdvice(ctx, ref, source, designAt()); err != nil {
		t.Fatal(err)
	}
	execution, err := s.TaskExecution(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	plan := ModelTurn{SourceRun: source, Attempt: 2, Generation: execution.Generation,
		BasisProvider: "p", BasisModel: "m"}
	before, err := s.Task(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyAttemptContinue(ctx, ref, source, plan, designAt(), false); err != nil {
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
	checkAttemptContinueStored(t, s, ref, source, before, plan, graph.ContextOverflow)
}

func checkTaskReopenStored(t *testing.T) {
	for _, row := range []struct {
		name, id               string
		blocked, selected, run bool
	}{
		{"ReadyClosed", "T-1", false, true, true},
		{"BlockedClosed", "T-1", true, true, true},
		{"UnselectedClosed", "T-1", false, false, true},
		{"NoRunPending", "T-2", false, true, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			s, path := newExecutionStore(t)
			ctx := context.Background()
			ref := addTasks(t, s)
			ref.ID = row.id
			var run int64
			if row.run {
				run = actionRun(t, s, ref, "implement", graph.NoSubmit)
			}
			if row.blocked {
				if _, err := s.db.Exec("UPDATE tasks SET status='blocked',attempt=3,blocked_reason='no_submit' WHERE goal_id='G-1' AND id='T-1'"); err != nil {
					t.Fatal(err)
				}
			}
			moveTask(t, s, ref, graph.Event{Kind: graph.Close, Reason: "withdrawn"})
			for _, query := range []string{
				"UPDATE run_control SET auto_start=1,command_generation=8",
				"UPDATE tasks SET execution_selected=1,command_generation=7 WHERE goal_id='G-1'",
				"UPDATE goals SET first_request_order=4,priority=2 WHERE id='G-1'",
			} {
				if _, err := s.db.Exec(query); err != nil {
					t.Fatal(err)
				}
			}
			if !row.selected {
				if _, err := s.db.Exec("UPDATE tasks SET execution_selected=0 WHERE goal_id=? AND id=?", ref.GoalID, ref.ID); err != nil {
					t.Fatal(err)
				}
			}
			other := "T-2"
			if row.id == "T-2" {
				other = "T-1"
			}
			before := executionState(t, s, "G-1", other)
			beforeTask, _ := s.Task(ctx, graph.TaskRef{GoalID: "G-1", ID: other})
			if err := s.Reopen(ctx, ref, "human"); err != nil {
				t.Fatal(err)
			}
			reader, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer reader.Close()
			checkReopenedTask(t, reader, ref)
			afterTask, _ := reader.Task(ctx, graph.TaskRef{GoalID: "G-1", ID: other})
			if before != executionState(t, reader, "G-1", other) || !reflect.DeepEqual(beforeTask, afterTask) {
				t.Fatal("reopen changed another task, order, or priority")
			}
			if row.run {
				checkActionNote(t, reader, run, "operator_action", map[string]any{"by": "human", "action": "reopen"}, 1)
			}

		})
	}
}

func checkReopenedTask(t *testing.T, s *Store, ref graph.TaskRef) {
	ctx := context.Background()
	want := graph.ReadyStatus
	if ref.ID == "T-2" {
		want = graph.Pending
	}
	task, err := s.Task(ctx, ref)
	if err != nil || task.Status != want || task.Attempt != 0 || task.BlockedReason != "" {
		t.Fatal(task, err)
	}
	checkExecutionSelected(t, s, ref.GoalID, ref.ID, false, 9)
	control, err := s.ExecutionControl(ctx)
	if err != nil || !control.AutoStart || control.Generation != 9 {
		t.Fatal(control, err)
	}
	before := executionCommandSnapshot(t, s)
	if err := s.Reopen(ctx, ref, "human"); err == nil || before != executionCommandSnapshot(t, s) {
		t.Fatal("duplicate reopen was not atomic", err)
	}
	if _, err := s.SelectExecution(ctx, ExecutionRequest{Scope: "task", Action: "start", Target: ref.GoalID + "/" + ref.ID, ExpectedGeneration: 8}); !errors.Is(err, ErrExecutionGeneration) {
		t.Fatal("stale start accepted", err)
	}
}

func checkTaskReopenErrors(t *testing.T) {
	for _, row := range []struct{ name, query string }{
		{"Ready", "UPDATE tasks SET status='ready',blocked_reason=NULL WHERE id='T-1'"},
		{"Running", "UPDATE tasks SET status='running',attempt=1,blocked_reason=NULL WHERE id='T-1'"},
		{"Paused", "UPDATE tasks SET status='paused',attempt=1,blocked_reason=NULL WHERE id='T-1'"},
		{"Done", "UPDATE tasks SET status='done',merged_commit='head',blocked_reason=NULL WHERE id='T-1'"},
		{"Failure", "UPDATE tasks SET blocked_reason='no_submit' WHERE id='T-1'"},
		{"Overflow", fmt.Sprintf("UPDATE run_control SET command_generation=%d", int64(math.MaxInt64))},
		{"SelectionWrite", "CREATE TRIGGER reject_reopen BEFORE UPDATE OF execution_selected ON tasks BEGIN SELECT RAISE(ABORT,'selection rejected'); END"},
		{"GenerationWrite", "CREATE TRIGGER reject_reopen BEFORE UPDATE ON run_control BEGIN SELECT RAISE(ABORT,'generation rejected'); END"},
		{"StateWrite", "CREATE TRIGGER reject_reopen BEFORE UPDATE OF status ON tasks BEGIN SELECT RAISE(ABORT,'state rejected'); END"},
		{"NoteWrite", "CREATE TRIGGER reject_reopen BEFORE INSERT ON events BEGIN SELECT RAISE(ABORT,'note rejected'); END"},
	} {
		t.Run(row.name, func(t *testing.T) {
			s := newStore(t)
			ref, _ := askedTask(t, s)
			moveTask(t, s, ref, graph.Event{Kind: graph.Close, Reason: "withdrawn"})
			if _, err := s.db.Exec(row.query); err != nil {
				t.Fatal(err)
			}
			before := executionCommandSnapshot(t, s)
			if err := s.Reopen(context.Background(), ref, "human"); err == nil || before != executionCommandSnapshot(t, s) {
				t.Fatal("rejected reopen changed data", err)
			}
		})
	}
}

func checkTaskReopenRace(t *testing.T) {
	s, path := newExecutionStore(t)
	ref := addTasks(t, s)
	run := actionRun(t, s, ref, "implement", graph.NoSubmit)
	moveTask(t, s, ref, graph.Event{Kind: graph.Close, Reason: "withdrawn"})
	other, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	begin, result := make(chan struct{}), make(chan error, 2)
	for _, writer := range []*Store{s, other} {
		go func() { <-begin; result <- writer.Reopen(context.Background(), ref, "human") }()
	}
	close(begin)
	first, second := <-result, <-result
	if (first == nil) == (second == nil) {
		t.Fatal("expected one winner", first, second)
	}
	checkExecutionSelected(t, s, "G-1", "T-1", false, 1)
	control, err := s.ExecutionControl(context.Background())
	if err != nil || control.Generation != 1 {
		t.Fatal(control, err)
	}
	checkActionNote(t, s, run, "operator_action", map[string]any{"action": "reopen"}, 1)
}
