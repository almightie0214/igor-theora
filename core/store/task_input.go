package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

var (
	ErrTellEmpty      = errors.New("tell text must not be empty")
	ErrTellNotStarted = errors.New("아직 시작하지 않은 Task는 goal update로 spec을 고친다")
)

func (s *Store) Tell(ctx context.Context, ref graph.TaskRef, text, by string) (err error) {
	if strings.TrimSpace(text) == "" {
		return ErrTellEmpty
	}
	if err := checkBy(by); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tell: %w", err)
	}
	defer rollback(tx, &err)
	if _, err := scanTask(tx.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE goal_id=? AND id=?", ref.GoalID, ref.ID)); err != nil {
		return err
	}
	var runID int64
	err = tx.QueryRowContext(ctx, "SELECT id FROM runs WHERE goal_id=? AND task_id=? ORDER BY id DESC LIMIT 1", ref.GoalID, ref.ID).Scan(&runID)
	if errors.Is(err, sql.ErrNoRows) {
		if err := tellBeforeRun(ctx, tx, ref.GoalID, ref.ID, text, time.Now()); err != nil {
			return err
		}
	} else {
		if err != nil {
			return fmt.Errorf("read tell run: %w", err)
		}
		message := map[string]any{"operator_message": map[string]string{"by": by, "text": text}}
		if err := appendNote(ctx, tx, runID, message, time.Now()); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit tell: %w", err)
	}
	return nil
}

func (s *Store) TaskInputsActive(ctx context.Context) (bool, error) {
	var found, active bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pragma_table_info('run_control') WHERE name='task_inputs_active')`).Scan(&found); err != nil || !found {
		return false, err
	}
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE((SELECT task_inputs_active FROM run_control WHERE id=1),0)`).Scan(&active)
	return active, err
}

func taskInputAddSQL() string {
	return `CREATE TRIGGER task_inputs_add AFTER INSERT ON events
 WHEN NEW.kind='note' AND CASE WHEN json_valid(NEW.payload)
 THEN json_type(NEW.payload,'$.operator_message')='object' OR json_type(NEW.payload,'$.task_chat_answer')='object' END BEGIN
 ` + taskInputInsertSQL() + `;
 ` + taskChatAnswerInputSQL() + `;
 END`
}

func taskInputInsertSQL() string {
	return `INSERT INTO task_inputs(goal_id,task_id,kind,body,created_at,source_event,source_run,source_question)
 SELECT goal_id,task_id,CASE WHEN question IS NULL THEN 'tell' ELSE 'human_answer' END,
 COALESCE(json_extract(NEW.payload,'$.operator_message.text'),''),NEW.at,NEW.seq,NEW.run_id,question
 FROM (SELECT r.goal_id,r.task_id,CASE WHEN EXISTS(
 SELECT 1 FROM run_control WHERE id=1 AND task_inputs_active=1) THEN
 (` + humanQuestionsSQL(`SELECT r.goal_id,r.task_id`) + `SELECT MIN(q.seq) FROM human_questions q) END AS question
 FROM (` + runTaskSQL("NEW.run_id") + `) r)
 WHERE CASE WHEN json_valid(NEW.payload) THEN json_type(NEW.payload,'$.operator_message') END='object'`
}

// Schema, source uniqueness, the trigger and the fill share Open's immediate
// transaction, including writes from connections opened before installation.
func ensureTaskInputs(ctx context.Context, tx *sql.Tx) error {
	if err := ensureTaskChatSchema(ctx, tx); err != nil {
		return err
	}
	var found bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pragma_table_info('run_control') WHERE name='task_inputs_active')`).Scan(&found); err != nil {
		return err
	}
	if !found {
		if _, err := tx.ExecContext(ctx, `ALTER TABLE run_control ADD COLUMN task_inputs_active INTEGER NOT NULL DEFAULT 0 CHECK (task_inputs_active IN (0,1))`); err != nil {
			return fmt.Errorf("add task input activation: %w", err)
		}
	}
	var installed string
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(sql),'') FROM sqlite_master WHERE type='trigger' AND name='task_inputs_add'`).Scan(&installed); err != nil {
		return err
	}
	if installed != taskInputAddSQL() {
		for _, query := range []string{`DROP TRIGGER IF EXISTS task_inputs_add`, taskInputAddSQL()} {
			if _, err := tx.ExecContext(ctx, query); err != nil {
				return fmt.Errorf("install task input trigger: %w", err)
			}
		}
	}
	if installed == "" {
		for _, query := range []string{`INSERT INTO task_inputs(goal_id,task_id,kind,body,created_at,source_event,source_run)
 SELECT r.goal_id,r.task_id,'tell',COALESCE(json_extract(e.payload,'$.operator_message.text'),''),e.at,e.seq,e.run_id
 FROM events e JOIN runs r ON r.id=e.run_id
 WHERE e.kind='note' AND CASE WHEN json_valid(e.payload) THEN json_type(e.payload,'$.operator_message') END='object'
 ORDER BY e.seq ON CONFLICT(source_event) DO NOTHING`} {
			if _, err := tx.ExecContext(ctx, query); err != nil {
				return fmt.Errorf("install task input link: %w", err)
			}
		}
	}
	var active bool
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT task_inputs_active FROM run_control WHERE id=1),0)`).Scan(&active); err != nil {
		return err
	}
	if !active {
		return fillTaskInputPositions(ctx, tx)
	}
	return nil
}

// The final position fill and activation share a writer lock so an older
// writer cannot insert an input between the two operations.
func (s *Store) ActivateTaskInputs(ctx context.Context) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin task input activation: %w", err)
	}
	defer rollback(tx, &err)
	var active bool
	if err := tx.QueryRowContext(ctx, `SELECT task_inputs_active FROM run_control WHERE id=1`).Scan(&active); err != nil {
		return fmt.Errorf("read task input activation: %w", err)
	}
	if active {
		return nil
	}
	if err := fillTaskInputPositions(ctx, tx); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE run_control SET task_inputs_active=1 WHERE id=1`)
	if err := affected(result, err, "activate task inputs"); err != nil {
		return err
	}
	return tx.Commit()
}

