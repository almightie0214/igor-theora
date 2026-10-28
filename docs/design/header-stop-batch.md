# 헤더 일괄 시작·정지를 프로젝트당 한 요청으로 처리한다 (header-stop-batch)

확인한 Task 목록의 시작·정지는 프로젝트당 한 요청으로 처리하며 DB를 열 때마다 전체 통계 분석을 반복하지 않는다.

## 0. 결과

사용자의 처음 요청: “지금 대기중인거 헤더에서 '정지' 버튼 눌러서 한번에 정지시키려는데 엄청 오래 걸리고 있어. 이거 로직 잘못된것 같아. 확인해봐.” 조사 결과와 프로젝트별 한 번에 저장하는 수정 방향을 설명한 뒤 사용자가 “좋아. 최적화 하자.”라고 승인했다.

추가 요청: “애초에 하나만 정지시키는것도 꽤 걸리는것 같아. 그 부분도 한 번 확인해줘.” 사용자가 오래 걸리는 구간을 “버튼이 요청 중인 상태”라고 구체화했다. 운영 DB 읽기 전용 복제본을 격리 fixture에 옮겨 실제 scalar HTTP stop을 실행한 결과 요청 1419~1451ms, Open 1779~1785ms, 화면 snapshot 1225~1324ms, preflight 23ms였다. 원문은 `.theora/evidence/header-stop/single-stop-timing.txt`와 `single-stop-components.txt`다. 이는 이미 수행한 원인 조사 자료이며 성능 개선을 확인한 결과가 아니다. `open-statistics`는 개별 요청에도 공통으로 적용된다.

추가 측정으로 원인을 좁혔다. `single-stop-profile.txt`·`single-stop.cpu`·`single-stop-profile-top.txt`에서 Open 두 번의 누적 CPU 3.04s 중 `fillTaskInputPositions`가 1.77s, 마지막 ANALYZE가 0.78s였다. snapshot CPU 1.24s 중 `consoleActionInbox`가 1.07s이며 HumanMaestroNotices 0.60s·PendingChecks 0.24s·ModelCycleNotices 0.21s였다. 이는 한 프로파일의 누적 CPU이고 벽시계 시간을 합산한 값이 아니다. 관련 store.go·maestro_status.go·design_notices.go·check.go·console_inbox.go는 실행 판본 2aad8f88과 측정 소스 사이 diff가 없음을 확인했다. 새 측정 근거로 입력 위치 보충의 후보 제한과 공통 알림 조회 최적화를 같은 Goal에 포함한다. 화면/SSE의 접수와 실제 정지 구분·행 generation 관측 계약은 유지한다.

사용자의 검증 범위 결정: “그런데 그렇게까지 해야하나? 측정은 그냥 내가 눌러보면 될것같은데.” 이에 추가 DB 복제본 제공·실제 데이터 전후 snapshot 시간/plan 측정·A/B 성능 수치 보고는 Task 제출/리뷰의 필수 조건에서 제외한다. 운영자가 자료 제공을 기다리게 하지 않는다. 변경의 정확성은 기존 기능 회귀·후보 선택/질의 plan 검사·Task checks·gate·독립 리뷰로 검증하고, 적용 후 실제 클릭 체감은 사용자가 확인한다. 직접 측정하지 않은 개선율이나 실제 사용 확인을 성공으로 쓰지 않는다.

상태별 보드의 헤더에서 확인한 Task 목록을 프로젝트별 한 요청·한 쓰기 transaction으로 시작/정지한다. 정지는 확정 목록의 선택만 해제하고, 시작은 그 목록과 필요한 미완료 선행의 합집합만 선택한다. 필터 밖 다른 작업·엔진·자동시작을 건드리지 않는다. Task가 많아져도 HTTP 왕복·DB 초기화·전체 화면 갱신 횟수가 Task 수만큼 늘지 않는다. 같은 요청 소유자가 담당하는 일괄 시작도 함께 고친다.

이미 승인된 사용자 화면, 필터, 확인창, 고정 목록, 접힘·포커스, SSE 관측과 기존 개별/Goal/프로젝트 명령은 유지한다. 요청 접수는 실제 worker 종료와 구별한다. 실행 중 worker 정리·게시 확인·paused 전이는 기존 엔진이 맡는다.

관찰 가능한 완료 조건:

