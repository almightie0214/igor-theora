# 화면은 바뀐 것만 즉시 받아 갱신한다 (screen-push)

화면 갱신을 엔진 tick에서 떼어 낸다. 어느 프로세스든 SQLite에 커밋하거나 `run.state`를 쓰면 "어느 프로젝트의 어느 표가 바뀌었다" 한 줄이 UI 서버로 바로 간다. UI 서버는 보드·머리·로그는 바뀐 것을 데이터로 만들어 브라우저에 push하고, 그 밖의 패널은 바뀐 표 이름만 알려 보이는 패널이 그 표에 걸릴 때만 그 패널을 다시 읽게 한다. 브라우저 연결이 새로 열리면 같은 스트림의 첫 이벤트로 기준 데이터를 받는다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**관측 (운영 세션, 2026-10-17, main e26d7036, UI 127.0.0.1:7470).**
- 엔진 자식은 tick이 끝날 때마다 wake 포트에 붙은 클라이언트에 개행 한 바이트를 쓴다 (`child_signals.go`의 `AfterTick` → `port.tick()`, `wake.go:57`). 운영 설정 `tick_interval`이 5s라 실측 약 5.6초 간격이다 (`/events`를 40초 관찰).
- UI 서버는 그 바이트를 한 바이트씩 읽어(`consoleWakeRead`) 바이트마다 브라우저에 `changed`를 보낸다. 브라우저는 `changed`마다 `refreshSignal` → `refresh()`로 현재 프로젝트 `/api/snapshot`(0.7~1.5초, 182KB)·`/api/quotas`를 읽고 보이는 화면을 다시 그린다 (`console.js:1399` 근처). 공유 UI의 다른 프로젝트 출처는 그 출처들을 묶은 SSE 하나(`console.js:2184` 근처)가 같은 `refreshSignal`을 불러 현재 프로젝트까지 다시 읽는다. 바뀐 것이 없어도 5.6초마다 전체를 다시 읽는다.
- `/api/*` 읽기는 작은 응답도 약 270ms다. `consoleTasks`(`console_snapshot.go:351`)가 Goal·Task마다 쿼리를 따로 낸다: 운영 DB 복사본(Goal 193, Task 564, run 5,915)에서 `TaskExecution` 564회 약 35ms, `Runs` 564회 약 65ms, `goalIssueCloseFailure`의 merge·goal_review run 이벤트 557회 약 37ms.
- 읽기는 트랜잭션 없이 여러 쿼리로 하고 끝에 실행 세대가 바뀌었으면 409 `execution command generation changed`를 돌려준다 (`consoleExecutionUnchanged`). 시작 클릭이 느린 읽기 도중 세대를 올리면 읽기가 409로 실패하고 브라우저가 원문을 토스트로 띄운다 (명령은 성공). `/api/project-board`는 출처 오류를 `partial`로 바꿔 200을 준다 (`console_project_data.go:93-108`).
- Task 시작 명령(`POST /execution`)은 응답에 프로젝트 전체 스냅샷을 다시 계산해 붙인다 (`consoleExecutionWriteView`). 같은 명령을 CLI로 내리면 0.17초였다.
- 그 밖의 주기 폴링: UI 감시의 60초 강제 갱신·10초 재접속(`watchTicks`), 브라우저 60초 갱신(`syncPolling`), 설계 채팅 스트림 150ms DB 폴링(`designStreamUpdates`), 설계 진행 로그 2초 폴링(`design.js`), UI 자기 교체 5초 확인(`consoleUIExit`, 처음 본 뒤 15초 조건 `ui_lifecycle.go:84-93`).
- 쓰기 주체: 엔진 자식(Task 전이, run, 에이전트 이벤트 등 대부분), 부모(부모 상태 `state.go:34`, 종료 이유 `parent_signals.go:78-87`, 부모 Maestro `parent.go:295-308`), UI 서버(실행 명령, 설정, 설계 채팅 등. 다른 출처의 DB도 명령마다 열고 닫는다 `console_execution.go:143-151`), CLI 명령(`tasks.go`·`compare.go`·`run_control.go` 등이 각자 Store를 열고, 쓴 뒤 wake 포트에 접속만 하고 닫는다). `run.state`는 엔진 `writeRunState`(`core/engine/run_state.go:77`)와 부모 `writeParentState`가 쓴다.
- 쓰는 SQLite 드라이버 `modernc.org/sqlite` v1.58.0은 연결마다 `RegisterPreUpdateHook`(표 이름)·`RegisterCommitHook`·`RegisterRollbackHook`을 제공한다. commit 훅은 커밋이 끝나기 전에 불리고, 커밋이 실패하면 그 뒤 rollback 훅이 불린다. `conn.Close`는 훅을 풀지 않는다 (`pre_update_hook.go`, `conn.go`).

**사용자 결정 (2026-10-17).**
- 화면은 tick이 아니라 변경이 생기면 바로 갱신한다. 1ms 폴링 같은 것이 아니다.
- 변경 감지는 SQLite 커밋 훅으로 한다 (성능이 나쁘지 않다면).
- 보드·머리·로그처럼 자주 바뀌는 것은 데이터로 push하고 브라우저가 다시 요청하지 않는다. 그 밖의 패널(Task 상세의 brief·run 목록·관련 파일, Goal 설계·spec, 사용량 쿼터, 설계 채팅 목록·턴·큐, 완료·사용량 페이지)은 그 패널에 걸린 표가 바뀌었을 때만 그 패널을 다시 읽는다.
- 공유 UI의 다른 프로젝트 출처도 같은 방식으로 push한다.
- 규칙은 둘이다: 연결이 (다시) 열리면 기준 데이터를 한 번 받는다. 에이전트 이벤트 본문은 보내지 않고 로그 요약 줄만 보낸다 (모델 요청 평균 27KB·최대 1.15MB).
- 일련번호·대기열 상한·묶어 보내기는 넣지 않는다. 문제가 보이면 그때 더한다.

