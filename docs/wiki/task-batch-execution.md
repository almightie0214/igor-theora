---
description: 상태별 보드 헤더의 일괄 시작·정지가 프로젝트당 scope:tasks 한 요청·한 transaction이 되는 구조와, 같은 Goal에서 줄인 Open 통계·알림 조회의 비용을 설명한다
---

# 헤더 일괄 시작·정지: 프로젝트당 한 요청

설계는 `docs/design/header-stop-batch.md`(Goal `header-stop-batch`)이고 규칙 정본은 `docs/core/design/04-execution.md` §4.10, `05-storage.md` §5, `18-console.md` §18.5·§18.7·§18.11, 계약 문장은 `docs/core/TESTS.md`의 StoreOpen·ConsoleExecution이다. 이 페이지는 그 결과를 현재 코드로 잇는다. 실행 선택 자체는 [[exec-control-selection]], 보드 화면은 [[console-board-and-detail]], 저장 연결은 [[storage-sqlite]]를 본다.

## 왜 바꿨나

사용자가 대기 중인 Task를 헤더 `정지`로 한꺼번에 멈추려는데 너무 오래 걸렸다. 원인 조사에서 확정 목록을 도는 `commandGroup`이 Task마다 `/execution`을 순서대로 보내고 그때마다 화면 전체를 다시 그렸으며(54개 → HTTP 54회·paint 109회), 요청마다 `store.Open`과 전체 실행 snapshot 읽기가 반복되는 것이 드러났다. 단순 병렬 fetch는 generation 충돌과 필터 범위 문제를 만들므로 쓰지 않고, 목록 전체를 원자적으로 쓰는 경계를 Store에 두었다. 설계가 적은 측정값(요청 1.4s 등)은 개선 전 조사 자료이며 이 위키는 개선 후 시간을 확인하지 못했다. 사용자도 전후 성능 측정을 필수에서 뺐고 체감은 적용 뒤 직접 눌러 보기로 했다.

## 목록 선택의 저장 (graph·store)

- 요청 형식: `store.ExecutionRequest`(`core/store/execution.go`)에 `Targets []string`이 있고 scope `tasks`는 `Targets`만, scalar scope(`task`·`goal`·`project`)는 `Target`만 받는다(`ExecutionRequest.targets`). 목록은 `start`·`stop`만 지원하며 `restart`·`auto`는 거부한다.
- 검증과 범위: `graph.ExecutionScope`(`core/graph/execution.go`)의 `checkExecutionTargets`·`executionTargetSet`이 빈 목록·중복·잘못된 id를 거부하고, `executionRoots`가 목록 대상 중 없는 것(`ErrExecutionTargetUnknown`)이나 종료된 것(`ErrExecutionTargetEnded`)이 하나라도 있으면 전체를 거부한다. 시작은 모든 root에서 선행을 한 번의 방문(`visit` 큐, `seen`)으로 모아 미완료 선행의 합집합을 만든다. 막힌 Task의 막힘은 풀지 않는다.
- 쓰기: `executionSelectionTx`가 한 transaction에서 generation 확인(`lockExecutionRequest`) → 실행 snapshot 한 번(`executionSnapshot`) → 범위 계산 → `writeExecutionSelection`을 하고, generation은 한 번만 올린다. 시작이면 `executionOrder`가 처음 선택되는 Goal만 기존 Goal seq 순으로 최초 요청 순서를 받는다. 목록 순서가 실행 순서를 만들지 않는다. 프로젝트 전체 stop만 `auto_start`를 끄고 목록 stop은 끄지 않는다(`writeExecutionSelection`의 `request.Scope == "project"` 조건).
- 미리보기 검사 `CheckExecution`도 같은 함수를 `apply=false`로 타므로 검증 규칙이 쓰기와 같다.
- 비교·예약(`theora-*`) Goal은 `executionSnapshot`의 WHERE가 처음부터 제외하므로 목록에 있으면 "없는 대상"으로 거부된다.
- 근거 테스트: `core/store/execution_batch_test.go`(`checkExecutionBatch*`: 오류 종류, 중간 실패 rollback, 대형 목록, 동시 경쟁). 이 위키는 실행하지 않았다.

## HTTP (`cmd/theora/console_execution.go`)

