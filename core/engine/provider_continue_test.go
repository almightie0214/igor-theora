package engine

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestE2EProviderFailureContinuesImplement(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Limits.MaxTotalTokens = 7
	f.e.deps.RunAllow = [][]string{childArgs("pass")}
	failed, saw := continueAfterProviderStop(t, f)
	f.until(func() bool {
		return f.task("t1").Status == graph.ReadyStatus && f.provider.count("t1/implementer") == 3
	})
	checkProviderStopKeptWork(t, f)
	before := len(f.runs("t1"))
	f.clock.advance(time.Minute - time.Second)
	f.tick()
	if f.provider.count("t1/implementer") != 3 || len(f.runs("t1")) != before {
		t.Fatal("backoff started a run")
	}
	f.clock.advance(time.Second)
	f.until(func() bool { return f.task("t1").Attempt == 2 && f.provider.count("t1/implementer") == 4 })
	if !saw() {
		t.Fatal("continued implement was not requested")
	}
	checkContinuedBudget(t, f, failed)
}

func checkProviderStopKeptWork(t *testing.T, f *fixture) {
	impl := runsAt(f.runs("t1"), "implement")
	if len(impl) != 2 || impl[1].Round != 2 || impl[1].Failure != graph.ProviderUnavailable || f.task("t1").Attempt != 1 {
		t.Fatalf("provider stop: %+v task=%+v", impl, f.task("t1"))
	}
	if _, err := os.Stat(filepath.Join(impl[1].Worktree, "t1.txt")); err != nil {
		t.Fatalf("worktree lost: %v", err)
	}
	if _, err := os.Stat(impl[1].Worktree + ".owner"); err != nil {
		t.Fatalf("owner lost: %v", err)
	}
	out := filepath.Join(f.dir, ".theora", "outputs", "g1--t1--a1", "run.txt")
	if data, err := os.ReadFile(out); err != nil || string(data) != "gate passed\n" {
		t.Fatalf("output lost: %q %v", data, err)
	}
}

func checkContinuedBudget(t *testing.T, f *fixture, failed func() []codex.Item) {
	continued := runsAt(f.runs("t1"), "implement")
	if len(continued) != 3 || continued[2].Round != 2 || continued[2].Attempt != 1 || continued[2].Failure != graph.BudgetExhausted {
		t.Fatalf("continued run: %+v", continued)
	}
	if !strings.Contains(continued[2].Result, fmt.Sprintf(`"continued_from":%d`, continued[1].ID)) {
		t.Fatalf("continued_from: %s want %d prior %d items", continued[2].Result, continued[1].ID, len(failed()))
	}
}

func continueAfterProviderStop(t *testing.T, f *fixture) (func() []codex.Item, func() bool) {
	var failed []codex.Item
	saw := false
	f.provider.set("t1/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return rejectReview(), nil
		}
		t.Errorf("review repeated after implement continuation")
		return passReview(), nil
	})
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			return writeSubmit("t1.txt", "first\n"), nil
		case 1:
			return response(toolCall("run", map[string]any{"argv": childArgs("pass")}), toolCall("write_file", map[string]any{"path": "t1.txt", "content": "partial\n"})), nil
		case 2:
			failed = append([]codex.Item(nil), req.Items...)
			return codex.Response{}, codex.ErrProviderUnavailable
		default:
			saw = checkProviderRestart(t, req, failed, graph.ProviderUnavailable)
			if !saw {
				return codex.Response{}, codex.ErrProviderUnavailable
			}
			return response(codex.Item{Kind: "message", Role: "assistant", Text: "continued"}), nil
		}
	})
	return func() []codex.Item { return failed }, func() bool { return saw }
}

func checkProviderRestart(t *testing.T, req codex.Request, prior []codex.Item, kind graph.Failure) bool {
	if len(req.Items) != len(prior)+1 {
		t.Errorf("restored items=%d prior=%d", len(req.Items), len(prior))
		return false
	}
	last := req.Items[len(req.Items)-1].Text
	requireText(t, last, "# Restart", "provider 요청이 실패해 run이 끝났다("+string(kind)+")", "git status", "git diff", "Check behavior")
	if strings.Contains(last, "# Round") {
		t.Errorf("restart message opened a round: %s", last)
		return false
	}
	for i := range prior {
		if !sameConversationItem(req.Items[i], prior[i]) {
			t.Errorf("item %d = %+v want %+v", i, req.Items[i], prior[i])
			return false
		}
	}
	return true
}