**결과.**
1. 쓰기용 Store(`store.Open`)는 커밋된 트랜잭션마다 바뀐 표 이름 집합을 프로세스에 하나 등록된 알림 함수에 넘긴다 (함수가 없으면 훅도 걸지 않는다). 알림은 그 커밋이 다른 연결에서 보이게 된 뒤에 나간다. commit 훅 뒤 커밋이 실패하면 그 표가 알려질 수 있다 (거짓 알림은 다시 읽어도 같은 결과라 무해하다). 롤백한 트랜잭션은 알리지 않는다. Store를 닫을 때 남은 알림을 보내고 훅을 푼다.
2. 공유 UI 서버(한 컴퓨터에 하나, 7470)는 변경 줄을 받는 로컬 포트 하나를 열고 그 주소를 `~/.theora/ui-changes.addr`(프로젝트 목록 `projects.json`과 같은 곳)에 쓴다. 엔진 자식·부모·CLI는 커밋 알림과 `run.state` 쓰기(표 이름 `"run.state"`)를 그 주소로 한 줄 `{"project":"<경로>","tables":[...]}` 보낸다 (주소 파일이 없거나 접속이 안 되면 버린다). `theora project add`는 등록 뒤 `{"project":"<경로>","tables":["projects"]}`를 보내 UI가 출처 목록을 다시 읽게 한다. UI 서버 자신의 쓰기와 DB 밖 상태 변경(받은편지함 숨김 파일, 비동기 로그인 완료·실패)은 같은 처리로 바로 들어간다 (표 이름 대신 `"inbox.hidden"`·`"login"`). 엔진이 꺼져 있어도 화면은 알림을 받는다.
3. UI 서버는 알림마다 그 출처의 스냅샷을 다시 만들어 마지막으로 보낸 것과 비교하고, 달라진 Task·Goal 행과 머리 부분(engine·control·execution·counts·inbox·judge)만 SSE `rows`(출처 id 포함)로 보낸다. 바뀐 run의 머리(열림·끝남·gate 관계)와 마지막으로 보낸 seq 뒤 이벤트 요약 줄을 `/api/log`와 같은 형식으로 SSE `log`로 보낸다. 바뀐 표 이름은 SSE `tables`(출처 id 포함)로 보낸다. 다시 만들기는 출처마다 한 번에 하나이고, 그동안 온 알림은 끝난 뒤 한 번 더 만든다. 다시 만들기가 실패하면 그 출처를 구독한 스트림을 닫는다 (브라우저가 다시 붙어 기준 데이터를 받는다).
4. SSE 스트림이 열리면 첫 이벤트로 그 스트림이 구독한 출처들의 기준 데이터(`base`: 스냅샷·보드 행)를 보내고, 그 뒤 3의 이벤트를 순서대로 보낸다. 브라우저는 `base`로 상태를 바꾸고 `rows`·`log`를 그 자리에 반영하며, 이 때문에 보드·머리·로그를 다시 읽지 않는다. `base`를 받으면(처음 열 때와 다시 붙을 때) 열린 Task 로그(`after` 이후)와 보이는 비-push 패널을 한 번 다시 읽어 끊긴 동안의 변경을 메운다. `tables`는 보이는 패널의 표 목록(§2 `browser-board`의 표)과 겹칠 때만 그 패널 하나를 다시 읽는다.
5. `consoleTasks`는 Goal·Task 수와 상관없이 정해진 횟수의 쿼리로 지금과 같은 행을 만든다. 읽기 도중 실행 세대가 바뀌면 읽기 쪽이 다시 읽는다(최대 3회) — 출처별 보드 읽기는 `partial`로 바꾸기 전에 다시 읽는다.
6. `POST /execution` 응답은 접수 여부·세대·control만 담고 스냅샷을 계산하지 않는다. 바뀐 행은 3·4로 온다.
7. 주기 폴링이 없다: UI 감시 60초 강제 갱신, 브라우저 60초 갱신, 설계 스트림 150ms 폴링, 설계 진행 로그 2초 폴링, UI 자기 교체 5초 확인. 엔진 연결의 10초 재접속(엔진 켜짐·꺼짐 표시용)만 남는다. 엔진 tick 끝 개행은 이 Goal에서 그대로 둔다 (옛 UI가 착륙 사이에 쓰므로). UI는 그 개행이 올 때마다 그 출처를 다시 만들어 비교한다 (옛 판본 보조: 옛 판본 엔진·부모의 알림 없는 쓰기를 메운다. 바뀐 것이 없으면 아무것도 보내지 않으므로 브라우저는 다시 읽지 않는다). 엔진 연결이 붙거나 끊길 때도 그 출처를 한 번 다시 만든다. tick·개행·옛 판본 보조는 후속 Goal tick-free-engine이 함께 지운다.

**범위 밖.** 엔진 tick 자체와 `tick_interval`, `port.tick` (후속 Goal tick-free-engine). gate 명령 실행 중 출력. Telegram 알림 주기.

**확인 방법.** 완료 조건 테스트(§2), Task gate exit 0. 착륙 뒤 운영 세션이 UI를 새 판본으로 바꾼 뒤 `/events`를 1분 관찰해 엔진이 한가할 때 이벤트가 없음을, Task 하나를 시작해 클릭 → 행 반영과 로그 줄 도착 시각을, 엔진을 멈춘 상태에서 CLI `theora goal stop`이 화면에 반영되는 것을 남긴다. 사람이 화면에서 보드·Task 상세·로그·설계 채팅·다른 프로젝트 보드를 확인한다.

## 1. 부족한 것

