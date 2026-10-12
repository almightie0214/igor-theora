# gate 테스트의 git 프로세스와 시간을 줄인다 (lean-gate-tests)

이 파일이 이 Goal의 설계 정본이다.

## 0. 관측 (2026-10-11, 5bb7269e, 16코어 Windows)

측정 방법: PATH 앞에 둔 git 대리 실행 파일이 모든 git 프로세스를 기록한다 (`.theora/evidence/gate-tests-20261011/gitshim.go`). 같은 디렉터리에 테스트별 표(`git-by-test.txt`), 한 lifecycle의 호출 원문(`one-lifecycle-git.log`), 요약(`summary.txt`)이 있다. 측정 중 운영 엔진이 engine 패키지 gate를 셋 동시에 돌리고 있었다.

- 전체 테스트 1,432개(파일 412, 66,148줄). `go test ./... -json` 한 번의 테스트별 elapsed 합 8,364 s 중 `core/engine`이 7,411 s(89%)다.
- **`go test ./core/engine -count=1` 한 번이 git 프로세스를 65,712번 띄운다.** 테스트 하나의 중앙값 123번, 상위 10%는 389번 이상. 9,572번(15%)은 exit≠0이다 (branch 존재 확인 `rev-parse --verify` 5,384, 없는 파일의 `show` 3,790).
- **lifecycle 하나(implement→review→gate→merge→land) 단독은 git 111번, 7~10 s.** 그중 57번(51%)이 `syncGoalDesigns`가 **매 tick** 돌리는 같은 질의다: `rev-parse --verify refs/heads/goal/g1` 25번, (`show <head>:docs/design/g1.md` + `ls-tree` + `merge-base` + `log --grep`) 8벌. head도 Goal 카드도 바뀌지 않았는데 다시 묻는다. 운영 엔진도 같은 경로로 Goal마다 tick(5 s)당 git 다섯을 띄운다 (Goal 6개면 상시 초당 6개).
- engine fixture 274/399 테스트가 실 git 저장소 + bare remote + sqlite + 자식 gate 프로세스를 만들고, 151개가 전체 lifecycle을 돈다. 요청 필드 하나를 보려고 lifecycle을 도는 테스트 37개(git 4,381 = 6.7%, 484 s)와 병합 tree gate 재실행 판정(순수 함수 `failedGoPackages`·`untouchedGatePackages`) 테스트 13개(git 5,610 = 8.5%, 320 s)가 있다. 예: `TestFailedGoPackagesRejectsAmbiguousPaths`는 경로 문자열 다섯을 검사하려고 lifecycle 다섯을 돈다 (git 693, 110 s).
- 여러 케이스를 **순차**로 도는 테스트 54개(내부 `t.Parallel` 없음)가 2,849 s(38%)이며 engine 패키지 wall의 꼬리를 만든다. `TestLandTaskAdditionSurvivesResetAtEachWrite` 하나가 9케이스 × lifecycle 2회 = 431 s, git 2,639다.
- engine 밖: `cmd/structurecheck` 10개 테스트가 각각 `go build`(10회, 47 s)하고 그중 `TestReportOmitsFilesByDefault`는 실제 저장소 루트를 스캔해 환경에 따라 실패한다 (오늘 `.claude/worktrees` 잔재로 실패). `cmd/theora` parent 테스트가 자식 프로그램을 `go build` 19회. `cmd/affected` 8개가 각각 임시 모듈에 `go list -deps -test -json ./...`(37 s). `core/gitops` stress 테스트 1개 50 s. `core/gate` 실시간 지연 12 s. `go build`/`go list`는 하나가 컴파일러 프로세스 수십 개를 띄운다.
- 운영 엔진이 engine gate 셋을 동시에 돌리는 동안 git.exe 동시 실행은 최대 135, 중앙값 61이었다 (`sample-processes.ps1`). 프로세스가 많을 때 무관한 테스트가 시간 초과·git exit 128로 실패하는 것이 p2-diff-gate §0의 관측이다.

