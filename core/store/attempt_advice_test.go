package store

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestAttemptAdvice(t *testing.T) {
	t.Run("source ownership", checkAttemptAdviceSources)
	t.Run("choice identity and atomic result", checkAttemptAdviceChoices)
	t.Run("human uses failed execution", checkAttemptAdviceHuman)
	t.Run("human requires current execution at publication", checkAttemptAdviceHumanCurrent)
}

func newAttemptSource(t *testing.T, s *Store, ref graph.TaskRef, run Run, status string, fail graph.Failure, result string) int64 {
	run.GoalID, run.TaskID = ref.GoalID, ref.ID
	if run.Attempt == 0 {
		run.Attempt = 1
	}
	if run.Round == 0 {
		run.Round = 1
	}
	run.StartedAt = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	id, err := s.StartRun(context.Background(), run)
	if err != nil {
		t.Fatal(err)
	}
	if status != "running" {
		if err := s.FinishRun(context.Background(), id, status, fail, result, run.StartedAt.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

func checkAttemptAdviceSources(t *testing.T) {
	for _, row := range []struct {
		name, stage, status, result, worktree string
		failure                               graph.Failure
		attempt                               int
		other, lane, reject                   bool
	}{
		{name: "capture empty", stage: "capture", status: "failed", failure: graph.EmptyCandidate},
		{name: "capture internal", stage: "capture", status: "failed", failure: graph.InternalError},
		{name: "capture conflict limit", stage: "capture", status: "failed", failure: graph.MergeConflict, result: `{"continue":{"round":3,"stage":"implement"},"conflict":{}}`},
		{name: "success cannot replace capture", stage: "implement", status: "succeeded", reject: true},
		{name: "open", stage: "capture", status: "running", reject: true},
		{name: "other attempt", stage: "capture", status: "failed", failure: graph.EmptyCandidate, attempt: 2, reject: true},
		{name: "other Task", stage: "capture", status: "failed", failure: graph.EmptyCandidate, other: true, reject: true},
		{name: "auxiliary", stage: "maestro", status: "failed", failure: graph.InternalError, reject: true},
		{name: "nested integration gate", stage: "gate", worktree: "integration", status: "failed", failure: graph.MergedGateFailed, reject: true},
		{name: "lane", stage: "implement", status: "failed", failure: graph.InternalError, lane: true, reject: true},
		{name: "provider", stage: "implement", status: "failed", failure: graph.ProviderUnavailable, reject: true},
		{name: "budget wait", stage: "implement", status: "failed", failure: graph.BudgetExhausted, result: `{"budget":"limit"}`, reject: true},
		{name: "unknown publication", stage: "merge", status: "failed", failure: graph.InternalError, result: `{"publication_unknown":true}`, reject: true},
	} {
		t.Run(row.name, func(t *testing.T) {
			s := newStore(t)
			ref := addTasks(t, s)
			moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
			owner := ref
			if row.other {
				owner.ID = "b"
			}
			run := Run{Stage: row.stage, Attempt: row.attempt, Worktree: row.worktree}
			if row.lane {
				run.ParentRun = newAttemptSource(t, s, ref, Run{Stage: "implement"}, "running", "", "")
			}
			id := newAttemptSource(t, s, owner, run, row.status, row.failure, row.result)
			at := time.Date(2026, 1, 1, 1, 0, 0, 123, time.UTC)
			event, err := s.RecordAttemptAdvice(context.Background(), ref, id, at)
			if row.reject {
				if err == nil {
					t.Fatal("invalid source accepted", event)
				}
				inputCount(t, s.db, `SELECT COUNT(*) FROM attempt_advice`, 0)
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			child, err := s.StartAdvisor(context.Background(), id, event.SourceRun, "failure", adviceJSON(event), at)
			if err != nil || child.ParentRun != id {
				t.Fatal(child, err)
			}
			got, err := s.RecordAttemptAdvice(context.Background(), ref, id, at.Add(time.Hour))
			if err != nil || got != event {
				t.Fatal("source not idempotent", got, err)
			}
			if _, err := s.StartAdvisor(context.Background(), id, event.SourceRun, "question", adviceJSON(event), at); err == nil {
				t.Fatal("failure source accepted as question")
			}
			if _, err := s.StartAdvisor(context.Background(), id, event.SourceRun, "failure", adviceJSON(event)+" ", at); err == nil {
				t.Fatal("nonoriginal body accepted")
			}
		})
	}
}

func checkAttemptAdviceChoices(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	ref := addTasks(t, s)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	id := newAttemptSource(t, s, ref, Run{Stage: "capture"}, "failed", graph.EmptyCandidate, "{}")
	at := time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC)
	source, err := s.RecordAttemptAdvice(ctx, ref, id, at)
	if err != nil {
		t.Fatal(err)
	}
	child, err := s.StartAdvisor(ctx, id, source.SourceRun, "failure", adviceJSON(source), at)
	if err != nil {
		t.Fatal(err)
	}
	value := advisorValue{RequestID: source.SourceRun, Verdict: "continue", CallID: "actual-submit", Reason: "smaller scope", Instruction: "retain tree and change approach"}
	checkAttemptChoiceRejections(t, s, child.ID, value, at)
	data, _ := json.Marshal(value)
	if _, err := s.db.Exec(`CREATE TRIGGER deny_choice BEFORE INSERT ON decisions BEGIN SELECT RAISE(ABORT,'denied'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishAdvisor(ctx, child.ID, "succeeded", "", string(data), at); err == nil {
		t.Fatal("decision failure ignored")
	}
	inputCount(t, s.db, `SELECT COUNT(*) FROM runs WHERE stage='advisor' AND status='running'`, 1)
	inputCount(t, s.db, `SELECT COUNT(*) FROM decisions`, 0)
	if _, err := s.db.Exec(`DROP TRIGGER deny_choice`); err != nil {
		t.Fatal(err)
	}
	usage := Usage{Input: 31, Output: 7, CachedInput: 11}
	recordUsage(t, s, child.ID, usage, at)
	for i := 0; i < 2; i++ {
		if err := s.FinishAdvisor(ctx, child.ID, "succeeded", "", string(data), at); err != nil {
			t.Fatal(err)
		}
	}
	checkAttemptChoiceRecords(t, s, ref, child, source, value, string(data), usage, at)
	if _, err := s.db.Exec(`UPDATE tasks SET attempt=2 WHERE goal_id='g' AND id='a'`); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishAdvisor(ctx, child.ID, "succeeded", "", string(data), at); err != nil {
		t.Fatal("historical failure choice cannot be linked after next attempt", err)
	}
}

func checkAttemptChoiceRejections(t *testing.T, s *Store, child int64, value advisorValue, at time.Time) {
	for _, field := range []string{"request", "call", "reason", "instruction", "kind", "split"} {
		wrong := value
		switch field {
		case "request":
			wrong.RequestID++
		case "call":
			wrong.CallID = ""
		case "reason":
			wrong.Reason = " "
		case "instruction":
			wrong.Instruction = ""
		case "kind":
			wrong.Verdict = "ok"
		case "split":
			wrong.Split = json.RawMessage(`{"tasks":[]}`)
		}
		data, _ := json.Marshal(wrong)
		if err := s.FinishAdvisor(context.Background(), child, "succeeded", "", string(data), at); err == nil {
			t.Fatal("invalid choice accepted", field)
		}
	}
}

func checkAttemptChoiceRecords(t *testing.T, s *Store, ref graph.TaskRef, child Run, source AttemptAdvice, value advisorValue, result string, usage Usage, at time.Time) {
	ctx := context.Background()
	decisions, err := s.Decisions(ctx, ref)
	if err != nil || len(decisions) != 1 {
		t.Fatal(decisions, err)
	}
	d := decisions[0]
	want := Decision{Seq: d.Seq, RunID: child.ID, CallID: value.CallID, Goal: ref.GoalID, Task: ref.ID, Attempt: 1, Round: 1, Situation: adviceJSON(source), Choice: result, Reason: value.Reason}
	if d.Seq <= 0 || !reflect.DeepEqual(d, want) {
		t.Fatal("wrong decision identity", d)
	}
	inputCount(t, s.db, `SELECT COUNT(*) FROM task_inputs`, 0)
	value.Reason = "changed"
	changed, _ := json.Marshal(value)
	if err := s.FinishAdvisor(ctx, child.ID, "succeeded", "", string(changed), at); err == nil {
		t.Fatal("conflicting submission accepted")
	}
	if got, err := s.RecordDecision(ctx, d, at); err != nil || !reflect.DeepEqual(got, d) {
		t.Fatal(got, err)
	}
	d.Choice = "forged"
	if _, err := s.RecordDecision(ctx, d, at); err == nil {
		t.Fatal("unsubmitted advisor decision accepted")
	}
	ledger, err := s.AttemptLedger(ctx, at.Add(-time.Hour), at.Add(time.Hour))
	if err != nil || len(ledger) != 1 || ledger[0].Review != usage || ledger[0].Outcome != "empty_candidate" {
		t.Fatal(ledger, err)
	}
	value.Verdict = "split"
	value.Split = json.RawMessage(`{"tasks":[{"id":"small","title":"Small","spec":"finish","touches":["core/"]}],"integration_spec":"integrate"}`)
	if err := value.check(source.SourceRun, "failure", "succeeded"); err != nil {
		t.Fatal("valid split", err)
	}
}

func checkAttemptAdviceHuman(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	ref := addTasks(t, s)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	if _, err := s.db.Exec(`UPDATE tasks SET execution_selected=1 WHERE goal_id='g' AND id='a'`); err != nil {
		t.Fatal(err)
	}
	id := newAttemptSource(t, s, ref, Run{Stage: "capture"}, "failed", graph.InternalError, "{}")
	at := time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC)
	source, err := s.RecordAttemptAdvice(ctx, ref, id, at)
	if err != nil {
		t.Fatal(err)
	}
	child, err := s.StartAdvisor(ctx, id, source.SourceRun, "failure", adviceJSON(source), at)
	if err != nil {
		t.Fatal(err)
	}
	result := fmt.Sprintf(`{"request_id":%d,"call_id":"human-submit","verdict":"human","category":"outcome","need":"choose result","reason":"requires user","recommendation":"prefer smaller result"}`, source.SourceRun)
	question, chat, err := s.FinishTaskAdvisor(ctx, child.ID, "succeeded", "", result, at, "", "sandbox", "need\nreason\nrecommendation")
	if err != nil || question <= 0 || chat <= 0 {
		t.Fatal(question, chat, err)
	}
	questions, err := s.HumanQuestions(ctx, ref)
	if err != nil || len(questions) != 1 || questions[0].RunID != child.ID || !strings.Contains(questions[0].Display, "recommendation") {
		t.Fatal(questions, err)
	}
	inputCount(t, s.db, `SELECT COUNT(*) FROM design_turns WHERE task_question_seq IS NOT NULL`, 1)
	inputCount(t, s.db, `SELECT COUNT(*) FROM task_inputs`, 0)
}

func adviceJSON(advice AttemptAdvice) string {
	data, _ := json.Marshal(advice)
	return string(data)
}
