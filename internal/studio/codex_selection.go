package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

// A production Run's native context pins one principal and catalog. Rotation is
// between Runs; later invocations cannot select a different account and rewrite
// that context. Historical/non-composed selection seams retain their behavior.
func (s *Store) codexRunSelectionRoute(ctx context.Context, c SelectionCommand, route admittedRoute) (admittedRoute, error) {
	if route.Protocol != CodexProductionRevision {
		return route, nil
	}
	var raw []byte
	err := s.db.QueryRowContext(ctx, `SELECT request FROM studio_loops WHERE run_id=?`, c.Run).Scan(&raw)
	if err == sql.ErrNoRows {
		return route, nil
	}
	if err != nil {
		return route, err
	}
	var loop LoopCommand
	if err = json.Unmarshal(raw, &loop); err != nil {
		return route, err
	}
	if !loop.CodexComposition {
		return route, nil
	}
	err = s.db.QueryRowContext(ctx, `SELECT receipt FROM studio_selections WHERE run_id=? AND invocation=?`, c.Run, fmt.Sprintf("%s-inv-1", c.Run)).Scan(&raw)
	if err == sql.ErrNoRows {
		return route, nil
	}
	if err != nil {
		return route, err
	}
	var first SelectionReceipt
	if err = json.Unmarshal(raw, &first); err != nil {
		return route, err
	}
	route.FixedAccount = AccountID(first.Binding.Route.Account)
	route.continuation = true
	return route, nil
}

// The journal cursor remains unique for every invocation. Account rotation
// advances only for real choices; pinned Tool continuations do not bias it.
func codexSelectionCursor(ctx context.Context, tx *sql.Tx, route admittedRoute, revision, cursor uint64) (uint64, error) {
	if route.Protocol != CodexProductionRevision || route.continuation {
		return cursor, nil
	}
	var choices uint64
	err := tx.QueryRowContext(ctx, `SELECT count(*) FROM studio_selections WHERE provider=? AND policy_revision=? AND json_extract(receipt,'$.Reason') != 'run_continuity'`, route.Provider, revision).Scan(&choices)
	return choices, err
}
