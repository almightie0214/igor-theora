package store

import "database/sql"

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

func (s *Store) ConversationAgents(id string) (ConversationAgents, error) {
	var a ConversationAgents
	var err error
	a.Roles, err = readRows(s.db, `SELECT role,provider,model,calls,recorded_at,
 (SELECT min(e.id) FROM events e WHERE e.conversation_id=?1 AND e.role='tool' AND e.recorded_at>=u.recorded_at)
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
	a.Tasks = []AgentTask{}
	for _, t := range tasks {
		at := AgentTask{TaskSummary: t}
		at.Sessions, err = readRows(s.db, `SELECT s.id,s.role,s.piece_id,s.started_at,s.ended_at,s.end_reason,coalesce(u.provider,''),coalesce(u.model,'')
 FROM sessions s LEFT JOIN usage u ON u.rowid=(SELECT max(rowid) FROM usage WHERE session_id=s.id)
 WHERE s.task_id=? ORDER BY s.id`, func(r *sql.Rows, v *AgentSession) error {
			return r.Scan(&v.ID, &v.Role, &v.Piece, &v.StartedAt, &v.EndedAt, &v.EndReason, &v.Provider, &v.Model)
		}, t.ID)
		if err != nil {
			return a, err
		}
		at.Pieces, err = readRows(s.db, `SELECT id,status,coalesce(json_array_length(report,'$.reviews'),0) FROM pieces WHERE task_id=? ORDER BY rowid`,
			func(r *sql.Rows, p *AgentPiece) error { return r.Scan(&p.ID, &p.Status, &p.Reviews) }, t.ID)
		if err != nil {
			return a, err
		}
		a.Tasks = append(a.Tasks, at)
	}
	return a, nil
}