1. 한 프로젝트의 대기 Task 54개를 확정해 정지하면 `/execution` POST는 한 번이고, 그 목록 전체가 같은 transaction·새 generation 하나로 선택 해제된다. 1개·10개·54개에서 프로젝트별 HTTP 수는 모두 1이다. 두 프로젝트면 각 한 번이며 필터 밖 Task는 선택을 유지한다.
2. `Open`의 필수 schema 준비·보충은 유지하되, 끝의 무조건 전체 `ANALYZE`를 SQLite가 필요한 분석만 제한된 비용으로 선택하는 native optimize로 바꾼다. schema가 바뀐 DDL 뒤 통계 원자성은 유지한다. 같은 `Open`을 쓰는 개별 실행·우선순위·외부 프로젝트 쓰기도 이 개선을 함께 받는다. batch 안의 `Open`은 프로젝트당 한 번이고 전체 실행 snapshot은 preflight·실제 적용에서 각각 한 번이므로 Task 수와 무관한 상수 횟수다.
3. batch 입력 전체를 먼저 검증한다. 한 대상이라도 존재하지 않거나 종료·예약·비교 대상이거나 generation이 달라지면 그 프로젝트는 아무것도 바꾸지 않는다. 성공은 generation을 한 번만 올린다. 중복·빈 목록·잘못된 id는 명시적으로 거부한다. 시작 선행은 중복 없이 한 snapshot에서 계산하고, 막힌 Task의 막힘은 풀지 않는다. batch restart/auto는 지원하지 않는다.
4. 일괄 대상 예약과 per-row 대기/오류는 유지하면서 화면 전체 갱신은 프로젝트 수에 비례한다. 외부 SSE가 없는 한 프로젝트 batch의 execution 소유자 paint callback은 최대 4회다. 54개가 109회 그려지는 현재 동작을 없앤다. 응답으로 Task 상태를 덮지 않고 각 행 SSE generation이 접수 generation에 닿을 때 대기를 푼다.
5. 성공·거부·접수 미확인·접수 뒤 wake 오류를 Task 개수로 정확히 집계한다. 프로젝트 안에서는 전부 접수되거나 전부 거부되며, 여러 프로젝트 중 첫 실패 이후 프로젝트는 미전송이다. 앞 프로젝트의 접수를 되돌리거나 최신 generation으로 재시도하지 않는다.
6. 일괄 전송 외에 개별 정지에도 공통인 Open과 알림 조회의 전체 이력 재처리 원인을 줄인다. 기존 fixture에서 후보를 먼저 고르는 query plan·무관 이력 증가에 따른 처리 범위·저장/표시 결과 불변을 검사한다. 실제 DB 복제본의 전후 성능 측정은 필수가 아니며 체감은 적용 뒤 사용자가 직접 눌러 확인한다.

증거와 한계: `.theora/evidence/header-stop/`의 `runtime.json`, `command-generations.txt`, `probe.mjs`, `probe.txt`에 이전 턴의 읽기 전용 관측과 측정이 있다. 실행 중 코드의 50ms 응답 모의 측정은 54개/54요청/109 paint/3355ms였다. 이는 운영 정지 시간 측정이 아니다. 추가 원인 프로파일은 위 §0에 구분해 적었다. 요청 수·generation·paint의 동작 경계를 검증하며, 새 모의 시간/A-B/실제 복제본 측정을 추가 의무로 만들지 않는다. 실제 체감 확인은 사용자 담당이다.

## 1. 부족한 것과 원인

1-1. `cmd/theora/console/execution.js:74-103`의 `commandGroup`이 확정 목록을 돌며 `await dispatch`한다. `:92`와 `send`의 `:55`가 대상마다 paint한다. `cmd/theora/console/console.js.d/04-execution.js:35-40`의 paint는 보드·프로젝트 동작·상세·Goal을 다시 그린다. 54개면 HTTP 54회와 paint 109회다. 기존 설계 `docs/design/board-group-control.md:61`과 DESIGN §18.7이 순차 개별 전송을 명시했으므로 단순 병렬 fetch로 바꾸면 generation 충돌과 필터 범위 문제를 만든다. 원인은 고정 목록의 원자적 선택 쓰기 경계가 없다는 것이다. → `batch-selection`, `batch-console`.

