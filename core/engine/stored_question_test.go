package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestStoredQuestionReader(t *testing.T) {
	t.Parallel()
	for _, stage := range []string{"implement", "merge"} {
		for _, answered := range []bool{false, true} {
			t.Run(stage+fmt.Sprint(answered), func(t *testing.T) {
				t.Parallel()
				f, a := storedReaderStage(t, stage, answered)
				f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
					checkStoredReaderRequest(t, f, req)
					return writeSubmit("t1.txt", "답을 반영"), nil
				})
				other, err := store.Open(filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
				if err != nil {
					t.Fatal(err)
				}
				defer other.Close()
				f.e = New(f.deps)
				if err := f.e.Reset(f.ctx); err != nil {
					t.Fatal(err)
				}
				task := f.task("t1")
				if task.Status != graph.Paused || task.PauseReason != graph.AnswerWait {
					t.Fatal(task)
				}
				if !answered {
					if err := other.AppendEvent(f.ctx, a.runID, "note", `{"operator_message":{"text":"큐 답 원문","by":"human"}}`, f.clock.Now()); err != nil {
						t.Fatal(err)
					}
				}
				f.done()
				checkStoredReaderDelivery(t, f, a)
			})
		}
	}
	t.Run("budget and retry", checkStoredReaderNotes)
	for _, saved := range []bool{false, true} {
		t.Run("merge restart "+fmt.Sprint(saved), func(t *testing.T) { checkStoredMergeRestart(t, saved) })
	}
}

// The writer-owned representation is seeded explicitly; opening the database
// and resetting the engine must not manufacture it.
func storedReaderStage(t *testing.T, stage string, answered bool) (*fixture, *attemptState) {
	f, a := storedReaderSource(t, stage)
	if err := f.e.openTaskGit(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, a.runID, "failed", graph.NeedsInput, `{"question":"保存済み質問"}`, store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if answered {
		appendRestartEvent(t, f, a.runID, agent.Note, map[string]any{"operator_answer": agent.OperatorAnswer{Question: "保存済み質問", Answer: "큐 답 원문"}}, f.clock.Now())
	}
	appendRestartEvent(t, f, a.runID, agent.Note, map[string]any{"stored_question": true, "human_question": map[string]string{"summary": "保存済み質問", "instruction": "선택", "reason": "needs_input"}}, f.clock.Now())
	taskInputSQL(t, f, `UPDATE tasks SET status='paused',blocked_reason='',pause_reason='answer_wait' WHERE goal_id='g1' AND id='t1'`)
	if answered {
		// The cutover writer connects the already stored operator_answer atomically.
		taskInputSQL(t, f, fmt.Sprintf(`INSERT INTO task_inputs(goal_id,task_id,kind,body,created_at,source_run,source_question) VALUES('g1','t1','human_answer','큐 답 원문','2026-10-06T00:00:00Z',%d,(SELECT MAX(seq) FROM events WHERE run_id=%d))`, a.runID, a.runID))
	}
	return f, a
}

func checkStoredReaderNotes(t *testing.T) {
	f, a := storedReaderStage(t, "implement", true)
	appendRestartEvent(t, f, a.runID, agent.Note, map[string]any{"budget_grant": map[string]string{"reason": "한도 승인"}}, f.clock.Now())
	if err := f.e.operatorAnswer(f.ctx, a, a.runID); err != nil {
		t.Fatal(err)
	}
	if a.packet.Operator == nil || a.packet.Operator.Question != "budget granted" {
		t.Fatal(a.packet.Operator)
	}
	ok, err := f.e.hasOperatorAnswer(f.ctx, a.runID)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	appendRestartEvent(t, f, a.runID, agent.Note, map[string]any{"operator_action": map[string]string{"action": "retry", "reason": "다시 판단"}}, f.clock.Now())
	if err := f.e.operatorAnswer(f.ctx, a, a.runID); err != nil {
		t.Fatal(err)
	}
	if a.packet.Operator == nil || !strings.Contains(a.packet.Operator.Answer, "다시 판단") {
		t.Fatal(a.packet.Operator)
	}
}

func storedReaderSource(t *testing.T, stage string) (*fixture, *attemptState) {
	f := newFixture(t, oneTask(), nil)
	if stage == "implement" {
		_, a := seedRestartAttempt(t, f)
		return f, a
	}
	a := seedMergeReady(t, f)
	if stage == "merge restart" {
		if err := f.e.openStage(f.ctx, a, "review"); err != nil {
			t.Fatal(err)
		}
		if err := f.db.FinishRun(f.ctx, a.runID, "failed", graph.ReviewRejected, `{"findings":[]}`, store.Usage{}, f.clock.Now()); err != nil {
			t.Fatal(err)
		}
		a.round++
		a.entry = "implement"
		f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
			return writeSubmit("t1.txt", "second round"), nil
		})
		if err := f.e.roundStages(f.ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.e.openStage(f.ctx, a, "merge"); err != nil {
		t.Fatal(err)
	}
	return f, a
}

func checkStoredReaderRequest(t *testing.T, f *fixture, req codex.Request) {
	inputs, err := f.db.TaskInputHistory(f.ctx, graph.TaskRef{GoalID: "g1", ID: "t1"})
	if err != nil {
		t.Error(err)
		return
	}
	var id int64
	for _, input := range inputs {
		if input.Kind == "human_answer" && strings.HasSuffix(input.Body, "\nHuman answer:\n큐 답 원문") {
			id = input.ID
			break
		}
	}
	if id == 0 {
		t.Error("저장 답 입력 신원 없음")
		return
	}
	prefix := fmt.Sprintf("# Task input %d (human_answer)\n\n", id)
	count := 0
	for _, item := range req.Items {
		if item.Kind != "message" || item.Role != "user" {
			continue
		}
		if strings.HasPrefix(item.Text, prefix) {
			count++
			if answer := storedReaderAnswer(t, strings.TrimPrefix(item.Text, prefix)); answer != "큐 답 원문" {
				t.Errorf("Task 답: %q", answer)
			}
		} else if strings.Contains(item.Text, "큐 답 원문") {
			t.Errorf("큐 밖 user packet/feedback의 저장 답 재주입: %s", item.Text)
		}
	}
	if count != 1 {
		t.Errorf("입력 %d user message 개수=%d", id, count)
	}
}

func checkStoredReaderDelivery(t *testing.T, f *fixture, a *attemptState) {
	if err := checkImplementOrder(taskAttemptRuns(f.runs("t1"))); err != nil {
		t.Fatal(err)
	}
	inputs, err := f.db.TaskInputHistory(f.ctx, ref(a.task))
	if err != nil || len(inputs) != 1 {
		t.Fatal(inputs, err)
	}
	runs := runsAt(f.runs("t1"), "implement")
	_, delivered := blockedInputPositions(t, f)
	if len(runs) != 2 || delivered != runs[1].ID || runs[1].Attempt != a.task.Attempt || runs[1].Round != a.round || runs[1].Worktree != a.worktree || len(runsAt(f.runs("t1"), "prepare")) != 1 {
		t.Fatal("질문 재개 신원 변경", runs)
	}
}

func checkStoredMergeRestart(t *testing.T, saved bool) {
	f, a := storedReaderStage(t, "merge restart", true)
	prior, err := f.e.restartAttempt(f.ctx, f.task("t1"))
	if err != nil || prior == nil {
		t.Fatal(prior, err)
	}
	f.transition("t1", graph.Event{Kind: graph.Answer, AllDependenciesDone: true})
	for range 2 {
		prior.task = f.task("t1")
		if err := f.e.openStage(f.ctx, prior, "implement"); err != nil {
			t.Fatal(err)
		}
		if saved {
			saveStoredReaderRequest(t, f, prior)
		}
		f.e = New(f.deps)
		if err := f.e.Reset(f.ctx); err != nil {
			t.Fatal(err)
		}
		prior = f.e.continued[taskKey{"g1", "t1"}]
		if prior == nil || prior.round != a.round || prior.entry != "implement" {
			t.Fatal("빈 소비 재진입 복원 누락", prior, f.log.String())
		}
	}
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		checkStoredReaderRequest(t, f, req)
		return writeSubmit("t1.txt", "after restart"), nil
	})
	f.done()
	checkStoredMergeDone(t, f, a)
}

