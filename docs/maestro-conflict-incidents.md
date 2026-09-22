# Maestro의 common conflict Investigation 소비

Integration conflict는 Maestro 전용 incident/analysis/repair lifecycle을 만들지 않는다. Flow가 conflict
Prepare settlement에서 common `InvestigationSource.Conflict`를 durable하게 만들고, Maestro의 일반
Investigation process peer가 다른 semantic stop과 같은 방식으로 이를 소비한다.

설계 경계는 [Maestro](maestro.md#integration-conflict-복구), source contract는
[integration conflict source](integration-conflict-notifications.md), 조사·적용은
[common Investigation](flow-conflict-analysis.md)과 [conflict workflow](flow-conflict-repair.md)를 따른다.

## Public boundary

Maestro process peer는 `ReconcileInvestigations`를 통해 Flow의 common Investigation query/request/apply
경계를 사용한다. `internal/maestro/incident`의 기존 타입명 `ConflictIncidents`는 Maestro-owned store로
남아 있지만 현재는 common Investigation의 observation/command persistence만 소유한다. 이 legacy 이름이
conflict 전용 lifecycle을 뜻하지 않으며, 별도 conflict analysis request API, repair delivery API나
progress table은 없다.

Flow가 보존하는 conflict Investigation source에는 다음이 이미 포함된다.

- Project/Goal/Task/Prepare Run과 result digest
- immutable `IntegrationConflictNotification`
- H/C/merge-base/strategy와 원 evidence reference/digest
- source effect state와 Task intent

Maestro는 Bridge DB/Flow table을 직접 열지 않는다. Watchdog process lifecycle과 semantic Investigation
state도 별개다.

## Reconcile과 Conductor 실행

Process peer는 현재 common Investigation 목록을 읽고 필요한 source에 normal `RequestInvestigation`을
보낸다. Flow가 claim한 Investigation NodeRun만 Conductor를 실행할 수 있으며, Studio의 기존 Agent loop와
Crew의 `maestro-conductor` 권한을 사용한다.

Accepted `repair_proposal`은 common Investigation result다. Conflict일 때 proposal은 policy가 허용하는
bounded `Conflict.Action`을 포함할 수 있다. Investigation 성공 자체는 incident 해결, Fix 성공, Task 완료나
Publish 권한이 아니다.

적용 시 Bridge는 current target head와 Studio implementation lineage 같은 owner observation만 제공한다.
Flow가 source/revision/policy/scope/effect/lineage를 다시 검증하고 common `ApplyInvestigation`으로 Graph를
적용한다.

## Crash와 replay

Durable identity는 Flow의 common source/analysis/proposal/decision/command receipt다.

- Maestro가 source 요청 전 죽으면 reopen 후 같은 common source를 다시 관측한다.
- Request 응답이 유실되면 Flow의 existing Investigation receipt를 회수한다.
- Conductor result가 이미 accepted면 같은 proposal Artifact를 읽는다.
- Apply 응답이 유실되면 exact common command receipt를 replay한다.
- Studio worker receipt가 이미 durable하면 new claim 전에 owner reconciliation이 먼저 수행된다.

Reopen은 새 conflict 전용 stage를 만들거나 현재 head로 과거 command를 다시 봉인하지 않는다.
새 observation이 필요하면 common replan/observe semantics를 사용한다.

## Process boundary

`internal/maestro` Watchdog는 여전히 Bridge child identity/heartbeat/restart만 소유한다. Semantic common
Investigation은 `internal/maestro/incident` process peer가 담당하지만 Flow/Crew/Studio owner state를
복제하지 않는다.

Bridge generation이 바뀌면 Maestro는 새 authenticated peer endpoint에 다시 연결한다. Peer transport
오류는 semantic Task failure나 repair decision으로 바꾸지 않는다.

Private HTTP 요청의 전체 timeout은 Maestro 설정 `--peer-request-timeout`에서 전달하며 기본 `30s`다.
[기동 설정과 Bridge 응답 deadline](supervised-development-runtime.md#기동)을 따른다. 고정 `5s`를 유지하면
정상적인 owner의 Git 검증도 경계에서 끊길 수 있으므로 설정 가능한 전체 요청 제한을 채택했다.
Bridge의 공통 write timeout을 늘리는 대신 인증된 private command 실행과 응답 쓰기 시간을 분리한다.
따라서 다른 요청의 deadline과 owner의 취소·정산 책임은 유지한다.

`PeerCallError`는 안전한 route와 stage(`encode`, `request`, `transport`, `status`, `read`, `decode`),
HTTP status를 보존한다. 원래 오류는 `Unwrap`으로 연결해 `errors.Is`의 timeout/cancel 판정과
`errors.As`의 transport·JSON 오류 검사를 유지한다. 오류 문자열·관측 로그에는 원래 URL, bearer,
요청·응답 body나 원인 문자열을 출력하지 않는다. timeout과 caller cancel은 각각 `timeout`, `canceled`로
구분하며, 나머지는 stage와 HTTP status로 구분한다. 재시도·receipt replay 정책은 변경하지 않는다.

## 회귀 근거

- `TestConflictInvestigationUsesCommonAnalysis`
- `TestInvestigationApplyStorageFailureAndReopenReplay`
- `TestSessionConflictCommonInvestigationPipeline`
- `TestConflictProductionReceiptTakeover`
- common `ReconcileInvestigations` / process-peer restart tests

Legacy conflict 전용 admission/query port, `ReconcileRepairs`, repair controller/delivery store는 현재
Maestro contract에 없다. `ConflictIncidents`라는 타입명 자체는 위 common Investigation persistence의
legacy 이름으로 남아 있다.
