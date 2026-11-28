package engine

import (
	"context"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
)

func caseGateFailureTriggersFixRound(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseGateFailureTriggersFixRound)
}

func bubblecaseGateFailureTriggersFixRound(t *testing.T) {

	f := newFixture(t, oneTask(), nil)
	f.setGate(gateArgs("content", "t1.txt", "corrected\n"))
	f.e = New(f.deps)
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t1.txt", "broken\n"), nil
		}
		if len(req.Items) < 5 {
			t.Error("round one conversation was discarded")
		}
		requireText(t, req.Items[len(req.Items)-1].Text, "# Round 2", "gate expected corrected content")
		found := false
		for _, item := range req.Items {
			found = found || strings.Contains(item.Arguments, "broken")
		}
		if !found {
			t.Error("round one tool calls missing")
		}
		return writeSubmit("t1.txt", "corrected\n"), nil
	})
	f.done()
	runs := f.runs("T-1")
	captures := runsAt(runs, "capture")
	if len(captures) != 2 || captures[1].Round != 2 {
		t.Fatalf("want two captures: %+v", captures)
	}
	if got := f.commitCount(f.base, f.remoteHead()); got != "2" {
		t.Errorf("want two candidate commits, got %s", got)
	}
	gates := runsAt(runs, "gate")
	if gates[0].Failure != graph.GateFailed || gates[1].Status != "succeeded" {
		t.Errorf("gate rounds: %+v", gates)
	}
}

func caseReviewRejectionThenPass(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseReviewRejectionThenPass)
}

func bubblecaseReviewRejectionThenPass(t *testing.T) {

	f := newFixture(t, oneTask(), nil)
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return rejectReview(), nil
		}
		requireText(t, req.Items[0].Text, "# Prior findings", "rejected", "Verified fixture requirement")
		if len(req.Items) != 1 {
			t.Error("reviewer conversation is not fresh")
		}
		return passReview(1), nil
	})
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t1.txt", "initial\n"), nil
		}
		requireText(t, req.Items[len(req.Items)-1].Text, "# Round 2", "Check behavior")
		return response(toolCall("write_file", map[string]any{"path": "t1.txt", "content": "evidence documented\n"}), toolCall("submit", map[string]any{"summary": "Document behavior evidence", "tests_run": []string{}, "dispositions": []any{map[string]any{"finding": 1, "action": "rejected", "reason": "Verified fixture requirement"}}})), nil
	})
	f.done()
	if f.provider.count("T-1/reviewer") != 2 || f.task("T-1").Attempt != 1 {
		t.Fatalf("review flow did not complete within attempt: %+v", f.task("T-1"))
	}
	gates := runsAt(f.runs("T-1"), "gate")
	if len(gates) != 1 || gates[0].Round != 2 || gates[0].Status != "succeeded" {
		t.Fatalf("rejected round ran a gate: %+v", gates)
	}
}

func caseRoundsExhaustedConsumeAttempt(t *testing.T) {
	t.Parallel()

	for _, stage := range []string{"gate", "review"} {
		t.Run(stage, fixtureBubble(func(t *testing.T) {
			f := flowFixture(t)

			// The gate runs after a passing review, so the gate case passes review and fails in the gate.
			if stage == "gate" {
				f.setGate(gateArgs("fail"))
			}
			f.e = New(f.deps)
			designOK(t, f.e.Reset(f.ctx))
			f.provider.set("T-1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
				resp := writeSubmit("t1.txt", strings.Repeat("change\n", n+1))
				if n > 0 && stage == "review" {
					resp.Items[1] = toolCall("submit", map[string]any{"summary": "Address review", "tests_run": []string{}, "dispositions": []any{map[string]any{"finding": 1, "action": "fixed", "reason": "Changed implementation", "cause": "Evidence was missing at implementation; all affected writes updated"}}})
				}
				return resp, nil
			})
			f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
				if id := flowRequestID(req); id != 0 {
					requireText(t, requestText(req), stage+map[string]string{"gate": "_failed", "review": "_rejected"}[stage])
					return response(attemptAdviceReply(id, "continue")), nil
				}
				if stage == "gate" {
					return passReview(), nil
				}
				if n > 0 {
					return rejectReview(1), nil
				}
				return rejectReview(), nil
			})
			f.transition("T-1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
			f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
			out := f.e.attempt(f.ctx, f.task("T-1"), nil)
			task := f.task("T-1")
			if out.err != nil || task.Status != graph.ReadyStatus || task.Attempt != 2 {
				t.Fatalf("round exhaustion did not reach a confirmed next attempt: %+v, %+v", task, out)
			}
			want := 2
			if stage == "review" {
				want = 3
			}
			if len(runsAt(f.runs("T-1"), "implement")) != want {
				t.Error("did not exhaust on repeated failure")
			}
		}))
	}
}

func caseNoSubmitFailsAttempt(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseNoSubmitFailsAttempt)
}

func bubblecaseNoSubmitFailsAttempt(t *testing.T) {

	f := newFixture(t, oneTask(), nil)

	f.e = New(f.deps)
	f.provider.set("T-1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(codex.Item{Kind: "message", Role: "assistant", Text: "The task is complete."}), nil
	})
	f.transition("T-1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	a := f.e.newAttempt(f.task("T-1"), nil)
	cause := f.e.runAttemptStages(f.ctx, a, true)
	designOK(t, f.e.closeStage(f.ctx, a, cause, ""))
	if failure(cause) != graph.NoProgress || f.task("T-1").Attempt != 1 {
		t.Fatalf("wrong failure: %v, %+v", cause, f.task("T-1"))
	}
	if f.provider.count("T-1/implementer") != 2 || len(runsAt(f.runs("T-1"), "capture")) != 0 {
		t.Fatal("missing submission did not stop at the agent's empty-response limit")
	}
	if f.branchHead("main") != f.base {
		t.Fatal("missing submission advanced main")
	}
}

func caseMergeConflictKeepsAttempt(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseMergeConflictKeepsAttempt)
}

func bubblecaseMergeConflictKeepsAttempt(t *testing.T) {

	f := newFixture(t, oneTask(), nil)
	external := ""
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("base.txt", "candidate\n"), nil
		}
		requireText(t, req.Items[len(req.Items)-1].Text, "# Merge conflict", "# Conflict files", external)
		return writeSubmit("base.txt", "combined\n"), nil
	})
	f.provider.set("T-1/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			f.write("base.txt", "external\n")
			f.commit(nil)
			f.moveMain("HEAD")
			external = f.head()
		}
		return passReview(), nil
	})
	f.done()
	task := f.task("T-1")
	if task.Attempt != 1 {
		t.Fatalf("conflict consumed attempt: %+v", task)
	}
	if _, err := os.Stat(filepath.Join(f.dir, ".theora", "salvage", "G-1--T-1--a1.patch")); !os.IsNotExist(err) {
		t.Fatalf("unexpected salvage: %v", err)
	}
	prepares := runsAt(f.runs("T-1"), "implement")
	if prepares[1].BaseCommit != external {
		t.Errorf("attempt not rebased: %+v", prepares)
	}
}