1-2. `cmd/theora/console_execution.go:144,193-208`은 요청마다 `store.Open`을 호출한다. `core/store/store.go:32-63`은 schema·보충을 확인하고 매 Open에 `ANALYZE`한다. `cmd/theora/console_priority.go:108`과 `cmd/theora/console_project_detail.go:123-133`의 외부 프로젝트 쓰기도 같다. 원인은 schema가 바뀌지 않고 통계가 이미 있어도 매번 모든 인덱스를 전수 분석하는 정책이다. → `open-statistics`.

1-3. `core/store/execution.go:68-76,216`은 명령당 전체 실행 snapshot을 읽고 범위를 정한다. HTTP에서 `CheckExecution`과 실제 `SelectExecution`이 각각 이 경계를 탄다. 목록 원자 쓰기가 없어서 이 비용도 Task 수만큼 반복한다. 새 batch는 목록 전체의 검증·선행 계산·선택·generation을 같은 snapshot과 transaction에서 처리해야 한다. preflight와 실제 쓰기 각각은 목록에 대해 한 번만 계산한다. → `batch-selection`.

1-4. 기존 `TestConsoleExecution/executionBrowser`는 2026-10-29 이 세션에서 통과했지만 개별 순차 전송을 기대한다. `cmd/theora/console_board_columns_test.mjs`, `console_route_execution_test.mjs`와 기존 Store 실행 계약이 실제 소유자다. 새 별도 테스트 체계를 만들지 않고 여기서 원자 batch·요청 수·부분 실패·대기를 검증한다. baseline focused 원문은 `.theora/evidence/header-stop/existing-test.txt`다. → 각 담당 Task.

1-5. `core/store/task_input.go:25-65,83-123`은 task_inputs_active가 꺼져 있는 동안 매 Open에 전달 위치를 보충하며, `taskInputRequests`는 아직 위치가 비어 있는 입력의 Task 후보보다 먼저 전체 model_request 이력을 JSON 순회한다. 구 writer가 남기는 새 전달 근거를 보충하는 의미는 필요하지만 무관 Task의 큰 요청 payload까지 읽을 필요는 없다. 같은 입력 Task를 먼저 고르고 그 Task들의 원래 최초 요청/메시지 중복/이어가기 규칙을 유지해야 한다. 단순히 한 번만 실행하거나 플래그를 켜서 생략하는 방식은 안 된다. → `open-statistics`.

1-6. `cmd/theora/screen_rows.go:209-247`의 SSE 재구성은 `consoleSnapshot`을 다시 읽고, `console_inbox.go:191-225`의 공통 알림 조회가 그 CPU 대부분을 쓴다. `core/store/maestro_status.go:25-40`의 Task별 note 관련 상관 조회와 `core/store/check.go:129`·`design_notices.go:22`의 공통 events JSON 후보 선택은 무관 이력을 포함한다. 원인은 작은 알림 후보보다 큰 공통 이력을 먼저 읽거나 반복 파싱하는 쿼리다. 같은 조회를 쓰는 보드·알림·push/engine 소비자 모두에 의미를 보존한 개선을 적용한다. 새 빠른 정지 전용 상태/SSE 우회는 만들지 않는다. → `notice-reads`.

## 2. 구현 경계

### 2.1 Open의 통계 분석

`core/store.Open`의 끝에 있는 무조건 전체 `ANALYZE`만 SQLite의 native `PRAGMA optimize`로 바꾼다. 새 연결에서도 기존에 조회하지 않은 표들의 누락 통계·큰 크기 변화를 고려하고, SQLite가 임시 analysis limit를 쓰도록 bundled SQLite가 지원하는 mask를 확인해 적용한다. SQLite 공식 문서의 open 예시 `0x10002`를 무조건 복사하지 않는다. bundled 판본은 3.53.4이며 공식 bit 표의 `0x10`은 임시 analysis 제한이다. 전체 후보 고려 `0x10000`·필요 분석 `0x02`·분석 제한 `0x10`을 모두 켠 `0x10012`를 해당 판본에서 검증해 사용한다. mask의 실제 의미와 수행 경계를 테스트로 확인한다. 설정값·자체 대상 수 상한·자체 통계 갱신 시계나 상태는 추가하지 않는다. 공식 근거: https://www.sqlite.org/pragma.html#pragma_optimize (새 연결의 전체 후보 고려, 필요한 ANALYZE만 선택, 임시 analysis limit).

