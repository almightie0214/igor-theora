package engine

import (
	"context"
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
	for _, answered := range []bool{false, true} {
		t.Run(fmt.Sprint(answered), func(t *testing.T) {
			t.Parallel()
			f, a := storedReaderFixture(t, answered)
			f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				var bodies []string
				for _, item := range req.Items {
					if strings.HasPrefix(item.Text, "# Task input ") {
						_, body, _ := strings.Cut(item.Text, "\n\n")
						bodies = append(bodies, body)
					}
				}
				if strings.Join(bodies, "|") != "큐 답 원문" {
					t.Errorf("Task 입력: %q", bodies)
				}
				if strings.Count(requestText(req), "큐 답 원문") != 1 {
					t.Error("답이 packet과 큐에서 중복 전달됨")
				}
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
				if err := other.Tell(f.ctx, ref(task), "큐 답 원문", "human"); err != nil {
					t.Fatal(err)
				}
			}
			f.done()
			runs := runsAt(f.runs("t1"), "implement")
			if len(runs) != 2 || runs[1].Attempt != a.task.Attempt || runs[1].Round != a.round || runs[1].Worktree != a.worktree || len(runsAt(f.runs("t1"), "prepare")) != 1 {
				t.Fatal("질문 재개 신원 변경", runs)
			}
		})
	}
	t.Run("budget and retry", checkStoredReaderNotes)
}

// The writer-owned representation is seeded explicitly; opening the database
// and resetting the engine must not manufacture it.
func storedReaderFixture(t *testing.T, answered bool) (*fixture, *attemptState) {
	f := newFixture(t, oneTask(), nil)
	_, a := seedRestartAttempt(t, f)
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
	f, a := storedReaderFixture(t, true)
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
