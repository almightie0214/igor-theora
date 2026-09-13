package studio

import (
	"context"
	"database/sql"
	"errors"
	"slices"
)

// DelegatedRepairPolicy is the Flow policy wire captured in the operator's Task
// grant. Its references identify existing policy; this object cannot mint an
// execution scope, modify a Graph, or extend a cumulative resource allowance.
type DelegatedRepairPolicy struct {
	PrerequisiteRecovery                                                 bool `json:",omitempty"`
	PolicyReference, ScopeReference, AuthorityReference, BudgetReference string
	MaxRepairs                                                           uint32
	Allowed                                                              []string
}

func cloneDelegatedRepair(p *DelegatedRepairPolicy) *DelegatedRepairPolicy {
	if p == nil {
		return nil
	}
	out := *p
	out.Allowed = slices.Clone(p.Allowed)
	return &out
}

func validateDelegatedRepair(p *DelegatedRepairPolicy) error {
	if p == nil {
		return nil
	}
	for _, key := range []string{p.PolicyReference, p.ScopeReference, p.AuthorityReference, p.BudgetReference} {
		if !validKey(key) {
			return ErrConflict
		}
	}
	if p.MaxRepairs == 0 || len(p.Allowed) == 0 {
		return ErrConflict
	}
	seen := map[string]bool{}
	for _, action := range p.Allowed {
		if !slices.Contains([]string{"reprepare", "original_implementer_resume", "isolated_fixer"}, action) || seen[action] {
			return ErrConflict
		}
		seen[action] = true
	}
	return nil
}

// ValidateTaskDelegation is a trusted read-only composition proof. It consumes
// an existing operator grant and accepts no Operator flag or model approval.
// A caller must separately authenticate current Flow scope and Crew authority.
func (s *Store) ValidateTaskDelegation(ctx context.Context, project, policy string, scope ProcessDelegationScope) (out ProcessDelegation, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var e error
		out, e = delegationHead(ctx, tx, project, scope.Goal, scope.Task)
		if errors.Is(e, sql.ErrNoRows) {
			return ErrDelegationUnavailable
		}
		if e != nil {
			return e
		}
		if e = activeDelegation(ctx, tx, out, policy); e != nil {
			return errors.Join(ErrDelegationUnavailable, e)
		}
		if out.Payload.Project != project || out.Payload.ScopeDigest != ProcessDelegationScopeDigest(scope) {
			return ErrDelegationUnavailable
		}
		return nil
	})
	return
}