디렉터리/DB 생성·schema 보충·단일 writer 연결·commit 알림·오류/Close 책임은 기존 `Open`에 그대로 둔다. DDL의 schema_version 변화 뒤 즉시 통계를 만들고 같은 transaction으로 공개하는 wrapper 경계도 유지한다. 누락 통계, 빈 표에 자료가 들어온 경우, 기존 통계 재사용, 데이터가 크게 늘어 다시 분석할 경우를 기존 StoreOpen 계약으로 검증한다. 별도 runtime writer나 Open fallback·캐시·pool·goroutine·version 표는 만들지 않는다. 실행 선택 의미와 batch HTTP 형식도 이 Task에서 바꾸지 않는다.

독립 설계 리뷰의 P1 처리: runtime writer를 먼저 열어 구 schema를 거부하면 외부 프로젝트 첫 클릭이 `executionEngine`의 schema 준비에 도달하지 못한다. 이에 별도 writer 분리를 버리고 기존 준비 순서를 보존하는 최소 수정으로 좁혔다. 기존 외부 프로젝트의 scalar 첫 클릭과 Open 보충 계약은 유지된다. 이는 기능 결과를 바꾸지 않고 통계 비용을 줄이는 구현 판단이다.

추가 단일 정지 측정으로 드러난 `fillTaskInputPositions`도 같은 Open 소유자에서 최소 수정한다. 입력 위치가 필요한 Task 후보를 먼저 골라 JSON 요청 이력을 읽는 범위를 줄인다. 구 writer가 나중에 남기는 근거를 계속 보충하며, 입력이 모호하면 미전달로 두고, run 최초의 literal 요청·중복 메시지 개수·continued_from/답 연결을 그대로 판단한다. 후보 제한이 최초 요청을 나중 delta로 잘못 바꾸면 안 된다. task_inputs_active를 임의 활성화하거나 보충을 일회성으로 바꾸지 않는다. 전달 의미를 바꾸는 진행 중 advisor Goal의 후속 기능을 대신 구현하지 않는다.

### 2.2 고정 목록의 선택 쓰기

Graph와 Store의 기존 실행 선택 소유자에 목록 범위를 추가한다. 구현자는 기존 내부 타입/함수를 가장 적게 바꾸는 방식으로 공유하되, 기존 scalar 호출자를 내부 호환 wrapper로 겹쳐 두지 않는다. HTTP 형식은 기존 `/execution`에 `scope:"tasks"`, `targets:["goal/task",...]`, `action:"start"|"stop"`, `project`, `expected_generation`이다. 목록 범위에서는 scalar `target`·enabled를 받지 않는다. scalar 범위에서는 targets를 받지 않는다. 기존 64KiB 요청 크기 경계를 유지하고 임의의 대상 수 상한·페이지 분할·자동 재시도는 추가하지 않는다.

한 프로젝트의 전체 batch를 검증한 뒤 한 writer transaction으로 쓴다. 기존 선택 쓰기의 generation·Goal 최초 요청 순서·answer_wait user_stop 규칙을 재사용한다. 대상 목록의 순서는 실행 순서를 새로 만들지 않고, 처음 선택되는 Goal 순서는 기존 Goal seq다. stop은 선행을 넓히지 않는다. start는 전체 root의 선행 합집합을 한 traversal로 계산한다. 목록 길이만큼 전체 snapshot/closure를 다시 만들지 않는다. batch stop은 프로젝트 전체 stop과 달리 auto를 끄지 않는다. preflight 검사와 실제 적용은 동일 규칙을 사용한다.

### 2.3 HTTP와 브라우저

기존 출처·Host·JSON 키/중복·body size·schema·generation·부모 기동·wake 경계를 유지한다. `CheckExecution`/실제 저장은 batch 전체를 대상으로 한다. accepted·generation·control 응답과 응답 후 오류 의미를 유지하며 snapshot은 붙이지 않는다. batch를 처리할 수 없는데 scalar로 몰래 분해하는 fallback을 만들지 않는다. 기존 Open과 외부 프로젝트 첫 클릭의 schema 보충 순서도 유지한다.

`commandGroup`은 확정 키 전체를 먼저 예약하고 최신 존재·지원·stopping·대기를 검증한 뒤 프로젝트별 묶음을 전송한다. 기존 출처별 큐와 최근 generation 소유권을 유지한다. 프로젝트 순서는 기존 안정 순서로 직렬화하여 첫 실패 뒤 프로젝트를 보내지 않는다. 프로젝트 내부 Task들의 pending·reply generation·errors는 메모리에서 함께 갱신하고 그 뒤 paint를 한 번만 호출한다. 겹치는 개별 클릭·다른 그룹 요청은 계속 막으며, 미전송 예약은 반드시 해제한다. 서로 다른 프로젝트를 한 DB transaction으로 묶지 않는다.

