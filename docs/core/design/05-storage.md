## 5. 저장소 (SQLite)

**커밋 알림 (screen-push).** 프로세스 시작 때 `store.SetCommitNotifier(func(dbPath string, tables []string))`를 한 번 설정한다. 이후 쓰기 `Open`은 Store 전용 connector에서 새 물리 연결마다 SQLite preupdate·commit·rollback 훅을 건다. 알림이 없거나 `OpenReadOnly`이면 훅을 걸지 않는다. preupdate는 트랜잭션의 표 이름을 모으고, commit은 집합을 대기 칸으로 옮겨 알림 goroutine에 신호만 준다. rollback은 대기 칸에 옮기지 않은 집합만 버린다. 자동 커밋도 같다. goroutine은 풀의 유일한 연결을 얻은 상태에서 대기 칸을 꺼내 비운 뒤 연결을 놓고 절대 DB 경로와 정렬·중복 제거한 표 이름을 알린다. 쌓인 같은 표는 합친다. 따라서 알린 커밋은 다른 연결에서 이미 보이며, commit 훅 뒤 실패한 커밋의 거짓 알림은 허용한다. 연결을 버리거나 교체할 때 훅을 풀며, `Close`는 남은 알림을 보내고 goroutine을 join한 뒤 훅을 풀고 DB를 닫는다. 콜백은 SQLite 밖에서 실행되며, 자신을 알리는 Store의 `Close`를 호출해서는 안 된다 (`Close`가 콜백 종료를 기다린다).

**등록 프로젝트의 읽기 전용 연결 (`console-project-board`, project-source).** 기존 `Open`의 생성·초기화 동작은 유지한다. 별도 `OpenReadOnly(path)`는 기존 일반 DB 파일만 `mode=ro`로 열며 연결마다 `query_only=ON; foreign_keys=ON; busy_timeout=5000`을 적용하고 연결 수는 하나다. DB 본체 생성·schema 적용·migration·데이터 변경은 하지 않는다. SQLite가 WAL을 읽기 위해 만드는 `-wal`·`-shm` 보조 파일은 허용한다 (운영자 결정). 실행 중인 다른 연결이 commit한 WAL을 읽어야 하므로 `immutable=1`은 쓰지 않는다. Goal·Task·의존·run·event 조회에 필요한 열이 없으면 지원하지 않는 읽기 schema 오류를 반환하고 연결을 닫으며, 추가 열은 허용한다. 등록 경로와 콘솔 시작 경로를 합친 서버의 출처 목록에서만 안정 ID를 해석한다. 누락 DB·잘못된 경로·지원하지 않는 schema는 해당 프로젝트의 조회 불가로 남기며 다른 프로젝트의 조회를 막지 않는다. 이 경로는 운영용 store·실행·설정·한도를 전환하지 않는다.

