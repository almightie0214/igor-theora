package store

import (
	"database/sql"
	"encoding/json"
)

// ConversationAgents is what the agent graph draws besides background commands:
// the models the conversation's roles answered with and the sessions of its Tasks.
type ConversationAgents struct {
	Roles []RoleModel `json:"roles"`
	Tasks []AgentTask `json:"tasks"`
}

// RoleModel is a conversation role's last model, from its usage rows.
type RoleModel struct {
	Role     string `json:"role"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Calls    int    `json:"calls"`
	LastAt   string `json:"last_at"`
	// Call is the first tool event recorded since the last answer: the call it served.
	Call *int64 `json:"call"`
}

// AgentTask is a Task of the conversation with its sessions, oldest first, and pieces.
type AgentTask struct {
	TaskSummary
	Sessions []AgentSession `json:"sessions"`
	Pieces   []AgentPiece   `json:"pieces"`
}

// AgentSession carries the model of the session's last usage row; empty before its first answer.
type AgentSession struct {
	ID        int64   `json:"id"`
	Role      string  `json:"role"`
	Piece     *string `json:"piece"`
	StartedAt string  `json:"started_at"`
	EndedAt   *string `json:"ended_at"`
	EndReason *string `json:"end_reason"`
	Provider  string  `json:"provider"`
	Model     string  `json:"model"`
}

type AgentPiece struct {
	ID      string `json:"id"`
	Status  string `json:"status"`
	Reviews int    `json:"reviews"`
}

// owned is a row read for several Tasks at once, with the Task it belongs to.
type owned[T any] struct {
	task string
	v    T
}

// ConversationAgents reads the conversation's roles, then the sessions and pieces of all its Tasks at once.
func (s *Store) ConversationAgents(id string) (ConversationAgents, error) {
	var a ConversationAgents
	var err error
	// Call is the first tool call recorded after the role's last answer, when that call lists the role
	// as serving it; a ruling on a connection serves no call.
	a.Roles, err = readRows(s.db, `SELECT role,provider,model,calls,recorded_at,
 (SELECT e.id FROM (SELECT id,data FROM events WHERE conversation_id=?1 AND role='tool' AND kind='turn' AND recorded_at>=u.recorded_at ORDER BY id LIMIT 1) e
  WHERE EXISTS(SELECT 1 FROM json_each(e.data,'$.served') WHERE value=u.role))
 FROM (SELECT role,provider,model,recorded_at,count(*) OVER (PARTITION BY role) calls,
  row_number() OVER (PARTITION BY role ORDER BY rowid DESC) latest FROM usage WHERE conversation_id=?1) u
 WHERE latest=1 ORDER BY role`, func(r *sql.Rows, m *RoleModel) error {
		return r.Scan(&m.Role, &m.Provider, &m.Model, &m.Calls, &m.LastAt, &m.Call)
	}, id)
	if err != nil {
		return a, err
	}
	tasks, err := s.ConversationTasks(id)
	if err != nil {
		return a, err
	}
	ids := make([]string, len(tasks))
	for i, t := range tasks {
		ids[i] = t.ID
	}
	list, err := json.Marshal(ids)
	if err != nil {
		return a, err
	}
	sessions, err := readRows(s.db, `SELECT s.task_id,s.id,s.role,s.piece_id,s.started_at,s.ended_at,s.end_reason,coalesce(u.provider,''),coalesce(u.model,'')
 FROM sessions s LEFT JOIN usage u ON u.rowid=(SELECT max(rowid) FROM usage WHERE session_id=s.id)
 WHERE s.task_id IN (SELECT value FROM json_each(?)) ORDER BY s.id`, func(r *sql.Rows, o *owned[AgentSession]) error {
		v := &o.v
		return r.Scan(&o.task, &v.ID, &v.Role, &v.Piece, &v.StartedAt, &v.EndedAt, &v.EndReason, &v.Provider, &v.Model)
	}, string(list))
	if err != nil {
		return a, err
	}
	pieces, err := readRows(s.db, `SELECT task_id,id,status,coalesce(json_array_length(report,'$.reviews'),0) FROM pieces
 WHERE task_id IN (SELECT value FROM json_each(?)) ORDER BY rowid`,
		func(r *sql.Rows, o *owned[AgentPiece]) error {
			return r.Scan(&o.task, &o.v.ID, &o.v.Status, &o.v.Reviews)
		}, string(list))
	if err != nil {
		return a, err
	}
	a.Tasks = make([]AgentTask, len(tasks))
	for i, t := range tasks {
		a.Tasks[i] = AgentTask{TaskSummary: t, Sessions: []AgentSession{}, Pieces: []AgentPiece{}}
		for _, o := range sessions {
			if o.task == t.ID {
				a.Tasks[i].Sessions = append(a.Tasks[i].Sessions, o.v)
			}
		}
		for _, o := range pieces {
			if o.task == t.ID {
				a.Tasks[i].Pieces = append(a.Tasks[i].Pieces, o.v)
			}
		}
	}
	return a, nil
}
