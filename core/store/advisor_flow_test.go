package store

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"
)

func TestAdvisorFlow(t *testing.T) {
	t.Run("question identity", checkAdvisorQuestionIdentity)
	t.Run("sources survive missing request and result link", checkAdvisorFlowSources)
	t.Run("question ownership and rollback", checkAdvisorQuestionFailure)
}

func checkAdvisorQuestionIdentity(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "questions.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	other, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	ref := addTasks(t, s)
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	run, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "implement", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	var events [2]Event
	var failures [2]error
	var wait sync.WaitGroup
	for i, db := range []*Store{s, other} {
		wait.Add(1)
		go func(i int, db *Store) {
			defer wait.Done()
			events[i], failures[i] = db.RecordAdvisorQuestion(ctx, run, "ask", "which approach?", "two choices", at)
		}(i, db)
	}
	wait.Wait()
	if failures[0] != nil || failures[1] != nil || events[0].Seq == 0 || !reflect.DeepEqual(events[0], events[1]) {
		t.Fatalf("question identity: %+v %+v", events, failures)
	}
	checkAdvisorQuestionContent(t, other, events[0], at)
}

func checkAdvisorQuestionContent(t *testing.T, s *Store, event Event, at time.Time) {
	ctx := context.Background()
	run := event.RunID
	var payload map[string]any
	if err := json.Unmarshal([]byte(event.Payload), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["advisor_question"] != "which approach?" || payload["advisor_call_id"] != "ask" || payload["context"] != "two choices" {
		t.Fatal(payload)
	}
	got, err := s.RecordAdvisorQuestion(ctx, run, "ask", "which approach?", "two choices", at.Add(time.Hour))
	if err != nil || got != event {
		t.Fatal(got, err)
	}
	for _, row := range [][2]string{{"changed question", "two choices"}, {"which approach?", "changed context"}} {
		if _, err := s.RecordAdvisorQuestion(ctx, run, "ask", row[0], row[1], at); err == nil {
			t.Fatal("changed content reused question identity", row)
		}
	}
	inputCount(t, s.db, `SELECT COUNT(*) FROM events WHERE payload->>'$.advisor_call_id'='ask'`, 1)
}

func checkAdvisorFlowSources(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	ref := addTasks(t, s)
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	run, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "implement", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	d, err := s.RecordDecision(ctx, Decision{RunID: run, Goal: ref.GoalID, Task: ref.ID, Attempt: 1, Round: 1, CallID: "decide", Situation: "choose", Choice: "small", Reason: "simple"}, at)
	if err != nil {
		t.Fatal(err)
	}
	question, err := s.RecordAdvisorQuestion(ctx, run, "ask", "which?", "context", at)
	if err != nil {
		t.Fatal(err)
	}
	for _, payload := range []string{`{"advisor_question":{}}`, `{"decision":"not a decision"}`, `{"other":"note"}`} {
		if err := s.AppendEvent(ctx, run, "note", payload, at); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := s.AdvisorSources(ctx); err != nil || len(got) != 0 {
		t.Fatal("inactive sources", got, err)
	}
	humanQuestionActive(t, s)
	d, err = s.RecordDecision(ctx, Decision{RunID: run, Goal: ref.GoalID, Task: ref.ID, Attempt: 1, Round: 1, CallID: "decide-active", Situation: "choose", Choice: "small", Reason: "simple"}, at)
	if err != nil {
		t.Fatal(err)
	}
	decision, err := s.TaskEvent(ctx, ref, d.Seq)
	if err != nil {
		t.Fatal(err)
	}
	want := []Event{question, decision}
	if got, err := s.AdvisorSources(ctx); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal("missing-request sources", got, err)
	}
	checkAdvisorFlowResult(t, s, question, want, at)
}

func checkAdvisorFlowResult(t *testing.T, s *Store, question Event, want []Event, at time.Time) {
	ctx := context.Background()
	child, err := s.StartAdvisor(ctx, question.RunID, question.Seq, "question", question.Payload, at)
	if err != nil {
		t.Fatal(err)
	}
	result := fmt.Sprintf(`{"request_id":%d,"verdict":"answer","summary":"small","instruction":"use small"}`, question.Seq)
	if err := s.FinishAdvisor(ctx, child.ID, "succeeded", "", result, Usage{}, at); err != nil {
		t.Fatal(err)
	}
	if got, err := s.AdvisorSources(ctx); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal("completed source unavailable for linking", got, err)
	}
}

func checkAdvisorQuestionFailure(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	ref := addTasks(t, s)
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	root, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "implement", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	lane, err := s.StartRun(ctx, Run{GoalID: LanesGoal, TaskID: LanesTask, Attempt: 1, Round: 1, Stage: "implement", ParentRun: root, StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	review, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "review", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		run            int64
		call, question string
	}{{root, " ", "question"}, {root, "call", " "}, {lane, "call", "question"}, {review, "call", "question"}, {999999, "call", "question"}} {
		if _, err := s.RecordAdvisorQuestion(ctx, row.run, row.call, row.question, "context", at); err == nil {
			t.Fatal("invalid question accepted", row)
		}
	}
	inputCount(t, s.db, `SELECT COUNT(*) FROM events`, 0)
	if _, err := s.db.Exec(`CREATE TRIGGER reject_question BEFORE INSERT ON events BEGIN SELECT RAISE(ABORT,'question write failed'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecordAdvisorQuestion(ctx, root, "call", "question", "context", at); err == nil {
		t.Fatal("accepted failed question insert")
	}
	inputCount(t, s.db, `SELECT COUNT(*) FROM events`, 0)
}
