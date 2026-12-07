package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

type TaskSummary struct {
	Origin    string  `json:"origin_conversation,omitempty"`
	ID        string  `json:"id"`
	Status    string  `json:"status"`
	Display   string  `json:"display_status"`
	Reason    string  `json:"end_reason"`
	Repo      string  `json:"repo"`
	Base      string  `json:"base"`
	Dir       string  `json:"-"`
	Title     string  `json:"title"`
	Round     int     `json:"round"`
	Stage     *string `json:"intervention_stage"`
	Tokens    int     `json:"tokens"`
	Unseen    int     `json:"unread"`
	Started   *string `json:"started_at"`
	Ended     *string `json:"ended_at"`
	LastEvent *string `json:"last_event_at"`
	Stop      *string `json:"stop_reason"`
}

func summaries(db queryer, id, project string) ([]TaskSummary, error) {
	return readRows(db, `SELECT id,coalesce(origin_conversation,''),status,coalesce(end_reason,''),repo,base,coalesce(run_dir,''),
		(SELECT coalesce(max(number),0) FROM rounds WHERE task_id=t.id),
		(SELECT coalesce(sum(input+output),0) FROM usage WHERE task_id=t.id),
		(SELECT count(*) FROM decisions WHERE task_id=t.id AND notified=0)
		 ,coalesce(json_extract(spec,'$.outcome'),''),
 (SELECT nullif(choice,'reset') FROM decisions WHERE task_id=t.id AND kind='intervention' ORDER BY rowid DESC LIMIT 1),
 (SELECT started_at FROM rounds WHERE task_id=t.id ORDER BY number LIMIT 1),
 (SELECT recorded_at FROM events WHERE task_id=t.id AND kind='task_status' AND summary=t.end_reason ORDER BY id DESC LIMIT 1),
 (SELECT recorded_at FROM events WHERE task_id=t.id ORDER BY sequence DESC LIMIT 1),
 (SELECT reason FROM decisions WHERE task_id=t.id AND kind='stop' AND t.status='stopped' ORDER BY rowid DESC LIMIT 1)
 FROM tasks t WHERE (?1='' OR id=?1) AND (?2='' OR repo=?2) ORDER BY id`, func(r *sql.Rows, t *TaskSummary) error {
		err := r.Scan(&t.ID, &t.Origin, &t.Status, &t.Reason, &t.Repo, &t.Base, &t.Dir, &t.Round, &t.Tokens, &t.Unseen, &t.Title, &t.Stage, &t.Started, &t.Ended, &t.LastEvent, &t.Stop)
		t.Title, _, _ = strings.Cut(t.Title, "\n")
		t.Title = strings.TrimSuffix(t.Title, "\r")
		return err
	}, id, project)
}

func (s *Store) Tasks(project string) ([]TaskSummary, error) { return summaries(s.db, "", project) }

type RoundStatus struct {
	Number        int
	Pass          *bool
	Reason, Stage string
}
type PieceStatus struct {
	ID, Status, Description string
	Round                   int
	Acceptance              bool
}
type DecisionStatus struct {
	Decision
	ID  int64
	New bool
}
type SessionStatus struct {
	ID                  int64
	Role, Piece, Reason string
	CachePercent        *float64
	Compactions         int
}
type RoleUsage struct {
	Role   string
	Tokens int
}
type TaskDetail struct {
	TaskSummary
	Rounds    []RoundStatus
	Pieces    []PieceStatus
	Decisions []DecisionStatus
	Landing   *Landing
	Usage     []RoleUsage
	Sessions  []SessionStatus
	Pending   []Message
}

func (s *Store) Detail(ctx context.Context, id string) (TaskDetail, error) {
	var d TaskDetail
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return d, err
	}
	defer tx.Rollback()
	tasks, err := summaries(tx, id, "")
	if err != nil {
		return d, err
	}
	if id == "" || len(tasks) == 0 {
		return d, fmt.Errorf("없는 Task: %s", id)
	}
	d.TaskSummary = tasks[0]
	d.Rounds, err = readRows(tx, `SELECT number,json_extract(verdict,'$.Pass'),coalesce(json_extract(verdict,'$.Reason'),''),coalesce(intervention_stage,'')
		FROM rounds WHERE task_id=? ORDER BY number`, func(r *sql.Rows, v *RoundStatus) error {
		return r.Scan(&v.Number, &v.Pass, &v.Reason, &v.Stage)
	}, id)
	if err != nil {
		return d, err
	}
	d.Pieces, err = readRows(tx, `SELECT id,round,status,acceptance,description FROM pieces WHERE task_id=? ORDER BY round,rowid`, func(r *sql.Rows, p *PieceStatus) error {
		return r.Scan(&p.ID, &p.Round, &p.Status, &p.Acceptance, &p.Description)
	}, id)
	if err != nil {
		return d, err
	}
	d.Decisions, err = readRows(tx, `SELECT rowid,notified=0,coalesce(round,0),recorded_at,kind,actor,situation,choice,reason
		FROM decisions WHERE task_id=? ORDER BY rowid`, func(r *sql.Rows, v *DecisionStatus) error {
		return r.Scan(&v.ID, &v.New, &v.Round, &v.RecordedAt, &v.Kind, &v.Actor, &v.Situation, &v.Choice, &v.Reason)
	}, id)
	if err != nil {
		return d, err
	}
	var l Landing
	err = tx.QueryRow("SELECT complete,commit_hash,push_result,worktree_action,coalesce(backup_snapshot,'') FROM landings WHERE task_id=?", id).Scan(&l.Complete, &l.Commit, &l.Push, &l.Worktree, &l.Backup)
	if err == nil {
		d.Landing = &l
	} else if !errors.Is(err, sql.ErrNoRows) {
		return d, err
	}
	d.Usage, err = readRows(tx, "SELECT role,sum(input+output) FROM usage WHERE task_id=? GROUP BY role ORDER BY role", func(r *sql.Rows, u *RoleUsage) error {
		return r.Scan(&u.Role, &u.Tokens)
	}, id)
	if err != nil {
		return d, err
	}
	d.Sessions, err = readRows(tx, `SELECT s.id,s.role,coalesce(s.piece_id,''),coalesce(s.end_reason,''),
		CASE WHEN count(u.session_id)=count(u.cached_input) THEN 100.0*sum(u.cached_input)/sum(u.input) END,
		(SELECT count(*) FROM events WHERE task_id=s.task_id AND transcript_path=s.checkpoint_path AND kind='compaction')
		FROM sessions s LEFT JOIN usage u ON u.session_id=s.id WHERE s.task_id=? GROUP BY s.id ORDER BY s.id`, func(r *sql.Rows, v *SessionStatus) error {
		return r.Scan(&v.ID, &v.Role, &v.Piece, &v.Reason, &v.CachePercent, &v.Compactions)
	}, id)
	if err != nil {
		return d, err
	}
	d.Pending, err = pendingMessages(tx, id)
	return d, err
}

func (s *Store) NotifyDecisions(task string, through int64) error {
	_, err := s.exec("UPDATE decisions SET notified=1 WHERE task_id=? AND rowid<=? AND notified=0", task, through)
	return err
}
