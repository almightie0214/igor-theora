CREATE TABLE IF NOT EXISTS goals (
  id TEXT PRIMARY KEY, title TEXT NOT NULL, spec TEXT NOT NULL,
  summary TEXT NOT NULL DEFAULT '',
  defect_of TEXT NOT NULL DEFAULT '',
  related_goals TEXT NOT NULL DEFAULT '[]',
  stopped INTEGER NOT NULL DEFAULT 0,
  priority INTEGER NOT NULL DEFAULT 0 CHECK (priority >= 0),
  first_request_order INTEGER NOT NULL DEFAULT 0 CHECK (first_request_order >= 0),
  design TEXT NOT NULL DEFAULT '',
  issue INTEGER NOT NULL DEFAULT 0,
  seq INTEGER,
  created_at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS tasks (
  goal_id TEXT NOT NULL REFERENCES goals(id), id TEXT NOT NULL,
  title TEXT NOT NULL, spec TEXT NOT NULL,
  touches TEXT NOT NULL DEFAULT '[]',
  allowed TEXT NOT NULL DEFAULT '[]',
  checks TEXT NOT NULL DEFAULT '[]',
  brief TEXT NOT NULL DEFAULT '',
  switch_on_merge INTEGER NOT NULL DEFAULT 0 CHECK (switch_on_merge IN (0,1)),
  compare TEXT NOT NULL DEFAULT '',
  reverts TEXT NOT NULL DEFAULT '',
  execution_selected INTEGER NOT NULL DEFAULT 0 CHECK (execution_selected IN (0,1)),
  command_generation INTEGER NOT NULL DEFAULT 0 CHECK (command_generation >= 0),
  status TEXT NOT NULL CHECK (status IN ('pending','ready','running','done','blocked','paused')),
  attempt INTEGER NOT NULL DEFAULT 0,
  pause_reason TEXT NOT NULL DEFAULT '' CHECK (pause_reason IN ('','user_stop','answer_wait')),
  blocked_reason TEXT, merged_commit TEXT,
  seq INTEGER,
  created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
  PRIMARY KEY (goal_id, id));
CREATE TABLE IF NOT EXISTS task_edges (
  goal_id TEXT NOT NULL, from_goal TEXT NOT NULL, from_task TEXT NOT NULL, to_task TEXT NOT NULL,
  PRIMARY KEY (goal_id, from_goal, from_task, to_task),
  FOREIGN KEY (from_goal, from_task) REFERENCES tasks(goal_id, id),
  FOREIGN KEY (goal_id, to_task) REFERENCES tasks(goal_id, id));
CREATE TABLE IF NOT EXISTS runs (
  id INTEGER PRIMARY KEY AUTOINCREMENT, goal_id TEXT NOT NULL, task_id TEXT NOT NULL,
  attempt INTEGER NOT NULL, round INTEGER NOT NULL,
  stage TEXT NOT NULL CHECK (stage IN ('prepare','implement','capture','gate','review','merge','maestro','release','brief','watch','land','curate','goal_review','design','retro','design_review','check','wiki','grade','advisor')),
  status TEXT NOT NULL CHECK (status IN ('running','succeeded','failed','interrupted')),
  failure TEXT, started_at TEXT NOT NULL, finished_at TEXT,
  worktree TEXT, base_commit TEXT, candidate_commit TEXT, merged_commit TEXT,
  input_tokens INTEGER NOT NULL DEFAULT 0, output_tokens INTEGER NOT NULL DEFAULT 0,
  cached_input_tokens INTEGER NOT NULL DEFAULT 0,
  result TEXT,
  progress TEXT,
  model TEXT NOT NULL DEFAULT '',
  cache TEXT,
  parent_run INTEGER,
  FOREIGN KEY (goal_id, task_id) REFERENCES tasks(goal_id, id));
CREATE TABLE IF NOT EXISTS events (
  seq INTEGER PRIMARY KEY AUTOINCREMENT, run_id INTEGER NOT NULL REFERENCES runs(id),
  at TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('model_request','model_response','tool_call','tool_result','note')),
  payload TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS task_inputs (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  goal_id TEXT NOT NULL, task_id TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('tell','advisor_answer','redirect','human_answer')),
  body TEXT NOT NULL, created_at TEXT NOT NULL,
  source_event INTEGER UNIQUE REFERENCES events(seq),
  source_decision INTEGER REFERENCES events(seq),
  source_question INTEGER REFERENCES events(seq),
  source_run INTEGER REFERENCES runs(id),
  delivered_run INTEGER REFERENCES runs(id),
  maestro_run INTEGER REFERENCES runs(id),
  FOREIGN KEY (goal_id, task_id) REFERENCES tasks(goal_id, id));
