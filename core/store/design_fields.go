package store

import (
	"context"
	"database/sql"
)

func (s *Store) pendingDesignTurns(ctx context.Context, where string) ([]DesignTurn, error) {
	return designTurns(ctx, s.db, where)
}

// First run link is execution order, not completion or input-id order; existing links and explicit predecessors already own their place.
func recordDesignExecution(ctx context.Context, tx *sql.Tx, id, run int64) error {
	res, err := tx.ExecContext(ctx, `UPDATE design_turns SET previous_turn_id=(SELECT last_design_turn_id FROM design_chats WHERE id=design_turns.chat_id) WHERE id=? AND run_id IS NULL AND previous_turn_id IS NULL AND answer IS NULL AND error='' AND kind<>'review' AND EXISTS(SELECT 1 FROM runs WHERE id=? AND stage='design') AND NOT EXISTS(SELECT 1 FROM design_chats WHERE id=design_turns.chat_id AND last_design_turn_id=design_turns.id)`, id, run)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil || n == 0 {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE design_chats SET last_design_turn_id=? WHERE id=(SELECT chat_id FROM design_turns WHERE id=?)`, id, id)
	return err
}
