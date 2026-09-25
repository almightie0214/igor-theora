package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
)

// One call uses the same immutable selection for context, credentials and send.
// Portable transcript and completed Tool receipts survive every principal change.
type codexCallComposer struct {
	recovering      bool
	briefingApplied bool
	briefingSkip    string
	replay          *DispatchEvidence
	agent           *AgentExecutor
	http            *CodexExecutor
	command         LoopCommand
	view            ContextView
	selected        SelectionReceipt
	mappings        []NativeCallMapping
	projection      ContextObservation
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
		if _, err := p.restorePreparedInvocation(ctx, input, head); err != nil {
			return err
		}
		if err := p.restoreBoundBriefing(ctx, input, head); err != nil {
			return err
		}
	}
	if input.ID == p.selected.Binding.Invocation {
		return nil
	}
	briefingAdded, err := p.applyCurrentBriefing(ctx, input)
	if err != nil {
		return err
	}
	if err = p.applyActiveWork(ctx, input); err != nil {
		return err
	}
	projectionChanged, err := p.applyActiveProjection(ctx, input)
	if err != nil {
		if errors.Is(err, ErrContextCapacity) {
			return &toolWaitError{Reasons: []string{string(ContextCapacityExceeded)}, cause: err}
		}
		return err
	}
	historyChanged := p.view.Invocation != nil && !reflect.DeepEqual(p.view.Invocation.Content, input.Content)
	return p.prepareNewCall(ctx, input, briefingAdded || projectionChanged || historyChanged)
}

func (p *codexCallComposer) applyActiveProjection(ctx context.Context, input *InvocationRequest) (bool, error) {
	projected, observation, err := p.agent.store.projectActiveContext(ctx, p.command.Lane, p.command.Run, *input)
	if err != nil {
		return false, err
	}
	p.projection = observation
	changed := !reflect.DeepEqual(input.Content, projected.Content)
	*input = projected
	return changed, nil
}

func (p *codexCallComposer) applyActiveWork(ctx context.Context, input *InvocationRequest) error {
	head, err := p.agent.store.ContextHead(ctx, p.command.Lane, p.command.Run)
	if err != nil {
		return err
	}
	if head.State != "ready" || head.Invocation == nil {
		return ErrConflict
	}
	if err = protectActiveWork(input, head.ActiveWork); err != nil {
		return err
	}
	p.view = head
	return nil
}

func (p *codexCallComposer) restorePreparedInvocation(ctx context.Context, input *InvocationRequest, head ContextView) (bool, error) {
	if head.Invocation == nil || head.Invocation.ID != input.ID {
		return false, nil
	}
	manifest, err := p.agent.store.Manifest(ctx, p.command.Lane, p.command.Run)
	if err != nil {
		return false, err
	}
	briefing := false
	for _, item := range head.Invocation.Content {
		if item.Role != "user" || item.Kind != "text" || item.ID != OwnerBriefingContentID {
			continue
		}
		if _, err := ownerBriefingContext(json.RawMessage(item.Text), manifest); err == nil {
			briefing = true
			break
		}
	}
	*input = cloneInvocationRequest(*head.Invocation)
	if briefing {
		p.briefingSkip = input.ID
	}
	return true, nil
}

func cloneInvocationRequest(input InvocationRequest) InvocationRequest {
	input.Required = slices.Clone(input.Required)
	input.Instructions = slices.Clone(input.Instructions)
	input.Content = slices.Clone(input.Content)
	input.Tools = slices.Clone(input.Tools)
	input.Private = slices.Clone(input.Private)
	return input
}

func (p *codexCallComposer) restoreBoundBriefing(ctx context.Context, input *InvocationRequest, head ContextView) error {
	if p.briefingApplied || head.Invocation == nil {
		return nil
	}
	for _, item := range head.Invocation.Content {
		if item.ID != OwnerBriefingContentID {
			continue
		}
		manifest, err := p.agent.store.Manifest(ctx, p.command.Lane, p.command.Run)
		if err != nil {
			return err
		}
		if _, err = ownerBriefingContext(json.RawMessage(item.Text), manifest); err != nil {
			return err
		}
		message := ContextMessage{Role: item.Role, Content: item.Text}
		replaceOwnerBriefing(input, &message)
		p.briefingSkip = input.ID
		return nil
	}
	return nil
}

