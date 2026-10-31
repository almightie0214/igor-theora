## 5. 저장소 (SQLite)

프로젝트 실행 자료는 `<project>/.theora/data/core.sqlite3`, PC·계정 단위 사용량 관측은 홈 `~/.theora/data/core.sqlite3`의 최신 정본 `quotas`와 이력 `quota_observations` 표에 두며 PC Jev 지출·월 경고는 같은 DB의 `jev_spend`에 둔다. 호스트 provider는 홈 Store 하나를 공유하고 콘솔 계정·한도 표도 그 관측을 읽는다. 프로젝트의 Goal·Task·run·events·모델 사용량 집계는 프로젝트 DB에 남는다. `core/store`가 schema·질의·쓰기 transaction을 소유한다. 연결마다 `journal_mode=WAL; foreign_keys=ON; busy_timeout=5000`을 적용하고 연결 수는 하나(`SetMaxOpenConns(1)`)로 둔다. 쓰기 연결은 `_txlock=immediate`로 열어, `ReadOnly`가 아닌 transaction은 시작할 때 writer 잠금을 잡는다. 그래서 읽은 뒤 다른 프로세스가 commit해 쓰기로 넘어가지 못하는 일이 없고, 다른 프로세스가 쓰는 중이면 busy_timeout 안에서 기다린다. 쓰는 경로가 없는 읽기 함수와 검사만 하는 분기는 `ReadOnly`로 열어 다른 쓰기 중에도 기다리지 않는다. 쓰기 함수는 쓰지 않고 끝나는 입력에서도 쓰기 transaction으로 연다. 잠금을 잡으려고 열을 자기 자신으로 다시 쓰는 문장은 두지 않는다. WAL은 다른 프로세스의 조회와 쓰기를 함께 허용하고, 단일 연결은 연결별 pragma와 transaction 경계를 일정하게 한다. 시각은 RFC3339 UTC 문자열이다. 쓰기 Store의 조회도 그 연결을 쥐므로 그동안 다른 쓰기가 기다린다. 그래서 쓰기 Store의 조회는 events를 행마다 다시 훑는 상관 조회를 두지 않고 후보를 먼저 거른다.

Goal 우선순위 목록은 `goals.priority`에 저장하며 없는 순위는 영이다. 목록 쓰기는 실행 선택과 같은 writer transaction·generation 검사를 거친다. 알려진 일반 미완료 Goal만 중복 없이 받아 전체 순위를 비운 뒤 목록 순서로 쓰고 실행 generation을 한 번 올린다. 실패는 전부 rollback한다. 마지막 미완료 Task의 종료 전이는 같은 transaction에서 양수 priority를 지우고 generation을 한 번 올린다. 우선순위가 없으면 generation은 그대로이며, 닫은 Task를 다시 열어도 순위는 돌아오지 않는다. 순위를 바꾸는 모든 쓰기가 generation을 올려야 엔진이 판단 도중 바뀐 순위를 알아챈다.

`Open`은 디렉터리·DB를 만들고 `core/store/schema.sql`을 적용한다. 같은 immediate transaction에서 writer 잠금을 얻은 뒤 초기 DB·전용 표만 있는 DB·`chat_marks` VIEW DB·최종 TABLE DB를 구별하여 §5.1의 단일 표 이전과 schema 적용을 함께 commit/rollback한다. 전용 schema를 설치하는 production 경로는 없다. 보충 변경을 마치고 마지막에 `PRAGMA optimize=0x10012`를 실행한다. bundled SQLite의 native optimize가 새 연결에서 아직 조회하지 않은 표도 후보로 고려하고(`0x10000`), 통계 누락·빈 표에 자료 유입·큰 크기 변화 등 필요한 경우에만 분석하며(`0x02`), 임시 analysis limit로 분석 비용을 제한한다(`0x10`). 분석 뒤 연결의 `analysis_limit`는 원래 값으로 돌아간다. 기존 통계를 재사용할 수 있는 Open에서 전수 분석을 반복하지 않으며, 자체 대상 수 상한·갱신 시계·캐시를 두지 않는다. optimize 오류는 Store를 닫고 호출자에게 반환한다. 쓰기 연결 wrapper는 statement 실행 전후 `PRAGMA schema_version`을 읽고 값이 바뀌면 같은 연결에서 바로 `ANALYZE`를 실행한다. 분석은 안쪽 연결을 직접 써 `sqlite_stat1` 생성으로 분석이 되풀이되지 않으며, 분석 오류는 statement 오류로 반환한다. 인덱스를 만드는 DDL은 transaction 안에서 실행해 인덱스와 통계를 같은 commit으로 공개하고 실패하면 함께 rollback한다. 통계 없는 인덱스는 플래너가 선택도를 모른 채 고르므로 기존 조회의 계획을 뒤집을 수 있다. 빈 표의 일반 인덱스에 통계 행이 없는 것은 정상이며, 선택적 인덱스에는 SQLite가 0-row 통계를 남길 수 있다. 아래 SQL 블록은 최종 기본 schema다. `tasks.brief` 등 open이 더하는 열·인덱스·트리거는 뒤의 예외 표에 함께 적는다.

```sql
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
```

### 5.1 Open의 schema 보충

범용 migration 계층은 없다. `CREATE TABLE IF NOT EXISTS`는 기존 표를 바꾸지 않으므로, 아래 항목만 open에서 보충한다. 열 추가는 `PRAGMA table_info`로 부재를 확인하며 표의 기본값을 쓴다. 표에서 **중복 열 허용**은 동시 open의 `duplicate column name`을 성공으로 본다는 뜻이다. 잠금을 먼저 잡는 항목은 그 안에서 다시 검사해 두 opener가 같은 백필을 중복 적용하지 않게 한다. 실패한 open은 Store를 닫고 오류를 반환한다.

