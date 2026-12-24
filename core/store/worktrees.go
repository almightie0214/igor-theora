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
	State  string `json:"state"`
	// Compared is the first of the conversations that got the same words, to compare what their models do.
	Compared string `json:"compared,omitempty"`
}

const (
	WorktreeNew     = "new"     // Nobody has written in the folder yet, and it may lack files.
	WorktreeMade    = "made"    // All its files were there once.
	WorktreeCleared = "cleared" // The folder was removed, and the conversation keeps what was in there.
)

// HeldWorktree is one that a conversation has.
type HeldWorktree struct {
	Worktree
	ID, Title string // of the conversation
	Side      bool   // it is a question on the side
}

func (w Worktree) write(tx *sql.Tx, conversation string) error {
	_, err := tx.Exec("INSERT INTO worktrees(conversation_id,folder,branch,base,origin,state) VALUES(?,?,?,?,?,?)", conversation, w.Folder, w.Branch, w.Base, w.Origin, WorktreeNew)
	return err
}

// SetWorktreeState tells it to every conversation that works in a folder.
func (s *Store) SetWorktreeState(folder, state string) error {
	_, err := s.exec("UPDATE worktrees SET state=? WHERE folder=?", state, folder)
	return err
}

// LeaveWorktree has one conversation go by what it keeps, for the others go on in the folder without it.
func (s *Store) LeaveWorktree(conversation string) error {
	return changedOne(s.exec("UPDATE worktrees SET state=? WHERE conversation_id=?", WorktreeCleared, conversation))
}

// WorktreeBack tells the conversations of a cleared worktree where it was made again.
func (s *Store) WorktreeBack(folder string, w Worktree) error {
	_, err := s.exec("UPDATE worktrees SET folder=?,branch=?,state=? WHERE folder=? AND state=?", w.Folder, w.Branch, WorktreeMade, folder, WorktreeCleared)
	return err
}

// Worktrees lists those of all conversations that are not archived, the first to work in a folder first.
func (s *Store) Worktrees() ([]HeldWorktree, error) {
	return readRows(s.db, "SELECT id,title,folder,branch,base,origin,state,EXISTS(SELECT 1 FROM side_questions WHERE conversation_id=id) FROM worktrees JOIN conversations ON id=conversation_id ORDER BY created_at", func(r *sql.Rows, w *HeldWorktree) error {
		return r.Scan(&w.ID, &w.Title, &w.Folder, &w.Branch, &w.Base, &w.Origin, &w.State, &w.Side)
	})
}

// DropWorktree has the conversations of a folder work in that of the project, as long as theirs was never made.
func (s *Store) DropWorktree(folder string) error {
	result, err := s.exec("DELETE FROM worktrees WHERE folder=? AND state=?", folder, WorktreeNew)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n == 0 {
		return cmp.Or(err, sql.ErrNoRows)
	}
	return nil
}

// ClearedWorktree is what is left to be removed of one.
type ClearedWorktree struct {
	Trash  string // the name that the folder got
	Folder string // the one it had
	// Project is where its repository is, and Branch the one made for it.
	Project, Branch string
}

func (s *Store) ClearedWorktrees() ([]ClearedWorktree, error) {
	return readRows(s.db, "SELECT trash,folder,project,branch FROM cleared_worktrees", func(r *sql.Rows, w *ClearedWorktree) error {
		return r.Scan(&w.Trash, &w.Folder, &w.Project, &w.Branch)
	})
}

func (s *Store) AddClearedWorktree(w ClearedWorktree) error {
	return changedOne(s.exec("INSERT INTO cleared_worktrees(trash,folder,project,branch) VALUES(?,?,?,?)", w.Trash, w.Folder, w.Project, w.Branch))
}

func (s *Store) DropClearedWorktree(trash string) error {
	return changedOne(s.exec("DELETE FROM cleared_worktrees WHERE trash=?", trash))
}
