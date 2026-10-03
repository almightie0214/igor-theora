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
	check, err := tx.QueryContext(ctx, `SELECT a.event,a.account,a.run_id,a.invocation,a.request,a.crew,
 p.invocation,p.request,r.event,r.assessment,c.event,c.run_id,c.request,c.exceeded,
 s.run_id,s.invocation,s.event,s.receipt,f.invocation,f.previous,f.feedback
 FROM studio_token_invocations a LEFT JOIN studio_token_requests p ON p.invocation=a.invocation
 LEFT JOIN studio_token_results r ON r.event=a.event LEFT JOIN studio_token_checks c ON c.event=a.event
 LEFT JOIN studio_token_continuations s ON s.event=a.event LEFT JOIN studio_token_corrections f ON f.event=a.event LIMIT 0`)
	if err != nil {
		return err
	}
	if err := check.Close(); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT l.state,l.cursor,l.owner,r.record_id,r.digest FROM studio_loops l LEFT JOIN studio_http_intents i ON json_extract(i.owner,'$.Studio.AgentRun')=l.run_id LEFT JOIN studio_http_responses r ON r.dispatch=i.dispatch LIMIT 0`)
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

// The current origin store must be explicitly selected. This check runs before
// independent table initialization and never rewrites prior schema or evidence.
func validateWorkExecutionStorage(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT work_execution FROM studio_runs LIMIT 0`)
	if err != nil {
		return fmt.Errorf("%w: work execution storage requires an explicitly selected current store", ErrUnavailable)
	}
	if err = rows.Close(); err != nil {
		return err
	}
	var exists int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type='table' AND name='studio_sessions'`).Scan(&exists); err != nil || exists == 0 {
		return err
	}
	rows, err = tx.QueryContext(ctx, `SELECT context_key FROM studio_sessions LIMIT 0`)
	if err != nil {
		return fmt.Errorf("%w: session selection storage requires an explicitly selected current store", ErrUnavailable)
	}
	return rows.Close()
}
