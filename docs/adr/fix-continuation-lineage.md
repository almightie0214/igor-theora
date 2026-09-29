# Fix implementation lineage와 park continuation 분리

- 상태: accepted
- 관련: [Fix assignment](../fix-assignment.md), [역할 경계](../agents-and-runtime.md#fix-경로)

## 결정

`fix_assignment.Lineage`는 검토된 implementation Artifact의 즉시 직전 작성자를 고정한다. 같은 Fix Node를 park에서 재개할 때는 이 lineage를 변경하지 않는다. Flow가 claim에 봉인한 `ContinuationRun`이 재개할 직전 Fix Run을 별도로 가리킨다. Studio는 동일 Node·assignment·Role/output·workspace 및 terminal/effect를 확인하고, loop claim transaction에서 budget account head를 검증한다. 새 Run이나 새 approval은 소비와 미정산 effect를 초기화하지 않는다.

Agent·Crew·provider·model·account의 교체는 portable Session과 artifact provenance를 무효화하지 않는다. 새 실행 시도에서는 Flow가 현재 가능한 Agent를 선택하고 Crew가 현재 Role·output·Tool authority와 route를 검증한다. 원래 Agent가 여전히 적합하면 우선하지만, 없거나 역할이 달라졌으면 같은 Role/output을 수행할 다른 Agent를 사용할 수 있다. 기존 준비 호출의 재생은 원 admission을 유지한다.

`original_implementer_resume`는 검토된 implementation의 Session과 업무 공간으로 복귀한다는 뜻이다. 작성자 provenance는 바꾸지 않으며 실행 직원의 현재 배정과 구분한다. Studio는 직원이나 Role 계약이 바뀌면 새 Lane을 사용하되 같은 Session·generation·누적 budget을 유지한다. Reviewer 배제는 원 작성자와 각 실행 시도의 실제 작성자 모두를 포함하며, Reviewer가 수정 권한을 얻는 것은 아니다.

Flow settlement 전 중단된 시도의 회계는 park checkpoint와도 구분한다. Flow의 immutable claim은 마지막 park 이후 replacement chain을 오래된 순서의 `ReplacedRuns`로 봉인한다. Studio는 명시된 시도의 동일 Node·input·assignment·Role/output·workspace와 terminal/effect, accounting predecessor 연결을 검증한 뒤 `Budget.PreviousRun`만 전진시킨다. Studio admission/loop 이전 중단은 계정을 소비하지 않으므로 건너뛰지만, 미정산 loop는 건너뛰지 않는다. 임의 account head를 선택하지 않으며 실제 loop claim의 head fence는 그대로 유지한다.

## 근거와 결과

Artifact predecessor를 budget resume predecessor로도 사용하면 첫 Fix가 account head를 이동시킨 뒤 재개가 영구 conflict가 된다. 반대로 head만 보고 재개를 선택하면 다른 Node나 미정산 Run을 채택할 수 있다. 인증된 두 lineage를 분리하면 이 문제를 해결하면서 immutable terminal Run과 account head fence를 유지할 수 있다.

독립 Fixer의 최초 context에서는 이전 작성자의 private checkpoint를 제외한다. 동일 Fix의 인증된 재개에서는 자신의 checkpoint를 사용할 수 있다. 실제 provider context projection은 accounting evidence의 보존과 별도로 검사한다.