요청 수와 paint를 줄이는 것이 목적이며 화면 문구·배치·버튼 의미는 바꾸지 않는다. 접수 집계 숫자는 Task 수이며 HTTP 수와 섞지 않는다. 원인 위치를 밝히는 오류를 유지하고 잘못된 대상 하나가 포함된 batch를 부분 적용하지 않는다. 다른 프로젝트 성공 뒤 실패는 기존 부분 결과 UI로 표시한다.

### 2.4 알림 후보를 먼저 고르는 공통 조회

HumanMaestroNotices/maestroNotices, PendingChecks, ModelCycleNotices를 기존 Store 소유자에서 고친다. 목표는 필요한 run·Task·note 후보를 먼저 제한하고 무관 payload의 반복 JSON 읽기를 줄이는 것이다. 기존 인덱스와 set-based 질의를 우선 사용한다. 측정한 plan상 필요할 때만 기존 events 표의 선택적/표현식 인덱스를 추가하고 schema·Open·DDL 통계 문서를 함께 갱신한다. 새 표·저장 캐시·프론트 임시 성공 표시·추가 SSE 채널은 두지 않는다.

의미를 바꾸어 빠르게 보이면 안 된다. 오래된 run에 뒤늦게 붙은 limit note의 event 순서, 최신 비-consult Maestro와 사람이 아닌 escalate 제외, 과거 명령 요청 연결, cycle의 최초 event 식별, 착륙 확인의 succeeded/failed/interrupted·실패 횟수 규칙과 Goal 완료 조건을 유지한다. invalid JSON·키 escape·공백·없는 키·잘못된 타입도 기존과 같은 결과여야 한다. raw 문자열 검색만으로 JSON 후보를 잘라 유효 입력을 놓치거나, 상한·우선순위·특수 stop 분기를 덧대지 않는다. 같은 함수를 읽는 engine/콘솔/알림 소비자를 조사하고 검증한다.

## 3. 검증

기존 계약의 fixture를 늘리거나 기대를 바꿔 먼저 현재 구현에서 실패하는 것을 확인하고 최소 구현을 한다. 운영 DB·계정·고정 포트 7470/7471을 검사로 조작하지 않는다. 모든 임시 자료·원문은 `.theora/` 아래에 둔다. 실제 production 함수/HTTP 경계를 써서 선택 집합과 오류/취소를 검증하고, 구현을 그대로 따라 쓴 단언만 추가하지 않는다.

- Store: batch start/stop 원자성, 선행 합집합·필터 밖 불변, 중복/빈/잘못된/종료/비교/예약 대상 거부, stale/동시 패자 변경 없음, generation 한 번, auto 불변, answer_wait/user_stop, 최초 요청 순서. statement 중간 실패 때 전부 rollback.
- 통계: 누락 통계와 자료가 새로 들어온 빈 표의 통계를 만들고, 통계가 있는 변경 없는 DB를 열 때 전수 분석을 반복하지 않는다. 데이터가 크게 늘면 다시 분석한다. 기존 Open·구 schema 보충·동시 Open·쓰기/알림·DDL 통계 원자성 계약은 계속 통과한다.
- HTTP: 출처 격리·query/body 일치·모르는/중복/null/혼합 필드·body size, 한 batch generation 한 번과 전체 실패 불변, accepted 뒤 wake 실패, 응답에 snapshot 없음.
- browser: 헤더 실제 이벤트와 필터/확인 목록 고정/접힘/포커스/예약/다른 보기 이동/SSE 대기를 유지한다. 같은 출처 1·10·54개에 POST 각각 1회, 최대 paint 4회. 두 출처면 각 1회. 프로젝트 단위 접수/거부/미확인/미전송과 첫 실패 뒤 중단, accepted+error와 유실/타 출처 응답을 검사한다.
- 시간 임계만으로 flaky test를 만들지 않는다. 추가 전후 시간 측정은 필수가 아니다. 직접 실행하지 않은 검사는 성공으로 쓰지 않는다. 전체 검사는 gate가 한다.
- 단일 경로의 이미 수행한 진단 fixture는 참고 자료다. 새 복제본/fixture 제공을 기다리거나 다른 작업 트리의 운영 자료를 열지 않는다. Open 보충은 기존 fixture에 늦은 구 writer 근거와 무관 Task의 큰 요청 이력을 섞어 검증하고, 알림은 기존 계약에 같은 결과/누락 없는 후보 선택을 추가한다. 변경 적용 뒤 실제 클릭 체감은 사용자가 확인한다.