1. Store에 커밋 알림이 없다 (`core/store/store.go`의 `Open`).
2. 화면 신호가 엔진 tick 끝 개행 한 바이트이고, 엔진을 거치지 않는 쓰기(엔진이 꺼진 동안의 CLI, 부모)와 무엇이 바뀌었는지가 전달되지 않는다. UI 자기 쓰기 뒤 알림은 경로마다 `c.signals.publish(1)`을 부른다 (`console_write.go:132`, `console_execution.go:129`·`:315`, `console_lifecycle.go:197`, `console_provider.go:64`).
3. 브라우저는 알림마다 현재 프로젝트까지 전체를 다시 읽는다. 행 단위 반영 경로가 없다 (실행 명령 응답의 `applyExecution`만 예외).
4. `consoleTasks`가 N+1이고, 읽기 쪽 409를 브라우저가 토스트로, 보드는 partial 오류 카드로 보인다.
5. `/execution` 응답이 전체 스냅샷을 계산한다.
6. §0의 주기 폴링들.

## 2. Task

### commit-notice — 쓰기 Store가 커밋된 표 이름을 알린다

읽을 것: 본 설계 §0·§1, DESIGN §5(`docs/core/design/05-storage.md`), DESIGN §3.2(goroutine 규칙, `docs/core/design/03-budgets.md`), DESIGN §3, `core/store/store.go`, modernc `pre_update_hook.go`·`conn.go`·`sqlite.go`(`HookRegisterer`, go mod 캐시의 `modernc.org/sqlite@v1.58.0`).

구현:
- `store.SetCommitNotifier(func(dbPath string, tables []string))`(프로세스에 하나)를 더한다. 설정돼 있으면 `store.Open`이 만드는 Store는 자기 연결 생성 경로(Store 전용 connector)에서 새 물리 연결마다 preupdate·commit·rollback 훅을 건다. 연결이 버려지거나 바뀌면 그 연결의 훅을 푼다. 설정돼 있지 않으면 훅이 없다. `OpenReadOnly`는 훅을 걸지 않는다.
- preupdate 훅은 트랜잭션 동안 표 이름을 모은다. commit 훅은 모은 집합을 대기 칸으로 옮기고 알림 goroutine에 신호만 보낸다 (commit 훅 안에서 알림 함수를 부르지 않는다). rollback 훅은 아직 대기 칸에 가지 않은 집합을 버린다. 자동 커밋 문장도 같다.
- 알림 goroutine은 Store의 연결을 얻은 **상태에서** 대기 칸을 꺼내 비우고, 연결을 놓은 뒤 알림 함수를 부른다 (풀 크기가 1이라 연결을 얻었다는 것은 꺼낸 커밋이 모두 끝났다는 뜻이다). 같은 표가 쌓이면 합친다. 표 이름은 정렬해 중복 없이 넘긴다.
- `Close`는 남은 대기 칸을 알린 뒤 goroutine을 끝내고 훅을 풀고 DB를 닫는다 (CLI가 종료 전에 알림을 보내게).
- DESIGN §3.2에 두 예외를 더한다: 프로세스 시작 때 한 번 설정하는 커밋 알림 함수(전역 상태), Store 알림 goroutine(생성: 알림이 설정된 Open, 종료: Close). DESIGN §5에 커밋 알림 단락을 더한다.
- production 약 100줄. 전체 검사는 gate가 한다. implementer는 `go test ./core/store -run 'CommitNotice' -count=1`과 아래 벤치마크만 돌린다.

완료 조건 테스트 (`core/store/changes_test.go`, 새):
- `TestStoreCommitNotice`: 한 트랜잭션에서 tasks 삽입·runs 갱신·events 삽입 → 알림 한 번 `["events","runs","tasks"]`. 롤백 → 알림 없음. 트랜잭션 밖 단일 쓰기 → 그 표 하나. 알림 함수 안에서 같은 파일을 `OpenReadOnly`로 열어 방금 쓴 행이 보인다.
- `TestStoreCommitNoticeOrder`: 첫 커밋의 commit 훅 직후 두 번째 쓰기를 시작해 그 커밋을 훅 안에서 멈춘 상태로, 첫 알림에 두 번째 커밋의 표가 섞이지 않는다.
- `TestStoreCommitNoticeAfterReconnect`: database/sql이 연결을 새로 만든 뒤에도 알림이 오고, 버린 연결의 훅이 풀려 있다.
- `TestStoreCloseFlushesNotice`: 쓰기 직후 `Close`하면 `Close`가 끝나기 전에 알림이 불린다.
- `BenchmarkAppendEventCommitNotice`: 알림 있음·없음으로 `AppendEvent`를 잰다. summary에 두 결과 원문을 남긴다. 알림이 있을 때 쓰기 시간이 대략 10% 넘게 늘면 ask_user로 알린다.

변경 허용 경로: `core/store/store.go`, `core/store/changes.go`(새), `core/store/changes_test.go`(새), `docs/core/design/05-storage.md`, `docs/core/design/03-budgets.md`.
touches: `core/store/store.go`, `core/store/changes.go`, `docs/core/design/03-budgets.md`. deps: 없음.

brief — 왜: 화면을 tick이 아닌 실제 변경으로 갱신하려면 쓰기 154곳에 알림을 넣는 대신 커밋 한 곳에서 바뀐 표를 알아야 한다. 무엇을: 쓰기 Store가 커밋마다 바뀐 표 이름을 프로세스의 알림 함수에 넘긴다. 어떻게: Store 전용 connector에서 연결마다 modernc 훅을 걸고, 연결을 쥔 채 대기 칸을 꺼낸 뒤 놓고 알린다.

### fast-board-read — 보드 읽기를 정해진 횟수의 쿼리로 하고 세대 경합은 다시 읽는다

읽을 것: 본 설계 §0·§1, DESIGN §3, DESIGN §17.11의 콘솔 읽기 단락(`docs/core/design/17-11-console.md`), `cmd/theora/console_snapshot.go`(`consoleSnapshot`·`consoleTasks`·`consoleEdgeSources`), `cmd/theora/console_execution_view.go`(`consoleExecutionTask`·`consoleExecutionUnchanged`), `cmd/theora/issue_notice.go`(`goalIssueCloseFailure`), `cmd/theora/console_api.go`(`consoleErrorCode`), `cmd/theora/console_project_data.go`(`consoleProjectRows`·partial), `core/store/execution_schema.go`(`TaskExecution`), `core/store/console.go`, `core/store/tasks.go`(Task 순서), `core/store/edges*.go`.