CREATE INDEX IF NOT EXISTS task_inputs_task ON task_inputs(goal_id, task_id, id);
CREATE TABLE IF NOT EXISTS model_usage (
  id TEXT PRIMARY KEY, responses INTEGER NOT NULL, input INTEGER NOT NULL,
  cached INTEGER NOT NULL, output INTEGER NOT NULL);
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
CREATE TABLE IF NOT EXISTS judge_usage (
  id INTEGER PRIMARY KEY AUTOINCREMENT, at TEXT NOT NULL,
  purpose TEXT NOT NULL CHECK (purpose IN ('relevant_files','curator','lessons','assistant_detect','assistant_review','memory')),
  goal_id TEXT NOT NULL, task_id TEXT NOT NULL, run_id INTEGER, model TEXT NOT NULL,
  requests INTEGER NOT NULL, input_tokens INTEGER NOT NULL, output_tokens INTEGER NOT NULL,
  error TEXT NOT NULL DEFAULT '',
  spend_key TEXT, spend_at TEXT, estimated_usd REAL,
  CHECK ((spend_key IS NULL AND spend_at IS NULL AND estimated_usd IS NULL)
  OR (spend_key IS NOT NULL AND spend_at IS NOT NULL AND estimated_usd IS NOT NULL
  AND length(trim(spend_key))>0 AND length(spend_at)>0
  AND estimated_usd>=0 AND estimated_usd<=1.7976931348623157e308)));
CREATE TABLE IF NOT EXISTS jev_spend (
  key TEXT PRIMARY KEY NOT NULL CHECK (length(trim(key))>0),
  kind TEXT NOT NULL CHECK (kind IN ('usage','import','warning')),
  at TEXT NOT NULL, source TEXT NOT NULL,
  input_tokens INTEGER NOT NULL CHECK (typeof(input_tokens)='integer' AND input_tokens>=0),
  estimated_usd REAL NOT NULL CHECK (estimated_usd>=0 AND estimated_usd<=1.7976931348623157e308),
  cap_usd REAL NOT NULL CHECK (cap_usd>=0 AND cap_usd<=1.7976931348623157e308),
  CHECK ((kind='warning' AND key='jev-warning:'||substr(at,1,7) AND source='' AND input_tokens=0 AND cap_usd>0)
    OR (kind IN ('usage','import') AND substr(key,1,12)<>'jev-warning:' AND length(trim(source))>0)));
CREATE INDEX IF NOT EXISTS jev_spend_month ON jev_spend(substr(at,1,7),kind);
CREATE TABLE IF NOT EXISTS run_control (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  auto_start INTEGER NOT NULL DEFAULT 0 CHECK (auto_start IN (0,1)),
  command_generation INTEGER NOT NULL DEFAULT 0 CHECK (command_generation >= 0),
  attempt_choices_active INTEGER NOT NULL DEFAULT 0 CHECK (attempt_choices_active IN (0,1)),
  task_inputs_active INTEGER NOT NULL DEFAULT 0 CHECK (task_inputs_active IN (0,1)));
