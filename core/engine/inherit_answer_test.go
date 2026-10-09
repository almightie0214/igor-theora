package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestInheritReviewFixAfterBudget(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Limits.MaxAttempts = 2
	f.e.deps.Limits.MaxFixRounds = 2
	f.e.deps.Limits.MaxTotalTokens = 10
	f.provider.set("t1/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return rejectReview(), nil
		}
		return passReview(), nil
	})
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			resp := writeSubmit("t1.txt", "first\n")
			resp.Usage = codex.Usage{Output: 1}
			return resp, nil
		}
		if n == 1 {
			resp := response(toolCall("read_file", map[string]any{"path": "t1.txt"}))
			resp.Usage = codex.Usage{Output: 20}
			return resp, nil
		}
		last := req.Items[len(req.Items)-1].Text
		requireText(t, last, "# Attempt 2", "# Previous findings", "Check behavior")
		if strings.Contains(last, "\n# Findings\n") {
			t.Error("continued message used a findings heading")
		}
		return response(toolCall("submit", map[string]any{"summary": "Address finding", "tests_run": []string{"fixture gate"}, "dispositions": []any{}})), nil
	})
	f.until(func() bool { return f.task("t1").Status == graph.Done || f.task("t1").Status == graph.Blocked })
	if f.task("t1").Status != graph.Done {
		t.Fatalf("continued fix did not finish: %+v log=%s", f.task("t1"), f.log.String())
	}
	runs := runsAt(f.runs("t1"), "implement")
	if len(runs) < 3 || runs[1].Failure != graph.BudgetExhausted {
		t.Fatalf("fix round did not exhaust the budget: %+v", runs)
	}
	var result struct {
		Budget string `json:"budget"`
	}
	if err := json.Unmarshal([]byte(runs[1].Result), &result); err != nil || result.Budget != "limit" {
		t.Fatalf("budget cause = %s (%v)", runs[1].Result, err)
	}
}

func TestAnswerContinuesAttempt(t *testing.T) {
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
}

func TestAnswerFallbackInheritsTree(t *testing.T) {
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
	if err = f.db.AppendEvent(f.ctx, run.ID, "model_request", "{", f.clock.Now()); err != nil {
		t.Fatal(err)
	}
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

func TestAnswerSurvivesInterruptBeforeRequest(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	task, asked := seedTaskImplementRun(t, f, "t1")
	spec := f.e.agentSpec(f.ctx, asked, "implementer")
	appendRestartEvent(t, f, asked.runID, "model_request", codex.Request{Items: []codex.Item{{Kind: "message", Role: "user", Text: spec.Packet}}}, f.clock.Now())
	appendRestartEvent(t, f, asked.runID, "model_response", response(toolCall("ask_user", map[string]any{"question": "Which behavior?", "context": "Two valid choices"})), f.clock.Now())
	if err := f.db.AppendEvent(f.ctx, asked.runID, "note", `{"operator_answer":{"Question":"Which behavior?","Answer":"Use option A"}}`, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(map[string]string{"question": "Which behavior?"})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, asked.runID, "failed", graph.NeedsInput, string(data), store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	continued, err := f.db.StartRun(f.ctx, store.Run{GoalID: task.GoalID, TaskID: task.ID, Attempt: task.Attempt, Round: 1, Stage: "implement", Worktree: asked.worktree, BaseCommit: asked.base, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	link, err := json.Marshal(map[string]any{"continued_from": asked.runID})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, continued, "interrupted", graph.Interrupted, string(link), store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if len(req.Items) == 0 || !strings.HasPrefix(req.Items[len(req.Items)-1].Text, "# Operator answer\n") {
			t.Errorf("reopened run lost the answer: %+v", req.Items)
		}
		requireText(t, req.Items[len(req.Items)-1].Text, "Which behavior?", "Use option A")
		return writeSubmit("t1.txt", "option A\n"), nil
	})
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.done()
	if f.task("t1").Status != graph.Done || f.task("t1").Attempt != 1 {
		t.Fatalf("interrupted answer was not reopened: %+v", f.task("t1"))
	}
}

func seedOwnedRun(t *testing.T, f *fixture, attempt int, worktree, base string) {
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Attempt: attempt, Round: 1, Stage: "prepare", Worktree: worktree, BaseCommit: base, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	result, err := json.Marshal(map[string]string{"base_commit": base})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, id, "succeeded", "", string(result), store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
}

func openPrepare(t *testing.T, f *fixture, task graph.Task, worktree, base string) int64 {
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: task.GoalID, TaskID: task.ID, Attempt: task.Attempt, Round: 1, Stage: "prepare", Worktree: worktree, BaseCommit: base, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func writeJournal(t *testing.T, f *fixture, runID int64, fromBranch, toBranch, base string) {
	note, err := json.Marshal(map[string]any{"inherit_move": moveNote{
		From: 1, To: 2, FromBranch: fromBranch, ToBranch: toBranch,
		Commit: base, Base: base, JournalRun: runID,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.AppendEvent(f.ctx, runID, "note", string(note), f.clock.Now()); err != nil {
		t.Fatal(err)
	}
}

func journalClosed(t *testing.T, f *fixture, runID, journal int64, outcome string) bool {
	events, err := f.db.Events(f.ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	want := `"journal_run":` + jsonNumber(journal)
	for _, event := range events {
		if event.Kind == "note" && strings.Contains(event.Payload, "inherit_move_done") && strings.Contains(event.Payload, want) && strings.Contains(event.Payload, outcome) {
			return true
		}
	}
	return false
}

func jsonNumber(id int64) string {
	data, _ := json.Marshal(id)
	return string(data)
}
