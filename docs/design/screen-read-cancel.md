# 화면 읽기를 UI 종료와 함께 취소해 교체가 끝나게 한다 (screen-read-cancel)

UI가 바이너리 교체·재시작·정지로 종료할 때 `/events`의 `base` 읽기가 돌고 있으면 종료가 끝나지 않는다. 화면 출처(`screenSource`)의 읽기 ctx가 UI ctx와 무관한 `context.Background()`라서, 종료가 서버·요청을 닫아도 그 읽기는 계속되고 `joinWork`는 그 핸들러의 반환을 제한 시간 없이 기다린다. 화면 출처의 ctx를 UI ctx에서 파생시켜 종료 취소가 읽기까지 닿게 한다. 이 Goal이 보장하는 것은 "화면 읽기가 UI 종료를 무한히 막지 않는다"이며, 취소는 출처 ctx로 도는 데이터 조회에 SQLite step 경계에서 닿는다. 전체 종료 시간은 §15.6 종료 순서의 다른 정리에도 달려 있어 이 Goal의 보장이 아니다. 읽기를 빠르게 하는 일(snapshot-reads Goal)이나 종료 대기에 제한 시간을 두는 일은 하지 않는다.

## 0. 결과

사용자 결정(2026-10-26, 운영 세션): 콘솔이 `failed to fetch`가 된 원인을 덤프로 확정한 뒤, 화면 읽기를 serve ctx에 묶어 종료 때 취소되게 고치기로 했다.

사건(2026-10-26, igor-theora): 11:17 바이너리 교체 뒤 UI(`theora ui`)가 11:19:37 `ui shutdown forced` WARN을 남기고 끝나지 않았다. 7470 listener는 닫혔고 새 UI는 뜨지 않아 브라우저가 `failed to fetch`를 보였다. Delve로 받은 goroutine 덤프:

- 메인 goroutine: `serveConsoleControl` → `joinUI` → `joinWork`의 `workWG.Wait`.
- 기다리는 핸들러: `/events` 핸들러(`consoleSignals.events`)의 `screenSource.base` → `rebuild` → `snapshot` → store 조회가 SQLite 안(페이지 캐시 할당)에 머물러 있었다. 같은 출처의 `screenSource.work` goroutine은 `read` 잠금 대기였고, `database/sql`의 `Rows.awaitDone` goroutine은 ctx가 취소되지 않아 살아 있었다.
- 트레이·Telegram poll·알림 감시·wake·변경 허브는 모두 끝나 있었다. 이 DB는 3.8 GB(events 65만 행, payload 2.9 GB)라 `consoleSnapshot`이 수 분 걸릴 수 있다(원인 측정과 축소는 snapshot-reads Goal).

설계와 코드의 어긋남: DESIGN은 "읽기 전용 화면 읽기 작업은 이 대기의 조건이 아니며 옛 프로세스와 함께 끝난다"는 주장을 세 곳에 적는다(§3.2 동시성 원시 단락, §15.6 UI 자동 교체 단락, §18.9 포털 로그인 단락. 주장의 낱말 `옛 프로세스와 함께`·`대기의 조건이 아니`·`대기하지 않고`로 docs/core 전체를 검색한 결과이며 이 세 곳이 전부다). 실제로 그 읽기는 `/events` 핸들러 안에서 동기로 돌고 핸들러는 `consoleControl.handler`가 `workWG`에 접수한 작업이므로 대기의 조건이다. 핸들러가 끝나려면 읽기가 끝나야 하는데, 읽기의 ctx(`screenSource.ctx`)는 `context.Background()`에서 만들고 피드가 0이 될 때만 `cancel`하며, 피드 제거는 그 핸들러의 `defer`라 핸들러가 끝나야 실행된다. 종료가 읽기를 끊을 경로가 없다.

결과(착륙 뒤 참이어야 하는 것):