INSERT OR IGNORE INTO run_control(id) VALUES(1);
CREATE TABLE IF NOT EXISTS design_chats (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  model TEXT NOT NULL DEFAULT '',
  kind TEXT NOT NULL DEFAULT '',
  title TEXT NOT NULL,
  draft TEXT NOT NULL DEFAULT '',
  draft_revision INTEGER NOT NULL DEFAULT 0,
  goal_id TEXT,
  task_goal_id TEXT NOT NULL DEFAULT '',
  task_id TEXT NOT NULL DEFAULT '',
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
  chat_id INTEGER NOT NULL,
  id TEXT NOT NULL,
  title TEXT NOT NULL,
  revision INTEGER NOT NULL,
  body TEXT NOT NULL,
  goal_id TEXT,
  registered_at TEXT,
  registered_run INTEGER,
  updated_at TEXT NOT NULL,
  PRIMARY KEY (chat_id, id));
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
  task_question_seq INTEGER REFERENCES events(seq),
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
CREATE INDEX IF NOT EXISTS events_kind_at_seq ON events(kind,at,seq);
CREATE INDEX IF NOT EXISTS events_model_cycles ON events(kind,seq)
  WHERE kind='note' AND CASE WHEN json_valid(payload) THEN json_type(payload,'$.model_cycle')='object' ELSE 0 END;
CREATE INDEX IF NOT EXISTS events_check_requests ON events(kind,seq,run_id,json_extract(payload,'$.landing_check_request'))
  WHERE kind='note' AND CASE WHEN json_valid(payload) THEN json_type(payload,'$.landing_check_request')='text' ELSE 0 END;
CREATE INDEX IF NOT EXISTS events_check_results ON events(kind,json_extract(payload,'$.landing_check'),json_extract(payload,'$.request'),run_id)
  WHERE kind='note' AND CASE WHEN json_valid(payload) THEN
  json_extract(payload,'$.request') IS NOT NULL AND json_extract(payload,'$.landing_check') IS NOT NULL ELSE 0 END;
CREATE UNIQUE INDEX IF NOT EXISTS goals_seq ON goals(seq);
CREATE UNIQUE INDEX IF NOT EXISTS tasks_seq ON tasks(seq);
CREATE UNIQUE INDEX IF NOT EXISTS design_request_id ON design_turns(request_id) WHERE request_id<>'';
CREATE UNIQUE INDEX IF NOT EXISTS design_answer_source ON design_turns(source_turn_id) WHERE kind='answer';
CREATE UNIQUE INDEX IF NOT EXISTS task_chat_task ON design_chats(task_goal_id,task_id) WHERE task_goal_id<>'' AND task_id<>'';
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
CREATE TRIGGER IF NOT EXISTS task_chat_delete BEFORE DELETE ON design_chats WHEN EXISTS(SELECT 1 FROM design_chats c WHERE c.id=OLD.id AND (c.task_goal_id<>'' OR c.task_id<>'') AND NOT EXISTS(
  SELECT 1 FROM tasks task WHERE task.goal_id=c.task_goal_id AND task.id=c.task_id
  AND (task.status='done' OR (task.status='blocked' AND substr(COALESCE(task.blocked_reason,''),1,8)='closed: ')))) BEGIN SELECT RAISE(ABORT,'task chat belongs to an unfinished task'); END;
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
 OR (kind='handover' AND n=3 AND instr(a,'/')>1 AND instr(a,'/')<length(a) AND instr(substr(a,instr(a,'/')+1),'/')=0 AND CAST(CAST(b AS INTEGER) AS TEXT)=b AND CAST(b AS INTEGER)>0)) SELECT 1 FROM valid)
 THEN RAISE(ABORT,'invalid chat mark') END; END;
