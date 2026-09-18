# Conflict action 결정과 Review 수정 배정의 분리

- 상태: accepted
- 관련: [Maestro 복구](../maestro.md#integration-conflict-복구),
  [repair 결정 계약](../maestro-repair-decisions.md), [Fix assignment](../fix-assignment.md)

## 결정

Maestro는 common Investigation의 accepted Conductor proposal을 복구 방향으로 소비한다. 기존
scope·권한·budget 안의 policy-authorized action은 매회 사용자 승인 없이 `ApplyInvestigation`으로
검증·적용한다. 목표 의미·scope·권한·integration policy 변경은 사용자 판단을 요청하고 일반 Graph
redesign은 park한다. 현재 head 관측은 Studio, 현재 graph revision과 적용 transaction은 Flow가 소유한다.
Model output은 policy/authority/budget 승인 증거가 아니며 trusted composition은 Flow가 직접 읽지 못하는
현재 owner observation만 조합한다.

Conflict 수정 요청은 기존 `FixMode`와 `FixLineage`를 재사용하고 `FixAssignment`의 strict source union에서
common Investigation source/proposal을 인증한다. Conflict Investigation을 `ReviewVerdict`로 위장하지 않는다.
Flow는 accepted Fix action에서 deterministic `development.triage` producer를 Graph에 추가하고 real
`flow.development.fix_assignment` Artifact를 만든다. 그 assignment는 accepted Investigation Run/proposal과
이전 implementation/finalizer lineage를 고정하며, ordinary Fix admission이 Crew·Lane·workspace·authority·
누적 usage fence를 그대로 유지한다.

Accepted decision은 실행 authority, Task 완료 또는 Reviewer pass를 만들지 않는다. Flow의 common
`ApplyInvestigation` transaction이 source/revision/policy/scope/budget/effect/head/lineage와 accepted
proposal을 재검증하고 decision/Graph/common command receipt를 원자적으로 기록한다. 응답 유실은 exact
common receipt를 replay하며 새 head나 policy로 과거 결정을 다시 봉인하지 않는다. Fix/reprepare 결과는
fresh Prepare/Gate/independent Review와 normal non-force publish를 다시 거친다.

## 근거

기존 Review source를 conflict에 그대로 적용하려면 존재하지 않는 gate/review evidence를 만들어야 하며
accepted Review invariant가 약화된다. 반대로 Run/Lane 배정을 별도 conflict lifecycle이나 model loop로
복제하면 구현 lineage와 누적 회계 경계가 갈라진다. 하나의 `FixAssignment` 계약에서 source union만
구분하고 deterministic producer와 ordinary Fix를 재사용하면 provenance와 실패 폐쇄를 함께 보존할 수 있다.