1. `consoleSignals`는 생성 때 UI ctx를 받아 들고, `screenSource`의 ctx는 그 ctx에서 `WithCancel`로 파생한다. UI ctx가 취소되면 모든 화면 출처의 읽기 ctx가 취소되고, `store`의 조회가 모두 그 ctx의 `QueryContext`·`QueryRowContext`로 돌므로 읽기는 다음 step 경계에서 오류로 끝나 `base`·`rebuild`가 반환한다. 보장 범위는 출처 ctx의 전파와 그 ctx로 도는 데이터 조회의 취소다. 취소 경계(고정 의존성 `modernc.org/sqlite v1.60.1`과 `database/sql` 기준): 아직 시작하지 않은 조회는 `database/sql`이 ctx 오류로 즉시 거부한다. `QueryContext`가 실행 중인 첫 step은 드라이버의 `interruptOnDone`이 `sqlite3_interrupt`로 끊는다. 결과 행을 읽는 중이면 `database/sql`의 `awaitDone`이 `Rows`를 닫아 다음 `Next`가 ctx 오류를 돌려준다. 그러나 `Next` 안에서 이미 돌고 있는 step 하나는 드라이버가 interrupt하지 않으므로 그 step이 끝난 뒤에 취소가 보인다. 따라서 화면 읽기는 "진행 중인 step 하나의 길이" 안에 취소를 보며, step의 길이는 조회 자체의 성질(전체 스캔 여부)로 snapshot-reads Goal이 줄인다. 출처 ctx 밖에서 도는 단계는 `snapshot` 첫머리의 `registry.open`(읽기 전용 `OpenReadOnly`)과 그 안의 `checkReadSchema`가 `db.Query`로 하는 표별 `SELECT … LIMIT 0` 일곱 개다. 이 단계는 ctx를 받지 않으며 상수 시간(행을 읽지 않는 열 검사)이라 취소 대상으로 두지 않는다. 그 다음 첫 ctx 조회(`ScreenLastSeq` 또는 `ScreenEvents`)가 취소된 ctx를 `database/sql`이 즉시 거부한다. 피드가 0이 될 때의 `cancel`은 지금과 같다.
2. 종료 중 `/events` 핸들러는 `base` 오류 경로(`: base read failed` 뒤 반환)로 끝나고 `joinWork`가 반환하므로, `ui shutdown forced` 뒤에도 서빙 함수가 정리를 마치고 돌아와 다음 바이너리의 UI를 띄운다. 전체 종료 시간은 §15.6 순서대로 HTTP Shutdown(최대 5초)·트레이 합류·다른 접수 작업(로그인·쓰기 핸들러)·Telegram·감시·허브 정리도 기다리므로 이 Goal은 그 상한을 약속하지 않는다. 이 Goal이 없애는 것은 화면 읽기 때문에 `joinWork`가 영원히 끝나지 않는 경우다. 종료 대기에는 지금처럼 제한 시간이 없다.
3. 취소된 화면 출처는 `failed`로 표시되어 그 뒤 `notice`·`work`가 다시 읽지 않는다(기존 `rebuild` 실패 처리와 같다). 종료 중이 아닌 때의 화면 읽기·피드·`screenRemove` 동작은 바뀌지 않는다.
4. DESIGN §3.2·§15.6·§18.9의 "읽기 전용 화면 읽기 작업은 이 대기의 조건이 아니며 옛 프로세스와 함께 끝난다" 문장은 세 곳 모두 "화면 읽기는 `/events` 핸들러 안에서 UI 작업 경계에 들며, UI ctx 취소가 출처 읽기 ctx로 전해져 다음 SQLite step 경계에서 조회가 끝나고 핸들러가 반환한 뒤 `joinWork`가 끝난다"로 바뀐다. 같은 주장이 설계에 두 가지로 남지 않도록 세 곳을 한 Task에서 고친다. §18.3 화면 데이터 단락에 출처 ctx가 UI ctx에서 파생한다는 한 문장을 둔다.

확인(착륙 뒤, 운영자):

- 콘솔 엔진 메뉴의 `UI 재시작`을 큰 DB(igor-theora)에서 브라우저 탭이 열린 채 실행하고, `ui.log`에 `ui shutdown forced`가 남더라도 새 UI가 7470을 다시 열어 콘솔이 돌아오는지 확인한다. 이전에는 이 상황에서 UI가 끝나지 않았다.
- 교체 뒤 `.theora/runtime/ui.pid`가 새 pid로 바뀌고 옛 pid 프로세스가 없는지 확인한다.

