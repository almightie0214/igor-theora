package studio

import (
	"context"
	"database/sql"
)

// Run admission remains immutable when Flow transfers an expired call-wait claim.
func (s *Store) RunManifest(ctx context.Context, project string, id AgentRunID) (out RunManifest, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var raw []byte
		if err := tx.QueryRowContext(ctx, `SELECT admission FROM studio_runs WHERE project=? AND run_id=?`, project, id).Scan(&raw); err != nil {
			return err
		}
		return decodeManifest(id, raw, &out)
	})
	return
}
