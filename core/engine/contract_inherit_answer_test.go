package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func caseAnswerContinuesAttempt(t *testing.T) {
	t.Parallel()
	for _, round := range []int{1, 2} {
		t.Run(string(rune('0'+round)), func(t *testing.T) {
			t.Parallel()
			checkAnsweredRound(t, round)
		})
	}
}

func checkAnsweredRound(t *testing.T, round int) {
	f := flowFixture(t)
	entered := make(chan time.Duration, 10)
	f.e.deps.Clock = answerClock{f.clock, entered}
	f.e.deps.Limits.MaxAttempts = 1
	f.e.deps.Limits.MaxFixRounds = 2
	reviews := 0
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if id := flowRequestID(req); id != 0 {
			return advisorReply(id, "human"), nil
		}
		reviews++
		if round == 2 && reviews == 1 {
			return rejectReview(), nil
		}
		return passPacketReview(req), nil
	})
	readAnswer := false
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if round == 2 && n == 0 {
			return writeSubmit("t1.txt", "first\n"), nil
		}
		switch {
		case n == round-1:
			return response(toolCall("write_file", map[string]string{"path": "kept.txt", "content": "kept\n"}), toolCall("ask_reviewer", map[string]string{"question": "Which behavior?", "context": "Two valid choices"})), nil
		case !strings.Contains(requestText(req), "\nHuman answer:\nUse option A"):
			return response(toolCall("wait_answer", map[string]any{})), nil
		case !readAnswer:
			readAnswer = true
			checkRawAnswerRequest(t, req, "human_answer", "Use option A")
			requireText(t, requestText(req), "worktree는 그대로다")
			if round == 2 {
				requireText(t, requestText(req), "Check behavior")
			}
			data, err := os.ReadFile(filepath.Join(f.dir, ".theora", "worktrees", "g1--t1--a1", "kept.txt"))
			if err != nil || string(data) != "kept\n" {
				t.Errorf("answer lost worktree: %q %v", data, err)
			}
			return response(toolCall("read_file", map[string]string{"path": "kept.txt"})), nil
		default:
			submit := agent.Submit{Summary: "Apply answer", TestsRun: []string{"fixture"}}
			if round == 2 {
				submit.Dispositions = []agent.Disposition{{Finding: 1, Action: "rejected", Reason: "Requested behavior already holds"}}
			}
			return response(toolCall("write_file", map[string]string{"path": "t1.txt", "content": "answer applied\n"}), toolCall("submit", submit)), nil
		}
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
	checkAnsweredRoundRuns(t, f, round)
}

func checkAnsweredRoundRuns(t *testing.T, f *fixture, round int) {
	runs := runsAt(f.runs("t1"), "implement")
	if len(runs) != round+1 || len(runsAt(f.runs("t1"), "prepare")) != 1 {
		t.Fatal("answer prepared another execution", runs)
	}
	source, next := runs[len(runs)-2], runs[len(runs)-1]
	var result attemptRunResult
	if err := json.Unmarshal([]byte(next.Result), &result); err != nil || result.ContinuedFrom != source.ID || next.Round != round || next.Attempt != 1 || next.Worktree != source.Worktree {
		t.Fatal("answer did not continue the same round", next, result, err)
	}
	events, err := f.db.Events(f.ctx, next.ID)
	if err != nil {
		t.Fatal(err)
	}
	requests, err := RunRequests(events)
	if err != nil || len(requests) != 2 {
		t.Fatal("answered round did not progress to submit", requests, err)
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

func caseAnswerFallbackInheritsTree(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	_, a := seedRestartAttempt(t, f)
	if err := os.WriteFile(filepath.Join(a.worktree, "kept.txt"), []byte("kept\n"), 0600); err != nil {
		t.Fatal(err)
	}
	appendRestartEvent(t, f, a.runID, agent.ModelRequest, codex.Request{Items: []codex.Item{{Kind: "message", Role: "user", Text: "invalid packet"}}}, f.clock.Now())
	stopBudget(t, f, a)
	if err := f.db.GrantBudget(f.ctx, ref(f.task("t1")), "finish the remaining work", "human"); err != nil {
		t.Fatal(err)
	}
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		data, err := os.ReadFile(filepath.Join(a.worktree, "kept.txt"))
		if err != nil || string(data) != "kept\n" {
			t.Errorf("fallback lost the tree: %q %v", data, err)
		}
		requireText(t, req.Items[0].Text, "budget granted", "finish the remaining work")
		return writeSubmit("kept.txt", "kept\n"), nil
	})
	f.done()
	requireText(t, f.log.String(), "answer entry reset")
	if task := f.task("t1"); task.Status != graph.Done || task.Attempt != 1 {
		t.Fatalf("fallback did not finish the same attempt: %+v", task)
	}
}
