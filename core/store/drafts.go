package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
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

// Start is where a new conversation begins.
type Start struct {
	Project  string             `json:"project"`
	Task     string             `json:"task"`
	Mode     string             `json:"mode"` // that the person picked, empty for the one of the project
	Planning bool               `json:"planning"`
	Model    *config.ChatTarget `json:"model"` // empty until the screen knows it
	LeftOut  LeftOut            `json:"left_out"`
	Apart    *Apart             `json:"apart,omitempty"` // not in the folder of the project
}

// Apart has a new conversation begin in a worktree of its own.
type Apart struct {
	Branch  string `json:"branch"`  // where it starts, empty for what the project has checked out
	Changes bool   `json:"changes"` // with what is not committed there
	// Models get the same words, each in a conversation of its own, to compare what they do. There are none for one conversation.
	Models []config.ChatTarget `json:"models,omitempty"`
}

// Drafts are the words left in a conversation's message box and those put aside.
// Under an empty id they are for a new one: every unsent one has its own box, and they share what is aside.
type Drafts struct {
	Input Draft   `json:"input"`
	Stash []Draft `json:"stash"`
	Start *Start  `json:"start,omitempty"`
}

// DraftChange replaces the words in the box, puts others aside and drops one, in one step.
type DraftChange struct {
	Input *Draft `json:"input"`
	Stash *Draft `json:"stash"` // an erased one takes the place of the last erased
	Drop  int64  `json:"drop"`
	Start *Start `json:"start"` // with the input of a new conversation
}

// Unsent is a new conversation whose words were not sent, as the list of conversations shows it.
type Unsent struct {
	ID       int64  `json:"id"`
	Text     string `json:"text"` // how it begins
	Attached int    `json:"attached"`
	Project  string `json:"project"`
	Task     string `json:"task,omitzero"`
}

const (
	draftOwner = " FROM drafts WHERE conversation_id IS nullif(?,'')"
	// A conversation has one box, and a new one is found by its number.
	boxOwner = draftOwner + " AND place='input' AND (conversation_id IS NOT NULL OR id=?)"
)

func readDrafts(db queryer, conversation string, box int64) (Drafts, error) {
	d := Drafts{Input: Draft{Files: []WordFile{}, Comments: json.RawMessage("[]")}, Stash: []Draft{}}
	rows, err := db.Query("SELECT id,place,body,files,comments"+boxOwner+" UNION ALL SELECT id,place,body,files,comments"+draftOwner+" AND place!='input' ORDER BY id", conversation, box, conversation)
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
	if err := rows.Err(); err != nil || d.Input.ID == 0 {
		return d, err
	}
	starts, err := readRows(db, `SELECT repo,coalesce(task_id,''),mode,planning,model,left_out,
 coalesce((SELECT json_object('branch',branch,'changes',json(iif(changes,'true','false')),'models',json(models)) FROM start_places p WHERE p.draft_id=s.draft_id),'null') FROM starts s WHERE draft_id=?`, func(r *sql.Rows, s *Start) error {
		var model, left, apart []byte
		if err := r.Scan(&s.Project, &s.Task, &s.Mode, &s.Planning, &model, &left, &apart); err != nil {
			return err
		}
		return errors.Join(json.Unmarshal(model, &s.Model), json.Unmarshal(left, &s.LeftOut), json.Unmarshal(apart, &s.Apart))
	}, d.Input.ID)
	if len(starts) > 0 {
		d.Start = &starts[0]
	}
	return d, err
}

// Drafts reads the words of a conversation, or those of a new one by their number.
func (s *Store) Drafts(conversation string, box int64) (Drafts, error) {
	return readDrafts(s.db, conversation, box)
}

// TaskDraft is the number of the words for a new conversation about the Task, or 0.
func (s *Store) TaskDraft(task string) (box int64, err error) {
	err = s.db.QueryRow("SELECT coalesce(max(draft_id),0) FROM starts WHERE task_id=?", task).Scan(&box)
	return box, err
}

// Unsent lists the new conversations whose words were not sent, the latest first.
func (s *Store) Unsent() ([]Unsent, error) {
	return readRows(s.db, `SELECT d.id,substr(trim(d.body),1,80),json_array_length(d.files)+json_array_length(d.comments),coalesce(s.repo,''),coalesce(s.task_id,'')
 FROM drafts d LEFT JOIN starts s ON s.draft_id=d.id WHERE d.conversation_id IS NULL AND d.place='input' ORDER BY d.id DESC`,
		func(r *sql.Rows, u *Unsent) error { return r.Scan(&u.ID, &u.Text, &u.Attached, &u.Project, &u.Task) })
}

// putDraft keeps the words under the number they had, if any, and returns their number.
func putDraft(tx *sql.Tx, conversation, place string, id int64, d Draft) (int64, error) {
	if d.empty() {
		return 0, nil
	}
	if len(d.Comments) == 0 {
		d.Comments = json.RawMessage("[]")
	}
	if d.Files == nil {
		d.Files = []WordFile{}
	}
	res, err := tx.Exec("INSERT INTO drafts(id,conversation_id,place,body,files,comments,saved_at) VALUES(nullif(?,0),nullif(?,''),?,?,?,?,?)",
		id, conversation, place, d.Text, jsonText{d.Files}, string(d.Comments), stamp())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// fillBox replaces the words in the box, and for a new conversation where it begins.
func fillBox(tx *sql.Tx, conversation string, d Draft, start *Start) (int64, error) {
	var box int64
	if conversation == "" {
		box = d.ID
	}
	if err := emptyBox(tx, conversation, box); err != nil {
		return 0, err
	}
	box, err := putDraft(tx, conversation, "input", box, d)
	if err == nil && box != 0 && conversation == "" && start != nil {
		_, err = tx.Exec("INSERT INTO starts(draft_id,repo,task_id,mode,planning,model,left_out) VALUES(?,?,nullif(?,''),?,?,?,?)", box, start.Project, start.Task, start.Mode, start.Planning, jsonText{start.Model}, jsonText{start.LeftOut})
		if err == nil && start.Apart != nil {
			_, err = tx.Exec("INSERT INTO start_places(draft_id,branch,changes,models) VALUES(?,?,?,?)", box, start.Apart.Branch, start.Apart.Changes, jsonText{start.Apart.Models})
		}
	}
	return box, err
}

// ChangeDrafts returns what is left after the change.
func (s *Store) ChangeDrafts(conversation string, c DraftChange) (Drafts, error) {
	var left Drafts
	err := s.write(func(tx *sql.Tx) (err error) {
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
			if _, err := putDraft(tx, conversation, place, 0, *c.Stash); err != nil {
				return err
			}
		}
		var box int64
		if c.Input != nil {
			if box, err = fillBox(tx, conversation, *c.Input, c.Start); err != nil {
				return err
			}
		}
		left, err = readDrafts(tx, conversation, box)
		return err
	})
	return left, err
}

// emptyBox drops the words in the box: they were sent, or others replace them.
func emptyBox(tx *sql.Tx, conversation string, box int64) error {
	_, err := tx.Exec("DELETE"+boxOwner, conversation, box)
	return err
}

// DraftFiles names every stored file some draft still has.
func (s *Store) DraftFiles() ([]string, error) {
	return readRows(s.db, "SELECT f.value->>'stored' FROM drafts,json_each(drafts.files) f", func(r *sql.Rows, name *string) error { return r.Scan(name) })
}