구현:
- Store에 한 번에 읽는 메서드를 더한다: 모든 Goal의 Task와 실행 상태(지금 `TaskExecution`이 Task마다 읽는 열과 goal_review run id), 모든 Goal의 간선, issue 닫기 실패 note(merge·goal_review run의 `kind='note'` 중 `issue_close_failed`가 있는 것)를 각각 쿼리 하나로. 이름에 금지어를 쓰지 않는다.
- `consoleTasks`는 이 메서드들과 기존 `Goals`·`TaskTimes`·`LatestTaskRuns`만 써서 지금과 같은 행을 만든다. Goal·Task별 store 호출이 없다. 다른 Goal의 선행 Task(`consoleEdgeSources`)도 읽어 둔 Task 목록에서 찾는다. issue 닫기 실패는 지금처럼 Goal의 Task를 id 순으로 보며 실패 note가 있는 **첫 Task**의 마지막 note를 고른다.
- 읽기 API(`/api/snapshot`, `/api/task/…`, `/api/goal/…` 등 `consoleErrorCode`로 409를 내는 GET)는 `store.ErrExecutionGeneration`이면 처음부터 다시 읽는다 (최대 3회, 그래도면 409). `/api/project-board`·`/api/projects`의 출처별 읽기도 오류를 `partial`로 바꾸기 전에 같은 재시도를 한다.
- production 약 150줄. 전체 검사는 gate가 한다. implementer는 `go test ./cmd/theora -run 'Console|Board|Project' -count=1`과 `go test ./core/store -count=1`만 돌린다.

완료 조건 테스트:
- `TestConsoleTasksSameRows` (`cmd/theora`): Goal 3개(다른 Goal 간 의존, goal-review, 서로 다른 Task 두 개에 issue 닫기 실패 note, 실행 선택·goal review run 포함) fixture에서 바뀐 `consoleTasks` 결과가 바꾸기 전 구현으로 만든 기대 JSON(테스트에 고정)과 같다.
- `TestConsoleReadRetriesGeneration` (`cmd/theora`): 첫 읽기 도중 세대를 한 번 올리도록 끼운 fixture에서 `/api/snapshot`이 200이고 새 세대를 담는다. 매번 올리면 409다. `/api/project-board`도 같은 fixture에서 그 출처가 partial 없이 들어간다.
- store 새 메서드 각각의 단위 테스트 (`core/store`).
- 기존 `TestConsole*`는 고치지 않고 통과한다.

변경 허용 경로: `cmd/theora/console_snapshot.go`, `cmd/theora/console_execution_view.go`, `cmd/theora/issue_notice.go`, `cmd/theora/console_api.go`, `cmd/theora/console_project_data.go`, `cmd/theora/console_projects.go`, `cmd/theora/console_board_read_test.go`(새), `core/store/console.go`, `core/store/console_read_test.go`(새), `docs/core/design/17-11-console.md`.
touches: `cmd/theora/console_snapshot.go`, `cmd/theora/console_execution_view.go`, `cmd/theora/console_project_data.go`, `core/store/console.go`. deps: 없음.

brief — 왜: 보드 한 번 읽기에 Goal·Task마다 쿼리 1,700회 가까이 들어 모든 읽기가 수백 ms이고, 그 사이 시작 클릭이 세대를 바꾸면 읽기가 409(보드는 partial)로 실패한다. 무엇을: 같은 행을 정해진 횟수의 쿼리로 만들고, 세대 경합은 읽기 쪽이 다시 읽는다. 어떻게: Store 일괄 읽기 메서드로 `consoleTasks`가 메모리에서 조립하고, 읽기 API와 출처별 보드 읽기가 `ErrExecutionGeneration`이면 최대 3회 다시 읽는다.

### change-hub — 모든 쓰기 프로세스가 바뀐 표를 UI 서버에 바로 알린다

읽을 것: 본 설계 §0·§1, DESIGN §17.8(`docs/core/design/17-08-wake.md`), DESIGN §17.11, DESIGN §3, `cmd/theora/main.go`(프로세스 시작), `cmd/theora/ui_lifecycle.go`(`serveConsoleControl`), `cmd/theora/console_events.go`(`consoleSignals`·`watchTicks`·`projectStream`), `cmd/theora/console_projects.go`(출처 목록), `cmd/theora/parent_signals.go`(`runtimePath`), `cmd/theora/state.go`(`writeParentState`), `core/engine/run_state.go`(`writeRunState`), `core/engine/types.go`(`Deps`), 위 다섯 `c.signals.publish(1)` 호출 위치.

