# DB 쓰기가 겹쳐도 엔진이 죽지 않고 기다린다 (db-write-wait)

_revision 2 (2026-10-23): r1 지적 반영. 읽기 전용 대상을 함수 이름으로 골라서, 쓰기 함수 안에서 호출 인자로 쓰기를 끈 분기(`CheckExecution` → `executionSelection(apply=false)`)를 빠뜨렸다. 기준을 "열 때 이번 호출이 쓰지 않기로 정해진 transaction"으로 바꾼다. 그래서 그 분기도 `ReadOnly`로 연다. 자기 DSN으로 쓰기 Store를 만드는 store 테스트 fixture(`runsStoreWithDefinition`)도 같은 DSN 함수를 쓴다. `TestRunControl`의 경합 주입은 잠금을 잡기 전으로 옮긴다. 새 테스트는 sleep 대신 경합 순서를 맞춰 기다린다. §20.1의 "잠금 쓰기까지 rollback" 문구도 바꾼다._

_revision 3 (2026-10-23): r2 지적 반영. 두 지적(인자로 쓰기가 정해지는 `MarkDesignTurnsRead`의 빈 목록 분기 누락, 리뷰 중 착륙한 `ensureCacheTrigger`의 16번째 가짜 잠금)은 원인이 같다. 규칙을 적용한 결과를 특정 head의 고정 목록으로 범위에 박았다. 범위를 규칙과 찾는 방법으로 정하고, 구현자가 구현 시점 head의 `core/store` 전체에 적용한다. 목록은 e85aa979 기준의 참고로만 둔다. 다른 지적(테스트의 짧은 한도가 A의 진행을 정해 지금 코드도 통과할 수 있음)은 경합 쓰기를 기다리지 않는 연결(`busy_timeout=0`)로 넣어 결과가 시각과 무관하게 정해지도록 바꾼다. 기다린 뒤 최신 상태를 읽는지도 따로 단언한다._

_revision 4 (2026-10-23): r3 지적(`MergeQuota`의 빈 관측, `SetGoalReviewTouches`의 빈 files처럼 입력만으로 쓰지 않는 경로가 규칙 1에 걸리는데 12곳 수정 금지와 부딪힘)을 보고 4차 점검을 했다. r1→r3의 흐름: 함수 이름 분류(r1) → "호출이 쓰지 않기로 정해진 transaction"(r2) → 그 규칙이 쓰기 함수의 빈 입력 경로까지 끌어들임(r3). 원인은 r2에서 규칙 1을 "호출 인자로 쓰기가 정해지면"으로 넓힌 것이다. 그래서 쓰기 함수마다 퇴화 입력을 분석해야 했다. `ReadOnly`의 목적은 사용자 요청대로 읽기 조회가 쓰기를 기다리지 않게 하는 것이다. 규칙 1을 "쓰는 경로가 없는 읽기 함수와, 호출자가 검사만 하는 모드를 고르는 분기"로 좁힌다. 쓰기 함수의 빈 입력·no-op 경로는 쓰기 transaction으로 둔다. 짧게 잠금을 잡고 끝날 뿐이다. 이에 따라 r3에서 더한 `MarkDesignTurnsRead`의 빈 목록 분기 특례를 뺀다. 콘솔은 빈 목록을 400으로 거부한다. grep 예시의 깨진 역슬래시도 고친다._

## 0. 결과

사용자 요청(2026-10-23): 콘솔에서 Goal 9개를 한꺼번에 시작하자 G-358 하나가 `target engine not ready: context deadline exceeded`로 거부됐다. 원인을 설명받은 뒤 "전수조사해보자", 조사 결과를 보고 "조사 결과대로 immediate 전환 + 읽기 전용 5곳 + 가짜 잠금 UPDATE 제거로 Goal 초안 만들고 설계 리뷰까지 진행해줘"라고 했다.

관측(증거: `.theora/evidence/db-write-wait/`):