CREATE TRIGGER IF NOT EXISTS task_inputs_add AFTER INSERT ON events
 WHEN NEW.kind='note' AND CASE WHEN json_valid(NEW.payload)
 THEN json_type(NEW.payload,'$.operator_message')='object' OR json_type(NEW.payload,'$.task_chat_answer')='object' END BEGIN
 INSERT INTO task_inputs(goal_id,task_id,kind,body,created_at,source_event,source_run,source_question)
 SELECT goal_id,task_id,CASE WHEN question IS NULL THEN 'tell' ELSE 'human_answer' END,
 COALESCE(json_extract(NEW.payload,'$.operator_message.text'),''),NEW.at,NEW.seq,NEW.run_id,question
 FROM (SELECT r.goal_id,r.task_id,CASE WHEN EXISTS(
 SELECT 1 FROM run_control WHERE id=1 AND task_inputs_active=1) THEN
 (WITH RECURSIVE target_task AS MATERIALIZED (SELECT r.goal_id,r.task_id), run_owners(id,goal_id,task_id,owner_id) AS (SELECT r.id,r.goal_id,r.task_id,r.id FROM target_task t
 CROSS JOIN runs r ON r.goal_id=t.goal_id AND r.task_id=t.task_id
 LEFT JOIN runs p ON p.id=r.parent_run WHERE p.id IS NULL
 UNION ALL
 SELECT r.id,p.goal_id,p.task_id,p.owner_id FROM run_owners p CROSS JOIN runs r ON r.parent_run=p.id
 ), attributed_runs AS (
 SELECT p.goal_id,p.task_id, r.id,r.parent_run,r.attempt,r.stage,r.status
 FROM run_owners p CROSS JOIN runs r ON r.id=p.id
 ) , execution_runs AS (
 SELECT a.* FROM attributed_runs a JOIN tasks t
 ON t.goal_id=a.goal_id AND t.id=a.task_id AND t.attempt=a.attempt
 WHERE a.parent_run IS NULL
 AND a.id>COALESCE((SELECT MAX(r.id) FROM runs r CROSS JOIN events e ON e.run_id=r.id AND e.kind='note'
 WHERE r.goal_id=a.goal_id AND r.task_id=a.task_id
 AND CASE WHEN json_valid(e.payload) THEN e.payload->>'$.operator_action.action' END IN ('retry','reopen')),0)
 AND NOT EXISTS(SELECT 1 FROM runs p WHERE p.goal_id=a.goal_id AND p.task_id=a.task_id
 AND p.attempt=a.attempt AND p.stage='prepare' AND p.id>a.id
 AND EXISTS(SELECT 1 FROM runs prior WHERE prior.goal_id=p.goal_id AND prior.task_id=p.task_id
 AND prior.attempt=p.attempt AND prior.id<p.id AND prior.stage<>'grade' AND prior.status<>'interrupted'
 AND NOT EXISTS(SELECT 1 FROM runs between_run WHERE between_run.goal_id=p.goal_id AND between_run.task_id=p.task_id
 AND between_run.attempt=p.attempt AND between_run.stage='prepare' AND between_run.id>prior.id AND between_run.id<p.id)))
 UNION ALL
 SELECT child.* FROM attributed_runs child JOIN execution_runs parent ON child.parent_run=parent.id
 ) , human_questions AS (
 SELECT q.seq,q.run_id,q.payload,q.at,child.goal_id,child.task_id,child.attempt
 FROM execution_runs child CROSS JOIN events q ON q.run_id=child.id AND q.kind='note'
 WHERE (child.stage='advisor' OR (child.stage IN ('implement','merge')
 AND CASE WHEN json_valid(q.payload) THEN q.payload->>'$.stored_question' END=1
 AND EXISTS(SELECT 1 FROM tasks t WHERE t.goal_id=child.goal_id AND t.id=child.task_id
 AND t.status<>'done' AND COALESCE(t.blocked_reason,'') NOT LIKE 'closed: %')))
 AND CASE WHEN json_valid(q.payload) THEN json_type(q.payload,'$.human_question') END='object'
 AND NOT EXISTS(SELECT 1 FROM task_inputs i WHERE i.goal_id=child.goal_id AND i.task_id=child.task_id
 AND i.kind='human_answer' AND i.source_question=q.seq)
 ) SELECT MIN(q.seq) FROM human_questions q) END AS question
 FROM (WITH RECURSIVE ancestors AS (
 SELECT id,goal_id,task_id,parent_run FROM runs WHERE id=NEW.run_id
 UNION ALL
 SELECT r.id,r.goal_id,r.task_id,r.parent_run FROM ancestors a CROSS JOIN runs r ON r.id=a.parent_run
 ) SELECT goal_id,task_id FROM ancestors a WHERE NOT EXISTS(SELECT 1 FROM runs p WHERE p.id=a.parent_run)) r)
 WHERE CASE WHEN json_valid(NEW.payload) THEN json_type(NEW.payload,'$.operator_message') END='object';
 INSERT INTO task_inputs(goal_id,task_id,kind,body,created_at,source_event,source_run,source_question)
	 SELECT c.task_goal_id,c.task_id,'human_answer',NEW.payload->>'$.task_chat_answer.text',NEW.at,NEW.seq,NEW.run_id,
	 NEW.payload->>'$.task_chat_answer.question' FROM design_chats c
	 WHERE c.id=NEW.payload->>'$.task_chat_answer.chat' AND c.task_goal_id<>'' AND c.task_id<>''
	 AND CASE WHEN json_valid(NEW.payload) THEN json_type(NEW.payload,'$.task_chat_answer') END='object'
	 AND EXISTS(SELECT 1 FROM run_control WHERE id=1 AND task_inputs_active=1)
	 AND (WITH RECURSIVE target_task AS MATERIALIZED (SELECT c.task_goal_id AS goal_id,c.task_id AS task_id), run_owners(id,goal_id,task_id,owner_id) AS (SELECT r.id,r.goal_id,r.task_id,r.id FROM target_task t
 CROSS JOIN runs r ON r.goal_id=t.goal_id AND r.task_id=t.task_id
 LEFT JOIN runs p ON p.id=r.parent_run WHERE p.id IS NULL
 UNION ALL
 SELECT r.id,p.goal_id,p.task_id,p.owner_id FROM run_owners p CROSS JOIN runs r ON r.parent_run=p.id
 ), attributed_runs AS (
 SELECT p.goal_id,p.task_id, r.id,r.parent_run,r.attempt,r.stage,r.status
 FROM run_owners p CROSS JOIN runs r ON r.id=p.id
 ) , execution_runs AS (
 SELECT a.* FROM attributed_runs a JOIN tasks t
 ON t.goal_id=a.goal_id AND t.id=a.task_id AND t.attempt=a.attempt
 WHERE a.parent_run IS NULL
 AND a.id>COALESCE((SELECT MAX(r.id) FROM runs r CROSS JOIN events e ON e.run_id=r.id AND e.kind='note'
 WHERE r.goal_id=a.goal_id AND r.task_id=a.task_id
 AND CASE WHEN json_valid(e.payload) THEN e.payload->>'$.operator_action.action' END IN ('retry','reopen')),0)
 AND NOT EXISTS(SELECT 1 FROM runs p WHERE p.goal_id=a.goal_id AND p.task_id=a.task_id
 AND p.attempt=a.attempt AND p.stage='prepare' AND p.id>a.id
 AND EXISTS(SELECT 1 FROM runs prior WHERE prior.goal_id=p.goal_id AND prior.task_id=p.task_id
 AND prior.attempt=p.attempt AND prior.id<p.id AND prior.stage<>'grade' AND prior.status<>'interrupted'
 AND NOT EXISTS(SELECT 1 FROM runs between_run WHERE between_run.goal_id=p.goal_id AND between_run.task_id=p.task_id
 AND between_run.attempt=p.attempt AND between_run.stage='prepare' AND between_run.id>prior.id AND between_run.id<p.id)))
 UNION ALL
 SELECT child.* FROM attributed_runs child JOIN execution_runs parent ON child.parent_run=parent.id
 ) , human_questions AS (
 SELECT q.seq,q.run_id,q.payload,q.at,child.goal_id,child.task_id,child.attempt
 FROM execution_runs child CROSS JOIN events q ON q.run_id=child.id AND q.kind='note'
 WHERE (child.stage='advisor' OR (child.stage IN ('implement','merge')
 AND CASE WHEN json_valid(q.payload) THEN q.payload->>'$.stored_question' END=1
 AND EXISTS(SELECT 1 FROM tasks t WHERE t.goal_id=child.goal_id AND t.id=child.task_id
 AND t.status<>'done' AND COALESCE(t.blocked_reason,'') NOT LIKE 'closed: %')))
 AND CASE WHEN json_valid(q.payload) THEN json_type(q.payload,'$.human_question') END='object'
 AND NOT EXISTS(SELECT 1 FROM task_inputs i WHERE i.goal_id=child.goal_id AND i.task_id=child.task_id
 AND i.kind='human_answer' AND i.source_question=q.seq)
 ) SELECT EXISTS(
	 SELECT 1 FROM human_questions q WHERE q.seq=NEW.payload->>'$.task_chat_answer.question'));
 END;
