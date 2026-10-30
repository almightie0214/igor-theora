package engine

import (
	"context"
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func caseAnswerContinuesAttempt(t *testing.T) {
	t.Parallel()
	t.Run("round1", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, oneTask(), nil)
		f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
			if n == 0 {
				return response(toolCall("ask_user", map[string]any{"question": "Which behavior?", "context": "Two valid choices"})), nil
			}
			if !strings.HasPrefix(req.Items[len(req.Items)-1].Text, "# Operator answer\n") {
				t.Errorf("answer was not the round message: %q", req.Items[len(req.Items)-1].Text)
			}
			requireText(t, req.Items[len(req.Items)-1].Text, "Which behavior?", "Use option A", "worktree는 그대로다")
			return writeSubmit("t1.txt", "option A\n"), nil
		})
		f.until(func() bool { return f.task("t1").Status == graph.Blocked })
		if task := f.task("t1"); task.Attempt != 1 || task.BlockedReason != "needs_input: Which behavior?" {
			t.Fatalf("wrong question state: %+v", task)
		}
		prepares := len(runsAt(f.runs("t1"), "prepare"))
		run, err := f.db.LastRun(f.ctx, graph.TaskRef{GoalID: "g1", ID: "t1"}, "implement")
		if err != nil {
			t.Fatal(err)
		}
		if err = f.db.AppendEvent(f.ctx, run.ID, "note", `{"operator_answer":{"Question":"Which behavior?","Answer":"Use option A"}}`, f.clock.Now()); err != nil {
			t.Fatal(err)
		}
		f.transition("t1", graph.Event{Kind: graph.Answer})
		f.done()
		if len(runsAt(f.runs("t1"), "prepare")) != prepares {
			t.Fatal("answer opened a prepare run")
		}
		next := runsAt(f.runs("t1"), "implement")
		if len(next) != 2 || next[1].Round != next[0].Round || next[1].Attempt != 1 {
			t.Fatalf("answer did not continue the same round: %+v", next)
		}
		var result struct {
			ContinuedFrom int64 `json:"continued_from"`
		}
		if err := json.Unmarshal([]byte(next[1].Result), &result); err != nil || result.ContinuedFrom != next[0].ID {
			t.Fatalf("continued_from = %+v, result %s", result, next[1].Result)
		}

	})
	t.Run("round2", func(t *testing.T) { t.Parallel(); answerRoundTwoFindings(t) })
}

func caseStoredMergeAnswer(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	a := seedMergeReady(t, f)
	if err := f.e.openStage(f.ctx, a, "merge"); err != nil {
		t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, a.runID, "failed", graph.NeedsInput, `{"question":"Repository settings?"}`, a.usage, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	appendRestartEvent(t, f, a.runID, "note", map[string]any{"operator_answer": agent.OperatorAnswer{Question: "Repository settings?", Answer: "Updated"}}, f.clock.Now())
	f.transition("t1", graph.Event{Kind: graph.AttemptFailed, Failure: graph.NeedsInput, Question: "Repository settings?", MaxAttempts: f.deps.Limits.MaxAttempts})
	f.transition("t1", graph.Event{Kind: graph.Answer})
	if ready, err := f.e.restartAttempt(f.ctx, f.task("t1")); err != nil || ready == nil || ready.entry != "merge" {
		t.Fatal("stored merge fixture cannot restart", ready, err)
	}
	if next, err := f.e.answeredImplement(f.ctx, f.task("t1")); err != nil || next != nil {
		t.Fatal("stored merge answer entered merge", next, err)
	}
}

func caseAnswerFallbackInheritsTree(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("write_file", map[string]any{"path": "kept.txt", "content": "kept\n"}), toolCall("ask_user", map[string]any{"question": "Which behavior?", "context": "Two valid choices"})), nil
		}
		data, err := os.ReadFile(filepath.Join(f.dir, ".theora", "worktrees", "g1--t1--a1", "kept.txt"))
		if err != nil || string(data) != "kept\n" {
			t.Errorf("fallback lost the tree: %q %v", data, err)
		}
		requireText(t, req.Items[0].Text, "# Operator answer", "Use option A")
		return writeSubmit("kept.txt", "kept\n"), nil
	})
	f.until(func() bool { return f.task("t1").Status == graph.Blocked })
	run, err := f.db.LastRun(f.ctx, graph.TaskRef{GoalID: "g1", ID: "t1"}, "implement")
	if err != nil {
		t.Fatal(err)
	}
	appendRestartEvent(t, f, run.ID, agent.ModelRequest, codex.Request{Items: []codex.Item{{Kind: "message", Role: "user", Text: "invalid packet"}}}, f.clock.Now())
	if err = f.db.AppendEvent(f.ctx, run.ID, "note", `{"operator_answer":{"Question":"Which behavior?","Answer":"Use option A"}}`, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	f.transition("t1", graph.Event{Kind: graph.Answer})
	f.done()
	requireText(t, f.log.String(), "answer entry reset")
	if f.task("t1").Status != graph.Done || f.task("t1").Attempt != 1 {
		t.Fatalf("fallback did not finish the same attempt: %+v", f.task("t1"))
	}
}