**결정 (사용자, 2026-10-11).** gate 동시 실행 상한을 두기 전에 gate 자체를 가볍게 한다. 목표는 **프로세스 수**이고 시간은 따라온다. 이 Goal은 **규칙을 바꾸지 않고 되는 것만** 한다: DESIGN §3.3("git을 mock하지 않는다", "engine 테스트는 §4의 모든 경로를 end-to-end로")과 IMPLEMENTER-BRIEF §4(git mock interface는 반려 사유)는 그대로이므로 fake Git을 쓰지 않고, 테스트를 지우지 않으며, 검증 내용(케이스 수)을 유지한 채 형태만 바꾼다. 이 Goal이 착륙한 뒤 같은 방법으로 다시 재고, 그 수치를 보고 fake Git·규칙 개정·테스트 삭제를 담은 다음 안(다른 세션의 `test-git-diet` 초안: 엔진의 `Git` interface 이음새 재구성, 계약 테스트로 묶인 fake, 분류표 기준 정리)을 할지 정한다. 아래 네 Task는 서로 독립이다.

**fake가 왜 이 Goal 밖인가 (조사 결과).** `core/engine`의 `Git` interface는 메서드 43개이고, 엔진은 충돌·상속·head 동기화·merge 경로 19곳에서 `*gitops.Repo`를 직접 쓴다 (`e.repo`가 interface 값이 `*gitops.Repo`가 아니면 `gitops.Open(ProjectPath)`로 되돌아간다). lifecycle(prepare 이후)을 타는 테스트를 fake로 돌리려면 그 19곳을 interface로 라우팅하는 production 재구성과 §3.3 개정이 먼저다. `core/release`(`Git` interface 22개 메서드)와 lifecycle을 타지 않는 engine 테스트는 기술적으로는 fake가 되지만 같은 규칙에 걸리므로 다음 안으로 넘긴다. `core/gitops`(94개)와 `core/agent`의 검색 도구(`git ls-files`) 테스트 6개는 실제 git이 대상이다.

**의미 없는 테스트 (조사 결과).** 단정이 없는 테스트 125개를 보면 전부 공용 검사 함수·subtest·자식 프로세스 진입점(`Test*Process`)을 쓰는 것이라 지울 것이 없다. `err != nil`만 보는 테스트 2개, 본문이 85% 이상 겹치는 쌍 10개가 있다 (4절 8항에서 표 하나로 합친다). 환경에 따라 결과가 달라지는 테스트는 `TestReportOmitsFilesByDefault`(실제 저장소 스캔) 하나다.

## 1. 엔진: Goal 설계 동기화는 head가 바뀐 Goal만 본다 (`design-sync-once`)

`syncGoalDesigns`(`core/engine/goal_branch.go`)는 tick마다 착륙하지 않은 Goal 전부에 대해 `BranchHead` → `FileAt(head, docs/design/<goal>.md)` → (카드에 design이 없으면) `GoalDesignBase`(ls-tree·merge-base·log)를 돈다. 이 동기화의 계약은 `docs/design/p2-goal-branch.md` 2절 2항(설계 commit)과 3절 1항(`goal update`의 design 갱신)이며, 이 Task는 그 계약을 바꾸지 않는다 (읽을 곳: 그 두 항과 이 절).

1. `Engine`에 `designSynced map[string]designSyncKey`(`goal → {head, design string}`)를 두고 `e.mu`로 지킨다 (패키지 전역이 아니다, §3.2). `syncGoalDesign`이 `true, nil`을 돌려준 Goal은 그때의 `head`와 `card.Design`을 기억한다.
2. `syncGoalDesigns`는 Goal마다 `BranchHead` 한 번은 그대로 하고(새 commit은 알아야 한다), `exists`이고 기억한 `{head, design}`과 같으면 `syncGoalDesign`을 부르지 않는다. head가 바뀌었거나 카드의 `design`이 바뀌었거나(`goal update`) 기억이 없으면 지금처럼 돈다.
3. 쓰기 경로(`writeGoalDesign`·`ResetGoalDesign`·`CasBranch`)가 성공하면 그 Goal의 기억을 지운다 (다음 tick이 새 head를 다시 검사해 기억한다). `Reset`은 전부 지운다.

기대: lifecycle당 git 111 → 약 65 (설계 질의 8벌 중 7벌이 사라진다), engine 테스트 전체 약 −20,000번(−30%). 운영 엔진의 쉬는 동안 git은 Goal당 tick마다 5 → 1.

