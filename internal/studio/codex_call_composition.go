package studio

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
)

// One call uses the same immutable selection for context, credentials and send.
// Portable transcript and completed Tool receipts survive every principal change.
type codexCallComposer struct {
	recovering bool
	replay     *DispatchEvidence
	agent      *AgentExecutor
	http       *CodexExecutor
	command    LoopCommand
	view       ContextView
	selected   SelectionReceipt
	mappings   []NativeCallMapping
}

func (p *codexCallComposer) prepare(ctx context.Context, input *InvocationRequest) error {
	p.replay = nil
	if p.recovering {
		replay, found, err := p.replayRequest(ctx, input)
		if err != nil {
			return err
		}
		if found {
			p.replay = &replay
			return nil
		}
		head, err := p.agent.store.ContextHead(ctx, p.command.Lane, p.command.Run)
		if err != nil {
			return err
		}
		p.view = head
	}
	if input.ID == p.selected.Binding.Invocation {
		return nil
	}
	c := p.command
	selection := SelectionCommand{Lane: c.Lane, Run: c.Run, Invocation: input.ID, Dispatch: input.ID + "-http", Claim: c.Claim}
	if err := p.agent.store.nextSelectionAttempt(ctx, &selection); err != nil {
		return err
	}
	selected, reservation, err := p.agent.store.SelectCall(ctx, selection, p.agent.reservations)
	if err != nil {
		return p.agent.store.recordSelectionFailure(ctx, selection, err)
	}
	if reservation.ReservationID == "" {
		return p.agent.store.recordSelectionFailure(ctx, selection, selectionFailure(ErrAccountUnavailable, "capacity_wait"))
	}
	next, err := p.agent.store.ComposeCodexRequest(ctx, c.Lane, c.Run, selected, CodexRequestInput{Instructions: input.Instructions, Content: input.Content, Required: input.Required, Budget: input.Budget})
	if err != nil {
		return err
	}
	if next.Scope == input.Scope {
		next.Private = input.Private
	}
	if next.Scope != input.Scope || next.RouteRevision != input.RouteRevision || !reflect.DeepEqual(next.Tools, input.Tools) {
		view, err := p.bindLatestCallContext(ctx, selected, next)
		if err != nil {
			return err
		}
		p.view = view
	}
	p.selected, *input = selected, next
	return nil
}

var errCallContextHeadChanged = errors.New("call context head changed during preparation")

// History replay starts at the first view; a new call extends the current head.
// Only a head race retries. Losing the fixed claim/cursor ends this executor.
func (p *codexCallComposer) bindLatestCallContext(ctx context.Context, selected SelectionReceipt, request InvocationRequest) (ContextView, error) {
	for {
		if err := ctx.Err(); err != nil {
			return ContextView{}, err
		}
		if err := p.agent.validateLoopExecution(ctx, p.command); err != nil {
			return ContextView{}, err
		}
		head, err := p.agent.store.ContextHead(ctx, p.command.Lane, p.command.Run)
		if err != nil {
			return ContextView{}, err
		}
		next, err := p.agent.store.bindCallContext(ctx, p.command, head, selected, request, p.mappings)
		if !errors.Is(err, errCallContextHeadChanged) {
			return next, err
		}
	}
}
func (p *codexCallComposer) dispatch(ctx context.Context, input InvocationRequest) (string, error) {
	if p.replay != nil {
		out := *p.replay
		p.mappings = append(p.mappings, out.OAuth.Mappings...)
		if out.OAuth.NoDispatch {
			return out.Dispatch, errRecoveredNoDispatch
		}
		if out.OAuth.Result.Terminal.Effect != "ended" {
			if retry, err := p.agent.store.retriedModelCall(ctx, p.command.Run, out.Dispatch); err != nil {
				return out.Dispatch, err
			} else if retry {
				return out.Dispatch, errRecoveredSettledFailure
			}
			_, err := p.agent.store.confirmedCall(ctx, p.command.Run, out.Dispatch)
			if errors.Is(err, sql.ErrNoRows) {
				return out.Dispatch, ErrRunWaiting
			}
			if err != nil {
				return out.Dispatch, err
			}
			return out.Dispatch, errRecoveredSettledFailure
		}
		return out.Dispatch, nil
	}
	c := p.command
	account, err := p.agent.store.Account(ctx, AccountID(p.selected.Binding.Route.Account))
	if err != nil {
		return "", err
	}
	out, err := p.http.Dispatch(ctx, CodexDispatchCommand{Lane: c.Lane, Run: c.Run, Claim: c.Claim, Selection: p.selected.ID, Prepared: account, Request: input, Mappings: p.mappings, ContextView: p.view.ID})
	if out.OAuth != nil {
		p.mappings = append(p.mappings, out.OAuth.Mappings...)
	}
	if p.recovering && out.OAuth != nil && out.OAuth.NoDispatch && err != nil {
		return out.Dispatch, errRecoveredNoDispatch
	}
	return out.Dispatch, err
}