func TestE2EProviderRejectedContinuesAfterAuth(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	stamp := f.clock.Now()
	setAuthFileTime(t, f.dir, "codex", stamp)
	var tree string
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			return response(toolCall("write_file", map[string]any{"path": "t1.txt", "content": "kept\n"})), nil
		case 1:
			return codex.Response{}, &codex.ErrProviderRejected{Status: 401, Body: "rejected"}
		default:
			last := req.Items[len(req.Items)-1].Text
			requireText(t, last, "# Restart", "provider_rejected", "git status")
			requireText(t, joinedRequest(req), "kept")
			if _, err := os.Stat(filepath.Join(tree, "t1.txt")); err != nil {
				t.Errorf("continuation lost worktree file: %v", err)
			}
			return writeSubmit("t1.txt", "kept\n"), nil
		}
	})
	f.until(func() bool {
		return f.task("t1").Status == graph.ReadyStatus && f.provider.count("t1/implementer") == 2
	})
	impl := runsAt(f.runs("t1"), "implement")
	tree = impl[0].Worktree
	if _, err := os.Stat(tree + ".owner"); err != nil || f.task("t1").Attempt != 1 {
		t.Fatalf("rejected stop: tree %v attempt %+v", err, f.task("t1"))
	}
	f.clock.advance(time.Hour)
	f.tick()
	if f.provider.count("t1/implementer") != 2 || f.e.canStart() {
		t.Fatal("auth pause lifted without file change")
	}
	setAuthFileTime(t, f.dir, "codex", stamp.Add(time.Hour))
	f.done()
	continued := runsAt(f.runs("t1"), "implement")
	if len(continued) != 2 || continued[1].Attempt != 1 || continued[1].Round != 1 || len(runsAt(f.runs("t1"), "prepare")) != 1 {
		t.Fatalf("auth continuation: %+v", continued)
	}
	if !strings.Contains(continued[1].Result, fmt.Sprintf(`"continued_from":%d`, continued[0].ID)) || f.task("t1").Attempt != 1 {
		t.Fatalf("continued_from missing: %s task=%+v", continued[1].Result, f.task("t1"))
	}
}

func TestProviderFailureInReviewRedoesReview(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t1.txt", "first\n"), nil
		}
		return response(toolCall("submit", map[string]any{"summary": "Reject finding", "tests_run": []string{"fixture"}, "dispositions": []agent.Disposition{{Finding: 1, Action: "rejected", Reason: "already correct"}}})), nil
	})
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			return rejectReview(), nil
		case 1:
			return codex.Response{}, codex.ErrProviderUnavailable
		default:
			packet := req.Items[0].Text
			requireText(t, packet, "# Prior findings", "Check behavior", "1. rejected: already correct")
			if strings.Contains(packet, "# Restart") {
				t.Errorf("review redo used restart message: %s", packet)
			}
			return passReview(), nil
		}
	})
	f.until(func() bool {
		return f.provider.count("t1/reviewer") == 2 && f.task("t1").Status == graph.ReadyStatus
	})
	reviews := runsAt(f.runs("t1"), "review")
	if len(reviews) != 2 || reviews[1].Failure != graph.ProviderUnavailable || reviews[1].Round != 2 {
		t.Fatalf("review failure: %+v", reviews)
	}
	if _, err := os.Stat(reviews[1].Worktree); err != nil {
		t.Fatalf("review failure removed worktree: %v", err)
	}
	candidate, before := reviews[1].CandidateCommit, len(f.runs("t1"))
	f.clock.advance(time.Minute - time.Second)
	f.tick()
	if f.provider.count("t1/reviewer") != 2 || len(f.runs("t1")) != before {
		t.Fatal("backoff started a run")
	}
	f.clock.advance(time.Second)
	f.done()
	reviews = runsAt(f.runs("t1"), "review")
	if len(reviews) != 3 || reviews[2].Round != 2 || reviews[2].CandidateCommit != candidate || reviews[2].Status != "succeeded" {
		t.Fatalf("review redo: %+v", reviews)
	}
	if len(runsAt(f.runs("t1"), "implement")) != 2 || len(runsAt(f.runs("t1"), "capture")) != 2 || f.task("t1").Attempt != 1 {
		t.Fatal("review redo reran implement or consumed the attempt")
	}
}

