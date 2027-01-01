package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
)

type TaskSummary struct {
	Pending       bool        `json:"landing_pending,omitempty"`
	NeedsApproval bool        `json:"needs_approval,omitempty"`
	Archived      bool        `json:"archived,omitzero"`
	OpenedAt      string      `json:"opened_at"`
	CreatedAt     string      `json:"created_at"`
	Origin        string      `json:"origin_conversation,omitempty"`
	ID            string      `json:"id"`
	Status        string      `json:"status"`
	Display       string      `json:"display_status"`
	Reason        string      `json:"end_reason"`
	Exceptions    []string    `json:"exceptions,omitempty"`
	Repo          string      `json:"repo"`
	Base          string      `json:"base"`
	Dir           string      `json:"-"`
	Title         string      `json:"title"`
	Round         int         `json:"round"`
	Stage         *string     `json:"intervention_stage"`
	Usage         UsageTotals `json:"usage"`
	Unseen        int         `json:"-"`
	Registered    *string     `json:"registered_at"`
	Started       *string     `json:"started_at"`
	Ended         *string     `json:"ended_at"`
	LastEvent     *string     `json:"last_event_at"`
	Stop          *string     `json:"stop_reason"`
	End           *TaskEnd    `json:"-"`
	// Model answered last, as Provider reached it. Elapsed leaves out the run going on since RunningSince.
	Model        string  `json:"model"`
	Provider     string  `json:"provider"`
	Elapsed      int64   `json:"elapsed_ms"`
	RunningSince *string `json:"-"`
	// Unchanged is that it is over and there was nothing to change.
	Unchanged bool `json:"unchanged,omitzero"`
}

// TaskEnd is the last decision to apply changes or stop a Task. Unseen says that nobody has looked at it and no conversation reports it.
type TaskEnd struct {
	ID                               int64
	Kind, Choice, Reason, RecordedAt string
	Unseen                           bool
}

// A later round without a verdict supersedes any earlier pass. No row means
// the schedule must use the reason saved when the Task was archived.
func lastExceptions(task string) string {
	return `(SELECT iif(verdict->>'Pass',concat_ws(',',
 iif(verdict->>'ConflictAccepted','check_conflict',NULL),
 iif(NOT EXISTS(SELECT 1 FROM json_each(verdict,'$.Checks') WHERE value->>'stage'='checks'),'no_checks',NULL),
 iif(verdict->>'OwnDefinition','own_definition',NULL)),'')
 FROM rounds WHERE task_id=` + task + ` ORDER BY number DESC LIMIT 1)`
}

func exceptionCodes(codes string, unchanged bool) (out []string) {
	for code := range strings.SplitSeq(codes, ",") {
		if code != "" && !(unchanged && code == "no_checks") {
			out = append(out, code)
		}
	}
	return out
}

func ExceptionLabels(codes []string) (labels []string) {
	for _, code := range codes {
		switch code {
		case "check_conflict":
			labels = append(labels, lang.Say("실패한 검사를 예외로 인정함"))
		case "no_checks":
			labels = append(labels, lang.Say("실행된 검사 없음"))
		case "own_definition":
			labels = append(labels, lang.Say("기준과 다른 검사 정의로 판정함"))
		}
	}
	return labels
}