| 대상 | 조건·적용 내용 | 원자성·동시 open 처리 |
| --- | --- | --- |
| `task_inputs`·`task_inputs_add`·`run_control.task_inputs_active` | 표·원천 event unique·Task별 id 인덱스를 만들고 활성화 열이 없으면 기본 0과 0/1 CHECK로 추가. 연결 trigger가 없으면 기존 `operator_message` note를 event seq 순으로 백필하고 trigger 설치, 정의가 다르면 같은 잠금 아래 현재 정의로 교체 | schema 적용의 `BEGIN IMMEDIATE` 하나에서 열·표·unique·trigger·백필을 함께 commit/rollback. trigger의 존재가 연결 백필 완료 표식이며 정의 교체는 백필을 반복하지 않는다. 이미 열린 구 연결과 재Open한 구 writer도 같은 events INSERT에서 입력을 저장하며 실패면 원문 INSERT도 실패한다. 비활성 상태의 Open은 아래 처리 위치 보충도 같은 잠금에서 수행하며 활성화 값은 바꾸지 않는다 |
| `run_control.attempt_choices_active` | 없으면 `INTEGER NOT NULL DEFAULT 0 CHECK (attempt_choices_active IN (0,1))` 추가. 기존 값은 유지하고 정수 0/1 이외 값은 오류 | 공통 schema의 `BEGIN IMMEDIATE` 안에서 부재를 재확인해 설치·검증·다른 초기 보충을 함께 commit/rollback. 동시 Open도 같은 잠금에서 처리하며 읽기 전용 연결은 설치하지 않음 |
| `chat_marks` 단일 표·전용 알림 표 제거 | 매 Open의 잠금 안에서 네 상태를 구별한다. 초기 DB에는 최종 표를 만들고, `telegram_messages`만 있거나 `chat_marks`가 VIEW인 DB에서는 chat_id·message_id가 모두 0인 유효 다섯 표식과 `delivery` 출처만 key·goal_id·task_id·sent_at(최종 at)을 유지해 직접 이전한다. VIEW·insert trigger와 `telegram_messages`·`briefings`는 제거하고 최종 TABLE은 그대로 쓴다. 보고자 예약 행은 새로 만들지 않으며 기존 행·이력은 삭제하지 않는다 | 공통 schema 적용과 같은 `BEGIN IMMEDIATE` 안에서 객체 판정·이전·최종 TABLE 및 INSERT 검증 trigger 설치·전용 객체 제거를 함께 commit/rollback한다. 중간 VIEW 판본의 선실행·이중 조회·이중 쓰기가 필요 없다. 기존 VIEW 투영·직접 이전·최종 INSERT 검증은 같은 유효 key 판정을 쓴다. 잘못된 key·전송 행은 출처로 승격하지 않으며 기존 대화·초안·턴·실행·사용량·표시 번호는 바꾸지 않는다 |
| sqlite_stat1 | schema를 바꾼 statement 뒤 같은 연결의 ANALYZE(wrapper), Open 끝에는 native `PRAGMA optimize=0x10012` | 새 인덱스·통계는 같은 commit으로 공개하고 실패하면 함께 rollback. Open은 조회 이력 없는 표까지 필요한 통계를 제한 분석으로 보충하고 기존 통계는 재사용하며, 빈 표의 통계 행 부재는 정상. 이전 판독기 무시 |
| `runs.cached_input_tokens` | 없으면 `INTEGER NOT NULL DEFAULT 0` 추가 | 중복 열 허용. `runs` 재구성보다 먼저 실행 |
| `runs.model` | 없으면 `TEXT NOT NULL DEFAULT ''` 추가와 끝난 run의 모델 백필 | 한 연결의 `BEGIN IMMEDIATE`에서 추가·백필을 함께 commit. 중복 열 오류는 rollback 뒤 성공. 매 open에서 모델이 빈 종료 행 중 최근 7일의 `finished_at`도 보충하며 running은 제외 |
| `runs.stage` CHECK | 코드의 stage 목록 중 저장된 CHECK에 빠진 값이 있으면 `runs_next`로 재구성 | 한 연결에서 FK OFF → transaction → FK ON. 첫 쓰기 뒤 CHECK 재검사. 이름에 맞춰 행을 복사하고 id·events 참조·캐시·인덱스·AUTOINCREMENT 다음 id 유지. 같은 transaction에서 모든 trigger·view의 SQL 원문을 보관하고 trigger → view 순으로 제거한 뒤 runs 교체 후 view → trigger 순으로 복원한다. SQLite RENAME은 다른 표의 trigger·view 참조도 검사하므로 SQL 텍스트에서 의존을 추측하거나 후속 Open 보충에 복원을 맡기지 않는다. 실패하면 객체 제거도 함께 rollback한다. 충돌 후 목록을 다시 읽어 모두 있으면 성공. 부분집합 검사라 추가 stage를 가진 정의는 축소하지 않음 |
| `task_edges.from_goal`·선행 FK | 열이 없으면 `task_edges_next`로 재구성. `from_goal=goal_id`로 복사하고 선행 FK를 `(from_goal,from_task)`로 설정 | FK OFF → transaction → FK ON. 첫 쓰기 뒤 재검사, 충돌 후 열이 있으면 성공 |
| `judge_usage` 감사 열·`purpose` CHECK | 없는 nullable `spend_key TEXT`·`spend_at TEXT`·`estimated_usd REAL`을 추가하고, `memory`가 없으면 schema 정의의 `judge_usage_next`로 명시 열 복사·DROP·RENAME. 선택 비용 메타데이터의 INSERT·UPDATE 검증 trigger 설치 | `BEGIN IMMEDIATE` 잠금 뒤 재검사하고 열 추가·필요한 재구성·trigger를 함께 commit/rollback. 기존 행·id·삭제된 최고 id를 포함한 AUTOINCREMENT 다음 id와 비용 메타데이터 유지. 동시 Open도 같은 잠금에서 처리 |
| `goals.summary`·`design`·`issue`·`pr`·`landed_commit` | 없는 열에 각각 `TEXT NOT NULL DEFAULT ''`·`TEXT NOT NULL DEFAULT ''`·`INTEGER NOT NULL DEFAULT 0`·`INTEGER NOT NULL DEFAULT 0`·`TEXT NOT NULL DEFAULT ''` 추가 | 중복 열 허용 |
| `goals.defect_of` | 없으면 `TEXT NOT NULL DEFAULT ''` 추가. 별도 백필 없음 | 중복 열 허용 |
| `goals.related_goals` | 없으면 `TEXT NOT NULL DEFAULT '[]'` 추가. 기존 Goal은 빈 목록이며 과거 자료를 변환하지 않음 | 공통 schema의 `BEGIN IMMEDIATE` 안에서 부재를 재확인해 열 추가·schema 적용·다른 초기 보충을 함께 commit/rollback. 동시 Open도 같은 잠금에서 처리하며 읽기 전용 연결은 설치하지 않음 |
| `goals.seq`·`tasks.seq` | 없는 `INTEGER` 열 추가. NULL 행만 현재 최댓값 뒤에서 Goal `(created_at,rowid)`, Task `(Goal seq,created_at,rowid)` 순으로 채움. `goals_seq`·`tasks_seq` unique index 생성 | 열 추가는 중복 허용. 예약 행 생성 뒤 최댓값·대상 조회 전에 `BEGIN IMMEDIATE`, 채움·두 인덱스는 함께 commit |
| `tasks.pause_reason`·`task_pause_stop`·`task_pause_state`·`task_pause_insert` | 없으면 빈 문자열 기본값과 이유 enum CHECK로 열을 추가. 기존 paused의 빈 이유는 user_stop, paused 아닌 이유는 빈 값으로 보충하고 미선택 answer_wait는 user_stop으로 정리. 선택 해제 trigger는 execution_selected·command_generation 쓰기에서 paused/answer_wait를 user_stop으로 바꿈. 구 상태 writer의 paused 진입은 user_stop, paused 이탈은 빈 값으로 정규화 | 실행 schema 보충 뒤 한 `BEGIN IMMEDIATE`에서 열·보충·trigger를 함께 commit/rollback. 동시 Open은 잠금 뒤 재검사. 이미 열린 구 연결의 선택·상태 쓰기도 적용하며 이유를 모르는 writer가 answer_wait 사용자 정지를 잃지 않게 함 |
| `tasks.allowed` | 없으면 `TEXT NOT NULL DEFAULT '[]'` 추가 | 중복 열 허용 |
| `tasks.checks` | 없으면 `TEXT NOT NULL DEFAULT '[]'` 추가. 별도 백필 없음 | 중복 열 허용 |
| `tasks.switch_on_merge` | 없으면 `INTEGER NOT NULL DEFAULT 0 CHECK (switch_on_merge IN (0,1))` 추가. 기존 Task는 false | 중복 열 허용 |
| `tasks.compare`·`reverts` | 없으면 각각 `TEXT NOT NULL DEFAULT ''` 추가. 별도 백필 없음 | 중복 열 허용 |
| `goals.stopped` | 없으면 `INTEGER NOT NULL DEFAULT 0` 추가 | 중복 열 허용 |
| `goals.priority` | 없으면 위 기본값과 비음수 CHECK로 추가. 별도 백필 없음 | 중복 열 허용 |
| 실행 열·`tasks.status` CHECK | `goals.first_request_order`, `tasks.execution_selected`·`command_generation`, `run_control.auto_start`·`command_generation`을 없으면 `INTEGER NOT NULL DEFAULT 0`과 위 CHECK로 추가. status에 `paused`가 없으면 저장된 status IN 목록만 확장해 `tasks_next`로 재구성 | 한 연결에서 FK OFF → `BEGIN IMMEDIATE` → 잠금 뒤 검사. 열·rowid·행·seq·인덱스·FK·run/event를 유지하고 다른 표의 참조를 포함한 모든 trigger/view 원문을 보관해 DROP→RENAME 뒤 복원한다. SQLite의 rename 검증 중 참조 대상이 사라지는 틈을 만들지 않으며 FK 검사 후 함께 commit/rollback, 끝에 FK ON. 같은 잠금 안에서 `run_control.mode`·`target`·`execution_contract`가 있으면 제거하고 `id=1` 행을 없을 때 삽입하며 기존 자동시작·generation은 유지. 제거 실패는 전체 rollback, 동시 open은 잠금 뒤 재검사 |
| `runs.progress` | 없으면 `TEXT` 추가 | 중복 열 허용 |
| `tasks.brief` | 없으면 `TEXT NOT NULL DEFAULT ''` 추가 | 중복 열 허용 |
| `quotas.credit_state` | 없으면 `TEXT NOT NULL DEFAULT ''` 추가 | 중복 열 허용 |
| `jev_spend`·`jev_spend_month` | 비용·월 warning 표 하나와 UTC 월·kind 인덱스를 schema 멱등 적용으로 생성 | 공통 schema transaction에서 함께 설치. 프로젝트 FK·cutover 행·과거 행 백필은 없으며 프로젝트 DB에도 빈 표가 생길 수 있다. 실제 비용 저장 대상은 홈 Store이고 읽기 전용은 설치하지 않는다 |
| `quota_observations`·`quota_observations_account_at` | 표와 `(account_key,at,seq)` 인덱스를 schema 멱등 적용으로 생성 | 공통 schema transaction에서 함께 설치. 기존 `quotas`는 백필하지 않으며 실제 수집부터 시작한다. 공용 schema이므로 프로젝트 DB에도 빈 표가 생길 수 있으나 수집은 홈 quota writer만 한다. 읽기 전용은 설치하지 않는다 |
| `goals.design_published` | 없으면 `TEXT NOT NULL DEFAULT ''` 추가. Task가 모두 done·closed인 Goal은 현재 design 원문의 SHA-256으로 채움 | 열·백필을 한 transaction으로 commit. 추가 충돌 뒤 열이 있으면 성공. 열린 Goal의 발행은 §4 참고 |
| `design_turns.notice` | 없으면 `TEXT NOT NULL DEFAULT ''` 추가. 답에서 안내를 나누는 백필은 하지 않음 | 중복 열 허용 |
| `design_turns.kind` | 없으면 `TEXT NOT NULL DEFAULT ''` 추가 | 중복 열 허용 |
| `design_turns.choice_closed_at` | 없으면 nullable `TEXT` 추가. NULL은 열린 카드, 시각은 닫은 카드다. 닫기는 writer transaction에서 대화·출처·답 유무를 확인하고 시각만 쓰며 대화 활동 시각·큐 정지·미읽음은 바꾸지 않는다. 이미 닫힌 카드의 재요청은 처음 시각을 유지한다 | 중복 열 허용 |
| `design_turns.answers` | 없으면 nullable `TEXT` 추가. 질문 순서의 `{option_id,text,files}` 답 배열 JSON이며 답 수용 transaction이 받은 값을 그대로 저장한다. 기존 답의 백필은 하지 않음 | 중복 열 허용 |
| `design_turns.model`·`answered_model`·`context_used`·`context_window` | 없으면 문자열은 `TEXT NOT NULL DEFAULT ''`, 측정은 `INTEGER NOT NULL DEFAULT 0` 추가 | 중복 열 허용. 첨부 표는 schema 멱등 적용 |
| 설계 입력·큐·출처 열 | `design_turns.delivery`·`request_id`·`request_hash`·`accepts_choices`·`edit_version`·`previous_turn_id`·`source_turn_id`·`decision`, `design_chats.last_design_turn_id`·`queue_paused`·`registering_turn_id`를 위 기본값으로 추가 | 중복 열 허용. 뒤의 쓰기 transaction에서 부분 unique index `design_request_id` (`request_id<>''`, 대화 전체)·`design_answer_source` (`kind='answer'`)와 상태·출처 보충을 함께 처리 |
| Task 대화 연결·질문 표시·삭제 보호 | `design_chats.task_goal_id`·`task_id`가 없으면 각각 `TEXT NOT NULL DEFAULT ''`, `design_turns.task_question_seq`가 없으면 nullable `INTEGER REFERENCES events(seq)` 추가. 열 추가 뒤 부분 unique index `task_chat_task(task_goal_id,task_id)` (`task_goal_id<>'' AND task_id<>''`)·`task_chat_question(task_question_seq)` (`task_question_seq IS NOT NULL`)와 BEFORE DELETE trigger `task_chat_delete` 설치 | writer transaction에서 열·인덱스·trigger를 함께 commit/rollback하며 반복 Open도 연결을 유지한다. trigger는 연결 Task가 done도 아니고 blocked 상태의 `closed: ` 사유도 아니거나 Task를 찾을 수 없으면 대화 삭제를 거부한다. 이전 연결이 자식 행부터 삭제해도 마지막 대화 삭제의 abort로 transaction 전체를 rollback한다. Open은 질문을 생산하거나 표시하지 않는다. 엔진 초기화가 현재 미답만 같은 표시 writer로 연결한다 |
| `design_chats.model` | 없으면 `TEXT NOT NULL DEFAULT ''` 추가와 방의 마지막 입력 snapshot 백필(fallback 제외). 입력이 없으면 빈 값 | 쓰기 잠금 뒤 부재 재검사, 열 추가·백필을 같은 transaction에 commit. 이후 open은 방 선택을 덮지 않음 |
| `design_chats.kind` | 없으면 `TEXT NOT NULL DEFAULT ''` 추가 | 중복 열 허용. 저장된 `telegram` 값은 지우거나 재작성하지 않는다. 종류와 무관하게 일반 대화로 이어 쓰며 전용 생성·조회 경로는 없다 |
| `design_chats.mode`·`folders`·`checkpoint`·`checkpoint_tainted` | 없으면 `TEXT NOT NULL DEFAULT 'sandbox'`·`TEXT NOT NULL DEFAULT '[]'`·`TEXT NOT NULL DEFAULT ''`·`INTEGER NOT NULL DEFAULT 0` 추가 | 중복 열 허용. `mode`·`folders`는 대화의 작업 범위이며 `folders`는 JSON 배열이다. `checkpoint`는 대화 checkpoint JSON이고 `checkpoint_tainted`는 그 요약에 든 외부 노출 표시다 |
| `design_drafts` | `CREATE TABLE IF NOT EXISTS`로 새로 만들고 옛 `design_chats.draft` 열의 백필은 하지 않는다 | 표·PK는 schema 멱등 적용. 대화마다 초안 여럿이며 `(chat_id,id)`별 `revision`·`goal_id`·`registered_at`·`registered_run`이 따로다 |
| `design_chats.context_version` | 없으면 `INTEGER NOT NULL DEFAULT 0` 추가 | 설계 필드 보충 writer transaction에서 부재 재검사 후 추가. checkpoint 게시·문맥 reset이 올리는 판본이며, 압축 writer는 읽었던 판본이 현재와 같을 때만 checkpoint·턴 표식·오염을 함께 쓰고 판본을 올린다. 오래된 압축은 전부 rollback한다 |
| `design_turns.compacted_at` | 없으면 `TEXT` 추가 | 중복 열 허용. 채워진 턴은 대화 checkpoint로 접혀 다음 문맥에서 빠진다. reset은 완료 턴을 표시한 뒤, 활성 Task 입력 계약의 정본 현재 미답 질문 중 연결 대화의 Task·질문 seq가 맞는 `task_question`만 NULL로 되돌린다. 기답·폐기 질문은 표시를 유지한다. 같은 transaction이 checkpoint·checkpoint_tainted를 비우고 context_version을 올리므로 미답 질문 재주입과 오래된 압축 거부가 원자적이다 |
| `design_draft_register_once` 트리거 | `IF NOT EXISTS`로 생성. `registered_run`을 다른 run으로 바꿀 때 두 run 결과의 `revision`이 같으면 `RAISE(ABORT,'design draft revision already registered')`로 거부 | 첫 등록과 다른 판본 등록은 허용. 두 revision이 모두 NULL이어도 거부하며 새 열·백필은 없다. 등록 UPDATE와 같은 transaction의 Goal 쓰기는 호출자의 rollback으로 함께 취소되므로 콘솔·엔진과 교체 전 writer 모두 같은 판본을 중복 등록하지 못함 |
| `design_turns.unread`·`design_turn_unread` 트리거 | 없으면 `INTEGER NOT NULL DEFAULT 0` 추가와 완료 전이 트리거를 생성. 트리거는 미완료 행이 답·안내·오류로 완료되고 `delivery`가 `steered`가 아닐 때만 그 행의 `unread`를 1로 쓴다 | 중복 열 허용. 트리거는 `IF NOT EXISTS`라 옛 완료 행을 다시 표시하지 않으므로 열 추가 전에 끝난 턴은 읽음으로 남고, 동시 open도 같은 결과다 |
| `model_usage` 집계·`model_usage_add` 트리거 | 트리거가 없으면 집계 표를 비우고 events 전체로 다시 채운 뒤 트리거 생성 | `BEGIN IMMEDIATE` 뒤 검사. 백필·트리거를 함께 commit/rollback. 트리거 자체가 백필 완료 표시이며 이후 events INSERT와 같은 transaction에서 누적 |
| `runs.cache`·`runs_cache_add` 트리거 | 없으면 `cache TEXT` 열을 더한다. 저장된 트리거 SQL이 현재 정의와 다르거나 없으면 교체·생성한다. 트리거는 `model_response.Cache`의 `Add` 정수 합과 판정한 `Result` 횟수를 `<provider>/<model>`별로 누적한다 | 열 추가는 중복 허용. 쓰기 잠금을 잡은 transaction에서 정의를 비교하고 DROP·CREATE를 함께 commit/rollback한다. 기존 `runs.cache` 합은 그대로 두며 옛 events를 다시 읽어 채우지 않는다 |

`runs.stage`는 `prepare`·`implement`·`capture`·`gate`·`review`·`merge`·`maestro`·`brief`·`curate`·`goal_review`·`design`·`design_review`·`retro`·`check`·`wiki`·`grade`·`advisor`를 허용한다. `advisor`는 예약 자식 run이며 원천 구현 run을 `parent_run`으로 연결하고 부모의 attempt·round를 따른다. 요청 원천은 구현 run의 note에 기록된 `decision` 객체 또는 공백 아닌 `advisor_question` 문자열이다. 최초 연결과 결과 연결에서 종류·작성 run/결정 소유 메타데이터를 확인하며 판단 본문은 해당 event의 payload 원문과 같아야 한다. 호출자가 다른 본문이나 종류로 원천을 바꾸지 못하게 한 뒤 자식 생성과 `advisor_request` note를 한 transaction에서 기록한다. 같은 요청의 확정 결과는 다시 판정하지 않고 interrupted 자식만 새로 시작한다. 결과 저장·`advisor_result` note·답/redirect/오류의 Task 입력 연결은 하나의 transaction이며 재호출은 저장된 결과로 누락 연결만 보충한다. 입력 원천 event unique로 중복 게시를 막고 사람 요청은 `human_question` note로 남기며 interrupted는 입력을 만들지 않는다. 입력과 사용량은 같은 run 소유 사슬을 따라 원래 Task에 귀속한다. lane이 원천 구현 run이면 advisor→lane→부모 구현을 따라가며 사용량은 그 Task의 reviewer 계열이고 Task 실행 결과·독립 리뷰 지적에는 포함하지 않는다. 새 결정·질문 생산자는 task_inputs_active 비트로 선택하며 0의 기존 생산자 동작은 유지한다. 활성 기록의 결정 전달 표식과 질문 원천은 연결 전 중단에도 남는다. reset은 확정 판정의 입력 연결만 보충하고 미확정 요청이나 모델 실행을 만들지 않는다. 재개한 부모가 현재 실행 범위의 이전 부모·lane 원천과 자기 원천을 seq 순으로 읽어 미확정 판정을 시작하며 현재 진행 중인 다른 lane·다른 Task·Retry/prepare 이전 실행은 섞지 않는다. 확정 판정은 다시 실행하지 않는다. `check`·`wiki`는 슬롯 밖 실행으로 attempt 0을 허용하고 Task의 현재 stage 조회에서 제외한다. `grade`도 슬롯 밖 측정 run이며 완료된 비교 Task의 현재 양수 attempt에 기록한다. 현재 stage·실행 표시·attempt 결과·실행 경계·시간·회고 지표·issue 알림에는 넣지 않으며 사용량과 `model_usage`에는 포함하고 `judge_usage`에는 쓰지 않는다. `release`·`land`·`watch`는 저장된 행을 열 수 있도록 CHECK에만 남는다. 재구성 SQL은 `core/store`의 Go 문자열이며 새 표를 남기지 않는다. 기본 인덱스 `runs_task(goal_id,task_id)`·`runs_parent(parent_run)`·`events_run_kind(run_id,kind)`·`events_kind(kind)`·`events_kind_at_seq(kind,at,seq)`는 schema의 `CREATE INDEX IF NOT EXISTS`로 적용해 Task별 run, 부모별 자식, run별 event, 종류로 거르는 착륙 확인 요청·비서 승인 note 조회의 전체 스캔을 피한다. `runs_parent`는 제한된 루트의 자손을 찾을 때 전체 runs를 읽어 자동 인덱스를 만드는 비용도 없앤다. 조율자 한도·상담·과거 명령 연결, 모델 순환, 착륙 확인 요청·결과는 SQL 블록의 선택적 인덱스로 해당 note만 고른다. JSON 키·타입·유효성은 SQLite JSON 함수로 판정하며 문자열 검색으로 추측하지 않는다. 기존 DB의 인덱스는 다음 쓰기 `Open`의 공통 schema transaction에서 생성되고 DDL wrapper가 통계를 같은 commit에 공개하며 실패하면 함께 rollback한다. 읽기 전용 연결은 schema를 적용하지 않으며 인덱스가 없어도 같은 결과를 조회한다. 저장된 Task 명령 요청·승인·결과 note는 원문 그대로 이력으로 열며 현재 승인이나 실행 대기열을 만들지 않는다. 전용 Telegram 전송 표는 단일 표 이전에서 제거하며 대화·실행 이력은 남긴다. 과거 명령 요청에 연결된 넘김은 현재 사람 대기로 되살리지 않는다.

