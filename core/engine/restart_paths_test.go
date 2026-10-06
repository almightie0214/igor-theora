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
	"github.com/almightie0214/igor-theora/core/store"
)

func TestRestartBeforeFirstRequestRefillsPacket(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	_, a := seedTaskImplementRun(t, f, "t1")
	if _, err := f.db.UpdateGoal(f.ctx, []byte(`{"id":"g1","title":"Changed goal","spec":"Changed goal spec","tasks":[{"id":"t1","title":"Changed task","spec":"Changed task spec","deps":[],"touches":["t1.txt"]}]}`), "human"); err != nil {
		t.Fatal(err)
	}
	// Operator notes use the store wall clock. End the fixture's activity at
	// its injected clock so this packet test does not measure real elapsed time.
	appendRestartEvent(t, f, a.runID, "note", map[string]string{"fixture": "end of activity"}, f.clock.Now())
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	prior := f.e.continued[taskKey{"g1", "t1"}]
	if prior == nil || prior.conversation != nil || prior.continuedFrom != 0 {
		t.Fatalf("no-request path: %+v", prior)
	}
	f.done()
	runs := runsAt(f.runs("t1"), "implement")
	if len(runs) != 2 || runs[1].Worktree != a.worktree || len(runsAt(f.runs("t1"), "prepare")) != 1 {
		t.Fatalf("runs: %+v", runs)
	}
	f.provider.mu.Lock()
	req := f.provider.requests[0]
	f.provider.mu.Unlock()
	if !strings.Contains(req.Items[0].Text, "Changed task spec") || strings.Contains(req.Items[0].Text, "# Restart") {
		t.Fatalf("packet not refilled: %s", req.Items[0].Text)
	}
}

func TestRestartSecondProcessDeathCarriesOutputOnly(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	_, a := seedRestartAttempt(t, f)
	appendRestartEvent(t, f, a.runID, agent.ModelResponse, response(codex.Item{Kind: "message", Role: "assistant", Text: "first run"}), f.clock.Now().Add(time.Minute))
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	prior := f.e.continued[taskKey{"g1", "t1"}]
	if prior == nil {
		t.Fatal(f.log.String())
	}
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Attempt: 1, Round: 1, Stage: "implement", Worktree: a.worktree, BaseCommit: a.base, StartedAt: f.clock.Now().Add(time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	// Leave the second run open, as if the process died before FinishRun.
	appendRestartEvent(t, f, id, "note", map[string]int64{"continued_from": a.runID}, f.clock.Now().Add(time.Minute))
	items := append(prior.conversation.Items, codex.Item{Kind: "message", Role: "user", Text: restartMessage})
	appendRestartEvent(t, f, id, agent.ModelRequest, codex.Request{Items: items}, f.clock.Now().Add(time.Minute))
	resp := response(codex.Item{Kind: "message", Role: "assistant", Text: "second run"})
	resp.Usage = codex.Usage{Input: 1000, CachedInput: 100, Output: 7}
	appendRestartEvent(t, f, id, agent.ModelResponse, resp, f.clock.Now().Add(2*time.Minute))
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	next := f.e.continued[taskKey{"g1", "t1"}]
	if next == nil || next.spentTokens != 13 || next.spentDuration != 2*time.Minute || next.continuedFrom != id {
		t.Fatalf("second restart: %+v %s", next, f.log.String())
	}
	runs := runsAt(f.runs("t1"), "implement")
	var value attemptRunResult
	if err := json.Unmarshal([]byte(runs[1].Result), &value); err != nil || value.ContinuedFrom != a.runID {
		t.Fatalf("crashed result: %s %v", runs[1].Result, err)
	}
}

func TestRestartReviewFixKeepsFindingsAndPacket(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	blocked := make(chan struct{})
	f.provider.set("t1/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return rejectReview(), nil
		}
		return passReview(), nil
	})
	f.provider.set("t1/implementer", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t1.txt", "round one\n"), nil
		}
		if n == 1 {
			close(blocked)
			<-ctx.Done()
			return codex.Response{}, ctx.Err()
		}
		return response(toolCall("submit", map[string]any{"summary": "Reject finding", "tests_run": []string{"fixture"}, "dispositions": []agent.Disposition{{Finding: 1, Action: "rejected", Reason: "already correct"}}})), nil
	})
	stopped := make(chan error, 1)
	go func() { stopped <- f.e.Run(f.ctx) }()
	awaitSignal(t, blocked)
	f.cancel()
	checkStopped(t, stopped)
	f.ctx, f.cancel = context.WithCancel(context.Background())
	t.Cleanup(f.cancel)
	if _, err := f.db.UpdateGoal(f.ctx, []byte(`{"id":"g1","title":"Changed","spec":"Changed","tasks":[{"id":"t1","title":"Changed","spec":"Changed spec","deps":[],"touches":["t1.txt"]}]}`), "human"); err != nil {
		t.Fatal(err)
	}
	// Keep the restart duration on the injected clock, not the operator note's
	// wall clock; this test covers findings and packet snapshots.
	runs := runsAt(f.runs("t1"), "implement")
	appendRestartEvent(t, f, runs[len(runs)-1].ID, "note", map[string]string{"fixture": "end of activity"}, f.clock.Now())
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	a := f.e.continued[taskKey{"g1", "t1"}]
	if a == nil || a.round != 2 || len(a.findings) != 1 || a.candidate == "" {
		t.Fatalf("round state missing: %+v %s", a, f.log.String())
	}
	if !strings.HasPrefix(a.feedback, "# Restart") || strings.Contains(a.feedback, "# Round") {
		t.Fatalf("wrong message: %s", a.feedback)
	}
	if a.spentTokens != 0 {
		t.Fatalf("earlier round charged: %+v", a)
	}
	f.done()
	checkRestartReviewPacket(t, f)
	if f.task("t1").Attempt != 1 {
		t.Fatal("fix continuation consumed attempt")
	}
}