**완료 조건.** `TestGoalDesignSyncSkipsUnchangedHead`(`Deps.Git`을 세는 wrapper로 감싸고 tick을 여러 번 돌려 `FileAt`·`GoalDesignBase` 호출이 Goal당 한 번뿐임을 확인), `TestGoalDesignSyncAfterHeadMove`(Goal 브랜치에 commit을 더하면 다음 tick이 다시 검사하고 필요하면 설계 commit을 쓴다), `TestGoalDesignSyncAfterCardUpdate`(카드 `design`을 바꾸면 같은 head에서 다시 검사한다). 기존 `goal_design*_test.go`·`design_eol_test.go`·`land_design_change_test.go`는 고치지 않고 통과. 변경 허용 경로: `core/engine/goal_branch.go`, `core/engine/types.go`(필드 하나), `core/engine/reset.go`(Reset에서 비우기, 한 줄), 새 `core/engine/goal_design_sync_test.go`. touches: `core/engine/goal_branch.go`, `core/engine/goal_design_sync_test.go`.

## 2. 엔진 테스트: lifecycle이 필요 없는 검증은 단위 테스트로 (`engine-unit-tests`)

전체 lifecycle을 돌린 뒤 요청 필드·패킷 문장·순수 함수 결과만 보는 테스트를 fixture 없이 다시 쓴다. 각 가족에 e2e는 하나만 남긴다.

0. **git 없이, fake도 없이.** 이 절의 단위 테스트는 git에 닿지 않는 함수를 직접 부른다. `Deps.Git`은 비워 둔다(nil interface — mock이 아니라 부재다). 비운 채로 git에 닿으면 nil 역참조로 그 자리에서 실패하므로, 함수가 git을 읽는 것으로 드러나면 그 테스트는 바꾸지 않고 lifecycle e2e로 둔다 (목록에서 빼고 그 이유를 PR에 적는다). sqlite store와 scripted provider는 그대로 쓴다.
1. **요청 필드.** `TestServiceTierReachesRequest`, `TestInputCapDerivedFromContextTokens`, `TestCodexCacheKeyStablePerAttempt`: 요청을 만드는 함수(`core/engine`의 packet·request 조립 함수)를 `Deps`와 `graph.Task` 값으로 직접 불러 필드를 확인한다. 함수가 `Engine` 메서드이면 `New(deps)`만 하고 Tick 없이 부른다. `TestRoleProviderReachesRequest`는 lifecycle e2e로 남긴다.
2. **패킷 문장.** `TestMaestroFailureDetails`, `TestBriefPacketConversationWindow`, `TestEngineStartsBriefRun`, `TestBriefRunReplyAnswers`, `TestBriefRunTellRecordsOperatorMessage`, `TestTellDuringMaestroAdmissionIsInPacket`, `TestRestartBudgetIgnoresDelayedGoalUpdate`, `TestRestartRetainsModelSwitchBudget`, `TestPriorTargetSwitchSkipsInputAcrossRuns`: 패킷을 만드는 함수에 store 상태를 넣고 문장을 확인한다. git이 필요한 입력(commit, diff)은 고정 문자열로 넘긴다. 함수가 `FileAt`(gate 파일·교훈 digest)을 직접 읽는 구조라 git 없이 부를 수 없으면 0항대로 e2e로 둔다.
3. **병합 tree gate 재실행 판정.** `merge_gate.go`의 `untouchedGatePackages`에서 git을 읽는 부분(바뀐 파일 목록, 모듈 줄)을 인자로 받는 순수 함수로 떼어낸다 (production 약 20줄, 동작 변화 없음). `TestFailedGoPackagesRejectsAmbiguousPaths`, `TestMergedGateRerunsUntouchedPackage`, `TestMergedGateUsesMergedModule`, `TestMergedGateMixedTouchedPackageDoesNotRerun`, `TestMergedGateRootPackageOnlyChecksRootFiles`, `TestMergedGateNoRerunForBuildFailure`, `TestMergedGateWithoutModuleDoesNotRerun`, `TestMergedGateNoRerunForTouchedPackage`, `TestMergedGateUsesHeadFile`는 `gate.Report`와 파일 목록을 넣는 표 기반 단위 테스트 하나(`TestMergedGateRerunDecision`)로 합친다. `TestMergedGateRerunOncePerMerge`와 `TestMergedGateRerunFailureEndsMerge`는 배선 확인용 e2e로 남긴다.
4. 바꾼 테스트는 이름을 유지하거나 3항처럼 합친다. 지우는 검증은 없다 (케이스 수는 같거나 늘어야 한다).

기대: git −약 6,000~9,000번(−9~14%, 3항이 확실한 5,600번이고 1·2항은 git 없이 부를 수 있는 만큼), elapsed 합 −약 500~750 s.

