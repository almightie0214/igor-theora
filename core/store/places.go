package store

import (
	"database/sql"
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
)

// Label is what a person sorts conversations by. A number is never given twice, and the screens color a label by it.
type Label struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// Placing says where conversations go in the list. What is left out stays. Label 0 takes the label off, and Order is
// all of the part of the list they were put in, as the person left it, also what the screen did not show.
type Placing struct {
	Pinned *bool    `json:"pinned"`
	Label  *int64   `json:"label"`
	Order  []string `json:"order"`
}

// PlaceConversations pins and labels the conversations. One that leaves a part of the list loses its place there.
func (s *Store) PlaceConversations(ids []string, p Placing) error {
	return s.write(func(tx *sql.Tx) error {
		run := func(query string, args ...any) error {
			_, err := tx.Exec(query, append([]any{jsonText{ids}}, args...)...)
			return err
		}
		if p.Label != nil {
			if err := run("DELETE FROM labeled WHERE conversation_id IN (SELECT value FROM json_each(?))"); err != nil {
				return err
			}
			if err := run("INSERT INTO labeled SELECT c.id,l.id FROM conversations c JOIN labels l ON l.id=?2 WHERE c.id IN (SELECT value FROM json_each(?1))", *p.Label); err != nil {
				return err
			}
			// The place of a pinned one is among the pinned.
			if err := run("DELETE FROM orders WHERE conversation_id IN (SELECT value FROM json_each(?)) AND conversation_id NOT IN (SELECT conversation_id FROM pins)"); err != nil {
				return err
			}
		}
		if p.Pinned != nil {
			query, args := "DELETE FROM pins WHERE conversation_id IN (SELECT value FROM json_each(?))", []any{}
			if *p.Pinned {
				query, args = "INSERT OR IGNORE INTO pins SELECT id,?2 FROM conversations WHERE id IN (SELECT value FROM json_each(?1))", []any{stamp()}
			}
			if err := run(query, args...); err != nil {
				return err
			}
			if err := run("DELETE FROM orders WHERE conversation_id IN (SELECT value FROM json_each(?))"); err != nil {
				return err
			}
		}
		if p.Order == nil {
			return nil
		}
		_, err := tx.Exec("INSERT OR REPLACE INTO orders SELECT c.id,o.key FROM json_each(?) o JOIN conversations c ON c.id=o.value", jsonText{p.Order})
		return err
	})
}

func (s *Store) Labels() ([]Label, error) {
	return readRows(s.db, "SELECT id,name FROM labels ORDER BY id", func(r *sql.Rows, l *Label) error { return r.Scan(&l.ID, &l.Name) })
}

// AddLabel makes a label, or finds the one with the name.
func (s *Store) AddLabel(name string) (Label, error) {
	l := Label{Name: strings.Join(strings.Fields(name), " ")}
	if l.Name == "" {
		return l, lang.Errorf("꼬리표 이름이 비어 있습니다")
	}
	err := s.write(func(tx *sql.Tx) error {
		return tx.QueryRow("INSERT INTO labels(name) VALUES(?) ON CONFLICT(name) DO UPDATE SET name=name RETURNING id", l.Name).Scan(&l.ID)
	})
	return l, err
}

// DeleteLabel takes the label off its conversations and tells which they were.
func (s *Store) DeleteLabel(id int64) ([]string, error) {
	var ids []string
	err := s.write(func(tx *sql.Tx) (err error) {
		ids, err = readRows(tx, "SELECT conversation_id FROM labeled WHERE label_id=?", func(r *sql.Rows, id *string) error { return r.Scan(id) }, id)
		if err != nil {
			return err
		}
		if _, err = tx.Exec("DELETE FROM labeled WHERE label_id=?", id); err != nil {
			return err
		}
		return changedOne(tx.Exec("DELETE FROM labels WHERE id=?", id))
	})
	return ids, err
}

// PutLabelBack undoes DeleteLabel.
func (s *Store) PutLabelBack(l Label, ids []string) error {
	return s.write(func(tx *sql.Tx) error {
		if _, err := tx.Exec("INSERT INTO labels VALUES(?,?)", l.ID, l.Name); err != nil {
			return err
		}
		_, err := tx.Exec("INSERT OR IGNORE INTO labeled SELECT id,?2 FROM conversations WHERE id IN (SELECT value FROM json_each(?1))", jsonText{ids}, l.ID)
		return err
	})
}

// Snooze puts a conversation off until a time or, with answer, until its next answer.
func (s *Store) Snooze(id, until string) error {
	_, err := s.exec("INSERT OR REPLACE INTO snoozes SELECT ?1,?2,coalesce(max(id),0) FROM events WHERE conversation_id=?1", id, until)
	return err
}

// EndSnoozes brings the conversations back. When their time came they wait for the person again, looked at before or not.
func (s *Store) EndSnoozes(ids []string, came bool) error {
	return s.write(func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM snoozes WHERE conversation_id IN (SELECT value FROM json_each(?))", jsonText{ids}); err != nil || !came {
			return err
		}
		return unsee(tx, ids)
	})
}