func TestProviderFailureBeforeFirstRequestFollowsTable(t *testing.T) {
	t.Parallel()
	t.Run("round 1", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, oneTask(), nil)
		_, a := seedTaskImplementRun(t, f, "t1")
		f.e.deps.Limits.MaxTotalTokens = 10
		appendDeltaSpend(t, f, a.runID, 10)
		closeProviderRun(t, f, a.runID, graph.ProviderUnavailable)
		if _, err := f.db.UpdateGoal(f.ctx, []byte(`{"id":"g1","title":"Changed","spec":"Changed","tasks":[{"id":"t1","title":"Changed","spec":"Changed spec","deps":[],"touches":["t1.txt"]}]}`), "human"); err != nil {
			t.Fatal(err)
		}
		f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
			if len(req.Items) != 1 || strings.Contains(req.Items[0].Text, "# Restart") || !strings.Contains(req.Items[0].Text, "Changed spec") {
				t.Fatalf("round 1 packet was not refilled: %+v", req.Items)
			}
			return writeSubmit("t1.txt", "fresh\n"), nil
		})
		f.done()
		if len(runsAt(f.runs("t1"), "prepare")) != 1 || f.task("t1").Attempt != 1 || strings.Contains(runsAt(f.runs("t1"), "implement")[1].Result, "continued_from") {
			t.Fatalf("round 1 table: %+v", f.runs("t1"))
		}
	})
	t.Run("round 2", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, oneTask(), nil)
		_, a := seedRestartAttempt(t, f)
		seedEmptyFix(t, f, a, "review")
		f.e.deps.Limits.MaxTotalTokens = 10
		open := f.runs("t1")[len(f.runs("t1"))-1]
		appendDeltaSpend(t, f, open.ID, 10)
		closeProviderRun(t, f, open.ID, graph.ProviderUnavailable)
		scriptEmptyProviderFix(t, f)
		f.until(func() bool {
			return f.provider.count("t1/reviewer") == 2 && f.task("t1").Status == graph.ReadyStatus
		})
		if len(runsAt(f.runs("t1"), "prepare")) != 1 || f.provider.count("t1/implementer") != 0 {
			t.Fatal("empty implement prepared again or continued implement")
		}
		f.clock.advance(time.Minute)
		f.done()
		if len(runsAt(f.runs("t1"), "prepare")) != 1 || f.task("t1").Attempt != 1 {
			t.Fatal("second provider stop did not follow the table")
		}
	})
}

func scriptEmptyProviderFix(t *testing.T, f *fixture) {
	reviews := 0
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		reviews++
		packet := req.Items[0].Text
		if strings.Contains(packet, "# Restart") || !strings.Contains(packet, "Implement t1") {
			t.Errorf("empty implement continued review with the old conversation: %s", packet)
		}
		if reviews == 1 {
			return codex.Response{}, codex.ErrProviderUnavailable
		}
		if reviews == 2 {
			return rejectReview(), nil
		}
		return passReview(), nil
	})
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		text := req.Items[len(req.Items)-1].Text
		if !strings.HasPrefix(text, "# Round 2") || strings.Contains(text, "# Restart") {
			t.Errorf("empty implement continued instead of opening round 2: %s", text)
		}
		return response(toolCall("submit", map[string]any{"summary": "Fix task", "tests_run": []string{"fixture"}, "dispositions": []agent.Disposition{{Finding: 1, Action: "rejected", Reason: "already correct"}}})), nil
	})
}

func TestProviderFailureFallbackCarriesSalvage(t *testing.T) {
	t.Parallel()
	t.Run("prior review", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, oneTask(), nil)
		scriptSalvageStop(t, f, true, "provider-salvage-line", "Failure: review_rejected", "Failure: provider_unavailable")
		f.until(func() bool {
			return f.task("t1").Status == graph.ReadyStatus && f.provider.count("t1/implementer") == 3
		})
		dropWorktree(t, f)
		f.clock.advance(time.Minute)
		f.done()
		if f.task("t1").Attempt != 1 {
			t.Fatal("fallback consumed attempt")
		}
	})
	t.Run("no prior failure", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, oneTask(), nil)
		scriptSalvageStop(t, f, false, "provider-only-line", "Failure: provider_unavailable", "review_rejected")
		f.until(func() bool {
			return f.task("t1").Status == graph.ReadyStatus && f.provider.count("t1/implementer") == 2
		})
		dropWorktree(t, f)
		f.clock.advance(time.Minute)
		f.done()
		if f.task("t1").Attempt != 1 {
			t.Fatal("fallback consumed attempt")
		}
	})
}

func scriptSalvageStop(t *testing.T, f *fixture, review bool, unique, want, absent string) {
	if review {
		f.provider.set("t1/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
			if n == 0 {
				return rejectReview(), nil
			}
			return passReview(), nil
		})
	}
	failAt := 1
	if review {
		failAt = 2
	}
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		return salvageStopResponse(t, f, req, n, review, failAt, unique, want, absent)
	})
}

