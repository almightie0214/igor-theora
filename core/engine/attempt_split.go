package engine

import (
	"context"

	"github.com/almightie0214/igor-theora/core/graph"
)

// File completion precedes graph effects under the same task decision lock.
func (e *Engine) applyAttemptSplit(ctx context.Context, task graph.TaskRef, sourceID, decisionSeq int64) error {
	return e.withDecisionLock(ctx, task, func() error {
		if _, err := e.publishDecisions(ctx, task); err != nil {
			return err
		}
		return e.deps.Store.ApplyAttemptSplit(ctx, task, sourceID, decisionSeq, e.deps.Clock.Now())
	})
}
