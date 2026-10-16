package store

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestStoreTellAppendsNote(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	if err := s.Tell(ctx, ref, "Split this task", "human"); !errors.Is(err, ErrTellNotStarted) || err.Error() != "아직 시작하지 않은 Task는 goal update로 spec을 고친다" {
		t.Fatalf("unstarted task: %v", err)
	}
	first := actionRun(t, s, ref, "implement", graph.NeedsInput)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	// IDs, not timestamps or stage, define the most recent run.
	at := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	latest, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "maestro", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	checkTellInvalid(t, s, ref)
	taskBefore, err := s.Task(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	runsBefore, err := s.Runs(ctx, ref, nil)
	if err != nil {
		t.Fatal(err)
	}
	text := "  Split this task\nKeep the details: \"A\"  "
	if err := s.Tell(ctx, ref, text, "human"); err != nil {
		t.Fatal(err)
	}
	checkActionNote(t, s, latest, "operator_message", map[string]any{"by": "human", "text": text}, 1)
	if err := s.Tell(ctx, ref, "Second message", "maestro"); err != nil {
		t.Fatal(err)
	}
	checkActionNote(t, s, latest, "operator_message", map[string]any{"by": "maestro", "text": "Second message"}, 2)
	taskAfter, err := s.Task(ctx, ref)
	if err != nil || !reflect.DeepEqual(taskBefore, taskAfter) {
		t.Fatalf("tell changed task: %+v %v", taskAfter, err)
	}
	runsAfter, err := s.Runs(ctx, ref, nil)
	if err != nil || !reflect.DeepEqual(runsBefore, runsAfter) {
		t.Fatalf("tell changed runs: %+v %v", runsAfter, err)
	}
	checkTellEvents(t, s, ref, first)
}

func checkTellEvents(t *testing.T, s *Store, ref graph.TaskRef, first int64) {
	ctx := context.Background()
	events, err := s.Events(ctx, first)
	if err != nil || len(events) != 0 {
		t.Fatalf("tell used an older run: %+v %v", events, err)
	}
	messages, err := s.OperatorMessages(ctx, ref)
	if err != nil || len(messages) != 2 || messages[0].Seq >= messages[1].Seq || messages[0].At.IsZero() {
		t.Fatalf("tell not queryable: %+v %v", messages, err)
	}
}

func checkTellInvalid(t *testing.T, s *Store, ref graph.TaskRef) {
	ctx := context.Background()
	before := goalUpdateSnapshot(t, s)
	for _, text := range []string{"", " \t\n"} {
		if err := s.Tell(ctx, ref, text, "human"); !errors.Is(err, ErrTellEmpty) {
			t.Fatalf("empty tell: %v", err)
		}
	}
	if err := s.Tell(ctx, ref, "text", "worker"); !errors.Is(err, ErrInvalidBy) {
		t.Fatalf("invalid by: %v", err)
	}
	if err := s.Tell(ctx, graph.TaskRef{GoalID: "g", ID: "absent"}, "text", "human"); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("missing task: %v", err)
	}
	if before != goalUpdateSnapshot(t, s) {
		t.Fatal("refused tell changed data")
	}
}

