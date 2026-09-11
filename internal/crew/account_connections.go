package crew

import (
	"context"
	"database/sql"
)

// ConnectAccount is a trusted administrator command for one explicit Project
// account. It grants selection eligibility, never changes a role or a Run.
// The set is durable and additive; global logout is enforced by Studio's grant
// lifecycle without rewriting prior Crew routes or execution evidence.
func (r Root) ConnectAccount(ctx context.Context, project ProjectKey, account AccountID) error {
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	if err := addIdentity(map[ProjectKey]struct{}{}, project, struct{}{}, "project"); err != nil {
		return err
	}
	if err := addIdentity(map[AccountID]struct{}{}, account, struct{}{}, "account"); err != nil {
		return err
	}
	return r.store.transaction(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO crew_account_connections(project,account) VALUES(?,?) ON CONFLICT(project,account) DO NOTHING`, project, account)
		return err
	})
}

func (r Root) ConnectedAccounts(ctx context.Context, project ProjectKey) (out []AccountID, err error) {
	out = []AccountID{}
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	err = r.store.transaction(ctx, func(tx *sql.Tx) error {
		rows, e := tx.QueryContext(ctx, `SELECT account FROM crew_account_connections WHERE project=? ORDER BY account`, project)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var id AccountID
			if e = rows.Scan(&id); e != nil {
				return e
			}
			out = append(out, id)
		}
		return rows.Err()
	})
	return
}