파일: `<project>/.theora/data/core.sqlite3`. `PRAGMA journal_mode=WAL; foreign_keys=ON; busy_timeout=5000`. 연결은 하나(`SetMaxOpenConns(1)`). schema는 `core/store/schema.sql`에 두고 open 시 멱등 적용한다 (`CREATE TABLE IF NOT EXISTS`). migration은 없다. 아래 아홉 예외와 task-to-main의 추가 예외가 있다. 첫째: `runs.cached_input_tokens`(§16.2)는 open 시 `PRAGMA table_info(runs)`에 없으면 `ALTER TABLE runs ADD COLUMN cached_input_tokens INTEGER NOT NULL DEFAULT 0`으로 추가한다. 여러 프로세스(`run`·`ui`)가 동시에 열어 `duplicate column name`이 나면 이미 추가된 것이므로 성공으로 본다. 둘째 예외: `runs.stage` CHECK에 stage를 더한다 (`maestro` §17.5, 옛 `release` §17.9·`land` p2-goal-branch §4, `brief` §17.13, 옛 `watch` §17.28 철회, `goal_review` task-to-main §4, `design` designer-chat, `retro` retro §3). 옛 `land`·`release`·`watch` stage는 기존 행 때문에 CHECK에만 남고 새 run은 만들지 않는다. open 시 `sqlite_master`의 `runs` 정의의 CHECK stage 목록에 코드의 stage 목록 중 빠진 값이 있으면 (부분집합 검사. 옛 바이너리가 새 stage를 다시 빼지 않는다) `PRAGMA foreign_keys=OFF` → 트랜잭션(`runs_next`를 새 정의로 생성, `INSERT … SELECT * FROM runs`, `DROP TABLE runs`, `ALTER TABLE runs_next RENAME TO runs`, 기존 인덱스 재생성) → `foreign_keys=ON`으로 한 번 재구성한다. 행·id·events 참조와 AUTOINCREMENT의 다음 id를 유지하며, §16.2에서 컬럼이 뒤에 추가되어 순서가 달라도 이름에 맞춰 복사한다. 동시 open 충돌 뒤 다시 읽어 코드의 stage 목록이 모두 있으면 성공으로 본다. 재구성 SQL은 `schema.sql`이 아니라 `core/store`의 Go 문자열 상수다 (§3.4-3은 `schema.sql`의 `CREATE TABLE`만 센다). 셋째는 `goals.summary`·`goals.seq`·`tasks.seq` (§17.23)다. open 시 `PRAGMA table_info`에 없으면 `ALTER TABLE goals ADD COLUMN summary TEXT NOT NULL DEFAULT ''`, `ALTER TABLE goals ADD COLUMN seq INTEGER`, `ALTER TABLE tasks ADD COLUMN seq INTEGER`를 실행하며 `duplicate column name`은 성공으로 본다. 다른 읽기 전에 쓰기 lock을 잡은 `BEGIN IMMEDIATE` 트랜잭션 하나에서 `seq IS NULL` 행을 현재 최댓값 뒤부터 Goal은 `(created_at, rowid)`, Task는 `(Goal seq, created_at, rowid)` 순으로 채우고 `CREATE UNIQUE INDEX IF NOT EXISTS goals_seq ON goals(seq)`·`tasks_seq ON tasks(seq)`를 만든다 (채움과 이 인덱스는 `schema.sql` 밖). 번호는 지우거나 다시 쓰지 않는다. 넷째는 `task_edges.from_goal`(§17.47)이다: open 시 `PRAGMA table_info(task_edges)`에 `from_goal`이 없으면 둘째 예외와 같은 재구성(`task_edges_next`에 `from_goal=goal_id`로 복사 → DROP → RENAME, `foreign_keys=OFF` 안에서)을 하고, 동시 open 충돌 뒤 다시 읽어 컬럼이 있으면 성공으로 본다. 다섯째는 `goals.design`·`goals.issue`·`goals.pr`·`goals.landed_commit`(p2-goal-branch 3-1)이다. open 시 `PRAGMA table_info(goals)`에 없으면 `ALTER TABLE goals ADD COLUMN design TEXT NOT NULL DEFAULT ''`, `ALTER TABLE goals ADD COLUMN issue INTEGER NOT NULL DEFAULT 0`, `ALTER TABLE goals ADD COLUMN pr INTEGER NOT NULL DEFAULT 0`, `ALTER TABLE goals ADD COLUMN landed_commit TEXT NOT NULL DEFAULT ''`를 실행하며 `duplicate column name`은 성공으로 본다. 여섯째는 `model_usage`다: open 시 `BEGIN IMMEDIATE` 트랜잭션 안에서 `model_usage_add` 트리거가 없으면 표를 비우고 events 전체 집계로 다시 채운 뒤 트리거를 만든다. 트리거가 백필 완료 표시이며, 채움과 트리거 생성은 함께 commit하거나 되돌린다. 트리거는 events INSERT와 같은 트랜잭션에서 모델별 사용량을 누적한다. 일곱째는 `runs.progress`(gate-progress)다: open 시 없으면 `ALTER TABLE runs ADD COLUMN progress TEXT`, `duplicate column name`은 성공으로 본다. 재구성 상수 `runsNextSQL`에도 같은 컬럼을 둔다. 여덟째는 `runs.model`(attempt-ledger §2-1)이다: `rebuildRuns` 앞에서 한 연결의 `BEGIN IMMEDIATE` → `PRAGMA table_info(runs)`에 없으면 `ALTER TABLE runs ADD COLUMN model TEXT NOT NULL DEFAULT ''` → 끝난 run의 events 백필 → `COMMIT`으로 열 추가와 백필을 함께 적용한다. `duplicate column name: model`은 롤백 뒤 성공으로 보며, 매 open에는 모델이 빈 끝난 run 중 `finished_at`이 최근 7일인 행도 보충한다 (옛 엔진 자식의 종료를 위한 전환 창). `running` 행은 백필하지 않는다. `FinishRun`은 events에서 `Model`이 비어 있지 않은 마지막 `model_response`의 `Provider/Model`을 저장한다 (compaction·fallback·interrupted 종료 포함). 응답이 없거나 모델 미기록 응답만 있으면 빈 문자열이며 요청 모델로 추정하지 않는다. `runsNextSQL`도 같은 열을 두고 재구성 시 이름에 맞춰 값을 복사한다. 아홉째는 `tasks.compare`(model-compare 2-1)다: open 시 `PRAGMA table_info(tasks)`에 없으면 `ALTER TABLE tasks ADD COLUMN compare TEXT NOT NULL DEFAULT ''`으로 더하며 동시 open의 `duplicate column name: compare`는 성공으로 본다. 백필은 없고 기존 행은 빈 값(보통 Task)이다. 비교 메타 JSON 원문을 저장하며 `UpdateGoal`은 이 열을 바꾸지 않는다. 그 밖의 schema 변경은 사용자가 DB 파일을 지운다 (Phase 1 데이터는 모두 Git에 있는 결과로 재현 가능하다). 인덱스는 예외가 아니라 테이블과 같은 멱등 적용이다: `schema.sql`의 `CREATE INDEX IF NOT EXISTS`로 `runs(goal_id, task_id)`와 `events(run_id, kind)` 둘을 둔다 (2026-10-06 관측: events 957MB·22,893행에서 `status`의 Maestro 조회(§17.5 상태 표시)가 Task마다 events를 훑어 2.99초였고 `/status`가 UI 첫 화면을 몇 초 비웠다. 두 인덱스로 0.01초 미만. [p2-second-evidence](../acceptance/p2-second-evidence.md) 4). §3.4-3은 `CREATE TABLE`만 세므로 영향이 없다.

