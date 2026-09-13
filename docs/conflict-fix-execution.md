# Conflict Fix 실행과 새 후보

이 문서는 Studio의 conflict 수정 배정 소비와 Bridge 연결을 설명한다. Source·revision·scope·budget
승인 정본은 [Flow repair 적용](flow-conflict-repair.md), Run/Lane 계약은
[Fix assignment](fix-assignment.md)다. 이 경계는 예약 해제, Reviewer pass나 게시 권한을 만들지 않는다.

## Admission과 workspace

Bridge `agentRuntime.admitFix`는 `Node.ConflictRepair`가 있으면 `Root.ReadConflictRepair`로 active
claim을 인증한 뒤 `Store.AdmitConflictFix(ConflictFixCommand)`를 호출한다. `repair_proposal`을
ReviewVerdict로 바꾸지 않는다. Studio는 봉인된 Node command의 assignment·digest와 실제 input
binding/digest를 검증하고 기존 `admitAssignedFix`의 predecessor manifest, Crew, terminal/effect,
누적 budget 및 loop-claim fence를 재사용한다.

Trusted binding은 `AgentBinding.FixPreviousLane`, `RepairWorkspace`, `Execution`을 제공한다.
`RepairWorkspace`는 기존 `AllocateWorktree`의 receipt이며 Bridge가 **현재** Flow claim의
`ValidateExecutionResources`로 physical path lease를 검증한다. 과거 receipt는 lease를 대신하지 않는다.

- `original_implementer_resume`: 원 구현 작성자의 exact Crew·Lane·workspace를 유지하고 새 Run을
  만든다. Retained implementation의 producer와 worktree owner를 대조한다. 과거 terminal Run은
  변경하지 않고 인증된 checkpoint만 이어받는다.
- `isolated_fixer`: 현재 Fix claim용 독립 owned workspace와 새 Fixer Room/Lane을 요구한다.
  원 workspace를 재사용하거나 private checkpoint를 복사하지 않는다.
- 같은 Fix의 park 재개는 Flow의 `ContinuationRun`과 기존 `resumeFix`가 predecessor·assignment
  command digest·Crew·workspace·budget account를 대조한다. 새로운 budget으로 초기화하지 않는다.

Conflict packet은 Flow가 봉인한 `TaskMaterial.Node.ConflictRepair.Source`의 H/C/merge-base/reference와
`assignment` input의 accepted proposal이다. 기존 protected task context와 `source.read`를 사용하며
별도 model loop나 prompt authority를 추가하지 않는다. Tool ceiling과 execution profile/approval은
기존 Studio owner가 계속 검증한다.

정식 개발 세션은 claim 전에 Studio `WorkSession`으로 conflict assignment를 읽어 자원을
계획하고, claim 뒤 `ReadConflictRepair`로 다시 인증한다. 원 작성자 경로는 실제 이전 workspace와
Crew를 복원한다. 신규 독립 Fixer는 원 구현 commit에서 별도 worktree와 scratch를 할당하며,
동일 Fix의 재개·replacement만 그 Fix의 기존 private 세션을 선택한다.

## 새 Artifact와 독립 검토

`CaptureConflictImplementation`은 현재 lease와 owned checkout, clean commit, 원 C의 ancestry를
검증한다. 원 Lane의 receipt를 유지해도 새 Artifact provenance는 **수정 Run**에 고정한다.
기존 구현 tag나 terminal manifest를 덮어쓰지 않는다.

정식 native loop의 결과 저장은 `CaptureAdmittedConflictImplementation`을 사용한다. 저장된
manifest digest, completed loop와 정산 결과, 실제 predecessor를 확인한 뒤 Studio가 만든 clean
commit을 위 capture에 전달한다. 이 경로의 모델 reference 문자열은 Git evidence가 아니다.

Bridge `captureConflictResult`는 `normalizeAgentResult`가 직렬화한 `LoopOutput` envelope를 먼저
읽는다. Contract는 `implementation_result` 또는 `revised_artifact`이며 `reference` 문자열은
`ImplementationReference`의 JSON 인코딩이다 (`Object`: retained tag object ID,
`Digest`: 32-byte JSON 배열). Path나 `artifact:...` 같은 불투명 ID는 이 consumer의 형식이 아니다.
Envelope/digest와 reference를 검증한 뒤 retained implementation에서 commit을 읽고 위 capture를
수행한다. 모델 reference 자체를 Flow의 새 구현 증거로 신뢰하지 않는다.
Capture/lease 오류는 성공을 정산하지 않고 기존 unknown-effect 경로로 보존한다.

