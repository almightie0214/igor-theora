package store

import (
	"database/sql"
	"slices"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
)

// notOnSide keeps the questions on the side out of what tells of conversations.
const notOnSide = " NOT IN (SELECT conversation_id FROM side_questions)"

const sidesOf = `SELECT conversation_id FROM side_questions JOIN forks USING(conversation_id) WHERE origin_conversation=?1`

// AllSides includes closed questions still within their undo period.
func (s *Store) AllSides(id string) (ids []string, open int, err error) {
	ids, err = readRows(s.db, `SELECT conversation_id, closed_at IS NULL FROM side_questions WHERE conversation_id IN (`+sidesOf+`)`, func(r *sql.Rows, id *string) error {
		var visible bool
		if err := r.Scan(id, &visible); err != nil {
			return err
		}
		if visible {
			open++
		}
		return nil
	}, id)
	return ids, open, err
}

// Asked is what begins a question on the side.
type Asked struct {
	Word  HumanWord
	Text  string // what the person typed of it
	Model config.ChatTarget
}

func (a Asked) begin(tx *sql.Tx, id, at string) error {
	if _, err := tx.Exec("INSERT INTO side_questions(conversation_id) VALUES(?)", id); err != nil {
		return err
	}
	_, err := addWord(tx, id, a.Word, at)
	return err
}

// SideQuestion is one that the person did not close.
type SideQuestion struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	At    string `json:"at"`
}

// SideQuestions lists those of a conversation, the oldest first.
func (s *Store) SideQuestions(id string) ([]SideQuestion, error) {
	return readRows(s.db, `SELECT c.id,c.title,c.created_at FROM side_questions JOIN forks f USING(conversation_id) JOIN conversations c ON c.id=f.conversation_id
 WHERE f.origin_conversation=? AND closed_at IS NULL ORDER BY c.created_at`, func(r *sql.Rows, q *SideQuestion) error { return r.Scan(&q.ID, &q.Title, &q.At) }, id)
}

// CloseSide has a question go after a while, or stay after all. It tells the conversation that the question is of.
func (s *Store) CloseSide(id string, closed bool) (origin string, err error) {
	err = s.write(func(tx *sql.Tx) error {
		if origin, err = sideOf(tx, id); err != nil {
			return err
		}
		_, err := tx.Exec("UPDATE side_questions SET closed_at=iif(?2,?3,NULL) WHERE conversation_id=?1", id, closed, stamp())
		return err
	})
	return origin, err
}

func sideOf(tx *sql.Tx, id string) (origin string, err error) {
	err = tx.QueryRow("SELECT origin_conversation FROM side_questions JOIN forks USING(conversation_id) WHERE conversation_id=? AND origin_conversation IS NOT NULL", id).Scan(&origin)
	return origin, err
}

// GrowSide makes a question a conversation like any other, which the person has seen.
func (s *Store) GrowSide(id string) (origin string, err error) {
	err = s.write(func(tx *sql.Tx) error {
		if origin, err = sideOf(tx, id); err != nil {
			return err
		}
		if _, err := tx.Exec("DELETE FROM side_questions WHERE conversation_id=?", id); err != nil {
			return err
		}
		_, err := tx.Exec("UPDATE conversations SET active_at=?2,seen_at=?2 WHERE id=?1", id, stamp())
		return err
	})
	return origin, err
}

// GoneSide is a question on the side that is to be removed, and its folder.
type GoneSide struct{ ID, Dir string }

// GoneSides lists those closed before a time and those whose conversation is no longer here.
func (s *Store) GoneSides(before time.Time) ([]GoneSide, error) {
	return readRows(s.db, `SELECT c.id,c.dir FROM side_questions JOIN forks f USING(conversation_id) JOIN conversations c ON c.id=f.conversation_id
 WHERE closed_at<? OR NOT EXISTS(SELECT 1 FROM conversations WHERE id=f.origin_conversation)`, func(r *sql.Rows, q *GoneSide) error { return r.Scan(&q.ID, &q.Dir) }, before.UTC().Format(stampLayout))
}

// RemoveSide removes all of a question but what it took, which its conversation took.
func (s *Store) RemoveSide(id string) error {
	return s.write(func(tx *sql.Tx) error {
		// The archive already owns the calls of detached questions. A question
		// expiring on its own transfers its calls to the still-live parent.
		if _, err := tx.Exec(`UPDATE usage SET conversation_id=f.origin_conversation,role='side' FROM forks f JOIN conversations c ON c.id=f.origin_conversation
 WHERE usage.conversation_id=? AND f.conversation_id=usage.conversation_id`, id); err != nil {
			return err
		}
		tables := slices.Concat([]itemTable{{"item_lifetimes", "id"}}, itemTables(id), []itemTable{{"side_questions", "conversation_id"}})
		for _, t := range slices.Backward(tables) {
			if _, err := tx.Exec("DELETE FROM "+t.name+" WHERE "+t.owner+"=?", id); err != nil {
				return err
			}
		}
		return nil
	})
}
