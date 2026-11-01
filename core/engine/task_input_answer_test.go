package engine

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func answeredInputStage(t *testing.T) (*fixture, *attemptState) {
	f, entered := humanWaitFixture(t)
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	f.clock.advance(20 * time.Minute)
	awaitAttempt(f, f.e.active[taskKey{"g1", "t1"}])
	f.tick()
	if task := f.task("t1"); task.Status != graph.Paused || task.PauseReason != graph.AnswerWait {
		t.Fatal("human wait did not return its slot", task)
	}
	if err := f.db.Tell(f.ctx, ref(f.task("t1")), "큐 답 원문", "human"); err != nil {
		t.Fatal(err)
	}
	runs := runsAt(f.runs("t1"), "implement")
	run := runs[len(runs)-1]
	return f, &attemptState{task: f.task("t1"), runID: run.ID, round: run.Round, worktree: run.Worktree}
}

func checkAnsweredInputRequest(t *testing.T, f *fixture, req codex.Request) {
	inputs, err := f.db.TaskInputHistory(f.ctx, ref(f.task("t1")))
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
			if answer := answeredInputBody(t, strings.TrimPrefix(item.Text, prefix)); answer != "큐 답 원문" {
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

func answeredInputBody(t *testing.T, body string) string {
	source, answer, ok := strings.Cut(body, "\nHuman answer:\n")
	if !ok || !strings.HasPrefix(source, "Human question ") || !strings.Contains(source, "사람 판단") || !strings.Contains(source, "Answer source input ") {
		t.Errorf("저장 질문/답 출처 누락: %s", body)
	}
	return answer
}