lessons-select §3·pc-assistant §2 assistant-ask의 추가 예외: open 시 `judge_usage.purpose` CHECK에 `assistant_detect`가 없으면 새 CHECK의 `judge_usage_next`로 행을 복사하고 기존 표를 DROP → RENAME한다. 트랜잭션 안의 첫 쓰기로 동시 open을 직렬화하고 CHECK를 다시 확인하며, 행·id·AUTOINCREMENT의 다음 id를 보존한다. 이미 `assistant_detect`를 허용하면 아무것도 하지 않는다.

task-to-main §3의 추가 예외: `goals.design_published TEXT NOT NULL DEFAULT ''`를 open 시 없는 경우 더한다. main에 발행한 design 원문의 SHA-256이며 Task가 모두 done·closed인 옛 Goal은 현재 design hash로 채우고 열린 Goal은 다음 tick의 발행을 기다린다. `goals.pr`·`goals.landed_commit`은 옛 데이터 컬럼으로 남지만 새 흐름에서 쓰지 않는다. 새 Goal의 설계는 main에 발행하며 Goal 브랜치·PR·착륙 상태는 저장하지 않는다.

[design-chat-ui §1](../../design/design-chat-ui.md#1-첨부모델컨텍스트를-저장한다-design-turn-store)의 추가 예외: open 시 `design_turns.model`·`answered_model`·`context_used`·`context_window`가 없으면 아래 정의의 기본값으로 열을 더하며, 동시 open의 `duplicate column name`은 성공으로 본다. `design_attachments`는 schema의 멱등 적용으로 만든다.

[register-review §5](../../design/register-review.md#5-저장소)의 추가 예외: open 시 `design_turns.kind TEXT NOT NULL DEFAULT ''`가 없으면 더하며 동시 open의 `duplicate column name`은 성공으로 본다. 기존 턴은 `''`(사용자·확인), 엔진 턴은 `review`·`revise`다. `design_review` stage는 attempt 0을 허용하며 위의 runs 재구성 규칙으로 확장한다.

[chat-experience §§4–5·8](../../design/chat-experience.md#4-저장-상태큐입력-api)의 추가 예외: open 시 아래 `design_turns`의 delivery·request_id·request_hash·accepts_choices·edit_version·previous_turn_id·source_turn_id·decision과 `design_chats`의 last_design_turn_id·queue_paused·registering_turn_id가 없으면 기본값으로 더한다. 동시 open의 duplicate column은 성공이다. 열 추가 뒤 쓰기 transaction에서 `design_request_id` (`request_id<>''`인 request_id, 대화 전체)와 `design_answer_source` (`kind='answer'`인 source_turn_id)의 부분 unique index를 만든다 (seq 인덱스처럼 schema.sql 밖). 옛 request id 없는 행의 hash는 빈 문자열, capability는 false다. 답/오류는 done, 열린 run 연결은 running, 나머지는 ready로 보충한다. 실행 이력은 run 연결과 완료 답 또는 실제 design run으로 확인하고, 같은 chat의 id 순으로 미실행 입력·run 없는 확인 턴·review를 제외한 predecessor와 마지막 designer를 NULL인 곳에만 채운다. 기존 writer의 첫 design run 연결은 같은 transaction에서 predecessor와 마지막 designer 포인터를 실제 실행 순서로 갱신한다. run 연결 없이 직접 완료/실패를 쓰는 경로도 이 기록을 함께 남긴다. 재연결·완료는 이미 확정한 실행 순서를 바꾸지 않으며, 재open은 비어 있지 않은 마지막 포인터를 생성 id 순으로 덮어쓰지 않는다. 기존 답·첨부·source를 다시 쓰지 않는다. NULL source의 옛 review/revise는 같은 chat의 바로 앞 턴을 확인한다. review는 정상 designer/revise의 등록 제안, revise는 review의 changes_requested 결과가 있어야 하며 해당 stage·완료 답·오류 없음도 확인한다. 확인된 source와 부모 capability를 함께 기록하고, 확인 불가한 pending은 원문을 유지한 명시적 대기 오류로 자동 실행·등록에서 제외한다. open·pending 조회·답/후속 턴 writer transaction에서 이 전환을 보충하므로 전환 도중 옛 writer가 쓴 행도 처리한다. 새 review/revise writer는 직접 부모 id와 capability를 답과 같은 transaction에 쓴다. 큐·질문 API와 모델 schema는 아직 공개하지 않는다.

pc-assistant §2 assistant-chat의 추가 예외: open 시 `design_chats.kind TEXT NOT NULL DEFAULT ''`가 없으면 더하며 동시 open의 duplicate column은 성공이다. `assistant`는 프로젝트의 단일 비서 대화이고 설계 채팅 목록에서는 제외한다.

goal-order §2-2의 추가 예외: open 시 `goals.stopped INTEGER NOT NULL DEFAULT 0`이 없으면 더하며 동시 open의 `duplicate column name`은 성공으로 본다. 기존 Goal은 시작 상태(false)다.

[task-execution-parallel §5.1](../../design/task-execution-parallel.md#51-저장실행-계약)의 추가 예외: open은 한 연결에서 `foreign_keys=OFF` → `BEGIN IMMEDIATE`로 쓰기 권한을 먼저 잡고 없는 `tasks.execution_selected`·`tasks.command_generation`·`goals.first_request_order`·`run_control.execution_contract`·`run_control.auto_start`·`run_control.command_generation`을 아래 기본값으로 더한다. 같은 transaction에서 tasks의 status CHECK에 paused가 없으면 저장된 정의의 status IN 목록만 확장해 tasks_next로 복사·DROP·RENAME한다. 기존 열·rowid·행·seq·인덱스·트리거·FK·run/event 기록을 유지하고 FK 검사를 거친다. 열 추가와 CHECK 확장은 함께 commit 또는 rollback하며, 동시 open은 lock 뒤 다시 읽는다. 종료 시 FK를 다시 켠다. 새 표는 남기지 않는다. 계약 0에서 선택·최초 요청 순서·자동시작·세대는 모두 0이며 기존 mode/target·등록·상태를 바꾸지 않는다. Open은 계약 1 활성화를 하지 않는다. 지원 부모의 수동 냉기동만 자식과 같은 run.lock을 배타 소유하고 지원 검사를 끝낸 뒤 `ActivateExecution`을 호출한다. `.theora/backups/execution-0-*.sqlite3`에 `VACUUM INTO`로 committed WAL을 포함한 독립 백업을 남기고, 단일 writer transaction에서 계약 0→1·mode stopped/target 비움·선택 비움·auto OFF·명령 세대 증가를 함께 적용한다. 비교의 실행 중 상태는 paused로 바꾸며 요청 순서·attempt·run·worktree는 보존한다. 실패는 모든 전환 쓰기를 rollback하고 백업은 남기며 자식을 띄우지 않는다. 이미 계약 1인 수동 냉기동은 `ResetExecution`만 적용한다. 자동 자식 교체는 어느 연산도 호출하지 않는다.

실행 전용 읽기는 기존 goalColumns/taskColumns와 분리한다. `ExecutionControl`은 여섯 열의 지원 여부를 먼저 확인하고 옛 DB에는 Supported=false를 반환한다 (없는 run_control 행은 계약 0). `TaskExecution`은 지원 확인 뒤 선택·Task 명령 세대·Goal 최초 요청 순서와 소유 Task의 실행 중인 attempt 0 goal_review run id를 읽는다. 옛 DB에는 ErrExecutionSchemaUnsupported이며 OpenReadOnly는 생성·전환 없이 기존 보드·상세·run·event 조회를 계속 제공한다. run id가 0이면 실행 중인 슬롯 밖 리뷰가 없다는 뜻이며 일반 attempt와 혼동하지 않는다.

[task-execution-parallel §3](../../design/task-execution-parallel.md#3-고정-실행-순서와-자동시작)의 등록 경계: 계약 1에서 `SetExecutionAutoStart`는 expected generation을 검사하고 auto_start와 명령 세대만 변경한다. ON은 소급 선택하지 않고 OFF는 기존 선택을 해제하지 않는다. `AddGoal`·`UpdateGoal`의 공통 Task 삽입은 같은 쓰기 transaction에서 현재 자동시작을 읽어 새 일반 Task만 현재 명령 세대로 선택하고 최초 Goal 요청 순서를 부여한다. 선행·기존 Task·기존 goal-review 선택은 바꾸지 않으며 Goal stopped 값으로 미래 등록을 막지 않는다. 비교 메타가 있는 Task와 `theora-` 내부 Goal은 자동시작에서 제외한다. 프로젝트 전체 종료의 선택 해제·auto OFF는 한 transaction이다. 계약 1의 신규 비교 Goal은 stopped로 등록하며, 기존 `SetGoalStopped` 어댑터만 비교 선택과 명령 세대를 함께 바꾼다. 비교의 최초 프로젝트 요청 순서는 부여하지 않고 진행 중 비교의 lifecycle·run은 건드리지 않는다. 계약 0의 등록·비교 시작/종료는 기존 동작을 유지한다.

```sql
CREATE TABLE IF NOT EXISTS goals (
  id TEXT PRIMARY KEY, title TEXT NOT NULL, spec TEXT NOT NULL,
  summary TEXT NOT NULL DEFAULT '',
  stopped INTEGER NOT NULL DEFAULT 0,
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
  compare TEXT NOT NULL DEFAULT '',
  execution_selected INTEGER NOT NULL DEFAULT 0 CHECK (execution_selected IN (0,1)),
  command_generation INTEGER NOT NULL DEFAULT 0 CHECK (command_generation >= 0),
  status TEXT NOT NULL CHECK (status IN ('pending','ready','running','done','blocked','paused')),
  attempt INTEGER NOT NULL DEFAULT 0,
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
  stage TEXT NOT NULL CHECK (stage IN ('prepare','implement','capture','gate','review','merge','maestro','release','brief','watch','land','curate','goal_review','design','retro','design_review')),
  status TEXT NOT NULL CHECK (status IN ('running','succeeded','failed','interrupted')),
  failure TEXT, started_at TEXT NOT NULL, finished_at TEXT,
  worktree TEXT, base_commit TEXT, candidate_commit TEXT, merged_commit TEXT,
  input_tokens INTEGER NOT NULL DEFAULT 0, output_tokens INTEGER NOT NULL DEFAULT 0,
  cached_input_tokens INTEGER NOT NULL DEFAULT 0,
  result TEXT,
  progress TEXT,
  model TEXT NOT NULL DEFAULT '',
  FOREIGN KEY (goal_id, task_id) REFERENCES tasks(goal_id, id));
CREATE TABLE IF NOT EXISTS events (
  seq INTEGER PRIMARY KEY AUTOINCREMENT, run_id INTEGER NOT NULL REFERENCES runs(id),
  at TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('model_request','model_response','tool_call','tool_result','note')),
  payload TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS model_usage (
  id TEXT PRIMARY KEY, responses INTEGER NOT NULL, input INTEGER NOT NULL,
  cached INTEGER NOT NULL, output INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS quotas (
  provider TEXT PRIMARY KEY, observed_at TEXT,
  plan TEXT NOT NULL DEFAULT '', credits TEXT NOT NULL DEFAULT '',
  windows TEXT NOT NULL DEFAULT '[]', error TEXT NOT NULL DEFAULT '', error_at TEXT,
  credit_state TEXT NOT NULL DEFAULT '');
CREATE TABLE IF NOT EXISTS telegram_messages (
  key TEXT PRIMARY KEY, chat_id INTEGER NOT NULL, message_id INTEGER NOT NULL,
  goal_id TEXT, task_id TEXT, sent_at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS briefings (
  id INTEGER PRIMARY KEY AUTOINCREMENT, chat_id INTEGER NOT NULL, message_id INTEGER NOT NULL,
  text TEXT NOT NULL, created_at TEXT NOT NULL, run_id INTEGER, answer TEXT,
  answered_at TEXT, sent_at TEXT, error TEXT NOT NULL DEFAULT '', UNIQUE (chat_id, message_id));
CREATE TABLE IF NOT EXISTS judge_usage (
  id INTEGER PRIMARY KEY AUTOINCREMENT, at TEXT NOT NULL,
  purpose TEXT NOT NULL CHECK (purpose IN ('relevant_files','curator','lessons','assistant_detect')),
  goal_id TEXT NOT NULL, task_id TEXT NOT NULL, run_id INTEGER, model TEXT NOT NULL,
  requests INTEGER NOT NULL, input_tokens INTEGER NOT NULL, output_tokens INTEGER NOT NULL,
  error TEXT NOT NULL DEFAULT '');
CREATE TABLE IF NOT EXISTS run_control (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  mode TEXT NOT NULL CHECK (mode IN ('stopped','running','until','draining')),
  target TEXT NOT NULL DEFAULT '',
  execution_contract INTEGER NOT NULL DEFAULT 0 CHECK (execution_contract IN (0,1)),
  auto_start INTEGER NOT NULL DEFAULT 0 CHECK (auto_start IN (0,1)),
  command_generation INTEGER NOT NULL DEFAULT 0 CHECK (command_generation >= 0));
CREATE TABLE IF NOT EXISTS design_chats (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  kind TEXT NOT NULL DEFAULT '',
  title TEXT NOT NULL,
  draft TEXT NOT NULL DEFAULT '',
  draft_revision INTEGER NOT NULL DEFAULT 0,
  goal_id TEXT,
  registered_at TEXT,
  registering_revision INTEGER,
  last_design_turn_id INTEGER,
  queue_paused INTEGER NOT NULL DEFAULT 0,
  registering_turn_id INTEGER,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL);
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
  decision TEXT,
  text TEXT NOT NULL,
  created_at TEXT NOT NULL,
  run_id INTEGER,
  answer TEXT,
  answered_at TEXT,
  model TEXT NOT NULL DEFAULT '',
  answered_model TEXT NOT NULL DEFAULT '',
  context_used INTEGER NOT NULL DEFAULT 0,
  context_window INTEGER NOT NULL DEFAULT 0,
  error TEXT NOT NULL DEFAULT '');
CREATE TABLE IF NOT EXISTS design_attachments (
  id INTEGER PRIMARY KEY,
  turn_id INTEGER NOT NULL REFERENCES design_turns(id),
  name TEXT NOT NULL,
  mime TEXT NOT NULL,
  size INTEGER NOT NULL,
  data BLOB NOT NULL);
```

- 설계 대화·초안·턴과 등록 표식은 [designer-chat §2](../../design/designer-chat.md#2-저장)를 따른다. 확인 소비·초안 삭제·등록 결과는 [design-chat-flow §§5.1–5.2](../../design/design-chat-flow.md#5-대화로-초안을-처리한다)를 따른다. 제안은 `turn.run_id`의 `runs.result.draft_action`에서 읽으며 답이 있고 error가 빈 턴만 노출·소비한다. `BeginDesignDecision`의 첫 쓰기가 SQLite 쓰기 lock을 잡고 최신 제안·현재 초안·pending·등록 상태를 검사한다. 확인 턴(완료된 안내 답, run 없음)과 초안만 비우기(revision +1) 또는 등록 revision lock은 같은 transaction으로 저장한다. 기존 `CancelDesignRegistration` 정리 경계는 남은 처리중 답을 결과 미확인·Goal 확인 안내로 바꾸면서 표식을 같은 transaction에서 지운다. open은 등록을 자동 실행하지 않으며 실패·종료 후에는 새 제안이 필요하다. 새 테이블·열은 없다. 예약 Goal `theora-designer`/Task `designer`는 open이 멱등으로 만들며 다른 예약 Goal과 같이 Goal 목록·cross-goal 의존 대상·release 목록에서 뺀다. Goal별 사용량에는 run이 있을 때만 보인다. `design` stage는 attempt 0을 허용하며 옛 CHECK는 위의 runs 재구성 규칙으로 확장한다.
- 리뷰 등록 흐름은 [register-review §§3.3·3.6·5](../../design/register-review.md#5-저장소)을 따른다(이전 확인 등록 경로를 대체한다). `AnswerDesignTurnThen`은 pending 답과 선택적인 `review`/`revise` 다음 턴을 한 쓰기 transaction에 저장하고 0행이면 다음 턴 없이 오류다. `SetDesignRunResult`는 열린 `design`·`design_review` run에 결과를 선기록한다. `FinishDesignReviewRegistration`은 같은 대화의 pending 또는 정지 표시만 있는 `review` 턴을 결과 답으로 바꾸며 성공이면 등록됨과 남은 pending 턴의 정해진 실패 한 줄을 함께 기록한다. 실패는 goal_id 없이 답만 기록한다. `PendingDesignTurn`은 등록된 대화를 제외한다. `DesignCardRegistered`는 읽기 snapshot에서 Goal id·title·summary·spec·design, Task id·title·spec·touches·allowed·brief와 받는 쪽 Goal이 이 Goal인 의존 전체를 대조한다(엔진이 덧붙인 goal-review와 그 의존만 제외). `ExpireDesignRegisterProposals`는 쓰기 lock 아래 등록되지 않은 대화의 최신 확인 자격 있는 register 제안이 현재 초안과 일치할 때만 내용 없이 revision을 1 올린다. 이미 소비된 확인·등록 표식은 건드리지 않으며 반복 호출은 멱등이다.
- 턴 정지와 조건부 초안 저장은 [design-chat-controls §3](../../design/design-chat-controls.md#3-해당-턴의-생성만-정지한다)을 따른다. `StopDesignTurn(ctx, chat, turn, at)`은 기존 SQLite 쓰기 lock을 먼저 잡는 transaction에서 같은 대화의 pending 턴만 받아 `error='사용자가 생성을 정지했습니다.'`와 `answered_at`을 저장한다. 없음은 `sql.ErrNoRows`, 다른 대화는 `ErrDesignTurnChatMismatch`, 완료·정지는 `ErrDesignTurnNotPending`, 등록/등록 중은 기존 대화 오류다. reply와 정지는 단일 승자이며 정지 턴은 pending 조회에서 빠진다. `SaveDesignTurnDraft(ctx, chat, turn, card, at)`은 같은 lock·transaction에서 해당 턴의 pending을 검사한 뒤 초안과 revision을 쓴다. 이전 초안과 첨부는 정지가 지우지 않는다. 기존 `SaveDesignDraft`는 턴 조건 없는 계약을 유지한다.
- `SetDesignTurnRun`은 pending 연결 성공에 nil, 조건에 맞는 행이 없으면 `ErrDesignTurnNotPending`, DB 실패에는 원래 오류를 반환한다. `FinishStoppedDesignTurn(ctx, turn, runID, meta)`은 정지 표식이 있는 턴에만 적용해 문구·시각·이미 연결된 run을 유지하고, run이 없을 때만 보완한다. provider/model이 모두 있는 모델 문자열과 음수가 아닌 used/window의 유효 측정만 보완하며, 빈/잘못된 측정은 이전 값을 지우지 않는다. engine의 정지·finish 배선과 HTTP는 design-chat-controls의 후속 `design-cancel` Task가 함께 연다.
- 새 DB의 예약 Goal은 briefer·designer·retro 셋이다. 옛 방향 감독 Goal·Task·run 행은 삭제하지 않으며 목록에서 제외하고 사용량은 옛 run이 있을 때만 표시한다 (§17.28-7).
- 예약 Goal `theora-retro`/Task `retro`는 open 때 멱등으로 만들며 `blocked`, `closed: reserved for retro runs`다. 예약 Goal 목록과 LatestTaskRuns에서 제외하고 `retro` stage는 attempt 0을 허용한다. 정기 run의 시작 note는 `{"retro_trigger":"schedule","slot":"<RFC3339>"}`, 수동 run은 `{"retro_trigger":"now"}`다. 성공 result는 카드와 해당 입력 Metrics를 보관한다. 카드 정본 `.theora/retro/cards/R<run>.<n>.md`는 DB 밖에 temp + rename으로 쓰고, 재시작은 성공 result의 누락 파일만 발행한다 ([retro §3](../../design/retro.md#3-회고-run-retro-run-production)).
- `run_control`은 사람이 정한 실행 상태 한 행이다 (run-control 1절).
- `judge_usage`는 판정 요청(§17.35-3)마다 한 행이다: 관련 파일 고르기(`relevant_files`)와 교훈 유형 선택(`lessons`)은 각각 prepare run 하나에 한 행(`run_id`는 그 prepare run), 비서 도구 결과 감지(`assistant_detect`)는 예약 설계 Goal·Task와 비서 design run에 기록한다. curator 행은 2026-10-11까지의 이력이다. 실패한 요청도 `error`와 함께 쓰고, 이번 달(UTC)의 입력 토큰 합이 `judge.monthly_usd_cap` 판정과 사용량 표시의 근거다.
- `events`는 append-only다. UPDATE·DELETE 금지(§17.6-2의 기존 요청 행 변환만 예외). 모델 요청은 §17.6-1의 참조 형식(`Keep`·`Append`, 첫 요청·변경 때의 `Instructions`·`Tools`)으로 넣고, 응답 원문(JSON)과 tool 호출·결과(출력은 §7.4 상한으로 잘라서)는 그대로 넣는다. 이것이 Phase 1의 유일한 실행 증거다.
- `tasks.touches`는 §4.5의 경로 접두 목록을 JSON 배열로 저장한다. 생략된 목록은 `[]`이며 Task를 다시 읽을 때도 유지한다. 이 컬럼이 없으면 등록 후 스케줄링에 필요한 `graph.Task.Touches`가 소실된다.
- `runs`에는 `(goal_id, task_id, attempt, round, stage)` 유일 제약을 두지 않는다 (§4.1). "가장 최근 run"은 `id`가 가장 큰 행이다. 시각 문자열로 순서를 정하지 않는다 (가짜 시계에서 같은 값이 나온다). attempt 번호로 run을 조회하면 그 번호의 현재 실행만 돌려준다. 실행 경계는 attempt-ledger와 같다: `prepare` run은 앞 구간에 interrupted가 아닌 run이 있을 때만 새 실행을 연다 (`task retry`·reset 뒤 번호가 반복된다).
- `result`는 stage별 JSON: implement=`submit` 인자, review=`submit_review` 인자, gate=명령별 exit code와 출력 경로, merge=`{"heads_tried":[..],"expected_old":..,"new":..}` (6-5의 반복마다 읽은 head를 `heads_tried`에 쌓는다).
- 시각은 RFC3339 UTC 문자열.
- salvage patch는 DB가 아니라 `.theora/salvage/`의 파일이다 (크기 때문). 그 경로는 실패한 attempt의 마지막 run `result`에 기록한다.

