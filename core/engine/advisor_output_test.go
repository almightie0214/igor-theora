package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func checkAttemptAdviceOutput(t *testing.T) {
	for _, stage := range []string{"gate", "merge", "merge tree", "review", "prior review"} {
		t.Run(stage+" raw output", fixtureBubble(func(t *testing.T) { checkFailureGateOutput(t, stage) }))
	}
	for _, kind := range []string{"decision", "question"} {
		t.Run(kind+" output isolation", fixtureBubble(func(t *testing.T) { checkOrdinaryAdvisorOutput(t, kind) }))
	}
}

func failureGateOutputFixture(t *testing.T, stage string) (*fixture, *attemptState, int64, []string) {
	f, a, _, _ := advisorFixture(t)
	blocked := adviceOutputBoundaries(t, f, a)
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	opened := "gate"
	if stage == "review" || stage == "prior review" {
		opened = "review"
	}
	if err := f.e.openStage(f.ctx, a, opened); err != nil {
		t.Fatal(err)
	}
	gateID := a.runID
	command := gate.CommandResult{Argv: []string{"fixture", "long"}, ExitCode: 1,
		Stdout: []byte("FIRST-RAW-ONLY\n" + strings.Repeat("long gate output diagnostic line\n", 2500) + "LAST-RAW-ONLY\n"), Stderr: []byte("RAW-STDERR")}
	appendAdvisorOutput(t, f, gateID, command)
	summary := gate.Summary(gate.Report{Commands: []gate.CommandResult{command}}, gateID, "", nil)
	data, err := json.Marshal(map[string]any{"passed": false, "output": summary,
		"attempt_end": map[string]any{"max_fix_rounds": 1, "ordinary_rounds": 1, "consuming": true}})
	if err != nil {
		t.Fatal(err)
	}
	status, fail := "failed", graph.GateFailed
	if stage == "merge" || stage == "merge tree" {
		status, fail = "succeeded", ""
	}
	if err := f.db.FinishRun(f.ctx, gateID, status, fail, string(data), f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if stage == "prior review" {
		finalAdviceGate(t, f, a)
	}
	if stage == "merge" || stage == "merge tree" {
		if err := f.e.openStage(f.ctx, a, "merge"); err != nil {
			t.Fatal(err)
		}
		fail = graph.MergeConflict
		if stage == "merge tree" {
			gateID = nestedAdviceGate(t, f, a, command)
			fail = graph.MergedGateFailed
		}
		if err := f.db.FinishRun(f.ctx, a.runID, "failed", fail, "{}", f.clock.Now()); err != nil {
			t.Fatal(err)
		}
	}
	return f, a, gateID, blocked
}

// A later round can exhaust the attempt after an earlier candidate-check failure.
func finalAdviceGate(t *testing.T, f *fixture, a *attemptState) {
	a.round++
	if err := f.e.openStage(f.ctx, a, "gate"); err != nil {
		t.Fatal(err)
	}
	last := gate.CommandResult{Argv: []string{"fixture", "final gate"}, ExitCode: 1}
	appendAdvisorOutput(t, f, a.runID, last)
	data, err := json.Marshal(map[string]any{"passed": false, "output": gate.Summary(gate.Report{Commands: []gate.CommandResult{last}}, a.runID, "", nil)})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, a.runID, "failed", graph.GateFailed, string(data), f.clock.Now()); err != nil {
		t.Fatal(err)
	}
}

func nestedAdviceGate(t *testing.T, f *fixture, a *attemptState, command gate.CommandResult) int64 {
	tree := *a
	tree.worktree = filepath.Join(a.worktree, "integration")
	if err := f.e.openStage(f.ctx, &tree, "gate"); err != nil {
		t.Fatal(err)
	}
	appendAdvisorOutput(t, f, tree.runID, command)
	data, err := json.Marshal(map[string]any{"passed": false, "output": gate.Summary(gate.Report{Commands: []gate.CommandResult{command}}, tree.runID, "", nil)})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, tree.runID, "failed", graph.MergedGateFailed, string(data), f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	return tree.runID
}