설계 필드 보충은 답/안내/오류가 있으면 done, 열린 run 연결이면 running, 나머지는 ready로 맞춘다. 실행 predecessor와 마지막 designer는 실제 실행이 확인되는 행에서 NULL만 채우고, 재연결·완료 때 확정된 순서를 바꾸지 않는다. request id 없는 행의 hash는 빈 값, capability는 false다. source가 NULL인 review/revise는 같은 대화의 바로 앞 턴의 stage·완료 답·오류 없음·등록 제안 또는 changes_requested 결과를 검증해 source와 부모 capability를 함께 쓴다. 확인할 수 없는 pending은 원문을 유지하고 명시적 대기 오류로 자동 실행·등록에서 제외한다. open뿐 아니라 pending 조회·답/후속 턴 writer의 쓰기 transaction에서도 출처를 보충하므로 그 사이 쓰인 행도 검증한다. 새 writer는 직접 부모 id와 capability를 답과 함께 쓴다. 같은 transaction이 `design_turn_unread` 트리거도 만든다. 트리거는 미완료 턴이 답·안내·오류로 완료되는 전이에서만 그 턴의 `unread`를 1로 쓰고 `delivery`가 `steered`인 종료는 표시하지 않는다. 완료 writer가 여러 곳이고 `answered_at`이 비는 경로도 있어 판정을 writer마다 두지 않는다. 표시를 지우는 쓰기는 `MarkDesignTurnsRead` 하나이며 그 대화의 지정한 턴만 0으로 바꾸고 `design_chats.updated_at`은 바꾸지 않는다. 대화 동작은 §20 참고.

그 밖의 schema 변경은 사용자가 DB 파일을 지운다. 그러면 run·events(실행·gate 출력)와 Goal 카드가 사라지며 Git의 코드·설계 이력으로 되살릴 수 없다.

구현: [open](../../../core/store/store.go), [열·번호 보충](../../../core/store/seq.go), [runs 재구성](../../../core/store/runs_rebuild.go), [의존 재구성](../../../core/store/edges_rebuild.go), [판정 CHECK](../../../core/store/judge_usage_rebuild.go), [실행 schema](../../../core/store/execution_schema.go), [설계 필드](../../../core/store/design_fields.go), [설계 hash](../../../core/store/goal_design.go), [집계 트리거](../../../core/store/model_usage.go).

### 5.2 읽기 전용 연결과 커밋 알림

`store.Open`의 저장 변경은 직전 지원 바이너리가 새 연결로 같은 DB를 열고 일반 대화·표식을 쓴 뒤 닫고 다시 열어도 기존 자료와 객체 상태를 유지하게 한다. `chat_marks` TABLE을 여는 준비 판본은 전용 표·VIEW·trigger·보고자 예약 행을 재설치하지 않으며, 기존 다섯 표식과 별도 대상 chat/turn 출처 `delivery`의 key·`goal_id`·`task_id`·`at`을 보존한다. 이 준비는 엔진뿐 아니라 공유 UI와 빠른 시작 실패의 복귀 대상 실행 파일에도 있어야 한다 (§15.2·§15.6). 열 삭제·값 의미 변경은 그 자료를 읽거나 쓰지 않는 판본이 먼저 설치된 다음 판본에서만 한다. 옛 바이너리가 지운 열을 다시 더하면 다음 쓰기 Open이 다시 지운다. 그보다 옛 공유 UI는 실행 요청 거부로 드러나며 UI 재시작으로 푼다. 새 자식이 시작에 실패해도 직전 바이너리로 복귀하기 때문이다 (§15.2).

실패 판단의 직전 지원 판본은 `run_control.attempt_choices_active`의 양쪽 값을 읽는다. 이는 사용자 설정·일반 플래그 체계·실행 계약 번호가 아닌 일회 저장 표식이다. 기본 0은 설치 초기값이며 현재 엔진은 admission 전에 1로 활성화한다. 횟수 설정·판정은 없으며, 저장된 1은 미해결 판단과 이후 신규 소모 실패 모두를 같은 생산·소비 경계로 처리한다. 열·0/1 값과 사건 형식은 직전 지원 판독기가 읽을 수 있게 유지한다. Open·냉기동·정지·재Open은 1을 0으로 바꾸지 않으며 Open은 설치만 한다. 엔진 초기화의 `ActivateAttemptChoices`가 immediate writer transaction에서 값을 재검증해 0일 때만 1을 저장하고 1이면 쓰지 않는다. 조회·값·쓰기·commit 실패는 오류와 rollback으로 끝나며 초기화는 admission 전에 중단한다. 선택·세대·attempt는 활성화 자체로 바꾸지 않는다. `AttemptChoicesActive`의 누락 열·행·SQL·값 오류는 비활성으로 숨기지 않는다. 저장 요청·결정·적용 note는 비트와 무관하게 일반 stage 복원보다 먼저 읽어야 직전 바이너리 복귀가 구현 재실행으로 우회하지 않는다. 준비 소비 fixture는 실제 소비 경계와 저장 형식을 고정하며 과거 실행 파일을 실행했다는 근거로 대신하지 않는다.

`OpenReadOnly(path)`는 존재하는 일반 DB 파일만 `mode=ro`로 열며 연결마다 `query_only=ON; foreign_keys=ON; busy_timeout=5000`을 적용한다. 연결은 하나이고 DB 생성·schema 적용·보충·데이터 변경·커밋 훅은 없다. WAL 조회용 `-wal`·`-shm` 보조 파일은 허용한다. 다른 연결의 새 commit을 읽어야 하므로 `immutable=1`은 쓰지 않는다. Goal·Task·의존·run·event 조회에 필요한 열(`goals.related_goals` 포함)을 검사하며 대화 목록의 `designChatColumns`와 턴 읽기의 `designTurnColumns`를 실제 조회와 같은 JOIN에 두고 `LIMIT 0`으로 준비한다. 대기 판정의 상관 하위 질의가 읽는 `choice_closed_at`·`decision`·`source_turn_id`와 Task 연결의 `task_goal_id`·`task_id`·`task_question_seq`, 문맥 판본 `context_version`도 함께 확인하므로 미보충 출처가 읽기 가능으로 통과한 뒤 대화 조회에서 실패하지 않는다. 조회와 검사에 같은 SQL 상수를 써 필요한 열이 따로 어긋나지 않게 한다. `tasks.pause_reason`만 없는 DB는 schema를 바꾸지 않고 paused를 user_stop, 나머지를 빈 이유로 읽는다. 단건·목록·표시 번호·콘솔 조회가 같은 열 선택과 scanner를 쓴다. 그 밖의 필요한 열이 없으면 `ErrReadSchemaUnsupported`와 함께 닫아 등록 프로젝트의 오류 출처로 제외하고, 추가 열은 허용한다. 읽기 연결에서는 열을 보충하지 않으며, 쓰기 `Open`으로 필요한 열을 보충한 DB는 다시 읽을 수 있다. 등록 프로젝트 출처·조회 불가의 화면 처리와 운영용 Store 경계는 §18 참고.

`ConsoleTasks`는 전체 Task의 lifecycle 상태와 저장 `updated_at`을 같은 SELECT statement의 같은 행에서 읽고 `ConsoleTask.UpdatedAt`으로 전달한다. 실행 열 지원·미지원 모두 같은 시각 열을 읽으며 별도 시각 질의와 결합하지 않는다. 완료 전이가 다른 연결에서 커밋되어도 상태·시각은 커밋 전 또는 후의 한 statement snapshot을 따른다. 콘솔의 Goal 상태·완료 수·전체 수와 이력 시각, 각 Task 시각은 이 집합에서 유도한다. 실행 제어 generation이나 priority 변화는 이 일관성의 근거가 아니며, run·event 등 다른 조회까지 전역 snapshot으로 묶는 보장은 아니다. SQL·취소·scan 오류는 그대로 반환하고 다른 조회로 값을 보충하지 않는다.

공통 알림 조회는 작은 사건 후보를 먼저 고르고 무관 note payload를 반복 해석하지 않는다. `maestroNotices`는 Task별 최신 비-consult 조율자·마지막 event·한도·과거 명령 연결을 materialized 후보에서 한 번 계산한다. 한도는 Task의 `runs_task` 후보에서 해당 한도 note로 연결하고 최신 run id가 아닌 event seq로 비교하므로 구 run에 늦게 붙은 한도도 유지한다. 상담 제외와 과거 명령 연결의 같은 인덱스·판정은 사람 넘김 bool·id 조회에도 적용한다. 사람용 조회에서 결과를 만들 수 없는 run은 명령 연결 분석을 생략하지만 일반 reply·answer와 독립 한도는 유지한다.

`PendingChecks`는 문자열 요청 중 Task가 존재하고 모두 done인 Goal을 먼저 materialize한 뒤 그 Goal의 착륙 확인 결과 후보만 연결한다. request와 Goal의 원래 JSON 값별 집계·run의 distinct 성공/실패 수와 interrupted 제외는 유지하며 요청 seq 순으로 반환한다. `ModelCycleNotices`는 객체 model_cycle 후보를 원천 seq 순으로 읽고 저장된 사건만 반환한다. 이 읽기 경계는 engine·콘솔·push의 같은 Store API에 적용되며 사건을 생산하거나 완료·선택 상태를 쓰지 않는다. invalid JSON·누락·잘못된 타입은 각 조회의 기존 유효성·타입·값 비교 조건으로 판정하며 키 escape·공백을 포함한 유효 JSON은 같은 사건으로 해석한다.

`DecisionList(ctx,query)`와 `DecisionDetail(ctx,seq)`는 결정 목록·상세에 같은 투영을 사용한다. 각각 읽기 전용 transaction 하나에서 결정, 작성 실행의 실제 소유 Task와 제목, 원천 요청의 검토 이력, 직접 참조 응답·질문·사람 답과 완료된 질문 표시 및 별도 Task 대화 연결을 읽는다. 목록의 rows·total·goal_options도 이 snapshot에서 계산하므로 별도 writer의 중간 commit을 섞지 않는다. 완료·닫힘·과거 attempt·lane을 제외하지 않으며 필터는 페이지를 자르기 전에 교집합으로 적용한다. 기본 순서는 event seq 내림차순, 페이지는 50행이고 끝 이후도 요청 page·정확한 total·빈 rows를 반환한다. 전체 기록을 자르는 상한은 없다. Goal 후보는 필터와 무관한 결정 소유 Goal id의 정렬 목록이다. 검색은 D번호·Goal/Task id/제목·상황·선택·근거·연결된 판정 instruction과 직접 참조 응답의 상황·선택·근거의 대소문자 무시 리터럴 부분 일치이며 SQL 와일드카드나 본문 실행으로 해석하지 않는다. 없는 결정은 `ErrDecisionNotFound`, 잘못된 페이지·판정 필터·Goal 없는 Task 필터와 인식 가능한 깨진 원천·SQL·취소는 오류다. 조회는 연결 보충·입력 전달·질문 해소·읽음·상태 쓰기를 하지 않으며 Markdown 파일을 읽지 않는다.

Task 입력의 미전달 조회와 검토 이력은 같은 읽기 transaction에서 공통 입력 투영과 명시 결정 원천 판정을 사용한다. 일반 부모·lane 판정 지시와 명시 D에 연결된 질문의 검토자 answer·사람 답에는 검증한 D와 입력 id를 함께 표시하며 lane·질문 seq·답 원천 신원도 유지한다. 연결 없는 입력의 기존 본문은 그대로다. 전달 여부는 이 표시와 별개이며 조회는 원문·소비 표식·질문 해소·현재 실행을 바꾸지 않는다.

`DesignChatSnapshot`은 대화의 대기 카드 판정과 `DesignDelivery` 턴 목록을 한 읽기 transaction에서 반환한다. 상세 응답의 입력 잠금과 카드 표시가 서로 다른 답 수용·닫힘 판본을 따르지 않게 하는 경계다.

설계 전달 상태 조회 `DesignDeliveries`도 저장된 전달 상태·출처를 순서대로 읽기만 하며, 쓰기 연결에서 호출해도 출처를 보충하거나 행을 바꾸지 않는다. 출처 보충은 쓰기 `Open`의 초기화와 pending·후속 턴 writer의 검증 transaction이 맡으므로 상세 조회가 쓰기 권한을 요구하지 않는다. 빈 대화와 없는 대화는 빈 결과이며, 취소된 context와 읽기 SQL 오류는 호출자에게 반환한다.

실행 전용 조회는 보드 열 목록과 분리한다. `ExecutionControl`은 다섯 실행 열이 모두 없으면 Supported=false다. 쓰기 Open은 control 행을 보장하며 읽기 전용에서 행이 없으면 자동시작은 꺼지고 generation은 0이다. 다섯 열 중 일부만 있으면 `ErrExecutionSchemaUnsupported`다. `ReadExecutionControl(ctx, path)`은 같은 read-only 연결로 goals·tasks·run_control 표와 실행 열을 확인하고 보드 열은 검사하지 않는다. `TaskExecution`은 지원하지 않는 schema에 `ErrExecutionSchemaUnsupported`를 반환하고, 지원 시 선택·세대·최초 요청 순서와 실행 중인 attempt 0 Goal review run id를 읽는다. run id 0은 슬롯 밖 리뷰가 없다는 뜻이다. 읽기 전용 연결은 실행 schema가 없어도 기존 보드·상세·run·event 조회를 계속할 수 있다. 수동 냉기동의 reset은 §4 참고.

쓰기 `Open`은 알림 설정과 무관하게 전용 connector의 연결 wrapper를 두어 schema 변경 뒤 통계를 갱신한다. 프로세스 시작 때 `store.SetCommitNotifier(func(dbPath string, tables []string))`를 한 번 설정하면 이후 쓰기 `Open`마다 알림 goroutine 하나를 두고 새 물리 연결마다 preupdate·commit·rollback 훅을 건다. 알림 훅 등록만 `commitNotifier` 유무에 달려 있다. preupdate는 transaction의 표 이름을 모으고 commit은 집합을 대기 칸으로 옮겨 신호만 준다. rollback은 아직 대기 칸에 옮기지 않은 집합만 버린다. 자동 커밋도 같다.

알림 goroutine은 풀의 유일한 연결을 얻은 상태에서 대기 칸을 비운 뒤 연결을 놓고, 절대 DB 경로와 정렬·중복 제거한 표 이름을 콜백에 보낸다. 쌓인 같은 표는 합친다. 따라서 성공한 커밋은 알림 시점에 다른 연결에서 보인다. commit 훅 뒤 커밋 실패의 거짓 알림은 허용하며 소비자는 알림을 사실 값이 아닌 재조회 신호로 쓴다. 연결 폐기·교체 시 훅을 풀고, `Close`는 남은 알림 전송·goroutine join 뒤 DB를 닫는다. 콜백은 SQLite 밖에서 실행되며 자신을 알린 Store의 `Close`를 호출해서는 안 된다(`Close`가 콜백 종료를 기다린다). 알림이 없거나 읽기 전용이면 훅·goroutine도 없다.

