package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"
)

func validateCodexRoute(r admittedRoute) error {
	if !validCodexPrivatePolicy(r.Protocol, r.ContextPolicy, r.PrivateContinuationPolicy, r.LocalReserveTokens) {
		return ErrUnavailable
	}
	if r.Provider != "openai" || r.Protocol != CodexProductionRevision || !validKey(r.Model) || !validKey(r.Effort) || !validCodexContextPolicy(r.ContextPolicy, r.LocalReserveTokens) || !validCodexToolNamePolicy(r.ToolNamePolicy) || !codexImplemented(r.RequiredCapabilities) {
		return ErrUnavailable
	}
	ids := r.ApprovedPool
	if r.FixedAccount != "" {
		ids = []AccountID{r.FixedAccount}
	}
	if len(ids) != len(r.CatalogRevisions) {
		return ErrConflict
	}
	for _, id := range ids {
		if !validKey(r.CatalogRevisions[id]) {
			return ErrConflict
		}
	}
	return nil
}

func (s *Store) selectCodexCatalog(ctx context.Context, a AccountSnapshot, route admittedRoute) (*CatalogRoute, error) {
	if route.Protocol == "" {
		return nil, nil
	}
	if _, err := s.BindPreparedGrant(ctx, a); err != nil {
		if errors.Is(err, ErrRefreshUnknown) && route.FixedAccount == "" {
			return nil, ErrAccountUnavailable
		}
		return nil, err
	}
	var selected CatalogRoute
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		o, err := loadCodexCatalog(ctx, tx, route.CatalogRevisions[a.ID])
		if err != nil {
			return err
		}
		if o.Binding == nil || o.Binding.Grant.Account != a.ID {
			return ErrConflict
		}
		if err := validateObservationBinding(ctx, tx, o.Binding); err != nil {
			return err
		}
		r := InvocationRequest{Scope: InvocationScope{route.Provider, a.PrincipalRef, route.Model, route.Protocol}, Effort: route.Effort, Tier: route.Tier, Required: route.RequiredCapabilities}
		_, err = matchCodexCatalog(o, r)
		if err != nil {
			return err
		}
		selected = CatalogRoute{o.Revision, o.Profile, o.Scope, route.Model, "", route.Effort, route.Tier}
		return nil
	})
	return &selected, err
}

func loadCodexCatalog(ctx context.Context, tx *sql.Tx, revision string) (o CatalogObservation, err error) {
	var raw []byte
	if err = tx.QueryRowContext(ctx, `SELECT evidence FROM studio_observations WHERE kind='catalog' AND revision=?`, revision).Scan(&raw); err != nil {
		return
	}
	if err = json.Unmarshal(raw, &o); err != nil {
		return
	}
	err = validateCatalog(o)
	return
}

func matchCodexCatalog(o CatalogObservation, r InvocationRequest) (CatalogModel, error) {
	if o.Profile != r.Scope.Protocol || o.Scope.Principal != r.Scope.Principal || !freshObservation(o.ObservedAt, time.Now()) {
		return CatalogModel{}, ErrUnavailable
	}
	for _, m := range o.Models {
		if m.ID != r.Scope.Model {
			continue
		}
		if !slices.Contains(m.Capabilities, Text) {
			return CatalogModel{}, ErrUnavailable
		}
		if !slices.Contains(m.Efforts, r.Effort) || !slices.Contains(m.Tiers, r.Tier) || !codexImplemented(r.Required) {
			return CatalogModel{}, ErrUnavailable
		}
		for _, required := range r.Required {
			if !slices.Contains(m.Capabilities, required) {
				return CatalogModel{}, ErrUnavailable
			}
		}
		if len(r.Tools) > 0 && !slices.Contains(m.Capabilities, NativeTools) {
			return CatalogModel{}, ErrUnavailable
		}
		return m, nil
	}
	return CatalogModel{}, ErrUnavailable
}

