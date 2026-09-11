package studio

import (
	"context"
	"database/sql"
)

// NodeRunManifest resolves the unique existing admission before attempting any
// new admission. No rows means that the first admission never committed.
func (s *Store) NodeRunManifest(ctx context.Context, project, nodeRun string) (out RunManifest, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var raw []byte
		var id AgentRunID
		if err := tx.QueryRowContext(ctx, `SELECT run_id,admission FROM studio_runs WHERE project=? AND node_run=?`, project, nodeRun).Scan(&id, &raw); err != nil {
			return err
		}
		return decodeManifest(id, raw, &out)
	})
	return
}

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
