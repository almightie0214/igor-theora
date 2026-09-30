package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestEmptyCeilingCompositionBindsCrewDenial(t *testing.T) {
	ctx := context.Background()
	rt, err := openRuntime(ctx, resolvedTestConfig(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rt.Close() })
	call := admitCeilingToolRequest(t, ctx, rt)
	if _, err = rt.agents.store.DispatchTool(ctx, call); !errors.Is(err, studio.ErrUnavailable) {
		t.Fatal("unbound broker", err)
	}
	bindTemporaryToolPort(rt, LocalAPIConfig{Project: "project"}, func(project string) bool { return project == "project" })
	result, err := rt.agents.store.DispatchTool(ctx, call)
	if err != nil || result.Status != studio.ToolSucceeded {
		t.Fatal(result, err)
	}
	requireCrewDeniedRequest(t, ctx, rt, result)
}

func admitCeilingToolRequest(t *testing.T, ctx context.Context, rt *bridgeRuntime) studio.ToolCall {
	t.Helper()
	harnessPublish(t, rt.root.flow)
	q := harnessClaim(t, rt.root.flow, "ceiling-claim")
	publish := crewRuntimeFixture(t)
	revision, err := rt.root.crew.Publish(ctx, publish)
	if err != nil {
		t.Fatal(err)
	}
	b := AgentBinding{ExecutorKey: q.ExecutorKey, Crew: crew.ResolveRequest{Project: "project", Revision: revision.Revision, ConfigDigest: revision.Digest, Agent: crew.AgentID(publish.Registry.Roles[0].ID)}, Execution: studio.ExecutionScope{Workspace: t.TempDir(), ScopeDigest: [32]byte{1}}, ContextView: "initial", Budget: studio.BudgetSnapshot{Source: "project"}, Output: flow.Port{Name: "out", Type: "text"}, Outcome: "done"}
	m, err := rt.agents.admit(ctx, q, b)
	if err != nil {
		t.Fatal(err)
	}
	return studio.ToolCall{Lane: m.Admission.Lane, Run: m.ID, Invocation: "inv", ID: "request", Tool: "tool.request", RequestedTool: "workspace.patch", Reason: "edit existing file", Impact: "assigned workspace"}
}

func requireCrewDeniedRequest(t *testing.T, ctx context.Context, rt *bridgeRuntime, result studio.ToolResult) {
	t.Helper()
	var recorded struct {
		Decision studio.TemporaryToolDecision
		Applied  bool
	}
	if json.Unmarshal(result.Output, &recorded) != nil || recorded.Decision.Status != "denied" || recorded.Applied || len(recorded.Decision.Evidence) == 0 {
		t.Fatal(string(result.Output))
	}
	var decision crew.TemporaryResult
	if json.Unmarshal(recorded.Decision.Evidence, &decision) != nil || decision.Status != "denied" || decision.Kind != "request" || decision.Tool != "workspace.patch" {
		t.Fatal(string(recorded.Decision.Evidence))
	}
	states, err := rt.root.crew.QueryTemporaryTools(ctx, "project", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, state := range states {
		if state.Result.Command == decision.Command && state.Result.Status == "denied" && state.Result.Tool == decision.Tool {
			return
		}
	}
	t.Fatal(states)
}
