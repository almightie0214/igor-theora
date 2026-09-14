package studio

import "context"

// An unresolved earlier operation blocks every later turn, not just reuse of its
// call identity. Existing calls may only be replayed by their original invocation.
func (s *Store) invocationEffectFence(ctx context.Context, lane LaneRef, run AgentRunID, result InvocationResult) error {
	for cursor := ""; ; {
		effects, err := s.ToolEffects(ctx, lane, run, cursor, 100)
		if err != nil {
			return err
		}
		for _, effect := range effects {
			if effect.Status == ToolEffectUnknown {
				return ErrConflict
			}
			for _, item := range result.Content {
				if item.Call != nil && item.Call.ID == effect.Call && item.Call.Invocation != effect.Invocation {
					return ErrConflict
				}
			}
		}
		if len(effects) < 100 {
			return nil
		}
		cursor = effects[len(effects)-1].Dispatch
	}
}
