package bridge

import (
	"context"

	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func assertClaimScope(t *testing.T, rt *bridgeRuntime, q flow.ExecutionRequest) {
	t.Helper()
	for _, mutate := range []func(*flow.ExecutionRequest){
		func(r *flow.ExecutionRequest) { r.Project = "foreign" },
		func(r *flow.ExecutionRequest) { r.ClaimToken = "stale" },
		func(r *flow.ExecutionRequest) { r.TaskGraph.Revision++ },
		func(r *flow.ExecutionRequest) { r.Inputs = nil },
	} {
		bad := q
		mutate(&bad)
		if _, err := rt.root.flow.ReadClaimMaterial(context.Background(), bad); err == nil {
			t.Fatal("altered claim accepted")
		}
	}
}
