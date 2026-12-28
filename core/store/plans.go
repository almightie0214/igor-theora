package store

import (
	"database/sql"

	"github.com/almightie0214/igor-theora/core/config"
)

// Beginning is how a new conversation starts.
type Beginning struct {
	Project, Task string
	Title         string // empty for how its first words begin
	Words         string // those as the person reads them, empty for as the assistant does
	Mode          string // empty for that of the last conversation in a folder OfProject
	OfProject     func(folder string) bool
	Planning      bool
	Model         config.ChatTarget
	LeftOut       LeftOut
	Box           int64 // the number that its words were kept under until now, if any
	// Apart is the worktree it is to have, and Worktree makes room for that one under the number of the conversation.
	Apart    *Apart
	Worktree func(id string) (Worktree, error)
	// Run is the turn of a schedule that begins it.
	Run *Run
}

// keep writes what only some conversations have.
func (b Beginning) keep(tx *sql.Tx, c *Conversation) error {
	if b.Planning {
		if _, err := tx.Exec("INSERT INTO planning(conversation_id) VALUES(?)", c.ID); err != nil {
			return err
		}
	}
	if b.Worktree != nil {
		w, err := b.Worktree(c.ID)
		if err != nil {
			return err
		}
		if err := w.write(tx, c.ID); err != nil {
			return err
		}
		c.worksIn(&w)
	}
	if b.Run != nil {
		if err := b.Run.begin(tx, c); err != nil {
			return err
		}
	}
	return b.LeftOut.write(tx, c.ID)
}

// SetConversationMode changes what the person lets a conversation do, which ends its planning.
func (s *Store) SetConversationMode(id, mode string) error {
	return s.write(func(tx *sql.Tx) error {
		if err := changedOne(tx.Exec("UPDATE conversations SET mode=? WHERE id=?", mode, id)); err != nil {
			return err
		}
		_, err := tx.Exec("DELETE FROM planning WHERE conversation_id=?", id)
		return err
	})
}

// StartPlanning has a conversation only read until its mode is set again.
func (s *Store) StartPlanning(id string) error {
	_, err := s.exec("INSERT OR IGNORE INTO planning(conversation_id) VALUES(?)", id)
	return err
}

// OfferedPlan is a plan that the assistant offered in a conversation.
type OfferedPlan struct {
	Event int64  `json:"id"`
	At    string `json:"at"`
	Title string `json:"-"`
	// Version counts from the first one since the person last let one begin.
	Version int   `json:"version"`
	Call    int64 `json:"-"` // where the transcript has it
}

// Plans lists what a conversation still has of the plans offered in it, the oldest first.
func (s *Store) Plans(id string) ([]OfferedPlan, error) {
	begins := true
	version := 0
	return readRows(s.db, `SELECT q.id,q.recorded_at,q.data->>'name',q.data->>'call',EXISTS(SELECT 1 FROM events a WHERE a.conversation_id=q.conversation_id AND a.id>q.id
 AND a.role='answer' AND a.kind='plan' AND a.data->>'id'=q.data->>'id' AND a.data->>'decision' IN ('approve','elsewhere')) FROM events q WHERE q.conversation_id=? AND q.role='ask' AND q.kind='plan' ORDER BY q.id`,
		func(r *sql.Rows, p *OfferedPlan) error {
			if begins {
				version = 0
			}
			version++
			p.Version = version
			return r.Scan(&p.Event, &p.At, &p.Title, &p.Call, &begins)
		}, id)
}