`Store.DataVersion(ctx)`는 단일 연결에서 `PRAGMA data_version` 번호를 읽고 조회 오류를 그대로 반환한다. 이 번호는 같은 연결의 쓰기로는 달라지지 않고 다른 연결·프로세스의 commit으로 달라지므로, 번호끼리 비교할 때는 같은 store 연결을 유지해야 한다. 알림 감시는 시작·등록 프로젝트마다 콘솔 store와 별도 쓰기 store를 등록 기간 동안 열어 두고, 실제 commit 경로가 왔을 때 그 프로젝트 번호 하나로 후보 계산 필요 여부를 판정한다(§19.4). 표 이름과 화면용 합성 신호는 DB 변경의 근거로 삼지 않는다. 프로세스 사이 commit 신호가 유실돼도 60초마다 열린 store의 번호만 읽어 바뀐 프로젝트를 찾는다. 감시 자신의 대화·전송 기록은 자기 연결에서 쓰므로 이 번호를 바꾸지 않는다.

`ReadJudgeAudit(ctx,path)`는 보드·대화 schema 대신 감사 조회에 필요한 열만 검사하는 별도 읽기 전용 조사다. `mode=ro`와 `query_only`를 그대로 적용하고 DB·schema·행을 만들거나 보충하지 않는다. 비용 메타데이터 세 열이 모두 없는 DB는 세 값을 NULL로 읽고, 일부 열만 있으면 오류다. 행 id와 기존 사용량·선택 비용 메타데이터를 함께 반환하며 부분 값이나 잘못된 값·조회 실패를 정상 감사나 빈 결과로 숨기지 않는다.

`JevMonth(ctx,now)`는 UTC 월의 비용 합계와 이미 기록된 warning을 읽기 전용 transaction 하나의 snapshot에서 반환한다. `FindJevSpend(ctx,key)`는 최초 import 금액을 재사용할 수 있게 저장 행을 반환하며 없는 키만 nil이다. `JevWarnings(ctx)`는 UI가 꺼진 동안의 지난 월 사건도 전달할 수 있게 현재 월로 제한하지 않고 `kind='warning'` 전체를 기표시각·키 순으로 반환한다. 사건의 최초 금액·상한·기표시각을 그대로 읽으며 소비 완료나 새 warning을 쓰지 않는다. 이 조회들은 schema·자료를 보충하지 않고 오류를 빈 결과나 0원으로 숨기지 않는다. 기존 커밋 훅은 `jev_spend` 변경도 같은 표 이름 신호로 전달하므로 별도 알림 worker가 필요 없다.

구현: [읽기 전용](../../../core/store/read.go), [판정 감사](../../../core/store/jev_audit.go), [PC 지출](../../../core/store/jev_spend.go), [커밋 알림·변경 번호](../../../core/store/changes.go).

### 5.3 카드·동작의 쓰기 경계

- 관련 Goal 문맥의 정본은 `goals.related_goals`의 JSON 배열 하나다. 등록·갱신 writer는 같은 프로젝트에 존재하는 비예약 Goal만 허용하며 done·closed 대상도 자료로 참조한다. 형식은 §10.3을 따르고, 누락 대상·예약 대상은 Goal·Task·edge·변경 note와 함께 전체 rollback한다. 새 등록의 생략은 빈 목록, patch·same-id 초안 등록의 생략은 저장값 유지, 명시 `[]`는 비움이다. 다른 필드만 갱신하는 writer는 저장된 목록을 지우지 않는다. `goalColumns`·`scanGoal`을 쓰는 단건·번호·목록·`GoalCard` 읽기는 목록을 그대로 반환하고 잘못 저장된 JSON·형식 오류를 빈 문맥으로 바꾸지 않는다. 목록은 Task 의존이 아니므로 실행 선택·우선순위·슬롯·완료 상태와 참조 대상의 사양·Task를 바꾸지 않으며 역방향 쓰기나 재귀 확장도 하지 않는다.

- `RecordDecision`은 선택 `SourceDecision`·`SourceInput`을 같은 event writer transaction에서 검증한다. 원 D는 실제 결정 note이고 작성 run의 실제 소유 Task가 같아야 하며 parent·lane·이전 attempt 사이 참조도 허용한다. 입력 참조는 D 참조와 함께만 허용하고 같은 Task에서 전달된 입력이어야 한다. 해당 D의 판정 지시, 명시 연결 질문의 검토자 answer 또는 그 질문을 거친 사람 답만 인정하며 요청 종류·id·부모·원문·확정 결과·실제 입력 원천 event를 대조한다. 질문 답의 source_decision 열이 NULL이어도 질문 note의 명시 D와 이 사슬이 일치하면 읽으며 숫자 request_id만으로 관계를 추론하지 않는다. 없는 참조·다른 Task·비결정·다른 D·미전달 입력은 쓰기 없이 거부한다. `RecordDecisionQuestion`은 선택 D 참조를 같은 검증으로 저장하며 기존 `RecordAdvisorQuestion`은 참조 없이 같은 writer에 위임한다. 같은 run/call_id는 참조까지 동일할 때만 멱등이며 내용·참조 변경과 기록 실패는 전체 rollback한다. 질문의 부모 구현 run 제한과 기존 질문 확정·표시·답 접수 정책은 그대로다. 호출자가 고칠 수 있는 참조·소유·입력 거부는 DecisionInputError로 구별하며 기록 전에 반환하고 부분 쓰기를 남기지 않는다. SQL·취소·rollback·commit·게시·확정 뒤 요청 연결 실패는 이 거부로 바꾸지 않는다.

- 실패 판단은 새 표 없이 종료 source run의 `attempt_advice` note와 기존 `advisor_request`·`advisor_result`를 사용한다. source·소유 Task/attempt·정의 hash·대상 명령 세대를 고정하고 원문 note를 자식 요청과 결과 연결 양쪽에서 대조한다. failure 종류만 종료 소모 실패 부모를 허용하며 일반 구현 부모 검증을 완화하지 않는다. 성공 결과·실제 자식 run 및 submit_advice call_id의 결정·결과 연결은 같은 transaction이다. continue/split은 구현 지시 큐에 넣지 않고 별도 적용 소비를 기다리며 human은 기존 질문·Task 대화 writer를 사용한다. 같은 source 재처리는 확정 결과와 D seq를 유지하고 내용 변경은 충돌이다. 요청 조회 `PendingAttemptChoice`는 현재 attempt의 원문 source 신원과 적용 note·실제 결정을 같은 읽기 snapshot에서 검사하며, 미적용 source만 반환하고 해석 실패를 없음으로 바꾸지 않는다. `AttemptChoiceCurrent`는 dispatch 전 정의·명령 세대·선택·현재 attempt·running을 재검사한다. 새 명시적 start의 admission만 현재 세대를 고정해 오래된 continue/split 요청을 같은 source의 새 판단으로 연결할 수 있고 옛 job에는 권한 갱신을 허용하지 않는다. admission과 실제 답 후속 writer는 공통 transaction 검증으로 같은 attempt의 running 선택 해제와 정상 정지 신호를 연결하며, 선택된 상태의 세대/status 불일치와 실제 조회 오류는 계속 오류로 남긴다. BeginAnswerWait는 현재 실행 귀속·source/status/attempt와 선택을 같은 transaction에서 구별하여 선택 해제만 정지 신호로 반환하고 대기 note를 만들지 않는다. QueueAttemptAdvice도 활성 비트·현재 blocked 실패/attempt·정의 조회를 확인한 뒤 선택 해제만 정지 신호로 반환하여 source와 lifecycle을 유지한다. 유효 인계는 공통 요청 writer의 source-bound `attempt_advice` note와 ready/pending 전이를 같은 transaction으로 저장한다. 따라서 종료 메타데이터가 없는 과거 소진 blocked도 §4.4의 검증 뒤에는 lifecycle 변경·재기동으로 소진 근거를 잃지 않으며 요청·전이 쓰기 실패는 모두 rollback한다. 확정 human이면 세대가 바뀌어도 기존 질문 seq·고정 기한을 먼저 소비한다. 실제 답 뒤에만 같은 질문과 답 작성 run·event·payload 원문을 검증한 `attempt_answer` 후속 요청을 현재 admission 세대에 묶으며, 권한을 갱신해도 그 답 원천을 유지한다. 답은 구현 전달 큐에서 소진하지 않고 일반 tell·이전 질문의 답으로 다음 human 대기를 건너뛰지 않는다. 비소모·같은-attempt continuation은 일반 구현/새 attempt로 바꾸지 않으며 원천 없는 Reset/Retry로 소모 실패를 지우지 않는다. 자동 생산 정책은 일회 활성 비트를 따르며 Open의 설치 자체는 이를 켜지 않는다. 엔진 초기화가 활성화한 뒤 선택된 과거 소진 실패는 같은 source 검증과 QueueAttemptAdvice로 판단 admission에 연결하며 별도 실패 목록이나 선택 writer를 두지 않는다.

- 실패 분할의 제출 전 검증은 실제 source·현재 정의/세대·선택을 확인하고 기존 분할 writer 전체를 transaction에서 실행한 뒤 항상 rollback한다. 모델이 고칠 수 있는 분할 선언·그래프 제약 거부는 같은 자식에게 반환하고 기술적 I/O·현재 정의/실행의 변경·rollback 실패는 오류로 남긴다. 거부된 제출은 성공 결과·결정·자식 Task·선택·적용 note를 남기지 않는다. 성공 확정 뒤에는 engine이 Task 결정 잠금 아래 Markdown을 먼저 완결한 뒤 전용 store writer를 호출한다. writer는 source와 실제 검토자 run·submit_advice call_id의 확정 split 선택, D seq·미적용 여부를 확인한다. 같은 writer transaction에서 현재 정의 hash·attempt·명령 세대·실행 선택·미완료/미닫힘을 재검사하고 기존 patch parser·자동 goal-review·교차 사이클 검사로 자식과 원 Task 통합 사양·기존/새 edge를 쓴다. 원래 spec에 통합 의무를 덧붙이고 checks·brief 원문·경로·기존 선행은 보존한다. 원 Task는 `AttemptSplit`으로 pending, 자식은 명시 deps에 따른 pending/ready로 저장한다. 현재 선택된 원 Task와 이번에 삽입된 자식·자동 goal-review의 선택 및 source의 `attempt_applied{source_run,decision_seq,verdict:"split",attempt}` note도 함께 저장하며 같은 선택 재처리는 저장 결과를 재사용한다. 중복 id·사이클·done 수정·최종 검토 시작·정의/세대/stop 경합·기록 실패는 전체 rollback이고 비교 분할은 거부한다. 일반 갱신·일반 전이의 권한은 넓히지 않는다. continue도 같은 source/결정/현재성 검증을 재사용하며 `AttemptContinued`로 횟수 한도와 무관하게 다음 attempt의 ready를 정한다. 모델 계획·최초 순환 사건·전이·`attempt_applied`를 한 transaction으로 저장하고 어느 기록이 실패해도 모두 rollback한다. 비교 arm은 고정 계획과 새 attempt만 쓰고 순환은 거부한다. 이미 적용한 동일 결정은 현재 선택을 켜거나 번호·그래프·사건을 다시 만들지 않고 저장 결과를 재사용한다.

- 검토자의 새 `human` 결과는 login/account/outcome 범주와 need·reason·recommendation을 검증한 뒤 결과·`advisor_result`·정본 `human_question`·Task 방 get-or-create·질문 표시 턴을 한 writer transaction에서 확정한다. 현재 실행 소속·원천 요청 신원·미확정 상태를 잠금 안에서 검사하며 취소·낡은 실행·저장 실패는 새 질문과 방을 남기지 않는다. 일반 질문은 같은 실행의 중단된 원천도 현재 활성 루트 구현이 있으면 원래 parent_run을 유지해 확정하되 활성 구현 없는 종료·정지 상태에는 새 질문을 게시하지 않는다. failure 질문은 현재 실행의 종료 source·저장한 정의 hash/명령 세대·실행 선택·running 상태를 최초 확정 writer에서 다시 대조한다. 자식 시작 뒤 바뀐 정의·세대·선택·attempt는 정본-only 저장과 표시 동반 저장 모두에서 거부하고, 이미 확정한 이력 재연결에는 현재성 검사를 소급하지 않는다. 같은 요청·결과의 재처리는 기존 seq·대화 id를 반환하고 다른 본문은 거부한다. 새 human 제출을 처리할 때 현재 언어를 한 번 읽어 라벨과 Task 번호를 붙인 세 줄의 120 rune을 검증하고, 그 동일 본문을 결과의 `display`에 고정해 저장한다. 요청을 만들 때의 언어로 고정하거나 저장 직전에 다시 번역하지 않으며 언어 변경 뒤 재처리도 원문을 유지한다. 초기 설정 읽기 실패는 정본 결과를 남기되 표시 성공으로 보고하지 않고 재시작의 누락 연결 완결 대상으로 둔다. 기존 범주 없는 미답은 정본 seq·접수 시각·summary/reason/instruction 원문을 유지해 표시하며 새 형식 제한을 소급하지 않는다. 답한 질문·폐기된 실행·종료 Task는 새로 표시하지 않는다. 초기화의 보충 후보 조회 뒤 별도 writer가 답·Retry·닫힘을 commit해도 보충 writer가 같은 transaction 안에서 현재성·기존 표시를 다시 판정하여 미표시·비현재 대상은 쓰기 없이 정상 완결한다. 확정 결과 재처리도 같은 판정을 쓰며 본문 충돌과 실제 SQL·설정 오류는 계속 반환한다.

- `AnswerTaskChat(ctx,chat,turn,run,question,text,at)`는 Task 연결 방의 실제 사람 일반 입력·결정 답 턴과 현재 설계 run의 연결, 취소·끼어들기·정지·Task 수명, 정본 질문의 소속·현재 미답을 writer transaction 안에서 재검사한다. 자동 revise·질문 표시·외부 전달 턴은 사람 답의 권한 근거가 아니다. `task_chat_answer` 원천 note에 chat·turn·설계 run·명시 질문 seq·답 원문을 남기고 `task_inputs_add` 하나가 이를 `human_answer`로 연결하여 질문 해소·원천·입력을 함께 commit/rollback한다. 직접 큐 INSERT나 별도 답 상태는 두지 않는다. Open은 trigger가 참조하는 Task 대화 열·색인을 trigger보다 먼저 같은 immediate transaction에 설치하여 이전 DB의 열린 event writer에도 불완전 schema를 공개하지 않는다. 같은 질문·사람 턴·본문의 재처리는 저장한 입력 id를 반환하며, 다른 본문·후속 턴의 기답 충돌은 기존 답을 보존한다. 재시작도 저장 원천으로 같은 입력을 찾고 events는 수정하지 않는다. tell은 기존 최소 미답 seq 선택을 유지하고 대화 답만 명시 seq를 사용한다. 미전달 입력과 검토용 입력 이력의 읽기 투영은 `source_question`의 정본 질문 seq·원문과 답 원천 event를 함께 싣는다. 설계 run에서 온 답도 질문·사람 답의 귀속을 구현 본 요청과 재시작 이후 검토 이력까지 유지하며 작성 run의 stage로 질문 연결을 추측하지 않는다. 답 접수는 user_stop·선택·닫힘을 바꾸지 않으며 commit 뒤 기존 wake로 전달·answer_wait 정책을 깨운다.

