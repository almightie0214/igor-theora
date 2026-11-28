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
	for _, stage := range []string{"gate", "gate Go leaf", "merge", "merge tree", "review", "prior review"} {
		t.Run(stage+" raw output", fixtureBubble(func(t *testing.T) { checkFailureGateOutput(t, stage) }))
	}
}

const longGateDiagnostic = "long gate output diagnostic line\n"

func failureGateOutputFixture(t *testing.T, stage string) (*fixture, *attemptState, int64, []string) {
	f, a, _, _ := advisorFixture(t)
	blocked := adviceOutputBoundaries(t, f, a)
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	command := gate.CommandResult{Argv: []string{"fixture", "long"}, ExitCode: 1,
		Stdout: []byte("FIRST-RAW-ONLY\n" + strings.Repeat(longGateDiagnostic, 2500) + "LAST-RAW-ONLY\n"), Stderr: []byte("RAW-STDERR")}
	if stage == "gate Go leaf" {
		command.Argv = []string{"go", "test", "./..."}
		command.Stdout = []byte("--- FAIL: TestCase/LEAF-RAW-ONLY" + strings.Repeat("x", 80<<10) + " (0.00s)\nFAIL\tm/pkg\t0.01s\n")
	}
	if strings.HasPrefix(stage, "gate") {
		return f, a, finishAdviceFailureGate(t, f, a, command), blocked
	}
	return f, a, seedAdviceFailureOutput(t, f, a, stage, command), blocked
}

func seedAdviceFailureOutput(t *testing.T, f *fixture, a *attemptState, stage string, command gate.CommandResult) int64 {
	t.Helper()
	opened := "gate"
	if stage == "review" || stage == "prior review" {
		opened = "review"
	}
	if err := f.e.openStage(f.ctx, a, opened); err != nil {
		t.Fatal(err)
	}
	gateID := a.runID
	appendAdvisorOutput(t, f, gateID, command)
	summary := gate.Summary(gate.Report{Commands: []gate.CommandResult{command}}, gateID, "", nil)
	data, err := json.Marshal(map[string]any{"passed": false, "output": summary,
		"attempt_end": map[string]any{"loop": "gate", "evidence": gate.FailureItems(gate.Report{Commands: []gate.CommandResult{command}})}})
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
	return gateID
}

type adviceDiagnosticGate struct{ command gate.CommandResult }

func (adviceDiagnosticGate) Prepare(context.Context, string, []gate.PrepareOption, gate.Options) ([]gate.CommandResult, func() error, error) {
	return unexpectedPrepare()
}

func (g adviceDiagnosticGate) Run(_ context.Context, _ string, commands [][]string, _ gate.Options) (gate.Report, error) {
	if len(commands) != 1 || strings.Join(commands[0], " ") != strings.Join(g.command.Argv, " ") {
		return gate.Report{}, fmt.Errorf("unexpected diagnostic commands: %q", commands)
	}
	return gate.Report{Commands: []gate.CommandResult{g.command}}, nil
}