- 16:26:33 엔진 실행 자식이 `apply transition: database is locked (5) (SQLITE_BUSY)`로 끝났다. 부모가 약 10초 뒤 다시 띄웠고 16:26:45에 `execution.json`이 다시 생겼다. 그 사이 콘솔의 시작 요청은 엔진 준비를 10초 기다리다(`waitConsoleExecution`) 거부됐다. 같은 시각 콘솔은 Goal 시작을 DB에 쓰고 있었다. 같은 BUSY가 run.log에 다섯 번 있다. 자식 종료는 10/18, 10/23 11:37, 10/23 16:26 세 번이고, 나머지 두 번은 `save provider quota`(`MergeQuota`)의 WARN이다(`busy-lines.txt`, `child-exit-20261023-1626.txt`).
- 원인: `core/store` `Store.ApplyTransition`은 `BeginTx(ctx, nil)`로 deferred transaction을 연다. Task를 먼저 읽고 나중에 쓴다. WAL에서 읽은 뒤 다른 프로세스가 commit하면, 쓰기로 넘어가는 순간 SQLite는 `busy_timeout`을 기다리지 않고 BUSY를 돌려준다. 읽어 둔 내용이 이미 낡았기 때문이다. 콘솔·엔진 부모·엔진 자식은 같은 DB 파일을 쓰는 서로 다른 프로세스다.
- 전수조사(`core/store`의 `BeginTx` 62곳과 `db.Begin` 6곳, e85aa979 기준):
  - **읽고 나서 쓰는 transaction 12곳**은 지금도 같은 BUSY로 실패할 수 있다. `ApplyTransition`, `Answer`, `Retry`, `GrantBudget`, `Tell`, `TellOnce`, `AddBriefing`, `CloseGoal`, `ReplaceRequestPayloads`, `MergeQuota`, `SetGoalIssueIfMissing`, `SetGoalIssue`가 그렇다.
  - **16곳은 맨 앞에 가짜 쓰기를 둬서 이 문제를 손으로 피한다.** 열을 자기 자신으로 다시 쓰는 UPDATE(`SET <열>=<같은 열>`, `WHERE 0` 포함)다. `UPDATE design_chats SET id=id`, `UPDATE run_control SET id=id WHERE id=1`, `UPDATE runs SET status=status`, `UPDATE tasks SET updated_at=updated_at`, `UPDATE design_turns SET id=id …`, `UPDATE design_chats SET id=id WHERE 0`, `UPDATE runs SET id=id WHERE 0` 같은 문장이다. 위치는 `telegramChat`, `AcceptDesignTurn`, `designChatForWrite`, `AnswerDesignChoice`, `fillDesignSources`, `addDesignChatModel`, `ensureCacheTrigger`, `FinishDesignReviewRegistration`, `lockExecutionRequest`, `StartGoalReviewRun`, `SetGoalReviewTouches`, `StopGoalReviewRun`, `UpdateGoalTx`, `SetRunControl`, `beginRunRequest`, `finishRun`다. 함수마다 따로 둔 규칙이라 새 함수 12곳은 빠뜨렸고, 새 코드는 계속 같은 문장을 더한다(`ensureCacheTrigger`는 이 초안을 리뷰하는 동안 착륙했다). 이 가짜 쓰기는 commit 훅에 실제로 바뀌지 않은 표의 변경 신호도 만든다. 비서 조회가 같은 가짜 쓰기 때문에 화면 갱신을 계속 되부른 적이 있다(`docs/design/assistant-read-only.md`).
  - **읽기 전용이어야 할 transaction 6곳**에 `ReadOnly` 표시가 없다. 쓰는 경로가 없는 읽기 함수 5곳(`FindDesignRequest`, `DesignChat`, `DesignDeliveries`, `DesignDrafts`, `DesignReady`)과 검사만 하는 분기 1곳이다. 그 분기는 `CheckExecution`이 부르는 `executionSelection(apply=false)`로, 지금 가짜 잠금 쓰기만 하고 rollback하며 콘솔 실행 시작 전 검사가 부른다. 이미 `ReadOnly: true`인 곳은 `AttemptLedger`, `ReadDesignStream`, `RetroMetrics` 셋이다. 현재 프로젝트 콘솔은 쓰기 `Open` Store로 읽는다(`cmd/theora` `uiAtAddress`). 쓰기 함수가 읽은 내용이나 빈 입력 때문에 쓰지 않고 끝나는 경로(예: `StartGoalReviewRun`의 hash 불일치, `MergeQuota`의 빈 관측)는 쓰기 transaction으로 둔다.
  - transaction 안에서 외부 명령·git·네트워크·파일 작업·대기를 하는 곳은 없다. 가장 무거운 일은 `AcceptDesignTurn`의 첨부 검사(CPU)다.
- 드라이버 modernc.org/sqlite v1.60.1은 DSN `_txlock=immediate`를 받는다(`sqlite.go`의 `_txlock` 처리). `ReadOnly`가 아닌 `BeginTx`는 `begin immediate`로 열고, `ReadOnly` transaction은 deferred로 둔다(`tx.go`).

