# 통합 예약 정산과 재진입

이 문서는 Flow의 target scheduling 예약 정산 owner boundary와 검증 근거를 설명한다.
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

실제 writer가 살아 있으면 원 executor와 child의 종료·join을 먼저 확인한다. Flow의 결과나
Stop receipt만으로 물리 종료를 대신하지 않는다. 영속 unknown intent와 자원 선언은 원
이력으로 보존하며 그 자체로 scheduling 예약을 영구 유지하지 않는다. Live operation은 exact
key 경합을 계속 보호하고 현재 round의 queue unique index·순서 조정은 유지한다.

Retired Workflow의 예약은 실제 writer가 끝난 뒤 기존 `flow_integration_releases`, queue flag,
event와 command receipt 경로로 원자적으로 해제한다. 같은 receipt replay는 새 round의 예약을
바꾸지 않는다. 원 intent·result·usage bytes는 변경하지 않으며 release를 게시 성공이나 Task
완료로 간주하지 않는다. Local bare target의 H→M CAS와 M 이후 N 관측은
[게시 계약](integration-publish.md)을 따른다.

Common Investigation과 새 Prepare는 현재 round의 원 예약 또는 authentic release를 참조한다.
원 source의 unknown 기록을 다른 Task의 효과로 오인하지 않는다. 새 candidate에는 정상
Gate·독립 Review·exact ref 확인이 필요하다. 운영 적용·검증 완료 여부는 candidate evidence가
정하며 아래 과거 검증 기록이 현재 변경의 성공을 대신하지 않는다.
## Operational Gate 재실행과 budget 재진입

구조 검사 owner가 확인한 종료는 원 `gate` operation과 Run result digest에 묶인 `ConfirmExecutionOperation` receipt로 기록한다. 원 result는 보존하고 별도 확인 근거로 현재 효과 상태를 해석한다. 완료 receipt 조회·정산과 같은 Run의 완료 결과 수락은 자동으로 이어지지만, 실패한 검사를 새로 실행하는 허가는 아니다. 원 unknown을 보존하며 실제 writer가 남아 있으면 점유를 유지한다. Unknown 이력만으로 retired round를 영구 점유하지 않는다.

정식 Task 실행 요청이 현재 source/result·Graph·scope/control에 고정되면 `ContinueOwnerGate`가 그 요청과 Studio의 원 Gate receipt를 다시 검증한다. 새 Prepare/Gate/Review/Publish는 같은 semantic round와 원 repair budget을 유지한다. 원 구현·입력을 이어받고 현재 head/candidate는 새 Prepare가 관측한다. 원 Gate Run/result를 다시 running으로 만들지 않는다. 기존 effect/slot 보호는 원 source에만 정산하고 다른 Run의 보호는 유지하며, 새 claim의 충돌 검사는 정상 scheduler가 수행한다. 미착수 승인 중단은 없는 operation이나 receipt를 합성하지 않는다.

동일 설정에서 실패한 검사를 무조건 반복하지 않도록 새 operational recheck는 명시적인 Task 실행 요청을 요구한다. 취소된 시도도 같은 요청 없이 재시작되지 않는다. 사용자는 [정식 wake/실행 화면](development-session.md)으로 요청하며 내부 Run·reservation이나 단계별 정산 command를 조합하지 않는다.

Integration stage의 일반 `ResumeParked`는 이전 checkpoint와 candidate binding으로 직접 재개하지 않는다.
예외는 지원 불가 모델로 확정·정산된 Reviewer의 경로 교정이다. Flow가 현재 같은 branch·round의
미해제 예약을 확인할 때만 같은 Review를 이어가며, Studio는 exact packet과 동일 Agent·계약·권한을
다시 확인한다. [Reviewer 재개 계약](reviewer-packet.md#권한과-실행-보장)을 따른다. 예약이 해제된
Review와 다른 통합 단계의 중단에는 이 예외를 적용하지 않는다.
정산된 integration 중단을 다시 실행하는 내부 owner 경로는 먼저 예약을 정산하고
`Root.ReenterIntegration(ReenterIntegrationCommand)`을 호출한다. 위 operational recheck는 이 경로를 사용하지 않는다.
Command는 release identity/source Run과 current graph revision을 고정한다. budget 중단의 continuation이면 새 trusted `BudgetReference`를 연결하지만 이전 사용량을 초기화하지 않으며 model output을 budget 권한으로 취급하지 않는다.

Flow는 release 이후에도 현재 Run/effect/intent를 재검사하고 새 revision의 Prepare/Gate/Review/Publish를
설치한다. 같은 구현 C와 target/specification input만 이어받고 candidate/gate/review는 같은 semantic round의 새 attempt에서
생성한다. Studio가 새 Prepare 실행 시 최신 H를 읽는다. 기존 terminal Run/result는 수정하지 않는다.
Conflict는 common Investigation의 bounded action과 ordinary `fix_assignment`/reprepare 경로를, review
finding은 기존 Review correction assignment 경로를 따른다. 새 Publish는 계속 parked이며 exact-ref
completion은 후속 owner 경계다.
재진입은 초기화된 runtime의 실제 capacity로 projection을 계산한다. 독립 작업의 active/quarantined
slot도 같은 capacity 관측에 포함하며 `ResumeParked`와 동일한 admission lock으로 runtime 정책을 보호한다.

## M7-T12 당시 검증 근거

이 절은 당시 commit의 기록이다. Unknown의 durable hold와 same-ID 복구에 대한 옛 기대는 현재 [실행 복구 계약](execution-recovery-contract.md)으로 대체되며 현재 candidate의 통과 근거로 사용하지 않는다.

Base: `949336ecc1a6c043eb462049a3bcd052ed714201`. 구현은 `internal/flow/integration_release.go`,
`integration_reentry.go`, queue/analysis/resume 연결과 대응 회귀 테스트에 있다.
최종 head/tree 및 통합 판단은 relay 소유다.

- `TestIntegrationReleaseConflictAllowsIndependentTask`: release, reopen/replay, sibling 전진, 완료 금지.
- `TestIntegrationReleaseUnknownScopeAndRollback`: receipt write crash rollback, exact quarantine와 재사용 차단.
- `TestIntegrationReleaseWaitsForActiveDescendant`, `TestIntegrationUnknownIntentNeverReleases`:
  active ordinary analysis descendant와 미정산 publish effect를 실패 폐쇄한다.
- `TestIntegrationReleaseBeforeConflictAnalysis`, `TestIntegrationReleasedConflictAnalysisAndRepair`,
  `TestConflictRepairFixedCandidateKeepsReviewAndPublishFences`: 조사/repair와 두 수정 배정의 fresh Prepare.
- `TestIntegrationBudgetReentryStartsFreshPreparation`, `TestIntegrationParkedGateRequiresFreshAttempt`:
  Run budget park, same-round fresh 입력, 누적 budget lineage와 이전 terminal history 보존.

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