CREATE TRIGGER IF NOT EXISTS model_usage_add AFTER INSERT ON events
 WHEN NEW.kind IN ('model_response','note') BEGIN
 INSERT INTO model_usage(id,responses,input,cached,output)
 SELECT CASE WHEN COALESCE(json_extract(payload,'$.Model'),'')='' THEN '기록 전'
 ELSE COALESCE(json_extract(payload,'$.Provider'),'') || '/' || json_extract(payload,'$.Model') END,
 CASE WHEN COALESCE(json_extract(payload,'$.Model'),'')='' THEN 0 ELSE 1 END,
 COALESCE(json_extract(payload,'$.Usage.Input'),0),
 COALESCE(json_extract(payload,'$.Usage.CachedInput'),0),
 COALESCE(json_extract(payload,'$.Usage.Output'),0)
 FROM (
 SELECT NEW.payload AS payload WHERE NEW.kind='model_response'
 UNION ALL
 SELECT j.value FROM json_each(CASE WHEN json_type(NEW.payload,'$.Tried')='array' THEN json_extract(NEW.payload,'$.Tried') ELSE '[]' END) j
 WHERE NEW.kind='model_response'
 UNION ALL
 SELECT j.value FROM json_each(CASE WHEN json_type(NEW.payload,'$.provider_tried')='array' THEN json_extract(NEW.payload,'$.provider_tried') ELSE '[]' END) j
 WHERE NEW.kind='note'
 ) WHERE true ON CONFLICT(id) DO UPDATE SET
 responses=responses+excluded.responses, input=input+excluded.input,
 cached=cached+excluded.cached, output=output+excluded.output;
 END;
