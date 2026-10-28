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

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestAdvisorFlow(t *testing.T) {
	t.Run("question identity", checkAdvisorQuestionIdentity)
	t.Run("sources survive missing request and result link", checkAdvisorFlowSources)
	t.Run("question ownership and rollback", checkAdvisorQuestionFailure)
	t.Run("sources belong to their execution owner", checkAdvisorSourceOwners)
	for _, boundary := range []string{"retry", "prepare"} {
		t.Run(boundary, func(t *testing.T) { checkAdvisorSourceExecution(t, boundary) })
	}
	t.Run("only finalized results link on reset", checkAdvisorFinalizedInputs)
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
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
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
	if got, err := s.AdvisorSources(ctx, run); err != nil || len(got) != 0 {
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
	if got, err := s.AdvisorSources(ctx, run); err != nil || !reflect.DeepEqual(got, want) {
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
	if got, err := s.AdvisorSources(ctx, question.RunID); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal("completed source unavailable for linking", got, err)
	}
}

func checkAdvisorSourceOwners(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	ref := addTasks(t, s)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	humanQuestionActive(t, s)
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	prior := humanQuestionRun(t, s, ref, "implement", 1, at)
	first := advisorSourceDecision(t, s, prior, at)
	priorLane := advisorSourceLane(t, s, prior, at)
	second := advisorSourceDecision(t, s, priorLane, at)
	current := humanQuestionRun(t, s, ref, "implement", 2, at)
	third := advisorSourceDecision(t, s, current, at)
	lane := advisorSourceLane(t, s, current, at)
	fourth := advisorSourceDecision(t, s, lane, at)
	sibling := advisorSourceLane(t, s, current, at)
	fifth := advisorSourceDecision(t, s, sibling, at)
	otherRef := graph.TaskRef{GoalID: ref.GoalID, ID: "b"}
	if _, err := s.db.Exec(`UPDATE tasks SET attempt=1 WHERE goal_id='g' AND id='b'`); err != nil {
		t.Fatal(err)
	}
	other := humanQuestionRun(t, s, otherRef, "implement", 1, at)
	sixth := advisorSourceDecision(t, s, other, at)
	for _, row := range []struct {
		run  int64
		want []Event
	}{{current, []Event{first, second, third}}, {lane, []Event{fourth}}, {sibling, []Event{fifth}}, {other, []Event{sixth}}, {999999, nil}} {
		for i := 0; i < 2; i++ {
			got, err := s.AdvisorSources(ctx, row.run)
			if err != nil || !reflect.DeepEqual(got, row.want) {
				t.Fatalf("실행 %d의 원천: %+v, 기대 %+v: %v", row.run, got, row.want, err)
			}
		}
	}
}

func advisorSourceLane(t *testing.T, s *Store, parent int64, at time.Time) int64 {
	run, err := s.StartRun(context.Background(), Run{GoalID: LanesGoal, TaskID: LanesTask, Attempt: 1, Round: 1, Stage: "implement", ParentRun: parent, StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func advisorSourceDecision(t *testing.T, s *Store, run int64, at time.Time) Event {
	ctx := context.Background()
	owner, err := scanRun(s.db.QueryRowContext(ctx, attributedRunsSQL("r.*")+"SELECT "+runColumns+" FROM attributed_runs WHERE id=?", run))
	if err != nil {
		t.Fatal(err)
	}
	d, err := s.RecordDecision(ctx, Decision{RunID: run, Goal: owner.GoalID, Task: owner.TaskID, Attempt: owner.Attempt, Round: owner.Round, Lane: owner.ParentRun != 0, CallID: "same-call", Situation: "판단", Choice: "선택", Reason: "이유"}, at)
	if err != nil {
		t.Fatal(err)
	}
	events, err := s.Events(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if event.Seq == d.Seq {
			return event
		}
	}
	t.Fatal("결정 원천 사건이 없음", d.Seq)
	return Event{}
}

func checkAdvisorSourceExecution(t *testing.T, boundary string) {
	s := newStore(t)
	ctx := context.Background()
	ref := addTasks(t, s)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	humanQuestionActive(t, s)
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	old := humanQuestionRun(t, s, ref, "implement", 1, at)
	advisorSourceDecision(t, s, old, at)
	lane := advisorSourceLane(t, s, old, at)
	advisorSourceDecision(t, s, lane, at)
	if err := s.FinishRun(ctx, old, "failed", graph.ReviewRejected, "", Usage{}, at); err != nil {
		t.Fatal(err)
	}
	next := humanQuestionBeginExecution(t, s, ref, boundary, at)
	lateLane := advisorSourceLane(t, s, old, at.Add(time.Hour))
	advisorSourceDecision(t, s, lateLane, at.Add(time.Hour))
	want := advisorSourceDecision(t, s, next, at.Add(2*time.Hour))
	for _, row := range []struct {
		run  int64
		want []Event
	}{{old, nil}, {lane, nil}, {lateLane, nil}, {next, []Event{want}}} {
		got, err := s.AdvisorSources(ctx, row.run)
		if err != nil || !reflect.DeepEqual(got, row.want) {
			t.Fatalf("%s 이후 실행 %d의 원천: %+v, 기대 %+v: %v", boundary, row.run, got, row.want, err)
		}
	}
}

func checkAdvisorFinalizedInputs(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	ref := addTasks(t, s)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	humanQuestionActive(t, s)
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	run := humanQuestionRun(t, s, ref, "implement", 1, at)
	for _, status := range []string{"missing", "interrupted", "succeeded", "failed"} {
		source, err := s.RecordAdvisorQuestion(ctx, run, status, "질문", "맥락", at)
		if err != nil {
			t.Fatal(err)
		}
		if status == "missing" {
			continue
		}
		child, err := s.StartAdvisor(ctx, run, source.Seq, "question", source.Payload, at)
		if err != nil {
			t.Fatal(err)
		}
		failure := graph.Failure("")
		result := fmt.Sprintf(`{"request_id":%d,"verdict":"answer","summary":"요약","instruction":"지시"}`, source.Seq)
		if status == "interrupted" {
			failure, result = graph.Interrupted, ""
		} else if status == "failed" {
			failure = graph.ProviderUnavailable
			result = fmt.Sprintf(`{"request_id":%d,"error":"provider unavailable"}`, source.Seq)
		}
		if err := s.FinishRun(ctx, child.ID, status, failure, result, Usage{Input: 3}, at); err != nil {
			t.Fatal(err)
		}
	}
	inputCount(t, s.db, `SELECT COUNT(*) FROM task_inputs`, 0)
	for i := 0; i < 2; i++ {
		if err := s.LinkAdvisorInputs(ctx); err != nil {
			t.Fatal(err)
		}
		inputCount(t, s.db, `SELECT COUNT(*) FROM runs WHERE stage='advisor'`, 3)
		inputCount(t, s.db, `SELECT COUNT(*) FROM events WHERE json_type(payload,'$.advisor_result')='object'`, 2)
		inputCount(t, s.db, `SELECT COUNT(*) FROM task_inputs WHERE kind='advisor_answer'`, 2)
		inputCount(t, s.db, `SELECT COUNT(*) FROM task_inputs WHERE body->>'$.instruction'='지시'`, 1)
		inputCount(t, s.db, `SELECT COUNT(*) FROM task_inputs WHERE body->>'$.error'='provider unavailable'`, 1)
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
