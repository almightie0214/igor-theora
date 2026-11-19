package engine

import (
	"context"
	"fmt"

	"github.com/almightie0214/igor-theora/core/agent"
)

// A literal tool ID is decoded once and never reinterpreted as a gate or execution.
func (e *Engine) ownRunOutput(ctx context.Context, runID int64, reference string) (string, error) {
	if _, _, err := agent.ParseRunReference(reference); err == nil {
		return "", fmt.Errorf("execution reference is outside this run's output access")
	}
	id, _, err := agent.ParseOutputReference(reference)
	if err != nil {
		return "", err
	}
	return e.deps.Store.RunToolOutput(ctx, runID, id)
}
