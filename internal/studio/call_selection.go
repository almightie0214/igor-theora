package studio

import (
	"context"
	"database/sql"
)

// Both domain adapters allocate from this one policy/cursor inside the same
// writer transaction that persists their selection. There is no authoring pool.
func reserveCallAccountTx(ctx context.Context, tx *sql.Tx, provider string, candidates []selectionCandidate, previous AccountID, binding CallBinding) (out SelectionReceipt, err error) {
	policy, err := resolveAccountPolicy(ctx, tx, provider)
	if err != nil {
		return out, err
	}
	var cursor uint64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(cursor),0) FROM studio_selections WHERE provider=? AND policy_revision=?`, provider, policy.Revision).Scan(&cursor); err != nil {
		return out, err
	}
	chosen, reason, err := chooseAccount(candidates, policy.Mode, cursor, previous)
	if err != nil {
		return out, err
	}
	current, err := accountAt(ctx, tx, chosen.account.ID)
	if err != nil {
		return out, err
	}
	if current.Revision != chosen.account.Revision {
		return out, ErrConflict
	}
	id, err := newID("selection-")
	if err != nil {
		return out, err
	}
	binding.CommandID, binding.Route = id, chosen.route
	return SelectionReceipt{ID: id, Policy: policy, Cursor: cursor + 1, AccountRevision: current.Revision,
		CredentialRevision: current.CredentialRevision, Reason: reason, Binding: binding, Catalog: chosen.catalog}, nil
}
