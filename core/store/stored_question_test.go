package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

const storedQuestionPayload = `{"stored_question":true,"human_question":{"summary":"Choose?","instruction":"context","reason":"needs_input"}}`

func TestStoredQuestionReader(t *testing.T) {
	t.Run("installation keeps existing question path", checkStoredQuestionInstallation)
	for _, stage := range []string{"implement", "merge"} {
		for _, state := range []string{"answer_wait", "user_stop", "unselected", "done", "closed"} {
			t.Run(stage+"/"+state, func(t *testing.T) { checkStoredQuestionState(t, stage, state) })
		}
	}
	t.Run("saved answer and execution boundary", checkStoredQuestionSavedAnswer)
	t.Run("answer write rollback", checkStoredQuestionRollback)
	for _, first := range []string{"answer", "stop"} {
		t.Run(first+" wins writer lock", func(t *testing.T) { checkStoredQuestionStop(t, first) })
	}
}

func storedQuestionNote(t *testing.T, db *sql.DB, run int64) int64 {
	result, err := db.Exec(`INSERT INTO events(run_id,at,kind,payload) VALUES(?,'2026-01-01T00:00:00Z','note',?)`, run, storedQuestionPayload)
	if err != nil {
		t.Fatal(err)
	}
	seq, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	return seq
}

func storedQuestionTask(t *testing.T, stage, state string) (*Store, string, graph.TaskRef, int64, int64) {
	s, path := newExecutionStore(t)
	ref := addTasks(t, s)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	run := actionRun(t, s, ref, stage, graph.NeedsInput)
	question := storedQuestionNote(t, s.db, run)
	humanQuestionActive(t, s)
	status, reason, blocked, selected := "paused", state, "", 1
	switch state {
	case "unselected":
		reason, selected = "user_stop", 0
	case "done":
		status, reason = "done", ""
	case "closed":
		status, reason, blocked = "blocked", "", "closed: finished"
	}
	if _, err := s.db.Exec(`UPDATE tasks SET status=?,pause_reason=?,blocked_reason=?,execution_selected=? WHERE goal_id=? AND id=?`, status, reason, blocked, selected, ref.GoalID, ref.ID); err != nil {
		t.Fatal(err)
	}
	return s, path, ref, run, question
}

func checkStoredQuestionInstallation(t *testing.T) {
	s, path := newExecutionStore(t)
	ref, run := askedTask(t, s)
	humanQuestionActive(t, s)
	before := goalUpdateSnapshot(t, s)
	opened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	if before != goalUpdateSnapshot(t, opened) {
		t.Fatal("reader installation changed existing question history or state")
	}
	if questions, err := opened.HumanQuestions(context.Background(), ref); err != nil || len(questions) != 0 {
		t.Fatal("reader synthesized a question marker", questions, err)
	}
	if err := opened.Answer(context.Background(), ref, "existing answer", "human"); err != nil {
		t.Fatal(err)
	}
	task, err := s.Task(context.Background(), ref)
	if err != nil || task.Status != graph.ReadyStatus || task.Attempt != 1 {
		t.Fatal("existing answer path stopped working", task, err)
	}
	inputCount(t, s.db, fmt.Sprintf(`SELECT COUNT(*) FROM events WHERE run_id=%d AND payload->>'$.operator_answer.Answer'='existing answer'`, run), 1)
}

func checkStoredQuestionState(t *testing.T, stage, state string) {
	s, path, ref, run, question := storedQuestionTask(t, stage, state)
	ctx := context.Background()
	before, err := s.Task(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	writer := writerWaitDB(t, path)
	opened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	visible := state != "done" && state != "closed"
	checkStoredQuestionRead(t, opened, ref, run, question, visible)
	seq := inputEvent(t, writer, run, "old writer answer")
	checkStoredQuestionAnswer(t, opened, ref, seq, question, visible)
	after, err := opened.Task(ctx, ref)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("answer changed state or attempt", before, after, err)
	}
	selected := int64(1)
	if state == "unselected" {
		selected = 0
	}
	inputCount(t, s.db, `SELECT execution_selected FROM tasks WHERE goal_id='g' AND id='a'`, selected)
	if questions, err := opened.HumanQuestions(ctx, ref); err != nil || len(questions) != 0 {
		t.Fatal("answered question stayed open", questions, err)
	}
}