**완료 조건.** `TestMergedGateRerunDecision`의 케이스 수 ≥ 합친 테스트 9개의 케이스 수 합. 3항의 파일 `merge_gate_paths_test.go`는 `newFixture`를 부르지 않는다. 1·2항에서 바꾼 테스트는 `newFixture`를 부르지 않고 fixture 디렉터리에 `.git`이 없다 (바꾸지 못한 테스트는 PR에 이유를 적는다). 기존 e2e는 고치지 않고 통과. 변경 허용 경로: `core/engine/merge_gate.go`(순수 함수 분리만), 위에 든 `core/engine/*_test.go`와 `restart_operator_test.go`·`model_chain_test.go`·`provider_fields_test.go`·`merge_gate_test.go`. touches: `core/engine/merge_gate.go`, `core/engine/merge_gate_paths_test.go`, `core/engine/merge_gate_test.go`, `core/engine/service_tier_test.go`, `core/engine/brief_test.go`, `core/engine/brief_packet_test.go`, `core/engine/maestro_packet_test.go`, `core/engine/maestro_tell_boundary_test.go`, `core/engine/context_test.go`, `core/engine/provider_fields_test.go`.

## 3. 엔진 테스트: 순차 케이스를 나누고 fixture의 remote는 쓰는 테스트만 만든다 (`engine-sequential-cases`)

1. 케이스가 서로 독립인 테스트의 `t.Run` 안에 `t.Parallel()`을 넣는다 (fixture는 subtest마다 새로 만든다). 대상은 이 절 부록 표의 테스트다. `for` 루프로 케이스를 도는 테스트(`TestE2ELandFixLimit`·`TestE2ELandReviewFindingsAddFixTask`·`TestLandFixLimitUsesTaskOriginNotName` 등)는 케이스를 `t.Run`으로 바꾼다. 케이스가 앞 케이스의 상태에 의존하면 그대로 두고 그 이유를 주석 한 줄로 적는다. 2절이 맡은 파일은 건드리지 않는다.
2. `TestLandTaskAdditionSurvivesResetAtEachWrite`(9케이스, 431 s): 9개 subtest를 병렬로 돌린다. 각 케이스의 lifecycle 두 번은 그대로다 (잘린 쓰기 뒤의 재착륙까지가 검증 대상이다).
3. (철회, 2026-10-11 implementer 지적) `newFixture`의 bare remote를 쓰는 테스트만 만들게 하려던 항목은 뺀다. Goal 브랜치는 `goalStart`가 `Fetch`→`RemoteHead`로 remote head에서 만들므로(`docs/design/p2-goal-branch.md` 2-2, `04-execution.md` §4.3-1) prepare를 한 번이라도 하는 모든 lifecycle 테스트에 remote가 필요하다. 생략 가능한 것은 prepare를 안 하는 소수뿐이라 얻는 것이 없다. `newFixture`는 그대로 둔다.

기대: engine 패키지 wall −35~40% (16코어에서 병렬 상한은 `-parallel`=16 그대로이므로 동시 프로세스 피크는 늘지 않는다). git 수는 이 Task로 줄지 않는다.

**완료 조건.** 아래 부록 표의 테스트(이 Task 제외 표시가 없는 것) 중, 케이스가 앞 케이스 상태에 의존해 그대로 둔 것(주석으로 이유를 적은 것)을 뺀 나머지 전부가 subtest에 `t.Parallel`을 가진다. `TestLandTaskAdditionSurvivesResetAtEachWrite`의 subtest가 `t.Parallel`. 기존 테스트는 (병렬 표시와 케이스의 `t.Run` 전환 외) 고치지 않고 통과. 변경 허용 경로: `core/engine/fixture_test.go`, `core/engine/release_fixture_test.go`, 그리고 측정 표의 순차 테스트가 든 파일 중 2절·4절 8항의 파일을 뺀 다음 36개: `core/engine/compaction_test.go`, `core/engine/curator_judge_test.go`, `core/engine/design_eol_test.go`, `core/engine/gate_affected_test.go`, `core/engine/goal_design_test.go`, `core/engine/inherit_answer_test.go`, `core/engine/inherit_gap_test.go`, `core/engine/inherit_sync_test.go`, `core/engine/inherit_test.go`, `core/engine/judge_usage_test.go`, `core/engine/land_fix_unchanged_test.go`, `core/engine/land_publish_test.go`, `core/engine/land_push_test.go`, `core/engine/land_tasks_attempt_test.go`, `core/engine/land_tasks_durable_test.go`, `core/engine/land_tasks_paths_test.go`, `core/engine/land_tasks_reset_test.go`, `core/engine/land_tasks_review_test.go`, `core/engine/land_tasks_test.go`, `core/engine/land_tasks_writes_test.go`, `core/engine/lessons_pairs_test.go`, `core/engine/maestro_admission_test.go`, `core/engine/maestro_once_test.go`, `core/engine/maestro_tell_test.go`, `core/engine/maestro_test.go`, `core/engine/provider_test.go`, `core/engine/push_test.go`, `core/engine/rebuild_pending_test.go`, `core/engine/release_test.go`, `core/engine/relevant_test.go`, `core/engine/restart_stages_test.go`, `core/engine/restart_test.go`, `core/engine/scheduling_test.go`, `core/engine/shared_paths_test.go`, `core/engine/touches_rule_test.go`, `core/engine/unchanged_round_test.go`. touches: `core/engine/fixture_test.go`, `core/engine/release_fixture_test.go`, `core/engine/land_tasks_durable_test.go`, `core/engine/land_tasks_attempt_test.go`, `core/engine/land_publish_test.go`, `core/engine/land_tasks_test.go`, `core/engine/land_tasks_paths_test.go`, `core/engine/land_fix_unchanged_test.go`, `core/engine/release_test.go`.

