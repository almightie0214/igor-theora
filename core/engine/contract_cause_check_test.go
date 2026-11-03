package engine

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func newCauseFixture(t *testing.T) *fixture {
	f := newFixture(t, oneTask(), nil)
	f.write(".theora/roles/cause/agent.md", strings.Repeat("Judge only fixed causes. ", 180))
	f.write(".theora/roles/cause/tools.md", "Use read-only tools and submit_cause.")
	return f
}

func causeSubmit(action string) codex.Item {
	return toolCall("submit", agent.Submit{Summary: "Address original findings", TestsRun: []string{},
		Dispositions: []agent.Disposition{{Finding: 1, Action: action, Reason: "First rule checked", Cause: "Broken assumption at writer; all sibling writers checked"},
			{Finding: 2, Action: "rejected", Reason: "Second rule already holds"}}})
}

func causeFindings() []agent.Finding {
	return []agent.Finding{{Severity: "blocking", Rule: "Every writer validates", File: "t1.txt", Summary: "First original finding", Reason: "Writer misses validation", Trigger: "Write an input that requires validation"},
		{Severity: "blocking", Rule: "Keep input", File: "t1.txt", Summary: "Second original finding", Reason: "Check retained input", Trigger: "Submit an input and read it back"}}
}

func causeReply(resolved bool) codex.Response {
	reason := "원인이 모든 경로에서 닫혔다"
	if !resolved {
		reason = "증상만 막음: 형제 writer에도 같은 검증을 적용하라"
	}
	return response(toolCall("submit_cause", agent.Cause{Prior: []agent.PriorFinding{{Finding: 1, Resolved: resolved, Reason: reason}}}))
}

func causeChildren(t *testing.T, f *fixture) []store.Run {
	runs, err := f.db.Runs(f.waitCtx, lanesRef(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return runsAt(runs, "review")
}

func caseCauseCheck(t *testing.T) {
	for _, mode := range []string{"unresolved", "resolved", "provider", "auth", "rejected", "gate"} {
		t.Run(mode, parallelFixtureBubble(func(t *testing.T) {

			f := newCauseFixture(t)
			if mode == "gate" {
				f.setGate(gateArgs("content", "t1.txt", "fixed\n"))
			}
			checks := 0
			installCauseReview(t, f, mode, &checks)
			f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
				if n == 0 {
					return writeSubmit("t1.txt", "initial\n"), nil
				}
				if mode == "gate" {
					return writeSubmit("t1.txt", "fixed\n"), nil
				}
				action := "fixed"
				if mode == "rejected" {
					action = "rejected"
				}
				if n > 1 {
					requireText(t, req.Items[len(req.Items)-1].Output, "cause check notice: round 2", "1. 증상만 막음", "rejected")
				}
				return response(toolCall("write_file", map[string]string{"path": "t1.txt", "content": "fixed\n"}), causeSubmit(action)), nil
			})
			f.done()
			want := 1
			if mode == "rejected" || mode == "gate" {
				want = 0
			}
			children := causeChildren(t, f)
			if checks != want || len(children) != want || f.task("t1").Attempt != 1 {
				t.Fatalf("checks %d children %+v task %+v", checks, children, f.task("t1"))
			}
			if want > 0 {
				checkCauseChild(t, f, children[0], mode)
			}
			if mode == "unresolved" && f.provider.count("t1/implementer") != 3 {
				t.Fatal("notice did not allow correction in the same round")
			}
		}))
	}
}

