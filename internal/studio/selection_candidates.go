package studio

import (
	"context"
	"errors"
	"slices"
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
	ids := route.ApprovedPool
	if route.FixedAccount != "" {
		ids = []AccountID{route.FixedAccount}
	}
	if len(ids) > 100 {
		return nil, ErrConflict
	}
	out := make([]selectionCandidate, 0, len(ids))
	seen := map[AccountID]bool{}
	for _, id := range ids {
		if seen[id] {
			return nil, ErrConflict
		}
		seen[id] = true
		candidate, err := s.selectionCandidate(ctx, c, id, route, port)
		if err != nil {
			if errors.Is(err, ErrAccountUnavailable) {
				continue
			}
			return nil, err
		}
		out = append(out, candidate)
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
		return out, ErrAccountUnavailable
	}
	if route.Protocol == CodexProductionRevision {
		a, err = s.PrepareCodexGrant(ctx, a, false)
		if err != nil {
			return out, codexCandidateError(route, err)
		}
	}
	catalog, err := s.selectCodexCatalog(ctx, a, route)
	if err != nil {
		return out, err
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
		return out, ErrAccountUnavailable
	}
	return selectionCandidate{a, r, capacity, catalog}, nil
}

func codexCandidateError(route admittedRoute, err error) error {
	if route.FixedAccount == "" && (errors.Is(err, ErrRefreshUnknown) || errors.Is(err, ErrUnavailable)) {
		return ErrAccountUnavailable
	}
	return err
}
func candidateCapacityAvailable(a AccountSnapshot, capacity SelectionCapacity) bool {
	return capacity.Capacity == uint64(a.Spec.Concurrency) && capacity.Available && capacity.Capacity > 0 && capacity.Used < capacity.Capacity
}

func accountEligible(a AccountSnapshot, route admittedRoute) bool {
	if !a.Spec.Active || a.Spec.Auth != AuthReady || a.CredentialRevision == "" || a.Spec.Concurrency == 0 || a.Spec.Provider != route.Provider {
		return false
	}
	if route.Protocol == CodexProductionRevision {
		return a.PrincipalRef != ""
	}
	if !slices.Contains(a.Spec.Models, route.Model) {
		return false
	}
	for _, capability := range route.RequiredCapabilities {
		if !slices.Contains(a.Spec.Capabilities, capability) {
			return false
		}
	}
	return true
}
func chooseAccount(candidates []selectionCandidate, mode RotationMode, cursor uint64, previous, fixed AccountID) (selectionCandidate, string, error) {
	if len(candidates) == 0 {
		return selectionCandidate{}, "", ErrAccountUnavailable
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].account.ID < candidates[j].account.ID })
	if fixed != "" {
		return candidates[0], "fixed", nil
	}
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
