package store

import "time"

type TaskStage struct {
	Name, Check string
	Started     time.Time
	SessionID   int64
}

const clearStage = "stage_name=NULL,stage_started_at=NULL,stage_session_id=NULL,stage_check=NULL"

func (s *Store) SetTaskStage(id string, stage *TaskStage) error {
	if stage == nil {
		return changedOne(s.exec("UPDATE tasks SET "+clearStage+" WHERE id=?", id))
	}
	return changedOne(s.exec(`UPDATE tasks SET stage_name=?,stage_started_at=?,stage_session_id=nullif(?,0),stage_check=nullif(?,'') WHERE id=?`,
		stage.Name, stage.Started.UTC().Format(stampLayout), stage.SessionID, stage.Check, id))
}

// StageStarts lets the live stream detect changes without keeping a transition log.
func (s *Store) StageStarts() (map[string]string, error) {
	rows, err := s.db.Query("SELECT id,stage_started_at FROM tasks WHERE stage_started_at IS NOT NULL")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	active := make(map[string]string)
	for rows.Next() {
		var id, since string
		if err := rows.Scan(&id, &since); err != nil {
			return nil, err
		}
		active[id] = since
	}
	return active, rows.Err()
}
