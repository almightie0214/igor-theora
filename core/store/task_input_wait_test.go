package store

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func checkTaskInputWait(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	ctx := context.Background()
	at := time.Date(2026, 1, 1, 0, 0, 0, 123, time.UTC)
	run, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "implement", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	if found, err := s.HasHumanQuestion(ctx, run); err != nil || found {
		t.Fatal(found, err)
	}
	if _, err := s.BeginAnswerWait(ctx, run, at, time.Minute); err == nil {
		t.Fatal("wait without question accepted")
	}
	question := taskWaitQuestion(t, s, run, at)
	for _, row := range []struct {
		at       time.Time
		duration time.Duration
	}{{time.Time{}, time.Minute}, {at, 0}, {at, -time.Minute}} {
		if _, err := s.BeginAnswerWait(ctx, run, row.at, row.duration); err == nil {
			t.Fatal("invalid wait accepted")
		}
	}
	if found, err := s.HasHumanQuestion(ctx, run); err != nil || !found {
		t.Fatal(found, err)
	}
	checkTaskWaitWriteFailure(t, s, ref, run, at)
	wait, err := s.BeginAnswerWait(ctx, run, at, 20*time.Minute)
	if err != nil || wait.ID != question || !wait.StartedAt.Equal(at) || !wait.Deadline.Equal(at.Add(20*time.Minute)) {
		t.Fatal(wait, err)
	}
	checkTaskWaitRestart(t, s, ref, run, wait, at)
}

func checkTaskWaitWriteFailure(t *testing.T, s *Store, ref graph.TaskRef, run int64, at time.Time) {
	ctx := context.Background()
	if _, err := s.db.Exec(`CREATE TRIGGER reject_wait BEFORE INSERT ON events WHEN json_type(NEW.payload,'$.answer_wait')='object' BEGIN SELECT RAISE(ABORT,'wait write failed'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BeginAnswerWait(ctx, run, at, 20*time.Minute); err == nil {
		t.Fatal("failed wait write returned success")
	}
	if got, err := s.TaskAnswerWait(ctx, ref); err != nil || got.ID != 0 {
		t.Fatal("failed wait persisted", got, err)
	}
	if _, err := s.db.Exec(`DROP TRIGGER reject_wait`); err != nil {
		t.Fatal(err)
	}
}

func checkTaskWaitRestart(t *testing.T, s *Store, ref graph.TaskRef, run int64, wait AnswerWait, at time.Time) {
	ctx := context.Background()
	if err := s.FinishRun(ctx, run, "interrupted", graph.Interrupted, "", Usage{}, at); err != nil {
		t.Fatal(err)
	}
	next, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "implement", StartedAt: at.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.BeginAnswerWait(ctx, next, at.Add(time.Hour), time.Hour)
	if err != nil || got != wait {
		t.Fatal(got, wait, err)
	}
	stored, err := s.TaskAnswerWait(ctx, ref)
	if err != nil || stored != wait {
		t.Fatal(stored, err)
	}
	if err := s.AppendEvent(ctx, next, "model_request", `{"Items":[]}`, at); err != nil {
		t.Fatal(err)
	}
	if got, err := s.TaskAnswerWait(ctx, ref); err != nil || got.ID != 0 {
		t.Fatal("completed wait remained active", got, err)
	}
	if got, err := s.BeginAnswerWait(ctx, next, at.Add(2*time.Hour), time.Hour); err != nil || got != wait {
		t.Fatal("repeated wait extended deadline", got, err)
	}
	checkTaskWaitInput(t, s, ref, next, wait, at)
}

func taskWaitQuestion(t *testing.T, s *Store, parent int64, at time.Time) int64 {
	ctx := context.Background()
	body := `{"advisor_question":"Which choice?"}`
	if err := s.AppendEvent(ctx, parent, "note", body, at); err != nil {
		t.Fatal(err)
	}
	events, err := s.Events(ctx, parent)
	if err != nil {
		t.Fatal(err)
	}
	source := events[len(events)-1].Seq
	child, err := s.StartAdvisor(ctx, parent, source, "question", body, at)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(map[string]any{"request_id": source, "verdict": "human", "summary": "choice needed", "instruction": "choose", "reason": "human decision"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishAdvisor(ctx, child.ID, "succeeded", "", string(data), Usage{}, at); err != nil {
		t.Fatal(err)
	}
	events, err = s.Events(ctx, child.ID)
	if err != nil {
		t.Fatal(err)
	}
	return events[len(events)-1].Seq
}

func checkTaskWaitInput(t *testing.T, s *Store, ref graph.TaskRef, run int64, wait AnswerWait, at time.Time) {
	ctx := context.Background()
	query := `INSERT INTO task_inputs(goal_id,task_id,kind,body,created_at,source_question) VALUES(?,?,'human_answer','answer',?,?)`
	if _, err := s.db.Exec(query, ref.GoalID, ref.ID, timestamp(at), wait.ID-1); err != nil {
		t.Fatal(err)
	}
	if input, err := s.AnswerWaitInput(ctx, ref); err != nil || input != 0 {
		t.Fatal(input, err)
	}
	result, err := s.db.Exec(query, ref.GoalID, ref.ID, timestamp(at), wait.ID)
	if err != nil {
		t.Fatal(err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	if input, err := s.AnswerWaitInput(ctx, ref); err != nil || input != id {
		t.Fatal(input, id, err)
	}
	if found, err := s.HasHumanQuestion(ctx, run); err != nil || found {
		t.Fatal(found, err)
	}
	if _, err := s.db.Exec(`UPDATE task_inputs SET delivered_run=? WHERE id=?`, run, id); err != nil {
		t.Fatal(err)
	}
	if input, err := s.AnswerWaitInput(ctx, ref); err != nil || input != 0 {
		t.Fatal(input, err)
	}
	checkTaskWaitAttempt(t, s, ref, run, at)
}

func checkTaskWaitAttempt(t *testing.T, s *Store, ref graph.TaskRef, run int64, at time.Time) {
	ctx := context.Background()
	if _, err := s.db.Exec(`UPDATE run_control SET task_inputs_active=1 WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	if got, err := s.BeginAnswerWait(ctx, run, at, time.Minute); err != nil || got.ID != 0 {
		t.Fatal("input winning wait admission was not returned", got, err)
	}
	if _, err := s.db.Exec(`UPDATE tasks SET attempt=2 WHERE goal_id=? AND id=?`, ref.GoalID, ref.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := s.TaskAnswerWait(ctx, ref); err != nil || got.ID != 0 {
		t.Fatal(got, err)
	}
	if _, err := s.BeginAnswerWait(ctx, run, at, time.Minute); err == nil {
		t.Fatal("stale implementation accepted")
	}
}
