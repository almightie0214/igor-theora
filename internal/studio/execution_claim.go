package studio

import (
	"context"
	"database/sql"
)

// Trusted Bridge execution authority, separate from immutable Run admission.
// It is fixed for an executor lifetime and is never replaced by a latest-token lookup.
type CallExecutionClaim struct {
	Project string
	RunID   string
}

func originExecutionClaim(n *WorkExecutionRequest) CallExecutionClaim {
	return CallExecutionClaim{n.Project, n.RunID}
}
func bindingExecutionClaim(b CallBinding) CallExecutionClaim {
	return CallExecutionClaim{b.Project, b.RunID}
}
func (e *AgentExecutor) bindExecutionClaim(ctx context.Context, c *LoopCommand, m RunManifest) error {
	if m.Admission.Origin.WorkExecution == nil || m.Admission.Origin.WorkExecution.recordedAuthority || string(m.ID) != m.Admission.Origin.WorkExecution.RunID {
		return ErrConflict
	}
	original := originExecutionClaim(m.Admission.Origin.WorkExecution)
	if c.Claim == nil {
		c.Claim = &original
	}
	if c.Claim.Project != original.Project || c.Claim.RunID != original.RunID {
		return ErrConflict
	}
	// Capture the value once; a caller changing its own request after admission
	// cannot turn the original executor into another execution.
	captured := *c.Claim
	c.Claim = &captured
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
	guard    func(context.Context, CallExecutionClaim, func() error) error
}

func (e *AgentExecutor) loopContext(ctx context.Context, c LoopCommand) context.Context {
	if c.Claim == nil {
		return ctx
	}
	return context.WithValue(ctx, loopExecutionKey{}, loopExecutionContext{c.Claim, c.cursor, func(ctx context.Context) error { return e.validateLoopExecution(ctx, c) }, e.guard})
}

// Stop withdraws Flow admission before the original executor returns. Its wait
// is a late observation, not new execution. Only cancellation receipts omit the
// admission guard; captured Studio owner/cursor and manifest checks still apply.
func loopWaitContext(ctx context.Context) context.Context {
	persist := context.WithoutCancel(ctx)
	if ctx.Err() != nil {
		if fence, ok := ctx.Value(loopExecutionKey{}).(loopExecutionContext); ok {
			fence.guard = nil
			persist = context.WithValue(persist, loopExecutionKey{}, fence)
		}
	}
	return persist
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

func selectedExecutionClaim(binding CallBinding, captured *CallExecutionClaim) CallExecutionClaim {
	if captured != nil {
		return *captured
	}
	return bindingExecutionClaim(binding)
}

// Flow admission exclusion is acquired before Studio serialization. Only short
// execution-state/intent transactions use it; late source receipts do not.
func (s *Store) loopTransaction(ctx context.Context, apply func(*sql.Tx) error) error {
	fence, ok := ctx.Value(loopExecutionKey{}).(loopExecutionContext)
	if !ok {
		return s.transaction(ctx, apply)
	}
	if fence.guard == nil {
		if err := fence.validate(ctx); err != nil {
			return err
		}
		return s.transaction(ctx, apply)
	}
	return fence.guard(ctx, *fence.claim, func() error { return s.transaction(ctx, apply) })
}

func (s *Store) loopTransactionAfterCommit(ctx context.Context, apply func(*sql.Tx) error, afterCommit func()) error {
	fence, ok := ctx.Value(loopExecutionKey{}).(loopExecutionContext)
	if !ok {
		return s.transactionAfterCommit(ctx, apply, afterCommit)
	}
	if fence.guard == nil {
		if err := fence.validate(ctx); err != nil {
			return err
		}
		return s.transactionAfterCommit(ctx, apply, afterCommit)
	}
	return fence.guard(ctx, *fence.claim, func() error { return s.transactionAfterCommit(ctx, apply, afterCommit) })
}