구현:
- UI 서버: 변경 줄을 받는 로컬 TCP 포트(127.0.0.1, 임의 포트) 하나를 열고 그 주소를 `~/.theora/ui-changes.addr`(`projects.json`과 같은 디렉터리, 0600, temp+rename)에 쓴다. 종료 때 그 파일이 아직 자기 주소면 지운다. 받은 줄(`{"project":"<절대 경로>","tables":[문자열…]}`, 64KiB 이하, 형식이 틀리면 버림)은 출처 id로 바꿔 허브 처리 함수에 넘긴다. `tables`에 `projects`가 있으면 출처 목록을 다시 읽는다.
- 모든 theora 프로세스(엔진 자식·부모·CLI·UI): `main`에서 명령을 고르기 전에 `store.SetCommitNotifier`를 설정한다. UI 프로세스는 허브 처리 함수를 바로 부르고, 그 밖의 프로세스는 DB 경로에서 프로젝트를 구해 `~/.theora/ui-changes.addr`로 접속해 한 줄 쓰고 닫는다 (파일 없음·접속 실패는 버림, 접속 제한 시간 짧게). `theora project add`는 등록 성공 뒤 `projects` 줄을 보낸다.
- DB 밖 상태 변경도 같은 허브 처리 함수로 넣는다: 받은편지함 숨김 파일 쓰기(`console_inbox.go`)는 `inbox.hidden`, 비동기 로그인 완료·실패(`console_provider.go`)는 `login`.
- `run.state` 쓰기: 엔진 `writeRunState`와 부모 `writeParentState`가 성공한 뒤 같은 알림을 표 이름 `"run.state"`로 보낸다 (엔진은 `Deps`에 넘긴 함수로).
- 허브 처리 함수는 이 Task에서는 `publish(1)`이다 (브라우저 동작은 지금과 같고 tick 대신 실제 변경에 반응한다). 다섯 곳의 `c.signals.publish(1)`은 허브 처리 함수로 대신한다 (Store 커밋으로 이미 알려지는 곳은 지우고, DB 밖 변경은 위 이름으로).
- 엔진 연결(`watchTicks`): 연결이 붙거나 끊길 때 그 출처를 허브 처리 함수에 넣는다 (부모의 종료 이유는 자식 연결 끊김과 함께 온다). 받은 바이트(tick 끝 개행)마다 그 출처를 허브 처리 함수에 넣는다 (옛 판본 보조: 옛 판본 엔진·부모가 알림 없이 쓴 것을 메운다. 이 Task에서는 `changed`가 되고, `screen-rows`부터는 비교해 바뀐 것만 보낸다). 엔진 tick 끝 개행은 그대로 둔다 (옛 UI용). tick-free-engine `no-tick`이 개행과 보조를 지운다.
- DESIGN §17.8·§17.11에 변경 줄 형식, 주소 파일, 옛 판본 보조와 그 제거 시점을 적는다.
- production 약 180줄. 전체 검사는 gate가 한다. implementer는 `go test ./cmd/theora -run 'Hub|UIEvents|Events|Signals|Wake|Child' -count=1`만 돌린다.

완료 조건 테스트 (`cmd/theora/change_hub_test.go`, 새):
- `TestHubReceivesEngineCommit`: 자식 엔진 fixture의 Task 전이 커밋 → UI 허브가 그 출처와 `tasks`를 받는다. 커밋 없이 tick만 돌면 아무것도 받지 않는다.
- `TestHubReceivesCLIWithoutEngine`: 엔진이 꺼진 상태에서 실제 CLI 쓰기 명령 하나(`theora goal stop` 등)를 돌리면 허브가 그 표를 받는다.
- `TestHubReceivesParentState`: 부모가 종료 이유를 쓰면 허브가 `run.state`를 받는다.
- `TestHubAddressFileLifecycle`: UI가 시작하면 주소 파일을 쓰고, 종료하면 지운다. 다른 UI가 쓴 주소는 지우지 않는다.
- `TestHubProjectAdd`: UI가 떠 있을 때 `theora project add`로 새 프로젝트를 등록하면 UI가 출처 목록을 다시 읽고, 그 프로젝트의 CLI 쓰기를 받는다.
- `TestHubNonDBSignals`: 받은편지함 숨김과 로그인 완료가 허브 처리 함수를 부른다.
- `TestUIEventsOnEngineConnection`: tick 개행 하나에 그 출처의 허브 처리 한 번(옛 판본 보조), 엔진 연결 끊김에 한 번. 개행이 바이트마다 여러 번 처리되지 않는다 (지금 `consoleWakeRead`는 바이트마다 처리한다).

변경 허용 경로: `cmd/theora/main.go`, `cmd/theora/ui_lifecycle.go`, `cmd/theora/console_events.go`, `cmd/theora/console_projects.go`, `cmd/theora/change_hub.go`(새), `cmd/theora/change_hub_test.go`(새), `cmd/theora/state.go`, `cmd/theora/run.go`, `cmd/theora/child_signals.go`, `cmd/theora/project.go`, `cmd/theora/console_write.go`, `cmd/theora/console_execution.go`, `cmd/theora/console_lifecycle.go`, `cmd/theora/console_provider.go`, `cmd/theora/console_inbox.go`, `core/engine/run_state.go`, `core/engine/types.go`, `docs/core/design/17-08-wake.md`, `docs/core/design/17-11-console.md`.
touches: `cmd/theora/main.go`, `cmd/theora/ui_lifecycle.go`, `cmd/theora/console_events.go`, `cmd/theora/change_hub.go`, `cmd/theora/state.go`, `core/engine/run_state.go`. deps: `commit-notice`.

brief — 왜: 화면 신호가 엔진 tick 끝 개행이라 바뀐 것이 없어도 오고, 엔진을 거치지 않는 쓰기(엔진이 꺼진 동안의 CLI, 부모)는 화면에 닿지 않는다. 무엇을: 어느 프로세스든 커밋·`run.state` 쓰기를 UI 서버에 바로 알린다. 어떻게: UI가 변경 포트를 열고 `~/.theora/ui-changes.addr`에 주소를 쓰며, 모든 프로세스가 Store 커밋 알림으로 그 주소에 한 줄을 보낸다. 옛 판본 엔진은 tick 개행으로 보조한다.

### screen-rows — UI 서버가 기준 데이터·바뀐 행·로그 줄·표 이름을 SSE로 보낸다

읽을 것: 본 설계 §0·§1, DESIGN §17.11(콘솔), DESIGN §17.29(로그 줄 요약), DESIGN §3, `cmd/theora/console_events.go`(`stream`·`projectStream`), `cmd/theora/change_hub.go`, `cmd/theora/console_snapshot.go`, `cmd/theora/console_project_data.go`(출처별 보드 행), `cmd/theora/console_log.go`(`/api/log`의 run 머리·`open`·`header`·이벤트 요약), `core/store/task_log.go`, `core/store/events.go`.

