package studio

import (
	"context"
	"database/sql"
)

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

func (e *AgentExecutor) validateLoopExecution(ctx context.Context, c LoopCommand) error {
	if c.Claim == nil {
		return nil
	}
	m, err := e.store.Manifest(ctx, c.Lane, c.Run)
	if err != nil {
		return err
	}
	return e.bindExecutionClaim(ctx, &c, m)
}

type loopExecutionKey struct{}
type loopExecutionContext struct {
	claim    *CallExecutionClaim
	cursor   *int64
	validate func(context.Context) error
}

func (e *AgentExecutor) loopContext(ctx context.Context, c LoopCommand) context.Context {
	if c.Claim == nil {
		return ctx
	}
	return context.WithValue(ctx, loopExecutionKey{}, loopExecutionContext{c.Claim, c.cursor, func(ctx context.Context) error { return e.validateLoopExecution(ctx, c) }})
}
func validateLoopEffect(ctx context.Context) error {
	if fence, ok := ctx.Value(loopExecutionKey{}).(loopExecutionContext); ok {
		return fence.validate(ctx)
	}
	return nil
}
func checkContextLoopFence(ctx context.Context, tx *sql.Tx, run AgentRunID) error {
	if fence, ok := ctx.Value(loopExecutionKey{}).(loopExecutionContext); ok {
		return checkLoopFence(ctx, tx, run, fence.claim, fence.cursor)
	}
	return nil
}
