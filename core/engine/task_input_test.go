package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"testing/synctest"
)

func TestTaskInputDelivery(t *testing.T) {
	t.Run("running and submit", checkTaskInputRunning)
	t.Run("window refusal", checkTaskInputWindow)
	t.Run("consecutive restarts", checkTaskInputRestart)
	for _, boundary := range []string{"before save", "after save", "after send", "save failure"} {
		t.Run(boundary, fixtureBubble(func(t *testing.T) { checkTaskInputStop(t, boundary) }))
	}
	t.Run("waiting stages and next attempt", checkTaskInputStages)
	t.Run("chat answer", checkChatAnswerDelivery)
}

func taskInputSQL(t *testing.T, f *fixture, query string) {
	db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(f.waitCtx, query); err != nil {
		t.Fatal(err)
	}
}

func taskInputSpec(f *fixture, a *attemptState) agent.Spec {
	s := f.e.agentSpec(f.ctx, a, "implementer")
	s.CheckSubmit, s.SubmitNotice, s.Join, s.Close = nil, nil, nil, nil
	return s
}

func tellTaskInput(t *testing.T, f *fixture, body string) {
	if err := f.db.Tell(f.waitCtx, graph.TaskRef{GoalID: "G-1", ID: "T-1"}, body, "human"); err != nil {
		t.Fatal(err)
	}
}

func checkTaskInputRunning(t *testing.T) { synctest.Test(t, bubblecheckTaskInputRunning) }

func bubblecheckTaskInputRunning(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	tellTaskInput(t, f, "first")
	_, a := seedTaskImplementRun(t, f, "T-1")
	s := taskInputSpec(f, a)
	joins := 0
	s.Join = func(context.Context) (string, error) {
		joins++
		if joins == 1 {
			tellTaskInput(t, f, "during join")
		}
		return "", nil
	}
	notices := 0
	s.SubmitNotice = func(context.Context, agent.Submit) (string, error) {
		notices++
		if notices == 1 {
			tellTaskInput(t, f, "during submit check")
		}
		return "", nil
	}
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			assertTaskInputBodies(t, req, "first")
			tellTaskInput(t, f, "during provider")
			return response(toolCall("list_dir", map[string]string{"path": "."})), nil
		}
		if n == 1 {
			assertTaskInputBodies(t, req, "first", "during provider")
		} else {
			assertTaskInputBodies(t, req, "first", "during provider", "during join", "during submit check")
		}
		return response(toolCall("submit", map[string]any{"summary": "done", "tests_run": []string{}}), toolCall("write_file", map[string]string{"path": "ignored", "content": "bad"})), nil
	})
	r, err := agent.Run(f.ctx, s)
	if err != nil || r.Kind != "submit" || f.provider.count("T-1/implementer") != 3 {
		t.Fatalf("result=%s err=%v calls=%d", r.Kind, err, f.provider.count("T-1/implementer"))
	}
	for _, item := range r.Conversation.Items {
		if item.Name == "write_file" {
			t.Fatal("submit notice retained trailing write")
		}
	}
	pending, err := f.db.PendingTaskInputs(f.ctx, a.runID)
	if err != nil || len(pending) != 0 {
		t.Fatalf("pending=%v err=%v", pending, err)
	}
}

func assertTaskInputBodies(t *testing.T, req codex.Request, bodies ...string) {
	var got []string
	for _, item := range req.Items {
		if strings.HasPrefix(item.Text, "# Task input ") {
			if item.Role != "user" {
				t.Fatal("input is not a user message")
			}
			heading, body, _ := strings.Cut(item.Text, "\n\n")
			// Source attribution is checked separately; retain this contract's body/order comparison.
			if strings.HasSuffix(heading, "(human_answer)") && strings.HasPrefix(body, "Human question ") && len(got) < len(bodies) &&
				(strings.HasSuffix(body, "\nHuman answer:\n"+bodies[len(got)]) || strings.HasSuffix(body, "\n"+chatInterpretationHeader+bodies[len(got)])) {
				body = bodies[len(got)]
			}
			got = append(got, body)
		}
	}
	if strings.Join(got, "|") != strings.Join(bodies, "|") {
		t.Fatalf("inputs=%q want=%q", got, bodies)
	}
}

