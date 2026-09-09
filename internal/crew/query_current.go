package crew

import (
	"context"
	"database/sql"
)

// QueryCurrent observes the latest published configuration in one owner snapshot;
// Query continues to require an exact revision for immutable Run material.
func (r Root) QueryCurrent(ctx context.Context, project ProjectKey) (out ConfigRevision, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	err = r.store.transaction(ctx, func(tx *sql.Tx) error {
		if err := checkSchema(ctx, tx); err != nil {
			return err
		}
		var revision uint64
		if err := tx.QueryRowContext(ctx, "SELECT revision FROM crew_revisions WHERE project=? ORDER BY revision DESC LIMIT 1", project).Scan(&revision); err != nil {
			return err
		}
		var e error
		out, e = queryRevision(ctx, tx, project, revision)
		return e
	})
	if err != nil {
		return ConfigRevision{}, err
	}
	return out, nil
}