CREATE TRIGGER IF NOT EXISTS runs_cache_add AFTER INSERT ON events
WHEN NEW.kind='model_response' AND json_type(NEW.payload,'$.Cache')='object' BEGIN
 UPDATE runs SET cache=json_set(COALESCE(cache,'{}'),'$.'||json_quote(COALESCE(json_extract(NEW.payload,'$.Provider'),'')||'/'||COALESCE(json_extract(NEW.payload,'$.Model'),'')),json((
  SELECT json_group_object(key,total) FROM (
   SELECT key,SUM(value) AS total FROM (
    SELECT key,value FROM json_each(COALESCE(json_extract(cache,'$.'||json_quote(COALESCE(json_extract(NEW.payload,'$.Provider'),'')||'/'||COALESCE(json_extract(NEW.payload,'$.Model'),''))),'{}'))
    UNION ALL SELECT key,value FROM json_each(NEW.payload,'$.Cache.Add')
   ) GROUP BY key
  )
 ))) WHERE id=NEW.run_id AND json_type(NEW.payload,'$.Cache.Add')='object';
 UPDATE runs SET cache=json_set(COALESCE(cache,'{}'),
  '$.'||json_quote(COALESCE(json_extract(NEW.payload,'$.Provider'),'')||'/'||COALESCE(json_extract(NEW.payload,'$.Model'),''))||'.'||json_extract(NEW.payload,'$.Cache.Result'),COALESCE(json_extract(cache,'$.'||json_quote(COALESCE(json_extract(NEW.payload,'$.Provider'),'')||'/'||COALESCE(json_extract(NEW.payload,'$.Model'),''))||'.'||json_extract(NEW.payload,'$.Cache.Result')),0)+1)
 WHERE id=NEW.run_id AND COALESCE(json_extract(NEW.payload,'$.Cache.Result'),'')<>'';
 UPDATE runs SET cache=json_set(COALESCE(cache,'{}'),
  '$.'||json_quote(COALESCE(json_extract(NEW.payload,'$.Provider'),'')||'/'||COALESCE(json_extract(NEW.payload,'$.Model'),''))||'.follows',COALESCE(json_extract(cache,'$.'||json_quote(COALESCE(json_extract(NEW.payload,'$.Provider'),'')||'/'||COALESCE(json_extract(NEW.payload,'$.Model'),''))||'.follows'),0)+1)
 WHERE id=NEW.run_id AND json_type(NEW.payload,'$.Cache.Result')='text';