// Validate against immutable Crew material before reserving and again before
// intent. A caller cannot downgrade effort, omit a required feature, or change
// policy merely because the model exists in the current catalog.
func (s *Store) authorizeCodexRoute(ctx context.Context, lane LaneRef, run AgentRunID, r InvocationRequest) error {
	m, route, _, err := s.selectionMaterial(ctx, SelectionCommand{Lane: lane, Run: run})
	if err != nil {
		return err
	}
	if route.Protocol != CodexProductionRevision || r.Scope.Protocol != route.Protocol || r.Scope.Provider != route.Provider || r.Scope.Model != route.Model || !sameCodexRouteOptions(r, route) {
		return ErrConflict
	}
	if err := codexPrivateWallAdmission(r, m.Admission.Budget); err != nil {
		return err
	}
	for _, required := range route.RequiredCapabilities {
		if !slices.Contains(r.Required, required) {
			return ErrConflict
		}
	}
	return nil
}

func sameCodexRouteOptions(r InvocationRequest, route admittedRoute) bool {
	return r.Effort == route.Effort && r.Tier == route.Tier && r.ContextPolicy == route.ContextPolicy && r.LocalReserveTokens == route.LocalReserveTokens && r.ToolNamePolicy == route.ToolNamePolicy && r.PrivateContinuationPolicy == route.PrivateContinuationPolicy
}

func validateSelectedCodexRequest(selection SelectionReceipt, r InvocationRequest) error {
	c := selection.Catalog
	if c == nil || c.CatalogRevision != r.RouteRevision || c.Profile != r.Scope.Protocol || c.Model != r.Scope.Model || c.Effort != r.Effort || c.Tier != r.Tier || c.Scope.Principal != r.Scope.Principal {
		return ErrConflict
	}
	return nil
}

// ComposeCodexRequest resolves immutable route and Tool authority into the common
// request before context projection/ExecuteNative. It never runs an invocation.
type CodexRequestInput struct {
	Instructions []string
	Content      []InvocationContent
	Required     []Capability
	Budget       InvocationBudget
}

func (s *Store) ComposeCodexRequest(ctx context.Context, lane LaneRef, run AgentRunID, selected SelectionReceipt, materialInput CodexRequestInput) (InvocationRequest, error) {
	input := InvocationRequest{Instructions: materialInput.Instructions, Content: materialInput.Content, Budget: materialInput.Budget}
	m, route, _, err := s.selectionMaterial(ctx, SelectionCommand{Lane: lane, Run: run})
	if err != nil {
		return input, err
	}
	if route.Protocol != CodexProductionRevision || selected.Catalog == nil || selected.Binding.AgentRun != string(run) {
		return input, ErrConflict
	}
	c := selected.Catalog
	if selected.Binding.Invocation != fmt.Sprintf("%s-inv-1", run) {
		return input, ErrConflict
	}
	if route.CatalogRevisions[AccountID(selected.Binding.Route.Account)] != c.CatalogRevision {
		return input, ErrConflict
	}
	input.Version, input.ID = InvocationVersion, selected.Binding.Invocation
	input.Scope = InvocationScope{route.Provider, c.Scope.Principal, route.Model, route.Protocol}
	input.RouteRevision, input.CapabilityRevision = c.CatalogRevision, route.Protocol
	input.Effort, input.Tier, input.ContextPolicy = route.Effort, route.Tier, route.ContextPolicy
	input.LocalReserveTokens = route.LocalReserveTokens
	input.ToolNamePolicy = route.ToolNamePolicy
	input.PrivateContinuationPolicy = route.PrivateContinuationPolicy
	input.Required = mergeCodexRequirements(route.RequiredCapabilities, materialInput.Required)
	if !codexImplemented(input.Required) {
		return input, ErrUnavailable
	}
	var material struct{ Profile struct{ Output string } }
	if err = json.Unmarshal(m.Admission.Crew, &material); err != nil {
		return input, err
	}
	input.OutputContract = material.Profile.Output
	input.Tools, err = s.NativeTools(ctx, lane, run)
	if err != nil {
		return input, err
	}
	if len(input.Tools) > 0 && !slices.Contains(input.Required, NativeTools) {
		input.Required = append(input.Required, NativeTools)
	}
	if err = validateSelectedCodexRequest(selected, input); err != nil {
		return input, err
	}
	return input, validateInvocationRequest(input)
}
