package store

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestAttemptChoiceHuman(t *testing.T) {
	t.Run("same failure human answers and implementation delivery", checkAttemptHumanFollowup)
	t.Run("answer origin checked at both child boundaries", checkAttemptHumanOrigins)
	t.Run("ordinary transitions cannot bypass choice", checkAttemptTransitionGuard)
	t.Run("admission stop and real errors", checkAttemptAdviceAdmissionStops)
	t.Run("human wait stop and real errors", checkAttemptHumanWaitStops)
}

func storedFailureHuman(t *testing.T, s *Store, source int64, event AttemptAdvice) (int64, int64) {
	ctx := context.Background()
	child, err := s.StartAdvisor(ctx, source, event.SourceRun, "failure", adviceJSON(event), designAt())
	if err != nil {
		t.Fatal(err)
	}
	value := advisorValue{RequestID: event.SourceRun, Verdict: "human", CallID: fmt.Sprintf("ask-%d", event.SourceRun), Category: "outcome", Need: "choose result", Reason: "requires user", Recommendation: "keep original outcome"}
	data, _ := json.Marshal(value)
	question, _, err := s.FinishTaskAdvisor(ctx, child.ID, "succeeded", "", string(data), designAt(), "", "sandbox", "need\nreason\nrecommendation")
	if err != nil {
		t.Fatal(err)
	}
	return child.ID, question
}

func attemptHumanStore(t *testing.T) (*Store, graph.TaskRef, int64, AttemptAdvice) {
	s, ref := newSplitStore(t, filepath.Join(t.TempDir(), "human.sqlite3"), false)
	ctx := context.Background()
	if err := s.Tell(ctx, ref, "ordinary instruction", "human"); err != nil {
		t.Fatal(err)
	}
	source := newAttemptSource(t, s, ref, Run{Stage: "capture"}, "failed", graph.EmptyCandidate, "{}")
	event, err := s.RecordAttemptAdvice(ctx, ref, source, designAt())
	if err != nil {
		t.Fatal(err)
	}
	return s, ref, source, event
}

