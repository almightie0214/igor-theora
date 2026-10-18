package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

func addAssistantKind(db *sql.DB) error {
	found, err := columnExists(db, "design_chats", "kind")
	if err != nil || found {
		return err
	}
	_, err = db.Exec(`ALTER TABLE design_chats ADD COLUMN kind TEXT NOT NULL DEFAULT ''`)
	if err != nil && !strings.Contains(err.Error(), "duplicate column name: kind") {
		return fmt.Errorf("add design chat kind: %w", err)
	}
	return nil
}

// AssistantChat serializes lookup and creation across engine and UI connections.
func (s *Store) AssistantChat(ctx context.Context, at time.Time) (id int64, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer rollback(tx, &err)
	if _, err = tx.ExecContext(ctx, `UPDATE design_chats SET id=id WHERE kind='assistant'`); err != nil {
		return 0, err
	}
	err = tx.QueryRowContext(ctx, `SELECT id FROM design_chats WHERE kind='assistant' ORDER BY id LIMIT 1`).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		var res sql.Result
		res, err = tx.ExecContext(ctx, `INSERT INTO design_chats(kind,title,created_at,updated_at) VALUES('assistant','비서',?,?)`, timestamp(at), timestamp(at))
		if err == nil {
			id, err = res.LastInsertId()
		}
	}
	if err != nil {
		return 0, err
	}
	return id, tx.Commit()
}
