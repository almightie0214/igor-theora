# Conflict repair 결정과 Review 수정 배정의 분리

- 상태: accepted
- 관련: [Maestro 복구](../maestro.md#bootstrap-integration-conflict-복구),
  [repair 결정 계약](../maestro-repair-decisions.md), [Fix assignment](../fix-assignment.md)

## 결정

Maestro는 accepted Conductor proposal을 조언으로만 소비한다. 기존 scope·권한·budget 안의
policy-authorized repair는 매회 사용자 승인 없이 typed command로 결정한다. 목표 의미·scope·권한·
integration policy 변경은 사용자 판단을 요청하고 일반 Graph redesign은 park한다.
현재 head 관측은 Studio, 현재 graph revision과 적용 transaction은 Flow가 소유한다.
Model output은 policy/authority/budget 승인 증거가 아니며 trusted composition이 별도로 관측한다.

Conflict 수정 요청은 기존 `FixMode`와 `FixLineage`를 재사용하되, accepted Review를 요구하는
`FixAssignment`와 구분한 `ConflictFixAssignment`로 표현한다. Conflict 분석을 ReviewVerdict로
위장하지 않는다. Conflict lineage의 `SourceRun`은 accepted Conductor NodeRun이고 이전 구현
Run/NodeRun/digest는 실제 구현 작성자를 고정한다. 후속 Flow 적용은 source conflict C와 해당
producer를 인증하고 Studio admission의 Crew·Lane·workspace·authority·누적 usage fence를 유지한다.

결정 함수는 실행 authority, Task 완료 또는 Reviewer pass를 만들지 않는다. 실제 전송 전에
sender가 exact command를 durable하게 봉인하고, Flow는 source/revision/scope/budget/배정과
command digest를 재검증한 atomic receipt로 적용한다. 응답 유실은 봉인한 command의 replay이며
새 head나 policy로 재계산한 다른 command로 대체하지 않는다.

## 근거

기존 Review 전용 constructor를 conflict에 그대로 적용하려면 존재하지 않는 gate/review evidence를
만들어야 하며 accepted Review invariant가 약화된다. 반대로 Run/Lane 배정을 별도 문자열이나
새 model loop로 복제하면 구현 lineage와 누적 회계 경계가 갈라진다. 공유 타입은 유지하되 source
계약과 admission을 구분하면 두 배정과 실패 폐쇄를 모두 보존할 수 있다.
