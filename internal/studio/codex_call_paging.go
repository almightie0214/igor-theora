package studio

import (
	"context"
	"errors"
	"reflect"
	"slices"
)

func (p *codexCallComposer) prepareNewCall(ctx context.Context, input *InvocationRequest, contentChanged bool) error {
	for {
		paged, err := p.prepareSelectedCall(ctx, input, contentChanged)
		if err != nil || !paged {
			return err
		}
		contentChanged = true
	}
}

func (p *codexCallComposer) prepareSelectedCall(ctx context.Context, input *InvocationRequest, contentChanged bool) (bool, error) {
	c := p.command
	selection := SelectionCommand{Lane: c.Lane, Run: c.Run, Invocation: input.ID, Dispatch: input.ID + "-http", Claim: c.Claim}
	selected, _, err := p.agent.store.selectAvailableCall(ctx, selection)
	if err != nil {
		var refusal *codexSelectionRefusal
		if errors.As(err, &refusal) {
			refusal.mappings = slices.Clone(p.mappings)
		}
		return false, p.agent.store.recordSelectionFailure(ctx, selection, err)
	}
	material := cloneInvocationRequest(*input)
	next, err := p.agent.store.ComposeCodexRequest(ctx, c.Lane, c.Run, selected, CodexRequestInput{Instructions: material.Instructions, Content: material.Content, Retrieval: material.Retrieval, Required: material.Required, Budget: material.Budget})
	if err != nil {
		return false, err
	}
	if next.Scope == input.Scope {
		next.Private = input.Private
	}
	p.mappings = retainedNativeMappings(next.Content, p.mappings)
	account, err := p.agent.store.Account(ctx, AccountID(selected.Binding.Route.Account))
	if err != nil {
		return false, err
	}
	next, err = p.composeRetrievalPack(ctx, selected, account, next)
	if err != nil {
		return false, err
	}
	contentChanged = retrievalContentChanged(contentChanged, next, *input)
	// A new invocation needs its own protected binding even when retry keeps the same transcript.
	changed := contentChanged || p.view.Invocation == nil || !reflect.DeepEqual(*p.view.Invocation, next)
	if changed {
		return p.bindSelectedCall(ctx, input, selected, next)
	}
	p.selected, *input = selected, next
	return false, nil
}

func (p *codexCallComposer) bindSelectedCall(ctx context.Context, input *InvocationRequest, selected SelectionReceipt, next InvocationRequest) (bool, error) {
	view, err := p.bindLatestCallContext(ctx, selected, next)
	if err == nil {
		p.view, p.selected, *input = view, selected, next
		return false, nil
	}
	if _, ok := errors.AsType[*codexContextPark](err); !ok {
		return false, err
	}
	p.view, p.selected, *input = view, selected, next
	parked := p.http.settleContextParkError(ctx, CodexDispatchCommand{Lane: p.command.Lane, Run: p.command.Run}, err)
	if _, ok := errors.AsType[*codexContextPark](parked); !ok {
		return false, parked
	}
	paged, pageErr := p.agent.pageLatestContext(ctx, p.command)
	if errors.Is(pageErr, ErrUnavailable) || pageErr == nil && paged.State != "ready" {
		if pageErr == nil && paged.ID != "" {
			return false, &codexContextPark{view: paged.ID}
		}
		return false, parked
	}
	if pageErr != nil {
		return false, pageErr
	}
	p.view, p.mappings, *input = paged, slices.Clone(paged.Mappings), cloneInvocationRequest(*paged.Invocation)
	return true, nil
}