- Task 전이는 §4의 순수 전이 판정과 store 적용 메서드를 지난다. 상태·pause_reason은 함께 저장하고 paused 이탈은 이유를 비운다. 출발 이유를 현재 Task와 대조하며 answer_wait 진입·답에 따른 재시작은 저장된 실행 선택도 같은 writer 잠금 아래 재확인한다. 선택 해제·세대 변경을 쓰는 구 writer의 stop은 trigger로 user_stop을 남기므로 늦은 답이나 재선택으로 사용자 정지 이유를 잃지 않는다. 내부 retry·reopen·close·update·tell은 메서드 하나가 transaction 하나이며, 전이 검증·관련 note를 함께 저장한다. Reopen은 closed blocked만 의존에 따라 ready/pending·attempt 0으로 열고, 공통 전이 writer가 과거 실행 선택 유무와 관계없이 대상 선택 해제·대상/프로젝트 명령 세대 g+1·최근 run의 operator_action(reopen)을 원자 저장한다. run 없으면 note만 생략한다. 공통 ApplyTransition도 같은 경계를 지나며 다른 Task·자동시작·최초 순서·우선순위·활성 표식·첫 순환은 바꾸지 않는다. 중복·동시 패자·세대 소진·어느 쓰기 실패도 전체 rollback이다. reopen note는 retry와 같은 새 실행 경계여서 번호 초기화 뒤 옛 질문·실패 판단·현재 대화를 다시 사용하지 않는다. 예산 승인 writer는 두지 않으며 저장된 grant 사건과 이미 승인된 ready의 재진입 판독은 §3.6·§4.7을 따른다. 호출자 표시 `by`는 human·maestro·designer·engine이다. 이 동작들의 현재 시각은 store가 `time.Now`로 잡는다. `operator_action`은 영향 Task의 최근 run에 같은 transaction으로 남긴다. 질문 답은 공통 입력 writer를 사용하며 저장된 `operator_answer` 원문은 이력으로 보존한다. 기록할 run이 없는 Task에는 action note를 만들지 않는다.
- Task 입력 큐 `task_inputs`는 run 없이도 Task FK로 저장할 수 있으며 Task별 순서는 증가하는 `id`다. `kind`는 tell/advisor_answer/redirect/human_answer, `body`는 본문이고 원천 event·결정·질문과 작성 run은 nullable 참조다. 구현 전달 run과 조율자 처리 run은 별개이며 상한·자동 삭제는 없다. 시작한 Task의 tell은 `operator_message` event만 쓰며 `task_inputs_add`가 같은 transaction에서 큐에 연결한다. 활성 입력에서 현재 실행의 미답 `human_question`이 있으면 가장 작은 질문 seq를 `source_question`으로 가진 `human_answer`로 저장하고, 없으면 `tell`로 둔다. 조회·wait·trigger는 같은 귀속·실행 경계·미답 판정을 쓰며 구 writer도 질문 답 저장과 해소를 원자 처리한다. Task를 아는 조회는 바인딩한 Goal·Task로 루트를 먼저 고르고, run으로 들어오는 조회와 trigger는 그 run에서 부모를 올라 실제 루트 소유 Task를 먼저 찾는다. 자식의 예약 Goal·Task를 소유자로 쓰지 않는다. 재귀 귀속·retry note·prepare 경계·질문·기한·advisor 원천은 이 Task의 후보와 run별 사건 인덱스 안에서만 계산하며 무관 Task의 큰 요청 JSON을 읽지 않는다. advisor 결과 입력도 부모의 루트 소유 Task에 직접 연결한다. Task 질문 표시와 reset은 같은 판정을 쓰되 reset은 연결 대화의 Task를 먼저 확정하고 일반 설계 대화에는 질문 계보를 계산하지 않는다. 이 범위 선택과 입력 연결·질문 해소·표시·reset은 각 기존 writer transaction 안에 남는다. 현재 실행은 Task의 attempt 번호뿐 아니라 저장된 retry/reopen 사건 뒤의 루트 run과 prepare 경계로 정하고 그 루트의 자식만 포함한다. 질문·대기 기록·답 후보 모두 이 범위를 사용하므로 Retry 뒤 같은 attempt 번호가 반복되어도 옛 질문이나 기한을 다시 쓰지 않는다. user_stop·재기동·같은 실행의 round 변경은 질문과 기한을 유지한다. user_stop·선택·닫힘은 이 연결로 바꾸지 않는다. 원천 event unique는 백필과 새 쓰기의 중복을 막는다. 읽기 전용 출처에 활성 열이나 제어 행이 없으면 비활성으로 읽고 쓰지 않는다. `task_inputs_active=0`은 준비 상태로 Tell의 미시작 거부·조율자 소비 의미를 유지한다. 값이 1이면 Tell은 첫 run 전에도 큐에 직접 저장하고, 구현자는 미전달 입력을 id 순으로 첫/다음 본 요청에 추가한다. 본 요청 event INSERT와 그 요청에 포함된 입력들의 `delivered_run` UPDATE는 같은 writer transaction으로 commit/rollback하며, Task·구현 run·미전달 여부가 다르면 요청도 저장하지 않는다. 입력이 없는 구현 본 요청도 같은 writer를 지나며 저장된 실행 선택 해제·user_stop·비실행 Task이면 요청과 소비 표시를 남기지 않고 interrupted로 끝낸다. 답 wake와 관리 Tick의 취소 순서는 보장되지 않으므로 실제 요청 저장 잠금 안에서 실행 선택을 다시 판정한다. 저장 실패에는 provider를 호출하지 않는다. 요청 저장 뒤 송신 전 중단은 저장된 대화를 복원하므로 새 메시지를 중복 추가하지 않는다. 같은 구현 round의 연속 run 중 최신 run이 첫 본 요청 전에 중단되어도 앞선 요청 snapshot을 유지한다. 요청이 없는 것은 대화 부재가 아니며 gate·review·merge나 다른 round를 지나서는 같은 구현 진입으로 간주하지 않는다. 이는 대화 append 한 번의 약속이며 provider 전송이나 외부 효과의 정확히 한 번 실행 보장은 아니다. refresh·compaction delta는 소비 표시를 쓰지 않는다. paused·gate·review·merge 중 입력은 다음 구현까지 남고 새 attempt도 같은 Task 큐를 읽는다. tell 자체는 상태·선택·round를 바꾸지 않으며 구현 없이 done이면 기록만 남긴다. 활성 조율자는 현재 blocked의 재판단 가능한 미처리 tell을 입력 id 순으로 읽고, 한 tell의 일반 실패 3회를 소진한 입력이 이후 새 tell을 가리지 않게 한다. 새 입력이 없으면 소진 입력에 대한 한도 note를 완결하며 소진을 처리 성공으로 표시하지 않는다. 현재 막힘 run 뒤의 사람 넘김·한도 사건에 속한 입력만 재판단한다. 일반 지시는 구현 전달만 한다. `maestro_trigger`에 input_id·blocking_run·blocked_reason을 연결해 동시 처리를 막고 action 직전 현재 막힘을 재검증한다. Retry·close의 상태 변경과 입력의 maestro_run·조율자 결과 저장은 한 transaction이며, 비종료 등록 갱신은 입력을 소진하지 않는다. reply·escalate도 처리 위치와 결과를 함께 저장한다. maestro_run은 delivered_run과 독립이므로 처리한 답도 다음 구현 첫/다음 본 요청에 한 번 전달된다. action 뒤 중단은 저장 결과로 종료를 완결하고 action 전 중단은 입력을 남긴다. 바뀐 원인·done·closed에는 옛 입력 action을 적용하지 않고 일반 구현 입력으로 보존한다. 등록 내용 변경·대체 Goal 추가는 실행 선택을 켜지 않는다. 이 열은 사용자 설정이나 실행 계약 번호가 아니다. Open은 비트가 없으면 기본 0으로 준비하고 기존 값은 바꾸지 않으며, 엔진 초기화의 `ActivateTaskInputs`가 immediate writer transaction 안에서 비트를 다시 읽어 0일 때만 최종 과거 처리 위치 보충과 1 저장을 함께 commit한다. 구 writer의 늦은 입력도 이 잠금 전후로 직렬화되어 전환 사이에 빠지지 않는다. 위치 보충·비트 저장·commit 실패는 전체 rollback하며 초기화는 admission 전에 오류를 반환한다. 이미 1이면 위치를 다시 보충하지 않고 재Open도 활성값과 소비 위치를 유지하여 활성 소비자의 미처리 입력을 과거 성공으로 소진하지 않는다.
- 다음 attempt의 모델 계획은 source run의 `model_turn` note다. 현재 실행 선택·Task attempt·명령 세대를 확인한 writer가 사슬 snapshot·기준 provider/model·기준/선택 인덱스·설정 판본·순환 여부·source run·다음 attempt·결정 seq를 저장한다. 같은 source/attempt의 같은 내용은 멱등이며 다른 내용은 충돌이다. `RecordModelTurnTx`는 호출자의 상태 전이·적용 note와 같은 transaction에 결합한다. 일반 순환의 최초 `model_cycle` note만 같은 잠금에서 Task 전체 이력을 확인해 함께 쓰며 두 번째 이후에는 계획만 남긴다. 기록 실패는 함께 rollback하고 stop·세대 변경 뒤 새 기록과 비교 순환은 거부한다. reopen·attempt 초기화는 원천을 지우지 않으며 `ModelCycles`는 events를 읽기만 한다. 소모 실패의 자동 적용과 최초 순환 생산은 저장된 attempt_choices_active=1에서만 수행하며, 비트 0도 이미 저장된 요청의 적용·계획 소비는 지원한다. 준비 설치는 활성값을 바꾸지 않는다.
- 저장 질문 읽기는 현재 실행의 implement/merge run에 있는 `stored_question: true`와 `human_question` 객체를 질문 사건 seq로 지원한다. 질문 목록·구 writer operator_message trigger·답 대기 후보는 같은 Task 계보와 미답 판정을 사용한다. done·closed의 저장 질문은 미답 목록으로 되살리지 않으며 user_stop의 답 저장은 정지를 풀지 않는다. `source_question`으로 연결한 미소비 human_answer는 새 대기 기한 note 없이도 answer_wait 재개 후보가 된다. 이미 큐에 연결한 답은 operator_answer packet으로 중복 삽입하지 않으며 한도 승인·retry의 판독은 유지한다. 이 최소 판독은 자료를 보존하기 위한 것이며 새 needs_input 생산이나 과거 실행의 새 답 자동 변환·자동 재개를 제공하지 않는다. Open·ActivateTaskInputs·reset에서 저장 질문을 이관하지 않으며 이 제거를 위한 전용 trigger·백필·marker·활성 비트·변환 도구는 두지 않는다. 프로그램 복귀가 이미 commit한 DB 변경까지 취소하는 것은 아니다.
- 비활성 Open의 처리 위치 보충은 확인 가능한 과거 기록만 쓴다. 요청 JSON을 펼치기 전에 원천 event가 있고 조율자 처리 또는 구현 전달 위치가 아직 비어 있는 Task를 중복 없이 고른다. 이 후보에서 기존 Task별 run·run별 event 인덱스로 요청 이력을 찾아 무관 Task의 큰 요청 payload를 해석하지 않는다. 후보 Task 안에서는 입력보다 앞선 요청도 포함한 전체 literal 요청을 유지하여 최초 요청을 나중 delta로 바꾸지 않는다. 구 writer의 늦은 근거도 보충해야 하므로 비활성 Open마다 다시 판단하며 활성화 비트를 바꾸거나 보충 완료 표식·캐시를 두지 않는다. 성공한 조율자의 `maestro_trigger.message_seq`까지의 입력, 또는 실제 첫 본 요청의 `# Operator messages` snapshot에서 포함을 확인한 입력만 조율자 처리로 표시한다. snapshot 조회는 Task의 operator note 전체를 한 번에 읽으므로, 같은 시각·payload인 사건은 snapshot에 실린 그 원문 줄의 개수만큼 event seq가 빠른 순서로만 연결한다. 요청 저장 전에 도착했어도 snapshot 조회 뒤에 추가된 동일 원문을 함께 소진하지 않는다. 뒤늦은 입력을 앞선 성공이나 단순한 최신 run 존재로 소진하지 않는다. 구현 전달은 원천 run의 같은 본문 `operator_answer`와 그 run을 가리키는 `continued_from` note, 실제 첫 본 요청에 포함된 답 문장이 함께 있을 때만 보충한다. operator_answer에는 tell의 event seq가 없으므로 그 답보다 앞선 같은 작성 run·본문의 tell이 여럿이면 어느 입력에 대한 답인지 확정할 수 없으므로 그 답만으로는 전달 표시를 보충하지 않는다. 후속 요청에 복사된 옛 packet·답 문장은 그 뒤 도착한 같은 본문의 입력을 소진하는 증거가 아니다. refresh·compaction은 전달이 아니며 증거가 부족하면 NULL로 남긴다. 원문 events는 바꾸지 않는다. 이 제한된 과거 연결 판정은 store가 저장 JSON의 literal item을 읽는 경계이며 현재 대화 복원·참조 조립의 소유자는 agent다.
- Goal·Task의 slug가 키이고 `seq`는 프로젝트별 표시 번호다. `AddGoal`의 INSERT 안에서 `COALESCE(MAX(seq),0)+1`로 정하며 Task는 입력 JSON 순서대로 받는다. 번호는 close·내부 retry·reopen·update에서 다시 쓰지 않는다. 새 DB는 예약 Goal designer·retro·lanes가 G-1~3/T-1~3을 먼저 받아 첫 사용자 Goal은 G-4다. 기존 DB의 briefer 예약 행과 기존 표시 번호는 보존하며 빈 번호를 재사용하거나 기존 번호를 다시 매기지 않는다. `summary`는 Goal의 짧은 설명이다. `AddGoalTx`·`UpdateGoalTx`는 같은 쓰기를 호출자의 transaction 안에서 하므로 초안 등록이 Goal 쓰기와 등록 결과를 함께 commit하거나 함께 되돌릴 수 있다. 기존 `AddGoal`·`UpdateGoal`은 그 tx 변형을 감싼다.
- `goals.defect_of`는 결함 수정 대상 `<goal>/<task>` 또는 빈 문자열이다. 등록·갱신의 writer transaction에서 등록된 비예약 Goal의 done Task인지 검사하며 그 밖은 `defect_of_unknown`으로 거부한다. 빈 문자열은 포인터가 없음을 뜻하고 갱신에서 지우는 값이다. 자동 결함 분류나 의존 edge는 만들지 않는다.
- `tasks.touches`·`allowed`는 JSON 배열로 저장하며 생략값은 `[]`다. 경로 판정은 §4·§3.5 참고. `tasks.checks`는 Task 완료 조건 검사 argv 목록의 JSON 원문이며 기본값은 `[]`다. 등록·갱신 때 받은 원문을 저장하고 생략한 갱신은 저장 바이트를 유지한다. 형식은 §10.3, 실행은 §6에서 정하며 저장·조회 자체는 명령을 실행하지 않는다. `switch_on_merge`는 bool을 0/1로 저장하며 생략은 false다. 등록·단건 및 목록 조회·GoalCard·patch 갱신이 같은 열을 쓰며 생략한 갱신은 저장값을 유지한다. true인 Task 병합의 교체 시점과 후속의 실행 바이너리 조건은 §15.4·§4에서 정한다. `brief`는 JSON 원문을 그대로 저장한다. `compare`는 빈 문자열(일반 Task) 또는 `{source,pair,base,arm,role,reviewer,grader,without?,contracts?}` JSON 원문이며 `UpdateGoal`은 바꾸지 않는다. `role`·`reviewer`·`grader`는 등록 때 고정한 fallback 포함 해석된 역할 모델이고, `without`은 구현자에서 뺄 도구 이름 목록, `contracts`는 역할 계약 복사본의 sha256(없으면 빈 문자열)이다. engine은 이를 unmarshal하고 base·pair·구현·리뷰어·심판 모델 및 비어 있지 않은 contracts의 64자리 hex 형식을 검사한다. reviewer·grader가 없는 메타는 비교 attempt로 시작하지 않으며 실패하면 해당 attempt의 internal_error로 처리한다. arm 역할 설정의 적용 경계는 §4·§12.1을 따른다. 내부 `reverts`는 되돌릴 `<goal>/<task>` 또는 빈 문자열이며 등록 때만 쓰고 조회한다. Goal JSON·update patch·show 카드에는 노출하지 않아 사람이 파일로 되돌림 Task를 지정하거나 변경하지 못하게 한다.
- `task_edges.goal_id`는 받는 Task의 Goal, `from_goal`은 선행 Task의 Goal이다. 양쪽 FK로 등록된 Task만 가리킨다. 의존 변경의 등록 검증·교차 Goal 사이클 거부는 같은 쓰기 transaction 안에서 이루어진다(§4).
- `SetGoalStopped`는 실제 변경 때만 true다. 없는 Goal·`theora-` 예약 Goal은 `ErrGoalUnknown`, 모든 Task가 done·closed인 Goal은 `ErrGoalFinished`다. `theora-compare-`는 허용하며 비교 선택·명령 세대도 같은 transaction에서 바꾼다. 실행 선택·자동시작의 등록 경계는 §4 참고.
- `goals.design_published`는 발행한 design 원문 hash다. 발행 후에도 현재 design이 그 snapshot과 같을 때만 hash를 기록해 중간 update를 놓치지 않는다. 발행 흐름·실패 대기는 §4, commit 형식은 §9 참고. `pr`·`landed_commit`은 보존 열이며 현재 쓰기 흐름에서 쓰지 않는다.

