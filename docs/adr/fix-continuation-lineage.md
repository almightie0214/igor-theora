# Fix implementation lineage와 park continuation 분리

- 상태: accepted
- 관련: [Fix assignment](../fix-assignment.md), [역할 경계](../agents-and-runtime.md#fix-경로)

## 결정

`fix_assignment.Lineage`는 검토된 implementation Artifact의 즉시 직전 작성자를 고정한다. 같은 Fix Node를 park에서 재개할 때는 이 lineage를 변경하지 않는다. Flow가 claim에 봉인한 `ContinuationRun`이 재개할 직전 Fix Run을 별도로 가리킨다. Studio는 동일 Node·assignment·Crew·workspace 및 terminal/effect를 확인하고, loop claim transaction에서 budget account head를 검증한다. 새 Run이나 새 approval은 소비와 미정산 effect를 초기화하지 않는다.

지원 불가로 확정·정산된 모델 경로의 교정은 기존 Crew 전체 digest 일치 대신 같은 Agent·Role 계약·Tool 권한을 확인한다. 원 작성자와 workspace는 assignment에 계속 고정하며, 경로 변경 허가는 artifact predecessor가 아니라 `ContinuationRun`이 가리키는 중단된 Fix의 결과에서 확인한다. 기존 작성자 재개와 독립 Fixer 모두 같은 기준을 사용한다. 다른 중단 원인·권한 변경·미정산 usage/effect는 경로 교정으로 우회하지 않는다. 별도 Fix 복구 경로를 추가하지 않고 기존 admission과 owner 실행 요청을 사용한다.

이미 admission된 successor의 replacement는 그 successor의 Crew·감독 budget을 복원한다. `ContinuationRun`이 더 오래된 모델 거절을 가리키더라도, 이후 Crew 설정 저장을 새 경로 선택의 근거로 쓰지 않는다. Studio admission 전 중단되어 보존 manifest가 없을 때만 원 parked source에서 현재 경로를 선택한다.

`original_implementer_resume`의 local 수정 주체는 현재 검토된 implementation의 작성자다. isolated Fixer가 그 implementation을 생산했다면 local 후속 round는 해당 Fixer의 exact Crew·Lane·workspace를 이어받는다. 최초 Implementer의 stale implementation이나 private context로 되돌아가지 않는다. structural/repeated/context finding도 같은 작성자의 업무를 이어간다. 독립 Fixer는 Maestro의 별도 conflict 배정에서만 선택하며 정상 리뷰 지적의 종류로 선택하지 않는다. Reviewer는 어느 경로에서도 수정 권한을 얻지 않는다.

Flow settlement 전 중단된 시도의 회계는 park checkpoint와도 구분한다. Flow의 immutable claim은 마지막 park 이후 replacement chain을 오래된 순서의 `ReplacedRuns`로 봉인한다. Studio는 명시된 시도의 동일 Node·input·assignment·Crew·workspace와 terminal/effect, accounting predecessor 연결을 검증한 뒤 `Budget.PreviousRun`만 전진시킨다. Studio admission/loop 이전 중단은 계정을 소비하지 않으므로 건너뛰지만, 미정산 loop는 건너뛰지 않는다. 임의 account head를 선택하지 않으며 실제 loop claim의 head fence는 그대로 유지한다.

## 근거와 결과

Artifact predecessor를 budget resume predecessor로도 사용하면 첫 Fix가 account head를 이동시킨 뒤 재개가 영구 conflict가 된다. 반대로 head만 보고 재개를 선택하면 다른 Node나 미정산 Run을 채택할 수 있다. 인증된 두 lineage를 분리하면 이 문제를 해결하면서 immutable terminal Run과 account head fence를 유지할 수 있다.

독립 Fixer의 최초 context에서는 이전 작성자의 private checkpoint를 제외한다. 동일 Fix의 인증된 재개에서는 자신의 checkpoint를 사용할 수 있다. 실제 provider context projection은 accounting evidence의 보존과 별도로 검사한다.
