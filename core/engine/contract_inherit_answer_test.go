package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func caseAnswerContinuesAttempt(t *testing.T) {
	t.Parallel()
	checkAnsweredRound(t)
}

// A stored answer restarts the paused attempt in the same worktree with the answer delivered.
func checkAnsweredRound(t *testing.T) {
	f := flowFixture(t)
	entered := make(chan time.Duration, 10)
	f.e.deps.Clock = answerClock{f.clock, entered}

	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if id := flowRequestID(req); id != 0 {
			return advisorReply(id, "human"), nil
		}
		return passPacketReview(req), nil
	})
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("write_file", map[string]string{"path": "kept.txt", "content": "kept\n"}), toolCall("ask_reviewer", map[string]string{"question": "Which behavior?", "context": "Two valid choices"})), nil
		}
		if !strings.Contains(requestText(req), "Use option A") {
			return response(toolCall("wait_answer", map[string]any{})), nil
		}
		checkRawAnswerRequest(t, req, "human_answer", "Use option A")
		data, err := os.ReadFile(filepath.Join(f.dir, ".theora", "worktrees", "g1--t1--a1", "kept.txt"))
		if err != nil || string(data) != "kept\n" {
			t.Errorf("answer lost worktree: %q %v", data, err)
		}
		return response(toolCall("write_file", map[string]string{"path": "t1.txt", "content": "answer applied\n"}), toolCall("submit", map[string]any{"summary": "Apply answer", "tests_run": []string{"fixture"}})), nil
	})
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	f.clock.advance(20 * time.Minute)
	awaitAttempt(f, f.e.active[taskKey{"g1", "t1"}])
	f.tick()
	if task := f.task("t1"); task.Status != graph.Paused || task.PauseReason != graph.AnswerWait || task.Attempt != 1 {
		t.Fatal("wrong human wait state", task)
	}
	if err := f.db.Tell(f.ctx, ref(f.task("t1")), "Use option A", "human"); err != nil {
		t.Fatal(err)
	}
	f.done()
	checkAnsweredRuns(t, f)
}

func checkAnsweredRuns(t *testing.T, f *fixture) {
	runs := runsAt(f.runs("t1"), "implement")
	if len(runs) != 2 || len(runsAt(f.runs("t1"), "prepare")) != 1 {
		t.Fatal("answer prepared another execution", runs)
	}
	source, next := runs[0], runs[1]
	if next.Round != 1 || next.Attempt != 1 || next.Worktree != source.Worktree {
		t.Fatal("answer did not resume the same attempt and worktree", next)
	}
	if task := f.task("t1"); task.Status != graph.Done || task.Attempt != 1 {
		t.Fatalf("answer did not finish the attempt: %+v", task)
	}
}

func checkRawAnswerRequest(t *testing.T, req codex.Request, question, answer string) {
	count := 0
	for _, item := range req.Items {
		if item.Kind == "message" && item.Role == "user" && strings.Contains(item.Text, answer) {
			count++
		}
	}
	if count != 1 {
		t.Errorf("answer delivered %d times: %s", count, requestText(req))
	}
	requireText(t, requestText(req), question, answer)
}
