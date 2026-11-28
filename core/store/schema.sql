CREATE TABLE IF NOT EXISTS goals (
  id TEXT PRIMARY KEY, title TEXT NOT NULL, spec TEXT NOT NULL,
  summary TEXT NOT NULL DEFAULT '',
  defect_of TEXT NOT NULL DEFAULT '',
  related_goals TEXT NOT NULL DEFAULT '[]',
  stopped INTEGER NOT NULL DEFAULT 0,
  compare INTEGER NOT NULL DEFAULT 0 CHECK (compare IN (0,1)),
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
  CHECK ((seq > 0 AND id = 'G-' || seq) OR (seq IN (-1,-2,-3,-4,-5) AND id = CAST(seq AS TEXT) AND compare = 0)));
CREATE TABLE IF NOT EXISTS tasks (
  goal_id TEXT NOT NULL REFERENCES goals(id), id TEXT NOT NULL UNIQUE,
  title TEXT NOT NULL, spec TEXT NOT NULL,
  touches TEXT NOT NULL DEFAULT '[]',
  allowed TEXT NOT NULL DEFAULT '[]',
  checks TEXT NOT NULL DEFAULT '[]',
  brief TEXT NOT NULL DEFAULT '',
  compare TEXT NOT NULL DEFAULT '',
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
  CHECK ((seq > 0 AND id = 'T-' || seq AND substr(goal_id,1,2) = 'G-') OR (seq IN (-1,-2,-3,-4,-5) AND id = CAST(seq AS TEXT) AND goal_id = id AND goal_review = 0)));
CREATE TABLE IF NOT EXISTS task_claims (
  goal_id TEXT NOT NULL, task_id TEXT NOT NULL, path TEXT NOT NULL,
  restart_attempt INTEGER NOT NULL DEFAULT 0,
  at TEXT NOT NULL,
  PRIMARY KEY (goal_id, task_id, path),
  FOREIGN KEY (goal_id, task_id) REFERENCES tasks(goal_id, id));
CREATE TABLE IF NOT EXISTS task_edges (
  goal_id TEXT NOT NULL, from_goal TEXT NOT NULL, from_task TEXT NOT NULL, to_task TEXT NOT NULL,
  PRIMARY KEY (goal_id, from_goal, from_task, to_task),
  FOREIGN KEY (from_goal, from_task) REFERENCES tasks(goal_id, id),
  FOREIGN KEY (goal_id, to_task) REFERENCES tasks(goal_id, id));
CREATE TABLE IF NOT EXISTS runs (
  id INTEGER PRIMARY KEY AUTOINCREMENT, goal_id TEXT NOT NULL, task_id TEXT NOT NULL,
  attempt INTEGER NOT NULL, round INTEGER NOT NULL,
  stage TEXT NOT NULL CHECK (stage IN ('prepare','implement','capture','gate','review','merge','curate','goal_review','design','retro','design_review','check','wiki','grade','advisor')),
  status TEXT NOT NULL CHECK (status IN ('running','succeeded','failed','interrupted')),
  failure TEXT, started_at TEXT NOT NULL, finished_at TEXT,
  worktree TEXT, base_commit TEXT, candidate_commit TEXT, merged_commit TEXT,
  result TEXT,
  progress TEXT,
  model TEXT NOT NULL DEFAULT '',
  parent_run INTEGER,
  FOREIGN KEY (goal_id, task_id) REFERENCES tasks(goal_id, id));
CREATE TABLE IF NOT EXISTS events (
  seq INTEGER PRIMARY KEY AUTOINCREMENT, run_id INTEGER NOT NULL REFERENCES runs(id),
  at TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('model_request','model_response','tool_call','tool_result','note')),
  payload TEXT NOT NULL);