func installCauseReview(t *testing.T, f *fixture, mode string, checks *int) {
	reviews := 0
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		packet := req.Items[0].Text
		if strings.Contains(packet, "# Cause check") {
			(*checks)++
			requireText(t, packet, "First original finding", "Second original finding", "Broken assumption at writer", "rejected")
			switch mode {
			case "provider":
				return codex.Response{}, codex.ErrProviderUnavailable
			case "auth":
				return codex.Response{}, &codex.ErrProviderRejected{Status: 401, Body: "cause authentication denied"}
			}
			return causeReply(mode == "resolved"), nil
		}
		reviews++
		if reviews == 1 && mode != "gate" {
			return response(toolCall("submit_review", agent.Review{Prior: []agent.PriorFinding{}, Verdict: "changes_requested", Summary: "Two original findings", Findings: causeFindings()})), nil
		}
		if mode != "gate" {
			requireText(t, packet, "# Prior findings", "First original finding", "Second original finding", "First rule checked", "Second rule already holds")
			return passReview(1, 2), nil
		}
		return passReview(), nil
	})
}

func checkCauseChild(t *testing.T, f *fixture, child store.Run, mode string) {
	parents := runsAt(f.runs("t1"), "implement")
	if len(parents) != 2 || child.ParentRun != parents[1].ID || child.Round != 2 || child.Attempt != 1 || child.CandidateCommit == "" {
		t.Fatalf("child metadata %+v parents %+v", child, parents)
	}
	captures := runsAt(f.runs("t1"), "capture")
	if child.BaseCommit != runsAt(f.runs("t1"), "review")[0].CandidateCommit || runUsage(t, f, child.ID).Input != 5 && child.Status == "succeeded" {
		t.Fatalf("wrong diff or usage: %+v captures %+v", child, captures)
	}
	checkCauseOutcome(t, f, child, mode)
}

func checkCauseOutcome(t *testing.T, f *fixture, child store.Run, mode string) {
	if mode == "provider" {
		if child.Failure != graph.ProviderUnavailable || !strings.Contains(f.log.String(), "cause check failed; accepting submit") {
			t.Fatal("provider failure did not fail open", child, f.log.String())
		}
		f.e.providerMu.Lock()
		backoff := f.e.backoff
		f.e.providerMu.Unlock()
		// The independent review's completed response resets the observed outage.
		if backoff != 0 {
			t.Fatal("independent review did not retain ordinary provider observation")
		}
	} else if mode == "auth" {
		f.e.providerMu.Lock()
		paused, stage := f.e.authPaused, f.e.authStage
		f.e.providerMu.Unlock()
		if child.Failure != graph.ProviderRejected || !paused || stage != "review" {
			t.Fatal("cause auth failure did not remain attributed to reviewer", child, paused, stage)
		}
	} else if child.Status != "succeeded" {
		t.Fatal(child)
	}
}

func caseCauseParentLimit(t *testing.T) {
	for _, deadline := range []bool{false, true} {
		t.Run(map[bool]string{false: "canceled", true: "deadline"}[deadline], parallelFixtureBubble(func(t *testing.T) {

			checkCauseParentLimit(t, deadline)
		}))
	}
}

// Keep expiry deterministic while exposing the error returned by context.WithTimeout.
type causeDeadlineClock struct{ *testClock }

type causeDeadlineContext struct {
	context.Context
	clock  *testClock
	parent context.Context
	end    time.Time
}

func (c causeDeadlineClock) WithTimeout(ctx context.Context, duration time.Duration) (context.Context, context.CancelFunc) {
	child, cancel := c.testClock.WithTimeout(ctx, duration)
	return causeDeadlineContext{Context: child, clock: c.testClock, parent: ctx, end: c.Now().Add(duration)}, cancel
}

func (ctx causeDeadlineContext) Err() error {
	if err := ctx.Context.Err(); err != nil {
		if parentErr := ctx.parent.Err(); parentErr != nil {
			return parentErr
		}
		if !ctx.clock.Now().Before(ctx.end) {
			return context.DeadlineExceeded
		}
		return err
	}
	return nil
}

// Derived contexts must observe this clock's deadline error, not its inner cancellation.
// The fixture clock key passes through so the child request still reports the parent's remaining time.
func (ctx causeDeadlineContext) Value(key any) any {
	if _, ok := key.(*testClock); ok {
		return ctx.Context.Value(key)
	}
	return nil
}

