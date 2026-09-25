package studio

import (
	"context"
	"database/sql"
	"reflect"
)

// The initial protected projection is prepared before ExecutePreparedRun. Later
// loop turns may append history; the dispatch port may never rewrite the request.
func validateCodexContextRequest(ctx context.Context, tx *sql.Tx, c CodexDispatchCommand) error {
	if c.Request.OutputContract == "token_assessment" {
		return validateTokenRequest(ctx, tx, c)
	}
	var terminal int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM studio_loops WHERE run_id=? AND result IS NOT NULL`, c.Run).Scan(&terminal); err != nil {
		return err
	}
	if terminal != 0 {
		return ErrConflict
	}
	v, err := loadContextView(ctx, tx, c.Run, c.ContextView)
	if err != nil {
		return err
	}
	if v.State != "ready" || v.Invocation == nil {
		return ErrUnavailable
	}
	var head string
	if err = tx.QueryRowContext(ctx, `SELECT view_id FROM studio_context_heads WHERE run_id=?`, c.Run).Scan(&head); err != nil {
		return err
	}
	if head != v.ID {
		return ErrConflict
	}
	if v.Previous != "" && !reflect.DeepEqual(*v.Invocation, c.Request) {
		return ErrConflict
	}
	if v.Previous == "" {
		old, next := *v.Invocation, c.Request
		if len(next.Content) < len(old.Content) || !reflect.DeepEqual(next.Content[:len(old.Content)], old.Content) {
			return ErrConflict
		}
		old.ID, next.ID = "", ""
		old.Content, next.Content = nil, nil
		old.Private, next.Private = nil, nil
		if !reflect.DeepEqual(old, next) {
			return ErrConflict
		}
	}
	return nil
}
