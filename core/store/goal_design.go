package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
)

// DesignHash includes the exact card bytes, not Git's normalized file contents.
func DesignHash(design string) string {
	if design == "" {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(design)))
}

// Only acknowledge the snapshot published; an intervening update stays pending.
func (s *Store) SetGoalDesignPublished(ctx context.Context, goal, design, hash string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE goals SET design_published=? WHERE id=? AND design=?", hash, goal, design)
	return err
}

func ensureDesignColumn(db *sql.DB) error {
	found, err := columnExists(db, "goals", "design_published")
	if err != nil || found {
		return err
	}
	return retryLocked(func() error { return addDesignColumn(db) })
}

// The column and backfill commit together, so an interrupted open cannot lose
// the distinction between old completed Goals and pending publications.
func addDesignColumn(db *sql.DB) (err error) {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	if _, err = tx.Exec("ALTER TABLE goals ADD COLUMN design_published TEXT NOT NULL DEFAULT ''"); err != nil {
		tx.Rollback()
		if found, readErr := columnExists(db, "goals", "design_published"); readErr == nil && found {
			return nil
		}
		return err
	}
	rows, err := tx.Query(`SELECT id,design FROM goals g WHERE NOT EXISTS
  (SELECT 1 FROM tasks t WHERE t.goal_id=g.id AND NOT
   (t.status='done' OR (t.status='blocked' AND t.blocked_reason LIKE 'closed: %')))`)
	if err != nil {
		return err
	}
	values := map[string]string{}
	for rows.Next() {
		var id, design string
		if err := rows.Scan(&id, &design); err != nil {
			rows.Close()
			return err
		}
		values[id] = DesignHash(design)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for id, hash := range values {
		if _, err := tx.Exec("UPDATE goals SET design_published=? WHERE id=?", hash, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}
