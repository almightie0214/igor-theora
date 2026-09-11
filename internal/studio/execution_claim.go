package studio

import "context"

// Trusted Bridge execution authority, separate from immutable Run admission.
// It is fixed for an executor lifetime and is never replaced by a latest-token lookup.
type CallExecutionClaim struct {
	Project    string
	RunID      string
	Epoch      int64
	ClaimToken string
}

func originExecutionClaim(n *NodeRunRequest) CallExecutionClaim {
	return CallExecutionClaim{n.Project, n.RunID, n.Epoch, n.ClaimToken}
}
func bindingExecutionClaim(b CallBinding) CallExecutionClaim {
	return CallExecutionClaim{b.Project, b.RunID, b.Epoch, b.ClaimToken}
}
func (e *AgentExecutor) bindExecutionClaim(ctx context.Context, c *LoopCommand, m RunManifest) error {
	original := originExecutionClaim(m.Admission.Origin.NodeRun)
	if c.Claim == nil {
		if e.reservations.CurrentOrigin != nil {
			return ErrConflict
		}
		c.Claim = &original
	}
	if c.Claim.Project != original.Project || c.Claim.RunID != original.RunID {
		return ErrConflict
	}
	current := original
	if e.reservations.CurrentOrigin != nil {
		binding, err := e.reservations.CurrentOrigin(ctx, *m.Admission.Origin.NodeRun)
		if err != nil {
			return err
		}
		current = bindingExecutionClaim(binding)
	}
	if *c.Claim != current {
		return ErrConflict
	}
	return nil
}