func finishAdviceFailureGate(t *testing.T, f *fixture, a *attemptState, command gate.CommandResult) int64 {
	t.Helper()
	f.setGate(command.Argv)
	a.base = f.base
	f.e.deps.Gate = adviceDiagnosticGate{command}
	cause := f.e.roundGate(f.ctx, a)
	if failure(cause) != graph.GateFailed || a.runID == 0 {
		t.Fatalf("candidate gate did not fail: %v", cause)
	}
	id := a.runID
	designOK(t, f.e.closeStage(f.ctx, a, cause, ""))
	run, err := f.db.LastRun(f.ctx, ref(a.task), "gate")
	if err != nil || run.ID != id || run.Status != "failed" {
		t.Fatalf("missing completed diagnostic gate run %d: found %d (%s), %v", id, run.ID, run.Status, err)
	}
	assertGateFailureItems(t, run, command)
	return id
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
	sourceID := a.runID
	if strings.HasPrefix(stage, "gate") {
		sourceID = gateID
	}
	var requestID int64
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			text := requestText(req)
			requireText(t, text, fmt.Sprintf("Parent run: %d", sourceID), callID)
			if strings.Contains(text, `"failure_items"`) || strings.Contains(text, "LEAF-RAW-ONLY") {
				t.Error("failure request copied storage-only failure items")
			}
			if stage == "prior review" {
				requireText(t, text, "# Failure execution history", fmt.Sprintf("run %d / parent 0 / stage review / round 1 / failed / gate_failed", gateID), fmt.Sprintf("run %d / parent 0 / stage gate / round 2 / failed / gate_failed", sourceID))
			}
			if strings.Contains(text, "FIRST-RAW-ONLY") || len(text) >= len(longGateDiagnostic)*2500 {
				t.Errorf("first failure request includes raw output (%d bytes)", len(text))
			}
			fmt.Sscan(packetValue(req.Items[0].Text, "Request ID: "), &requestID)
			call := toolCall("read_output", map[string]any{"call_id": callID, "limit": 2})
			call.CallID = "output:note"
			return response(call), nil
		case 1:
			if stage == "gate Go leaf" {
				return finishLongLeafAdvice(t, req, requestID), nil
			}
			requireText(t, req.Items[len(req.Items)-1].Output, "showing 1-2", "FIRST-RAW-ONLY")
			return response(toolCall("read_output", map[string]any{"call_id": callID, "offset": 2501, "limit": 4})), nil
		case 2:
			requireText(t, req.Items[len(req.Items)-1].Output, "showing 2501-2504", "LAST-RAW-ONLY", "RAW-STDERR")
			calls := []codex.Item{toolCall("read_output", map[string]any{"call_id": agent.OutputReference("output:note"), "limit": 2})}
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
	child, err := f.e.attemptAdvice(f.ctx, a, sourceID)
	wantCalls := 4
	if stage == "gate Go leaf" {
		wantCalls = 2
	}
	if err != nil || child.Status != "succeeded" || f.provider.count("T-1/reviewer") != wantCalls {
		t.Fatal("failure advisor did not consume scoped raw output", child, err)
	}
}

func finishLongLeafAdvice(t *testing.T, req codex.Request, id int64) codex.Response {
	requireText(t, req.Items[len(req.Items)-1].Output, "LEAF-RAW-ONLY")
	return response(attemptAdviceReply(id, "split"))
}

func adviceOutputBoundaries(t *testing.T, f *fixture, a *attemptState) []string {
	addExecutionGoal(t, f, "G-2", []graph.Task{{ID: "T-2"}}, nil)
	var ids []string
	for _, row := range []store.Run{
		{GoalID: "G-2", TaskID: "T-2", Attempt: 1, Stage: "gate"},
		{GoalID: "G-1", TaskID: "T-1", Attempt: 2, Stage: "gate"},
		{GoalID: "G-1", TaskID: "T-1", Attempt: 1, Stage: "gate", ParentRun: a.runID},
		{GoalID: "G-2", TaskID: "T-2", Attempt: 1, Stage: "review"},
		{GoalID: "G-1", TaskID: "T-1", Attempt: 2, Stage: "review"},
		{GoalID: "G-1", TaskID: "T-1", Attempt: 1, Stage: "review", ParentRun: a.runID},
		{GoalID: "G-1", TaskID: "T-1", Attempt: 1, Stage: "review", Status: "running"},
		{GoalID: "G-1", TaskID: "T-1", Attempt: 1, Stage: "review", Status: "ordinary output"},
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
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			first := toolCall("read_output", map[string]any{"call_id": gateID})
			first.CallID = "output:note"
			return response(first, toolCall("read_output", map[string]any{"call_id": "parent-private"})), nil
		}
		if n == 1 {
			for _, item := range req.Items[len(req.Items)-2:] {
				if !strings.Contains(item.Output, "tool_error:") || strings.Contains(item.Output, "PRIVATE-OUTPUT") {
					t.Errorf("ordinary advisor read parent output: %s", item.Output)
				}
			}
			return response(toolCall("read_output", map[string]any{"call_id": agent.OutputReference("output:note")})), nil
		}
		requireText(t, req.Items[len(req.Items)-1].Output, "1: tool_error:")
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
	if f.provider.count("T-1/reviewer") != 3 {
		t.Fatal("literal output and isolation were not exercised")
	}
}
