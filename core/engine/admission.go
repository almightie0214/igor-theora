package engine

import (
	"context"

	"github.com/almightie0214/igor-theora/core/graph"
)

func (e *Engine) startCandidates(ctx context.Context, candidates []graph.TaskRef, slots int) error {
	for _, r := range candidates {
		if slots <= 0 || !e.canStart() {
			break
		}
		if e.deps.Slots != nil && !e.deps.Slots.Take(1) {
			break
		}
		err := e.start(ctx, r)
		if e.active[taskKey{r.GoalID, r.ID}] != nil {
			slots--
		} else if e.deps.Slots != nil {
			e.deps.Slots.Give(1)
		}
		if err != nil {
			return err
		}
	}
	return nil
}