func TestStoreTellNoteFailure(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	actionRun(t, s, ref, "implement", "")
	before := goalUpdateSnapshot(t, s)
	if _, err := s.db.Exec(`CREATE TRIGGER reject_tell BEFORE INSERT ON events BEGIN SELECT RAISE(ABORT,'note refused'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.Tell(context.Background(), ref, "text", "human"); err == nil || before != goalUpdateSnapshot(t, s) {
		t.Fatalf("failed tell changed data: %v", err)
	}
}

func TestTellByDesigner(t *testing.T) {
	s := newStore(t)
	ref, id := askedTask(t, s)
	ctx := context.Background()
	for i, by := range []string{"designer", "engine"} {
		if err := s.Tell(ctx, ref, "direction", by); err != nil {
			t.Fatal(err)
		}
		checkActionNote(t, s, id, "operator_message", map[string]any{"by": by, "text": "direction"}, i+1)
		if err := s.Answer(ctx, ref, "direction", by); !errors.Is(err, ErrInvalidBy) {
			t.Fatalf("answer by %s: %v", by, err)
		}
	}
}

func startConsult(t *testing.T, s *Store, ref graph.TaskRef, origin int64) int64 {
	ctx := context.Background()
	id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Stage: "maestro", StartedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RecordMaestroTrigger(ctx, id, "consult", 0, time.Now(), origin); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestConsultRunCountsAndOrigins(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	old := endedMaestro(t, s, ref, "succeeded", "", `{}`)
	startConsult(t, s, ref, old)
	origin := endedMaestro(t, s, ref, "succeeded", "", `{"action":"escalate","to":"designer"}`)
	for _, failure := range []graph.Failure{graph.ProviderUnavailable, graph.ProviderRejected, graph.Interrupted} {
		id := startConsult(t, s, ref, origin)
		if err := s.FinishRun(ctx, id, "failed", failure, "", Usage{}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := s.ConsultOf(ctx, origin); err != nil || got {
		t.Fatalf("transient linked: %v %v", got, err)
	}
	if got, err := s.CountConsultRuns(ctx, ref, origin); err != nil || got != 0 {
		t.Fatalf("transient count=%d err=%v", got, err)
	}
	startConsult(t, s, ref, origin)
	for _, failure := range []graph.Failure{"", graph.BudgetExhausted, graph.NoProgress, graph.CompactionFailed, graph.ToolDenied, graph.InternalError} {
		id := startConsult(t, s, ref, origin)
		status := "failed"
		if failure == "" {
			status = "succeeded"
		}
		if err := s.FinishRun(ctx, id, status, failure, `{}`, Usage{}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	checkConsultCounts(t, s, ref, origin)
}

func checkConsultCounts(t *testing.T, s *Store, ref graph.TaskRef, origin int64) {
	ctx := context.Background()
	if got, err := s.ConsultOf(ctx, origin); err != nil || !got {
		t.Fatalf("consult not linked: %v %v", got, err)
	}
	if got, err := s.CountConsultRuns(ctx, ref, origin); err != nil || got != 7 {
		t.Fatalf("count=%d err=%v", got, err)
	}
	if got, err := s.CountAutomaticMaestroRuns(ctx, ref); err != nil || got != 0 {
		t.Fatalf("consult counted as automatic: %d %v", got, err)
	}
	if got, err := s.CountConsultRuns(ctx, graph.TaskRef{GoalID: ref.GoalID, ID: "b"}, 0); err != nil || got != 0 {
		t.Fatalf("other task count=%d err=%v", got, err)
	}
	id := actionRun(t, s, ref, "implement", "")
	if err := s.RecordMaestroTrigger(ctx, id, "consult", 0, time.Now(), origin); err != nil {
		t.Fatal(err)
	}
	if got, err := s.CountConsultRuns(ctx, ref, origin); err != nil || got != 7 {
		t.Fatalf("non-maestro counted=%d err=%v", got, err)
	}
}

func TestFinishConsultAtomic(t *testing.T) {
	for _, failure := range []bool{false, true} {
		t.Run(map[bool]string{false: "reply", true: "failure"}[failure], func(t *testing.T) {
			s := newStore(t)
			ref := addTasks(t, s)
			ctx := context.Background()
			origin := actionRun(t, s, ref, "maestro", "")
			id := startConsult(t, s, ref, origin)
			usage := Usage{Input: 31, Output: 7, CachedInput: 13}
			finish := func() error {
				if failure {
					return s.FinishConsultFailure(ctx, id, graph.NoProgress, usage)
				}
				return s.FinishConsultReply(ctx, id, `{"action":"reply","text":"decision"}`, usage, "decision")
			}
			if _, err := s.db.Exec(`CREATE TRIGGER reject_consult BEFORE INSERT ON events WHEN json_type(NEW.payload,'$.operator_message')='object' BEGIN SELECT RAISE(ABORT,'note refused'); END`); err != nil {
				t.Fatal(err)
			}
			if err := finish(); err == nil {
				t.Fatal("note failure ignored")
			}
			run, err := s.LastRun(ctx, ref, "maestro")
			if err != nil || run.Status != "running" || run.Result != "" || run.Usage != (Usage{}) || !run.FinishedAt.IsZero() {
				t.Fatalf("partial finish: %+v %v", run, err)
			}
			if messages, err := s.OperatorMessages(ctx, ref); err != nil || len(messages) != 0 {
				t.Fatalf("partial message: %+v %v", messages, err)
			}
			if _, err := s.db.Exec("DROP TRIGGER reject_consult"); err != nil {
				t.Fatal(err)
			}
			if err := finish(); err != nil {
				t.Fatal(err)
			}
			checkConsultFinished(t, s, ref, id, usage, failure)
			if err := finish(); !errors.Is(err, ErrRunAlreadyFinished) {
				t.Fatalf("second finish=%v", err)
			}
		})
	}
}

func checkConsultFinished(t *testing.T, s *Store, ref graph.TaskRef, id int64, usage Usage, failure bool) {
	run, err := s.LastRun(context.Background(), ref, "maestro")
	status, result, by, text := "succeeded", `{"action":"reply","text":"decision"}`, "designer", "decision"
	var wantFailure graph.Failure
	if failure {
		status, result, by, text = "failed", `{"failure":"no_progress"}`, "engine", "consult failed: no_progress"
		wantFailure = graph.NoProgress
	}
	if err != nil || run.Status != status || run.Result != result || run.Failure != wantFailure || run.Usage != usage || run.FinishedAt.IsZero() {
		t.Fatalf("finished run=%+v err=%v", run, err)
	}
	checkActionNote(t, s, id, "operator_message", map[string]any{"by": by, "text": text}, 2)
}

func TestRunRequestOpen(t *testing.T) {
	for _, outcome := range []string{"none", "open", "denied", "result", "approved"} {
		t.Run(outcome, func(t *testing.T) {
			s := newStore(t)
			ref := addTasks(t, s)
			ctx := context.Background()
			id := actionRun(t, s, ref, "implement", graph.NeedsInput)
			if outcome != "none" {
				if err := s.AppendEvent(ctx, id, "note", `{"run_request":{"maestro_run":99,"argv":["go","test"]}}`, time.Now()); err != nil {
					t.Fatal(err)
				}
				events, err := s.Events(ctx, id)
				if err != nil {
					t.Fatal(err)
				}
				seq := events[len(events)-1].Seq
				notes := map[string]string{
					"denied":   fmt.Sprintf(`{"run_approval":{"request":%d,"approve":false}}`, seq),
					"approved": fmt.Sprintf(`{"run_approval":{"request":%d,"approve":true}}`, seq),
					"result":   fmt.Sprintf(`{"run_result":{"request":%d,"exit":0}}`, seq),
				}
				if note := notes[outcome]; note != "" {
					if err := s.AppendEvent(ctx, id, "note", note, time.Now()); err != nil {
						t.Fatal(err)
					}
				}
				// An unrelated denial must not consume this request.
				if err := s.AppendEvent(ctx, id, "note", `{"run_approval":{"request":99999,"approve":false}}`, time.Now()); err != nil {
					t.Fatal(err)
				}
			}
			want := outcome == "open" || outcome == "approved"
			if open, err := s.RunRequestOpen(ctx, ref); err != nil || open != want {
				t.Fatalf("open=%v want=%v err=%v", open, want, err)
			}
			actionRun(t, s, ref, "implement", graph.GateFailed)
			if open, err := s.RunRequestOpen(ctx, ref); err != nil || open {
				t.Fatalf("old block's request: %v %v", open, err)
			}
		})
	}
}

func TestMaestroRunUsesTaskAttemptAfterRetry(t *testing.T) {
	s := newStore(t)
	ref, _ := askedTask(t, s)
	ctx := context.Background()
	if err := s.Retry(ctx, ref, "human"); err != nil {
		t.Fatal(err)
	}
	task, err := s.Task(ctx, ref)
	if err != nil || task.Attempt != 0 {
		t.Fatalf("task after retry: %+v %v", task, err)
	}
	if err := s.Tell(ctx, ref, "Before starting, change the spec", "human"); err != nil {
		t.Fatal(err)
	}
	run := Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: task.Attempt, Round: 1, Stage: "maestro", StartedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	if _, err := s.StartRun(ctx, run); err != nil {
		t.Fatalf("maestro must use current task attempt: %v", err)
	}
	run.Attempt = -1
	if _, err := s.StartRun(ctx, run); err == nil {
		t.Fatal("negative maestro attempt accepted")
	}
	run.Attempt = 0
	run.Stage = "implement"
	if _, err := s.StartRun(ctx, run); err == nil {
		t.Fatal("attempt zero accepted for ordinary stage")
	}
	after, err := s.Task(ctx, ref)
	if err != nil || after.Attempt != 0 || after.Status != graph.ReadyStatus {
		t.Fatalf("maestro start changed task: %+v %v", after, err)
	}
}

func TestMaestroRunQueries(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	if _, err := s.LastSucceededMaestroRun(ctx, ref); !errors.Is(err, ErrRunNotFound) {
		t.Fatalf("empty successful maestro query: %v", err)
	}
	if count, err := s.CountMaestroRuns(ctx, ref); err != nil || count != 0 {
		t.Fatalf("empty count: %d %v", count, err)
	}
	if messages, err := s.OperatorMessages(ctx, ref); err != nil || len(messages) != 0 {
		t.Fatalf("empty messages: %+v %v", messages, err)
	}
	if seq, err := s.MaestroLimitSeq(ctx, ref); err != nil || seq != 0 {
		t.Fatalf("absent limit note: %d %v", seq, err)
	}
}

func TestMaestroRunHistoryAndCounts(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	first := actionRun(t, s, ref, "maestro", "")
	for _, failure := range []graph.Failure{graph.ProviderUnavailable, graph.ProviderRejected, graph.Interrupted, graph.BudgetExhausted, graph.NoProgress, graph.ToolDenied, graph.InternalError} {
		actionRun(t, s, ref, "maestro", failure)
	}
	latest := actionRun(t, s, ref, "maestro", "")
	actionRun(t, s, ref, "implement", "")
	actionRun(t, s, graph.TaskRef{GoalID: "g", ID: "b"}, "maestro", "")
	id, err := s.StartRun(ctx, Run{GoalID: "g", TaskID: "a", Attempt: 1, Round: 10, Stage: "maestro", StartedAt: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	run, err := s.LastSucceededMaestroRun(ctx, ref)
	if err != nil || run.ID != latest || run.ID == first {
		t.Fatalf("successful maestro: %+v %v", run, err)
	}
	runs, err := s.MaestroRuns(ctx, ref)
	if err != nil || len(runs) != 10 || runs[0].ID != first || runs[9].ID != id {
		t.Fatalf("maestro history: %+v %v", runs, err)
	}
	for _, tc := range []struct {
		failures []graph.Failure
		want     int
	}{
		{nil, 10},
		{[]graph.Failure{graph.ProviderUnavailable, graph.ProviderRejected, graph.Interrupted}, 3},
		{[]graph.Failure{graph.BudgetExhausted, graph.NoProgress, graph.ToolDenied, graph.InternalError}, 4},
		{[]graph.Failure{graph.ProviderUnavailable}, 1},
		{[]graph.Failure{graph.GateFailed}, 0},
		{[]graph.Failure{""}, 3},
	} {
		count, err := s.CountMaestroRuns(ctx, ref, tc.failures...)
		if err != nil || count != tc.want {
			t.Fatalf("count %v: %d %v, want %d", tc.failures, count, err, tc.want)
		}
	}
}

func TestMaestroNoteQueries(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	first := actionRun(t, s, ref, "implement", "")
	latest := actionRun(t, s, ref, "maestro", "")
	other := actionRun(t, s, graph.TaskRef{GoalID: "g", ID: "b"}, "maestro", "")
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, note := range []struct {
		id            int64
		kind, payload string
		at            time.Time
	}{
		{first, "note", `{"operator_message":{"by":"human","text":"later"}}`, at.Add(time.Hour)},
		{latest, "note", `{"operator_message":{"by":"human","text":"earlier"}}`, at},
		{first, "note", `{"operator_message":{"by":"human","text":"same time"}}`, at},
		{first, "note", `{"operator_action":{"action":"retry"}}`, at},
		// The usage trigger parses note JSON at INSERT. A JSON scalar still
		// lacks message/limit fields and must be excluded from both queries.
		{first, "note", `"not an object"`, at},
		{other, "note", `{"operator_message":{"by":"human","text":"other task"},"maestro":"limit reached"}`, at},
		{first, "tool_result", `{"operator_message":{"text":"not a note"},"maestro":"limit reached"}`, at},
	} {
		if err := s.AppendEvent(ctx, note.id, note.kind, note.payload, note.at); err != nil {
			t.Fatal(err)
		}
	}
	messages, err := s.OperatorMessages(ctx, ref)
	if err != nil || len(messages) != 3 || messages[0].Seq != 2 || messages[1].Seq != 3 || messages[2].Seq != 1 || messages[0].RunID != latest {
		t.Fatalf("message order / scope: %+v %v", messages, err)
	}
	if seq, err := s.MaestroLimitSeq(ctx, ref); err != nil || seq != 0 {
		t.Fatalf("wrong limit note matched: %d %v", seq, err)
	}
	if err := s.AppendEvent(ctx, latest, "note", `{"reply":"done"}`, at); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(ctx, first, "note", `{"maestro":"limit reached"}`, at); err != nil {
		t.Fatal(err)
	}
	seq, err := s.MaestroLimitSeq(ctx, ref)
	if err != nil || seq != 9 {
		t.Fatalf("limit on old run must use events.seq: %d %v", seq, err)
	}
}