func checkStoredQuestionRead(t *testing.T, s *Store, ref graph.TaskRef, run, question int64, visible bool) {
	questions, err := s.HumanQuestions(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	var want []HumanQuestion
	if visible {
		want = []HumanQuestion{{Seq: question, RunID: run, Summary: "Choose?", Instruction: "context", Reason: "needs_input", At: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}}
	}
	if !reflect.DeepEqual(questions, want) {
		t.Fatal("stored question identity or original content lost", questions, want)
	}
	if wait, err := s.TaskAnswerWait(context.Background(), ref); err != nil || wait.ID != 0 {
		t.Fatal("historical question invented a timed wait", wait, err)
	}
}

func checkStoredQuestionAnswer(t *testing.T, s *Store, ref graph.TaskRef, seq, question int64, visible bool) {
	var kind string
	var source sql.NullInt64
	var id int64
	if err := s.db.QueryRow(`SELECT id,kind,source_question FROM task_inputs WHERE source_event=?`, seq).Scan(&id, &kind, &source); err != nil {
		t.Fatal(err)
	}
	if visible && (kind != "human_answer" || !source.Valid || source.Int64 != question) {
		t.Fatal("old writer did not link stored question", kind, source)
	}
	if !visible && (kind != "tell" || source.Valid) {
		t.Fatal("terminal task question reopened", kind, source)
	}
	want := int64(0)
	if visible {
		want = id
	}
	if got, err := s.AnswerWaitInput(context.Background(), ref); err != nil || got != want {
		t.Fatal("answer without timed wait not available", got, want, err)
	}
}

func checkStoredQuestionSavedAnswer(t *testing.T) {
	s, path, ref, run, question := storedQuestionTask(t, "merge", "answer_wait")
	if _, err := s.db.Exec(`INSERT INTO task_inputs(goal_id,task_id,kind,body,created_at,source_run,source_question) VALUES(?,?,'human_answer','already saved','2026-01-01T00:00:00Z',?,?)`, ref.GoalID, ref.ID, run, question); err != nil {
		t.Fatal(err)
	}
	opened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	ctx := context.Background()
	if got, err := opened.HumanQuestions(ctx, ref); err != nil || len(got) != 0 {
		t.Fatal("saved answer reopened on reader installation", got, err)
	}
	if got, err := opened.AnswerWaitInput(ctx, ref); err != nil || got == 0 {
		t.Fatal("saved answer disappeared on reader installation", got, err)
	}
	moveTask(t, s, ref, graph.Event{Kind: graph.ExecutionStarted, AllDependenciesDone: true})
	at := time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC)
	next := humanQuestionRun(t, s, ref, "implement", 1, at)
	inputs, err := opened.PendingTaskInputs(ctx, next)
	if err != nil || len(inputs) != 1 || !strings.HasSuffix(inputs[0].Body, "\nHuman answer:\nalready saved") {
		t.Fatal("prepared implementation cannot read saved answer", inputs, err)
	}
	if !strings.Contains(inputs[0].Body, fmt.Sprintf("Human question %d (run %d):\n%s", question, run, storedQuestionPayload)) || !strings.Contains(inputs[0].Body, "Answer source event ") {
		t.Fatal("saved answer source missing", inputs)
	}
	if err := opened.AppendTaskRequest(ctx, next, `{"Items":[]}`, []int64{inputs[0].ID}, at); err != nil {
		t.Fatal(err)
	}
	if got, err := s.AnswerWaitInput(ctx, ref); err != nil || got != 0 {
		t.Fatal("delivered answer retained dispatch priority", got, err)
	}
	checkStoredQuestionRetiredAnswer(t, opened, ref, next, inputs[0].ID)
}