구현: [동작](../../../core/store/actions.go), [등록](../../../core/store/tasks.go), [갱신](../../../core/store/goal_update.go), [시작·종료](../../../core/store/goal_stop.go).

### 5.4 실행 증거와 집계

`events`가 실행의 증거다. append-only이며 UPDATE·DELETE하지 않는다. 예외는 `events compact`의 기존 요청 payload 변환뿐이다(§10). 응답 원문 JSON과 tool 호출·결과를 저장하며 tool 출력의 상한·전체 출력 파일 수명은 §7 참고. 본 응답·Refresh·compaction 응답 및 전환 전 Tried·오류 note.provider_tried의 Usage는 선택 `Known`·`CacheWriteTotal`을 원문에 보존한다. 캐시 판정의 `PrevInputKnown`도 직전 본 응답 Input의 제공 근거로 남긴다. 표식 없는 과거 수치나 `Cache.Add`·runs·model_usage의 합은 제공 확인 근거가 아니며 표식을 소급 생성하거나 과거 events를 다시 쓰지 않는다. agent는 JSON을 만들고 Store는 이를 저장하며 provider 타입을 import하지 않는다.

`UsageSamples(ctx,from,to,through,visit)`는 읽기 전용 transaction 하나에서 전체 events의 최대 seq를 고정하고 `[from,to)` 기간·event 상한으로 후보 종류(model_response/note)를 먼저 거른 뒤 본 응답·그 안의 Tried·note.provider_tried를 한 번씩 순차 전달한다. `events_kind_at_seq(kind,at,seq)`가 기간 후보 선택을 지원하며, 인덱스가 없는 읽기 전용 DB도 설치나 보충 없이 조회한다. 시각 경계는 포인터이며 nil만 무제한이고 명시적 영 시각도 실제 경계로 적용한다. 저장 시각이 초 단위이므로 초 미만 하한·상한은 다음 정수 초로 올려 원래 경계와의 대소관계를 유지한다. through가 nil이면 현재 상한, 포인터이면 현재 상한과 지정값의 작은 값이며 명시적 0은 빈 범위다. 잘못된 기간·음수 상한·빈 callback을 거부하고 SQL·해석·callback 오류와 ctx 취소는 반환한다. callback은 transaction이 열린 동안 같은 Store 연결을 재사용하지 않는다.

표본 키는 출처별 event seq와 위치(본 응답 0, 배열 시도 index+1)이며 출처는 호출자가 연결한다. 정렬은 at·seq·위치 순이다. 표본의 at는 응답/실패 note 기록 시각이지 run 시작이나 공급자 청구 시각이 아니다. 실제 응답/시도의 provider·account·model·effort·tier·status·error code와 Usage의 숫자·Known·CacheWriteTotal, Cache의 PrevInput·PrevInputKnown만 투영하며 Items·프롬프트·오류 본문·quota·Cache.Add는 내보내지 않는다. 누락/빈 메타데이터는 null이고 Tried의 결손을 성공 응답이나 현재 설정으로 채우지 않는다. request_kind는 response·refresh·tried이며 시도가 본 응답 또는 note에서 왔는지는 event_kind로 구별한다. 공통 run 소유 사슬의 최상위 Goal·Task·attempt·round에 귀속하고 자식의 실제 stage·run id·직접 parent_run은 유지한다. 부모/자식 합이나 runs/model_usage/Cache.Add를 다시 더하지 않는다. Known 없음과 빈 Known 객체, CacheWriteTotal·PrevInputKnown의 nil과 명시적 0/false를 구별하고 과거 기록 숫자는 확인된 값으로 승격하지 않는다. 정수 투영은 Known=true인데 원문 수치가 누락/null인 모순도 내부 표식으로 유지하여 집계가 이를 확인된 0으로 세지 않게 한다. 임의 결과 절단이나 본문 자료의 전송은 없다.

`UsageRollups(ctx,query)`는 `UsageSamples`의 한 읽기 transaction·event 상한·[from,to) 순회 안에서 total·그룹 rows·시간 series·facets를 함께 누적하고 상한 Upper를 반환한다. 출처는 호출자가 등록 ID로 공급하며 project 값은 그 ID, goal/task 값은 각각 `source/goal`·`source/goal/task`다. provider/account/model/goal/task/stage/attempt/round/effort/tier/request_kind/status/project 필터는 같은 키의 선택들을 OR, 서로 다른 키를 AND로 적용한다. nil 값은 미기록, 키 생략은 전체, 빈 선택 목록은 0건이며 사라진 선택을 전체로 바꾸지 않는다. 슬롯 밖 실행 등에서 시도·회차 부재를 뜻하는 저장값 0은 원문 표본에 유지하되 분석 차원에서는 nil로 변환한다. 부모 귀속 후의 attempt·round 모두 같은 변환을 사용하여 facets와 필터 비교가 일치하고 양수/null 조회 계약으로 다시 선택할 수 있게 한다. facets는 각 차원의 자기 필터만 제외한 대상의 값·횟수이며 선택값은 대상이 없어도 횟수 0으로 남는다. by(provider/account/model/stage/goal/task)는 필터와 독립이고 생략하면 한 그룹이다. hour/day/week 버킷은 지정 시간대(생략 UTC)의 경계이며 day/week는 달력 날짜·월요일을 따른다. hour는 실제 offset 구간 안의 정시 또는 그 뒤의 전환 순간에서 시작하여 30분 전환과 반복 시간을 서로 다른 UTC 시작으로 분리한다. day/week는 실제 offset 구간을 따라 대상 날짜의 첫 유효 순간을 찾으므로 자정 생략은 전환 뒤 첫 순간, 자정 반복은 첫 자정을 사용한다. 주 시작 날짜는 정규화된 일 시작을 옮기지 않고 달력상의 월요일에서 독립적으로 구한다. 날짜 버킷을 고정 24시간으로 자르지 않는다. 결과는 그룹 키·버킷 시각·facet 값순으로 정렬하며 미기록 키를 먼저 둔다. SQL/해석/취소 오류를 빈 결과로 숨기지 않는다. 선택적인 `Visit(sample,aggregate)`는 같은 순회·상한 안에서 모든 필터를 통과한 표본과 그 표본만의 기록값·확인 범위 집계를 전달하여, 관측 구간별 토큰도 별도 조회나 필터 복제 없이 같은 선택 경계를 사용한다.

각 UsageAggregate는 input/cached/output/write_5m/write_1h/write/uncached/input_output의 기록 합과 확인 합, confirmed/missing/unknown/invalid 횟수를 별도로 유지한다. 전체 모수 M은 선택된 모든 요청/시도의 Cache.Total이다. uncached는 Input·CachedInput의 유효한 확인 쌍, input_output은 Input·Output의 확인 쌍에서만 확인값으로 합산한다. 쓰기는 전체 제공값 또는 모두 확인된 split 합으로만 확인하며 전체와 완전한 split 합의 불일치는 자료 이상이다. 쓰기는 입력 위에 중복 적층할 별도 입력이 아니다. 과거 숫자는 기록 합에 남되 미확인 횟수이며 확인된 0과 다르다.

캐시 산식은 §8.5의 공유 산식을 사용한다. HitInput/HitCached는 같은 유효 쌍의 분모/분자만 더하고 HitCount/Total이 hit_n/hit_m이다. CachedInput이 미확인인 요청의 확인된 Input도 히트 분모에 넣지 않는다. ReuseSum은 각 요청의 100% 상한 적용 후 반올림 전 비율 합이며 ReuseCount/Total이 N/M이다. 평균은 ReuseSum/ReuseCount, 히트는 HitCached/HitInput을 마지막에 구하고 계산 가능 수나 분모가 0이면 비율은 없다. 그룹·버킷을 합칠 때 합과 횟수를 더하며 평균끼리 평균 내지 않는다. 재사용은 저장된 PrevInput/PrevInputKnown만 사용하고 필터 안에서 이전 요청을 다시 찾지 않으며 Refresh·Tried는 제외한다. HitReasons/ReuseReasons는 계산 가능(빈 사유), unknown/missing/invalid/zero와 재사용의 request_kind 제외를 구별한다.

구현 결정도 작성 run의 `note`로 저장한다. 같은 run과 call_id의 내용이 같으면 기존 event를 돌려주고 다르면 오류다. event seq가 결정 번호 D의 정본이며 lane의 기록은 lane run에 속한다. 활성 입력에서 새 결정을 기록한 event envelope에 advisor_enabled를 함께 저장하여 요청 연결 전 중단을 식별하고 비활성 때의 결정을 소급 판단하지 않는다. 같은 호출을 다시 기록해도 최초 표식과 결정 번호는 유지한다. 결정의 선택 source_decision/source_input은 양의 정수인 원 D의 event seq와 task_inputs.id이며 부재는 JSON 키를 생략한다. 기존 무참조 JSON은 유지한다. 후속 응답은 새 결정 note로 남기고 앞서 존재하는 D만 참조하므로 순환하지 않으며 원 D·과거 사건을 수정하지 않는다. 질문은 부모 구현 run의 advisor_question·advisor_call_id·context와 선택 source_decision note이며 같은 run·call_id는 참조까지 같은 원문만 멱등 수용한다. 별도 표나 번호 카운터 없이 부모 Task로 모은다. 검토자 실행의 결과 저장이 확정 전에 거부되면 실행 소유자는 취소 독립 기록 문맥으로 오류·사용량과 함께 열린 자식만 종료한다. 이미 확정한 결과는 그 뒤 Markdown/표시 오류로 덮어쓰지 않으며 원래 결정으로 완결한다. 실패 판단의 결정은 종료 source를 부모로 둔 실제 advisor run에 속하고 실제 submit_advice call_id로 기록한다. 작성자 종류를 lane으로 바꾸지 않으며 같은 Task 결정 파일·독립 검토 자료에 함께 포함한다. 파일 게시 실패는 성공이 아니며 같은 호출 재처리와 reset이 같은 D seq의 Markdown을 완결한다.

콘솔 결정 투영은 기존 결정 reader와 소유 검증·run 소유 사슬을 재사용하고 D번호를 다시 매기지 않는다. seq·작성/부모 run·검토 run/요청 식별자는 JSON에서 십진 문자열이다. `advisor_request.id`와 부모 구현 run이 같은 원천 D를 가리키는 요청만 연결하며 본문·종류를 원천 event와 대조한다. 판정은 확정 `runs.result`와 기존 판정 검증을 사용하고 run id 순으로 중단·실패·재처리 이력을 남긴다. 최신 연결 요청으로 목록 상태를 정하며 waiting/running/ok/redirect/error/unrecorded를 구별한다. 요청 전 활성 표식이 있으면 waiting, 비활성 기록이면 unrecorded이고 interrupted/failed는 error이지 ok가 아니다. 확정 결과의 입력 연결 note가 아직 없어도 결과를 다시 판정하거나 조회 중 보충하지 않는다.

결정 응답의 정본은 새 decision.source_decision/source_input이며 질문 연결의 정본은 advisor_question note의 source_decision이다. 명시 D 질문의 검토자 answer 입력은 성공 확정 자식의 advisor_result 원천과 결과 본문이 일치해야 하며 입력 투영·후속 참조·과거 이력은 공통 원천 판독을 쓴다. 사람 답의 입력은 source_question으로 해당 자식의 human_question을 가리키고, 그 자식의 advisor_request가 정확한 질문 seq·kind=question·원문·parent를 가리킬 때만 D에 연결된다. 숫자 request_id만으로 결정과 질문을 섞지 않는다. `decision_history.go`가 같은 Task의 과거 실행 후보와 run별 사건에서 명시 참조 이력을 읽고, 현재 실행·미답·입력 전달 여부로 과거를 자르지 않는다. 직접 참조 응답과 질문은 각각 seq 오름차순의 responses·questions이며 간접 응답을 펼쳐 합치지 않는다. response_status는 responses가 있으면 recorded, 없으면 unrecorded이고 question_status는 questions가 있으면 linked, 없으면 unlinked다. 질문별 advice는 정확한 원천 종류·seq·본문·부모에 연결된 검토 실행의 중단·실패·재처리 이력을 유지한다. 성공 human 결과는 해당 자식의 정본 human_question seq·payload 원문(body)·at와 kind=human_answer/source_question 입력의 id·source_event·본문·시각을 제공한다. 별도 설계 run의 대화 답과 상세 tell 답을 모두 포함하며 공통 입력 원천 판정으로 소유 Task·질문·답 원천을 대조한다. 실제 완료된 task_question 표시 턴과 소유 Task가 맞는 방이 있을 때만 chat_id·turn_id를 제공한다. 방·표시 누락/삭제는 정본 질문·답을 지우지 않고 링크만 생략하지만 성공 human의 정본·인식 가능한 참조가 깨졌거나 SQL/취소가 실패하면 오류다. 이력의 모든 식별자는 십진 문자열이고 배열은 비어 있어도 제공하며 들어오는 source_decision/source_input은 부재일 때 생략한다. 후속 결정의 본문·같은 run·task_inputs.delivered_run이나 검토자의 redirect 입력 자체를 구현자 응답으로 승격하지 않는다. 참조 없는 과거 자료에는 관계를 추론하거나 소급 기록하지 않는다. 실제 소유 Goal/Task가 일치하는 기존 design_chats.id만 별도 task_chat으로 제공하고, 방이 삭제됐으면 링크를 생략한다. 새 방이나 질문을 만들지 않으며 조회 오류를 연결 없음으로 숨기지 않는다. 작성 run 식별자는 미기록 응답에서도 유지한다.