- `consoleExecutionInput`에 `targets`가 더해졌고 `consoleExecutionKeys`는 모르는 필드·중복·null을 거부한다. `consoleExecutionDecode`는 tasks 범위가 `targets`를 요구하고 `target`을 금지하며, scalar 범위는 반대다. 요청 크기 한도 64KiB는 그대로이고 대상 수 상한은 없다.
- `execute`는 요청당 `store.Open`(`consoleExecutionStore`) 한 번, `CheckExecution` 한 번, 엔진 준비 확인(`executionEngine`), 실제 `SelectExecution` 한 번이다. 응답은 `accepted`·`generation`·`control`·`targets`이며 snapshot은 없다. 목록을 scalar로 쪼개는 fallback은 없다.
- 응답의 `accepted:true`는 접수이지 worker 종료가 아니다. 접수 뒤 wake 연결 오류는 `accepted:true`와 `error`가 함께 오는 응답이 되고, 실제 정지와 paused 전이는 기존 엔진이 맡는다.

## 브라우저 (`execution.js`, `04-execution.js`)

- 입구는 상태별 보드의 `실행 중`·`대기` 묶음 머리다. `groupPlan`/`askGroup`이 확인창에서 막히지 않은 행 중 동작이 바꿀 Task만 고정하고, `runGroup`이 `executionUI().commandGroup(...)`을 부른다 (`console.js.d/04-execution.js`).
- `commandGroup`(`cmd/theora/console/execution.js`)은 고정 키 전체를 먼저 `reserved`에 예약해 겹치는 개별 클릭·다른 묶음을 막고, 전체의 최신 존재·지원·stopping·대기를 검증한 뒤 프로젝트별로 묶는다. 프로젝트 ID 순으로 `dispatch`(출처별 직렬 큐)에 넣고 `send`가 `{scope:'tasks',targets:[goal/id,…],action,expected_generation}` 한 요청을 보낸다. 큐에서 실제 보낼 때도 그 프로젝트의 최신 행을 다시 검증한다.
- 프로젝트 안 모든 행의 pending·reply generation·errors를 메모리에서 함께 정하고 paint는 프로젝트당 한 번 묶는다. 외부 SSE가 없는 한 프로젝트 요청에서 paint callback은 오류 지움, 전송 직전, 응답 뒤, 예약 해제의 최대 4회이고 Task 수와 무관하다(`console_board_columns_test.mjs`의 상태별 묶음 머리 검사가 1·10·54개로 정지·시작을 돌며 "at most four execution paints"를 단언한다. 이 위키는 실행하지 않았다).
- 응답으로 행 상태를 덮지 않는다. `waiting`은 각 행의 SSE generation이 접수 generation 이상일 때에만 대기를 푼다.
- 집계 단위는 HTTP가 아니라 Task 수다: `outcome`의 `total·sent·accepted·refused·unconfirmed·unsent`와 첫 실패(`failed`). 한 프로젝트는 전부 접수되거나 전부 거부되고, 여러 프로젝트에서는 첫 실패(거부·미확인·접수 뒤 오류) 이후 프로젝트를 보내지 않으며 이미 접수된 앞 프로젝트를 되돌리거나 최신 generation으로 재시도하지 않는다. 미전송 예약은 `finally`에서 푼다. 결과 문구는 `groupOutcomeText`가 만든다.
- 서로 다른 프로젝트를 한 DB transaction으로 묶지 않는다. 프로젝트·Goal 전체 명령과 개별 Task 명령은 기존 scalar 요청 그대로다.

## Open 통계: 전체 ANALYZE 대신 native optimize

`store.Open`(`core/store/store.go`)은 schema·보충을 마친 뒤 `PRAGMA optimize=0x10012`를 실행한다. 비트는 `0x10000`(아직 조회하지 않은 표도 후보로 고려)·`0x02`(필요한 분석만)·`0x10`(임시 analysis limit)이다. 예전의 무조건 전체 `ANALYZE`가 Open마다 모든 인덱스를 훑던 것이 정지 요청을 포함한 모든 쓰기 Open의 비용이었다. 새로 두지 않은 것: 자체 갱신 시계·상태 표·캐시·대상 수 상한. 그대로인 것: DDL로 `schema_version`이 바뀌면 같은 연결에서 즉시 `ANALYZE`하고 같은 commit으로 공개하는 `changeConn.ExecContext`(`core/store/changes.go`). 계약 문장은 TESTS StoreOpen이다(분석 뒤 연결 `analysis_limit` 원복 확인은 `contract_store_open_test.go`). mask 값을 SQLite 공식 예시 `0x10002`가 아니라 번들 판본의 bit 표에서 확인한 값으로 쓴 것이 설계의 결정이다.