func TestRestartEmptyFixRunUsesRoundMessage(t *testing.T) {
	t.Parallel()
	for _, stage := range []string{"gate", "review"} {
		t.Run(stage, func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			_, a := seedRestartAttempt(t, f)
			seedEmptyFix(t, f, a, stage)
			if err := f.e.Reset(f.ctx); err != nil {
				t.Fatal(err)
			}
			next := f.e.continued[taskKey{"g1", "t1"}]
			if next == nil || next.round != 1 || next.entry != stage || next.continuedFrom != 0 || next.conversation == nil {
				t.Fatalf("empty fix state: %+v %s", next, f.log.String())
			}
			if stage == "gate" {
				f.e.deps.Gate = &restartGate{failAt: 1}
			} else {
				f.provider.set("t1/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
					if n == 1 {
						return rejectReview(), nil
					}
					return passReview(), nil
				})
			}
			var dispositions []agent.Disposition
			if stage == "review" {
				dispositions = []agent.Disposition{{Finding: 1, Action: "rejected", Reason: "already correct"}}
			}
			f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				text := req.Items[len(req.Items)-1].Text
				if !strings.HasPrefix(text, "# Round 2") || strings.Contains(text, "# Restart") {
					t.Errorf("fix message: %s", text)
				}
				return response(toolCall("submit", map[string]any{"summary": "Fix task", "tests_run": []string{"fixture"}, "dispositions": dispositions})), nil
			})
			f.done()
			if f.task("t1").Attempt != 1 || len(runsAt(f.runs("t1"), "prepare")) != 1 {
				t.Fatal("empty fix restarted attempt")
			}
		})
	}
}

func seedEmptyFix(t *testing.T, f *fixture, a *attemptState, stage string) {
	a.submit = &agent.Submit{Summary: "First implementation", TestsRun: []string{"fixture"}}
	data, err := json.Marshal(a.submit)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, a.runID, "succeeded", "", string(data), store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.worktree, "t1.txt"), []byte("first implementation\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := f.e.stage(f.ctx, a, "capture", func() error { return f.e.capture(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	var execute func() error
	if stage == "gate" {
		execute = func() error {
			a.result = map[string]string{"output": "fix gate"}
			return &agent.RunError{Failure: string(graph.GateFailed)}
		}
	} else {
		if err := f.e.stage(f.ctx, a, "gate", func() error { return f.e.gate(f.ctx, a, a.worktree, a.base, false) }); err != nil {
			t.Fatal(err)
		}
		f.provider.set("t1/reviewer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) { return rejectReview(), nil })
		execute = func() error { return f.e.review(f.ctx, a) }
	}
	err = f.e.stage(f.ctx, a, stage, execute)
	if failure(err) != graph.GateFailed && failure(err) != graph.ReviewRejected {
		t.Fatalf("fix stage: %v", err)
	}
	if err := f.e.closeStage(f.ctx, a, err, ""); err != nil {
		t.Fatal(err)
	}
	f.provider.set("t1/reviewer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) { return passReview(), nil })
	_, err = f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Attempt: 1, Round: 2, Stage: "implement", Worktree: a.worktree, BaseCommit: a.base, CandidateCommit: a.candidate, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
}

func TestRestartFallbackDoesNotResetOtherTask(t *testing.T) {
	t.Parallel()
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}}, {ID: "t2", Touches: []string{"t2.txt"}}}, nil)
	_, first := seedRestartAttempt(t, f)
	_, second := seedTaskImplementRun(t, f, "t2")
	spec := f.e.agentSpec(f.ctx, second, "implementer")
	appendRestartEvent(t, f, second.runID, agent.ModelRequest, codex.Request{Items: []codex.Item{{Kind: "message", Role: "user", Text: spec.Packet}}}, f.clock.Now())
	if err := f.db.AppendEvent(f.ctx, first.runID, "note", "{", f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	if f.task("t1").Status != graph.ReadyStatus || f.task("t2").Status != graph.Running {
		t.Fatalf("tasks: %+v %+v", f.task("t1"), f.task("t2"))
	}
	if len(f.e.continued) != 1 || f.e.continued[taskKey{"g1", "t2"}] == nil {
		t.Fatalf("continued entries: %+v", f.e.continued)
	}
	f.done()
	if f.task("t1").Attempt != 1 || f.task("t2").Attempt != 1 {
		t.Fatal("reset consumed an attempt")
	}
}

func checkRestartReviewPacket(t *testing.T, f *fixture) {
	f.provider.mu.Lock()
	defer f.provider.mu.Unlock()
	var packet string
	for _, req := range f.provider.requests {
		if req.Model == "reviewer" {
			packet = req.Items[0].Text
		}
	}
	if !strings.Contains(packet, "Implement t1") || strings.Contains(packet, "Changed spec") || !strings.Contains(packet, "# Prior findings") || !strings.Contains(packet, "already correct") {
		t.Fatalf("review packet: %s", packet)
	}
}