Flow의 기존 Fix settlement와 repair template은 새 implementation을 Prepare와 Review에 연결한다.
Prepare는 재진입 시 최신 H를 읽고 새 candidate를 만들며 같은 tree라도 이전 gate/review를 재사용하지
않는다. 독립 Reviewer는 resolver Lane·checkpoint 없이 candidate/Gate의 exact tree를 읽는다.
Maestro 승인이나 repair 성공만으로 Publish 또는 Task 성공이 되지 않는다.

## 검증과 남은 owner 경계

M7-T11 base: `1a31d2a6a006a1956febb22dd72e0addfdc045d0`. 변경 owner는
`internal/studio/conflict_fix*.go`, Fix admission/resume 공통부, Bridge conflict 연결과 Flow 회귀 테스트다.
최종 head/tree와 통합 판단은 relay가 기록한다.

- `TestConflictFixActualResolutionAndFreshCandidate`: 두 배정에서 실제 Git conflict를 deterministic
  local resolver로 해결한다. 새 manifest, reopen replay, park resume, 누적 usage, 새 Artifact producer,
  최신 H 재준비, fresh structural checker와 독립 Reviewer packet, terminal 기록 보존을 검증한다.
- `TestConflictFixWorkspaceAndEffectFences` / `TestConflictFixRejectsChangedSealedBindings`:
  source binding 변조, 미소유 checkout, lease 누락, Reviewer 수정 배정, 미정산 effect를 거부한다.
- `TestConflictResultNormalizedEnvelope`: 두 배정에서 실제 Flow conflict/analysis/repair claim을 만들고
  `normalizeAgentResult` 출력을 Bridge capture에 전달해 수정 Run provenance와 Flow settlement를
  확인한다. Envelope를 reference로 직접 읽던 오류는 `review-red.log`에서 재현했다.
  `TestConflictSubmittedReferenceRejectsMalformedEnvelope`는 누락·변조·잘못된 reference 형식을 거부한다.
- `TestConflictRepairFixedCandidateKeepsReviewAndPublishFences`: 실제 Flow repair command/claim/settlement로
  새 Artifact와 후속 입력을 확인하고 Publish park 및 기존 target 예약 fence를 보존한다.

Windows native focused output은 relay session `M7-T11-1a31d2a6a006/tmp`의 `owners-focused.log`,
`conflict-final.log`, `flow-candidate.log`다. `repair-red.log`는 구현 전 missing consumer 실패다.
최종 전체 검증은 `go-test-green.log`/`go-test-green.err`, `go-vet.log`, fresh-build
`structure.json`/`structure.err`에 둔다. 전체 Go suite, vet, 구조 gate는 통과했고 구조 blocking은 0건이다.
초기 `go-test.log` 실행은 진행 중 추가한 park-resume fixture의 미저장 loop 결과로 실패했으며
fixture 수정 뒤 `conflict-final.log`와 `go-test-final.log`에서 통과했다. 추가 전체 재실행
`go-test-confirmed.log`의 기존 `TestNativeAgentProgressAndRestart`는 fixture dispatch 중
`effect unknown`으로 실패했다. 경계를 완화하지 않고 `native-retry.log`의 단독 재실행과
`go-test-green.log`의 최종 전체 실행에서 통과를 확인했다.
Review round 1의 envelope 수정은 `review-bridge.log`, `review-suite.log`/`review-suite.err`,
`review-vet.log`, `review-structure.json`/`review-structure.err`에서 재검증했다. 전체 suite와 vet가
통과했고 fresh structural checker의 hard/blocking finding은 0건이다.
실제 provider 호출이나 target ref 게시, 다른 플랫폼 native 실행을 검증했다고 주장하지 않는다.

기존 conflict target 예약은 [통합 예약 정산](integration-reservation-settlement.md)의
`SettleIntegrationReservation`으로 해제한다. 정산 전 새 Prepare claim은 차단되며, 정산 뒤에도
기존 queue/resource admission과 최신 H의 fresh candidate 검증을 우회하지 않는다.

정식 Maestro apply 연결은 저장된 repair receipt를 먼저 재사용한다. 신규 실행 결정은 봉인된
command와 현재 owner assessment, exact source/incident/accepted proposal을 검증한 뒤 원 conflict
예약을 위 Flow 명령으로 정산한다. 명령 ID는 repair command에서 결정적으로 만들고 source Run과
현재 expected revision을 고정한다. Flow의 `Released` 확인 뒤에만 repair Graph를 적용하므로 신규
Fix와 예약 정산이 경쟁하지 않는다. 정산 이후 응답 유실·적용 실패는 기존 정산 receipt로 재개하며,
unknown effect·active descendant를 Bridge가 성공 또는 정산으로 바꾸지 않는다. 읽기 assessment는
예약을 변경하지 않는다.