외부 프로젝트의 첫 클릭이 구 schema를 만나도 `executionEngine`의 준비 순서에 닿도록, 별도 읽기 writer를 먼저 여는 방식은 버리고 기존 `Open` 순서를 유지했다(설계의 독립 리뷰 P1).

## Open의 입력 위치 보충 후보 제한

`task_inputs_active`가 꺼진 동안 매 Open이 부르는 `fillTaskInputPositions`(`core/store/task_input.go`)의 `taskInputRequests`는 이제 전달 위치가 비어 있는 입력이 있는 Task를 `input_tasks AS MATERIALIZED`로 먼저 고르고, `CROSS JOIN`으로 그 Task의 run·event를 따라간 뒤에야 `model_request` JSON을 읽는다. 무관한 Task의 큰 요청 payload를 읽지 않기 위함이다. 후보 Task의 요청은 입력 seq로 거르지 않고 전부 유지한다. 그렇지 않으면 이후의 delta 요청을 최초 literal 요청으로 오인한다(코드 주석). 구 writer가 늦게 남기는 근거를 계속 보충하고 모호한 입력은 미전달로 둔다. Open은 비트를 켜지 않고 보충을 일회성으로 바꾸지도 않았다. 같은 `fillTaskInputPositions`는 엔진 초기화의 `ActivateTaskInputs`가 비트 저장 직전 최종 보충으로도 한 번 부른다 ([[storage-sqlite]]의 "Task 입력 준비 비트"). 후보 선택 plan은 `core/store/task_input_test.go`의 `EXPLAIN QUERY PLAN` 검사가 맡는다.

## 화면 알림 조회의 후보 먼저 고르기

콘솔 snapshot(`consoleActionInbox`)이 쓰는 공통 Store 조회에서 무관한 events 이력을 반복 파싱하던 부분을 줄였다. 같은 함수를 engine·콘솔·push가 읽으므로 결과는 그대로여야 한다.

- 이 절을 만든 당시에는 Task별 조율자 run·한도 note를 읽는 `maestroNotices` 조회도 같은 방식으로 좁혔다. 조율자 현재 알림 조회와 그 계약 테스트(`TestMaestroNotices`)는 조율자 저장 API와 함께 지워졌다 ([[roles-and-agent-loop]]의 "없어진 조율자"). 아래 두 조회는 그대로다.
- `PendingChecks`(`core/store/check.go`의 `pendingChecksSQL`): 요청 문자열 중 Task가 있고 모두 done인 Goal을 먼저 `requests`로 materialize한 뒤 그 Goal의 `landing_check` 결과만 연결한다. 성공·interrupted 제외 실패 두 번 규칙은 그대로다.
- `ModelCycleNotices`(`core/store/design_notices.go`): 객체 `model_cycle` note만 seq 순으로 읽는다.
- 이를 받치는 선택적(partial)·표현식 인덱스가 `core/store/schema.sql`에 있다: `events_model_cycles`, `events_check_requests`, `events_check_results`. `schema.sql`에는 `events_maestro_limit`, `events_maestro_consult`, `events_command_maestro`도 아직 선언되어 있으나 이를 읽는 현재 조회는 확인하지 못했다. 읽기 전용 연결은 schema를 적용하지 않으며 인덱스가 없어도 같은 결과를 조회한다. 인덱스는 다음 쓰기 `Open`의 schema transaction에서 만들어지고 통계는 DDL wrapper가 같은 commit에 공개한다 (`docs/core/design/05-storage.md`).
- JSON 판정은 문자열 검색이 아니라 SQLite JSON 함수와 `json_valid` 조건이라 키 escape·공백이 있는 유효 JSON도 같은 사건이고 잘못된 JSON·타입은 기존처럼 제외된다.
- 계약 근거: `PendingChecks`는 `core/store/contract_run_events_test.go`, `ModelCycleNotices`는 `core/store/model_turn_test.go`가 `checkNoticePlan`으로 인덱스 사용을 본다. 이 위키는 실행하거나 `EXPLAIN`을 확인하지 않았다.

## 하지 않은 것과 확인하지 못한 것

- 새 의존·DB 표·설정·캐시·연결 pool·페이지 분할·서버/브라우저 fallback·정지 강제종료·batch restart/auto는 없다. worker 취소·정리·게시 확인과 스케줄러는 바뀌지 않았다.
- 개선율과 실제 클릭 체감은 확인하지 못했다. 설계가 사용자 직접 확인으로 남겼고 이 위키는 측정하지 않았다.
