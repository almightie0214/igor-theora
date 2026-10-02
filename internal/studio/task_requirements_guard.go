package studio

import (
	"context"
	"database/sql"
	"slices"
)

// WithTaskRequirementsBoundary authenticates complete Task provenance, groups
// by Studio's actual accounting seals, and fences those facts across Flow commit.
// Account IDs stay private. The callback must not reenter Studio or run effects.
func (s *Store) WithTaskRequirementsBoundary(ctx context.Context, sources []WorkRecoveryBinding, commit func([]WorkRecoveryBinding) error) error {
	if commit == nil {
		return ErrConflict
	}
	s.writer.Lock()
	defer s.writer.Unlock()
	var groups []WorkRecoveryBinding
	if err := s.transactionLocked(ctx, func(tx *sql.Tx) error {
		var err error
		groups, err = taskRequirementsAccountGroups(ctx, tx, sources)
		if err != nil {
			return err
		}
		for _, group := range groups {
			if _, _, err = readWorkRecoveryAccount(ctx, tx, group); err != nil {
				return err
			}
		}
		return nil
	}, false); err != nil {
		return err
	}
	return commit(groups)
}

func taskRequirementsAccountGroups(ctx context.Context, tx *sql.Tx, sources []WorkRecoveryBinding) ([]WorkRecoveryBinding, error) {
	if len(sources) == 0 {
		return nil, nil
	}
	all, err := taskRequirementsSourceInventory(sources)
	if err != nil {
		return nil, err
	}
	accounts, err := recoverySourceAccounts(ctx, tx, all)
	if err != nil {
		return nil, err
	}
	identities := map[string]string{}
	for _, account := range accounts {
		if previous := identities[account.WorkUnit]; previous != "" && previous != account.BudgetIdentity {
			return nil, ErrConflict
		}
		identities[account.WorkUnit] = account.BudgetIdentity
	}
	grouped := map[string][]WorkRecoveryBinding{}
	for _, source := range sources {
		identity := identities[source.SourceWorkUnit]
		if identity == "" {
			identity = recoveryWorkBudgetIdentity(source, source.SourceWorkUnit)
		}
		grouped[identity] = append(grouped[identity], source)
	}
	keys := make([]string, 0, len(grouped))
	for identity := range grouped {
		keys = append(keys, identity)
	}
	slices.Sort(keys)
	var out []WorkRecoveryBinding
	for _, identity := range keys {
		out = append(out, taskRequirementsAccountGroup(grouped[identity]))
	}
	return out, nil
}

func taskRequirementsAccountGroup(sources []WorkRecoveryBinding) WorkRecoveryBinding {
	// Membership, not material SourceWork ancestry, determines accounting reuse.
	// Any member's exact source Run can identify the group; the current account
	// head must also authenticate against the complete group in the reader above.
	slices.SortFunc(sources, func(a, b WorkRecoveryBinding) int {
		if a.SourceWorkUnit < b.SourceWorkUnit {
			return -1
		}
		if a.SourceWorkUnit > b.SourceWorkUnit {
			return 1
		}
		return 0
	})
	out := sources[len(sources)-1]
	out.Sources = nil
	for _, source := range sources {
		out.Sources = append(out.Sources, source.Sources...)
	}
	return out
}

// Assemble the complete owner-provided inventory before reading any account.
func taskRequirementsSourceInventory(sources []WorkRecoveryBinding) (WorkRecoveryBinding, error) {
	all := sources[0]
	all.Sources = nil
	byWork := map[string]WorkRecoveryBinding{}
	for _, source := range sources {
		if validateWorkRecoveryBinding(source) != nil || source.Project != all.Project || source.Goal != all.Goal || source.Task != all.Task || len(source.Sources) != 1 {
			return WorkRecoveryBinding{}, ErrConflict
		}
		if _, exists := byWork[source.SourceWorkUnit]; exists {
			return WorkRecoveryBinding{}, ErrConflict
		}
		byWork[source.SourceWorkUnit] = source
		all.Sources = append(all.Sources, source.Sources...)
	}

	return all, nil
}
