package store

import (
	"database/sql"
	"encoding/json"
)

func (s *Store) TranscriptPath(task string, id int64) (path string, ended bool, err error) {
	err = s.db.QueryRow("SELECT checkpoint_path,ended_at IS NOT NULL FROM sessions WHERE task_id=? AND id=?", task, id).Scan(&path, &ended)
	return
}

// RoleTranscripts are the transcripts of the sessions a role had in a Task, the oldest first.
func (s *Store) RoleTranscripts(task, role string) ([]string, error) {
	return readRows(s.db, "SELECT checkpoint_path FROM sessions WHERE task_id=? AND role=? GROUP BY checkpoint_path ORDER BY min(id)",
		func(r *sql.Rows, path *string) error { return r.Scan(path) }, task, role)
}

type PieceSpan struct {
	Base, End, StartAt, At string
	Transcripts            []string
}

func (s *Store) PieceSpans(task, piece string, through int64) ([]PieceSpan, error) {
	return readRows(s.db, `SELECT p.start_snapshot,p.end_snapshot,
 (SELECT min(recorded_at) FROM events WHERE task_id=p.task_id AND piece_id=p.id AND kind='piece' AND summary='running'),max(e.recorded_at),
	(SELECT json_group_array(s.checkpoint_path) FROM sessions s WHERE s.task_id=p.task_id AND s.role='implementer'
 AND EXISTS (SELECT 1 FROM events WHERE task_id=s.task_id AND transcript_path=s.checkpoint_path AND piece_id=p.id AND kind='model_request'))
	FROM pieces p JOIN events e ON `+pieceEndEvent+`
	WHERE p.task_id=?1 AND (?2='' OR p.id=?2) AND e.id<=?3 GROUP BY p.id ORDER BY max(e.id)`,
		func(r *sql.Rows, v *PieceSpan) error {
			var paths string
			if err := r.Scan(&v.Base, &v.End, &v.StartAt, &v.At, &paths); err != nil {
				return err
			}
			return json.Unmarshal([]byte(paths), &v.Transcripts)
		}, task, piece, through)
}

type DiffRange struct {
	Base, End, RunDir, At string
	Through               int64
}

const pieceEndEvent = `e.task_id=p.task_id AND e.piece_id=p.id AND e.kind='piece'
 AND substr(e.summary,-length(p.end_snapshot)-1)=' '||p.end_snapshot`

func (s *Store) DiffRange(task, piece string) (DiffRange, error) {
	var d DiffRange
	if piece != "" {
		err := s.db.QueryRow(`SELECT coalesce(t.run_dir,''),coalesce(p.start_snapshot,''),coalesce(p.end_snapshot,''),coalesce(max(e.id),0),coalesce(e.recorded_at,'')
		FROM pieces p JOIN tasks t ON t.id=p.task_id LEFT JOIN events e ON `+pieceEndEvent+`
		WHERE p.task_id=? AND p.id=? GROUP BY p.id`, task, piece).Scan(&d.RunDir, &d.Base, &d.End, &d.Through, &d.At)
		return d, err
	}
	err := s.db.QueryRow(`WITH latest AS (
	SELECT e.id AS seq,e.recorded_at,r.candidate_snapshot AS snapshot FROM rounds r JOIN events e ON e.task_id=r.task_id AND e.round=r.number AND e.kind='round_end' AND e.summary=r.candidate_snapshot WHERE r.task_id=?1
	UNION ALL SELECT e.id,e.recorded_at,p.end_snapshot FROM pieces p JOIN events e ON `+pieceEndEvent+` WHERE p.task_id=?1 AND p.end_snapshot!=''
	ORDER BY seq DESC LIMIT 1)
	SELECT coalesce(run_dir,''),coalesce(checkout->>'$.Base',''),coalesce(snapshot,''),coalesce(seq,0),coalesce(recorded_at,'')
	FROM tasks LEFT JOIN latest ON true WHERE id=?1`, task).Scan(&d.RunDir, &d.Base, &d.End, &d.Through, &d.At)
	return d, err
}
