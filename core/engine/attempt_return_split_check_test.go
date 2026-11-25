package engine

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"testing/synctest"
)

func checkAttemptReturnSplitCheck(t *testing.T) {
	for _, mode := range []string{"id corrected", "cycle"} {
		t.Run(mode, fixtureBubble(func(t *testing.T) { checkCorrectedSplit(t, mode) }))
	}
	t.Run("write error", fixtureBubble(func(t *testing.T) { checkSplitFallback(t, "write error", true) }))
	t.Run("definition changed", fixtureBubble(func(t *testing.T) { checkSplitFallback(t, "definition changed", false) }))
	t.Run("stop", checkStoppedSplit)
}

// splitRetryFixture records two retries (step 1 and step 2), then fails attempt 3's capture.
func splitRetryFixture(t *testing.T, mode string) (*fixture, *attemptState, int64) {
	f := newFixture(t, oneTask(), nil)
	if mode == "review started" {
		f = newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"one"}}, {ID: "t2", Touches: []string{"two"}}}, nil)
	}
	f.write(".theora/roles/advisor/agent.md", strings.Repeat("Write only the smaller prerequisite tasks. ", 110))
	f.write(".theora/roles/advisor/tools.md", "Read only; end with submit_advice.")
	a, first := returnSource(t, f)
	if _, err := f.db.RecordAttemptAdvice(f.ctx, ref(a.task), first, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	a.choiceSource = first
	designOK(t, f.e.returnAttempt(f.ctx, a).err)
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	second := openCaptureFailure(t, f)
	if _, err := f.db.RecordAttemptAdvice(f.ctx, ref(f.task("t1")), second, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	a2 := f.e.newAttempt(f.task("t1"), nil)
	a2.choiceSource = second
	designOK(t, f.e.returnAttempt(f.ctx, a2).err)
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	third := openCaptureFailure(t, f)
	if _, err := f.db.RecordAttemptAdvice(f.ctx, ref(f.task("t1")), third, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if mode == "review started" {
		scopeSQL(t, f, `INSERT INTO runs(goal_id,task_id,attempt,round,stage,status,started_at) VALUES(?,'goal-review',0,0,'goal_review','running',?)`, f.goalID, f.clock.Now().Format(time.RFC3339))
	}
	returnReader(t, f)
	a = f.e.newAttempt(f.task("t1"), nil)
	return f, a, third
}

func splitCheckReply(id int64, mode string) codex.Item {
	child, deps := "small", []string{}
	if mode == "id corrected" {
		child = "t1"
	}
	if mode == "cycle" {
		deps = []string{"t1"}
	}
	if mode == "review started" {
		child = "goal-review"
	}
	item := toolCall("submit_advice", map[string]any{"request_id": id, "verdict": "split", "reason": "smaller prerequisite", "instruction": "retain original outcome",
		"split": map[string]any{"tasks": []any{map[string]any{"id": child, "title": "Small prerequisite", "spec": "extract boundary", "touches": []string{"small.go"}, "deps": deps}}, "integration_spec": "Integrate the prerequisite and keep all original completion checks."}})
	item.CallID = "split-bad"
	return item
}

func checkCorrectedSplit(t *testing.T, mode string) {
	f, a, source := splitRetryFixture(t, mode)
	before := attemptSplitSnapshot(t, f, source)
	firstRun := ""
	f.provider.set("t1/reviewer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			firstRun = req.RunID
			return response(splitCheckReply(flowRequestID(req), mode)), nil
		}
		if n != 1 {
			return codex.Response{}, fmt.Errorf("unexpected extra judgment after correction")
		}
		if err := checkRejectedSplitRequest(t, f, source, req, before, firstRun); err != nil {
			return codex.Response{}, err
		}
		item := attemptAdviceReply(flowRequestID(req), "split")
		item.CallID = "corrected-choice"
		return response(item), nil
	})
	designOK(t, f.e.start(f.ctx, ref(a.task)))
	job := f.e.active[taskKey{f.goalID, "t1"}]
	out := awaitSignal(t, f.waitCtx, job.done)
	job.done <- out
	designOK(t, out.err)
	designOK(t, f.e.collect(f.ctx))
	checkAcceptedSplit(t, f, source)
}

func checkRejectedSplitRequest(t *testing.T, f *fixture, source int64, req codex.Request, before, firstRun string) error {
	if req.RunID != firstRun {
		return fmt.Errorf("rejection opened a different child")
	}
	rejected := false
	for _, item := range req.Items {
		if item.Kind == "function_call_output" && item.CallID == "split-bad" && strings.Contains(item.Output, "submit_advice rejected") {
			rejected = true
		}
	}
	if !rejected {
		return fmt.Errorf("split rejection was not delivered to its submitting child")
	}
	if snapshot := attemptSplitSnapshot(t, f, source); snapshot != before {
		return fmt.Errorf("preflight changed graph, selection or source")
	}
	decisions, err := f.db.Decisions(f.ctx, ref(f.task("t1")))
	if err != nil || len(decisions) != 0 {
		return fmt.Errorf("rejected choice committed a decision: %v %v", decisions, err)
	}
	return nil
}

