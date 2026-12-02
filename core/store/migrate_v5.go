package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

func migrateV5(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, cleanupV4); err != nil {
		return fmt.Errorf("remove retired v4 data: %w", err)
	}
	for _, table := range v5Tables {
		if err := rebuildTable(ctx, tx, table.name, table.ddl, strings.Fields(table.columns)); err != nil {
			return fmt.Errorf("rebuild %s: %w", table.name, err)
		}
	}
	_, err := tx.ExecContext(ctx, v5RebuiltObjects)
	return err
}

// Freeze each step's destination DDL; future steps must not change the v4 -> v5 contract.
var v5Tables = []struct{ name, columns, ddl string }{
	{"goals", "id title spec summary defect_of related_goals stopped priority first_request_order design issue seq created_at wiki_request wiki_failures issue_card issue_closed", `CREATE TABLE __migrate_goals (
  id TEXT PRIMARY KEY, title TEXT NOT NULL, spec TEXT NOT NULL,
  summary TEXT NOT NULL DEFAULT '',
  defect_of TEXT NOT NULL DEFAULT '',
  related_goals TEXT NOT NULL DEFAULT '[]',
  stopped INTEGER NOT NULL DEFAULT 0,
  priority INTEGER NOT NULL DEFAULT 0 CHECK (priority >= 0),
  first_request_order INTEGER NOT NULL DEFAULT 0 CHECK (first_request_order >= 0),
  design TEXT NOT NULL DEFAULT '',
  issue INTEGER NOT NULL DEFAULT 0,
  seq INTEGER NOT NULL UNIQUE,
  created_at TEXT NOT NULL,
  wiki_request INTEGER NOT NULL DEFAULT 0,
  wiki_failures INTEGER NOT NULL DEFAULT 0,
  issue_card TEXT NOT NULL DEFAULT '',
  issue_closed INTEGER NOT NULL DEFAULT 0 CHECK (issue_closed IN (-1,0,1)),
  CHECK ((seq > 0 AND id = 'G-' || seq) OR (seq IN (-1,-3,-5) AND id = CAST(seq AS TEXT))));`},
	{"tasks", "goal_id id title spec touches allowed checks brief reverts goal_review execution_selected command_generation status attempt pause_reason blocked_reason merged_commit seq created_at updated_at issue_noted", `CREATE TABLE __migrate_tasks (
  goal_id TEXT NOT NULL REFERENCES goals(id), id TEXT NOT NULL UNIQUE,
  title TEXT NOT NULL, spec TEXT NOT NULL,
  touches TEXT NOT NULL DEFAULT '[]',
  allowed TEXT NOT NULL DEFAULT '[]',
  checks TEXT NOT NULL DEFAULT '[]',
  brief TEXT NOT NULL DEFAULT '',
  reverts TEXT NOT NULL DEFAULT '',
  goal_review INTEGER NOT NULL DEFAULT 0 CHECK (goal_review IN (0,1)),
  execution_selected INTEGER NOT NULL DEFAULT 0 CHECK (execution_selected IN (0,1)),
  command_generation INTEGER NOT NULL DEFAULT 0 CHECK (command_generation >= 0),
  status TEXT NOT NULL CHECK (status IN ('pending','ready','running','done','blocked','paused')),
  attempt INTEGER NOT NULL DEFAULT 0,
  pause_reason TEXT NOT NULL DEFAULT '' CHECK (pause_reason IN ('','user_stop','answer_wait')),
  blocked_reason TEXT, merged_commit TEXT,
  seq INTEGER NOT NULL UNIQUE,
  created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
  issue_noted INTEGER NOT NULL DEFAULT 0 CHECK (issue_noted IN (0,1)),
  PRIMARY KEY (goal_id, id),
  CHECK ((seq > 0 AND id = 'T-' || seq AND substr(goal_id,1,2) = 'G-') OR (seq IN (-1,-3,-5) AND id = CAST(seq AS TEXT) AND goal_id = id AND goal_review = 0)));`},
	{"runs", "id goal_id task_id attempt round stage status failure started_at finished_at worktree base_commit candidate_commit merged_commit result progress model parent_run", `CREATE TABLE __migrate_runs (
  id INTEGER PRIMARY KEY AUTOINCREMENT, goal_id TEXT NOT NULL, task_id TEXT NOT NULL,
  attempt INTEGER NOT NULL, round INTEGER NOT NULL,
  stage TEXT NOT NULL CHECK (stage IN ('prepare','implement','capture','gate','review','merge','goal_review','design','design_review','wiki','advisor')),
  status TEXT NOT NULL CHECK (status IN ('running','succeeded','failed','interrupted')),
  failure TEXT, started_at TEXT NOT NULL, finished_at TEXT,
  worktree TEXT, base_commit TEXT, candidate_commit TEXT, merged_commit TEXT,
  result TEXT,
  progress TEXT,
  model TEXT NOT NULL DEFAULT '',
  parent_run INTEGER,
  FOREIGN KEY (goal_id, task_id) REFERENCES tasks(goal_id, id));`},
	{"usage", "id at kind run_id owner_run goal_id task_id stage provider account model effort tier status input cached_input output cache_write_5m cache_write_1h cache_result prev_input estimated_usd", `CREATE TABLE __migrate_usage (
  id INTEGER PRIMARY KEY,
  at TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('response','tried','judge')),
  run_id INTEGER REFERENCES runs(id),
  owner_run INTEGER REFERENCES runs(id),
  goal_id TEXT, task_id TEXT,
  stage TEXT NOT NULL,
  provider TEXT, account TEXT, model TEXT, effort TEXT, tier TEXT, status TEXT,
  input INTEGER, cached_input INTEGER, output INTEGER,
  cache_write_5m INTEGER, cache_write_1h INTEGER,
  cache_result TEXT,
  prev_input INTEGER,
  estimated_usd REAL CHECK (estimated_usd >= 0),
  CHECK ((run_id IS NULL) = (owner_run IS NULL)),
  CHECK ((goal_id IS NULL) = (task_id IS NULL)),
  CHECK (kind = 'judge' OR run_id IS NOT NULL),
  CHECK (run_id IS NULL OR (goal_id IS NOT NULL AND task_id IS NOT NULL)));`},
	{"design_chats", "id model kind title draft draft_id draft_revision goal_id registered_at registering_revision last_design_turn_id queue_paused registering_turn_id checkpoint context_version created_at updated_at", `CREATE TABLE __migrate_design_chats (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  model TEXT NOT NULL DEFAULT '',
  kind TEXT NOT NULL DEFAULT '',
  title TEXT NOT NULL,
  draft TEXT NOT NULL DEFAULT '',
  draft_id TEXT NOT NULL DEFAULT '',
  draft_revision INTEGER NOT NULL DEFAULT 0,
  goal_id TEXT,
  registered_at TEXT,
  registering_revision INTEGER,
  last_design_turn_id INTEGER,
  queue_paused INTEGER NOT NULL DEFAULT 0,
  registering_turn_id INTEGER,
  checkpoint TEXT NOT NULL DEFAULT '',
  context_version INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL);`},
}