개발 보조물 게시 요청과 후보별 게시 결과도 완료 run의 append-only `note`로 남긴다. 요청은 성공 검토의 candidate·manifest를 가리키며 Task의 durable done 뒤에만 소비한다. 게시 성공과 이름 충돌은 후보별로 기록해 부분 성공을 보존하고 I/O 실패는 미소비로 남긴다. 조회는 done·현재 attempt·완료 commit이 일치하고 미처리 후보가 있는 요청을 먼저 골라 해당 요청·결과 note만 읽으며 이미 소비한 요청의 snapshot이나 홈 잠금에 접근하지 않는다. 파일 쓰기는 transaction 밖에서 하므로 결과 기록 전 중단은 대상의 내용 일치 검사로 완결한다.

`model_request`는 대화 전체를 매번 중복 저장하지 않도록 참조 형식으로 기록한다.

- `Keep`은 같은 run의 직전 요청 Items 앞부분을 그대로 쓰는 개수이고 첫 요청은 0이다.
- `Append` 항목은 `{"response":r,"index":i}`(같은 run의 0부터 센 r번째 model_response의 Items[i]), `{"tool_result":"<call_id>"}`(같은 run의 호출 결과), `{"item":<원문 item>}` 중 하나다. 원문과 같은 항목이 참조 대상에 있으면 참조한다. 이어 간 run의 첫 요청에 포함한 다른 run의 항목은 원문이다.
- `Instructions`·`Tools`는 첫 요청·변경 때만 쓰고 생략하면 직전 값이다. Model·Effort·RunID·CacheKey·ServiceTier 등 작은 필드는 요청마다 쓴다.
- 조립은 `core/agent`의 순수 함수가 한 run의 seq 순 events를 받아 한다. store는 provider 요청 타입을 알지 않는다. 참조 대상 없음·Keep 범위 초과는 오류다. Items를 직접 가진 요청도 읽는다. provider 호출·기록 전에 조립 결과와 실제 요청 JSON을 대조하고, 다르면 Keep=0·원문 Append·Instructions/Tools 전문으로 다시 검사한다. 원문도 불일치하면 기록 오류로 멈춘다.

`runs.parent_run`은 자식의 원천 run id를 가리키고 보통 run은 NULL이다. 일반 결정·질문의 원천은 구현 run이며 failure 판단만 실제 종료한 소모 실패 주 실행 run을 부모로 쓴다. lane·원인 판정·advisor는 예약 `theora-lanes/lanes`의 run이므로 부모 Task의 runs·events·명령 대상·재시작 stage 순서에 섞이지 않는다. lane은 stage implement, 원인 판정은 stage review, advisor는 stage advisor로 구별한다. Goal·Task 사용량과 attempt 장부는 전체 루트가 필요한 집계이므로 Task별 질문 조회와 달리 전역 집합의 공통 소유 사슬 질의로 최상위 구현의 Goal·Task를 찾는다. 따라서 lane이 요청한 advisor도 같은 Task 비용에 든다. 장부에서 lane 사용량은 Implement에, 원인 판정과 advisor 사용량은 Review에 더하고 자식의 run·실패 수·Outcome·Findings·시간은 넣지 않는다. 장부의 `lanes`는 자식 stage implement run 수다. `cause_fixed`는 자식 stage review 결과의 `prior` 항목 수이고 `cause_unresolved`는 그중 `resolved=false`인 수다. 따라서 예약 Goal에는 이 사용량이 남지 않고 부모의 비용에 포함된다. 원인 판정 run의 attempt·round·worktree는 부모와 같고 base는 직전 candidate(없으면 attempt base), candidate는 submit tree다. 열린 자식의 초기화·사용자 정지와 저장 결과 재사용은 §4.3-2·§4.7을 따른다.

`runs`에는 `(goal_id,task_id,attempt,round,stage)` 유일 제약을 두지 않는다. 재진입마다 새 run id를 쌓기 때문이다. 최근 run은 시각이 아니라 가장 큰 id다(같은 시각인 run도 순서가 있어야 한다). 명시 attempt 번호 조회는 해당 Task 전체 run에 붙은 마지막 retry/reopen note의 run 뒤에서 그 번호의 현재 실행만 돌려준다. 같은 실행 안의 prepare 앞 구간에 interrupted가 아닌 run이 있어야 prepare도 새 실행 경계가 된다. note가 다른 attempt나 조율자 run에 있어도 같은 경계를 적용하며, 재Open·새 run 전후에 번호가 반복돼도 이전 실행과 섞지 않는다. 대화·모델 회전 기준·TTL 캐시·round·원인 판정/submit 안내의 재사용은 이 현재 실행 조회를 사용한다. 역사 모델 계획 조회는 자료를 유지하지만 구현 소비는 source가 현재 실행에 속하는지 확인한다. attempt를 지정하지 않은 전체 run 조회는 실패 이력·정상 tree·첫 순환 보존에 사용하며 닫힘 취소가 이를 삭제하지 않는다.

`runs.model`은 `FinishRun`이 같은 run events 중 Model이 비어 있지 않은 마지막 model_response의 `<Provider>/<Model>`을 쓴다. 계정은 제외한다. compaction·fallback·interrupted 종료도 같으며 모델 미기록 응답만 있거나 응답이 없으면 빈 값이다. 실제 응답과 다를 수 있으므로 요청 모델로 채우지 않는다. 모델별 사용량은 events의 model_response·Tried·provider_tried를 `model_usage_add`가 같은 transaction에서 누적한다.

`AddRunUsage(ctx, runID, usage)`는 종료된 run의 `input_tokens`·`cached_input_tokens`·`output_tokens`에 음수가 아닌 사용량을 원자적으로 더한다. 존재하지 않거나 아직 running인 run은 오류다. 호출자는 round 사이 refresh worker뿐이며, 종료된 implement run의 이후 refresh 비용도 Goal·Task 사용량과 attempt 장부에 포함하기 위한 경로다. run의 상태·결과·종료 시각은 바꾸지 않고 `FinishRun`은 종료된 run을 다시 쓰지 않는다. `model_usage`는 refresh 응답 event INSERT의 트리거로만 집계하므로 `AddRunUsage`가 중복 가산하지 않는다.

`runs.cache`는 그 run의 응답 비용·캐시 연속성 판정을 행 키별로 누적한 JSON이다. `model_response.Cache`는 정수 합 `Add`와 판정한 경우의 `Result`·`GapSeconds`를 담는다. 모든 본 응답(압축 요청 제외)은 `input`·`cached`·`write`를 남기고, 캐시 유지 응답은 `ka_reads`·`ka_input`·`ka_cached`·`ka_write`를 남긴다. 끊김은 `reinput`, 캐시 유지로 이어진 읽기는 `ka_kept_tokens`를 더한다(판정 조건은 §7.2). 행 키는 응답의 송신 `<provider>/<model>`이다. `runs_cache_add`는 model_response INSERT와 같은 transaction에서 `Add`의 각 키를 합산한다. 문자열 `Result`가 있는 응답만 `follows`를 세고, 비어 있지 않은 Result는 그 이유의 횟수도 센다. 캐시 유지 응답과 판정하지 않은 본 응답에는 Result가 없어 비용만 더한다. 기존 합은 유지하며 옛 events를 다시 읽지 않는다.

모델 통계 행은 비용 합 `input` 키가 있는 행이다(0도 포함). `CacheStats(ctx,since)` 한 곳에서 이 정의로 행과 집계 시작을 함께 고른다. 이 행을 `started_at>=since`인 run에서 행 키별로 합산하고, 기간과 무관하게 이 행을 가진 가장 이른 run의 `started_at`을 돌려준다. 해당 행이 없으면 시작은 없으며, 비용이 없는 기록은 행과 시작 시각 모두에서 제외된다. events를 읽거나 옛 키를 별도로 식별하지 않는다. 효과 계산은 판정 횟수와 독립인 비용 합을 쓰므로 판정하지 않은 첫 응답과 캐시 유지 비용도 포함된다.

착륙 확인 요청은 완료 run의 `note` 사건 `{"landing_check_request":"<goal>"}`로 저장한다. `RequestCheck`는 같은 Goal 요청을 다시 쓰지 않는 단일 INSERT이며 완료 전 저장되어도 대기열은 Goal의 모든 Task가 `done`일 때만 노출한다. `closed`는 완료로 세지 않는다. `PendingChecks`는 요청 사건 seq 순서로 돌려주고, check run의 `{"landing_check":"<goal>","request":<seq>}` note로 연결된 성공 또는 interrupted를 제외한 두 번의 실패가 있으면 소비한다. `IsCheckFix`는 `fix_goal` note가 Goal을 가리키는지로 수정 Goal을 판정한다. 이 기록은 새 표 없이 append-only 사건으로 남기므로 완료 전 중단에도 요청을 잃지 않고 기존 done Goal에 소급 요청을 만들지 않는다.

위키 요청은 완료 run의 `note` 사건 `{"wiki_request":"<goal>"}`로 Goal당 한 번 저장한다. `RequestWiki`는 같은 Goal 요청의 중복 INSERT를 막으며 `PendingWiki`는 모든 Task가 `done`인 요청만 사건 seq 순서로 돌려준다. `closed`는 완료가 아니다. wiki run 시작의 `{"wiki_goals":["<goal>",…]}` note에 포함된 Goal마다 interrupted를 제외한 실패 run이 둘 이상이면 요청을 건너뛴다. 중복 note·배열 원소는 같은 run을 여러 번 세지 않는다. 성공 run은 이 조회에서 소비하지 않는다. 처리 완료는 main에서 닿는 Git trailer, 게시 중 여부는 성공 run의 `wiki_commit` note와 Git 이력, 버림은 `wiki_dropped` note로 엔진이 판정한다. 그래서 DB의 성공만으로 요청을 잃지 않으며 기존 done Goal에 소급 요청하지 않는다. `StartWikiRun`은 `theora-wiki/wiki` 예약 Goal·Task와 run을 한 transaction에서 지연 생성하고 재사용한다. 사서의 토큰은 이 예약 Goal의 사용량에 남으며 일반 Goal 목록·Task stage·attempt 장부에는 섞이지 않는다.

심판 대기열 `PendingGrades`는 `grader` 메타가 있는 done 비교 Task를 Goal·Task 순서로 읽는다. 현재 attempt에 성공한 grade가 없고 interrupted가 아닌 실패 grade가 둘 미만인 Task만 대기하며, 보존 ref가 없거나 달라 실패 result에 `unavailable=true`를 쓴 경우에는 다시 기다리지 않는다. 열린 run은 재시작 때 interrupted로 닫아 다시 대기한다. 새 표나 요청 사건은 필요하지 않으며 성공 run이 중복 실행을 막는 기록이다.

attempt 장부는 grade의 모든 시도 사용량을 `grade_usage`(`Grade` Usage)에 별도로 더하고 Implement·Review·Other에는 넣지 않는다. 성공 grade만 `grade`(verdict), `grade_blocking`(severity blocking findings 수), `grade_lines`(엔진이 센 추가+삭제 줄 수)를 채운다. grade가 없거나 실패뿐이면 verdict는 빈 값, lines는 null이며, 실제 0줄은 0으로 구별한다. grade는 FirstRun·LastRun·실행 경계·Outcome·round·질문·시간을 바꾸지 않는다.

`runs.result`는 stage별 JSON이다.

- implement는 submit 인자, 일반 review는 submit_review 인자다. 원인 판정 자식 review는 submit_cause의 `{prior:[{finding,resolved,reason}]}`를 저장한다. 원인 판정 결과는 부모 implement의 수용된 submit이나 교훈 기록을 덮지 않는다. advisor는 요청 id와 판정·상황 요약·지시·이유를 자기 결과에 저장하며 실패는 오류를 남긴다.
- grade는 reviewer의 submit_review 결과에 `lines`를 더한 JSON이다. 보존 ref 확인 실패는 `{unavailable:true,error}`이며 재시도하지 않는다. arm의 리뷰 통과 여부는 그대로 두고 심판 verdict와 비용은 별도로 읽는다.
- gate는 `{commands:[{argv,exit_code,stdout_truncated,stderr_truncated,output_event,skipped?}],passed,output,affected?,skipped?}`다. output은 요약이고 원문은 events에 있다. gate 진행 JSON은 `runs.progress`에 저장한다. 요약·진행 형식은 §6 참고.
- merge는 `{heads_tried,expected_old,new,reason?,files,continue?,push_error?,publication_unknown?,gate?}`다. 매 시도의 head를 heads_tried에 쌓는다. 재진입·게시 판단은 §4 참고.
- 이어 가기의 `continued_from`은 시작 note와 result에 남으며 implement·review의 interrupted 종료 때도 note에서 result로 옮긴다(§4).
- `merge_validated` note는 `{head,commit}`을 담는다. merge run의 note로 기록하고, 조회는 merge run에서 색인으로 읽는다. 호출 순서는 §4를 따른다.

구현: [run 종료·조회](../../../core/store/runs.go), [요청 조립](../../../core/agent/request_refs.go), [gate 결과](../../../core/engine/stages.go), [merge 결과](../../../core/engine/merge.go), [캐시 합산](../../../core/store/cache_stats.go).

### 5.5 보조 표의 저장 계약