func (p *codexCallComposer) prepareNewCall(ctx context.Context, input *InvocationRequest, contentChanged bool) error {
	c := p.command
	selection := SelectionCommand{Lane: c.Lane, Run: c.Run, Invocation: input.ID, Dispatch: input.ID + "-http", Claim: c.Claim}
	if err := p.agent.store.nextSelectionAttempt(ctx, &selection); err != nil {
		return err
	}
	selected, reservation, err := p.agent.store.SelectCall(ctx, selection, p.agent.reservations)
	if err != nil {
		var refusal *codexSelectionRefusal
		if errors.As(err, &refusal) {
			refusal.mappings = slices.Clone(p.mappings)
		}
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
	p.mappings = retainedNativeMappings(next.Content, p.mappings)
	account, err := p.agent.store.Account(ctx, AccountID(selected.Binding.Route.Account))
	if err != nil {
		return err
	}
	next.Private, err = p.agent.store.projectPrivateReplay(ctx, CodexDispatchCommand{Lane: c.Lane, Run: c.Run, Selection: selected.ID, Prepared: account, Request: next, Mappings: p.mappings})
	if err != nil {
		return err
	}
	if contentChanged || next.Scope != input.Scope || next.RouteRevision != input.RouteRevision || !reflect.DeepEqual(next.Tools, input.Tools) {
		view, err := p.bindLatestCallContext(ctx, selected, next)
		if err != nil {
			if _, ok := errors.AsType[*codexContextPark](err); ok {
				p.view, p.selected, *input = view, selected, next
				return p.http.settleContextParkError(ctx, CodexDispatchCommand{Lane: c.Lane, Run: c.Run}, err)
			}
			return err
		}
		p.view = view
	}
	p.selected, *input = selected, next
	return nil
}

func (p *codexCallComposer) applyCurrentBriefing(ctx context.Context, input *InvocationRequest) (bool, error) {
	if p.briefingApplied || input.ID == p.briefingSkip {
		return false, nil
	}
	if len(p.command.Briefing) == 0 {
		changed := slices.ContainsFunc(input.Content, func(item InvocationContent) bool { return item.ID == OwnerBriefingContentID })
		replaceOwnerBriefing(input, nil)
		p.briefingApplied = true
		return changed, nil
	}
	manifest, err := p.agent.store.Manifest(ctx, p.command.Lane, p.command.Run)
	if err != nil {
		return false, err
	}
	message, err := ownerBriefingContext(p.command.Briefing, manifest)
	if err != nil {
		return false, err
	}
	replaceOwnerBriefing(input, &message)
	p.briefingApplied = true
	return true, nil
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
		next, err := p.agent.store.bindCallContext(ctx, p.command, head, selected, request, p.mappings, p.projection)
		if !errors.Is(err, errCallContextHeadChanged) {
			return next, err
		}
	}
}
func (p *codexCallComposer) dispatch(ctx context.Context, input InvocationRequest) (string, error) {
	if p.replay != nil {
		out := *p.replay
		if out.OAuth.NoDispatch {
			return out.Dispatch, errRecoveredNoDispatch
		}
		if retry, err := p.agent.store.retriedModelCall(ctx, p.command.Run, out.Dispatch); err != nil {
			return out.Dispatch, err
		} else if retry {
			return out.Dispatch, errRecoveredSettledFailure
		}
		p.mappings = append(p.mappings, out.OAuth.Mappings...)
		if out.OAuth.Result.Terminal.Effect != "ended" {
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
	if quotaReselectionRequired(out, err) {
		return out.Dispatch, errRecoveredNoDispatch
	}
	if p.recovering && out.OAuth != nil && out.OAuth.NoDispatch && err != nil {
		return out.Dispatch, errRecoveredNoDispatch
	}
	return out.Dispatch, err
}

func quotaReselectionRequired(out DispatchEvidence, err error) bool {
	return out.OAuth != nil && out.OAuth.NoDispatch && slices.Contains(selectionFailureReasons(err), "quota_unavailable")
}

// This internal runtime boundary rebinds only an already protected transcript.
// Public context editing still cannot change principal or execution authority.
func (s *Store) bindCallContext(ctx context.Context, c LoopCommand, old ContextView, selection SelectionReceipt, request InvocationRequest, mappings []NativeCallMapping, projection ContextObservation) (ContextView, error) {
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
	binding, err := s.BindPreparedGrant(ctx, account)
	if err != nil {
		return ContextView{}, err
	}
	next := old
	next.Previous, next.ID = old.ID, ""
	next.Mappings = slices.Clone(mappings)
	next.Invocation, next.CommonDigest, next.EnvelopeDigest = &request, &wire.CommonDigest, wire.WireDigest
	err = s.bindCallContextTransaction(ctx, c, old, selection, request, wire, projection, binding, &next)
	return next, err
}

func (s *Store) bindCallContextTransaction(ctx context.Context, c LoopCommand, old ContextView, selection SelectionReceipt, request InvocationRequest, wire CodexEncodedInvocation, projection ContextObservation, binding GrantBinding, next *ContextView) error {
	var parked string
	err := s.loopTransaction(ctx, func(tx *sql.Tx) error {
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
			if !errors.Is(err, ErrContextCapacity) {
				return err
			}
			command := CodexDispatchCommand{Claim: c.Claim, Lane: c.Lane, Run: c.Run, Selection: selection.ID, Request: request, Mappings: next.Mappings, ContextView: old.ID}
			reservation, authorityErr := codexRefusalAuthority(ctx, tx, command)
			if authorityErr != nil {
				return authorityErr
			}
			if authorityErr = oauthRequestBinding(command, reservation, selection.Binding, binding); authorityErr != nil {
				return authorityErr
			}
			if authorityErr = oauthSelectionAuthority(ctx, tx, selection, binding); authorityErr != nil {
				return authorityErr
			}
			observation = mergeProjectionObservation(observation, projection)
			*next = old
			parked, authorityErr = saveCodexContextPark(ctx, tx, next, command, wire, DispatchEvidence{Reservation: reservation, Context: observation}, binding)
			return authorityErr
		}
		next.Observation = mergeProjectionObservation(observation, projection)
		if err := saveContextView(ctx, tx, next); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE studio_context_heads SET view_id=? WHERE run_id=? AND view_id=?`, next.ID, c.Run, old.ID)
		return err
	})
	if err == nil && parked != "" {
		return &codexContextPark{view: parked}
	}
	return err
}
