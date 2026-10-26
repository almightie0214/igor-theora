# 콘솔 첫 화면을 스냅샷 읽기 축소로 빨리 띄운다 (snapshot-reads)

콘솔을 새로 열거나 언어를 바꾸면(`location.reload`) 자산은 90 ms 안에 내려오지만, `/events`의 첫 `base` 메시지가 올 때까지 스켈레톤이 남는다. 서버는 그 메시지를 보내기 전에 출처마다 `consoleSnapshot` 전체를 계산한다. 이 계산에서 events 표 전체를 훑는 쿼리와 Task 수에 비례해 반복되는 조회를 없애 첫 화면을 빨리 띄운다. 스냅샷을 접속 사이에 캐시하거나 전사(model_request·tool_result) 보존 정책을 바꾸는 일은 하지 않는다.

## 0. 결과

사용자 결정(2026-10-26, 운영 세션): 언어 전환·새로 시작 뒤 스켈레톤이 약 7초 머무는 원인을 재서, (1) events의 `kind`로 바로 찾는 인덱스를 먼저 넣고, (2) Task마다 반복하는 명령 승인 조회와 (3) Task 수의 제곱으로 도는 행 조립도 같은 Goal에서 고치기로 했다.

측정(2026-10-26, igor-theora DB 3.7 GB, events 647k 행·payload 2.9 GB, 그중 note 55k 행·47 MB, Task 1,064개·Goal 399개. 측정 방법은 cmd/theora 패키지 안의 임시 테스트가 실제 DB를 열어 `consoleSnapshot`과 그 하위 호출을 단계별로 재는 것이었고, 측정 뒤 지웠다):

- `consoleSnapshot` 전체: 기계가 한가할 때 1.4~2.5 s, 엔진 gate가 도는 동안 6~12 s. 그 뒤 브라우저는 `/api/projects`(0.35 s)와 보드를 읽는다.
- 전체 스캔 쿼리: `PendingChecks`(착륙 확인 받은함) 0.4~0.5 s, 바쁠 때 10 s. 쿼리 계획이 `SCAN events`다. 기존 인덱스 `events_run_kind(run_id, kind)`는 `run_id` 없이 `kind='note'`만으로는 쓰이지 않아 647k 행을 모두 지나며 kind를 비교한다. 같은 모양의 조회가 명령 승인 note(`requestNotesSQL`)에도 있다.
- 사본 실험: 실제 DB를 `VACUUM INTO`로 복사한 3.6 GB 사본에 `CREATE INDEX events_kind ON events(kind)`를 만드는 데 0.6 s. `PendingChecks` 0.46 s → 0.13 s, 명령 승인 note 조회 0.44 s → 0.13 s. note만 뽑은 122 MB DB에서는 0.066 s이므로 남은 0.13 s는 note 55k 행의 JSON 해석이다.
- Task별 반복: `consoleRunRequestInbox`가 닫히지 않은 Goal의 Task마다 `RunRequests(goal, task)`를 한 번씩 호출해 1,064회, 0.18~0.24 s. 전체 DB에 run_request note는 4건이다. `telegram_notices`의 `telegramRunRequests`도 같은 Task별 호출이다.
- 제곱 루프: `consoleTaskRow`가 Task 한 행마다 전체 Task로 `done` 맵을 다시 만들고 전체 edge(1,156개)를 다시 돌아 deps·before·after를 고른다. 같은 방법으로 따로 재면 이 루프만 197~201 ms이고, 그 뒤 `consoleLinks`(선행 경로의 도달 집합으로 함의된 간선을 지우는 표시 계산)는 2 ms다. `consoleTasks` 전체는 한가할 때 0.34~0.45 s, 바쁠 때 1.2 s.
- 그 밖: `HumanMaestroNotices` 0.6 s(Task별 상관 부질의로 maestro run의 consult note를 json으로 거른다. 새 인덱스로는 줄지 않는다), `IssueCloseNotes` 0.15 s. 이 둘은 §3에 둔다.

결과(착륙 뒤 참이어야 하는 것):

1. `core/store/schema.sql`에 `events_kind(kind)` 인덱스가 있고 `store.Open`이 기존 DB에도 멱등으로 만든다. `kind='note'`만으로 거르는 조회(`PendingChecks`, `requestNotesSQL`을 쓰는 명령 승인 조회)의 쿼리 계획이 events 전체 스캔이 아니라 인덱스 탐색이다. 읽기 전용 연결은 schema를 적용하지 않으므로(§18.3) 인덱스는 그 프로젝트의 쓰기 Open(엔진 자식·`theora` 명령) 다음에 생긴다. 실행 계약 번호는 올리지 않는다(§5의 추가만 하는 변경).
2. 콘솔 받은함의 명령 승인 행과 Telegram의 명령 승인 알림은 미결 요청(승인도 결과도 없는 요청)을 한 번의 store 조회로 읽고 Task별로 나눈다. Task 수에 비례하는 반복 조회가 없다. 보이는 행·키·본문은 지금과 같다.
3. `consoleTaskRow`의 `done` 판정과 Task별 edge 분류는 `consoleTasks`가 한 번 만들어 모든 행이 공유하므로 행 생성 루프가 Task 수와 edge 수의 합에 비례한다. 그 뒤의 `consoleLinks`(도달 집합 계산, 측정 2 ms)는 바꾸지 않는다. deps·before·after·stage 값은 지금과 같다.

