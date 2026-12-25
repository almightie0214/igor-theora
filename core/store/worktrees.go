package store

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"slices"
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
	// Line names the times that the folder was made, each from what was left of the one before. Those with the same last one
	// work in the same folder. What a conversation kept of an earlier one is in all that were made since.
	Line []string `json:"line"`
	// Behind is that others went on in the folder after the conversation kept what was in there.
	Behind bool `json:"behind,omitzero"`
}

const (
	WorktreeNew     = "new"     // Nobody has written in the folder yet, and it may lack files.
	WorktreeMade    = "made"    // All its files were there once.
	WorktreeCleared = "cleared" // The folder was removed, and the conversation keeps what was in there.
)

// Made names the time that the folder was made last.
func (w Worktree) Made() string { return w.Line[len(w.Line)-1] }

// HeldWorktree is one that a conversation has.
type HeldWorktree struct {
	Worktree
	ID, Title string // of the conversation
	Side      bool   // it is a question on the side
}

// making names a time that the folder of a conversation is made.
func making(conversation string) string { return conversation + " " + stamp() }

func (w *Worktree) write(tx *sql.Tx, conversation string) error {
	w.State, w.Line = WorktreeNew, []string{making(conversation)}
	_, err := tx.Exec("INSERT INTO worktrees(conversation_id,folder,branch,base,origin,state,line) VALUES(?,?,?,?,?,?,?)", conversation, w.Folder, w.Branch, w.Base, w.Origin, w.State, jsonText{w.Line})
	return err
}

// lastMade is the time that the folder of a row was made last.
const lastMade = "line->>'$[#-1]'"

// WorktreeMade tells all that work in a new worktree that its files are there.
func (s *Store) WorktreeMade(w Worktree) error {
	_, err := s.exec("UPDATE worktrees SET state=? WHERE "+lastMade+"=? AND state=?", WorktreeMade, w.Made(), WorktreeNew)
	return err
}

// LeaveWorktree has a conversation go by what it keeps. behind says that others go on in the folder without it.
func (s *Store) LeaveWorktree(conversation string, behind bool) error {
	return changedOne(s.exec("UPDATE worktrees SET state=?,behind=? WHERE conversation_id=?", WorktreeCleared, behind, conversation))
}

// RejoinWorktree has a conversation go on in the folder of the others that have all it kept.
func (s *Store) RejoinWorktree(conversation string) error {
	return s.write(func(tx *sql.Tx) error { return rejoin(tx, conversation) })
}

func rejoin(tx *sql.Tx, conversation string) error {
	_, err := tx.Exec(`UPDATE worktrees SET folder=o.folder,branch=o.branch,line=o.line,state=o.state,behind=0 FROM worktrees o
 WHERE worktrees.conversation_id=? AND worktrees.state='cleared' AND o.state<>'cleared' AND EXISTS(SELECT 1 FROM json_each(o.line) WHERE value=worktrees.`+lastMade+")", conversation)
	return err
}

// WorktreeAgain tells conversations where a folder was made again that has all that they kept. It was made for the first
// of them, which may not have got another meanwhile, while the others stay in one that they got. from is the line that the
// folder goes on, empty for a new one.
func (s *Store) WorktreeAgain(of []HeldWorktree, from []string, w Worktree) error {
	line := append(slices.Clone(from), making(of[0].ID))
	return s.write(func(tx *sql.Tx) error {
		for i, held := range of {
			result, err := tx.Exec("UPDATE worktrees SET folder=?,branch=?,line=?,state=?,behind=0 WHERE conversation_id=? AND "+lastMade+"=?", w.Folder, w.Branch, jsonText{line}, WorktreeMade, held.ID, held.Made())
			if i == 0 {
				err = changedOne(result, err)
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// Worktrees lists those of all conversations that are not archived, the first to work in a folder first.
func (s *Store) Worktrees() ([]HeldWorktree, error) {
	return readRows(s.db, "SELECT id,title,folder,branch,base,origin,state,line,behind,EXISTS(SELECT 1 FROM side_questions WHERE conversation_id=id) FROM worktrees JOIN conversations ON id=conversation_id ORDER BY created_at", func(r *sql.Rows, w *HeldWorktree) error {
		var line []byte
		if err := r.Scan(&w.ID, &w.Title, &w.Folder, &w.Branch, &w.Base, &w.Origin, &w.State, &line, &w.Behind, &w.Side); err != nil {
			return err
		}
		return json.Unmarshal(line, &w.Line)
	})
}

// DropWorktree has all that were to work in a folder work in that of the project, as long as it was never made.
func (s *Store) DropWorktree(w Worktree) error {
	result, err := s.exec("DELETE FROM worktrees WHERE "+lastMade+"=? AND state=?", w.Made(), WorktreeNew)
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
	// Kept says that the conversations have what is in there. It gets its name back otherwise.
	Kept bool
}

func (s *Store) ClearedWorktrees() ([]ClearedWorktree, error) {
	return readRows(s.db, "SELECT trash,folder,project,branch,kept FROM cleared_worktrees", func(r *sql.Rows, w *ClearedWorktree) error {
		return r.Scan(&w.Trash, &w.Folder, &w.Project, &w.Branch, &w.Kept)
	})
}

func (s *Store) AddClearedWorktree(w ClearedWorktree) error {
	return changedOne(s.exec("INSERT INTO cleared_worktrees(trash,folder,project,branch) VALUES(?,?,?,?)", w.Trash, w.Folder, w.Project, w.Branch))
}

// SetWorktreeKept says of a folder that was taken out of the way whether those that worked there have all that is in it, and
// go by what they keep, or are to get it back.
func (s *Store) SetWorktreeKept(trash, made string, kept bool) error {
	from, to := WorktreeCleared, WorktreeMade
	if kept {
		from, to = to, from
	}
	return s.write(func(tx *sql.Tx) error {
		if _, err := tx.Exec("UPDATE worktrees SET state=? WHERE "+lastMade+"=? AND state=? AND NOT behind", to, made, from); err != nil {
			return err
		}
		return changedOne(tx.Exec("UPDATE cleared_worktrees SET kept=? WHERE trash=?", kept, trash))
	})
}

func (s *Store) DropClearedWorktree(trash string) error {
	return changedOne(s.exec("DELETE FROM cleared_worktrees WHERE trash=?", trash))
}