## 1. 부족한 것

- 1-1 `consoleSignals`(`console_events.go`)에 수명 ctx가 없다. `newConsoleSignals()`는 인자 없이 만들고, `screenSource`(`screen_rows.go`)는 `context.Background()`에서 자기 ctx를 만든다. UI ctx를 소유하는 `consoleControl`은 signals를 받지만 그 ctx를 signals에 전하지 않는다. §3.2는 "실행을 취소하고 끝까지 기다릴 주체를 분명히" 하라고 하는데, 화면 읽기의 취소 주체가 없다.
- 1-2 DESIGN §3.2·§15.6·§18.9가 화면 읽기를 종료 대기 밖으로 적고 있어 코드와 다르다. 이 문장을 믿고 종료 순서를 설계하면 같은 결함이 다시 생긴다. 한 곳만 고치면 설계 안에 상반된 종료 계약이 남는다.
- 1-3 `TESTS.md` `UILifecycle`의 종료 검사(`caseUIShutdownWork`: `OAuth`·`write` 두 종류의 join·forced)에 화면 읽기 중 종료가 없다. 화면 읽기가 접수 작업으로 대기에 드는데 그 경우를 검사하지 않아 이 결함이 통과했다.

## 2. 변경

### 2.1 `screen-source-ctx` — 화면 출처 ctx를 UI ctx에서 파생한다

- `cmd/theora/console_events.go`: `consoleSignals`에 `ctx context.Context` 필드를 두고 `newConsoleSignals(ctx)`가 받는다. `screenSource`(`screen_rows.go`)는 `context.WithCancel(s.ctx)`로 자기 ctx를 만든다. 다른 로직은 바꾸지 않는다.
- 호출자: `ui_lifecycle.go` `serveConsole`과 `run_control.go`는 이미 갖고 있는 UI ctx를 넘긴다. `ui.go` `uiHandler`(테스트 전용 진입)는 `newConsoleControl`에 넘기는 것과 같은 `context.Background()`를 넘긴다. 테스트의 `newConsoleSignals()` 호출(cmd/theora 안 17개 `_test.go`)은 그 테스트가 `newConsoleControl`에 넘기는 ctx와 같은 ctx를 넘긴다. 종료 fixture(`checkUIWorkJoin`·`checkUIWorkClose`·`newUIShutdown`)처럼 자식 ctx를 따로 취소하는 곳은 control과 같은 그 자식 ctx를, control을 만들지 않는 곳은 `t.Context()`를 넘긴다. 생성자 인자 추가 외의 변경은 없다.
- 취소 뒤 동작은 기존 경로를 그대로 쓴다. `snapshot`의 데이터 조회(`ScreenLastSeq`·`ScreenEvents`·`ScreenRuns`·`consoleSnapshot` 안의 조회)는 모두 ctx를 받는 `QueryContext`류이므로 결과 1의 경계에서 오류를 돌려주고, `rebuild`가 `failed`를 세우고 피드에 종료를 알리며, `/events` 핸들러는 `base` 오류 분기로 반환한다. 새 분기·상태·제한 시간을 더하지 않으며, 드라이버가 interrupt하지 않는 `Next` 안의 step을 끊기 위해 드라이버 내부에 손대지 않는다(step 길이는 snapshot-reads Goal의 몫).
- DESIGN §3.2(`03-budgets.md` 동시성 원시 단락), §15.6(`15-engine.md` UI 자동 교체 단락), §18.9(`18-console.md` `POST /provider/portal` 단락)의 "읽기 전용 화면 작업은 … 대기의 조건이 아니며(대기하지 않고) 옛 프로세스와 함께 끝난다"를 결과 4의 문장으로 바꾼다. §18.3(`18-console.md` 화면 데이터 단락)에 "출처의 읽기 ctx는 UI ctx에서 파생하여 UI 종료가 진행 중 조회를 중단한다"를 한 문장으로 적는다.
- `TESTS.md` `UILifecycle` 항목에 "화면 base 읽기가 돌고 있어도 UI ctx 취소가 출처 읽기 ctx를 취소해 `/events` 핸들러가 반환하고 join이 끝난다"를 더한다. `ui_lifecycle_contract_test.go` `caseUIShutdownWork`에 종류 `screen`을 더한다: `screenSource.load`를 주입해 전달받은 ctx의 `Done`까지 막고, `/events` 요청을 핸들러로 보낸 뒤 UI ctx를 취소하면 핸들러가 반환하고 `joinWork`가 끝나야 한다. 주입한 `load`가 받은 ctx가 UI ctx 취소로 끝나는지가 검사의 핵심이다(파생이 없으면 `load`가 영원히 막혀 join이 끝나지 않는다). 이 검사는 ctx 전파와 핸들러 합류를 확인하며 SQLite 드라이버의 step 경계 동작은 검사하지 않는다(결과 1에 적은 드라이버 동작은 고정 의존성의 코드로 확인한 사실이다).

