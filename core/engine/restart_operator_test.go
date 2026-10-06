package engine

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestRestartBudgetIgnoresDelayedGoalUpdate(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.clock.advance(-365 * 24 * time.Hour)
	_, a := seedRestartAttempt(t, f)
	appendRestartEvent(t, f, a.runID, agent.ModelResponse, response(codex.Item{Kind: "message", Role: "assistant", Text: "Working"}), f.clock.Now().Add(time.Minute))
	if _, err := f.db.UpdateGoal(f.ctx, []byte(`{"id":"g1","title":"Changed","spec":"Changed","tasks":[{"id":"t1","title":"Changed","spec":"Changed spec","deps":[],"touches":["t1.txt"]}]}`), "human"); err != nil {
		t.Fatal(err)
	}
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	next := f.e.continued[taskKey{"g1", "t1"}]
	if next == nil || next.spentTokens != 6 || next.spentDuration != time.Minute || next.continuedFrom != a.runID {
		t.Fatalf("updated attempt: %+v %s", next, f.log.String())
	}
	limits := f.e.agentSpec(f.ctx, next, "implementer").Limits
	if limits.MaxRunDuration != f.deps.Limits.MaxRunDuration-time.Minute {
		t.Fatalf("remaining duration: %v", limits.MaxRunDuration)
	}
}

func TestRestartEarlierSameRoundBudgetIgnoresDelayedAnswer(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.clock.advance(-365 * 24 * time.Hour)
	_, first := seedRestartAttempt(t, f)
	appendRestartEvent(t, f, first.runID, agent.ModelResponse, response(toolCall("ask_user", map[string]string{"question": "Which format?"})), f.clock.Now().Add(time.Minute))
	if err := f.db.FinishRun(f.ctx, first.runID, "failed", graph.NeedsInput, `{"question":"Which format?"}`, store.Usage{}, f.clock.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	f.transition("t1", graph.Event{Kind: graph.AttemptFailed, Failure: graph.NeedsInput, Question: "Which format?", MaxAttempts: 3})
	if err := f.db.Answer(f.ctx, graph.TaskRef{GoalID: "g1", ID: "t1"}, "Use text", "human"); err != nil {
		t.Fatal(err)
	}
	f.clock.advance(2 * time.Minute)
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	second := &attemptState{task: f.task("t1"), worktree: first.worktree, branch: first.branch, round: 1}
	if err := f.e.stage(f.ctx, second, "prepare", func() error { return f.e.prepare(f.ctx, second) }); err != nil {
		t.Fatal(err)
	}
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Attempt: 1, Round: 1, Stage: "implement", Worktree: second.worktree, BaseCommit: second.base, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	second.runID = id
	appendRestartEvent(t, f, id, agent.ModelRequest, codex.Request{Items: []codex.Item{{Kind: "message", Role: "user", Text: f.e.agentSpec(f.ctx, second, "implementer").Packet}}}, f.clock.Now())
	appendRestartEvent(t, f, second.runID, agent.ModelResponse, response(codex.Item{Kind: "message", Role: "assistant", Text: "Continuing"}), f.clock.Now().Add(time.Minute))
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	next := f.e.continued[taskKey{"g1", "t1"}]
	if next == nil || next.round != 1 || next.spentTokens != 12 || next.spentDuration != 2*time.Minute || next.continuedFrom != second.runID {
		t.Fatalf("answered attempt: %+v %s", next, f.log.String())
	}
	if next.packet.Operator == nil || next.packet.Operator.Answer != "Use text" {
		t.Fatalf("operator answer missing: %+v", next.packet.Operator)
	}
	limits := f.e.agentSpec(f.ctx, next, "implementer").Limits
	if limits.MaxTotalTokens != f.deps.Limits.MaxTotalTokens-12 || limits.MaxRunDuration != f.deps.Limits.MaxRunDuration-2*time.Minute {
		t.Fatalf("earlier budget missing: %+v", limits)
	}
}

func TestRestartIgnoresInterleavedTellAndParentMaestroRuns(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	a, first := seedInterleavedMaestroAttempt(t, f)
	err := MaestroOnce(f.ctx, f.deps, Trigger{Task: graph.TaskRef{GoalID: "g1", ID: "t1"}, Stderr: "child failed", Exits: []int{1, 1, 1}})
	var decision *ErrMaestroResult
	if !errors.As(err, &decision) || decision.Action != "restart" {
		t.Fatalf("parent Maestro: %v", err)
	}
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	checkMaestroRestartState(t, f, a)
	checkInterleavedMaestroRows(t, f, a, first)
}

func seedInterleavedMaestroAttempt(t *testing.T, f *fixture) (*attemptState, int64) {
	_, a := seedRestartAttempt(t, f)
	seedEmptyFix(t, f, a, "review")
	a.round = 2
	runs := runsAt(f.runs("t1"), "implement")
	a.runID = runs[len(runs)-1].ID
	request := codex.Request{Items: []codex.Item{{Kind: "message", Role: "user", Text: f.e.agentSpec(f.ctx, a, "implementer").Packet}}}
	appendRestartEvent(t, f, a.runID, agent.ModelRequest, request, f.clock.Now())
	appendRestartEvent(t, f, a.runID, agent.ModelResponse, response(codex.Item{Kind: "message", Role: "assistant", Text: "Fixing"}), f.clock.Now().Add(time.Minute))
	if err := f.db.Tell(f.ctx, graph.TaskRef{GoalID: "g1", ID: "t1"}, "Keep the current attempt", "human"); err != nil {
		t.Fatal(err)
	}
	f.provider.set("t1/maestro", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("reply", map[string]string{"text": "Continuing current attempt"})), nil
		}
		return response(toolCall("restart", map[string]any{})), nil
	})
	if err := f.e.startMaestro(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.waitJobs()
	first := a.runID
	startRestartContinuation(t, f, a)
	appendRestartEvent(t, f, a.runID, agent.ModelRequest, request, f.clock.Now())
	appendRestartEvent(t, f, a.runID, agent.ModelResponse, codex.Response{Usage: codex.Usage{Input: 1000, Output: 7}}, f.clock.Now().Add(time.Minute))
	return a, first
}

