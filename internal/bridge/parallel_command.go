package bridge

import (
	"context"
	"errors"

	"github.com/almightie0214/igor-theora/internal/flow"
)

// RunReadyNodeRuns executes one explicitly bounded wave against already
// published Flow/Crew/Studio configuration. It does not publish graphs, refill
// the frontier, retry parked work, or grant provider capacity. Bindings and
// physical Resources are trusted local composition, never agent input.
// Results follow claim order; a sibling error never aborts the remaining Runs.
func RunReadyNodeRuns(ctx context.Context, config Config, command flow.DispatchCommand, bindings map[flow.NodeID]AgentBinding) (results []flow.DispatchResult, err error) {
	runtime, err := openRuntime(ctx, config)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, runtime.Close()) }()
	batch, err := runtime.agents.DispatchReady(ctx, command, bindings)
	if batch == nil {
		return nil, err
	}
	defer batch.Wait()
	for _, run := range batch.Runs {
		results = append(results, <-run.Done)
	}
	return results, err
}
