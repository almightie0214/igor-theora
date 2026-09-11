package studio

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"unicode"
)

// Reopen checks the current physical contract without DDL or data conversion.
func validateRuntimeStorage(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT w.state,w.snapshot,q.observation FROM studio_codex_waits w LEFT JOIN studio_quota_settlements q ON q.run_id=w.run_id LIMIT 0`)
	if err != nil {
		return fmt.Errorf("%w: runtime wait/settlement storage requires operator action", ErrUnavailable)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	var ddl string
	if err := tx.QueryRowContext(ctx, `SELECT sql FROM sqlite_master WHERE type='table' AND name='studio_run_evidence'`).Scan(&ddl); err != nil {
		return err
	}
	ddl = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, ddl)
	if !strings.Contains(ddl, "check(length(kind)between1and64)") {
		return fmt.Errorf("%w: diagnostic storage requires operator action", ErrUnavailable)
	}
	return nil
}