func checkMaestroRestartState(t *testing.T, f *fixture, a *attemptState) {
	next := f.e.continued[taskKey{"g1", "t1"}]
	if next == nil || next.round != 2 || next.worktree != a.worktree || next.candidate != a.candidate || next.continuedFrom != a.runID || next.spentTokens != 13 || next.spentDuration != 2*time.Minute {
		t.Fatalf("Maestro broke restart: %+v %s", next, f.log.String())
	}
	if f.task("t1").Attempt != 1 || next.packet.Previous != nil || !strings.HasPrefix(next.feedback, "# Restart") {
		t.Fatalf("Maestro changed attempt history: %+v", next)
	}
}

func checkInterleavedMaestroRows(t *testing.T, f *fixture, a *attemptState, first int64) {
	maestro := runsAt(f.runs("t1"), "maestro")
	if len(maestro) != 2 || maestro[0].ID <= first || maestro[0].ID >= a.runID || maestro[1].ID <= a.runID || maestro[0].Status != "succeeded" || maestro[1].Status != "succeeded" {
		t.Fatalf("Maestro rows: %+v", maestro)
	}
	if maestro[0].Worktree != filepath.Join(f.dir, ".theora", "worktrees", "maestro") {
		t.Fatal("tell Maestro did not use its own worktree")
	}
}

func startRestartContinuation(t *testing.T, f *fixture, a *attemptState) {
	previous := a.runID
	events, err := f.db.Events(f.ctx, previous)
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("null")
	if id := continuedNote(events); id != 0 {
		data, err = stageContinuation(data, id)
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := f.db.FinishRun(f.ctx, previous, "interrupted", graph.Interrupted, string(data), store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Attempt: 1, Round: a.round, Stage: "implement", Worktree: a.worktree, BaseCommit: a.base, CandidateCommit: a.candidate, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	a.runID = id
	appendRestartEvent(t, f, id, "note", map[string]int64{"continued_from": previous}, f.clock.Now())
}