func checkAttemptHumanFollowup(t *testing.T) {
	s, ref, source, event := attemptHumanStore(t)
	ctx := context.Background()
	state, err := s.TaskExecution(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	for turn := 0; turn < 2; turn++ {
		child, question := storedFailureHuman(t, s, source, event)
		checkAttemptHumanWait(t, s, ref, source, question)
		answerAttemptHuman(t, s, ref, question, turn)
		if id, err := s.AnswerWaitInput(ctx, ref); err != nil || id == 0 {
			t.Fatal("matching answer missing", id, err)
		}
		next, err := s.ContinueAttemptAdvice(ctx, ref, source, child, state.Generation, designAt())
		if err != nil || next.AnswerInput <= event.AnswerInput {
			t.Fatal(next, err)
		}
		again, err := s.ContinueAttemptAdvice(ctx, ref, source, child, state.Generation, designAt().Add(time.Hour))
		if err != nil || again != next {
			t.Fatal("duplicate follow-up", again, next, err)
		}
		event = next
	}
	latest, err := s.LatestAttemptAdvice(ctx, ref, source)
	if err != nil || latest != event {
		t.Fatal(latest, err)
	}
	child, err := s.StartAdvisor(ctx, source, event.SourceRun, "failure", adviceJSON(event), designAt())
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(advisorValue{RequestID: event.SourceRun, Verdict: "continue", CallID: "actual-continue", Reason: "user answered", Instruction: "retain original result"})
	if err := s.FinishAdvisor(ctx, child.ID, "succeeded", "", string(data), designAt()); err != nil {
		t.Fatal(err)
	}
	checkAttemptHumanDelivery(t, s, ref, source)
}

func answerAttemptHuman(t *testing.T, s *Store, ref graph.TaskRef, question int64, turn int) {
	ctx := context.Background()
	text := fmt.Sprintf("answer %d", turn)
	if turn == 0 {
		if err := s.Tell(ctx, ref, text, "human"); err != nil {
			t.Fatal(err)
		}
		return
	}
	chat, err := s.TaskQuestionChatID(ctx, ref.GoalID, ref.ID, question)
	if err != nil || chat == 0 {
		t.Fatal(chat, err)
	}
	accepted, err := s.AcceptDesignTurn(ctx, chat, DesignTurnInput{Text: text}, designAt())
	if err != nil {
		t.Fatal(err)
	}
	run, err := s.StartRun(ctx, Run{GoalID: DesignGoal, TaskID: DesignTask, Stage: "design", StartedAt: designAt()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClaimDesignQueue(ctx, chat, accepted.ID, accepted.EditVersion, run, designAt()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AnswerTaskChat(ctx, chat, accepted.ID, run, question, text, designAt()); err != nil {
		t.Fatal(err)
	}
}

func checkAttemptHumanWait(t *testing.T, s *Store, ref graph.TaskRef, source, question int64) {
	ctx := context.Background()
	wait, err := s.BeginAnswerWait(ctx, source, designAt(), 20*time.Minute)
	if err != nil || wait.ID != question {
		t.Fatal("tell or old answer bypassed wait", wait, err)
	}
	same, err := s.BeginAnswerWait(ctx, source, designAt().Add(time.Hour), time.Hour)
	if err != nil || same != wait {
		t.Fatal("wait deadline changed", same, wait, err)
	}
	if inputs, err := s.PendingTaskInputs(ctx, source); err != nil || len(inputs) != 0 {
		t.Fatal(inputs, err)
	}
	if id, err := s.AnswerWaitInput(ctx, ref); err != nil || id != 0 {
		t.Fatal("old answer admitted", id, err)
	}
}

func checkAttemptHumanDelivery(t *testing.T, s *Store, ref graph.TaskRef, source int64) {
	ctx := context.Background()
	items, err := s.Decisions(ctx, ref)
	if err != nil || len(items) != 3 {
		t.Fatal(items, err)
	}
	execution, err := s.TaskExecution(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	plan := ModelTurn{SourceRun: source, DecisionSeq: items[2].Seq, Attempt: 2, Generation: execution.Generation, Chain: json.RawMessage(`[{"Provider":"p","Model":"m"}]`), BasisIndex: 0, SelectedIndex: 0, Cycle: true}
	if err := s.ApplyAttemptContinue(ctx, ref, source, items[2].Seq, plan, designAt()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BeginAnswerWait(ctx, source, designAt(), time.Minute); err == nil {
		t.Fatal("applied choice opened new wait")
	}
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	run := startInputRun(t, s, ref)
	inputs, err := s.PendingTaskInputs(ctx, run)
	if err != nil || len(inputs) != 3 {
		t.Fatal("answers were consumed by judgment", inputs, err)
	}
	var ids []int64
	for _, input := range inputs {
		ids = append(ids, input.ID)
	}
	if !strings.Contains(inputs[1].Body, "answer 0") || !strings.Contains(inputs[2].Body, "answer 1") {
		t.Fatal(inputs)
	}
	if err := s.AppendTaskRequest(ctx, run, `{"Items":[]}`, ids, designAt()); err != nil {
		t.Fatal(err)
	}
	if inputs, err := s.PendingTaskInputs(ctx, run); err != nil || len(inputs) != 0 {
		t.Fatal(inputs, err)
	}
	inputCount(t, s.db, `SELECT COUNT(*) FROM human_questions`, 2)
	inputCount(t, s.db, `SELECT COUNT(*) FROM task_inputs i JOIN human_questions q ON q.id=i.source_question JOIN advisor_requests a ON a.run_id=q.advisor_run WHERE a.advice_run IS NOT NULL AND i.kind='human_answer'`, 2)
	inputCount(t, s.db, `SELECT COUNT(*) FROM attempt_advice WHERE applied_decision IS NOT NULL`, 1)
	if _, err := s.Decisions(ctx, ref); err != nil {
		t.Fatal("history could not be read after application", err)
	}
}

func checkAttemptHumanOrigins(t *testing.T) {
	for _, row := range []struct {
		name, change string
		prior        bool
	}{
		{"source writer", `UPDATE task_inputs SET source_run=NULL WHERE kind='human_answer'`, false},
		{"question owner", `UPDATE task_inputs SET source_question=NULL WHERE kind='human_answer'`, false},
		{"earlier answer writer", `UPDATE task_inputs SET source_run=NULL WHERE id=(SELECT MIN(id) FROM task_inputs WHERE kind='human_answer')`, true},
	} {
		t.Run(row.name, func(t *testing.T) {
			s, ref, source, event := attemptHumanStore(t)
			ctx := context.Background()
			state, err := s.TaskExecution(ctx, ref)
			if err != nil {
				t.Fatal(err)
			}
			if row.prior {
				prior, _ := storedFailureHuman(t, s, source, event)
				if err := s.Tell(ctx, ref, "earlier answer", "human"); err != nil {
					t.Fatal(err)
				}
				event, err = s.ContinueAttemptAdvice(ctx, ref, source, prior, state.Generation, designAt())
				if err != nil {
					t.Fatal(err)
				}
			}
			child, _ := storedFailureHuman(t, s, source, event)
			if err := s.Tell(ctx, ref, "actual answer", "human"); err != nil {
				t.Fatal(err)
			}
			next, err := s.ContinueAttemptAdvice(ctx, ref, source, child, state.Generation, designAt())
			if err != nil {
				t.Fatal(err)
			}
			follow, err := s.StartAdvisor(ctx, source, next.SourceRun, "failure", adviceJSON(next), designAt())
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.db.Exec(row.change); err != nil {
				t.Fatal(err)
			}
			before := goalUpdateSnapshot(t, s)
			if _, err := s.ContinueAttemptAdvice(ctx, ref, source, child, state.Generation, designAt()); err == nil {
				t.Fatal("forged answer reused")
			}
			if _, err := s.StartAdvisor(ctx, source, next.SourceRun, "failure", adviceJSON(next), designAt()); err == nil {
				t.Fatal("forged answer admitted")
			}
			data, _ := json.Marshal(advisorValue{RequestID: next.SourceRun, Verdict: "continue", CallID: "finish", Reason: "new approach", Instruction: "same result"})
			if err := s.FinishAdvisor(ctx, follow.ID, "succeeded", "", string(data), designAt()); err == nil {
				t.Fatal("forged answer linked as result")
			}
			if after := goalUpdateSnapshot(t, s); before != after {
				t.Fatal("failed validation wrote source", after)
			}
			inputCount(t, s.db, fmt.Sprintf(`SELECT COUNT(*) FROM runs WHERE id=%d AND status='running'`, follow.ID), 1)
		})
	}
}

func seedTransitionChoice(t *testing.T, s *Store, ref graph.TaskRef, source int64, request, retired bool) {
	ctx := context.Background()
	if request {
		if _, err := s.RecordAttemptAdvice(ctx, ref, source, designAt()); err != nil {
			t.Fatal(err)
		}
	}
	if retired {
		if err := s.AppendEvent(ctx, source, "note", `{"operator_action":{"action":"retry"}}`, designAt()); err != nil {
			t.Fatal(err)
		}
		if pending, err := s.PendingAttemptChoice(ctx, ref); err != nil || pending != 0 {
			t.Fatal("retired request became current", pending, err)
		}
	}
}

func checkAttemptTransitionGuard(t *testing.T) {
	for _, row := range []struct {
		name, result                     string
		request, blocked, allow, retired bool
		failureEvent                     bool
		failure                          graph.Failure
	}{
		{name: "reused number excludes old failure", failure: graph.EmptyCandidate, retired: true, allow: true},
		{name: "reused number excludes old request", failure: graph.EmptyCandidate, request: true, retired: true, allow: true},
		{name: "active reset rejects missing request", failure: graph.EmptyCandidate},
		{name: "active retry rejects missing request", failure: graph.InternalError, blocked: true},
		{name: "active ordinary consuming failure rejects bypass", failure: graph.EmptyCandidate, failureEvent: true},
		{name: "request still owns reset", failure: graph.EmptyCandidate, request: true},
		{name: "request still owns retry", failure: graph.EmptyCandidate, request: true, blocked: true},
		{name: "continuation cannot erase source by reset", failure: graph.MergeConflict, result: `{"continue":{"kind":"conflict"}}`},
		{name: "exhausted conflict with leftover continuation", failure: graph.MergeConflict, result: `{"after_abort":{"base":"old","candidate":"tree"},"continue":{"kind":"conflict"}}`},
		{name: "fix continuation cannot discard source by reset", failure: graph.GateFailed, result: `{"attempt_end":{"consuming":false}}`},
		{name: "provider remains old policy", failure: graph.ProviderUnavailable, allow: true},
		{name: "implement budget remains old policy", failure: graph.BudgetExhausted, result: `{"budget":"limit"}`, allow: true},
	} {
		t.Run(row.name, func(t *testing.T) {
			s, ref := newSplitStore(t, filepath.Join(t.TempDir(), "guard.sqlite3"), false)
			ctx := context.Background()
			stage := "capture"
			if row.failure == graph.BudgetExhausted {
				stage = "implement"
			}
			source := newAttemptSource(t, s, ref, Run{Stage: stage}, "failed", row.failure, row.result)
			seedTransitionChoice(t, s, ref, source, row.request, row.retired)
			if row.blocked {
				if _, err := s.db.Exec(`UPDATE tasks SET status='blocked',blocked_reason='internal_error' WHERE goal_id='g' AND id='a'`); err != nil {
					t.Fatal(err)
				}
			}
			task, err := s.Task(ctx, ref)
			if err != nil {
				t.Fatal(err)
			}
			before := executionCommandSnapshot(t, s)
			if row.blocked {
				err = s.Retry(ctx, ref, "maestro")
			} else {
				event := graph.Event{Kind: graph.Reset}
				if row.failureEvent {
					event = graph.Event{Kind: graph.AttemptFailed, Failure: row.failure}
				}
				tr, nextErr := graph.Next(task, event)
				if nextErr != nil {
					t.Fatal(nextErr)
				}
				err = s.ApplyTransition(ctx, ref, tr, designAt())
			}
			if (err == nil) != row.allow {
				t.Fatal("wrong transition outcome", err)
			}
			if !row.allow && before != executionCommandSnapshot(t, s) {
				t.Fatal("rejected bypass changed state")
			}
		})
	}
}