func checkStoredQuestionRetiredAnswer(t *testing.T, s *Store, ref graph.TaskRef, next, delivered int64) {
	ctx := context.Background()
	second := storedQuestionNote(t, s.db, next)
	if questions, err := s.HumanQuestions(ctx, ref); err != nil || len(questions) != 1 || questions[0].Seq != second {
		t.Fatal("next stored question not current", questions, second, err)
	}
	if err := s.Tell(ctx, ref, "answer before retry", "human"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.AnswerWaitInput(ctx, ref); err != nil || got <= delivered {
		t.Fatal(got, err)
	}
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.ReviewRejected, MaxAttempts: 1})
	if err := s.Retry(ctx, ref, "human"); err != nil {
		t.Fatal(err)
	}
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	if got, err := s.AnswerWaitInput(ctx, ref); err != nil || got != 0 {
		t.Fatal("retired execution answer gained priority", got, err)
	}
	inputCount(t, s.db, fmt.Sprintf(`SELECT COUNT(*) FROM task_inputs WHERE source_question=%d AND delivered_run IS NULL`, second), 1)
}

func checkStoredQuestionRollback(t *testing.T) {
	s, path, ref, run, question := storedQuestionTask(t, "implement", "answer_wait")
	writer := writerWaitDB(t, path)
	if _, err := s.db.Exec(`CREATE TRIGGER reject_stored_answer BEFORE INSERT ON task_inputs WHEN NEW.kind='human_answer' BEGIN SELECT RAISE(ABORT,'answer failed'); END`); err != nil {
		t.Fatal(err)
	}
	before := goalUpdateSnapshot(t, s)
	_, err := writer.Exec(`INSERT INTO events(run_id,at,kind,payload) VALUES(?,'2026-01-01T00:00:00Z','note','{"operator_message":{"text":"answer"}}')`, run)
	if err == nil {
		t.Fatal("old writer accepted failed answer link")
	}
	if before != goalUpdateSnapshot(t, s) {
		t.Fatal("failed answer changed source history or task")
	}
	inputCount(t, writer, `SELECT COUNT(*) FROM task_inputs`, 0)
	questions, err := s.HumanQuestions(context.Background(), ref)
	if err != nil || len(questions) != 1 || questions[0].Seq != question {
		t.Fatal("rollback lost question", questions, err)
	}
}

func checkStoredQuestionStop(t *testing.T, first string) {
	s, path, ref, run, question := storedQuestionTask(t, "implement", "answer_wait")
	other := writerWaitDB(t, path)
	const stop = `UPDATE tasks SET execution_selected=0,command_generation=command_generation+1 WHERE goal_id='g' AND id='a'`
	const answer = `INSERT INTO events(run_id,at,kind,payload) VALUES(?,'2026-01-01T00:00:00Z','note','{"operator_message":{"text":"answer"}}')`
	var collision error
	if first == "answer" {
		wrapWriterWait(t, s, path, nil, func() { _, collision = other.Exec(stop) })
		if err := s.Tell(context.Background(), ref, "answer", "human"); err != nil {
			t.Fatal(err)
		}
	} else {
		tx, err := s.db.BeginTx(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		if _, err := tx.Exec(stop); err != nil {
			t.Fatal(err)
		}
		_, collision = other.Exec(answer, run)
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	var coded interface{ Code() int }
	if !errors.As(collision, &coded) || coded.Code()&255 != 5 {
		t.Fatal("competing writer did not reach locked operation", collision)
	}
	if first == "answer" {
		if _, err := other.Exec(stop); err != nil {
			t.Fatal(err)
		}
	} else if _, err := other.Exec(answer, run); err != nil {
		t.Fatal(err)
	}
	task, err := s.Task(context.Background(), ref)
	if err != nil || task.Status != graph.Paused || task.PauseReason != graph.UserStop {
		t.Fatal("answer undid stop", task, err)
	}
	inputCount(t, s.db, `SELECT execution_selected FROM tasks WHERE goal_id='g' AND id='a'`, 0)
	inputCount(t, s.db, fmt.Sprintf(`SELECT COUNT(*) FROM task_inputs WHERE source_question=%d AND kind='human_answer' AND delivered_run IS NULL`, question), 1)
}
