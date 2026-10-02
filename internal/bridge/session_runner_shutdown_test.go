package bridge

import (
	"context"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
)

// Scheduler shutdown is not a user Stop and must retain the approved scope.
// The barrier makes cancellation arrive during a real runner owner query.
func TestSessionRunnerShutdownPreservesApprovedScope(t *testing.T) {
	_, _, rt := localAPIFixture(t)
	harnessPublish(t, rt.root.flow)
	before, err := rt.root.flow.QueryExecutionScope(t.Context(), "project")
	if err != nil {
		t.Fatal(err)
	}
	entered := make(chan struct{})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	runner, err := flow.StartExecutionRunner(ctx, rt.root.flow, "project", flow.ExecutionRunnerPorts{
		Registry: func(context.Context, flow.ProjectKey) (flow.WorkAgentRegistry, error) {
			t.Error("unexpected admission after shutdown")
			return flow.WorkAgentRegistry{}, nil
		},
		Reconcile: func(ctx context.Context, _ flow.ProjectKey) error { close(entered); <-ctx.Done(); return ctx.Err() },
		Prepare: func(context.Context, flow.WorkRequirement) (flow.ExecutionResources, error) {
			t.Error("unexpected preparation")
			return flow.ExecutionResources{}, nil
		},
		Execute: func(context.Context, flow.ExecutionRequest) (flow.SettleCommand, error) {
			t.Error("unexpected dispatch")
			return flow.SettleCommand{}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer runner.Close()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("runner did not reach owner query")
	}
	cancel()
	runner.Close()
	after, err := rt.root.flow.QueryExecutionScope(t.Context(), "project")
	if err != nil || !after.Active || after.Revision != before.Revision || after.CommandID != before.CommandID {
		t.Fatalf("scheduler cancellation consumed approved scope: before=%+v after=%+v err=%v", before, after, err)
	}
}