const cleanupV4 = `
DROP INDEX IF EXISTS events_check_requests;
DROP INDEX IF EXISTS events_check_results;
DROP TABLE IF EXISTS landing_check_cancels;
-- Cross-table triggers otherwise make ALTER TABLE fail while their targets are rebuilt.
DROP TRIGGER IF EXISTS design_draft_register_once;
DROP TRIGGER IF EXISTS goal_room_delete;
CREATE TEMP TABLE __v4_runs AS SELECT id FROM runs WHERE stage IN ('curate','retro','check','grade') OR goal_id IN ('-2','-4');
CREATE TEMP TABLE __v4_decisions AS SELECT id FROM decisions WHERE run_id IN __v4_runs OR goal_id IN ('-2','-4');
CREATE TEMP TABLE __v4_questions AS SELECT id FROM advisor_questions WHERE run_id IN __v4_runs;
CREATE TEMP TABLE __v4_humans AS SELECT id FROM human_questions WHERE advisor_run IN __v4_runs OR goal_id IN ('-2','-4');
CREATE TEMP TABLE __v4_inputs AS SELECT id FROM task_inputs WHERE goal_id IN ('-2','-4')
 OR source_run IN __v4_runs OR delivered_run IN __v4_runs OR source_decision IN __v4_decisions OR source_question IN __v4_humans;
DELETE FROM usage WHERE kind='refresh' OR run_id IN __v4_runs OR owner_run IN __v4_runs OR goal_id IN ('-2','-4');
DELETE FROM events WHERE run_id IN __v4_runs;
DELETE FROM advisor_requests WHERE run_id IN __v4_runs OR advice_run IN __v4_runs OR decision_id IN __v4_decisions OR question_id IN __v4_questions;
DELETE FROM answer_waits WHERE run_id IN __v4_runs OR question_id IN __v4_humans;
DELETE FROM attempt_advice WHERE run_id IN __v4_runs;
UPDATE attempt_advice SET applied_decision=NULL, applied_verdict=NULL, applied_at=NULL WHERE applied_decision IN __v4_decisions;
-- Keep surviving history and design artifacts; detach optional provenance that is being removed.
UPDATE decisions SET source_decision=NULL WHERE source_decision IN __v4_decisions;
UPDATE decisions SET source_input=NULL WHERE source_input IN __v4_inputs;
UPDATE advisor_questions SET source_decision=NULL WHERE source_decision IN __v4_decisions;
UPDATE design_turns SET task_question_seq=NULL WHERE task_question_seq IN __v4_humans;
UPDATE design_drafts SET registered_run=NULL WHERE registered_run IN __v4_runs;
UPDATE design_drafts SET goal_id=NULL WHERE goal_id IN ('-2','-4');
DELETE FROM task_inputs WHERE id IN __v4_inputs;
DELETE FROM human_questions WHERE id IN __v4_humans;
DELETE FROM advisor_questions WHERE id IN __v4_questions;
DELETE FROM decisions WHERE id IN __v4_decisions;
DELETE FROM runs WHERE id IN __v4_runs;
DELETE FROM task_claims WHERE goal_id IN ('-2','-4');
DELETE FROM task_edges WHERE goal_id IN ('-2','-4') OR from_goal IN ('-2','-4');
DELETE FROM tasks WHERE seq IN (-2,-4);
DELETE FROM goals WHERE seq IN (-2,-4);
DROP TABLE __v4_inputs;
DROP TABLE __v4_humans;
DROP TABLE __v4_questions;
DROP TABLE __v4_decisions;
DROP TABLE __v4_runs;
`

