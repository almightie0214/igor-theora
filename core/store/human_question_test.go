package store

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestHumanQuestionInput(t *testing.T) {
	t.Run("question order and ordinary input", checkHumanQuestionOrder)
	t.Run("installed trigger and open writer", checkHumanQuestionWriters)
	for _, state := range []string{"answer_wait", "user_stop", "blocked"} {
		t.Run(state, func(t *testing.T) { checkHumanQuestionState(t, state) })
	}
	t.Run("input failure leaves question open", checkHumanQuestionFailure)
	t.Run("execution boundary", checkHumanQuestionExecution)
	t.Run("execution continuity", checkHumanQuestionExecutionContinuity)
	t.Run("Task candidates before unrelated history", checkHumanQuestionScope)
}

func humanQuestionTask(t *testing.T, s *Store) (graph.TaskRef, int64, int64) {
	ref := addTasks(t, s)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	run, err := s.StartRun(context.Background(), Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "implement", StartedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	question := taskWaitQuestion(t, s, run, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	return ref, run, question
}

func humanQuestionActive(t *testing.T, s *Store) {
	if _, err := s.db.Exec(`UPDATE run_control SET task_inputs_active=1`); err != nil {
		t.Fatal(err)
	}
}

func checkHumanQuestionOrder(t *testing.T) {
	s := newStore(t)
	ref, run, first := humanQuestionTask(t, s)
	ctx := context.Background()
	if got, err := s.HumanQuestions(ctx, ref); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
	if err := s.Tell(ctx, ref, "inactive", "human"); err != nil {
		t.Fatal(err)
	}
	inputCount(t, s.db, `SELECT COUNT(*) FROM task_inputs WHERE kind='tell' AND source_question IS NULL`, 1)
	humanQuestionActive(t, s)
	second := taskWaitQuestion(t, s, run, time.Date(2026, 1, 1, 0, 1, 0, 0, time.UTC))
	checkHumanQuestionListing(t, s, ref, first, second)
	checkHumanQuestionIdentity(t, s)
	for _, seq := range []int64{first, second} {
		if err := s.Tell(ctx, ref, fmt.Sprint(seq), "human"); err != nil {
			t.Fatal(err)
		}
		inputCount(t, s.db, fmt.Sprintf(`SELECT COUNT(*) FROM task_inputs WHERE kind='human_answer' AND source_question=%d AND body='%d'`, seq, seq), 1)
	}
	if found, err := s.HasHumanQuestion(ctx, run); err != nil || found {
		t.Fatal(found, err)
	}
	if got, err := s.HumanQuestions(ctx, ref); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
	if err := s.Tell(ctx, ref, "ordinary", "human"); err != nil {
		t.Fatal(err)
	}
	inputCount(t, s.db, `SELECT COUNT(*) FROM task_inputs WHERE kind='tell' AND source_question IS NULL`, 3)
	checkHumanQuestionAttempt(t, s, ref, run)
}

func checkHumanQuestionListing(t *testing.T, s *Store, ref graph.TaskRef, first, second int64) {
	got, err := s.HumanQuestions(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	var firstRun, secondRun int64
	if err := s.db.QueryRow(`SELECT run_id FROM events WHERE seq=?`, first).Scan(&firstRun); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow(`SELECT run_id FROM events WHERE seq=?`, second).Scan(&secondRun); err != nil {
		t.Fatal(err)
	}
	want := []HumanQuestion{
		{Seq: first, RunID: firstRun, Summary: "choice needed", Instruction: "choose", Reason: "human decision", At: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)},
		{Seq: second, RunID: secondRun, Summary: "choice needed", Instruction: "choose", Reason: "human decision", At: time.Date(2026, 1, 1, 0, 1, 0, 0, time.UTC)},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatal(got, want)
	}
}

func checkHumanQuestionIdentity(t *testing.T, s *Store) {
	ctx := context.Background()
	for _, bad := range []graph.TaskRef{{}, {GoalID: "g"}, {ID: "a"}} {
		if _, err := s.HumanQuestions(ctx, bad); err == nil {
			t.Fatal("accepted incomplete task", bad)
		}
	}
	other := graph.TaskRef{GoalID: "g", ID: "b"}
	if err := s.Tell(ctx, other, "before first run", "human"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.HumanQuestions(ctx, other); err != nil || len(got) != 0 {
		t.Fatal("question crossed task identity", got, err)
	}
}

func checkHumanQuestionAttempt(t *testing.T, s *Store, ref graph.TaskRef, run int64) {
	ctx := context.Background()
	taskWaitQuestion(t, s, run, time.Date(2026, 1, 1, 0, 2, 0, 0, time.UTC))
	if _, err := s.db.Exec(`UPDATE tasks SET attempt=2 WHERE goal_id='g' AND id='a'`); err != nil {
		t.Fatal(err)
	}
	if got, err := s.HumanQuestions(ctx, ref); err != nil || len(got) != 0 {
		t.Fatal("old attempt question remained current", got, err)
	}
}

func checkHumanQuestionWriters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "questions.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ref, run, first := humanQuestionTask(t, s)
	second := taskWaitQuestion(t, s, run, time.Date(2026, 1, 1, 0, 1, 0, 0, time.UTC))
	humanQuestionActive(t, s)
	const previous = `DROP INDEX runs_parent;
 DROP TRIGGER task_inputs_add;
 CREATE TRIGGER task_inputs_add AFTER INSERT ON events
 WHEN NEW.kind='note' AND CASE WHEN json_valid(NEW.payload) THEN json_type(NEW.payload,'$.operator_message') END='object' BEGIN
 INSERT INTO task_inputs(goal_id,task_id,kind,body,created_at,source_event,source_run)
 SELECT goal_id,task_id,'tell',NEW.payload->>'$.operator_message.text',NEW.at,NEW.seq,NEW.run_id FROM runs WHERE id=NEW.run_id; END`
	if _, err := s.db.Exec(previous); err != nil {
		t.Fatal(err)
	}
	writer := writerWaitDB(t, path)
	opened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	inputCount(t, opened.db, `SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name='runs_parent'`, 1)
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	lane := advisorSourceLane(t, s, run, at)
	nested := advisorSourceLane(t, s, lane, at)
	inputEvent(t, writer, nested, "open writer")
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	writer, err = sql.Open("sqlite", writerDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	inputEvent(t, writer, run, "reopened writer")
	for _, row := range [][2]int64{{first, nested}, {second, run}} {
		inputCount(t, s.db, fmt.Sprintf(`SELECT COUNT(*) FROM task_inputs WHERE goal_id='g' AND task_id='a' AND kind='human_answer' AND source_question=%d AND source_run=%d AND source_event IS NOT NULL`, row[0], row[1]), 1)
	}
	if questions, err := opened.HumanQuestions(context.Background(), ref); err != nil || len(questions) != 0 {
		t.Fatal(questions, err)
	}
}

func checkHumanQuestionState(t *testing.T, state string) {
	s := newStore(t)
	ref, _, seq := humanQuestionTask(t, s)
	humanQuestionActive(t, s)
	status, reason := "paused", state
	if state == "blocked" {
		status, reason = "blocked", ""
	}
	if _, err := s.db.Exec(`UPDATE tasks SET status=?,pause_reason=?,blocked_reason=CASE WHEN ?='blocked' THEN 'review_rejected: limit' ELSE '' END WHERE goal_id='g' AND id='a'`, status, reason, status); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	before, err := s.Task(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.HumanQuestions(ctx, ref); err != nil || len(got) != 1 || got[0].Seq != seq {
		t.Fatal(got, err)
	}
	if err := s.Tell(ctx, ref, "answer", "human"); err != nil {
		t.Fatal(err)
	}
	if err := s.Tell(ctx, ref, "general instruction", "human"); err != nil {
		t.Fatal(err)
	}
	after, err := s.Task(ctx, ref)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("tell changed task state", before, after, err)
	}
	inputCount(t, s.db, fmt.Sprintf(`SELECT COUNT(*) FROM task_inputs WHERE kind='human_answer' AND source_question=%d`, seq), 1)
	inputCount(t, s.db, `SELECT COUNT(*) FROM task_inputs WHERE kind='tell' AND source_question IS NULL`, 1)
}

func checkHumanQuestionFailure(t *testing.T) {
	s, path := newExecutionStore(t)
	ref, _, seq := humanQuestionTask(t, s)
	humanQuestionActive(t, s)
	reader, err := OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if _, err := s.db.Exec(`CREATE TRIGGER reject_answer BEFORE INSERT ON task_inputs WHEN NEW.kind='human_answer' BEGIN SELECT RAISE(ABORT,'answer failed'); END`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	before := goalUpdateSnapshot(t, s)
	if err := s.Tell(ctx, ref, "answer", "human"); err == nil {
		t.Fatal("accepted failed input insert")
	}
	if goalUpdateSnapshot(t, s) != before || goalUpdateSnapshot(t, reader) != before {
		t.Fatal("input failure left source event or task mutation")
	}
	inputCount(t, s.db, `SELECT COUNT(*) FROM task_inputs`, 0)
	if got, err := reader.HumanQuestions(ctx, ref); err != nil || len(got) != 1 || got[0].Seq != seq {
		t.Fatal(got, err)
	}
	if _, err := s.db.Exec(`DROP TRIGGER reject_answer`); err != nil {
		t.Fatal(err)
	}
	if err := s.Tell(ctx, ref, "answer", "human"); err != nil {
		t.Fatal(err)
	}
	inputCount(t, s.db, fmt.Sprintf(`SELECT COUNT(*) FROM task_inputs WHERE kind='human_answer' AND source_question=%d`, seq), 1)
}