func checkAcceptedSplit(t *testing.T, f *fixture, source int64) {
	decisions, err := f.db.Decisions(f.ctx, ref(f.task("t1")))
	designOK(t, err)
	if len(decisions) != 1 || decisions[0].CallID != "corrected-choice" || f.provider.count("t1/reviewer") != 2 {
		t.Fatal("correction did not commit once", decisions)
	}
	children, err := f.db.LaneRuns(f.ctx, source)
	designOK(t, err)
	if len(children) != 1 || children[0].Status != "succeeded" || decisions[0].RunID != children[0].ID {
		t.Fatal("correction lost child identity", children)
	}
	if countAttemptAdvice(t, f, source, true) != 1 {
		t.Fatal("correction not applied once")
	}
	if task := f.task("t1"); task.Status != graph.Pending || task.Attempt != 3 {
		t.Fatal("split did not return the original Task to pending", task)
	}
	notices, err := f.db.FailureChoiceNotices(f.ctx)
	designOK(t, err)
	if len(notices) != 3 || notices[2].Choice != "split" || notices[2].Fallback || notices[2].Tasks == 0 {
		t.Fatal("split notice missing", notices)
	}
}

// A failed split-writing child never stops the Task: it retries the next attempt.
func checkSplitFallback(t *testing.T, mode string, retried bool) {
	f, a, source := splitRetryFixture(t, mode)
	f.provider.set("t1/reviewer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			if err := splitCheckMutation(ctx, f, mode); err != nil {
				return codex.Response{}, err
			}
			return response(attemptAdviceReply(flowRequestID(req), "split")), nil
		}
		return codex.Response{}, fmt.Errorf("split child must not be rerun")
	})
	designOK(t, f.e.start(f.ctx, ref(a.task)))
	job := f.e.active[taskKey{f.goalID, "t1"}]
	out := awaitSignal(t, f.waitCtx, job.done)
	job.done <- out
	if !retried {
		// A changed Task definition rejects both the split and its retry; nothing advances.
		if out.err == nil {
			t.Fatal("stale source accepted after a failed split", out)
		}
		notices, err := f.db.FailureChoiceNotices(f.ctx)
		designOK(t, err)
		if len(notices) != 2 || countAttemptAdvice(t, f, source, true) != 0 {
			t.Fatal("rejected split recorded a notice or applied", notices)
		}
		return
	}
	designOK(t, out.err)
	designOK(t, f.e.collect(f.ctx))
	checkSplitFallbackRetried(t, f, source)
}

func checkSplitFallbackRetried(t *testing.T, f *fixture, source int64) {
	notices, err := f.db.FailureChoiceNotices(f.ctx)
	designOK(t, err)
	if len(notices) != 3 || notices[2].Choice != "continue" || !notices[2].Fallback || notices[2].Keep {
		t.Fatal("failed split did not fall back to a retry", notices)
	}
	if task := f.task("t1"); task.Status != graph.ReadyStatus || task.Attempt != 4 {
		t.Fatal("fallback did not start the next attempt", task)
	}
	turn, err := f.db.ModelTurn(f.ctx, ref(f.task("t1")), 4)
	designOK(t, err)
	if turn == nil || turn.Step != 3 || turn.Keep {
		t.Fatal("split fallback turn did not target the next model", turn)
	}
	if countAttemptAdvice(t, f, source, true) != 1 || f.provider.count("t1/implementer") != 0 {
		t.Fatal("fallback applied twice or bypassed judgment", f.log.String())
	}
}

func checkStoppedSplit(t *testing.T) { synctest.Test(t, bubblecheckStoppedSplit) }

func bubblecheckStoppedSplit(t *testing.T) {
	f, a, _ := splitRetryFixture(t, "stop")
	f.provider.set("t1/reviewer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		if err := splitCheckMutation(ctx, f, "stop"); err != nil {
			return codex.Response{}, err
		}
		return response(attemptAdviceReply(flowRequestID(req), "split")), nil
	})
	designOK(t, f.e.start(f.ctx, ref(a.task)))
	job := f.e.active[taskKey{f.goalID, "t1"}]
	out := awaitSignal(t, f.waitCtx, job.done)
	job.done <- out
	if out.err != nil || out.event.Failure != graph.Interrupted {
		t.Fatal("submission stop became technical failure", out)
	}
	designOK(t, f.e.stopTasks(f.ctx))
	designOK(t, f.e.collect(f.ctx))
	if task := f.task("t1"); task.Status != graph.Paused || task.PauseReason != graph.UserStop {
		t.Fatal(task)
	}
}

func splitCheckMutation(ctx context.Context, f *fixture, mode string) error {
	switch mode {
	case "write error":
		scopeSQL(f.t, f, `CREATE TRIGGER reject_split_task BEFORE INSERT ON tasks WHEN NEW.id='small' BEGIN SELECT RAISE(ABORT,'split write failed'); END`)
	case "definition changed":
		scopeSQL(f.t, f, "UPDATE tasks SET spec='changed' WHERE goal_id=? AND id='t1'", f.goalID)
	}
	control, err := f.db.ExecutionControl(ctx)
	if err != nil {
		return err
	}
	if mode != "stop" {
		return nil
	}
	_, err = f.db.SelectExecution(ctx, store.ExecutionRequest{Action: "stop", Scope: "task", Target: f.goalID + "/t1", ExpectedGeneration: control.Generation})
	return err
}