-- 호출 1건 = 1행. NULL = provider가 주지 않음(Known=false) 또는 해당 없음.
CREATE TABLE IF NOT EXISTS usage (
  id INTEGER PRIMARY KEY,
  at TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('response','tried','refresh','judge')),
  run_id INTEGER REFERENCES runs(id),
  owner_run INTEGER REFERENCES runs(id),
  goal_id TEXT, task_id TEXT,
  stage TEXT NOT NULL,
  provider TEXT, account TEXT, model TEXT, effort TEXT, tier TEXT, status TEXT,
  input INTEGER, cached_input INTEGER, output INTEGER,
  cache_write_5m INTEGER, cache_write_1h INTEGER,
  cache_result TEXT,
  cache_kept INTEGER NOT NULL DEFAULT 0 CHECK (cache_kept IN (0,1)),
  prev_input INTEGER,
  estimated_usd REAL CHECK (estimated_usd >= 0),
  CHECK ((run_id IS NULL) = (owner_run IS NULL)),
  CHECK ((goal_id IS NULL) = (task_id IS NULL)),
  CHECK (kind = 'judge' OR run_id IS NOT NULL),
  CHECK (run_id IS NULL OR (goal_id IS NOT NULL AND task_id IS NOT NULL)));
CREATE INDEX IF NOT EXISTS usage_at ON usage(at);
CREATE INDEX IF NOT EXISTS usage_run ON usage(run_id);
CREATE INDEX IF NOT EXISTS usage_task ON usage(goal_id, task_id);
CREATE INDEX IF NOT EXISTS usage_judge_at ON usage(at) WHERE kind = 'judge';
-- D 번호 = decisions.id. 구현자 판단 응답은 events note가 아니라 이 표의 행이다.
CREATE TABLE IF NOT EXISTS decisions (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  run_id INTEGER NOT NULL REFERENCES runs(id),
  goal_id TEXT NOT NULL, task_id TEXT NOT NULL,
  call_id TEXT NOT NULL, situation TEXT NOT NULL, choice TEXT NOT NULL, reason TEXT NOT NULL,
  paths TEXT NOT NULL DEFAULT '[]',
  source_decision INTEGER REFERENCES decisions(id),
  source_input INTEGER REFERENCES task_inputs(id),
  at TEXT NOT NULL,
  UNIQUE (run_id, call_id),
  FOREIGN KEY (goal_id, task_id) REFERENCES tasks(goal_id, id));
CREATE INDEX IF NOT EXISTS decisions_task ON decisions(goal_id, task_id, id);
CREATE TABLE IF NOT EXISTS advisor_questions (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  run_id INTEGER NOT NULL REFERENCES runs(id),
  call_id TEXT NOT NULL, question TEXT NOT NULL, context TEXT NOT NULL DEFAULT '',
  source_decision INTEGER REFERENCES decisions(id),
  at TEXT NOT NULL,
  UNIQUE (run_id, call_id));
-- advisor 자식 run 1개 = 1행. 결과는 runs.result.
CREATE TABLE IF NOT EXISTS advisor_requests (
  run_id INTEGER PRIMARY KEY REFERENCES runs(id),
  decision_id INTEGER REFERENCES decisions(id),
  question_id INTEGER REFERENCES advisor_questions(id),
  advice_run INTEGER REFERENCES runs(id),
  CHECK ((decision_id IS NOT NULL) + (question_id IS NOT NULL) + (advice_run IS NOT NULL) = 1));
CREATE INDEX IF NOT EXISTS advisor_requests_decision ON advisor_requests(decision_id);
CREATE INDEX IF NOT EXISTS advisor_requests_question ON advisor_requests(question_id);
CREATE TABLE IF NOT EXISTS human_questions (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  advisor_run INTEGER NOT NULL UNIQUE REFERENCES runs(id),
  goal_id TEXT NOT NULL, task_id TEXT NOT NULL,
  summary TEXT NOT NULL, instruction TEXT NOT NULL, reason TEXT NOT NULL,
  category TEXT NOT NULL DEFAULT '',
  at TEXT NOT NULL,
  FOREIGN KEY (goal_id, task_id) REFERENCES tasks(goal_id, id));