구현:
- Store에 seq 뒤 이벤트를 run 상관없이 읽는 메서드(본문 없이 요약에 필요한 열)와 run id 목록으로 run을 읽는 메서드를 더한다.
- 허브 처리 함수: 출처마다 스냅샷(현재 프로젝트는 `consoleSnapshot`, 다른 출처는 출처별 보드 행)을 다시 만들어 마지막으로 보낸 것과 비교해 달라진 Task·Goal 행(키 goal/id)·사라진 키·달라진 머리 부분을 SSE `rows`로 보낸다. 바뀐 run(표 `runs`)과 마지막 seq 뒤 이벤트로 run별 `/api/log` 형식 항목(머리와 새 이벤트 요약)을 만들어 SSE `log`로 보낸다 (이벤트가 없는 run 머리 변화, 마지막 이벤트 뒤 `FinishRun`만 있는 경우 포함). 받은 표 이름을 SSE `tables`로 보낸다. 모두 출처 id를 담는다.
- SSE 스트림이 열리면(`/events`와 출처 묶음 `/events?project=…`) 첫 이벤트로 그 스트림의 출처들 기준 데이터 `base`(스냅샷·보드 행·출처별 마지막 seq)를 보내고, 그 뒤 위 이벤트를 순서대로 보낸다. 같은 스트림에서 보내므로 기준과 변경의 순서가 뒤집히지 않는다.
- 다시 만들기는 출처마다 한 번에 하나이며, 그동안 온 알림은 끝난 뒤 한 번 더 만든다. 실패하면(세대 경합을 3회 넘김 등) 그 출처를 구독한 스트림을 닫는다.
- 브라우저가 아직 새 이벤트를 쓰지 않으므로 이 Task에서는 `changed`도 지금처럼 함께 보낸다.
- production 약 200줄. 전체 검사는 gate가 한다. implementer는 `go test ./cmd/theora -run 'Screen|Events' -count=1`과 `go test ./core/store -count=1`만 돌린다.

완료 조건 테스트 (`cmd/theora/screen_rows_test.go`, 새):
- `TestScreenRowsOnlyChanged`: Task 둘 중 하나의 상태를 바꾸는 커밋 → `rows`에 그 Task 행 하나와 바뀐 counts만 있다. 바뀐 것이 없는 알림 → `rows` 없음. note 하나만 추가해 Goal의 issue 경고나 받은편지함이 바뀌면 그 Goal 행·inbox가 `rows`에 있다.
- `TestScreenLogEntries`: 이벤트 셋 추가 → `log`에 그 셋의 요약 줄이 seq 순으로 있고 본문(모델 요청 `Items` 등)은 없다. 이벤트 없는 새 run과 마지막 이벤트 뒤 `FinishRun`만 있는 run의 머리 변화도 `log`에 온다. 형식이 `/api/log`와 같다.
- `TestScreenBaseFirst`: 스트림을 열면 첫 이벤트가 `base`이고 그 뒤 커밋의 `rows`가 온다.
- `TestScreenOtherSourceRows`: 출처 묶음 스트림에서 다른 프로젝트의 커밋이 그 출처 id의 `rows`로 온다.
- `TestScreenRebuildFailureClosesStream`: 다시 만들기가 실패하면 그 출처 스트림이 닫힌다.
- `TestScreenRowsRebuildOnceAfterBusy`: 다시 만드는 동안 알림 셋 → 다시 만들기는 한 번 더뿐이다.

변경 허용 경로: `cmd/theora/console_events.go`, `cmd/theora/change_hub.go`, `cmd/theora/console_snapshot.go`, `cmd/theora/console_project_data.go`, `cmd/theora/console_log.go`, `cmd/theora/screen_rows.go`(새), `cmd/theora/screen_rows_test.go`(새), `core/store/task_log.go`, `core/store/events.go`, `core/store/screen_log_test.go`(새), `docs/core/design/17-11-console.md`.
touches: `cmd/theora/console_events.go`, `cmd/theora/screen_rows.go`, `core/store/events.go`. deps: `change-hub`, `fast-board-read`.

brief — 왜: 브라우저가 알림마다 전체를 다시 읽지 않으려면 서버가 바뀐 것을 데이터로, 기준 데이터와 같은 순서로 보내야 한다. 무엇을: 스트림 첫 `base`, 이후 스냅샷 차이 `rows`, run 머리·새 이벤트 요약 `log`, 표 이름 `tables`. 어떻게: 출처마다 마지막으로 보낸 스냅샷·seq를 기억해 비교하고, 다시 만들기는 출처마다 하나, 실패는 스트림을 닫아 다시 붙게 한다.

### browser-board — 브라우저가 기준·행을 반영하고 패널만 표 이름으로 다시 읽는다

읽을 것: 본 설계 §0·§1, DESIGN §17.11, DESIGN §3, `cmd/theora/console/console.js`(`refresh`·`refreshSignal`·`syncPolling`·`applyExecution`·`readBoard`·`boardData`·`view`·`refreshTask`·`quotas`), `cmd/theora/console/execution.js`, `cmd/theora/console/design.js`(목록·턴·큐 읽기), `cmd/theora/console_execution.go`·`console_execution_view.go`(`/execution` 응답), `cmd/theora/console_api.go`(Task·Goal 상세 API), 기존 `.mjs` 테스트와 그것을 띄우는 Go 테스트(`console_done_test.go` 등의 `consoleModuleDir` 방식).