func salvageStopResponse(t *testing.T, f *fixture, req codex.Request, n int, review bool, failAt int, unique, want, absent string) (codex.Response, error) {
	if review && n == 0 {
		return writeSubmit("t1.txt", "first\n"), nil
	}
	if n == failAt-1 {
		return response(toolCall("write_file", map[string]any{"path": "t1.txt", "content": unique + "\n"})), nil
	}
	if n == failAt {
		return codex.Response{}, codex.ErrProviderUnavailable
	}
	packet := req.Items[0].Text
	requireText(t, packet, want, unique)
	if review {
		requireText(t, packet, "Check behavior", "Needs evidence")
	}
	requireText(t, f.log.String(), "WARN", "provider entry reset", "g1/t1", "worktree missing")
	if strings.Contains(packet, absent) {
		t.Errorf("packet changed the wrong history field: %s", packet)
	}
	return writeSubmit("t1.txt", "fresh\n"), nil
}

func TestAttemptFailureStillRemovesTree(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Limits.MaxFixRounds = 1
	f.e.deps.RunAllow = [][]string{childArgs("pass")}
	f.setGate(childArgs("fail"))
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n > 0 {
			return codex.Response{}, codex.ErrProviderUnavailable
		}
		return response(toolCall("run", map[string]any{"argv": childArgs("pass")}), toolCall("write_file", map[string]any{"path": "t1.txt", "content": "implemented\n"}), toolCall("submit", map[string]any{"summary": "Implement task", "tests_run": []string{"fixture gate"}})), nil
	})
	f.until(func() bool { return f.provider.count("t1/implementer") >= 2 })
	task := f.task("t1")
	if task.Attempt != 2 {
		t.Fatalf("gate failure did not open the next attempt: %+v", task)
	}
	path, branch := f.e.taskTree(task, 1)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("attempt failure kept worktree: %v", err)
	}
	if _, err := os.Stat(path + ".owner"); !os.IsNotExist(err) {
		t.Fatalf("attempt failure kept owner: %v", err)
	}
	if _, err := os.Stat(f.e.attemptOutputs(task, 1)); !os.IsNotExist(err) {
		t.Fatalf("attempt failure kept outputs: %v", err)
	}
	if err := exec.Command("git", "-C", f.dir, "show-ref", "--verify", "--quiet", "refs/heads/"+branch).Run(); err == nil {
		t.Fatal("attempt failure kept branch")
	}
}

func TestProviderStopKeepsReviewFindings(t *testing.T) {
	t.Parallel()
	finding := agent.Finding{Severity: "blocking", File: "t1.txt", Summary: "Check behavior", Reason: "Needs evidence"}
	a := &attemptState{findings: []agent.Finding{finding}, fromReview: true, worktree: "tree", base: "base", candidate: "candidate"}
	run := store.Run{Stage: "review", Status: "failed", Failure: graph.ProviderRejected, Worktree: "tree", BaseCommit: "base", CandidateCommit: "candidate"}
	if err := applyAttemptResult(a, run, attemptRunResult{}); err != nil || len(a.findings) != 1 || !a.fromReview {
		t.Fatalf("provider review replaced findings: %+v %v", a.findings, err)
	}
	run.Stage = "capture"
	if err := applyAttemptResult(a, run, attemptRunResult{}); err != nil {
		t.Fatalf("provider capture without candidate: %v", err)
	}
}

func closeProviderRun(t *testing.T, f *fixture, id int64, kind graph.Failure) {
	if err := f.db.FinishRun(f.ctx, id, "failed", kind, `{}`, store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	f.transition("t1", graph.Event{Kind: graph.AttemptFailed, Failure: kind, MaxAttempts: f.deps.Limits.MaxAttempts})
}

func appendDeltaSpend(t *testing.T, f *fixture, id int64, output int) {
	appendRestartEvent(t, f, id, agent.ModelRequest, codex.Request{Instructions: agent.CheckpointInstructions, Items: []codex.Item{{Kind: "message", Role: "user", Text: "delta"}}}, f.clock.Now())
	appendRestartEvent(t, f, id, agent.ModelResponse, codex.Response{Status: "completed", Usage: codex.Usage{Output: output}}, f.clock.Now())
}

func dropWorktree(t *testing.T, f *fixture) {
	runs := runsAt(f.runs("t1"), "implement")
	if err := os.RemoveAll(runs[len(runs)-1].Worktree); err != nil {
		t.Fatal(err)
	}
}

func sameConversationItem(got, want codex.Item) bool {
	return got.Kind == want.Kind && got.Role == want.Role && got.Text == want.Text && got.CallID == want.CallID && got.Arguments == want.Arguments && got.Output == want.Output
}

func joinedRequest(req codex.Request) string {
	var b strings.Builder
	for _, item := range req.Items {
		b.WriteString(item.Text)
		b.WriteString(item.Arguments)
		b.WriteString(item.Output)
	}
	return b.String()
}
