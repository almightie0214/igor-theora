package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// Draft is words the person has not sent. Comments stay as the screen wrote them.
type Draft struct {
	ID       int64           `json:"id,omitzero"`
	Erased   bool            `json:"erased,omitzero"` // cleared from the box in one go, not put aside
	Text     string          `json:"text"`
	Files    []WordFile      `json:"files"`
	Comments json.RawMessage `json:"comments"`
}

func (d Draft) empty() bool {
	return strings.TrimSpace(d.Text) == "" && len(d.Files) == 0 && (len(d.Comments) == 0 || string(d.Comments) == "[]")
}

// Drafts are the words left in a conversation's message box and those put aside.
// The next new conversation has one too, under an empty id.
type Drafts struct {
	Input Draft   `json:"input"`
	Stash []Draft `json:"stash"`
}

// DraftChange replaces the words in the box, puts others aside and drops one, in one step.
type DraftChange struct {
	Input *Draft `json:"input"`
	Stash *Draft `json:"stash"` // an erased one takes the place of the last erased
	Drop  int64  `json:"drop"`
}

const draftOwner = " FROM drafts WHERE conversation_id IS nullif(?,'')"

func readDrafts(db queryer, conversation string) (Drafts, error) {
	d := Drafts{Input: Draft{Files: []WordFile{}, Comments: json.RawMessage("[]")}, Stash: []Draft{}}
	rows, err := db.Query("SELECT id,place,body,files,comments"+draftOwner+" ORDER BY id", conversation)
	if err != nil {
		return d, err
	}
	defer rows.Close()
	for rows.Next() {
		var draft Draft
		var place string
		var files, comments []byte
		if err := rows.Scan(&draft.ID, &place, &draft.Text, &files, &comments); err != nil {
			return d, err
		}
		draft.Comments = comments
		if err := json.Unmarshal(files, &draft.Files); err != nil {
			return d, err
		}
		if place == "input" {
			d.Input = draft
		} else {
			draft.Erased = place == "erased"
			d.Stash = append(d.Stash, draft)
		}
	}
	return d, rows.Err()
}

func (s *Store) Drafts(conversation string) (Drafts, error) { return readDrafts(s.db, conversation) }

func putDraft(tx *sql.Tx, conversation, place string, d Draft) error {
	if d.empty() {
		return nil
	}
	if len(d.Comments) == 0 {
		d.Comments = json.RawMessage("[]")
	}
	if d.Files == nil {
		d.Files = []WordFile{}
	}
	_, err := tx.Exec("INSERT INTO drafts(conversation_id,place,body,files,comments,saved_at) VALUES(nullif(?,''),?,?,?,?,?)",
		conversation, place, d.Text, jsonText{d.Files}, string(d.Comments), stamp())
	return err
}

// ChangeDrafts returns what is left after the change.
func (s *Store) ChangeDrafts(conversation string, c DraftChange) (Drafts, error) {
	var left Drafts
	err := s.write(func(tx *sql.Tx) error {
		if c.Drop != 0 {
			if _, err := tx.Exec("DELETE"+draftOwner+" AND id=? AND place!='input'", conversation, c.Drop); err != nil {
				return err
			}
		}
		if c.Stash != nil {
			place := "stash"
			if c.Stash.Erased {
				place = "erased"
				if _, err := tx.Exec("DELETE"+draftOwner+" AND place='erased'", conversation); err != nil {
					return err
				}
			}
			if err := putDraft(tx, conversation, place, *c.Stash); err != nil {
				return err
			}
		}
		if c.Input != nil {
			if err := errors.Join(emptyBox(tx, conversation), putDraft(tx, conversation, "input", *c.Input)); err != nil {
				return err
			}
		}
		var err error
		left, err = readDrafts(tx, conversation)
		return err
	})
	return left, err
}

// emptyBox drops the words in the box: they were sent, or others replace them.
func emptyBox(tx *sql.Tx, conversation string) error {
	_, err := tx.Exec("DELETE"+draftOwner+" AND place='input'", conversation)
	return err
}

// DraftFiles names every stored file some draft still has.
func (s *Store) DraftFiles() ([]string, error) {
	return readRows(s.db, "SELECT f.value->>'stored' FROM drafts,json_each(drafts.files) f", func(r *sql.Rows, name *string) error { return r.Scan(name) })
}

func (s *Store) PinConversation(id string, pinned bool) error {
	query, args := "DELETE FROM pins WHERE conversation_id=?", []any{id}
	if pinned {
		query, args = "INSERT OR IGNORE INTO pins VALUES(?,?)", []any{id, stamp()}
	}
	_, err := s.exec(query, args...)
	return err
}