func (s *Store) summaries(db queryer, clause string, args ...any) ([]TaskSummary, error) {
	tasks, err := readRows(db, `SELECT id,coalesce(origin_conversation,''),status,coalesce(end_reason,''),repo,base,coalesce(run_dir,''),
		(SELECT coalesce(max(number),0) FROM rounds WHERE task_id=t.id),
		`+taskTotals+`,
		(SELECT count(*) FROM decisions WHERE task_id=t.id AND notified=0),
		(SELECT json_object('ID',id,'Kind',kind,'Choice',choice,'Reason',reason,'RecordedAt',recorded_at,'Unseen',json(iif(notified=0,'true','false'))) FROM decisions WHERE task_id=t.id AND kind IN ('landing','stop') ORDER BY id DESC LIMIT 1),
 EXISTS(SELECT 1 FROM landings WHERE task_id=t.id AND complete AND push_result='unchanged')
		 ,coalesce(t.title,''),
 (SELECT nullif(choice,'reset') FROM decisions WHERE task_id=t.id AND kind='intervention' ORDER BY rowid DESC LIMIT 1),
 (SELECT recorded_at FROM events WHERE task_id=t.id AND kind='task_status' ORDER BY id LIMIT 1),
 (SELECT started_at FROM rounds WHERE task_id=t.id ORDER BY number LIMIT 1),
 (SELECT recorded_at FROM events WHERE task_id=t.id AND kind='task_status' AND summary=t.end_reason ORDER BY id DESC LIMIT 1),
 (SELECT recorded_at FROM events WHERE task_id=t.id ORDER BY sequence DESC LIMIT 1),
 (SELECT reason FROM decisions WHERE task_id=t.id AND kind='stop' AND t.status='stopped' AND t.end_reason!='canceled' ORDER BY rowid DESC LIMIT 1)
,t.created_at,t.opened_at,t.archived,(SELECT landing_pending FROM item_lifetimes WHERE id=t.id),
 EXISTS(SELECT 1 FROM tasks WHERE id=t.id AND review->>'id' IS NOT NULL AND review->>'stale'=0),
 coalesce((SELECT model FROM usage WHERE task_id=t.id ORDER BY rowid DESC LIMIT 1),
 (SELECT calls->>'$[#-1].model' FROM archived_usage WHERE item=t.id),''),
 coalesce((SELECT provider FROM usage WHERE task_id=t.id ORDER BY rowid DESC LIMIT 1),
 (SELECT calls->>'$[#-1].provider' FROM archived_usage WHERE item=t.id),''),
 coalesce((SELECT (meter->>'elapsed_ns')/1000000 FROM tasks WHERE id=t.id),0),(SELECT meter->>'started_at' FROM tasks WHERE id=t.id),
 coalesce(`+lastExceptions("t.id")+`,'')
 FROM task_list t `+clause, func(r *sql.Rows, t *TaskSummary) error {
		var end []byte
		var codes string
		if err := r.Scan(&t.ID, &t.Origin, &t.Status, &t.Reason, &t.Repo, &t.Base, &t.Dir, &t.Round, &t.Usage, &t.Unseen, &end, &t.Unchanged, &t.Title, &t.Stage, &t.Registered, &t.Started, &t.Ended, &t.LastEvent, &t.Stop, &t.CreatedAt, &t.OpenedAt, &t.Archived, &t.Pending, &t.NeedsApproval, &t.Model, &t.Provider, &t.Elapsed, &t.RunningSince, &codes); err != nil {
			return err
		}
		if end != nil {
			if err := json.Unmarshal(end, &t.End); err != nil {
				return err
			}
			t.Unchanged = t.Unchanged && t.End.Kind == "landing"
		}
		if t.NeedsApproval || t.End != nil && t.End.Kind == "landing" {
			t.Exceptions = exceptionCodes(codes, t.Unchanged)
		}
		return nil
	}, args...)
	if err != nil {
		return nil, err
	}
	for i := range tasks {
		if err := s.taskDisplay(&tasks[i]); err != nil {
			return nil, err
		}
	}
	return tasks, nil
}

func (s *Store) taskDisplay(t *TaskSummary) error {
	t.Display = t.Status
	if t.Archived {
		return nil
	}
	running, err := s.Running(t.ID)
	switch {
	case t.Reason == "passed":
		t.Display = "stopped"
	case running && t.Status != "landing":
		t.Display = "running"
	case !running && (t.Status == "running" || t.Status == "landing"):
		t.Display = "interrupted"
	}
	if t.Display == "running" || t.Display == "landing" || t.Display == "interrupted" {
		t.Exceptions = nil
	}
	return err
}

func (s *Store) Tasks() ([]TaskSummary, error) { return s.summaries(s.db, "ORDER BY id") }

// TaskSummary is one of them. One that is archived has little to tell.
func (s *Store) TaskSummary(id string) (TaskSummary, error) {
	list, err := s.summaries(s.db, "WHERE id=?", id)
	if err == nil && len(list) == 0 {
		err = sql.ErrNoRows
	}
	if err != nil {
		return TaskSummary{}, err
	}
	return list[0], nil
}

// TaskTitle returns a Task's title, or sql.ErrNoRows when there is no such Task.
func (s *Store) TaskTitle(id string) (string, error) {
	var title string
	return title, s.db.QueryRow("SELECT coalesce(title,'') FROM task_list WHERE id=?", id).Scan(&title)
}