### 3절 부록: 순차 케이스 테스트 (2026-10-11 측정, 20 s 이상, 내부 t.Parallel 없음, 55개)

측정은 `go test ./... -count=1 -json`의 테스트별 elapsed이며 운영 엔진이 동시에 돌던 상태라 절대값은 부풀려졌다. 이 Task의 대상은 "이 Task 제외" 표시가 없는 51개다.

| s | 파일 | 테스트 |
|---|---|---|
| 431 | `land_tasks_durable_test.go` | `TestLandTaskAdditionSurvivesResetAtEachWrite` |
| 126 | `land_tasks_attempt_test.go` | `TestSyncTaskNewAttemptRunsImplementer` |
| 112 | `merge_gate_paths_test.go` | `TestFailedGoPackagesRejectsAmbiguousPaths` | (2절/4절 8항 파일, 이 Task 제외)
| 107 | `land_publish_test.go` | `TestE2EPublishFailureDoesNotBlockTasks` |
| 103 | `land_tasks_test.go` | `TestSyncReviewReadsBothSidesWithTool` |
| 97 | `land_tasks_attempt_test.go` | `TestSyncTaskFixRoundRunsImplementer` |
| 86 | `land_push_test.go` | `TestLandRestartAfterAcceptedPushAndMergedPR` |
| 82 | `release_test.go` | `TestLandFailureRecordsNeeds` |
| 70 | `land_publish_test.go` | `TestE2ELandedPRStateWarning` |
| 69 | `land_tasks_paths_test.go` | `TestE2ELandFixLimit` |
| 68 | `land_fix_unchanged_test.go` | `TestE2ELandFixUnchangedAffectedFailureBlocked` |
| 68 | `land_fix_unchanged_test.go` | `TestE2ELandReviewFixUnchangedNeedsRejected` |
| 64 | `land_tasks_writes_test.go` | `TestLandFinishWriteFailuresKeepTaskSource` |
| 62 | `design_eol_test.go` | `TestE2ECRLFDesignRegistrationAndUpdateLand` |
| 59 | `curator_judge_test.go` | `TestCuratorJudgeOutsideTick` |
| 55 | `land_tasks_test.go` | `TestE2ELandReviewFindingsAddFixTask` |
| 50 | `land_tasks_test.go` | `TestE2ELandConflictAddsSyncTask` |
| 50 | `inherit_test.go` | `TestInheritContinuesConversation` |
| 44 | `release_test.go` | `TestE2ELandOneAtATime` |
| 44 | `restart_paths_test.go` | `TestRestartEmptyFixRunUsesRoundMessage` | (2절/4절 8항 파일, 이 Task 제외)
| 42 | `land_tasks_reset_test.go` | `TestLandFixLimitUsesTaskOriginNotName` |
| 41 | `touches_rule_test.go` | `TestLandEmptyReviewAndSyncTouches` |
| 41 | `relevant_test.go` | `TestRelevantFilesOnlyForNewConversation` |
| 40 | `lessons_pairs_test.go` | `TestE2EFixedFindingBecomesLessonOnMerge` |
| 38 | `touches_rule_test.go` | `TestE2ELandEmptyTouchesEscalates` |
| 37 | `inherit_sync_test.go` | `TestInheritKeepsWorktreeOnConflict` |
| 36 | `maestro_test.go` | `TestE2EMaestroRetryCap` |
| 36 | `unchanged_round_test.go` | `TestUnchangedRoundsRespectLimit` |
| 35 | `inherit_answer_test.go` | `TestAnswerSurvivesInterruptBeforeRequest` |
| 35 | `land_publish_test.go` | `TestPublicationRejectsPushOrderViolations` |
| 34 | `scheduling_test.go` | `TestE2EMaxParallelIsRespected` |
| 34 | `restart_empty_test.go` | `TestRestartEmptyFixChainRedoesTrigger` | (2절/4절 8항 파일, 이 Task 제외)
| 34 | `inherit_answer_test.go` | `TestAnswerContinuesAttempt` |
| 33 | `inherit_gap_test.go` | `TestInheritAmbiguousMovedTreePreparesFresh` |
| 31 | `inherit_gap_test.go` | `TestInheritDoneBeforePrepareResult` |
| 30 | `provider_test.go` | `TestE2EProviderUnavailableBacksOffWithoutConsumingAttempt` |
| 30 | `maestro_test.go` | `TestE2EMaestroSplitsAndCloses` |
| 30 | `restart_stages_test.go` | `TestRestartCaptureUsesWorktreeHead` |
| 29 | `goal_design_test.go` | `TestGoalWithoutDesignKeepsRepoFile` |
| 29 | `shared_paths_test.go` | `TestSettingsReloadSharedPaths` |
| 28 | `push_test.go` | `TestPushAfterMergeWhenUpstreamSet` |
| 27 | `compaction_test.go` | `TestCompactionFailureFailsRun` |
| 27 | `land_tasks_review_test.go` | `TestSyncReviewLargeConflictDiffStartsReview` |
| 26 | `restart_test.go` | `TestRestartCarriesBudget` |
| 25 | `gate_affected_test.go` | `TestEngineAffectedEmptyAndFailureRecorded` |
| 24 | `rebuild_pending_test.go` | `TestRebuildPendingFinishesChain` |
| 23 | `provider_test.go` | `TestE2EAuthNewIncompleteFailurePausesAgain` |
| 21 | `maestro_tell_test.go` | `TestTellFailureLimit` |
| 21 | `maestro_once_test.go` | `TestMaestroOnceRecordsEngineFailure` |
| 21 | `judge_usage_test.go` | `TestJudgeStopsAfterUnauthorized` |
| 21 | `maestro_admission_test.go` | `TestMaestroOneAtATimeOutsideAttemptSlots` |
| 20 | `relevant_test.go` | `TestRelevantFilesSkipsOnJudgeError` |
| 20 | `maestro_test.go` | `TestE2EMaestroAnswersQuestion` |
| 20 | `scheduling_test.go` | `TestE2EParallelTasksSerializedMerge` |
| 20 | `rounds_test.go` | `TestE2EGateFailureTriggersFixRound` | (2절/4절 8항 파일, 이 Task 제외)