결과로 바꿀 것:

- **쓰기 Store의 쓰기 transaction은 시작할 때 writer 잠금을 잡는다.** 다른 프로세스가 쓰는 중이면 `busy_timeout`(5초) 안에서 기다렸다가, 잠금을 얻은 뒤 최신 상태를 읽고 쓴다. 읽고 나서 쓰는 transaction이 다른 프로세스의 commit 때문에 곧바로 BUSY로 실패하는 일이 없어진다. 규칙은 연결 설정 한 곳(`_txlock=immediate`)에 두고, 함수마다 가짜 쓰기를 두지 않는다.
- **읽기 조회는 `ReadOnly`로 연다.** 쓰는 경로가 없는 읽기 함수와, 호출자가 검사만 하는 모드를 고르는 분기가 여기에 든다. 이런 transaction은 다른 프로세스가 쓰는 중에도 기다리지 않고 읽는다(WAL). 쓰기 함수는 입력이 비어 쓰지 않고 끝나더라도 쓰기 transaction으로 연다.
- **가짜 잠금 쓰기를 모두 지운다.** 범위는 위 목록이 아니라 구현 시점 head의 `core/store`(테스트 제외)에서 열을 자기 자신으로 다시 쓰는 UPDATE 전부다. 바뀐 행이 없는 표의 변경 신호도 함께 사라진다. 실제로 행을 바꾼 표의 신호는 그대로다. 행 존재 확인을 가짜 쓰기의 영향 행 수로 하던 `designChatForWrite`는 같은 transaction의 대화 조회 결과(`sql.ErrNoRows`)로 판정한다.
- 바꾸지 않는 것:
  - 엔진이 store 오류에서 멈추는 방식(오류를 위로 올리고 자식이 끝나면 부모가 다시 띄움)은 그대로다. 이번 변경은 BUSY가 나는 경우 자체를 없앤다. 5초를 넘게 기다리면 BUSY가 나는 것도 그대로다.
  - 콘솔의 엔진 준비 대기 10초, `busy_timeout` 5000, 연결 하나(`SetMaxOpenConns(1)`)도 그대로다.
  - 손으로 `BEGIN IMMEDIATE`를 쓰는 open 보충(`addRunModelColumn`, `fillNullSeq`, `ensureExecutionSchema`, `model_usage`)과 `retryLocked`는 그대로다. 읽기 전용 Store(`OpenReadOnly`)도 그대로다.
- 확인:
  1. 새 계약 테스트 `TestWriterWait`(§2)가 gate에서 통과한다. 세 가지를 본다. (가) 읽고 나서 쓰는 store 함수의 읽기와 쓰기 사이에 다른 연결의 쓰기가 끼어들지 못하고, 함수는 성공한다. 이 표는 지금 코드에서 BUSY로 실패해야 한다. (나) 다른 연결이 쓰는 중에 시작한 store 함수는 기다렸다가 그 commit 뒤 상태로 진행한다. (다) `ReadOnly`로 여는 조회는 다른 연결이 쓰는 중에도 기다리지 않는다.
  2. 전체 검사는 gate가 한다.
  3. 착륙·재빌드 뒤 운영자가 run.log에서 `SQLITE_BUSY` 자식 종료가 다시 나오지 않는지 본다.

## 1. 부족한 것

- `core/store` `Open`의 쓰기 DSN: `_txlock`이 없어 모든 `BeginTx`가 deferred로 열린다.
- 읽고 나서 쓰는 12곳(§0)이 잠금 없이 읽는다.
- 가짜 잠금 쓰기(§0, e85aa979에서 16곳)가 같은 규칙을 함수마다 따로 둔다. 그 각각의 주석이 가짜 쓰기를 설명한다. DESIGN에 그런 문장을 두지 않는다는 규칙이 없어 새 코드가 계속 더한다.
- 읽기 전용이어야 할 transaction(§0, e85aa979에서 6곳)에 `ReadOnly` 표시가 없다. 연결 설정을 바꾸면 콘솔 조회와 실행 시작 전 검사가 writer 잠금을 기다리게 된다.
- `core/store` 테스트의 두 곳이 쓰기 Store 연결을 `Open`의 DSN과 따로 만든다. `TestRunControl`의 `controlConnector`와 fixture `runsStoreWithDefinition`이다. 그대로면 `_txlock`이 빠진다. `controlConnector`는 첫 쓰기 문장 직전에 다른 Store의 쓰기를 동기로 부른다. immediate에서는 이때 이미 잠금을 쥐고 있으므로 이 주입이 막힌다.
- DESIGN §5 머리 문단은 연결 pragma만 적고 transaction 시작 방식을 적지 않는다. §20.1은 입력 수용이 `designChatForWrite`의 writer 잠금을 먼저 얻는다고 적고, 거부가 "잠금 쓰기까지" rollback한다고 적는다.
- `docs/core/TESTS.md` core/store 절에 이 약속의 계약이 없다.

