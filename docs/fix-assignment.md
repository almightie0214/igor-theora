# Fix assignment 실행 경계

이 문서는 Flow가 Review correction 또는 accepted conflict Investigation에서 실제 Fix 배정을 만들고 Studio가
새 Run을 admission하는 현재 public 계약을 설명한다. 역할 선택의 정본은
[Fix 경로](agents-and-runtime.md#fix-경로)다. Publish·Task 완료와 source 의미의 최종 승인은 이 배정
경계의 권한이 아니다.

## Flow: 확인과 고정 입력

- `FixAssignment`는 strict source union이다. Review-backed assignment는 accepted `ReviewVerdict`와
  `FixLineage`를, conflict-backed assignment는 accepted common Investigation source/proposal identity와
  `FixLineage`를 가진다. `DecodeFixAssignment`는 정확히 한 source만 있는 payload를 허용한다.
- `flow.NewFixAssignment`는 Review correction용이고 Verification은 required다. 모든 Review finding은
  `original_implementer_resume`로 현재 implementation 작성자에게 돌아가며 지적 종류/반복 횟수만으로
  Agent를 바꾸지 않는다.
- `flow.NewConflictFixAssignment`는 conflict Fix용이다. `Source`, `Incident`, `Notification`,
  `AnalysisRun`, `ProposalArtifact`, `ProposalDigest`를 pin하며 가짜 `ReviewVerdict`/finding을 만들지 않는다.
- Assignment producer는 기존 Flow Artifact result API로 payload를 봉인한다. Template composition은 그 producer의 `assignment` output을 새 Fix의 required input에 연결한다. 선행 Artifact가 없으면 Fix를 dispatch하지 않는다.
- `Root.ReadFixAssignment`는 항상 실제 `fix_assignment` Artifact를 읽는다. Review source에서는 accepted
  Review/result와 round/input을, conflict source에서는 deterministic assignment producer Run과 accepted
  common Investigation/proposal/source evidence를 인증한다. 두 경로 모두 동일 implementation Artifact와
  Project/Goal/Task/round lineage를 확인한다. `PreviousNodeRun`은 그 implementation의 Flow producer이고
  `PreviousRun`은 대응하는 Studio Run이다.
- Bridge의 Fix success는 claim lease lock 안에서 `SettleDevelopmentResult`로 정산하고 성공한 뒤에만 renewal을 완료 처리한다. Park/unknown effect는 기존 일반 정산 경로를 유지한다.
- Flow workflow와 kernel이 새 Fix → Prepare → Gate → Review → parked Publish를 atomic expansion한다. Fix의 새 implementation output이 새 Prepare/Review 입력이어야 한다. 이전 verdict를 새 candidate의 pass로 재사용하지 않는다.

## Studio와 Bridge: 새 Run, 기존 회계

`AgentBinding.FixPreviousLane`은 trusted predecessor fence다. Bridge는 assignment input이 있으면 Flow 검증 후 `Store.AdmitFix`를 호출한다. 잘못된 배정은 기존 admission failure park로 반환한다. Studio의 일반 `Admit`으로 assignment input을 우회할 수 없다.

- 일반 `original_implementer_resume`는 검토된 implementation 작성자의 exact Crew snapshot과 기존 workspace·Lane을 유지한다. isolated Fixer가 새 implementation을 작성한 뒤 local finding만 남으면 그 Fixer가 해당 implementation의 작성자로서 이어서 수정한다. 최초 Implementer로 돌아가 stale checkpoint를 사용하지 않는다. 이 규칙은 [Fix continuation ADR](adr/fix-continuation-lineage.md)에 고정한다.
- 같은 Fix Node의 park 재개는 assignment의 implementation lineage와 별개다. Flow가 봉인한 `ContinuationRun`으로 직전 Fix Run을 찾고 assignment digest·scope·Crew·workspace·terminal/effect를 검증한다. 직전 Fix의 Lane과 인증된 checkpoint를 유지한다. Flow settlement 전 중단·replacement가 있으면 별도로 봉인된 `ReplacedRuns`의 Studio terminal/effect와 predecessor chain을 검증하여 `Budget.PreviousRun`만 전진시킨다. 그렇지 않으면 park Run에 고정한다. 실제 loop claim은 account head와 새 `BudgetReference`를 다시 검사한다.
- Maestro conflict의 독립 Fixer 경로는 Crew의 `fixer` role을 요구하고 새 Run별 deterministic Room/Lane을 만든다. 원 Lane의 private context/checkpoint를 복사하지 않는다. 회계에 남은 checkpoint도 최초 provider context에서는 제외한다.
- Task 완료의 자동 fresh 재시작은 배정 mode·Role·accepted assignment와 implementation Artifact를 유지하면서 새 family의 일반 Session 선택을 사용한다. 첫 Fix는 accepted implementation commit에서 새 workspace를 할당하고 이전 checkpoint·현재 지시를 가져오지 않는다. 이후 같은 fresh Fix의 continuation/retry는 선택된 새 Session의 진행을 이어받는다. `FreshRecovery` 존재만으로 매 호출을 초기화하지 않는다.
- Flow는 배정이 인증한 같은 Project/Goal/Task/Workflow의 implementation 실행 계보를 recovery accounting sources에 포함한다. 아직 Studio에 admission되지 않은 Fix도 이 계정을 잇고, 이미 소비한 Fix는 현재 account head까지 이어받는다. Studio는 Fix와 recovery seal의 account identity 일치를 요구하며 기존 retry·usage·effect·limit 보호를 유지한다.
- Fix capture는 digest로 봉인된 accepted implementation provenance와 현재 workspace receipt·lease 및 Git ancestry를 검증한다. 이전 checkout이 없어도 accepted Git artifact가 유효하면 실행할 수 있으며, 원 artifact나 checkout 소유권을 다시 쓰지 않는다.
- Reviewer role은 어느 경로에서도 수정하지 않는다. Crew의 Tool ceiling과 execution profile/approval 검증은 기존 admission·dispatch 경계를 그대로 따른다. Lane 격리는 OS sandbox 보장이 아니다.
- `FixAdmission`은 predecessor manifest digest와 budget account identity를 봉인한다. 새 Fix Node라도 기존 account의 소비·미정산 usage를 유지한다. Terminal/effect 정산은 admission과 loop claim에서 재검증한다. Unknown effect를 버리거나 0으로 환산하지 않는다. 새 budget ceiling은 기존 trusted `BudgetReference` 승인 규칙을 따른다.
- 동일 admission replay/reopen은 동일 manifest이며 변경된 claim/assignment/Crew는 conflict다. 과거 Run·loop result는 수정하지 않는다.

## 검증과 비활성 경계

`internal/flow/fix_*_test.go`와 `internal/studio/fix_*_test.go`는 원 작성자 배정, accepted source/input fence, replay/reopen, terminal 보존, 누적/unknown usage, private checkpoint 격리를 검증한다. `TestDevelopmentSettlementRoundsAndDownstreamFence`는 새 Fix output 이후 Prepare/Gate/Review와 publish 전 downstream fence를 검증한다. `TestFixRoundExhaustionPreservesCheckpointAndFindings`는 명시 round 소진이 새 Run 재개가 아니라 checkpoint·finding·remaining work를 보존한 park임을 검증한다.

`AdmitFix`는 Review와 conflict source union을 모두 같은 일반 Fix admission으로 처리한다. Conflict source는
[Conflict Fix 실행](conflict-fix-execution.md)의 common Investigation provenance를 요구하며 Review finding
disposition을 요구하지 않는다. Gate violation만 있는 입력을 일반 Review assignment로 추측하지 않는다.
Candidate capture·Prepare·Gate·Review executor와 workspace lease는 각 기존 owner가 수행하며 이 API가 Git
commit이나 target ref를 게시하지 않는다.

## 자동 배정과 지적별 검증 근거

Flow.PrepareReviewCorrections는 현재 triage claim의 accepted Review·implementation·round를
인증하고 Verification=required인 원 작성자 배정을 만든다. Bridge는 Studio의 exact producer
Run을 연결하고 assigned 결과를 정산한다. 사람의 분류·확인 대기나 Reviewer의 권한 승인은 없다.

원 작성자는 각 source finding ID의 코드·수용 조건을 검증하고 타당한 수정만 수행한다.
최종 implementation_result의 dispositions에는 finding, status(applied/rejected), evidence를
하나씩 제출한다. 누락·중복·알 수 없는 ID·빈 근거·unresolved는 완료가 아니다. Studio는
원격 응답을 journal에 보존하고 같은 Run의 다음 요청에 교정을 전달한다. 스텝 상한이나
새 직원·세션으로 강제 전환하지 않으며 기존 budget·effect 정책을 유지한다.

성공한 Fix의 immutable ImplementationArtifact.Corrections에는 원 Review, assignment digest,
source Review Run과 지적별 처리 근거를 보존한다. 다음 ReviewerPacket에 그대로 포함하며
worker 주장을 독립 검토의 근거로 사용한다. 이 필드는 Reviewer pass 자체가 아니다.
다음 candidate의 Gate·독립 Reviewer·exact tree·게시 확인은 그대로 필요하다.

Gate 실행의 권한 위임과 Maestro의 범위/권한 조정은 #252의 별도 남은 구현 범위다.