type RoundStatus struct {
	Usage         UsageTotals
	Number        int
	Pass          *bool
	Reason, Stage string
}
type PieceStatus struct {
	Usage                   UsageTotals
	ID, Status, Description string
	Rounds                  []int
	UsageByRound            map[int]UsageTotals `json:"usage_by_round"`
}
type DecisionStatus struct {
	Decision
	ID  int64
	New bool
}
type SessionStatus struct {
	ID                  int64
	Role, Piece, Reason string
	Usage               UsageTotals
	Compactions         int
}
type TaskDetail struct {
	TaskSummary
	Rounds    []RoundStatus
	Pieces    []PieceStatus
	Decisions []DecisionStatus
	Landing   *Landing
	Roles     []RoleUsage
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
	tasks, err := s.summaries(tx, "WHERE id=? AND NOT archived", id)
	if err != nil {
		return d, err
	}
	if id == "" || len(tasks) == 0 {
		return d, lang.Errorf("없는 Task: %s", id)
	}
	d.TaskSummary = tasks[0]
	d.Rounds, err = readRows(tx, `SELECT number,json_extract(verdict,'$.Pass'),coalesce(json_extract(verdict,'$.Reason'),''),coalesce(intervention_stage,''),`+roundTotals+`
		FROM rounds r WHERE task_id=? ORDER BY number`, func(r *sql.Rows, v *RoundStatus) error {
		return r.Scan(&v.Number, &v.Pass, &v.Reason, &v.Stage, &v.Usage)
	}, id)
	if err != nil {
		return d, err
	}
	d.Pieces, err = readRows(tx, `SELECT json_object(`+pieceFields+`) FROM pieces p WHERE task_id=? ORDER BY p.rowid`, func(r *sql.Rows, p *PieceStatus) error {
		var data []byte
		if err := r.Scan(&data); err != nil {
			return err
		}
		return json.Unmarshal(data, p)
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
	l, err := readLanding(tx, "task_id=?", id)
	if err == nil {
		d.Landing = &l
	} else if !errors.Is(err, sql.ErrNoRows) {
		return d, err
	}
	d.Roles, err = roleUsage(tx, id)
	if err != nil {
		return d, err
	}
	d.Sessions, err = readRows(tx, `SELECT s.id,s.role,coalesce(s.piece_id,''),coalesce(s.end_reason,''),
		`+sessionTotals+`,
		(SELECT count(*) FROM events WHERE task_id=s.task_id AND transcript_path=s.checkpoint_path AND kind='compaction')
		FROM sessions s WHERE s.task_id=? ORDER BY s.id`, func(r *sql.Rows, v *SessionStatus) error {
		return r.Scan(&v.ID, &v.Role, &v.Piece, &v.Reason, &v.Usage, &v.Compactions)
	}, id)
	if err != nil {
		return d, err
	}
	d.Pending, err = pendingMessages(tx, id)
	return d, err
}

// See marks what the conversations and Tasks last told as seen.
func (s *Store) See(ids []string) error {
	return s.write(func(tx *sql.Tx) error {
		if _, err := tx.Exec("UPDATE conversations SET seen_at=active_at WHERE id IN (SELECT value FROM json_each(?))", jsonText{ids}); err != nil {
			return err
		}
		_, err := tx.Exec("UPDATE decisions SET notified=1 WHERE task_id IN (SELECT value FROM json_each(?)) AND notified=0", jsonText{ids})
		return err
	})
}

// Unsee has the last answer of the conversations and the last end of the Tasks wait for the person again.
// The answers before it stay seen. A conversation that ended in an error before any answer has the error wait.
func (s *Store) Unsee(ids []string) error {
	return s.write(func(tx *sql.Tx) error { return unsee(tx, ids) })
}

func unsee(tx *sql.Tx, ids []string) error {
	if _, err := tx.Exec(`UPDATE conversations SET seen_at=coalesce((SELECT recorded_at FROM events WHERE conversation_id=conversations.id AND id<(
  SELECT min(a.id) FROM events a WHERE a.conversation_id=conversations.id AND a.role='assistant' AND a.kind='turn' AND a.id>coalesce((
   SELECT max(h.id) FROM events h WHERE h.conversation_id=conversations.id AND h.role='human' AND h.kind='turn' AND h.id<(
    SELECT max(id) FROM events WHERE conversation_id=conversations.id AND role='assistant' AND kind='turn')),0)) ORDER BY id DESC LIMIT 1),created_at)
 WHERE id IN (SELECT value FROM json_each(?))`, jsonText{ids}); err != nil {
		return err
	}
	_, err := tx.Exec(`UPDATE decisions SET notified=0 WHERE id IN (SELECT max(id) FROM decisions WHERE kind IN ('landing','stop') AND task_id IN (SELECT value FROM json_each(?)) GROUP BY task_id)`, jsonText{ids})
	return err
}

// EndedTasks counts the Tasks that ended well after a time and those that stopped short, but neither the ones that the
// person stopped nor the ones that wait for a review.
func (s *Store) EndedTasks(after time.Time) (landed, stopped int, err error) {
	err = s.db.QueryRow(`SELECT count(*) FILTER (WHERE end_reason='passed'),count(*) FILTER (WHERE end_reason NOT IN ('passed','canceled','review_ready','review_stale')) FROM tasks
 WHERE status='stopped' AND (SELECT max(recorded_at) FROM decisions WHERE task_id=tasks.id AND kind IN ('landing','stop'))>?`, after.UTC().Format(stampLayout)).Scan(&landed, &stopped)
	return landed, stopped, err
}

func (s *Store) NotifyDecisions(task string, through int64) error {
	_, err := s.exec("UPDATE decisions SET notified=1 WHERE task_id=? AND rowid<=? AND notified=0", task, through)
	return err
}