END;
-- Reserved storage is part of the schema; theora-check and theora-wiki stay lazily created.
INSERT OR IGNORE INTO goals(id,title,spec,seq,created_at)
 SELECT 'theora-designer','Design chats','Reserved for design runs',COALESCE(MAX(seq),0)+1,strftime('%Y-%m-%dT%H:%M:%SZ','now') FROM goals;
INSERT OR IGNORE INTO tasks(goal_id,id,title,spec,status,blocked_reason,seq,created_at,updated_at)
 SELECT 'theora-designer','designer','Design chats','Reserved for design runs','blocked','closed: reserved for design runs',COALESCE(MAX(seq),0)+1,strftime('%Y-%m-%dT%H:%M:%SZ','now'),strftime('%Y-%m-%dT%H:%M:%SZ','now') FROM tasks;
INSERT OR IGNORE INTO goals(id,title,spec,seq,created_at)
 SELECT 'theora-retro','Retrospectives','Reserved for retro runs',COALESCE(MAX(seq),0)+1,strftime('%Y-%m-%dT%H:%M:%SZ','now') FROM goals;
INSERT OR IGNORE INTO tasks(goal_id,id,title,spec,status,blocked_reason,seq,created_at,updated_at)
 SELECT 'theora-retro','retro','Retrospectives','Reserved for retro runs','blocked','closed: reserved for retro runs',COALESCE(MAX(seq),0)+1,strftime('%Y-%m-%dT%H:%M:%SZ','now'),strftime('%Y-%m-%dT%H:%M:%SZ','now') FROM tasks;
INSERT OR IGNORE INTO goals(id,title,spec,seq,created_at)
 SELECT 'theora-lanes','Delegate lanes','Reserved for lane runs',COALESCE(MAX(seq),0)+1,strftime('%Y-%m-%dT%H:%M:%SZ','now') FROM goals;
INSERT OR IGNORE INTO tasks(goal_id,id,title,spec,status,blocked_reason,seq,created_at,updated_at)
 SELECT 'theora-lanes','lanes','Delegate lanes','Reserved for lane runs','blocked','closed: reserved for lane runs',COALESCE(MAX(seq),0)+1,strftime('%Y-%m-%dT%H:%M:%SZ','now'),strftime('%Y-%m-%dT%H:%M:%SZ','now') FROM tasks;
PRAGMA user_version = 1;