func checkTaskInputStop(t *testing.T, boundary string) {
	f := newFixture(t, oneTask(), nil)
	_, a := seedTaskImplementRun(t, f, "T-1")
	tellTaskInput(t, f, "keep me")
	s := taskInputSpec(f, a)
	ctx, cancel := context.WithCancel(f.waitCtx)
	defer cancel()
	record := s.TaskRequest
	s.TaskRequest = func(ctx context.Context, data json.RawMessage, ids []int64) error {
		if boundary == "before save" {
			cancel()
		}
		if err := record(ctx, data, ids); err != nil {
			return err
		}
		if boundary == "after save" {
			cancel()
		}
		return nil
	}
	if boundary == "save failure" {
		taskInputSQL(t, f, `CREATE TRIGGER input_fail BEFORE UPDATE OF delivered_run ON task_inputs BEGIN SELECT RAISE(ABORT,'input write failed'); END`)
	}
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		assertTaskInputBodies(t, req, "keep me")
		cancel()
		return codex.Response{}, ctx.Err()
	})
	_, err := agent.Run(ctx, s)
	if err == nil || boundary != "save failure" && !errors.Is(err, context.Canceled) {
		t.Fatalf("stop=%s err=%v", boundary, err)
	}
	wantCalls := 0
	if boundary == "after send" {
		wantCalls = 1
	}
	if f.provider.count("T-1/implementer") != wantCalls {
		t.Fatal("provider called across stop/storage boundary")
	}
	if boundary == "save failure" {
		taskInputSQL(t, f, "DROP TRIGGER input_fail")
	}
	continueTaskInput(t, f, a)
}

func continueTaskInput(t *testing.T, f *fixture, a *attemptState) {
	if err := f.db.FinishRun(f.waitCtx, a.runID, "interrupted", "interrupted", "{}", f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}
	var err error
	f.db, err = store.Open(filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	f.e.deps.Store = f.db
	// openStage continues a saved conversation (keeping delivered inputs in Prior) or starts fresh.
	next, err := f.e.resume(f.waitCtx, f.task("T-1"))
	if err != nil || next == nil || next.entry != "implement" {
		t.Fatalf("interrupted implement restart: %+v %v", next, err)
	}
	if err := f.e.openStage(f.waitCtx, next, "implement"); err != nil {
		t.Fatal(err)
	}
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		assertTaskInputBodies(t, req, "keep me")
		return response(toolCall("submit", map[string]any{"summary": "continued", "tests_run": []string{}})), nil
	})
	if _, err := agent.Run(f.waitCtx, taskInputSpec(f, next)); err != nil {
		t.Fatal(err)
	}
}

func checkTaskInputStages(t *testing.T) { synctest.Test(t, bubblecheckTaskInputStages) }

func bubblecheckTaskInputStages(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	continueAttemptChoices(t, f)
	_, a := seedTaskImplementRun(t, f, "T-1")
	for _, stage := range []string{"gate", "review", "merge"} {
		id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "G-1", TaskID: "T-1", Stage: stage, Attempt: 1, Round: 1, StartedAt: f.clock.Now()})
		if err != nil {
			t.Fatal(err)
		}
		tellTaskInput(t, f, stage)
		if err := f.db.FinishRun(f.ctx, id, "succeeded", "", "{}", f.clock.Now()); err != nil {
			t.Fatal(err)
		}
	}
	f.transition("T-1", graph.Event{Kind: graph.UserStopped})
	tellTaskInput(t, f, "paused")
	if f.task("T-1").Status != graph.Paused {
		t.Fatal("tell changed paused state")
	}
	f.transition("T-1", graph.Event{Kind: graph.ExecutionStarted, AllDependenciesDone: true})
	if err := f.db.FinishRun(f.ctx, a.runID, "failed", "review_rejected", `{"attempt_end":{"loop":"review","evidence":[{"finding":1,"summary":"still failing"}]}}`, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	a.choiceSource = a.runID
	designOK(t, f.e.returnAttempt(f.ctx, a).err)
	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	a.task = f.task("T-1")
	var err error
	a.runID, err = f.db.StartRun(f.ctx, store.Run{GoalID: "G-1", TaskID: "T-1", Stage: "implement", Attempt: 2, Round: 1, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		assertTaskInputBodies(t, req, "gate", "review", "merge", "paused")
		return response(toolCall("submit", map[string]any{"summary": "next attempt", "tests_run": []string{}})), nil
	})
	if _, err := agent.Run(f.ctx, taskInputSpec(f, a)); err != nil {
		t.Fatal(err)
	}
}
