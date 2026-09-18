# 통합 예약 정산과 재진입

이 문서는 Flow의 target scheduling 예약 정산 public boundary와 검증 근거를 설명한다.
게시 authority 정본은 [integration publish](integration-publish.md), lifecycle 규칙은
[통합 순서와 worktree](graph-execution.md#통합-순서와-worktree)다. 외부 effect reconciliation이나
Task completion을 이 API가 대신하지 않는다.

## 예약 정산

Trusted composition은 `Root.SettleIntegrationReservation(SettleIntegrationReservationCommand)`에
`Project`, `CommandID`, `Reservation`, `SourceRun`, `ExpectedRevision`을 전달한다.
`QueryIntegrationConflicts`의 reservation/source identity와 `QueryBundle`의 현재 revision을 사용한다.
Flow는 호출자가 주장한 safety boolean 대신 같은 transaction 안에서 다음을 읽는다.

- 예약의 Project/Task/Graph/branch/round와 현재 parked integration stage의 최신 Run.
- ordinary descendant를 포함한 해당 execution graph의 모든 Run history.
- source reservation의 미정산 publish intent와 retained `flow_execution_resources`.

Active Run은 먼저 stop/settle해야 한다. 미정산 intent, target effect key 또는 scope 없는 unknown은
`TargetQuarantined=true`, `Released=false`를 반환해 기존 target 예약을 보존한다.
Scope가 확인되는 다른 resource의 unknown은 exact Run/resource를 `Quarantined`에 기록하고
그 lease와 provider slot을 삭제하지 않는다. Target scheduling 예약만 해제하여 독립 Task가
동일 target에서 전진할 수 있다. Resource alias와 모든 write의 선언은 기존
`ExecutionResources`의 trusted adapter 계약을 따른다.

해제는 `flow_integration_releases`, queue flag, event와 command receipt에 atomic하게 기록한다.
Receipt replay는 restart 뒤에도 새 owner의 예약을 변경하지 않는다. Release된 queue row는 history로
남지만 다시 claim하지 않는다. Quarantine 결과도 sealed command receipt이며 reconciliation 후
재평가에는 새 command identity가 필요하다. 이 API 자체는 unknown effect를 settled로 바꾸지 않는다.

Common conflict Investigation/workflow는 기존 예약 또는 authentic release 기록을 인정한다. 다른 Task의
새 publish intent를 과거 conflict의 effect로 오인하지 않으며 자신의 source intent·Run/slot 검증은 유지한다.
[Conflict 수정 후보](conflict-fix-execution.md)가 만든 새 Prepare는 release 이후 기존 queue admission을
통해 실행된다. Maestro 승인이나 release가 독립 gate/review 또는 exact-ref 확인을 대신하지 않는다.

안전하게 복구된 `interrupted` Run은 result가 없을 수 있다. Flow recovery가 기록한
`ReplaySideEffectFree` interruption과 slot/resource 해제, unresolved call hold 부재를 함께 확인하면
이를 unknown으로 재분류하지 않는다. Retained slot/resource나 call hold가 있으면 이 예외를 적용하지 않는다.

## Park와 budget 재진입

구조 검사 owner가 확인한 종료는 `ConfirmGateStopped`로 원 Run result digest에 묶인 별도 정산 receipt에 기록한다. 원 result는 보존하고 unknown의 종료 확인 projection만 추가한다. 현재 Gate의 최신 suspended Run, 원 preparation candidate, 미정산 호출 부재와 retained resource의 정확한 범위를 검사한다. 다른 자원이나 원래 범위가 확인되지 않으면 slot을 해제하지 않는다. 정산된 Gate는 아래 기존 fresh-round 경로로 들어가며 검사 성공·review pass·Task 완료로 바뀌지 않는다.

Integration stage의 `ResumeParked`는 이전 checkpoint와 candidate binding으로 직접 재개하지 않는다.
먼저 예약을 정산하고 trusted operator가 `Root.ReenterIntegration(ReenterIntegrationCommand)`을 호출한다.
Command는 release identity/source Run, current graph revision, 새 `BudgetReference`와 승인된 총
`MaxRounds`를 명시한다. 소모 round를 초기화하거나 model output을 budget 권한으로 취급하지 않는다.

Flow는 release 이후에도 현재 Run/effect/intent를 재검사하고 새 revision의 Prepare/Gate/Review/Publish를
설치한다. 같은 구현 C와 target/specification input만 이어받고 candidate/gate/review는 새 round에서
생성한다. Studio가 새 Prepare 실행 시 최신 H를 읽는다. 기존 terminal Run/result는 수정하지 않는다.
Conflict는 common Investigation의 bounded action과 ordinary `fix_assignment`/reprepare 경로를, review
finding은 기존 Review correction assignment 경로를 따른다. 새 Publish는 계속 parked이며 exact-ref
completion은 후속 owner 경계다.
재진입은 초기화된 runtime의 실제 capacity로 projection을 계산한다. 독립 작업의 active/quarantined
slot도 같은 capacity 관측에 포함하며 `ResumeParked`와 동일한 admission lock으로 runtime 정책을 보호한다.

## M7-T12 검증 근거

Base: `949336ecc1a6c043eb462049a3bcd052ed714201`. 구현은 `internal/flow/integration_release.go`,
`integration_reentry.go`, queue/analysis/resume 연결과 대응 회귀 테스트에 있다.
최종 head/tree 및 통합 판단은 relay 소유다.

- `TestIntegrationReleaseConflictAllowsIndependentTask`: release, reopen/replay, sibling 전진, 완료 금지.
- `TestIntegrationReleaseUnknownScopeAndRollback`: receipt write crash rollback, exact quarantine와 재사용 차단.
- `TestIntegrationReleaseWaitsForActiveDescendant`, `TestIntegrationUnknownIntentNeverReleases`:
  active ordinary analysis descendant와 미정산 publish effect를 실패 폐쇄한다.
- `TestIntegrationReleaseBeforeConflictAnalysis`, `TestIntegrationReleasedConflictAnalysisAndRepair`,
  `TestConflictRepairFixedCandidateKeepsReviewAndPublishFences`: 조사/repair와 두 수정 배정의 fresh Prepare.
- `TestIntegrationBudgetReentryStartsFreshPreparation`, `TestIntegrationParkedGateRequiresFreshRound`:
  head-change exhaustion/Run budget park, 새 round 입력, 이전 terminal history 보존.

Windows native evidence는 relay session `M7-T12-949336ecc1a6/tmp`에 보존한다.
`release-red.log`는 API 구현 전 실패, `release-green.log`/`flow-final.log`는 focused/Flow 검증이다.
`go-test.log`에서 Studio 이외 모든 package는 통과했지만 Studio는 기본 10분 timeout에 도달했다.
`studio-a-m.log`, `studio-n-r.log`, `studio-s-z.log`는 모든 Studio `Test*`를 빠짐없이 분할 실행한
통과 근거다. 중간 `studio-n-z.log`도 timeout이며 통과 근거로 사용하지 않는다.
최종 non-Studio 재실행 `non-studio-final.log`의 Bridge lease-race fixture는 짧은 context deadline으로
실패했으나 조건 변경 없이 package 단독 재실행 `bridge-final.log`에서 통과했다. 나머지 package는
`non-studio-final.log`에서 통과했다. `go-vet.log`, `structure.json`/`structure.err`는 vet와 fresh-built
구조 검사 근거이며 hard/blocking finding은 0건이다.
다른 플랫폼 native나 실제 provider 호출, target ref 게시를 수행했다고 주장하지 않는다.

### Review round 1 수정

두 P2 finding을 모두 재현하여 수정했다. `review-red.log`에 독립 작업 두 개의 slot 점유 중
재진입 실패와 안전한 predecessor recovery 이후 잘못된 quarantine 실패를 기록했다.
`TestIntegrationBudgetReentryStartsFreshPreparation`은 독립 작업 두 개가 실행 중인 상태를 포함한다.
`TestIntegrationReleaseAfterSafePredecessorRecovery`는 seed interruption/restart/retry 성공 후 conflict
예약 해제를 검증한다. `TestIntegrationReleaseRetainsInterruptedUnknown`은 unsafe replay와 unresolved
provider call이 있는 side-effect-free interruption의 quarantine을 유지하는 음성 대조군이다.

수정 후 `review-green.log`, `review-flow.log`, `review-consumers.log`, `review-studio.log`에 focused,
Flow 전체, non-Studio 소비 package, Studio `Integration|Conflict` 회귀 테스트 통과를 기록했다.
`review-vet.log`와 갱신한 `structure.json`/`structure.err`도 통과했으며 구조 hard/blocking finding은 0건이다.