## 4. 제외

새 dependency·DB 표·설정·역할·작업 큐·캐시·연결 pool·페이지 분할·서버/브라우저 호환 fallback·정지 강제종료는 추가하지 않는다. worker 취소/정리/게시 확인, 실행 스케줄러, 운영 DB 통계·인덱스 수동 조작, 진행 중 다른 Goal·Task·프로젝트의 실행 선택은 변경하지 않는다. 실제 DB 지연 비중은 측정 없이 단정하지 않는다.

## 5. Task

width: tasks 4 chain 2 start 3 review-deps 0

### open-statistics — DB Open의 무조건 전체 통계 분석을 없앤다

읽기: 이 설계 §0~3, DESIGN §0·§3·§5의 Open/통계와 schema 보충 예외. 원인 1-2·1-5를 Store.Open 통계와 입력 위치 보충의 기존 소유자에서 고친다. §2.1대로 native optimize와 필요한 입력 Task 후보 선행 선택으로 무관 이력 재처리를 줄이고, schema 준비·구 writer의 늦은 근거 보충·전달 판정·DDL/연결/오류/알림·외부 첫 클릭을 유지한다. 최초 literal 요청/중복/모호한 입력과 통계 계약을 기존 테스트에서 강화한다. task_inputs_active를 임의로 켜거나 보충을 일회성으로 생략하지 않는다. DESIGN §5를 최종 동작으로 고친다. 캐시·새 writer API·직접 운영 DB 변경은 하지 않는다. 전체 검사는 gate가 한다.

checks: `[["go","test","./core/store","-count=1"]]`

allowed: `core/store/`, `docs/core/design/05-storage.md`, `docs/core/TESTS.md`.
touches: `core/store/store.go`, `core/store/task_input.go`, `docs/core/design/05-storage.md`.
deps: 없음.

### batch-selection — 고정 Task 목록의 선택을 한 transaction으로 저장한다

읽기: 이 설계 §0~3, DESIGN §0·§3·§4.10·§5의 실행 선택 저장. 원인 1-1·1-3의 목록 선택 경계를 Graph/Store 기존 소유자에 추가한다. §2.2의 목록 검증·합집합 선행·원자성·세대/순서/auto/user_stop 계약을 구현한다. scalar와 batch가 공통 규칙을 사용하고 목록 길이만큼 snapshot/전체 closure를 반복하지 않게 한다. 기존 호출자의 타입 변화에 딸린 변경도 함께 마친다. HTTP/화면은 다음 Task가 소비하므로 미리 구현하지 않는다. DESIGN §4.10을 같은 동작으로 고친다. 전체 검사는 gate가 한다.

checks: `[["go","test","./core/store","-run","^(TestStoreOpen|TestReadOnlyStore|TestExecutionCommands)$","-count=1"],["go","test","./core/graph","-count=1"]]`

allowed: `core/graph/`, `core/store/`, `cmd/theora/`, `core/engine/`, `docs/core/design/04-execution.md`, `docs/core/TESTS.md`. cmd/engine 확장은 내부 실행 요청 타입이 바뀌어 생기는 호출자/fixture 수정에 한하며 새 기능을 만들지 않는다.
touches: `core/graph/execution.go`, `core/store/execution.go`, `docs/core/design/04-execution.md`.
deps: 없음. open-statistics와 store 파일/내부 타입이 겹치는 경우 엔진의 기존 touches/merge 절차를 따른다.

### batch-console — 헤더 확정 목록을 프로젝트당 한 요청으로 보낸다

읽기: 이 설계 §0~3, DESIGN §0·§3·§4.10·§18.2·§18.5·§18.7·§18.11. 선행 batch-selection의 실제 목록 저장 API를 읽고 §2.3을 구현한다. Open의 통계 변경과 독립이며 기존 Open으로도 구현·검증 가능하다. 기존 `/execution` strict decoder/execute를 batch에 연결하고 `commandGroup`의 개별 직렬 전송을 출처별 원자 요청으로 대체한다. 대기와 실행 중의 헤더 시작/정지, 출처별 generation, 예약·부분 결과·SSE·포커스의 기존 의미를 유지한다. 불필요한 per-row paint를 없애고 기존 테스트를 바뀐 프로젝트 단위 원자 계약과 요청/paint 횟수로 강화한다. DESIGN §18.5·§18.7·§18.11과 TESTS의 실행 경계를 고친다. 전체 검사는 gate가 한다.