// This internal runtime boundary rebinds only an already protected transcript.
// Public context editing still cannot change principal or execution authority.
func (s *Store) bindCallContext(ctx context.Context, c LoopCommand, old ContextView, selection SelectionReceipt, request InvocationRequest, mappings []NativeCallMapping) (ContextView, error) {
	if old.Invocation == nil || !reflect.DeepEqual(old.Invocation.Instructions, request.Instructions) {
		return ContextView{}, ErrConflict
	}
	if err := validateSelectedCodexRequest(selection, request); err != nil {
		return ContextView{}, err
	}
	if len(request.Private) != 0 && request.Scope != old.Invocation.Scope {
		return ContextView{}, ErrConflict
	}
	account, err := s.Account(ctx, AccountID(selection.Binding.Route.Account))
	if err != nil {
		return ContextView{}, err
	}
	private, err := s.resolvePrivateReplay(ctx, CodexDispatchCommand{Lane: c.Lane, Run: c.Run, Selection: selection.ID, Prepared: account, Request: request, Mappings: mappings})
	if err != nil {
		return ContextView{}, err
	}
	defer clearPrivateReplay(private)
	wire, err := EncodeCodexInvocation(request, mappings, private)
	if err != nil {
		return ContextView{}, err
	}
	next := old
	next.Previous, next.ID = old.ID, ""
	next.Invocation, next.CommonDigest, next.EnvelopeDigest = &request, &wire.CommonDigest, wire.WireDigest
	err = s.bindCallContextTransaction(ctx, c, old, selection, request, wire, &next)
	return next, err
}

func (s *Store) bindCallContextTransaction(ctx context.Context, c LoopCommand, old ContextView, selection SelectionReceipt, request InvocationRequest, wire CodexEncodedInvocation, next *ContextView) error {
	return s.loopTransaction(ctx, func(tx *sql.Tx) error {
		if err := checkContextLoopFence(ctx, tx, c.Run); err != nil {
			return err
		}
		var raw []byte
		if err := tx.QueryRowContext(ctx, `SELECT receipt FROM studio_selections WHERE id=? AND run_id=?`, selection.ID, c.Run).Scan(&raw); err != nil {
			return err
		}
		var head string
		if err := tx.QueryRowContext(ctx, `SELECT view_id FROM studio_context_heads WHERE run_id=?`, c.Run).Scan(&head); err != nil {
			return err
		}
		if head != old.ID {
			return errCallContextHeadChanged
		}
		if old.Invocation.ID == request.ID {
			if !reflect.DeepEqual(*old.Invocation, request) || old.EnvelopeDigest != wire.WireDigest {
				return ErrConflict
			}
			*next = old
			return nil
		}
		observation, err := admitCodexCapacity(ctx, tx, request, wire)
		if err != nil {
			return err
		}
		next.Observation = observation
		if err := saveContextView(ctx, tx, next); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE studio_context_heads SET view_id=? WHERE run_id=? AND view_id=?`, next.ID, c.Run, old.ID)
		return err
	})
}