확인(착륙 뒤, 운영자):

- 엔진 부모와 UI를 재시작해 igor-theora DB가 쓰기 Open을 한 번 거친 뒤, 한가한 상태에서 `curl -o NUL -w "%{time_total}" http://127.0.0.1:7470/api/snapshot`을 세 번 실행해 기록한다. 착륙 전 같은 조건의 값은 1.70~1.91 s였다. 기대: 1 s 미만. 바쁜 기계의 절대값은 약속하지 않고 같은 조건의 전후 비교만 본다.
- 콘솔에서 언어를 한 번 바꿔 스켈레톤이 보이는 시간을 눈으로 확인하고 적는다.
- 측정에서 남는 큰 항목(`HumanMaestroNotices`)의 시간을 같은 방식으로 적어 §3의 후속 여부를 정한다.

## 1. 부족한 것

- 1-1 events에 `kind`를 앞세운 인덱스가 없다. §5의 기본 인덱스는 `runs_task(goal_id,task_id)`·`events_run_kind(run_id,kind)` 둘이며 run별 조회만 덮는다. 종류로 거르는 조회가 늘었는데(착륙 확인 요청, 명령 승인) 그 조회는 전체 스캔이다.
- 1-2 store의 명령 승인 조회는 `RunRequests(ref)`(Task 하나)와 `PendingRunRequests`(승인됐고 결과 없는 요청, 실행자용)만 있다. 받은함·Telegram이 원하는 "미결 요청 전체"를 한 번에 주는 조회가 없어 호출자가 Task마다 묻는다.
- 1-3 `consoleTaskRow`가 행 하나를 만들며 전체 Task·edge를 다시 돈다. 호출자 `consoleTasks`가 이미 전체 목록을 갖고 있는데 공유 자료를 넘기지 않는다. 뒤따르는 `consoleLinks`는 Task별 도달 집합을 한 번씩 만들며 측정 2 ms라 대상이 아니다.

## 2. 변경

### 2.1 `events-kind-index` — events(kind) 인덱스를 schema에 더한다

- `core/store/schema.sql` 끝의 인덱스 목록에 `CREATE INDEX IF NOT EXISTS events_kind ON events(kind);`를 더한다. `Open`이 schema를 멱등 적용하므로 기존 DB는 다음 쓰기 Open에서 인덱스가 생긴다. 열 추가 뒤에 만드는 인덱스가 아니므로 `fillDesignFields` 같은 보충 단계는 필요 없다.
- 비용: 3.6 GB 사본에서 생성 0.6 s(§0). 그 한 번은 해당 프로젝트의 첫 쓰기 Open에 든다.
- DESIGN §5: schema 본문 사본의 인덱스 줄과 "기본 인덱스 … 전체 스캔을 피한다" 문장에 `events_kind(kind)`와 그 이유(종류로 거르는 조회: 착륙 확인 요청·명령 승인 note)를 더한다.
- TESTS.md `StoreOpen`: 기존 DB(인덱스 없는 schema로 만든 파일)를 다시 Open하면 `sqlite_master`에 `events_kind`가 있고 기존 행이 유지된다는 문장을 더한다. `TestStoreOpen`에 그 경우를 더한다.

### 2.2 `inbox-reads` — 미결 명령 승인은 한 번에 읽고 행 생성 루프의 반복을 없앤다

- `core/store/run_requests.go`: 미결 요청 전체를 주는 메서드 하나를 더한다(`requestColumnsSQL+requestNotesSQL`에 Task 조건 없이 조회하고, 승인·결과가 있는 행은 SQL 또는 Go에서 뺀다. 이름은 §3.4의 금지어를 피한다). `RunRequests(ref)`·`PendingRunRequests`는 그대로 둔다(CLI `tasks`·실행자가 쓴다).
- `cmd/theora/console_inbox.go` `consoleRunRequestInbox`: 새 메서드로 한 번 읽어 `goal/task` 키로 묶고, 닫힌 Goal을 빼고 Task 순서대로 지금과 같은 행을 만든다.
- `cmd/theora/telegram_notices.go`: Task별 `telegramRunRequests`가 같은 한 번 읽기의 결과를 받도록 바꾼다. 알림 키·본문은 그대로다.
- `cmd/theora/console_snapshot.go` `consoleTasks`·`consoleTaskRow`: `done` 맵과 Task별 before·after edge 목록을 루프 밖에서 한 번 만들어 넘긴다. 행 필드와 값은 바꾸지 않는다. `consoleLinks`는 그대로 둔다.
- DESIGN §19.2 명령 승인 행 설명에 "미결 요청은 모든 Task를 한 번에 읽는다"를 한 문장으로 적는다.
- TESTS.md `RunApproval`에 "미결 요청 전체 조회는 승인·결과가 있는 요청을 빼고 모든 Task의 요청을 돌려준다"를 더하고, `TestRunApproval`에 두 Task의 요청 중 결정된 것이 빠지는 경우를 더한다. `ConsoleInbox`·`ConsoleTaskDepsAndStage`의 기존 검사는 바뀐 조회 경로에서 그대로 통과해야 한다(동작 불변의 확인).