checks: `[["go","test","./cmd/theora","-run","^(TestConsoleExecution|TestConsoleNavigation)$","-count=1"]]`

allowed: `cmd/theora/console/`, `cmd/theora/console_execution.go`, `cmd/theora/console_priority.go`, `cmd/theora/console_execution_contract_test.go`, `cmd/theora/console_execution_view_contract_test.go`, `cmd/theora/console_rows_contract_test.go`, `cmd/theora/console_board_columns_test.mjs`, `cmd/theora/console_route_execution_test.mjs`, `cmd/theora/console_route_execution_reply_test.mjs`, `cmd/theora/console_dom_fixture.mjs`, `cmd/theora/console_project_route_test.mjs`, `cmd/theora/run_control.go`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`.
touches: `cmd/theora/console/execution.js`, `cmd/theora/console/console.js.d/04-execution.js`, `cmd/theora/console_execution.go`, `cmd/theora/console_board_columns_test.mjs`, `cmd/theora/console_route_execution_test.mjs`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`.
deps: `batch-selection`. 새 목록 저장 계약을 소비하므로 필요하다. Open 통계 변경은 기존 인터페이스를 유지하므로 선행으로 묶지 않고 마지막 goal-review에서 함께 확인한다.

### notice-reads — 화면 알림 조회에서 무관 이력의 반복 분석을 줄인다

읽기: 이 설계 §0~3(특히 §2.4), DESIGN §0·§3·§5의 조회/인덱스·§18.7·§19의 알림 소유권. 원인 1-6을 `maestroNotices`, `PendingChecks`, `ModelCycleNotices`의 공통 Store 조회에서 고친다. 필요한 후보를 먼저 고르는 질의와 기존 인덱스를 우선 쓰고, plan 근거가 있을 때만 events의 선택적/표현식 인덱스를 추가한다. 구 event 늦은 limit·consult/사람 넘김·명령 연결·cycle 최초 seq·착륙 확인 완료/실패 집계·invalid/escape JSON 의미를 그대로 유지한다. 새 표/캐시/SSE 우회·임의 상한·문자열 키 추측은 금지한다. 기존 소비자와 계약을 찾아 결과 불변 및 무관 이력 증가에 따른 후보 처리 범위를 검증한다. 사용자 결정에 따라 실제 DB 복제본의 snapshot 전후 시간/plan 측정과 새 입력 제공은 제출·리뷰 필수 조건에서 제외하며, 관련 입력을 기다리지 않고 기존 fixture 검사와 아래 checks·엔진 gate·독립 리뷰를 거쳐 제출한다. 실제 클릭 체감은 적용 뒤 사용자가 확인하고 미측정 개선율은 주장하지 않는다. DESIGN §5·§18.7의 읽기 경계를 최종 동작으로 고친다. 전체 검사는 gate가 한다.

checks: `[["go","test","./core/store","-count=1"],["go","test","./cmd/theora","-run","^(TestConsoleData|TestConsoleScreen)$","-count=1"]]`

allowed: `core/store/`, `cmd/theora/console_project_data_contract_test.go`, `cmd/theora/console_inbox_contract_test.go`, `cmd/theora/screen_rows_contract_test.go`, `docs/core/design/05-storage.md`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`.
touches: `core/store/maestro_status.go`, `core/store/check.go`, `core/store/design_notices.go`, `docs/core/design/05-storage.md`, `docs/core/design/18-console.md`.
deps: 없음. 기존 조회 API와 결과를 유지하며 다른 Task의 새 계약을 소비하지 않는다. schema 인덱스/문서 파일 충돌은 엔진의 touches/merge 절차를 따른다.

등록 시 엔진이 마지막 goal-review를 자동으로 덧붙인다. 독립 리뷰에는 §0의 사용자 처음 요청과 승인된 방향을 함께 전달한다. agent는 통합 브랜치에 직접 commit/push/merge하지 않는다. scope 확장이 필요하면 이유를 `record_decision`에 적고 Goal 안에서 계속하되 화면/비용/방향을 바꾸는 사용자 소유 결정은 넘긴다.