CREATE INDEX IF NOT EXISTS human_questions_task ON human_questions(goal_id, task_id, id);
CREATE TABLE IF NOT EXISTS task_inputs (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  goal_id TEXT NOT NULL, task_id TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('tell','advisor_answer','redirect','human_answer')),
  body TEXT NOT NULL, created_at TEXT NOT NULL,
  source_turn INTEGER, -- 방 삭제 뒤에도 남는 턴 신원. design_turns.id는 AUTOINCREMENT이므로 FK 없음.
  source_decision INTEGER REFERENCES decisions(id),
  source_question INTEGER REFERENCES human_questions(id),
  source_run INTEGER REFERENCES runs(id),
  delivered_run INTEGER REFERENCES runs(id),
  FOREIGN KEY (goal_id, task_id) REFERENCES tasks(goal_id, id));
CREATE INDEX IF NOT EXISTS task_inputs_task ON task_inputs(goal_id, task_id, id);
CREATE UNIQUE INDEX IF NOT EXISTS task_inputs_answer ON task_inputs(source_question) WHERE kind = 'human_answer';
CREATE UNIQUE INDEX IF NOT EXISTS task_inputs_advisor ON task_inputs(source_run) WHERE kind IN ('advisor_answer','redirect');
CREATE TABLE IF NOT EXISTS answer_waits (
  question_id INTEGER PRIMARY KEY REFERENCES human_questions(id),
  run_id INTEGER NOT NULL REFERENCES runs(id),
  started_at TEXT NOT NULL, deadline TEXT NOT NULL CHECK (deadline > started_at),
  ended_at TEXT);
CREATE TABLE IF NOT EXISTS attempt_advice (
  run_id INTEGER PRIMARY KEY REFERENCES runs(id),
  definition_hash TEXT NOT NULL,
  command_generation INTEGER NOT NULL CHECK (command_generation >= 0),
  at TEXT NOT NULL,
  applied_decision INTEGER REFERENCES decisions(id) DEFERRABLE INITIALLY DEFERRED,
  applied_verdict TEXT CHECK (applied_verdict IN ('continue','split')),
  applied_at TEXT,
  CHECK ((applied_verdict IS NULL) = (applied_at IS NULL) AND (applied_decision IS NULL) = (applied_verdict IS NOT 'split')));
CREATE TABLE IF NOT EXISTS quotas (
  provider TEXT PRIMARY KEY, observed_at TEXT,
  plan TEXT NOT NULL DEFAULT '', credits TEXT NOT NULL DEFAULT '',
  windows TEXT NOT NULL DEFAULT '[]', error TEXT NOT NULL DEFAULT '', error_at TEXT,
  credit_state TEXT NOT NULL DEFAULT '');
CREATE TABLE IF NOT EXISTS quota_observations (
  seq INTEGER PRIMARY KEY AUTOINCREMENT, account_key TEXT NOT NULL, at TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('merge','replace','error')),
  windows TEXT NOT NULL DEFAULT '[]', plan TEXT NOT NULL DEFAULT '',
  credits TEXT NOT NULL DEFAULT '', credit_state TEXT NOT NULL DEFAULT '',
  error TEXT NOT NULL DEFAULT '');
