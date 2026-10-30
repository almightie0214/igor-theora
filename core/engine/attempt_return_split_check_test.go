package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func checkAttemptReturnSplitCheck(t *testing.T) {
	for _, mode := range []string{"id corrected", "cycle", "compare", "review started", "write error", "definition changed", "stop", "stop record error"} {
		t.Run(mode, func(t *testing.T) { checkSplitCheckRow(t, mode) })
	}
}

func splitCheckFixture(t *testing.T, mode string) (*fixture, *attemptState, int64) {
	var f *fixture
	if mode == "compare" {
		f = newCompareFixture(t, "t1")
	} else if mode == "review started" {
		f = newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"one"}}, {ID: "t2", Touches: []string{"two"}}}, nil)
	} else {
		f = newFixture(t, oneTask(), nil)
	}
	a, source := returnSource(t, f)
	if mode == "review started" {
		scopeSQL(t, f, `INSERT INTO runs(goal_id,task_id,attempt,round,stage,status,started_at) VALUES(?,'goal-review',0,0,'goal_review','running',?)`, f.goalID, f.clock.Now().Format(time.RFC3339))
	}
	_, err := f.db.RecordAttemptAdvice(f.ctx, ref(a.task), source, f.clock.Now())
	designOK(t, err)
	returnReader(t, f)
	return f, a, source
}

func splitCheckReply(id int64, mode string) codex.Item {
	child, deps := "small", []string{}
	if mode == "id corrected" {
		child = "t1"
	}
	if mode == "cycle" {
		deps = []string{"t1"}
	}
	item := toolCall("submit_advice", map[string]any{"request_id": id, "verdict": "split", "reason": "smaller prerequisite", "instruction": "retain original outcome",
		"split": map[string]any{"tasks": []any{map[string]any{"id": child, "title": "Small prerequisite", "spec": "extract boundary", "touches": []string{"small.go"}, "deps": deps}}, "integration_spec": "Integrate the prerequisite and keep all original completion checks."}})
	item.CallID = "split-bad"
	return item
}

func checkSplitCheckRow(t *testing.T, mode string) {
	f, a, source := splitCheckFixture(t, mode)
	before := attemptSplitSnapshot(t, f, source)
	firstRun := ""
	f.provider.set("t1/reviewer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			firstRun = req.RunID
			if err := splitCheckMutation(ctx, f, mode); err != nil {
				return codex.Response{}, err
			}
			return response(splitCheckReply(flowRequestID(req), mode)), nil
		}
		if n != 1 {
			return codex.Response{}, fmt.Errorf("unexpected extra judgment after correction")
		}
		if err := checkRejectedSplitRequest(t, f, source, req, before, firstRun); err != nil {
			return codex.Response{}, err
		}
		verdict := "continue"
		if mode == "id corrected" {
			verdict = "split"
		}
		item := attemptAdviceReply(flowRequestID(req), verdict)
		item.CallID = "corrected-choice"
		return response(item), nil
	})
	designOK(t, f.e.start(f.ctx, ref(a.task)))
	job := f.e.active[taskKey{f.goalID, "t1"}]
	out := awaitSignal(t, f.waitCtx, job.done)
	job.done <- out
	switch mode {
	case "stop":
		checkStoppedSplit(t, f, out)
	case "stop record error":
		if out.err == nil || !strings.Contains(out.err.Error(), "stop record failed") {
			t.Fatal("stop hid child record failure", out)
		}
		designOK(t, f.e.stopTasks(f.ctx))
		if err := f.e.collect(f.ctx); err == nil || !strings.Contains(err.Error(), "stop record failed") {
			t.Fatal("collection hid actual failure", err)
		}
	case "write error", "definition changed":
		if out.err == nil || f.provider.count("t1/reviewer") != 1 {
			t.Fatal("technical/stale error became model rejection", out)
		}
		checkSplitCheckUnapplied(t, f, source)
	default:
		designOK(t, out.err)
		designOK(t, f.e.collect(f.ctx))
		checkAcceptedSplit(t, f, source)
	}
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

func checkStoppedSplit(t *testing.T, f *fixture, out outcome) {
	if out.err != nil || out.event.Failure != graph.Interrupted {
		t.Fatal("submission stop became technical failure", out)
	}
	designOK(t, f.e.stopTasks(f.ctx))
	designOK(t, f.e.collect(f.ctx))
	if task := f.task("t1"); task.Status != graph.Paused || task.PauseReason != graph.UserStop {
		t.Fatal(task)
	}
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
	events, err := f.db.Events(f.ctx, source)
	designOK(t, err)
	if countAttemptNotes(events, "attempt_applied") != 1 {
		t.Fatal("correction not applied once", events)
	}
}

func splitCheckMutation(ctx context.Context, f *fixture, mode string) error {
	switch mode {
	case "write error":
		scopeSQL(f.t, f, `CREATE TRIGGER reject_split_task BEFORE INSERT ON tasks WHEN NEW.id='small' BEGIN SELECT RAISE(ABORT,'split write failed'); END`)
	case "definition changed":
		scopeSQL(f.t, f, "UPDATE tasks SET spec='changed' WHERE goal_id=? AND id='t1'", f.goalID)
	case "stop", "stop record error":
		control, err := f.db.ExecutionControl(ctx)
		if err != nil {
			return err
		}
		_, err = f.db.SelectExecution(ctx, store.ExecutionRequest{Action: "stop", Scope: "task", Target: f.goalID + "/t1", ExpectedGeneration: control.Generation})
		if mode == "stop record error" {
			scopeSQL(f.t, f, `CREATE TRIGGER reject_stop_advisor BEFORE UPDATE ON runs WHEN OLD.stage='advisor' BEGIN SELECT RAISE(ABORT,'stop record failed'); END`)
		}
		return err
	}
	return nil
}

func checkSplitCheckUnapplied(t *testing.T, f *fixture, source int64) {
	decisions, err := f.db.Decisions(f.ctx, ref(f.task("t1")))
	designOK(t, err)
	events, err := f.db.Events(f.ctx, source)
	designOK(t, err)
	if len(decisions) != 0 || countAttemptNotes(events, "attempt_applied") != 0 || f.task("t1").Status != graph.Running {
		t.Fatal("failed submission was finalized", decisions, events)
	}
	_, err = f.db.Task(f.ctx, graph.TaskRef{GoalID: f.goalID, ID: "small"})
	if !errors.Is(err, store.ErrTaskNotFound) {
		t.Fatal("dry run left a child", err)
	}
}