// Keep every request of candidate Tasks: filtering by input seq would mistake
// later deltas for first literal requests. CROSS JOIN keeps JSON behind run lookups.
const taskInputRequests = `WITH input_tasks AS MATERIALIZED (
 SELECT DISTINCT goal_id,task_id FROM task_inputs
 WHERE source_event IS NOT NULL AND (maestro_run IS NULL OR delivered_run IS NULL)
 ), requests AS (
 SELECT e.seq,r.id,r.goal_id,r.task_id,r.stage,r.status,c.value->>'$.text' AS text
 FROM input_tasks i CROSS JOIN runs r ON r.goal_id=i.goal_id AND r.task_id=i.task_id
 CROSS JOIN events e ON e.run_id=r.id,
 json_each(COALESCE(e.payload->'$.Items',e.payload->'$.Append','[]')) j,
 json_each(COALESCE(j.value->'$.item',j.value)->'$.content') c
 WHERE e.kind='model_request' AND json_valid(e.payload)
 AND COALESCE(e.payload->>'$.Refresh',0)=0 AND e.payload->'$.OutputSchema' IS NULL
 AND COALESCE(j.value->'$.item',j.value)->>'$.role'='user'
 AND c.value->>'$.type'='input_text'
 ) `

// A packet reads all operator notes in one snapshot. Identical lines therefore
// cover only that many earliest events, not every note preceding request storage.
// An answer names no tell source, so ambiguous same-body inputs stay undelivered.
func fillTaskInputPositions(ctx context.Context, tx *sql.Tx) error {
	for _, query := range []string{
		`UPDATE task_inputs AS i SET maestro_run=(
 SELECT MIN(r.id) FROM runs r JOIN events e ON e.run_id=r.id
 WHERE r.goal_id=i.goal_id AND r.task_id=i.task_id AND r.stage='maestro' AND r.status='succeeded'
 AND e.kind='note' AND e.seq>i.source_event
 AND CASE WHEN json_valid(e.payload) THEN e.payload->>'$.maestro_trigger.kind' END='message'
 AND CASE WHEN json_valid(e.payload) THEN e.payload->>'$.maestro_trigger.message_seq' END>=i.source_event)
 WHERE source_event IS NOT NULL AND maestro_run IS NULL`,
		taskInputRequests + `, packets AS (
 SELECT *,substr(text,instr(text,'# Operator messages'||char(10)||char(10))+length('# Operator messages'||char(10)||char(10))) AS tail
 FROM requests WHERE stage='maestro' AND status='succeeded'
 AND seq=(SELECT MIN(first.seq) FROM requests first WHERE first.id=requests.id)
 AND instr(text,'# Operator messages'||char(10)||char(10))>0
 ), snapshots AS (
 SELECT *,substr(tail,1,instr(tail,char(10)||'# Maestro so far')-1) AS messages
 FROM packets WHERE instr(tail,char(10)||'# Maestro so far')>0
 ) UPDATE task_inputs AS i SET maestro_run=(
 SELECT MIN(p.id) FROM snapshots p JOIN events e ON e.seq=i.source_event
 WHERE p.goal_id=i.goal_id AND p.task_id=i.task_id AND p.seq>i.source_event
 AND (SELECT COUNT(*) FROM events prior JOIN runs owner ON owner.id=prior.run_id
 WHERE owner.goal_id=i.goal_id AND owner.task_id=i.task_id AND prior.kind='note'
 AND prior.at=e.at AND prior.payload=e.payload AND prior.seq<=i.source_event)
 <=(length(p.messages)-length(replace(p.messages,e.at||' '||e.payload||char(10),'')))
 /length(e.at||' '||e.payload||char(10)))
 WHERE source_event IS NOT NULL AND maestro_run IS NULL`,
		taskInputRequests + `UPDATE task_inputs AS i SET delivered_run=(
 SELECT MIN(p.id) FROM requests p JOIN events link ON link.run_id=p.id
 JOIN events answer ON answer.run_id=i.source_run
 WHERE p.goal_id=i.goal_id AND p.task_id=i.task_id AND p.stage='implement' AND p.seq>answer.seq
 AND p.seq=(SELECT MIN(first.seq) FROM requests first WHERE first.id=p.id)
 AND link.seq<p.seq AND link.kind='note' AND CASE WHEN json_valid(link.payload) THEN link.payload->>'$.continued_from' END=i.source_run
 AND answer.kind='note' AND answer.seq>i.source_event
 AND CASE WHEN json_valid(answer.payload) THEN answer.payload->>'$.operator_answer.Answer' END=i.body
 AND (SELECT COUNT(*) FROM task_inputs same WHERE same.source_run=i.source_run
 AND same.kind='tell' AND same.body=i.body AND same.source_event<answer.seq)=1
 AND instr(p.text,char(10)||'답: '||i.body||char(10)||'worktree는 그대로다.')>0)
 WHERE source_event IS NOT NULL AND delivered_run IS NULL`,
	} {
		if _, err := tx.ExecContext(ctx, query); err != nil {
			return fmt.Errorf("fill task input positions: %w", err)
		}
	}
	return nil
}