## 4. 다른 패키지: 빌드는 한 번, 실제 git은 필요한 곳만 (`git-free-elsewhere`)

1. `cmd/structurecheck`: `TestMain`이 바이너리를 한 번 빌드해 테스트 파일의 변수에 두고 모든 테스트가 쓴다 (`go build` 10 → 1). `TestReportOmitsFilesByDefault`는 저장소 루트 대신 `t.TempDir()`에 쓴 fixture(파일 셋, 함수 둘, soft finding 하나)를 스캔한다. 실제 저장소의 구조 검사는 gate의 `go run ./cmd/structurecheck -root .` 명령이 이미 한다.
2. `cmd/theora` parent 테스트: `buildChild`가 같은 소스 문자열에 대해 패키지 실행당 한 번만 빌드한다 (소스 → 경로 map, `sync.Mutex`, 테스트 파일 변수). 19회 → 소스 종류 수.
3. `cmd/affected`: `loadPackages`가 `go list` 실행 함수를 인자로 받게 하고(production 약 10줄), 테스트는 고정된 JSON 출력을 주는 함수를 쓴다. 실제 `go list`를 도는 테스트는 `TestAffectedProcess`(`core/gate`) 하나로 충분하다.
4. `core/gate`: `TestTimeoutAppliesToWholeList`의 지연을 `50ms/10s/3s`·`2s/6s/7s`에서 `50ms/3s/1s`·`500ms/2s/2.5s`로 줄인다 (검증하는 것은 "제한이 목록 전체에 걸린다"이며 절대 길이가 아니다). `TestTimeoutKillsProcessTree`의 2 s는 그대로.
5. `core/gitops` `TestGitConcurrentReadersAndWriters`: worker 8×40회 → 4×10회. race detector 없이 320회를 돌아도 더 잡는 것이 없다.
6. `core/release`: `Runner.Git`은 interface(22개 메서드)라 fake가 기술적으로 가능하지만 §3.3 때문에 이 Goal에서는 손대지 않는다. `design_test.go`의 6 케이스가 저장소를 각각 만드는 것은 하나의 저장소에 branch를 케이스별로 두는 식으로 줄일 수 있으면 줄이고, 아니면 그대로 둔다.
7. `cmd/theora`: git을 여는 명령(`run`·`status`·`usage`·`log`·`tell`·`release`·`ui`, 그리고 `runDeps`·`parent`를 직접 조립하는 테스트)을 부르지 않는 테스트는 `gitProject`/`gitTest` 대신 `t.TempDir()`+`theora init`만 쓴다. 후보는 `tasks_touches_test.go`의 `TestGoalAddSuggestsTouchesFromSpec`·`TestConsoleGoalAddSuggestsTouches`, `console_landing_test.go`의 `TestSnapshotGoalLanding`이며, 바꾸기 전에 그 테스트가 부르는 코드가 `gitops.Open`에 닿지 않음을 확인한다 (닿으면 그대로 둔다). `TestGoalAddTouchesUsesProjectHead`·`TestGoalAddTouchesHeadUnavailable`은 HEAD가 대상이라 그대로다.
8. **겹치는 쌍 10개를 표 하나로.** 본문이 85% 이상 같은 쌍: `core/gitops` `TestStashGitArgumentIsNarrowlyAllowed`/`TestForbiddenGitArgumentVariants`, `cmd/theora` `TestBabysitterOnlyCodexCatalog`/`TestBrieferOnlyCodexCatalog`, `core/store` `TestRunsRebuildAddsBriefStage`/`…WatchStage`/`…ReleaseStage`/`TestStageCheckAddsLandAndCurate`, `core/engine` `TestE2EEmptyCandidateFailsAttempt`/`TestE2ENoProgress`와 `TestRestartEmptyFixChainRedoesTrigger`/`TestRestartEmptyFixRunUsesRoundMessage`, `internal/structurecheck` `TestDuplicateManualMetricTargetIsBlocking`/`TestManualEntryWithMixedValidAndStaleMetricsAppliesNothing`와 `TestDiscoverReturnsSortedGoSources`/`TestDiscoverIncludesAllSourceNamesWithoutBroadIgnores`. 각 쌍을 케이스 표를 가진 테스트 하나로 합친다 (케이스 수 유지, 이름은 둘 중 넓은 쪽). 파일: `cmd/theora/babysitter_role_test.go`·`briefer_role_test.go`, `core/store/brief_rebuild_test.go`·`land_test.go`, `core/engine/rounds_test.go`·`restart_empty_test.go`·`restart_paths_test.go`(2·3절 파일과 겹치지 않는다), `internal/structurecheck/exceptions_test.go`·`source_test.go`, `core/gitops/safety_test.go`.