func answerRoundTwoFindings(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Limits.MaxAttempts = 1
	f.e.deps.Limits.MaxFixRounds = 2
	f.e.deps.Limits.MaxTotalTokens = 20
	f.provider.set("t1/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return rejectReview(), nil
		}
		return passReview(1), nil
	})
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			resp := writeSubmit("t1.txt", "first\n")
			resp.Usage = codex.Usage{Output: 8}
			return resp, nil
		}
		if n == 1 {
			resp := response(toolCall("ask_user", map[string]any{"question": "Which behavior?", "context": "Two valid choices"}))
			resp.Usage = codex.Usage{Output: 16}
			return resp, nil
		}
		if n == 2 {
			requireText(t, req.Items[len(req.Items)-1].Text, "# Operator answer", "Which behavior?", "Use option A", "Check behavior")
		} else if n == 3 {
			return response(toolCall("write_file", map[string]string{"path": "t1.txt", "content": "answer applied\n"}), toolCall("submit", agent.Submit{Summary: "Apply answer", TestsRun: []string{}, Dispositions: []agent.Disposition{{Finding: 1, Action: "rejected", Reason: "Requested behavior already holds"}}})), nil
		} else {
			t.Errorf("unexpected request after submit: %s", requestText(req))
			return codex.Response{}, codex.ErrProviderUnavailable
		}
		resp := response(toolCall("read_file", map[string]any{"path": "t1.txt"}))
		resp.Usage = codex.Usage{Output: 10}
		return resp, nil
	})
	f.until(func() bool {
		return f.task("t1").Status == graph.Blocked && len(runsAt(f.runs("t1"), "implement")) >= 2
	})
	run, err := f.db.LastRun(f.ctx, graph.TaskRef{GoalID: "g1", ID: "t1"}, "implement")
	if err != nil {
		t.Fatal(err)
	}
	if err = f.db.AppendEvent(f.ctx, run.ID, "note", `{"operator_answer":{"Question":"Which behavior?","Answer":"Use option A"}}`, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	f.transition("t1", graph.Event{Kind: graph.Answer})
	f.done()
	continued := runsAt(f.runs("t1"), "implement")[2]
	if continued.Status != "succeeded" || continued.Round != 2 || f.task("t1").Attempt != 1 {
		t.Fatalf("continued round = %+v", continued)
	}
	events, err := f.db.Events(f.ctx, continued.ID)
	if err != nil {
		t.Fatal(err)
	}
	requests := 0
	for _, event := range events {
		if event.Kind == "model_request" {
			requests++
		}
	}
	if requests != 2 {
		t.Fatalf("answered round did not progress past the carried budget: requests=%d", requests)
	}
	var result struct {
		ContinuedFrom int64 `json:"continued_from"`
	}
	if err := json.Unmarshal([]byte(continued.Result), &result); err != nil || result.ContinuedFrom != run.ID {
		t.Fatalf("continued_from = %+v result %s", result, continued.Result)
	}
}