## 3. 하지 않는 것

- 종료 대기(`joinWork`)에 제한 시간을 두지 않는다. §3.2가 쓰기·브라우저·포털 잠금을 새 UI와 겹치지 않게 하려고 둔 규칙이며, 읽기는 취소로 끝나므로 제한 시간이 필요 없다.
- `Next` 안에서 도는 SQLite step을 끊기 위해 `modernc.org/sqlite`를 올리거나 드라이버 내부(`interrupt`)를 호출하지 않는다. 취소 경계는 step이며 step 길이는 조회의 성질이다.
- `registry.open`·`OpenReadOnly`·`checkReadSchema`에 ctx를 넣지 않는다. 상수 시간의 스키마 조회이며 core/store 전체 Open 경로의 서명을 바꾸는 일은 이 Goal의 범위 밖이다.
- 전체 UI 종료 시간의 상한을 약속하거나 재지 않는다.
- 요청 ctx(`r.Context()`)를 출처 ctx로 쓰지 않는다. 출처는 여러 `/events` 연결이 공유하므로 한 브라우저의 단절이 다른 연결의 읽기를 끊어서는 안 된다.
- 화면 읽기 자체를 빠르게 하거나 스냅샷을 캐시하지 않는다(snapshot-reads Goal).
- `screenRemove`의 피드 0 `cancel`, `work`의 pending 합치기, `failed` 처리는 바꾸지 않는다.
- UI(JS)는 바꾸지 않는다.

## 4. Task

Task가 하나이므로 그 Task의 독립 리뷰가 Goal 리뷰다.

1. **`screen-source-ctx` — 화면 출처 ctx를 UI ctx에서 파생한다** (production 약 5줄 변경 + 테스트 호출 인자 17개 파일 + 테스트 1종 + 문서). 읽기: 이 설계 §0~3, DESIGN §3.2 동시성 원시 단락, §15.6 UI 자동 교체 단락, §18.3 화면 데이터, §18.9 포털 로그인 단락. 코드: `cmd/theora/console_events.go`, `cmd/theora/screen_rows.go`, `cmd/theora/ui_lifecycle.go`, `cmd/theora/ui.go`, `cmd/theora/run_control.go`, `cmd/theora/ui_lifecycle_contract_test.go`. 부족한 것: 1-1, 1-2, 1-3. 완료 조건: §0 결과 1~4가 반영되고, `TestUILifecycle`의 `caseUIShutdownWork`에 종류 `screen`이 있어 UI ctx 취소로 막힌 `load`가 풀려 join이 끝나는 것을 검사하며 gate가 통과한다. 리뷰 전 필수 검사는 Task 카드의 `checks`와 같은 `go test ./cmd/theora -run '^(TestUILifecycle|TestConsoleScreen)$' -count=1`이다. 전체 검사는 gate가 한다. 변경 허용 경로: `cmd/theora/console_events.go`, `cmd/theora/screen_rows.go`, `cmd/theora/ui_lifecycle.go`, `cmd/theora/ui.go`, `cmd/theora/run_control.go`, `newConsoleSignals()`를 부르는 `cmd/theora/*_test.go`(카드의 allowed 목록), `docs/core/design/03-budgets.md`, `docs/core/design/15-engine.md`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`.

설계자 확인: 위 리뷰 전 필수 검사 명령을 적힌 그대로 2026-10-26 main `df9d2ab0`에서 실행해 exit 0이었다(14.9 s).
