CREATE TABLE IF NOT EXISTS goals (
  id TEXT PRIMARY KEY, title TEXT NOT NULL, spec TEXT NOT NULL,
  summary TEXT NOT NULL DEFAULT '',
  defect_of TEXT NOT NULL DEFAULT '',
  related_goals TEXT NOT NULL DEFAULT '[]',
  stopped INTEGER NOT NULL DEFAULT 0,
  priority INTEGER NOT NULL DEFAULT 0 CHECK (priority >= 0),
  first_request_order INTEGER NOT NULL DEFAULT 0 CHECK (first_request_order >= 0),
  design TEXT NOT NULL DEFAULT '',
  design_published TEXT NOT NULL DEFAULT '',
  issue INTEGER NOT NULL DEFAULT 0,
  pr INTEGER NOT NULL DEFAULT 0,
  landed_commit TEXT NOT NULL DEFAULT '',
  seq INTEGER,
  created_at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS tasks (
  goal_id TEXT NOT NULL REFERENCES goals(id), id TEXT NOT NULL,
  title TEXT NOT NULL, spec TEXT NOT NULL,
  touches TEXT NOT NULL DEFAULT '[]',
  allowed TEXT NOT NULL DEFAULT '[]',
  checks TEXT NOT NULL DEFAULT '[]',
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
  spend_key TEXT, spend_at TEXT, estimated_usd REAL);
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
CREATE INDEX IF NOT EXISTS events_maestro_limit ON events(kind,run_id,seq)
  WHERE kind='note' AND CASE WHEN json_valid(payload) THEN json_extract(payload,'$.maestro') END='limit reached';
CREATE INDEX IF NOT EXISTS events_maestro_consult ON events(kind,run_id)
  WHERE kind='note' AND CASE WHEN json_valid(payload) THEN json_extract(payload,'$.maestro_trigger.kind') END='consult';
CREATE INDEX IF NOT EXISTS events_command_maestro ON events(kind,run_id,json_extract(payload,'$.run_request.maestro_run'))
  WHERE kind='note' AND json_valid(payload) AND json_type(payload,'$.run_request')='object';
CREATE INDEX IF NOT EXISTS events_model_cycles ON events(kind,seq)
  WHERE kind='note' AND CASE WHEN json_valid(payload) THEN json_type(payload,'$.model_cycle')='object' ELSE 0 END;
CREATE INDEX IF NOT EXISTS events_check_requests ON events(kind,seq,run_id,json_extract(payload,'$.landing_check_request'))
  WHERE kind='note' AND CASE WHEN json_valid(payload) THEN json_type(payload,'$.landing_check_request')='text' ELSE 0 END;
CREATE INDEX IF NOT EXISTS events_check_results ON events(kind,json_extract(payload,'$.landing_check'),json_extract(payload,'$.request'),run_id)
  WHERE kind='note' AND CASE WHEN json_valid(payload) THEN
  json_extract(payload,'$.request') IS NOT NULL AND json_extract(payload,'$.landing_check') IS NOT NULL ELSE 0 END;