CREATE INDEX IF NOT EXISTS quota_observations_account_at ON quota_observations(account_key,at,seq);
CREATE TABLE IF NOT EXISTS chat_marks (
  key TEXT PRIMARY KEY, goal_id TEXT, task_id TEXT, at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS run_control (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  auto_start INTEGER NOT NULL DEFAULT 0 CHECK (auto_start IN (0,1)),
  command_generation INTEGER NOT NULL DEFAULT 0 CHECK (command_generation >= 0));
INSERT OR IGNORE INTO run_control(id) VALUES(1);
CREATE TABLE IF NOT EXISTS landing_check_cancels (
  request_seq INTEGER PRIMARY KEY REFERENCES events(seq),
  goal_id TEXT NOT NULL REFERENCES goals(id),
  at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS design_chats (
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
  mode TEXT NOT NULL DEFAULT 'sandbox',
  folders TEXT NOT NULL DEFAULT '[]',
  checkpoint TEXT NOT NULL DEFAULT '',
  checkpoint_tainted INTEGER NOT NULL DEFAULT 0,
  context_version INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS design_drafts (
  chat_id INTEGER NOT NULL REFERENCES design_chats(id),
  id TEXT NOT NULL,
  seq INTEGER NOT NULL,
  title TEXT NOT NULL,
  revision INTEGER NOT NULL,
  body TEXT NOT NULL,
  goal_id TEXT REFERENCES goals(id),
  registered_at TEXT,
  registered_run INTEGER REFERENCES runs(id),
  updated_at TEXT NOT NULL,
  PRIMARY KEY (chat_id, id),
  UNIQUE (chat_id, seq),
  CHECK (seq > 0 AND id = 'D-' || seq));
CREATE TABLE IF NOT EXISTS design_turns (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  chat_id INTEGER NOT NULL REFERENCES design_chats(id),
  kind TEXT NOT NULL DEFAULT '',
  delivery TEXT NOT NULL DEFAULT 'ready',
  request_id TEXT NOT NULL DEFAULT '',
  request_hash TEXT NOT NULL DEFAULT '',
  accepts_choices INTEGER NOT NULL DEFAULT 0,
  edit_version INTEGER NOT NULL DEFAULT 0,
  previous_turn_id INTEGER,
  source_turn_id INTEGER,
  task_question_seq INTEGER REFERENCES human_questions(id),
  decision TEXT,
  answers TEXT,
  choice_closed_at TEXT,
  text TEXT NOT NULL,
  created_at TEXT NOT NULL,
  run_id INTEGER,
  answer TEXT,
  notice TEXT NOT NULL DEFAULT '',
  answered_at TEXT,
  model TEXT NOT NULL DEFAULT '',
  answered_model TEXT NOT NULL DEFAULT '',
  context_used INTEGER NOT NULL DEFAULT 0,
  context_window INTEGER NOT NULL DEFAULT 0,
  compacted_at TEXT,
  error TEXT NOT NULL DEFAULT '',
  unread INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS design_attachments (
  id INTEGER PRIMARY KEY,
  turn_id INTEGER NOT NULL REFERENCES design_turns(id),
  name TEXT NOT NULL,
  mime TEXT NOT NULL,
  size INTEGER NOT NULL,
  data BLOB NOT NULL);
CREATE INDEX IF NOT EXISTS runs_task ON runs(goal_id, task_id);
CREATE INDEX IF NOT EXISTS runs_parent ON runs(parent_run);
CREATE INDEX IF NOT EXISTS events_run_kind ON events(run_id, kind);
CREATE INDEX IF NOT EXISTS events_kind ON events(kind);
CREATE INDEX IF NOT EXISTS events_failure_choices ON events(kind,seq)
  WHERE kind='note' AND CASE WHEN json_valid(payload) THEN json_type(payload,'$.failure_choice')='object' ELSE 0 END;
CREATE INDEX IF NOT EXISTS events_check_requests ON events(kind,seq,run_id,json_extract(payload,'$.landing_check_request'))
  WHERE kind='note' AND CASE WHEN json_valid(payload) THEN json_type(payload,'$.landing_check_request')='text' ELSE 0 END;
CREATE INDEX IF NOT EXISTS events_check_results ON events(kind,json_extract(payload,'$.landing_check'),json_extract(payload,'$.request'),run_id)
  WHERE kind='note' AND CASE WHEN json_valid(payload) THEN
  json_extract(payload,'$.request') IS NOT NULL AND json_extract(payload,'$.landing_check') IS NOT NULL ELSE 0 END;
CREATE UNIQUE INDEX IF NOT EXISTS goals_seq ON goals(seq);
CREATE UNIQUE INDEX IF NOT EXISTS tasks_seq ON tasks(seq);
CREATE UNIQUE INDEX IF NOT EXISTS tasks_goal_review ON tasks(goal_id) WHERE goal_review = 1;
CREATE INDEX IF NOT EXISTS design_turns_chat ON design_turns(chat_id);
CREATE INDEX IF NOT EXISTS design_attachments_turn ON design_attachments(turn_id);
CREATE UNIQUE INDEX IF NOT EXISTS design_request_id ON design_turns(request_id) WHERE request_id<>'';
CREATE UNIQUE INDEX IF NOT EXISTS design_answer_source ON design_turns(source_turn_id) WHERE kind='answer';
CREATE UNIQUE INDEX IF NOT EXISTS goal_room ON design_chats(goal_id) WHERE goal_id IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS task_chat_question ON design_turns(task_question_seq) WHERE task_question_seq IS NOT NULL;
-- Any update that completes an unfinished turn records the transition once, instead of at every writer.
CREATE TRIGGER IF NOT EXISTS design_turn_unread AFTER UPDATE OF answer,notice,error ON design_turns WHEN COALESCE(OLD.answer,'')='' AND OLD.notice='' AND OLD.error='' AND (COALESCE(NEW.answer,'')<>'' OR NEW.notice<>'' OR NEW.error<>'') AND NEW.delivery<>'steered' BEGIN UPDATE design_turns SET unread=1 WHERE id=NEW.id; END;
CREATE TRIGGER IF NOT EXISTS design_draft_register_once BEFORE UPDATE OF registered_run ON design_drafts WHEN OLD.registered_run IS NOT NULL AND NEW.registered_run IS NOT OLD.registered_run AND (SELECT json_extract(result,'$.revision') FROM runs WHERE id=NEW.registered_run) IS (SELECT json_extract(result,'$.revision') FROM runs WHERE id=OLD.registered_run) BEGIN SELECT RAISE(ABORT,'design draft revision already registered'); END;
-- Selection writers may predate pause reasons, including an already open connection.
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
CREATE TRIGGER IF NOT EXISTS goal_room_delete BEFORE DELETE ON design_chats WHEN EXISTS(
  SELECT 1 FROM tasks task WHERE task.goal_id=OLD.goal_id AND task.status<>'done'
  AND NOT (task.status='blocked' AND substr(COALESCE(task.blocked_reason,''),1,8)='closed: '))
  BEGIN SELECT RAISE(ABORT,'goal room belongs to a goal with unfinished tasks'); END;
-- Both direct transfer and plain INSERT validate the same facts, including
-- target provenance; request text and deletion marks cannot establish it.
CREATE TRIGGER IF NOT EXISTS chat_marks_validate BEFORE INSERT ON chat_marks BEGIN
 SELECT CASE WHEN NOT EXISTS(WITH source AS (SELECT NEW.key AS key, NEW.goal_id AS goal_id, NEW.task_id AS task_id, NEW.at AS at), valid AS (WITH parts AS (
 SELECT *, '[' || replace(json_quote(key), ':', '","') || ']' AS tokens FROM source
), fields AS (
 SELECT *, json_array_length(tokens) AS n, json_extract(tokens,'$[0]') AS kind,
 json_extract(tokens,'$[1]') AS a, json_extract(tokens,'$[2]') AS b,
 json_extract(tokens,'$[3]') AS c, json_extract(tokens,'$[4]') AS d FROM parts
)
SELECT key,goal_id,task_id,at FROM fields WHERE
 (kind IN ('handover-chat','handover-told') AND n=2 AND CAST(CAST(a AS INTEGER) AS TEXT)=a AND CAST(a AS INTEGER)>0)
 OR (kind IN ('newchat','delivery') AND n=3 AND CAST(CAST(a AS INTEGER) AS TEXT)=a AND CAST(a AS INTEGER)>0 AND CAST(CAST(b AS INTEGER) AS TEXT)=b AND CAST(b AS INTEGER)>0)
 OR (kind='forward' AND n=5 AND a<>'' AND d<>'' AND CAST(CAST(b AS INTEGER) AS TEXT)=b AND CAST(b AS INTEGER)>0 AND CAST(CAST(c AS INTEGER) AS TEXT)=c AND CAST(c AS INTEGER)>0)
 OR (kind='handover' AND n=3 AND instr(a,'/')>2 AND instr(a,'/')<length(a)-1
  AND substr(a,1,2)='G-' AND CAST(CAST(substr(a,3,instr(a,'/')-3) AS INTEGER) AS TEXT)=substr(a,3,instr(a,'/')-3) AND CAST(substr(a,3,instr(a,'/')-3) AS INTEGER)>0
  AND substr(a,instr(a,'/')+1,2)='T-' AND CAST(CAST(substr(a,instr(a,'/')+3) AS INTEGER) AS TEXT)=substr(a,instr(a,'/')+3) AND CAST(substr(a,instr(a,'/')+3) AS INTEGER)>0
  AND CAST(CAST(b AS INTEGER) AS TEXT)=b AND CAST(b AS INTEGER)>0)) SELECT 1 FROM valid)
 THEN RAISE(ABORT,'invalid chat mark') END; END;
-- All five reserved internal roles are seeded with negative seq so user Goals and Tasks start at 1.
INSERT OR IGNORE INTO goals(id,title,spec,seq,created_at) VALUES
 ('-1','Design chats','Reserved for design runs',-1,strftime('%Y-%m-%dT%H:%M:%SZ','now')),
 ('-2','Retrospectives','Reserved for retro runs',-2,strftime('%Y-%m-%dT%H:%M:%SZ','now')),
 ('-3','Delegate lanes','Reserved for lane runs',-3,strftime('%Y-%m-%dT%H:%M:%SZ','now')),
 ('-4','Landing checks','Reserved for landing checks',-4,strftime('%Y-%m-%dT%H:%M:%SZ','now')),
 ('-5','Project wiki','Reserved for wiki runs',-5,strftime('%Y-%m-%dT%H:%M:%SZ','now'));
INSERT OR IGNORE INTO tasks(goal_id,id,title,spec,status,blocked_reason,seq,created_at,updated_at) VALUES
 ('-1','-1','Design chats','Reserved for design runs','blocked','closed: reserved for design runs',-1,strftime('%Y-%m-%dT%H:%M:%SZ','now'),strftime('%Y-%m-%dT%H:%M:%SZ','now')),
 ('-2','-2','Retrospectives','Reserved for retro runs','blocked','closed: reserved for retro runs',-2,strftime('%Y-%m-%dT%H:%M:%SZ','now'),strftime('%Y-%m-%dT%H:%M:%SZ','now')),
 ('-3','-3','Delegate lanes','Reserved for lane runs','blocked','closed: reserved for lane runs',-3,strftime('%Y-%m-%dT%H:%M:%SZ','now'),strftime('%Y-%m-%dT%H:%M:%SZ','now')),
 ('-4','-4','Landing checks','Reserved for landing checks','blocked','closed: reserved for landing checks',-4,strftime('%Y-%m-%dT%H:%M:%SZ','now'),strftime('%Y-%m-%dT%H:%M:%SZ','now')),
 ('-5','-5','Project wiki','Reserved for wiki runs','blocked','closed: reserved for wiki runs',-5,strftime('%Y-%m-%dT%H:%M:%SZ','now'),strftime('%Y-%m-%dT%H:%M:%SZ','now'));
PRAGMA user_version = 4;
