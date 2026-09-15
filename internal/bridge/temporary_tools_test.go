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
	call := studio.ToolCall{Lane: m.Admission.Lane, Run: m.ID, Invocation: "inv", ID: "request", Tool: "tool.request", RequestedTool: "workspace.patch", Reason: "edit existing file", Impact: "assigned workspace"}
	if _, err = rt.agents.store.DispatchTool(ctx, call); !errors.Is(err, studio.ErrUnavailable) {
		t.Fatal("unbound broker", err)
	}
	bindTemporaryToolPort(rt, LocalAPIConfig{Project: "project"})
	result, err := rt.agents.store.DispatchTool(ctx, call)
	if err != nil || result.Status != studio.ToolSucceeded {
		t.Fatal(result, err)
	}
	var recorded struct {
		Decision studio.TemporaryToolDecision
		Applied  bool
	}
	if json.Unmarshal(result.Output, &recorded) != nil || recorded.Decision.Status != "denied" || recorded.Applied {
		t.Fatal(string(result.Output))
	}
}