- `quotas.provider`에는 계정 key를 쓴다. `SaveQuota`는 plan·credits·windows를 통째 교체하고 observed_at 갱신·오류 비우기를 한다. credit_state는 비어 있지 않을 때만 바꾼다. `MergeQuota`는 창을 라벨별로 바꾸거나 더하고 다른 창은 남긴다. plan·credits·credit_state도 비지 않은 입력만 적용하며 오류는 그대로다. 값이 바뀔 때만 observed_at을 갱신하고 true를 반환한다. `SaveQuotaError`는 마지막 정상 값은 남기고 error·error_at만 쓴다. 세 writer는 같은 immediate transaction에서 최신 행과 `quota_observations`의 append를 함께 commit/rollback한다. 이력은 seq·계정 key·at·kind(merge/replace/error)·실제 incoming windows JSON·plan·credits·credit_state·실패 error를 담고, 최신 행에서 미수신 창·필드를 복사하지 않는다. 동일한 실제 수신값도 merge 이력은 남기지만 changed=false와 최신 observed_at은 유지한다. 모든 수신 필드가 빈 merge는 관측을 만들지 않으며 빈 replace는 창 소멸을 기록한다. 실패는 성공값 없는 error 경계로 남긴다. `QuotaHistory(ctx,account,from,to)`는 계정 조건(빈 값은 전체)과 `[from,to)` 구간(from/to 포인터의 nil만 무제한, 명시적 영 시각은 실제 경계)을 읽기 전용 transaction 하나에서 조회하며 `(at,seq)` 순서로 반환한다. 관측은 기존 초 단위 저장을 유지하되 조회 경계의 초 미만 값도 비교에 반영한다. 저장된 초 단위 시각과 정확히 비교하려고 초 미만 경계는 하한·상한 모두 다음 정수 초로 올려 바인딩한다. `history_available`은 표 존재 여부, `collected_since`는 기간 필터와 독립인 해당 계정 조건의 가장 이른 실제 관측 시각이며 수집 전에는 null이다. 새 표 없는 읽기 전용 DB는 history_available=false로 반환하고 schema를 설치하지 않는다. 읽기·해석 오류는 빈 이력으로 숨기지 않는다. 한도·계정 정책은 §8 참고.
- `chat_marks(key,goal_id,task_id,at)` TABLE 하나가 대화 생성·삭제 중복 방지·소유·지시와 별도 알림 출처를 저장한다. 유효 key는 다섯 종류 `newchat`·`forward`·`handover`·`handover-chat`·`handover-told`와 `delivery:<대상 chat>:<대상 turn>`이다. 정수 부분은 정규 양의 정수이며 각 key의 토큰 수·빈 값·넘김 경로 형식을 최종 BEFORE INSERT trigger가 검사한다. 이 판정은 이전 VIEW 투영 및 전용 표에서의 직접 이전과 같아 잘못된 key나 실제 전송 행을 출처로 승격하지 않는다. `delivery`는 실제 생성한 대상 턴의 알림 출처 사실이며 원본 `newchat` 삭제 표식이나 소유 기록을 대신하지 않는다. 출처 불명 과거 턴과 출처를 기록하지 않는 이전 writer의 턴에는 이를 소급 부여하지 않는다. 중복 생성은 즉시 writer transaction 안에서 key 존재를 조회한 뒤 plain INSERT하며 UPSERT에 기대지 않는다. 대화·입력·첨부와 표식·새 대상 출처는 함께 commit/rollback한다(§20.1·§20.5·§20.12). 표식은 대화 삭제 뒤에도 남아 삭제 중복 방지와 소유·지시 기록의 의미를 유지한다. 최종 전환 전에 열어 둔 새 API 연결의 조회·plain INSERT와 직전 지원 판본의 새 연결·일반 대화/표식 쓰기·닫기·최종 재Open은 기존 key·메타·대상 출처를 유지하며 전용 표·VIEW·INSTEAD OF INSERT trigger·보고자 예약 행을 되살리지 않는다. Push journal과 받은편지함의 저장·감시는 §19를 따른다.
- `judge_usage`는 관련 파일 선택(relevant_files)·교훈 선택(lessons)을 prepare run에, 메모리 주제 선택(memory)·비서 결과 감지(assistant_detect)·행동 판정(assistant_review)을 design run에 요청별 한 행으로 남긴다. 실패도 error와 함께 기록한다. 프로젝트의 입력 토큰 합은 감사 사용량이며 Jev 월 admission은 홈 `jev_spend`의 PC 전체 UTC 월 기표 금액을 근거로 한다. 선택 비용 메타데이터는 `JudgeUsage.Spend`의 `JudgeSpend{Key,At,EstimatedUSD}`로 주고 `spend_key`·`spend_at`·`estimated_usd`에 함께 저장한다. 셋 모두 NULL인 행은 구 writer·과거 행이며 시각만으로 중앙 기록 여부를 추정하지 않는다. 셋 모두 있는 행은 중앙 논리 호출의 키·UTC 기표시각·추정 금액을 나타낸다. `spend_at`은 원장의 `at`과 같은 UTC RFC3339Nano 형식으로 초 미만까지 보존하며 감사 읽기도 그 정밀도를 유지한다. 감사 기록 시각 `judge_usage.at`의 초 단위 저장과 구별하여, 감사에서 먼저 원장을 채우든 원장 뒤에 감사를 조사하든 동일 호출 시각이 바뀌지 않게 한다. 일부만 있는 값·빈 키·잘못된 시각·음수나 비유한 금액은 쓰기와 조사에서 거부한다. 메타데이터 없는 명시 열 INSERT는 기본 NULL로 계속 기록되며 이미 열린 구 연결과 구 writer의 새 연결·재Open에도 기존 감사와 새 감사가 유지된다. 실제 전송 snapshot은 중앙 기록 성공 여부와 무관하게 이 선택 메타데이터를 엔진 감사 writer에 전달한다. 매 admission·비용 관찰의 현재 월 감사 재조사는 연결 행의 같은 키·금액을 원장에 멱등 보충하고 NULL 키의 구 행도 최초 import 단가로 포함한다. 중앙 기록 실패를 전송 재시도로 처리하지 않으며 조사·원장 오류는 새 요청을 생략한다. curator 값은 저장된 행 보존을 위해 CHECK에만 남는다. 메모리 선택은 같은 run의 `memory_pick` note에 `{given:[파일…], scores, outcome}`을 남긴다. 판정 역할·비용 정책·대화의 메모리 선택은 §12 참고.
- `jev_spend`는 홈의 PC 전체 추정 비용·월 사건을 프로젝트 등록 수명과 독립하여 보존한다. `JevSpend{Key,Kind,At,Source,InputTokens,EstimatedUSD,CapUSD}`의 kind는 usage/import/warning이며 합계는 usage/import만 포함한다. 기표시각은 UTC RFC3339(초 미만 있으면 보존)이고 월은 UTC YYYY-MM이다. `RecordJevSpend(ctx,rows,now,capUSD)`는 usage/import 배치와 관찰 시각·현재 상한을 받아 immediate transaction 하나에서 키 검증·삽입·해당 월 합계·90% warning을 함께 commit한다. 빈 배치도 상한 인하 뒤 관찰에 사용할 수 있다. 입력·저장·합계의 음수/비유한 금액, 음수 입력 토큰, 잘못된 kind·빈 키/출처·없는 시각은 거부한다. 같은 키의 기표시각·출처·토큰·금액이 같으면 usage/import 사이에서도 멱등이고 최초 kind·cap을 유지한다. 상한은 비용 자료와 달라 재관찰의 변경으로 충돌하지 않는다. 다른 비용 자료의 같은 키는 충돌이며 그 앞에 삽입한 배치 행까지 rollback한다. 호출자가 고정한 행의 CapUSD와 관찰 capUSD는 각각 원래 비용의 정책 snapshot과 현재 경고 정책이다. 원본 조사·키 생성·가격 적용은 호출자 소유이며 저장 API가 프로젝트를 열거나 재가격을 매기지 않는다. 양수 상한의 반올림 전 90% 이상이면 `jev-warning:<UTC YYYY-MM>`을 한 번 삽입하여 발생 시각·합계·상한을 고정한다. warning은 출처 빈 문자열·입력 토큰 0이며 비용 키는 그 접두를 사용할 수 없다. warning을 외부 배치로 쓰지 못하며 상한 0·90% 미만에서는 새 사건이 없다. 월중 상한 변경·재시작·동시 writer는 최초 사건을 덮거나 재발행하지 않는다. 합계 오류·warning 삽입·commit 실패도 전체 rollback하며 성공 snapshot으로 반환하지 않는다. 실제 판정 전송은 이 저장 API를 사용하고 알림 journal 생산자는 별도 소비 경계로 연결한다.
- designer·retro·lanes (`theora-lanes/lanes`) 예약 Goal/Task는 open에서 멱등 생성하고 blocked·closed 사유로 둔다. briefer 예약 Goal/Task는 새로 만들지 않으며 이미 저장된 예약 행·이력은 Open이 삭제하지 않는다. `theora-lanes/lanes`는 lane·원인 판정·advisor 자식 run을 함께 담으며 원인 판정 전용 Goal·stage는 만들지 않는다. check·wiki 예약 행은 각각 첫 `StartCheckRun`·`StartWikiRun`에서 run과 같은 transaction으로 지연 생성한다. 예약 목록에는 보존 행 제외용 항목도 있다. 일반 Goal 목록·교차 의존 대상에서 제외하며 Goal별 사용량은 run이 있을 때만 보인다. `RetroMetrics`는 store를 읽어 계산하고 지표를 저장하지 않는다(§12).
- `AddDesignTurn`의 턴과 첨부는 한 transaction이다. 첨부는 최대 5개, 이름 1~200 byte(슬래시·역슬래시·NUL 금지), text/plain은 UTF-8·NUL 없음·턴 합 256 KiB다. image/png·image/jpeg는 실제 MIME 일치·개당 5 MiB·가로/세로 각각 2,000px 이하이며 전체 첨부 턴 합 10 MiB다. 검증 실패는 `*DesignAttachmentError{Reason}`로 반환해 턴도 남기지 않는다. 답/오류의 `DesignTurnMeta`도 같은 UPDATE에서 저장한다. `design_drafts`는 `(chat_id,id)`가 키이고 `PutDesignDraft`가 body·title을 upsert하며 revision을 올린다. 초안마다 `goal_id`·`registered_at`·`registered_run`을 따로 가지므로 한 대화의 여러 초안이 서로의 등록 상태를 덮지 않는다. 등록 판본(`DesignDraft.RegisteredRevision`)은 `registered_run`의 결과 revision이며 미등록은 0이다. `registered_run` 값은 있는데 해당 run이 없거나 결과 revision을 읽을 수 없으면 추정하지 않고 초안 조회·준비 판정·등록을 오류로 끝낸다. 등록 run은 등록을 commit한 리뷰 run 또는 끝난 오류 없는 PASS 턴의 run이어서 steer가 결과를 덮지 않는다. `DesignReady`는 각 초안의 같은 대화 최신 `design_review` 결과가 현재 revision의 PASS이고 그 턴이 `delivery='done'`·오류 없음이며 그 판본을 등록하지 않았을 때 대화 id·제목, 초안 id·제목·revision, PASS run을 돌려준다. `RegisterReadyDesign`은 writer transaction에서 같은 판정을 다시 하고 `registering_turn_id`가 있으면 `ErrDesignNotReady`, 판본이 다르면 `ErrDesignDraftChanged`로 거부한다. 준비된 초안은 Goal 쓰기와 등록 연결을 함께 commit하고 카드 원문을 반환한다. 같은 판본의 다른 run 등록은 `design_draft_register_once` 트리거가 막으며 Go writer는 그 abort를 `ErrDesignAlreadyRegistered`로 변환할 뿐 별도 중복 판정을 두지 않는다. 대화 `mode`·`folders`는 그 대화의 작업 범위이고 `checkpoint`·`checkpoint_tainted`는 대화 요약, `design_turns.compacted_at`은 접힌 턴 표식이다. `DeleteDesignChat`은 Task 연결이 있으면 그 Task가 done이거나 blocked 상태에서 `blocked_reason`이 `closed: `로 시작해야 하며, Task가 없거나 미완료이면 `ErrTaskChatUnfinished`로 거부한다. paused·선택 해제·Goal 정지는 이 보호를 풀지 않는다. 이 검사를 통과한 대화도 run이 연결된 턴이 미완료(`answer IS NULL AND error=''`)이거나 연결 run의 `status='running'`이면 `ErrDesignChatRunning`으로 거부한다. 정지나 답 저장 뒤에도 run 정리가 끝나야 지울 수 있고, 끊긴 run의 미완료 턴도 작업 중이다. Task 수명 검사를 통과하고 run 없는 ready·queued·steer 입력과 미답 결정 카드만 있으면 지울 수 있다. 작업 중 판정 SQL 한 조각을 `DesignChat.Running` 조회와 삭제 검사가 공유하며, 삭제 검사는 writer 잠금 아래 삭제와 같은 transaction에서 한다. 삭제는 첨부·턴·초안·대화 행만 지우며 `goals`·`runs`·`events`는 남긴다. 설계 초안·큐·질문·정지·등록의 transaction 계약과 API는 §20 참고.

구현: [한도](../../../core/store/quotas.go), [한도 이력](../../../core/store/quota_history.go), [대화 표식](../../../core/store/chat_marks.go), [첨부](../../../core/store/design_attachments.go).

### 5.6 DB 밖 파일

- 구현 결정은 `.theora/decisions/<goal>/<task>.md`에 event seq 순서로 렌더링한다. 같은 Task의 기록과 파일 게시를 잠금으로 직렬화하고 임시 파일을 rename한다. 저장 후 게시 실패는 성공으로 답하지 않으며 같은 호출과 reset이 event로 파일을 완결한다. 독립 검토에는 같은 원문을 전달한다.
- 실패 변경 patch는 `.theora/salvage/`에 둔다. 실패 attempt 마지막 run result의 `salvage_patch`가 경로를 가리키고, `budget="limit"`이면 `salvage_bytes`에 크기도 기록한다. 큰 patch 본문을 DB에 넣지 않는다.
- 전체 tool 출력은 `.theora/outputs/` 아래 attempt 파일이며 §7이 읽기·삭제 수명을 정한다.
- 홈 `~/.theora/data/accounts.state`는 모든 프로젝트가 공유하는 계정·대화 전환 상태 파일이다(§8).
- 프로젝트 교훈 log·쌍·digest는 `.theora/lessons/`에 두며 reviewer 자료는 그 아래 `reviewer/`에 분리한다. 모든 프로젝트의 공용 log·`pairs.md`는 홈 `~/.theora/lessons/`와 그 `reviewer/`에 모으고, `<ProjectKey>/<id>`별로 `sync.lock` 아래 append한다. 공용 digest(`digest.md`·`digest-<n>.md`)와 실패 batch의 `failed`도 해당 홈 자료 디렉터리를 쓴다. 엔진은 홈을 계산하지 않고 host가 준 경로를 쓴다(§12.7).
- 회고 카드는 `.theora/retro/cards/R<run>.<n>.md`다. 머리 6줄과 `---` 뒤 본문 형식이며 64 KiB 초과·형식 오류는 WARN 뒤 무시한다. temp+rename으로 발행하며 성공 result의 누락 파일만 보충한다(§12).
- 일반 설정·자격은 홈 `~/.theora/config/`, 계정 프로필 캐시는 `~/.theora/data/account-profiles.json`에 둔다(§11·§8). 프로젝트 설정 파일은 `project` 블록만 담는다. 등록 목록 `~/.theora/projects.json`·UI 변경 주소 `~/.theora/ui-changes.addr`·언어 `~/.theora/language.json`도 홈에 두며 홈 경로 계산은 `config.HomeDir()`를 쓴다(언어는 `core/lang` 소유). 사용량 관측 DB와 `accounts.state`도 홈 `data/`에 둔다. 엔진 제어·상태 파일은 §15 참고.
