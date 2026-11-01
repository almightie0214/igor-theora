package store

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func checkHumanQuestionExecution(t *testing.T) {
	for _, boundary := range []string{"retry", "prepare"} {
		t.Run(boundary, func(t *testing.T) { checkHumanQuestionNewExecution(t, boundary) })
	}
	t.Run("old answer has no dispatch priority", checkHumanQuestionOldAnswer)
}

func checkHumanQuestionNewExecution(t *testing.T, boundary string) {
	s := newStore(t)
	ref, old, first := humanQuestionTask(t, s)
	ctx := context.Background()
	at := time.Date(2026, 1, 1, 0, 1, 0, 0, time.UTC)
	wait, err := s.BeginAnswerWait(ctx, old, at, 20*time.Minute)
	if err != nil || wait.ID != first {
		t.Fatal(wait, err)
	}
	source, err := s.RecordAdvisorQuestion(ctx, old, "late", "delayed question", "", at)
	designError(t, err, nil)
	child, err := s.StartAdvisor(ctx, old, source.Seq, "question", source.Payload, at)
	designError(t, err, nil)
	if err := s.FinishRun(ctx, old, "failed", graph.ReviewRejected, "", Usage{}, at); err != nil {
		t.Fatal(err)
	}
	next := humanQuestionBeginExecution(t, s, ref, boundary, at)
	_, err = s.db.Exec(`UPDATE tasks SET execution_selected=1 WHERE goal_id=? AND id=?`, ref.GoalID, ref.ID)
	designError(t, err, nil)
	result := fmt.Sprintf(`{"request_id":%d,"verdict":"human","summary":"late","instruction":"choose","reason":"human decision"}`, source.Seq)
	designError(t, s.FinishAdvisor(ctx, child.ID, "succeeded", "", result, Usage{}, at.Add(3*time.Minute)), nil)
	checkHumanQuestionOldExecution(t, s, ref, old, next, at)
	if err := s.Tell(ctx, ref, "ordinary in new execution", "human"); err != nil {
		t.Fatal(err)
	}
	inputCount(t, s.db, `SELECT COUNT(*) FROM task_inputs WHERE kind='tell' AND source_question IS NULL AND body='ordinary in new execution'`, 1)
	inputs, err := s.PendingTaskInputs(ctx, next)
	if err != nil || len(inputs) != 1 {
		t.Fatal(inputs, err)
	}
	if err := s.AppendTaskRequest(ctx, next, `{"Items":[]}`, []int64{inputs[0].ID}, at.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	checkHumanQuestionNewQuestion(t, s, ref, next, first, inputs[0].ID, at)
}

func humanQuestionBeginExecution(t *testing.T, s *Store, ref graph.TaskRef, boundary string, at time.Time) int64 {
	ctx := context.Background()
	if boundary == "retry" {
		// Seed the historical boundary; consuming failures now require a source-bound choice.
		if _, err := s.db.Exec(`INSERT INTO events(run_id,at,kind,payload)
 SELECT MAX(id),?,'note','{"operator_action":{"by":"human","action":"retry"}}' FROM runs WHERE goal_id=? AND task_id=?`, timestamp(at), ref.GoalID, ref.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.Exec(`UPDATE tasks SET status='ready',attempt=0,blocked_reason=NULL WHERE goal_id=? AND id=?`, ref.GoalID, ref.ID); err != nil {
			t.Fatal(err)
		}
		task := moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
		if task.Attempt != 1 {
			t.Fatal("retry did not reuse attempt one", task)
		}
	} else {
		prepare := humanQuestionRun(t, s, ref, "prepare", 1, at.Add(time.Minute))
		if err := s.FinishRun(ctx, prepare, "succeeded", "", "", Usage{}, at.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
		attempt := 1
		runs, err := s.Runs(ctx, ref, &attempt)
		if err != nil || len(runs) != 1 || runs[0].ID != prepare {
			t.Fatal("prepare did not start a canonical execution", runs, err)
		}
	}
	return humanQuestionRun(t, s, ref, "implement", 1, at.Add(2*time.Minute))
}

func checkHumanQuestionNewQuestion(t *testing.T, s *Store, ref graph.TaskRef, next, first, delivered int64, at time.Time) {
	ctx := context.Background()
	second := taskWaitQuestion(t, s, next, at.Add(4*time.Minute))
	questions, err := s.HumanQuestions(ctx, ref)
	if err != nil || len(questions) != 1 || questions[0].Seq != second {
		t.Fatal("new question was mixed with old execution", questions, err)
	}
	wait, err := s.BeginAnswerWait(ctx, next, at.Add(5*time.Minute), time.Hour)
	if err != nil || wait.ID != second || !wait.Deadline.Equal(at.Add(65*time.Minute)) {
		t.Fatal("new question inherited old wait", wait, err)
	}
	if err := s.Tell(ctx, ref, "answer current question", "human"); err != nil {
		t.Fatal(err)
	}
	inputCount(t, s.db, fmt.Sprintf(`SELECT COUNT(*) FROM task_inputs WHERE kind='human_answer' AND source_question=%d`, second), 1)
	inputCount(t, s.db, fmt.Sprintf(`SELECT COUNT(*) FROM task_inputs WHERE source_question=%d`, first), 0)
	inputCount(t, s.db, fmt.Sprintf(`SELECT COUNT(*) FROM human_questions WHERE id=%d`, first), 1)
	if id, err := s.AnswerWaitInput(ctx, ref); err != nil || id <= delivered {
		t.Fatal("current answer was not available for dispatch", id, err)
	}
}

func checkHumanQuestionOldExecution(t *testing.T, s *Store, ref graph.TaskRef, old, next int64, at time.Time) {
	ctx := context.Background()
	if questions, err := s.HumanQuestions(ctx, ref); err != nil || len(questions) != 0 {
		t.Error("old execution question remained visible", questions, err)
	}
	for _, run := range []int64{old, next} {
		if found, err := s.HasHumanQuestion(ctx, run); err != nil || found {
			t.Error("old question applied to implementation", run, found, err)
		}
		if wait, err := s.BeginAnswerWait(ctx, run, at.Add(2*time.Minute), time.Hour); err == nil {
			t.Error("wait accepted without a current question", run, wait)
		}
	}
	if wait, err := s.TaskAnswerWait(ctx, ref); err != nil || wait.ID != 0 {
		t.Error("old execution wait remained current", wait, err)
	}
	if id, err := s.AnswerWaitInput(ctx, ref); err != nil || id != 0 {
		t.Error("old execution answer received priority", id, err)
	}
}

func humanQuestionRun(t *testing.T, s *Store, ref graph.TaskRef, stage string, round int, at time.Time) int64 {
	run, err := s.StartRun(context.Background(), Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: round, Stage: stage, StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func checkHumanQuestionExecutionContinuity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "questions.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if s != nil {
			s.Close()
		}
	}()
	ref, old, question := humanQuestionTask(t, s)
	ctx := context.Background()
	at := time.Date(2026, 1, 1, 0, 1, 0, 0, time.UTC)
	wait, err := s.BeginAnswerWait(ctx, old, at, 20*time.Minute)
	if err != nil || wait.ID != question {
		t.Fatal(wait, err)
	}
	if err := s.FinishRun(ctx, old, "interrupted", graph.Interrupted, "", Usage{}, at); err != nil {
		t.Fatal(err)
	}
	moveTask(t, s, ref, graph.Event{Kind: graph.UserStopped})
	checkHumanQuestionCurrentWait(t, s, ref, question, wait)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	checkHumanQuestionCurrentWait(t, s, ref, question, wait)
	moveTask(t, s, ref, graph.Event{Kind: graph.ExecutionStarted, AllDependenciesDone: true})
	prepare := humanQuestionRun(t, s, ref, "prepare", 1, at.Add(time.Minute))
	if err := s.FinishRun(ctx, prepare, "succeeded", "", "", Usage{}, at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	checkHumanQuestionCurrentWait(t, s, ref, question, wait)
	for _, round := range []int{1, 2} {
		old = checkHumanQuestionContinuedRun(t, s, ref, old, question, wait, round, at)
	}
}

func checkHumanQuestionContinuedRun(t *testing.T, s *Store, ref graph.TaskRef, old, question int64, wait AnswerWait, round int, at time.Time) int64 {
	ctx := context.Background()
	next := humanQuestionRun(t, s, ref, "implement", round, at.Add(time.Duration(round)*time.Hour))
	if found, err := s.HasHumanQuestion(ctx, next); err != nil || !found {
		t.Fatal("same execution lost its question", round, found, err)
	}
	if _, err := s.BeginAnswerWait(ctx, old, at.Add(time.Hour), time.Hour); err == nil {
		t.Error("stale implementation could wait")
	}
	got, err := s.BeginAnswerWait(ctx, next, at.Add(time.Duration(round)*time.Hour), time.Hour)
	if err != nil || got != wait {
		t.Fatal("same execution changed its deadline", round, got, wait, err)
	}
	checkHumanQuestionCurrentWait(t, s, ref, question, wait)
	if err := s.FinishRun(ctx, next, "succeeded", "", "", Usage{}, at.Add(time.Duration(round)*time.Hour)); err != nil {
		t.Fatal(err)
	}
	return next
}

func checkHumanQuestionOldAnswer(t *testing.T) {
	s := newStore(t)
	ref, old, question := humanQuestionTask(t, s)
	ctx := context.Background()
	at := time.Date(2026, 1, 1, 0, 1, 0, 0, time.UTC)
	if wait, err := s.BeginAnswerWait(ctx, old, at, 20*time.Minute); err != nil || wait.ID != question {
		t.Fatal(wait, err)
	}
	if err := s.Tell(ctx, ref, "late answer to previous execution", "human"); err != nil {
		t.Fatal(err)
	}
	inputCount(t, s.db, fmt.Sprintf(`SELECT COUNT(*) FROM task_inputs WHERE kind='human_answer' AND source_question=%d AND delivered_run IS NULL`, question), 1)
	if err := s.FinishRun(ctx, old, "failed", graph.ReviewRejected, "", Usage{}, at); err != nil {
		t.Fatal(err)
	}
	humanQuestionBeginExecution(t, s, ref, "retry", at)
	if id, err := s.AnswerWaitInput(ctx, ref); err != nil || id != 0 {
		t.Fatal("old answer gained new execution dispatch priority", id, err)
	}
	inputCount(t, s.db, fmt.Sprintf(`SELECT COUNT(*) FROM task_inputs WHERE source_question=%d AND delivered_run IS NULL`, question), 1)
}

func checkHumanQuestionCurrentWait(t *testing.T, s *Store, ref graph.TaskRef, question int64, wait AnswerWait) {
	ctx := context.Background()
	if questions, err := s.HumanQuestions(ctx, ref); err != nil || len(questions) != 1 || questions[0].Seq != question {
		t.Fatal("current execution question was not retained", questions, err)
	}
	all, err := s.HumanQuestionsByTask(ctx)
	designError(t, err, nil)
	one, err := s.HumanQuestions(ctx, ref)
	designError(t, err, nil)
	if !reflect.DeepEqual(all[ref.GoalID+"/"+ref.ID], one) {
		t.Fatal("bulk question scope differs", all, one)
	}
	if got, err := s.TaskAnswerWait(ctx, ref); err != nil || got != wait {
		t.Fatal("current execution wait was not retained", got, wait, err)
	}
}
