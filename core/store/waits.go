package store

import (
	"database/sql"
	"time"
)

// Wait is a stretch in which a conversation waited for the person: for the answer to what it asked, or the next word.
type Wait struct {
	For        string // permission, question, plan or word
	Name       string
	Start, End time.Time
}

// ConversationWaits reads the waits that ended, in order. After a turn that something other than a word followed, such
// as the end of a background command, the conversation did not wait for the person.
func (s *Store) ConversationWaits(id string) ([]Wait, error) {
	return readRows(s.db, `SELECT waited,name,start,ended FROM (
	 SELECT id,kind AS waited,coalesce(nullif(data->>'target',''),summary) AS name,recorded_at AS start,
	  (SELECT recorded_at FROM events a WHERE a.conversation_id=e.conversation_id AND a.role='answer' AND a.id>e.id AND a.data->>'id'=e.data->>'id' ORDER BY a.id LIMIT 1) AS ended
	 FROM events e WHERE conversation_id=?1 AND role='ask'
	 UNION ALL SELECT id,'word','',recorded_at,iif(next='human',next_at,NULL) FROM (
	  SELECT id,role,recorded_at,lead(role) OVER (ORDER BY id) AS next,lead(recorded_at) OVER (ORDER BY id) AS next_at
	  FROM events WHERE conversation_id=?1 AND (kind='status' OR role='human' AND kind='turn')) WHERE role IN ('idle','error')
	) WHERE ended IS NOT NULL ORDER BY start,id`, func(rows *sql.Rows, w *Wait) error {
		var start, end string
		err := rows.Scan(&w.For, &w.Name, &start, &end)
		if err == nil {
			w.Start, err = time.Parse(time.RFC3339Nano, start)
		}
		if err == nil {
			w.End, err = time.Parse(time.RFC3339Nano, end)
		}
		return err
	}, id)
}