기대: gate 한 번당 `go build`/`go list` 프로세스 −36(컴파일러 자식 포함 수백), 패키지 wall `cmd/structurecheck` 47 → 약 8 s, `cmd/affected` 37 → 약 5 s, `core/gate` 16 → 약 7 s.

**완료 조건.** `cmd/structurecheck`에 `exec.Command("go", "build"` 호출이 한 곳. `TestReportOmitsFilesByDefault`가 `repositoryRoot`를 부르지 않는다. `cmd/affected` 테스트 중 실제 `go list`를 띄우는 것이 없다 (`TestAffectedLoaderParsesGoList` 하나가 고정 출력으로 파싱을 검사). 기존 테스트는 (합치기 외) 고치지 않고 통과. 변경 허용 경로: `cmd/structurecheck/*_test.go`, `cmd/theora/parent_test.go`(`buildChild`만)·`tasks_touches_test.go`·`console_landing_test.go`·`babysitter_role_test.go`·`briefer_role_test.go`(8항 쌍), `cmd/affected/packages.go`·`cmd/affected/main.go`(loader 인자를 `run`까지 넘기는 시그니처 변경)·`cmd/affected/*_test.go`, `core/gate/command_test.go`, `core/gitops/git_stress_test.go`·`safety_test.go`(8항 쌍), `core/release/design_test.go`(6항), `core/store/brief_rebuild_test.go`·`watch_test.go`·`release_rebuild_test.go`·`land_test.go`(8항 쌍: 합친 뒤 원래 파일의 함수와 남는 import만 지운다), `cmd/theora/console_profile_test.go`(기존 `TestMain`에 `buildChild` 캐시 디렉터리 정리 호출만), `core/engine/rounds_test.go`·`restart_empty_test.go`·`restart_paths_test.go`(8항 쌍), `internal/structurecheck/exceptions_test.go`·`source_test.go`(8항 쌍). touches: `cmd/structurecheck/main_test.go`, `cmd/structurecheck/report_test.go`, `cmd/theora/parent_test.go`, `cmd/theora/tasks_touches_test.go`, `cmd/theora/console_landing_test.go`, `cmd/theora/babysitter_role_test.go`, `cmd/affected/packages.go`, `cmd/affected/main_test.go`, `core/gate/command_test.go`, `core/gitops/git_stress_test.go`, `core/gitops/safety_test.go`, `core/release/design_test.go`, `core/store/brief_rebuild_test.go`, `core/engine/rounds_test.go`, `internal/structurecheck/exceptions_test.go`.