구현:
- `base`·`rows`를 `state.snapshot`(현재 프로젝트)과 `state.browse`(공유 보드의 출처별 행)에 반영하고 보이는 화면(보드·그래프·머리·Task 상세의 사실 줄·Goal 상세의 진행)만 다시 그린다. 다시 그리기가 다시 읽기를 부르지 않게 한다 (지금 `view()`의 읽기를 피하는 그리기 경로).
- `log`: 열린 Task의 run이고 요약 모드면 지금 `drawLogRun` 경로로 머리·줄을 반영하고 `state.after`를 올린다 (Task 로그는 이 Task에서 push로 옮긴다). 원문 모드(`raw`)는 비-push 패널로 보고 `events`·`runs`가 바뀌면 지금처럼 `/log/`를 읽는다.
- `tables`에 `projects`가 있으면 프로젝트 목록(`/api/projects`)을 다시 읽고 외부 출처 구독을 다시 짠다 (새 출처의 `base`가 그 스트림으로 온다). `login`이 있으면 설정의 계정 패널과 진행 중 로그인 상태(`/api/settings`, `loginDone`)를 다시 읽는다.
- 외부 출처 구독(`syncPolling`)은 보드·프로젝트 화면뿐 아니라 완료 화면이 외부 출처를 보일 때도 그 출처를 구독한다.
- `base`를 받으면(처음·다시 붙을 때) 열린 Task 로그를 `state.after` 이후로 한 번 읽고 보이는 비-push 패널을 한 번 다시 읽는다.
- `tables`: 보이는 패널마다 표 목록을 하나의 고정 표로 둔다 — Task 상세 brief·run 목록·관련 파일(`tasks`·`runs`·`events`), Goal 설계·spec(`goals`·`tasks`), 사용량 쿼터(`quotas`·`login`), 설계 채팅 목록·턴·큐(`design_chats`·`design_turns`·`design_attachments`·`runs`), 완료 페이지(`tasks`·`goals`·`runs`), 사용량 페이지(`runs`·`model_usage`·`judge_usage`), 받은편지함(`inbox.hidden`), 비교 목록·보고서(`goals`·`tasks`·`runs`·`task_edges`·`events`). 겹치는 패널 하나만 지금의 읽기 함수로 다시 읽는다.
- spec 전제: 이 Task는 운영 세션이 모든 프로젝트의 `theora run` 부모·자식이 `change-hub` 이후 판본임을 확인한 뒤에만 시작한다. 확인은 각 프로젝트 `.theora/data/run.state`의 `parent.binary_revision`(부모)과 최상위 `binary_revision`(자식)이 `change-hub`의 병합 commit을 포함하는지 `git merge-base --is-ancestor <change-hub merged_commit> <revision>`(exit 0)으로 보고, 그 원문을 `docs/core/acceptance/screen-push-evidence.md`에 적는다 (`theora status`는 부모 코드가 바뀐 경우에만 부모 판본을 보이므로 쓰지 않는다) (옛 판본 부모의 종료 기록과 옛 판본 자식의 비-push 표 변경은 알림이 없어, 브라우저의 전체 다시 읽기를 지우기 전에 옛 판본이 없어야 한다). Goal 시작은 `screen-rows`까지만 선택하고, 이 Task와 `browser-log`는 확인 뒤 운영 세션이 시작한다. implementer는 이 확인을 대신하지 않는다.
- `changed`에 따른 전체 다시 읽기, 브라우저 60초 갱신(`syncPolling`의 `setInterval(refreshSignal,60000)`), UI 감시 60초 강제 갱신을 지운다. 서버는 `changed`를 더는 보내지 않는다 (`screen-rows`가 함께 보내던 것). 처음 열 때와 다시 붙을 때는 `base`를 쓰고 따로 전체를 읽지 않는다.
- `/execution` 응답은 `project`·`scope`·`action`·`target`·`accepted`·`generation`·`control`·오류만 담고 스냅샷을 계산하지 않는다. `execution.js`는 세대만 반영하고 행은 `rows`로 받는다.
- production 약 220줄(JS 대부분). 전체 검사는 gate가 한다. implementer는 `go test ./cmd/theora -run 'Console|Execution|Done|Engine|Rows' -count=1`만 돌린다 (`.mjs`는 이 Go 테스트들이 띄운다).

완료 조건 테스트:
- `console_rows_test.mjs`(새, `console_rows_test.go`가 기존 방식으로 띄운다): `base` 뒤 `rows` 하나가 보드 행 하나와 counts만 바꾸고 `fetch`를 부르지 않는다. 다른 출처의 `rows`가 공유 보드의 그 출처 행을 바꾼다. `log`가 열린 Task 로그에 줄을 덧붙이고 `fetch`를 부르지 않는다. `tables`에 `design_turns`만 있으면 설계 채팅 패널이 보일 때만 그 패널을 한 번 읽고 보드는 읽지 않는다. `model_usage`만 있으면 사용량 페이지가 보일 때만 읽는다. 다시 붙어 온 `base`가 상태를 바꾸고, 열린 로그를 `after` 이후로 한 번 읽는다. 원문 로그 모드에서 `events`가 오면 `/log/`를 읽고 요약 줄을 섞지 않는다. `projects`가 오면 목록을 다시 읽고 새 출처를 구독한다. `login`이 오면 설정 계정 패널을 다시 읽는다 (성공·실패 둘 다). 비교 화면에서 `runs`가 오면 비교 API만 다시 읽는다. 완료 화면이 외부 출처를 보일 때 그 출처의 `rows`로 완료 행이 바뀐다.
- `TestExecutionResponseWithoutSnapshot` (`cmd/theora`): `/execution` 성공 응답에 `snapshot`이 없고 `generation`·`control`이 있다.
- `console_project_route_test.mjs`·`console_execution_test.mjs`의 응답 snapshot 적용 단언은 "응답은 세대만 반영, Task 행은 뒤따르는 `rows`로 바뀐다"로 바꾼다.

변경 허용 경로: `cmd/theora/console/console.js`, `cmd/theora/console/execution.js`, `cmd/theora/console/design.js`, `cmd/theora/console/views.js`, `cmd/theora/console_events.go`, `cmd/theora/screen_rows.go`, `cmd/theora/console_execution.go`, `cmd/theora/console_execution_view.go`, `cmd/theora/console_rows_test.mjs`(새), `cmd/theora/console_rows_test.go`(새), `cmd/theora/console_execution_test.mjs`, `cmd/theora/console_project_route_test.mjs`, `cmd/theora/console_execution_test.go`, `docs/core/design/17-11-console.md`.
touches: `cmd/theora/console/console.js`, `cmd/theora/console/execution.js`, `cmd/theora/console_execution_view.go`, `cmd/theora/screen_rows.go`. deps: `screen-rows`.