## 3. 하지 않는 것

- 스냅샷을 SSE 접속 사이에 캐시하거나 증분으로 만들지 않는다. 먼저 쿼리 비용을 없애고 남는 시간을 재서 정한다.
- 전사 payload(model_request·tool_result 2.9 GB)의 보존·압축 정책은 바꾸지 않는다. §5의 append-only 규칙과 `events compact`가 따로 있다. 이 Goal 뒤에도 파일 크기는 그대로다.
- `HumanMaestroNotices`(0.6 s)·`IssueCloseNotes`(0.15 s)는 고치지 않는다. 둘은 run별 인덱스를 이미 쓰고, 비용은 Task별 상관 부질의와 note JSON 해석이다. 착륙 뒤 §0 확인의 측정값으로 후속 Goal 여부를 정한다.
- `/api/projects`(0.35 s)와 보드 읽기는 범위 밖이다.
- UI(JS)와 화면 모양은 바꾸지 않는다.

## 4. Task

두 Task는 서로의 결과를 쓰지 않고 같은 파일을 고치지 않는다(`docs/core/TESTS.md`만 둘이 고치며 충돌은 §4.8의 round가 푼다). 각 Task가 끝나면 엔진이 동작하는 상태다.

1. **`events-kind-index` — events(kind) 인덱스를 schema에 더한다** (production 1줄 + 테스트 + 문서). 읽기: 이 설계 §0~3, DESIGN §5(기본 인덱스·`Open`의 멱등 적용·§5 끝의 추가만 하는 변경 규칙), §18.3 출처별 읽기(읽기 전용 연결). 코드: `core/store/schema.sql`, `core/store/contract_store_open_test.go`. 부족한 것: 1-1. 완료 조건: §0 결과 1이 반영되고, `TestStoreOpen`에 인덱스 없는 기존 DB를 Open하면 `events_kind`가 생기고 행이 유지되는 경우가 있으며 gate가 통과한다. 리뷰 전 필수 검사는 Task 카드의 `checks`와 같은 `go test ./core/store -run '^TestStoreOpen$' -count=1`이다. 전체 검사는 gate가 한다. 변경 허용 경로: `core/store/schema.sql`, `core/store/contract_store_open_test.go`, `docs/core/design/05-storage.md`, `docs/core/TESTS.md`.
2. **`inbox-reads` — 미결 명령 승인은 한 번에 읽고 행 생성 루프의 반복을 없앤다** (production 약 30~50줄 순증·Task별 호출 제거). 읽기: 이 설계 §0~3, DESIGN §19.2 받은편지함 행, §19.4 Telegram 전송, §18.5 Task 보드(deps·before·after). 코드: `core/store/run_requests.go`, `cmd/theora/console_inbox.go`, `cmd/theora/telegram_notices.go`, `cmd/theora/console_snapshot.go`. 부족한 것: 1-2, 1-3. 완료 조건: §0 결과 2·3이 반영되고, `TestRunApproval`에 미결 전체 조회가 결정된 요청을 빼는 경우가 있고, `TestConsoleInbox`의 `InboxShowsRunRequest`·`TestConsoleData`의 `ConsoleTaskDepsAndStage`·`TestTelegramNotices`가 바뀐 경로에서 통과하며 gate가 통과한다. 리뷰 전 필수 검사는 Task 카드의 `checks`와 같은 `go test ./core/store -run '^TestRunApproval$' -count=1`, `go test ./cmd/theora -run '^(TestConsoleInbox|TestConsoleData|TestTelegramNotices)$' -count=1`이다. 전체 검사는 gate가 한다. 변경 허용 경로: `core/store/run_requests.go`, `core/store/contract_run_approval_test.go`, `cmd/theora/console_inbox.go`, `cmd/theora/console_snapshot.go`, `cmd/theora/telegram_notices.go`, `cmd/theora/console_inbox_contract_test.go`, `cmd/theora/console_snapshot_contract_test.go`, `docs/core/design/19-notify.md`, `docs/core/TESTS.md`.

설계자 확인: 위 리뷰 전 필수 검사 명령을 적힌 그대로 2026-10-26 main `3dcb0ce6`에서 실행해 모두 exit 0이었다(core/store 6.7 s, cmd/theora 21.2 s).
