package store

import (
	"cmp"
	"database/sql"
)

// Worktree is a folder checked out of a project for one conversation, which works there and not in the project's.
type Worktree struct {
	Folder string `json:"folder"` // as the disk spells it
	Branch string `json:"branch"` // the one made for it
	Base   string `json:"base"`   // the commit it began at
	Origin string `json:"origin"` // the branch that led there then, empty for none
	Made   bool   `json:"made"`   // all its files were there once
}

// HeldWorktree is one that a conversation has.
type HeldWorktree struct {
	Worktree
	ID, Title string // of the conversation
}

func (w Worktree) write(tx *sql.Tx, conversation string) error {
	_, err := tx.Exec("INSERT INTO worktrees(conversation_id,folder,branch,base,origin) VALUES(?,?,?,?,?)", conversation, w.Folder, w.Branch, w.Base, w.Origin)
	return err
}

// SetWorktreeMade tells whether a folder has all its files, to every conversation that works in it.
func (s *Store) SetWorktreeMade(folder string, made bool) error {
	_, err := s.exec("UPDATE worktrees SET made_at=? WHERE folder=?", sql.NullString{String: stamp(), Valid: made}, folder)
	return err
}

// Worktrees lists those of all conversations.
func (s *Store) Worktrees() ([]HeldWorktree, error) {
	return readRows(s.db, "SELECT id,title,folder,branch,base,origin,made_at IS NOT NULL FROM worktrees JOIN conversations ON id=conversation_id", func(r *sql.Rows, w *HeldWorktree) error {
		return r.Scan(&w.ID, &w.Title, &w.Folder, &w.Branch, &w.Base, &w.Origin, &w.Made)
	})
}

// DropWorktree has the conversations of a folder work in that of the project, as long as theirs was never made.
func (s *Store) DropWorktree(folder string) error {
	result, err := s.exec("DELETE FROM worktrees WHERE folder=? AND made_at IS NULL", folder)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n == 0 {
		return cmp.Or(err, sql.ErrNoRows)
	}
	return nil
}