const v5RebuiltObjects = `
CREATE UNIQUE INDEX IF NOT EXISTS goals_seq ON goals(seq);
CREATE UNIQUE INDEX IF NOT EXISTS tasks_seq ON tasks(seq);
CREATE UNIQUE INDEX IF NOT EXISTS tasks_goal_review ON tasks(goal_id) WHERE goal_review = 1;
CREATE INDEX IF NOT EXISTS runs_task ON runs(goal_id, task_id);
CREATE INDEX IF NOT EXISTS runs_parent ON runs(parent_run);
CREATE INDEX IF NOT EXISTS usage_at ON usage(at);
CREATE INDEX IF NOT EXISTS usage_run ON usage(run_id);
CREATE INDEX IF NOT EXISTS usage_task ON usage(goal_id, task_id);
CREATE INDEX IF NOT EXISTS usage_judge_at ON usage(at) WHERE kind = 'judge';
CREATE UNIQUE INDEX IF NOT EXISTS goal_room ON design_chats(goal_id) WHERE goal_id IS NOT NULL;
CREATE TRIGGER IF NOT EXISTS task_pause_stop
 AFTER UPDATE OF execution_selected,command_generation ON tasks
 WHEN NEW.execution_selected=0 AND NEW.status='paused' AND NEW.pause_reason='answer_wait' BEGIN
 UPDATE tasks SET pause_reason='user_stop' WHERE goal_id=NEW.goal_id AND id=NEW.id;
 END;
CREATE TRIGGER IF NOT EXISTS task_pause_state
 AFTER UPDATE OF status ON tasks
 WHEN (NEW.status<>'paused' AND NEW.pause_reason<>'') OR (NEW.status='paused' AND NEW.pause_reason='') BEGIN
 UPDATE tasks SET pause_reason=CASE WHEN NEW.status='paused' THEN 'user_stop' ELSE '' END
 WHERE goal_id=NEW.goal_id AND id=NEW.id;
 END;
CREATE TRIGGER IF NOT EXISTS task_pause_insert AFTER INSERT ON tasks
 WHEN NEW.status='paused' AND NEW.pause_reason='' BEGIN
 UPDATE tasks SET pause_reason='user_stop' WHERE goal_id=NEW.goal_id AND id=NEW.id;
 END;
CREATE TRIGGER IF NOT EXISTS design_draft_register_once BEFORE UPDATE OF registered_run ON design_drafts WHEN OLD.registered_run IS NOT NULL AND NEW.registered_run IS NOT OLD.registered_run AND (SELECT json_extract(result,'$.revision') FROM runs WHERE id=NEW.registered_run) IS (SELECT json_extract(result,'$.revision') FROM runs WHERE id=OLD.registered_run) BEGIN SELECT RAISE(ABORT,'design draft revision already registered'); END;
CREATE TRIGGER IF NOT EXISTS goal_room_delete BEFORE DELETE ON design_chats WHEN EXISTS(
  SELECT 1 FROM tasks task WHERE task.goal_id=OLD.goal_id AND task.status<>'done'
  AND NOT (task.status='blocked' AND substr(COALESCE(task.blocked_reason,''),1,8)='closed: '))
  BEGIN SELECT RAISE(ABORT,'goal room belongs to a goal with unfinished tasks'); END;
`
