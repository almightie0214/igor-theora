package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// EnsureAccountSelectionPolicy initializes the current system policy once.
// It never changes an existing policy or expands a role's approved account set.
func (s *Store) EnsureAccountSelectionPolicy(ctx context.Context) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		_, err := rotationAt(ctx, tx, "openai", 0)
		if err == nil {
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		policy := RotationSnapshot{Provider: "openai", Revision: 1, Mode: RotationContinuity}
		raw, err := json.Marshal(policy)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO studio_rotation VALUES(?,?,?,?,?,?)`, "openai", 1, "system", "account-selection-default", []byte(`{"kind":"account-selection-default"}`), raw)
		return err
	})
}