## 2. Task

**`writer-wait` — DB 쓰기가 겹쳐도 기다렸다 진행하게 한다** — §0 전부.

- `core/store` `Open`: 쓰기 DSN을 만드는 함수 하나를 두고 `_pragma` 셋과 `_txlock=immediate`를 넣는다. `Open`과, 쓰기 Store 연결을 직접 만드는 store 테스트(`TestRunControl`의 `controlConnector`, fixture `runsStoreWithDefinition`)가 이 함수를 쓴다. `OpenReadOnly` DSN은 바꾸지 않는다. 다른 패키지 테스트가 조회·fixture SQL용으로 여는 연결은 그대로 둔다.
- 범위는 규칙으로 정한다. 구현자는 구현 시점 head의 `core/store`(테스트 제외)에 있는 `BeginTx`·`Begin` 전부를 아래 두 규칙으로 분류해 적용한다. §0의 목록은 e85aa979 기준의 참고다. 리뷰 응답에 분류 결과(읽기 전용으로 연 곳, 지운 가짜 쓰기)를 함수 이름으로 적는다.
- 규칙 1: 쓰는 경로가 없는 읽기 함수와, 호출자가 검사만 하는 모드를 고르는 분기는 `BeginTx(ctx, &sql.TxOptions{ReadOnly: true})`로 연다. 하위 함수까지 보고 쓰는 경로가 없는지 판정한다. e85aa979 기준으로 읽기 함수 `FindDesignRequest`, `DesignChat`, `DesignDeliveries`, `DesignDrafts`, `DesignReady`와 `executionSelection`(`ReadOnly: !apply`)이 여기에 든다. 쓰기 함수(쓰는 경로가 하나라도 있는 함수)는 입력이 비거나 읽은 내용 때문에 쓰지 않고 끝나는 경로가 있어도 쓰기 transaction으로 연다.
- 규칙 2: 열을 자기 자신으로 다시 쓰는 UPDATE(`SET <열>=<같은 열>`, `WHERE 0` 포함)를 모두 지운다. 그것을 설명하는 주석도 지운다. 찾는 방법의 예: `grep -nE 'SET ([a-z_]+)=\1\b' core/store/*.go`. 이 패턴의 다른 일치(값을 바꾸는 `SET x=x+1` 같은 것)는 대상이 아니다. `designChatForWrite`는 대화 행 조회만 하고, 없으면 `sql.ErrNoRows`를 돌려준다. 이름은 바꾸지 않는다. `lockExecutionRequest`는 generation 검사만 남긴다. 이름은 그대로 두거나, 같은 diff 안에서 호출부 전부와 함께 바꾼다.
- 읽고 나서 쓰는 쓰기 함수(e85aa979에서 12곳)는 연결 설정이 덮으므로 따로 고치지 않는다.
- 테스트: `docs/core/TESTS.md` core/store 절에 `WriterWait — 쓰기 Store의 쓰기 transaction은 다른 프로세스가 쓰는 동안 기다렸다 그 commit 뒤 상태로 진행하고, 읽기 전용 조회는 다른 쓰기 중에도 기다리지 않는다. — DESIGN §5`를 더한다. top-level 테스트 `TestWriterWait` 하나로 검사한다.
  - 표 (가) 끼어든 쓰기: 쓰기 Store A의 연결을 테스트 연결로 감싼다. A가 Task 하나에 `ApplyTransition`을 부르고, transaction 안의 첫 조회가 끝나면 그 자리에서 B가 같은 DB의 다른 행을 바꾸려 한다. B는 `busy_timeout=0`인 별도 연결이라 잠금을 기다리지 않는다. 기대: A는 오류 없이 끝난다. B의 시도는 BUSY로 거절된다. A가 끝난 뒤 B가 다시 쓰면 성공하고, 두 변경이 모두 남는다.
    - 지금 코드에서는 A가 읽기만 하고 잠금이 없으므로 B가 commit한다. 그 뒤 A의 쓰기가 BUSY로 실패한다. 매번 같은 순서다.
    - 바뀐 코드에서는 A가 시작할 때 잠금을 쥐므로 B가 곧바로 거절된다. 결과는 시각과 무관하다.
  - 표 (나) 기다린 뒤 최신 상태: 별도 연결 C가 `BEGIN IMMEDIATE`로 A가 바꿀 Task의 선행 Task를 done으로 바꾼 채 commit하지 않는다. A는 선행이 모두 done이어야 허용되는 전이를 `ApplyTransition`으로 goroutine에서 부른다. A의 연결이 transaction 시작에 들어간 것을 테스트 연결이 알리면 C를 commit한다. 기대: A는 오류 없이 끝나고 전이가 저장된다. 즉 A는 C의 commit 뒤 상태를 읽었다. C가 commit하기 전에 A가 시작했든 뒤에 시작했든 기대는 같다.
  - 표 (다): 다른 연결이 `BEGIN IMMEDIATE`로 행을 바꾼 채 commit하지 않는 동안, A의 `DesignChat` 조회와 `CheckExecution`이 오류 없이 돌아온다. 이들이 잠금을 기다리면 5초 뒤 BUSY로 끝나므로 실패로 드러난다.
  - `TestRunControl`의 경합 주입(`controlConnection`의 `beforeWrite`)은 automatic Store가 writer 잠금을 잡기 전, 즉 transaction 시작 전에 다른 Store의 쓰기를 끝내도록 옮긴다. 이 테스트의 약속(경쟁 쓰기에서 최신 사용자 쓰기가 남는다)은 바꾸지 않는다.
