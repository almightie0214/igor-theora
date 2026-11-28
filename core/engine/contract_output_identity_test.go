package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

func checkOutputIdentityCollision(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	a := laneAttempt(t, f)
	spec := f.e.agentSpec(f.ctx, a, "implementer")
	execution := seedCheckRecord(t, f, a.runID, "check", agent.RunCheck{Argv: []string{"node", "verify.mjs"}}, "RUN DB")
	designOK(t, agent.WriteRunOutput(spec.RunOutputDir, "check", "RUN ORIGINAL"))
	generic := agent.OutputReference(execution)
	if generic == execution {
		t.Fatal("output namespaces overlap", execution)
	}
	seedGenericOutput(t, f, a.runID, execution, "BROWSER DB")
	designOK(t, agent.WriteToolOutput(spec.OutputDir, execution, "BROWSER ORIGINAL"))
	designOK(t, agent.WriteToolOutput(spec.OutputDir, "browser", "BARE ORIGINAL"))
	foreign, err := f.db.StartRun(f.ctx, store.Run{GoalID: a.task.GoalID, TaskID: a.task.ID, Stage: "implement", Attempt: 2, Round: 1, StartedAt: f.clock.Now()})
	designOK(t, err)
	foreignRef := seedCheckRecord(t, f, foreign, "check", agent.RunCheck{Argv: []string{"node", "other.mjs"}}, "FOREIGN EXECUTION")
	designOK(t, agent.WriteToolOutput(spec.OutputDir, foreignRef, "SHADOW FILE"))
	runOutputQueries(t, f, spec, [][2]string{{execution, "RUN ORIGINAL"}, {generic, "BROWSER ORIGINAL"}, {"browser", "BARE ORIGINAL"}, {foreignRef, "tool_error:"}})
	// A literal query stays literal after a file miss; it cannot become a run reference.
	spec.OutputDir = ""
	runOutputQueries(t, f, spec, [][2]string{{execution, "RUN ORIGINAL"}, {generic, "BROWSER DB"}})
	laneID, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.LanesGoal, TaskID: store.LanesTask, ParentRun: a.runID, Stage: "implement", Attempt: 1, Round: 1, StartedAt: f.clock.Now()})
	designOK(t, err)
	lane := f.e.laneSpec(f.ctx, a, &laneState{index: 1, runID: laneID, paths: []string{"left.txt"}}, laneInputs(), f.e.attemptSettings(f.ctx, a))
	seedGenericOutput(t, f, laneID, execution, "LANE BROWSER DB")
	designOK(t, agent.WriteToolOutput(lane.OutputDir, execution, "LANE BROWSER ORIGINAL"))
	runOutputQueries(t, f, lane, [][2]string{{execution, "tool_error:"}, {generic, "LANE BROWSER ORIGINAL"}})
	lane.OutputDir = ""
	runOutputQueries(t, f, lane, [][2]string{{execution, "tool_error:"}, {generic, "LANE BROWSER DB"}})
}

func seedGenericOutput(t *testing.T, f *fixture, run int64, id, output string) {
	t.Helper()
	designOK(t, appendGenericOutput(f, run, id, output))
}

func appendGenericOutput(f *fixture, run int64, id, output string) error {
	raw, err := json.Marshal(map[string]string{"type": "function_call_output", "call_id": id, "output": output})
	if err != nil {
		return err
	}
	return f.db.AppendEvent(f.ctx, run, agent.ToolResult, string(raw), f.clock.Now())
}

func runOutputQueries(t *testing.T, f *fixture, spec agent.Spec, queries [][2]string) {
	t.Helper()
	step := 0
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if step > 0 {
			output := req.Items[len(req.Items)-1].Output
			if !strings.Contains(output, queries[step-1][1]) {
				return codex.Response{}, fmt.Errorf("query %s: got %s, want %s", queries[step-1][0], output, queries[step-1][1])
			}
		}
		if step == len(queries) {
			return response(toolCall("submit", agent.Submit{Summary: "outputs verified", TestsRun: []string{}})), nil
		}
		query := queries[step][0]
		step++
		return response(toolCall("read_output", map[string]any{"call_id": query})), nil
	})
	result, err := agent.Run(f.ctx, spec)
	designOK(t, err)
	if result.Submit == nil || step != len(queries) {
		t.Fatalf("query result=%+v step=%d", result, step)
	}
}
