package studio

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"sort"
)

var ErrAccountUnavailable = errors.New("approved account unavailable: capacity_wait")

type selectionCandidate struct {
	account  AccountSnapshot
	route    SelectionRoute
	capacity SelectionCapacity
	catalog  *CatalogRoute
}

func (s *Store) selectionCandidates(ctx context.Context, c SelectionCommand, route admittedRoute, port ReservationPort) ([]selectionCandidate, error) {
	excluded, unavailable, blockers, err := s.failedSelectionAccounts(ctx, c)
	if err != nil {
		return nil, err
	}
	var ids []AccountID
	err = s.transaction(ctx, func(tx *sql.Tx) error { var e error; ids, e = globalAccountIDs(ctx, tx); return e })
	if err != nil {
		return nil, err
	}
	// Refresh before filtering any account: an exhaustion event can make an
	// earlier account eligible again, even ahead of its scheduled reset.
	if err := s.prepareCandidateQuotas(ctx, c, route, ids); err != nil {
		return nil, err
	}
	out := make([]selectionCandidate, 0, len(ids))
	seen := map[AccountID]bool{}
	for _, id := range ids {
		if seen[id] {
			return nil, ErrConflict
		}
		seen[id] = true
		if excluded[id] {
			continue
		}
		candidate, err := s.selectionCandidate(ctx, c, id, route, port)
		if err != nil {
			if errors.Is(err, ErrAccountUnavailable) {
				unavailable = append(unavailable, selectionFailureReasons(err)...)
				blockers = append(blockers, selectionFailureBlockers(err)...)
				continue
			}
			return nil, err
		}
		out = append(out, candidate)
	}
	if len(out) == 0 && len(unavailable) > 0 {
		return nil, &accountSelectionFailure{Reasons: uniqueSelectionReasons(unavailable), Blockers: uniqueSelectionBlockers(blockers), cause: ErrAccountUnavailable}
	}
	if len(out) == 0 {
		return nil, selectionFailure(ErrAccountUnavailable, "account_authentication_required")
	}
	return out, nil
}

// Candidate acquisition/preparation is separate from pool enumeration and the
// pure rotation decision. Grant refresh precedes catalog checks and Flow reserve.
func (s *Store) selectionCandidate(ctx context.Context, c SelectionCommand, id AccountID, route admittedRoute, port ReservationPort) (out selectionCandidate, err error) {
	a, err := s.Account(ctx, id)
	if err != nil {
		return out, err
	}
	if !accountEligible(a, route) {
		return out, unavailableAccount(a)
	}
	prepared, err := s.PrepareCodexGrant(ctx, a, false)
	if err != nil {
		return out, accountSelectionError(a, codexCandidateError(err))
	}
	a = prepared
	reason, err := s.quotaStatus(ctx, c.Run, a.Spec.QuotaGroup, time.Now())
	if err != nil {
		return out, err
	}
	if reason != "" {
		return out, accountSelectionError(a, selectionFailure(ErrAccountUnavailable, reason))
	}
	catalog, err := s.selectCodexCatalog(ctx, a, route)
	if errors.Is(err, ErrUnavailable) {
		return out, accountSelectionError(a, selectionFailure(ErrAccountUnavailable, "model_capability_options_unavailable"))
	}
	if err != nil {
		return out, accountSelectionError(a, codexCandidateError(err))
	}
	r := SelectionRoute{Provider: a.Spec.Provider, Group: a.Spec.QuotaGroup, Account: string(id), Model: route.Model}
	if err = s.checkFailureAdmission(ctx, c, r, a.CredentialRevision, port.AuthorizeFailure); err != nil {
		return out, err
	}
	capacity, err := port.Availability(ctx, r)
	if err != nil {
		return out, err
	}
	if capacity.Capacity > uint64(^uint32(0)) || capacity.Used > uint64(^uint32(0)) {
		return out, ErrConflict
	}
	// Flow owns atomic capacity; mismatched registry metadata excludes a member.
	if !candidateCapacityAvailable(a, capacity) {
		reasons := []string{"capacity_wait"}
		if capacity.Quarantined > 0 {
			reasons = append(reasons, "settlement_confirmation_required")
		}
		return out, accountSelectionError(a, selectionFailure(ErrAccountUnavailable, reasons...))
	}
	return selectionCandidate{a, r, capacity, catalog}, nil
}

func (s *Store) prepareCandidateQuotas(ctx context.Context, c SelectionCommand, route admittedRoute, ids []AccountID) error {
	for _, id := range ids {
		a, err := s.Account(ctx, id)
		if err != nil {
			return err
		}
		if !accountEligible(a, route) {
			continue
		}
		if err := s.quotaAvailable(ctx, c, a, time.Now()); err != nil && !errors.Is(err, ErrAccountUnavailable) {
			return err
		}
	}
	return nil
}

func codexCandidateError(err error) error {
	if errors.Is(err, ErrAccountUnavailable) {
		return err
	}
	reason := "account_credentials_unavailable"
	if errors.Is(err, ErrRefreshUnknown) {
		reason = "credential_refresh_unknown"
	}
	if errors.Is(err, ErrRefreshUnknown) || errors.Is(err, ErrUnavailable) {
		return selectionFailure(ErrAccountUnavailable, reason)
	}
	return selectionFailure(err, reason)
}
func candidateCapacityAvailable(a AccountSnapshot, capacity SelectionCapacity) bool {
	return capacity.Capacity == uint64(a.Spec.Concurrency) && capacity.Available && capacity.Capacity > 0 && capacity.Used < capacity.Capacity
}

func accountEligible(a AccountSnapshot, route admittedRoute) bool {
	if !a.Spec.Active || a.Spec.Auth != AuthReady || a.CredentialRevision == "" || a.Spec.Concurrency == 0 || a.Spec.Provider != route.Provider {
		return false
	}
	return route.Protocol == CodexProtocol && a.PrincipalRef != ""
}

func chooseAccount(candidates []selectionCandidate, mode RotationMode, cursor uint64, previous AccountID) (selectionCandidate, string, error) {
	if len(candidates) == 0 {
		return selectionCandidate{}, "", ErrAccountUnavailable
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].account.ID < candidates[j].account.ID })
	switch mode {
	case RotationContinuity:
		for _, c := range candidates {
			if c.account.ID == previous {
				return c, "continuity", nil
			}
		}
	case RotationSequential:
		return candidates[cursor%uint64(len(candidates))], "sequential", nil
	case RotationHeadroom:
		sort.SliceStable(candidates, func(i, j int) bool {
			a, b := candidates[i], candidates[j]
			// Flow capacities are uint32; cross products fit uint64 without rounding.
			left, right := a.capacity.Used*b.capacity.Capacity, b.capacity.Used*a.capacity.Capacity
			if left != right {
				return left < right
			}
			return a.account.Spec.Priority > b.account.Spec.Priority
		})
		return candidates[0], "headroom", nil
	default:
		return selectionCandidate{}, "", ErrConflict
	}
	sort.SliceStable(candidates, func(i, j int) bool { return candidates[i].account.Spec.Priority > candidates[j].account.Spec.Priority })
	return candidates[0], "continuity_fallback", nil
}