func checkFailureGateOutput(t *testing.T, stage string) {
	f, a, gateID, blocked := failureGateOutputFixture(t, stage)
	callID := fmt.Sprintf("gate-%d-1", gateID)
	var requestID int64
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			requireText(t, requestText(req), fmt.Sprintf("Parent run: %d", a.runID), callID)
			if stage == "prior review" {
				requireText(t, requestText(req), "# Failure execution history", fmt.Sprintf("run %d / parent 0 / stage review / round 1 / failed / gate_failed", gateID), fmt.Sprintf("run %d / parent 0 / stage gate / round 2 / failed / gate_failed", a.runID))
			}
			if strings.Contains(requestText(req), "FIRST-RAW-ONLY") {
				t.Error("fixture did not omit the raw diagnostic from its summary")
			}
			fmt.Sscan(packetValue(req.Items[0].Text, "Request ID: "), &requestID)
			call := toolCall("read_output", map[string]any{"call_id": callID, "limit": 2})
			call.CallID = "first-page"
			return response(call), nil
		case 1:
			requireText(t, req.Items[len(req.Items)-1].Output, "showing 1-2", "FIRST-RAW-ONLY")
			return response(toolCall("read_output", map[string]any{"call_id": callID, "offset": 2501, "limit": 4})), nil
		case 2:
			requireText(t, req.Items[len(req.Items)-1].Output, "showing 2501-2504", "LAST-RAW-ONLY", "RAW-STDERR")
			calls := []codex.Item{toolCall("read_output", map[string]any{"call_id": "first-page", "limit": 2})}
			for _, id := range blocked {
				calls = append(calls, toolCall("read_output", map[string]any{"call_id": id}))
			}
			return response(calls...), nil
		default:
			outputs := req.Items[len(req.Items)-len(blocked)-1:]
			requireText(t, outputs[0].Output, "FIRST-RAW-ONLY")
			for i, output := range outputs[1:] {
				if !strings.Contains(output.Output, "tool_error:") || strings.Contains(output.Output, "PRIVATE-OUTPUT") {
					t.Errorf("foreign output %s accepted: %s", blocked[i], output.Output)
				}
			}
			return response(attemptAdviceReply(requestID, "split")), nil
		}
	})
	child, err := f.e.attemptAdvice(f.ctx, a, a.runID)
	if err != nil || child.Status != "succeeded" || f.provider.count("t1/reviewer") != 4 {
		t.Fatal("failure advisor did not consume scoped raw output", child, err)
	}
}

func adviceOutputBoundaries(t *testing.T, f *fixture, a *attemptState) []string {
	addExecutionGoal(t, f, "other", []graph.Task{{ID: "other"}}, nil)
	var ids []string
	for _, row := range []store.Run{
		{GoalID: "other", TaskID: "other", Attempt: 1, Stage: "gate"},
		{GoalID: "g1", TaskID: "t1", Attempt: 2, Stage: "gate"},
		{GoalID: "g1", TaskID: "t1", Attempt: 1, Stage: "gate", ParentRun: a.runID},
		{GoalID: "other", TaskID: "other", Attempt: 1, Stage: "review"},
		{GoalID: "g1", TaskID: "t1", Attempt: 2, Stage: "review"},
		{GoalID: "g1", TaskID: "t1", Attempt: 1, Stage: "review", ParentRun: a.runID},
		{GoalID: "g1", TaskID: "t1", Attempt: 1, Stage: "review", Status: "running"},
		{GoalID: "g1", TaskID: "t1", Attempt: 1, Stage: "review", Status: "ordinary output"},
	} {
		mode := row.Status
		row.Status = "running"
		row.Round, row.StartedAt = 1, f.clock.Now()
		id, err := f.db.StartRun(f.ctx, row)
		if err != nil {
			t.Fatal(err)
		}
		if mode == "ordinary output" {
			appendAdvisorOutput(t, f, id, map[string]any{"call_id": "reviewer-private", "output": "PRIVATE-OUTPUT", "Stdout": []byte("PRIVATE-OUTPUT")})
		} else {
			appendAdvisorOutput(t, f, id, gate.CommandResult{Argv: []string{"private"}, Stdout: []byte("PRIVATE-OUTPUT")})
		}
		if mode != "running" {
			if err := f.db.FinishRun(f.ctx, id, "succeeded", "", "{}", f.clock.Now()); err != nil {
				t.Fatal(err)
			}
		}
		ids = append(ids, fmt.Sprintf("gate-%d-1", id))
	}
	appendAdvisorOutput(t, f, a.runID, map[string]any{"call_id": "parent-private", "output": "PRIVATE-OUTPUT"})
	return append(ids, "parent-private")
}

func appendAdvisorOutput(t *testing.T, f *fixture, id int64, output any) {
	data, err := json.Marshal(output)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.AppendEvent(f.ctx, id, agent.ToolResult, string(data), f.clock.Now()); err != nil {
		t.Fatal(err)
	}
}

func checkOrdinaryAdvisorOutput(t *testing.T, kind string) {
	f, a, spec, _ := advisorFixture(t)
	request := advisorSource(t, f, a, kind, "scoped output")
	appendAdvisorOutput(t, f, a.runID, gate.CommandResult{Argv: []string{"private"}, Stdout: []byte("PRIVATE-OUTPUT")})
	appendAdvisorOutput(t, f, a.runID, map[string]any{"call_id": "parent-private", "output": "PRIVATE-OUTPUT"})
	gateID := fmt.Sprintf("gate-%d-1", a.runID)
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("read_output", map[string]any{"call_id": gateID}),
				toolCall("read_output", map[string]any{"call_id": "parent-private"})), nil
		}
		for _, item := range req.Items[len(req.Items)-2:] {
			if !strings.Contains(item.Output, "tool_error:") || strings.Contains(item.Output, "PRIVATE-OUTPUT") {
				t.Errorf("ordinary advisor read parent output: %s", item.Output)
			}
		}
		verdict := "ok"
		if kind == "question" {
			verdict = "answer"
		}
		return advisorReply(request.ID, verdict), nil
	})
	if _, err := spec.RequestAdvice(f.ctx, request); err != nil {
		t.Fatal(err)
	}
	if _, err := spec.Join(f.ctx); err != nil {
		t.Fatal(err)
	}
	if f.provider.count("t1/reviewer") != 2 {
		t.Fatal("output isolation was not exercised")
	}
}