func checkCauseParentLimit(t *testing.T, deadline bool) {
	f := newCauseFixture(t)
	base := f.ctx
	var cancel context.CancelFunc
	want := context.Canceled
	if deadline {
		f.ctx, cancel = (causeDeadlineClock{f.clock}).WithTimeout(base, 4*time.Hour)
		want = context.DeadlineExceeded
	} else {
		f.ctx, cancel = context.WithCancel(base)
	}
	defer cancel()
	entered := make(chan context.Context, 1)
	f.provider.set("t1/reviewer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		if strings.Contains(req.Items[0].Text, "# Cause check") {
			entered <- ctx
			<-ctx.Done()
			if !errors.Is(ctx.Err(), want) {
				t.Errorf("injected expiry = %v; want %v", ctx.Err(), want)
			}
			return codex.Response{}, ctx.Err()
		}
		return response(toolCall("submit_review", agent.Review{Prior: []agent.PriorFinding{}, Verdict: "changes_requested", Summary: "Fix", Findings: causeFindings()})), nil
	})
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t1.txt", "initial\n"), nil
		}
		return response(causeSubmit("fixed")), nil
	})
	f.tick()
	child := awaitSignal(t, f.waitCtx, entered)
	if deadline {
		if left, ok := f.clock.remaining(child); !ok || left != 4*time.Hour {
			t.Fatalf("cause check request remaining = %v, %t; want %v", left, ok, 4*time.Hour)
		}
	} else {
		requireNoDeadline(t, f.clock, child, "cause check request under a canceled parent")
	}
	if err := child.Err(); err != nil {
		t.Fatal("run duration interrupted cause check", err)
	}
	if deadline {
		f.clock.advance(4 * time.Hour)
	} else {
		cancel()
	}
	f.waitJobs()
	f.ctx = base
	children := causeChildren(t, f)
	if len(children) != 1 || children[0].Status != "interrupted" || children[0].Failure != graph.Interrupted {
		t.Fatal("parent context did not interrupt child", children)
	}
	parents := runsAt(f.runs("t1"), "implement")
	if len(parents) != 2 || parents[1].Failure != graph.Interrupted || len(runsAt(f.runs("t1"), "capture")) != 1 {
		t.Fatal("parent submit accepted or wrong failure", parents)
	}
}

func caseCauseRestart(t *testing.T) {
	f := newCauseFixture(t)
	entered := make(chan struct{}, 2)
	checks, reviews := 0, 0
	f.provider.set("t1/reviewer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		if strings.Contains(req.Items[0].Text, "# Cause check") {
			checks++
			if checks == 1 {
				entered <- struct{}{}
				<-ctx.Done()
				return codex.Response{}, ctx.Err()
			}
			return causeReply(true), nil
		}
		reviews++
		if reviews == 1 {
			return response(toolCall("submit_review", agent.Review{Prior: []agent.PriorFinding{}, Verdict: "changes_requested", Summary: "Fix", Findings: causeFindings()})), nil
		}
		return passReview(1, 2), nil
	})
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t1.txt", "initial\n"), nil
		}
		if n > 1 {
			message := req.Items[len(req.Items)-1].Text
			requireText(t, message, "# Findings")
			if strings.Contains(message, "lane ") {
				t.Error("cause run was reported as a lane", message)
			}
		}
		return response(toolCall("write_file", map[string]string{"path": "t1.txt", "content": "fixed\n"}), causeSubmit("fixed")), nil
	})
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	f.cancel()
	f.waitJobs()
	children := causeChildren(t, f)
	if len(children) != 1 || children[0].Status != "interrupted" {
		t.Fatal(children)
	}
	// Model the row a killed process leaves open, before startup closes it.
	scopeSQL(t, f, "UPDATE runs SET status='running',failure=NULL,finished_at=NULL WHERE id=?", children[0].ID)
	f.ctx, f.cancel = context.WithCancel(f.waitCtx)
	t.Cleanup(f.cancel)
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	if rows := causeChildren(t, f); rows[0].Status != "interrupted" {
		t.Fatal("startup left child open", rows)
	}
	f.done()
	if checks != 2 || len(causeChildren(t, f)) != 2 || f.task("t1").Attempt != 1 {
		t.Fatal("restart did not recheck in same attempt", checks, f.task("t1"))
	}
}

