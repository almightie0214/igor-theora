package studio

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"
)

type RolePolicyReference struct{ ID, Revision string }

// RoleRouteCheck is a read-only configuration check, not admission or capacity
// evidence. Bridge supplies the Project-approved subset and Crew requirements.
type RoleRouteCheck struct {
	Policy                                  RolePolicyReference
	Provider, Model, Protocol, Effort, Tier string
	Required                                []Capability
	Accounts                                map[AccountID]string
}

type RoleRouteIssue struct {
	Account AccountID
	Code    string
}
type RoleCatalogEvidence struct {
	Account         AccountID
	AccountRevision uint64
	CatalogRevision string
	Models          []CatalogModel
}
type RoleRouteValidation struct {
	Valid    bool
	Issues   []RoleRouteIssue
	Catalogs []RoleCatalogEvidence
}

// ValidateRoleRoute reads stored observations only. It never refreshes credentials,
// observes the network, reserves capacity, or changes existing Run material.
func (s *Store) ValidateRoleRoute(ctx context.Context, c RoleRouteCheck) (out RoleRouteValidation, err error) {
	out.Issues = []RoleRouteIssue{}
	out.Catalogs = []RoleCatalogEvidence{}
	if c.Provider != "openai" || c.Protocol != CodexProtocol || !codexImplemented(c.Required) {
		out.Issues = append(out.Issues, RoleRouteIssue{Code: "unsupported_provider_protocol_capability"})
		return out, nil
	}
	if len(c.Accounts) == 0 || len(c.Accounts) > 100 {
		return out, ErrConflict
	}
	ids := make([]AccountID, 0, len(c.Accounts))
	for id := range c.Accounts {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		code, err := checkRolePolicy(ctx, tx, c.Provider, c.Policy)
		if err != nil {
			return err
		}
		if code != "" {
			out.Issues = append(out.Issues, RoleRouteIssue{Code: code})
			return nil
		}
		for _, id := range ids {
			evidence, code, e := checkRoleAccount(ctx, tx, id, c)
			if e != nil {
				return e
			}
			if code != "" {
				out.Issues = append(out.Issues, RoleRouteIssue{id, code})
			}
			if evidence.CatalogRevision != "" {
				out.Catalogs = append(out.Catalogs, evidence)
			}
		}
		return nil
	})
	out.Valid = err == nil && len(out.Issues) == 0
	return
}

// Mirror selectionMaterial's policy shape and prepareSelection's exact lookup;
// revision zero must never silently select the latest policy here.
func checkRolePolicy(ctx context.Context, tx *sql.Tx, provider string, policy RolePolicyReference) (string, error) {
	revision, err := strconv.ParseUint(policy.Revision, 10, 64)
	if err != nil || revision == 0 || policy.ID != provider {
		return "invalid_route_policy", nil
	}
	if _, err = rotationAt(ctx, tx, provider, revision); errors.Is(err, sql.ErrNoRows) {
		return "route_policy_not_found", nil
	}
	return "", err
}

func checkRoleAccount(ctx context.Context, tx *sql.Tx, id AccountID, c RoleRouteCheck) (out RoleCatalogEvidence, code string, err error) {
	a, err := accountAt(ctx, tx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return out, "account_not_found", nil
	}
	if err != nil {
		return out, "", err
	}
	if !a.Spec.Active {
		return out, "account_inactive", nil
	}
	if !accountEligible(a, admittedRoute{Provider: c.Provider, Protocol: c.Protocol}) {
		return out, "account_access_denied", nil
	}
	return checkRoleCatalog(ctx, tx, a, c)
}

// Catalog freshness and grant binding are distinct from account eligibility.
func checkRoleCatalog(ctx context.Context, tx *sql.Tx, a AccountSnapshot, c RoleRouteCheck) (out RoleCatalogEvidence, code string, err error) {
	id := a.ID
	o, err := loadCodexCatalog(ctx, tx, c.Accounts[id])
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, ErrUnavailable) || errors.Is(err, ErrConflict) {
		return out, "catalog_unavailable", nil
	}
	if err != nil {
		return out, "", err
	}
	if o.Binding == nil || o.Binding.Grant.Account != id {
		return out, "catalog_account_mismatch", nil
	}
	if err = validateObservationBinding(ctx, tx, o.Binding); err != nil {
		if errors.Is(err, ErrUnavailable) || errors.Is(err, ErrConflict) || errors.Is(err, ErrRefreshUnknown) || errors.Is(err, sql.ErrNoRows) {
			return out, "catalog_binding_stale", nil
		}
		return out, "", err
	}
	out = RoleCatalogEvidence{id, a.Revision, o.Revision, o.Models}
	request := InvocationRequest{Scope: InvocationScope{c.Provider, a.PrincipalRef, c.Model, c.Protocol}, Effort: c.Effort, Tier: c.Tier, Required: c.Required}
	if _, err = matchCodexCatalog(o, request); err != nil {
		return out, "unsupported_model_capability_options_or_stale_catalog", nil
	}
	return out, "", nil
}