func saveStoredReaderRequest(t *testing.T, f *fixture, prior *attemptState) {
	// Save through the real queue/request boundary before the simulated crash.
	spec := f.e.agentSpec(f.ctx, prior, "implementer")
	inputs, err := f.db.PendingTaskInputs(f.ctx, prior.runID)
	if err != nil {
		t.Fatal(err)
	}
	if len(inputs) > 0 {
		req := codex.Request{Items: []codex.Item{{Kind: "message", Role: "user", Text: spec.Packet}, {Kind: "message", Role: "user", Text: fmt.Sprintf("# Task input %d (human_answer)\n\n%s", inputs[0].ID, inputs[0].Body)}}}
		data, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.db.AppendTaskRequest(f.ctx, prior.runID, string(data), []int64{inputs[0].ID}, f.clock.Now()); err != nil {
			t.Fatal(err)
		}
	}
}

func checkStoredMergeDone(t *testing.T, f *fixture, a *attemptState) {
	runs := runsAt(f.runs("t1"), "implement")
	if len(runs) != 5 || runs[4].Round != a.round || runs[4].Worktree != a.worktree || len(runsAt(f.runs("t1"), "prepare")) != 1 {
		t.Fatal(runs)
	}
	if err := checkImplementOrder(taskAttemptRuns(f.runs("t1"))); err != nil {
		t.Fatal(err)
	}
	_, delivered := blockedInputPositions(t, f)
	if delivered == 0 {
		t.Fatal("답 미전달")
	}
}

func storedReaderAnswer(t *testing.T, body string) string {
	source, answer, ok := strings.Cut(body, "\nHuman answer:\n")
	if !ok || !strings.HasPrefix(source, "Human question ") || !strings.Contains(source, `"stored_question":true`) || !strings.Contains(source, `"summary":"保存済み質問"`) || !strings.Contains(source, "Answer source event ") {
		t.Errorf("저장 질문/답 출처 누락: %s", body)
	}
	return answer
}