brief — 왜: 지금 브라우저는 알림마다 전체를 다시 읽고, 시작 명령 응답도 전체 스냅샷을 계산한다. 무엇을: `base`·`rows`·Task `log`를 그 자리에 반영하고, 그 밖의 패널은 걸린 표가 바뀔 때만 그 패널을 다시 읽으며, 명령 응답은 세대만 준다. 어떻게: SSE 처리기와 패널별 고정 표 목록을 더하고, `changed` 전체 읽기·60초 갱신·응답 스냅샷을 지운다.

### browser-log — 설계 진행 로그가 push로 이어지고 스트림·UI 교체가 알림을 기다린다

읽을 것: 본 설계 §0·§1, DESIGN §17.11, DESIGN §17.29, DESIGN §3, `cmd/theora/console/console.js`(`loadLog`·`drawLogRun`·`state.after`), `cmd/theora/console/design.js`(진행 로그 2초 폴링, terminal 처리), `cmd/theora/console_design_stream.go`(`designStreamUpdates`), `cmd/theora/ui_lifecycle.go`(`consoleUIExit`·15초 조건), `cmd/theora/console_events.go`.

구현:
- 브라우저: 설계 진행 로그(설계 run)를 `log` 이벤트로 반영하고 2초 폴링을 지운다.
- `designStreamUpdates`는 150ms 주기 대신 허브 알림에서 설계 관련 표(`design_chats`·`design_turns`·`runs`·`events`)가 바뀔 때 읽는다. keepalive는 30초 그대로이고 keepalive 뒤에 DB를 읽지 않는다.
- `consoleUIExit`의 5초 주기 대신 `run.state` 알림에 `/ui/update` 조건을 보고, 처음 준비를 본 때부터 15초 뒤 확인 한 번을 예약한다 (그 사이 알림이 없어도 교체된다).
- production 약 100줄. 전체 검사는 gate가 한다. implementer는 `go test ./cmd/theora -run 'Console|Rows|DesignStream|UIExit|Lifecycle' -count=1`만 돌린다.

완료 조건 테스트:
- `console_rows_test.mjs`에 더한다: 설계 진행 로그가 `log`로 덧붙고 2초 폴링 타이머가 없다.
- `TestDesignStreamWaitsForChange` (`cmd/theora`): 알림 없이 keepalive 시간이 지나도 스트림 DB 읽기가 없다 (읽기 횟수를 세는 fixture). 설계 run 이벤트 커밋 알림 뒤 새 조각이 온다.
- `TestUIExitOnStateNotice` (`cmd/theora`): 새 UI 판본 준비를 알리는 `run.state` 알림 한 번 뒤 추가 쓰기 없이 15초(가짜 시계) 뒤 교체가 시작된다.

변경 허용 경로: `cmd/theora/console/console.js`, `cmd/theora/console/design.js`, `cmd/theora/console_design_stream.go`, `cmd/theora/ui_lifecycle.go`, `cmd/theora/console_events.go`, `cmd/theora/console_rows_test.mjs`, `cmd/theora/console_rows_test.go`, `cmd/theora/console_design_stream_test.go`, `cmd/theora/ui_lifecycle_test.go`, `docs/core/design/17-11-console.md`.
touches: `cmd/theora/console/design.js`, `cmd/theora/console_design_stream.go`, `cmd/theora/ui_lifecycle.go`. deps: `browser-board`.

brief — 왜: 설계 진행 로그는 2초, 설계 스트림은 150ms, UI 교체 확인은 5초마다 바뀐 것이 없어도 읽는다. 무엇을: 설계 진행은 `log` push로 잇고, 설계 스트림과 UI 교체 확인은 알림이 올 때만 읽는다. 어떻게: 설계 진행의 `log` 처리, 허브 알림 구독, UI 교체 15초 확인 예약.

## 3. 설계 리뷰 네 질문

1. 엔진 밖 행위자: 사람이 DB를 직접 고치거나 theora 밖 도구가 쓰면 알림이 없다. 브라우저를 다시 열면(`base`) 보인다. UI가 꺼져 있으면 알림은 버려지고, UI가 켜지면 브라우저가 `base`를 받는다.
2. 엔진 자기 수정: 착륙마다 재빌드된다. 엔진 tick 끝 개행을 이 Goal에서 남겨 두므로, 옛 UI(교체 전)는 지금처럼 tick으로 갱신된다. 새 UI는 허브 알림을 받는다. 옛 판본 엔진·부모(다른 프로젝트 포함)의 알림 없는 쓰기는 tick 개행마다 그 출처를 다시 만들어 비교하는 옛 판본 보조가 메운다 (변경마다 출처 스냅샷 전체를 비교하므로 놓친 알림은 다음 비교가 메운다). 후속 Goal tick-free-engine의 `no-tick`이 tick과 보조를 함께 지우기 전에 운영 세션이 각 프로젝트의 `theora run` 부모·자식 판본을 `theora status`로 확인하고, 옛 판본이면 사람이 부모를 다시 띄운다. 각 Task는 화면이 계속 갱신되는 상태로 끝난다: `change-hub`까지는 `changed` → 전체 읽기, `screen-rows`는 `changed`를 함께 보내고, `browser-board`에서 바꾼다.
3. 전환: DB·설정은 그대로다. 새 파일 `~/.theora/ui-changes.addr`만 생긴다.
4. 다른 Goal: G-193 console-standard의 남은 Task(`settings-controls`·`design-chat`·`standard-sweep`·goal-review)가 `console.js`·`views.js`·`design.js`·`console.css`를 touches로 가진다. `browser-board`·`browser-log`가 `console.js`·`design.js`를 touches에 넣어 파일 대기가 순서를 정한다. G-196/G-197 goal-review와 겹치는 파일은 없다. 후속 tick-free-engine의 `no-tick`은 tick과 `port.tick`을 함께 지우며 이 Goal의 `change-hub`에 의존한다.