## 5. 기대와 측정

| | 지금 | Goal 뒤 기대 |
|---|---|---|
| engine 테스트 한 번의 git 프로세스 | 65,712 | 약 38,000 (−40%) |
| lifecycle 하나의 git | 111 | 약 65 |
| engine 패키지 wall | 1.0 (오염된 측정 970 s, 평시 전체 gate 138 s) | 약 0.5 |
| gate 한 번의 `go build`/`go list` | 38 | 2 |
| 실 git 저장소를 만드는 테스트 (engine / release / cmd·theora) | 274 / 14 / 약 26 | 약 255 / 14 / 약 23 |
| 운영 엔진 쉬는 동안 git/tick | Goal당 5 | Goal당 1 |

측정은 Goal 착륙 뒤 운영 세션이 같은 방법(`gitshim.go`를 PATH 앞에, `go test ./core/engine -count=1 -json`, 엔진이 쉬는 동안)으로 한 번 재서 이 절에 적는다. 그 수치를 보고 (a) fake Git·규칙 개정·테스트 삭제를 담은 다음 안(`test-git-diet`)을 할지, (b) gate 동시 실행 상한(별도 설계)을 둘지 정한다.

## 6. 하지 않는 것

- 테스트 삭제. 모든 변경은 형태 전환이며 케이스 수는 유지한다 (조사에서 지울 만한 테스트는 나오지 않았다, 0절).
- **fake Git 전부.** DESIGN §3.3과 IMPLEMENTER-BRIEF §4가 금지한다. lifecycle 테스트의 fake는 엔진이 `*gitops.Repo`를 직접 쓰는 19곳(`capture_sync.go`, `conflict*.go`, `head_sync.go`, `inherit*.go`, `land_tasks.go`, `merge*.go`, `release.go`, `restart*.go`)의 interface 라우팅까지 필요하다. 규칙 개정·이음새 재구성·계약 테스트·분류표 기준 정리를 담은 다음 안(`test-git-diet` 초안)은 이 Goal의 측정 뒤에 결정한다.
  (fake-git-tests가 한다)
- `merge.go` `advance`의 project-branch 경로(항상 `goal/<g>`만 넘어와 닿지 않는다)와 `stashAnswer` 삭제. production 정리라 다음 안에 둔다.
- gate 동시 실행 상한·`-p`·`-parallel` 조정 (사용자 결정: 먼저 gate를 정리한 뒤 판단).
- `rev-parse`·`worktree list`·`FileAt`의 일반 캐시 (§17.41 후속 과제; 이 Goal은 tick마다 반복되는 설계 동기화 질의만 없앤다).
- 유사 이름 테스트의 표 기반 통합 (File Provider 23개 등은 1 s 미만이라 시간·프로세스 효과가 없다).

## 7. Task 요약

| id | 종류 | production 줄 | 독립 |
|---|---|---|---|
| `design-sync-once` | 엔진 | 약 25 | 예 |
| `engine-unit-tests` | 테스트 (+순수 함수 분리 20줄) | 약 20 | 예 |
| `engine-sequential-cases` | 테스트 | 0 | 예 |
| `git-free-elsewhere` | 테스트 (+loader 인자 10줄) | 약 10 | 예 |
