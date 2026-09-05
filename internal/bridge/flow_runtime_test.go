package bridge

import (
	"context"
	"errors"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestRuntimeInitializesAndClosesFlowAdmission(t *testing.T) {
	ctx := context.Background()
	rt, err := openRuntime(ctx, resolvedTestConfig(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	command := flow.ClaimCommand{Project: "project", Goal: "missing", CommandID: "claim"}
	if _, err := rt.root.flow.Claim(ctx, command); !errors.Is(err, flow.ErrNotFound) {
		t.Fatalf("Flow not initialized before ready: %v", err)
	}
	if err := rt.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.root.flow.Claim(ctx, command); !errors.Is(err, flow.ErrRuntimeUnavailable) {
		t.Fatalf("Flow admission remains open: %v", err)
	}
}