func caseCauseStoredResult(t *testing.T) {
	for _, resolved := range []bool{false, true} {
		t.Run(map[bool]string{false: "unresolved", true: "resolved"}[resolved], fixtureBubble(func(t *testing.T) {
			f := newCauseFixture(t)
			calls, reviews := 0, 0
			f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				if strings.Contains(req.Items[0].Text, "# Cause check") {
					calls++
					return causeReply(resolved), nil
				}
				reviews++
				if reviews == 1 {
					return response(toolCall("submit_review", agent.Review{Prior: []agent.PriorFinding{}, Verdict: "changes_requested", Summary: "Fix", Findings: causeFindings()})), nil
				}
				requireText(t, req.Items[0].Text, "First original finding", "Second original finding")
				return passReview(1, 2), nil
			})
			f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
				if n == 0 {
					return writeSubmit("t1.txt", "initial\n"), nil
				}
				if n == 2 {
					message := req.Items[len(req.Items)-1].Text
					requireText(t, message, "# Findings")
					if strings.Contains(message, "lane ") {
						t.Error("cause child polluted lane restart", message)
					}
				}
				if n == 3 {
					requireText(t, req.Items[len(req.Items)-1].Output, "cause check notice: round 2", "1. 증상만 막음")
				}
				return response(causeSubmit("fixed")), nil
			})
			first := stopBeforeCauseNotice(t, f)
			if calls != 1 || strings.HasPrefix(first, "cause check notice: round 2") == resolved {
				t.Fatal(first, calls)
			}
			f.e = New(f.deps)
			if err := f.e.Reset(f.ctx); err != nil {
				t.Fatal(err)
			}
			f.done()
			if calls != 1 || len(causeChildren(t, f)) != 1 || f.task("t1").Attempt != 1 {
				t.Fatal("stored result lost or rejudged", calls, f.task("t1"))
			}
			wantRequests := 4
			if resolved {
				wantRequests = 3
			}
			if f.provider.count("t1/implementer") != wantRequests {
				t.Fatal("stored result was not delivered", f.provider.count("t1/implementer"))
			}
		}))
	}
}

func stopBeforeCauseNotice(t *testing.T, f *fixture) string {
	f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	a := f.e.newAttempt(f.task("t1"), nil)
	if err := f.e.stage(f.ctx, a, "prepare", func() error { return f.e.prepare(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	if err := f.e.roundStages(f.ctx, a); failure(err) != graph.ReviewRejected {
		t.Fatal("initial review did not reject", err)
	} else if err := f.e.closeStage(f.ctx, a, err, ""); err != nil {
		t.Fatal(err)
	}
	a.round = 2
	a.feedback = agent.BuildRoundMessage(2, "", a.findings)
	if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
		t.Fatal(err)
	}
	a.gitExpected = nil
	if err := f.e.openTaskGit(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	spec := f.e.agentSpec(f.ctx, a, "implementer")
	var first string
	notice := spec.SubmitNotice
	spec.SubmitNotice = func(ctx context.Context, submit agent.Submit) (string, error) {
		var err error
		first, err = notice(ctx, submit)
		return first, err
	}
	sink := spec.Sink
	spec.Sink = func(kind string, payload json.RawMessage) error {
		var item codex.Item
		if kind == agent.ToolResult && json.Unmarshal(payload, &item) == nil && item.CallID == "submit" {
			return errors.New("process stopped before parent submit result")
		}
		return sink(kind, payload)
	}
	if _, err := agent.Run(f.ctx, spec); err == nil {
		t.Fatal("simulated stop did not interrupt parent result storage")
	}
	if err := f.e.closeStage(f.ctx, a, context.Canceled, ""); err != nil {
		t.Fatal(err)
	}
	return first
}
