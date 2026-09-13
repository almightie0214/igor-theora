# Maestro의 제한된 conflict repair 결정

이 문서는 `incident.DecideRepair`의 typed decision 경계를 설명한다. 설계 권한은
[Maestro conflict 복구](maestro.md#bootstrap-integration-conflict-복구)와
[repair decision ADR](adr/conflict-repair-decision.md)에 있다. Flow atomic 적용, Studio 실행,
Publish와 Task 완료는 이 결정 함수의 책임이 아니다.

## 입력과 public command

[`ConflictIncidents.DecideRepair`](../internal/maestro/incident/repair.go)는 저장한 incident와
`ObserveAnalysis`의 accepted Run/Artifact를 읽고 `QueryBundle`의 현재 Task revision/target을
확인한다. [`crew.RepairProposal`](../internal/crew/repair_proposal.go)의 형식과 source notification,
분석 admission 당시 expected revision, H/C/merge-base, 원본 reference/effect 관측을 대조한다.
Artifact digest, receipt 또는 scope가 다르면 error이며 실행 command를 반환하지 않는다.
Malformed/지원하지 않는 proposal은 typed `park`다.

```go
// assessment는 model output이 아니라 trusted owner 관측으로 구성한다.
command, err := incidents.DecideRepair(ctx, peer, project, notification, assessment)
// err를 처리한다. 이 함수 호출 자체는 command 전송이나 graph mutation이 아니다.
```

`RepairAssessment`는 Project/Goal/Task/source, 현재 revision/target/head, effect·descendant 정산,
기존 policy/scope/authority/budget reference, 남은 repair 횟수, 허용 action과 구현 lineage를
받는다. 현재 head는 Studio의 Git 관측으로 얻어야 하며 conflict 당시 H로 추측하지 않는다.
Flow budget과 Studio 누적 usage를 확인한 trusted composition만 이 입력을 구성한다.
`RemainingRepairs`는 명시적인 repair admission 예산이며 Agent step cap이나 예산 충전이 아니다.
현재 revision과 accepted analysis revision이 다르면 `ErrRevisionConflict`로 실패 폐쇄한다.
후속 적용 시점의 경합은 Flow가 다시 검증해야 한다.

결과는 [`flow.ConflictRepairCommand`](../internal/flow/conflict_repair_command.go)다.
SourceRevision과 ExpectedRevision, target/ExpectedHead, accepted analysis Run 및 proposal
Artifact/digest, 기존 policy·scope·authority·budget reference를 보존한다. `CommandID`와 `Digest`를
각각 빈 문자열과 zero로 둔 JSON의 SHA-256이 digest이고,
`<incident>/repair/<hex digest>`가 command identity다. 동일 관측은 reopen 뒤에도 동일하다.
변경된 head/권한/배정은 다른 요청이지 기존 command의 replay가 아니다.

## 결정 표

| 관측 | 결정 |
| --- | --- |
| 기존 scope/authority/policy 안이며 예산과 effect가 정산됨 | 허용된 `reprepare`, `original_implementer_resume`, `isolated_fixer`; 매회 승인 없음 |
| 안전 조건을 만족하나 H가 이동함 | policy가 허용하는 `reprepare`; 이전 conflict 수정 제안을 그대로 실행하지 않음 |
| proposal이 park/사용자 판단을 요청 | `park` / `user_decision` |
| 목표 의미, scope, authority, integration policy 변경 | `user_decision` |
| 일반 Graph redesign | `park`, `graph_redesign_unsupported` |
| effect 미정산, 예산 소진, 필수 policy/head 관측 누락 | `park` |
| 허용되지 않은 repair action | `user_decision` |
| 구현 lineage 누락/잘못된 scope 또는 분석 Run을 구현자로 선택 | `park` |

Model의 summary/rationale는 승인 증거로 사용하지 않는다. Park/사용자 판단에는 수정 배정이 없다.
Unknown effect는 다른 결정보다 reconciliation을 우선한다.

## 두 수정 배정과 비활성 경계

`ConflictFixAssignment`는 기존 `flow.FixMode`와 `flow.FixLineage`를 재사용한다.
`original_implementer_resume`는 현재 구현 작성자의 Lane/checkpoint에서 **새 Run**으로 이어지고,
`isolated_fixer`는 독립 Lane/workspace를 요구한다. 최초 Implementer로 되돌리지 않는
[continuation lineage ADR](adr/fix-continuation-lineage.md)과 [Fix 실행 계약](fix-assignment.md)의
Crew/authority/누적 usage 경계는 유지한다.

Conflict는 accepted Review가 아니므로 `NewFixAssignment`에 가짜 ReviewVerdict를 넣지 않는다.
Conflict 배정의 `SourceRun`은 accepted Conductor NodeRun이고, `PreviousRun`/`PreviousNodeRun`과
implementation digest는 실제 구현 작성자를 가리킨다. 이 lineage는 trusted 입력이며 이후 Flow가
conflict C와 source Artifact/producer를 인증해야 한다. 기존 Review용 Studio admission은 이 새
요청을 직접 받지 않는다.

결정은 저장한 incident 상태를 변경하거나 해결하지 않는다. 새 model loop, provider 호출,
process restart, Graph write 또는 repair dispatch를 추가하지 않는다.
[Flow 적용](flow-conflict-repair.md)의 `Root.ApplyConflictRepair`는
source/revision/scope/budget/배정/digest를 재검증하고 atomic receipt를 저장한다.
`ConflictIncidents.DeliverRepair`는 아래의 영속 전송 경계를 제공한다.
실행 연결은 기존 Run/Lane·authority/usage fence와 새 후보의
Prepare/Gate/독립 Review를 보존해야 한다. Maestro 결정은 Reviewer pass나 publish 허가가 아니다.

## 영속 전송과 receipt

`DeliverRepair(ctx, peer, project, source, assessment)`는 최초 `DecideRepair` 결과를 Maestro의
`maestro_conflict_repairs`에 저장한 뒤 `RepairFlow.ApplyConflictRepair`를 호출한다. 이 독립 table은
Maestro owner가 신규/기존 DB 모두에 멱등적으로 생성하며 기존 incident·실행·소비를 변환하지 않는다.
Peer 호출 동안 Maestro writer/DB transaction을 유지하지 않는다.

`QueryRepair`는 봉인된 command와 선택적인 Flow receipt를 반환한다. command의 digest와 scope,
receipt의 source/action/graph 전환을 대조한다. 응답 유실이나 로컬 receipt 저장 실패 뒤에는 현재
head/revision/권한으로 새 결정을 만들지 않고 원 command만 재전송한다. Flow가 이미 적용한 경우에는
동일 receipt를 반환한다. 로컬 receipt 저장 뒤 반복 조회/요청은 peer를 다시 호출하지 않는다.
동시 최초 요청도 source별 첫 봉인 command를 공유한다.

이 receipt는 제한된 Graph 복구 명령의 적용 근거이며 incident 해결·Task 성공이나 Git 게시 근거가 아니다.
`park`/`user_decision`도 한 source의 봉인된 결정이므로 이후 관측 변화만으로 자동 재결정하지 않는다.
새 의미적 결정을 기존 delivery replay에 섞지 않는다. Production process peer는 notification/분석
요청과 관측을 연결한다. 일반 Task의 Conductor binding, accepted 분석 뒤 owner assessment를
구성해 `DeliverRepair`를 자동 호출하는 controller와 repair dispatch는 별도 연결 범위로
[#248](https://github.com/almightie0214/igor-theora/issues/248)에 남는다.

## 검증 evidence

M7-T09 base는 `55e8e81b97e96dd1e1a89537a7848cb075f92576`이다. Worker는 commit/head를 만들지
않으며 최종 tree identity는 relay가 기록한다. 변경은 `internal/maestro/incident/repair*.go`,
Flow typed command와 Maestro integration fixture, import boundary 검사 및 이 문서/ADR이다.

- `TestRepairDecisionPolicyAuthorizedWithoutApproval`: 세 실행 action, 두 배정 lineage, 반복 결정 identity.
- `TestRepairDecisionSafetyMatrix`: head 변경, policy/scope/권한, budget/effect, lineage, 위조 proposal.
- `TestRepairDecisionObservationFences`: stale revision, receipt, scope/target, accepted Run/Artifact/digest.
- `TestRepairDecisionReopenAndDigest`, `TestRepairDecisionMalformedProposal`: reopen과 identity, malformed output.
- `TestMaestroConflictBridgeAndMaestroRestart`: 실제 Flow accepted proposal에서 repair 결정까지 연결하고
  기존 Task park/Publish completion 및 단일 analysis Node 보존.

Windows native 검증 로그는 relay session `M7-T09-55e8e81b97e9/tmp`에 있다.
`repair-red.log`는 구현 전 undefined API 실패, `repair-focused.log`는 focused green이다.
`owner-tests.log`의 병렬 실행은 기존 `TestAgentLeaseSettlementRace`에서 deadline 실패가 있었다.
동일 owner suite를 `go test -p 1 ./internal/maestro/... ./internal/flow ./internal/crew ./internal/bridge
./cmd/maestro ./cmd/bridge ./internal/bridgewire -count=1`로 실행한 `owner-tests-serial.log`는 통과했다.
`vet.log`는 `go vet ./...`, `structure.json`/`structure.stderr`는 fresh build한
`structurecheck -root .`의 exit 0 결과다. 다른 플랫폼 native, 실제 provider/IPC 및 repair 실행은
검증했다고 주장하지 않는다.