- 문서: `docs/core/design/05-storage.md` §5 머리 문단의 연결 pragma 문장 뒤에 다음을 둔다. "쓰기 연결은 `_txlock=immediate`로 열어, `ReadOnly`가 아닌 transaction은 시작할 때 writer 잠금을 잡는다. 그래서 읽은 뒤 다른 프로세스가 commit해 쓰기로 넘어가지 못하는 일이 없고, 다른 프로세스가 쓰는 중이면 busy_timeout 안에서 기다린다. 쓰는 경로가 없는 읽기 함수와 검사만 하는 분기는 `ReadOnly`로 열어 다른 쓰기 중에도 기다리지 않는다. 쓰기 함수는 쓰지 않고 끝나는 입력에서도 쓰기 transaction으로 연다. 잠금을 잡으려고 열을 자기 자신으로 다시 쓰는 문장은 두지 않는다."
- `docs/core/design/20-design-chat.md` §20.1 첫 문장 "입력 수용과 상태 변경은 `designChatForWrite`의 SQLite writer 잠금을 먼저 얻고 판정한다. 이 잠금은 대화 행의 존재만 확인한다."를 다음으로 바꾼다. "입력 수용과 상태 변경은 writer 잠금을 잡은 transaction(§5)에서 `designChatForWrite`로 대화 행의 존재를 확인한 뒤 판정한다." 같은 문단 끝 문장 "거부는 잠금 쓰기까지 rollback하므로 거부된 입력·첨부가 남지 않는다."는 "거부는 그 transaction 전체를 rollback하므로 거부된 입력·첨부가 남지 않는다."로 바꾼다. 같은 절의 다른 문장은 그대로다. 지운 가짜 쓰기를 설명하던 코드 주석도 함께 지우거나 고친다.
- 변경 허용 경로: `core/store/`(테스트 포함), `docs/core/design/05-storage.md`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`.
- 리뷰 전 필수 검사: `go test ./core/store -run '^(TestWriterWait|TestRunControl|TestStoreOpen|TestTelegramChatLookup|TestCommitSignals|TestDesignDrafts|TestReadOnlyStore)$' -count=1`. 전체 검사는 gate가 한다.
- 읽을 DESIGN 절: §5 머리 문단과 §5.2 변경 신호, §20.1 대화 쓰기, §3.3 테스트 규칙.

## 3. 착륙 뒤 운영자 확인

- 재빌드한 자식이 도는 동안 콘솔에서 여러 Goal을 한꺼번에 시작해 보고, 모두 접수되는지 본다.
- run.log에서 `SQLITE_BUSY`로 인한 자식 종료(`"msg":"run"` ERROR)가 다시 나오지 않는지 며칠 본다.
