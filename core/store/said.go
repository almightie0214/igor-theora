package store

import (
	"database/sql"
	"slices"
)

// Said is something the person or the assistant said in a conversation. While the conversation is live the assistant's
// words are in its transcript, in the folder Dir at Offset; an archived one keeps all of them here.
type Said struct {
	Event    int64
	Role     string
	Text     string
	Comments []byte // as in HumanWord
	At       string
	Star     bool
	Dir      string
	Offset   int64
}

// Said lists what was said in a conversation, archived or not, the latest first.
func (s *Store) Said(id string) ([]Said, error) {
	return readRows(s.db, `SELECT e.id,e.role,coalesce(w.body,''),coalesce(q.body,''),e.recorded_at,k.event_id IS NOT NULL,iif(e.role='assistant',c.dir,''),coalesce(e.data->>'offset',0)
 FROM events e JOIN conversations c ON c.id=e.conversation_id LEFT JOIN stars k ON k.event_id=e.id
 LEFT JOIN human_words w ON e.role='human' AND w.conversation_id=e.conversation_id AND w.seq=e.data->>'seq'
 LEFT JOIN word_comments q ON q.conversation_id=w.conversation_id AND q.seq=w.seq
 WHERE e.conversation_id=?1 AND e.kind='turn' AND e.role IN ('human','assistant')
 UNION ALL SELECT event_id,role,a.body,coalesce(q.body,''),recorded_at,starred,'',0 FROM archived_texts a LEFT JOIN archived_comments q USING(event_id) WHERE conversation_id=?1 ORDER BY 1 DESC`,
		func(r *sql.Rows, m *Said) error {
			return r.Scan(&m.Event, &m.Role, &m.Text, &m.Comments, &m.At, &m.Star, &m.Dir, &m.Offset)
		}, id)
}

// Starred lists the conversations that have a star, archived or not.
func (s *Store) Starred() ([]string, error) {
	return readRows(s.db, "SELECT conversation_id FROM stars UNION SELECT conversation_id FROM archived_texts WHERE starred", func(r *sql.Rows, id *string) error { return r.Scan(id) })
}

// Stars are the starred messages of a live conversation.
func (s *Store) Stars(id string) ([]int64, error) {
	return readRows(s.db, "SELECT event_id FROM stars WHERE conversation_id=?", func(r *sql.Rows, event *int64) error { return r.Scan(event) }, id)
}

// Star puts stars on messages of a conversation or takes them off.
func (s *Store) Star(id string, events []int64, on bool) error {
	query := "DELETE FROM stars WHERE conversation_id=? AND event_id IN (SELECT value FROM json_each(?))"
	if on {
		query = "INSERT OR IGNORE INTO stars(event_id,conversation_id) SELECT id,conversation_id FROM events WHERE conversation_id=? AND kind='turn' AND role IN ('human','assistant') AND id IN (SELECT value FROM json_each(?))"
	}
	_, err := s.exec(query, id, jsonText{events})
	return err
}

// keepSaid leaves the words of a conversation that is being archived where they can still be found.
func keepSaid(tx *sql.Tx, id string, said []Said) error {
	for _, m := range slices.Backward(said) {
		if _, err := tx.Exec("INSERT INTO archived_texts(event_id,conversation_id,role,body,recorded_at,starred) VALUES(?1,?2,?3,?4,?5,EXISTS(SELECT 1 FROM stars WHERE event_id=?1))",
			m.Event, id, m.Role, m.Text, m.At); err != nil {
			return err
		}
		if len(m.Comments) == 0 {
			continue
		}
		if _, err := tx.Exec("INSERT INTO archived_comments(event_id,body) VALUES(?,?)", m.Event, string(m.Comments)); err != nil {
			return err
		}
	}
	return nil
}
