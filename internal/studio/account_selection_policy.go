package studio

import (
	"context"
	"database/sql"
	"errors"
)

// Missing user configuration resolves without a write or a fabricated revision.
func resolveAccountPolicy(ctx context.Context, tx *sql.Tx, provider string) (RotationSnapshot, error) {
	policy, err := rotationAt(ctx, tx, provider, 0)
	if errors.Is(err, sql.ErrNoRows) {
		return RotationSnapshot{Provider: provider, Mode: RotationContinuity, Source: "system_default"}, nil
	}
	if err != nil {
		return RotationSnapshot{}, err
	}
	policy.Source = "user"
	return policy, nil
}
func validResolvedPolicy(p RotationSnapshot, provider string) bool {
	if p.Provider != provider {
		return false
	}
	if p.Mode != RotationContinuity && p.Mode != RotationSequential && p.Mode != RotationHeadroom {
		return false
	}
	return p.Source == "system_default" && p.Revision == 0 && p.Mode == RotationContinuity || p.Source == "user" && p.Revision > 0
}
