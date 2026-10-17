# 없어진 흐름과 중복을 확인하던 테스트를 지운다 (test-prune)

구조 변경(Goal 브랜치·착륙 worker → task-to-main, release 흐름 제거, babysitter 제거, Goal PR 게시 제거, 교훈 로컬 digest)으로 대상이 사라진 테스트와, 같은 동작을 같은 방식으로 두 번 확인하는 테스트를 지운다. 테스트만 살려 두던 production 코드(엔진 Git의 안 쓰는 메서드 등)도 함께 지운다. 그러면 gate가 실제 git·프로세스 테스트를 덜 돌리고, 지워진 구조를 가정한 fixture가 다음 변경을 막지 않는다.

이 파일이 이 Goal의 설계 정본이다. 콘솔 소스 문자열 단언은 짝 Goal `console-behavior-tests`가 다룬다.

## 0. 결과

**관측 (설계 세션, 2026-10-17, main 0986a5d1).**
- 최근 gate(2026-10-15 이후 206회)의 패키지별 `go test` 시간 중앙값: `cmd/theora` 220 s(직렬 구간이 길다), `core/engine` 85 s, `core/gitops` 80 s, `core/store` 36 s. `cmd/theora`는 거의 모든 gate의 affected에 든다(`runs`·`events`의 gate 결과를 읽기 전용으로 집계).
- 엔진 `Git` interface의 `Push`·`MergeBase`·`RevList`·`UpdateBranch`·`FastForwardCheckout`·`StashCheckout`(`core/engine/types.go`)와 `gitops.(*Repo).PrimaryCheckout`는 production에서 부르는 곳이 없다. 마지막 호출자는 55ab9894(main-merge)·c6049493(land-removal)·b5ef91c5(release → 착륙)에서 지워졌다. 남은 것은 구현·fake·contract 사례·gitops 실제 git 테스트 6개(10-13 측정 합 약 13 s)다.
- `TestE2ENoLandRunOrSyncTask`(core/engine/no_land_test.go, 실제 git, 5.2 s)는 "land run·sync Task가 생기지 않는다"를 단언하지만 그것을 만드는 코드가 c6049493에서 지워졌다. `TestNoWatchRunDuringImplement`(watch_test.go, 실제 git + fixture 안 `go test` 2회)는 babysitter watch run이 없음을 보지만 watch run을 만드는 코드가 없다.
- 테스트에서만 불리는 store·config 코드: `GoalIDsWithPrefix`(release fix Goal 번호), `FinishDesignDecision`(558fbdc1 뒤 호출 없음), `SetGoalPR`과 `graph.Goal.PR`·`LandedCommit`(7cdc3087·c6049493), `CountMaestroRuns`(호출된 적 없음), `parseLessons`(23ad6692 뒤 `parseDigest`만 씀), `config.Project.ReleaseBranch`·`engine.Deps.ReleaseBranch`(채우는 곳 없음). `maestro_packet.go`의 `land` run 분기도 만들어지지 않는 run을 읽는다.
- 같은 테스트가 두 번 돈다: `t.Run("…", TestX)`로 최상위 테스트를 다시 부르는 곳이 18곳이다(`git grep -nE 't\.Run\([^,]+, *Test[A-Za-z0-9_]+\)'`). 가장 큰 것은 `TestExecutionActivation`(cmd/theora/execution_contract_test.go:611)이 직렬 프로세스 테스트 10개를 다시 돌리는 것, `inherit_test.go:123`이 실제 git e2e `TestInheritKeepsWorktreeOnConflict`(24.2 s)를 다시 돌리는 것이다. 같은 helper를 같은 인자로 두 번 부르는 곳(`TestRebuildBuildsWithoutVCSStamp` 8.2 s, 같은 node fixture 두 번), 한 테스트의 단언이 다른 테스트에 다 들어 있는 곳도 있다(§2 각 Task).
- 근거 표 원문: 조사 메모 B(낡은 테스트)·C(중복 테스트). 이 설계의 Task 항목이 그 표에서 확실로 판정한 것만 옮겼다.

**사용자 결정 (2026-10-17, 운영 세션 전달).** 구조 변경으로 불필요해진 테스트와 중복 테스트를 정리한다. 원칙은 "throttle이 아니라 테스트를 고친다", 가장 단순한 방식 먼저다.

**결과.**
1. 엔진 `Git` interface와 `gitops.Repo`에 위 7개 메서드·`ErrDirtyCheckout`·`ErrMainCheckoutDirty`와 그 전용 내부 함수가 없고, 그 fake·contract 사례·gitops 테스트도 없다. `core/gitops`의 push 규칙은 "stash 금지"가 된다.
2. 지워진 흐름만 단언하던 core/engine 테스트(`TestE2ENoLandRunOrSyncTask`, `TestNoWatchRunDuringImplement`, `TestLessonsCRLFSizeBoundary`)와 부르는 곳이 없는 테스트 helper가 없다. `TestLessonsReadFromBaseCommit`은 커밋된 `theora.lessons.md` 없이 로컬 digest만 바꾸는 fake Git 테스트가 된다.
3. 테스트에서만 불리던 store·graph·config 코드와 그 테스트가 없다. DB 열(`goals.pr`, `goals.landed_commit`)은 옛 행 때문에 남긴다.
4. 두 Goal이 끝나면 `t.Run("…", TestX)` 다시 부르기는 범위 밖으로 둔 `TestUITestsIgnoreRealPort`(실제 포트 점유 조건 검사)의 두 줄만 남고, §2 각 Task가 정한 중복 테스트가 하나씩만 남는다.
5. 지운 테스트가 지키던 요구 중 지금 DESIGN에 남은 것은 남는 테스트가 지킨다(각 항목의 "남는 보호"). 보호가 없던 하나(digest의 CRLF 파싱)는 기존 테스트에 사례를 더한다.

**범위 밖.**
- 실행 계약 0 경로의 테스트(약 1,100줄). DESIGN(04-execution, 05-storage, 10-cli, 17-11)이 계약 0을 아직 살아 있는 경로로 정의한다. 계약 0 제거는 별도 설계다.
- 옛 행 호환 부재 검사(`TestConfigRejectsLandGate`, `TestConfigRejectsReleaseBranch`, issue_close_test의 landing 부재 셋, babysitter 키 무시, watch 옛 행 표시): 운영 DB에 옛 행이 있어 유지한다.
- 불확실로 남긴 중복(`TestUITestsIgnoreRealPort`, `TestE2ECleanupAfterDone`, `TestRunWithNumberedAccountOnly`, gitops detached 이름, structurecheck 바이너리, rebuild pending)과 `LastSucceededMaestroRun`·`MaestroLimitSeq`(테스트 조회 helper로 쓰임).
- `t.Run(TestX)` 재발을 막는 기계 검사(필요해지면 추가).
- 콘솔 소스 문자열 단언과 `cmd/theora/console_*` 테스트 파일(짝 Goal `console-behavior-tests`).
- `goal_branch.go` 파일 이름·`goalRef` 인자 같은 이름 정리.

**확인 방법.** 각 Task 완료 조건, Task gate exit 0. 착륙 뒤 운영 세션이 다음 gate 10회의 패키지별 시간(`core/engine`, `core/gitops`, `cmd/theora`)을 이 관측의 중앙값과 비교해 남긴다.

## 1. 부족한 것

1. 지워진 흐름의 production 코드가 테스트 때문에 남아 있다. interface·fake·contract가 같이 커서 Git 계약을 바꿀 때마다 죽은 메서드까지 맞춰야 한다.
2. 대상이 없어진 e2e가 실제 git·`go test` 프로세스를 돌린다. 단언은 아무것도 지키지 않는다.
3. 최상위 테스트를 subtest로 다시 불러 같은 함수가 두 번 돈다. 직렬 테스트면 벽시계 시간이 그대로 늘어난다.
4. 같은 분기를 같은 단언으로 보는 테스트가 둘씩 있어, 그 분기를 바꾸면 두 곳을 고쳐야 한다.

## 2. Task

공통: 전체 검사는 gate가 한다. implementer는 고친 패키지의 관련 테스트만 `-run`으로 돌린다. 테스트를 지울 때 그 테스트가 지키던 요구가 DESIGN에 남아 있으면 "남는 보호"에 적은 테스트가 실제로 그 단언을 갖는지 읽어서 확인하고, 다르면 지우지 않고 summary에 적는다. 새 테스트 이름은 `core/policy/source_test.go` 금지어를 쓰지 않는다.

### git-unused — 엔진 Git의 안 쓰는 메서드와 그 테스트를 지운다

읽을 것: 본 설계 §0·§1, DESIGN §9(`docs/core/design/09-git.md`), `core/engine/types.go`의 `Git` interface, `core/gitops/push.go`·`release.go`·`integration.go`·`checkout.go`, `core/gitops/safety_test.go`, `core/engine/fixture_test.go`의 `pushGit`, `fake_git_contract_test.go`의 `count`·`contractGraph`, `fixture_git_test.go`의 `commitCount`.

구현:
- `core/engine/types.go` `Git` interface에서 `Push`·`MergeBase`·`RevList`·`UpdateBranch`·`FastForwardCheckout`·`StashCheckout`·`PrimaryCheckout`을 지운다.
- `core/gitops`: 같은 메서드와 `PrimaryCheckout`, 그것만 쓰는 `requireForward`·`checkoutFiles`·`ErrDirtyCheckout`·`ErrMainCheckoutDirty`를 지운다. 다른 production이 쓰는 함수는 남긴다(지우기 전 `grep`).
- 테스트: `gitops_test.go`의 `PrimaryCheckout` 호출(:232 근처, 다른 검사가 함께 있으면 그 줄만), `TestUpdateBranchCAS`(gitops_test.go), `TestFastForwardCheckoutProtectsUserChanges`(safety_test.go), `TestPushRejectsNonFastForward`(push_test.go)를 지운다. `TestUpstreamAndPush`·`TestPushAndUpstreamRejectInvalidInput`·`TestGitFetchMergeBaseRevList`·`TestGitReleaseCommandsRejectInput`·`TestGitReleaseCommandFailures`에서는 지운 메서드 줄만 지우고 남는 메서드(`Upstream`·`Fetch`·`PushCommit`·`IsAncestor` 등) 검사는 둔다(남는 것이 없으면 함수째 지운다).
- `TestHooksAreDisabled`(safety_test.go:16)는 post-merge hook을 `FastForwardCheckout`으로 일으킨다. 살아 있는 `AdvanceBranch`(checkout된 branch에서 `merge --ff-only`)로 바꿔 같은 hook 부재를 본다.
- safety 규칙: stash를 쓰는 production이 없어지므로 `stashArgument`와 `TestForbiddenGitArgumentVariants`의 stash 허용 사례를 지우고 `"stash", "push", …`가 금지로 판정되는 사례 하나를 둔다.
- core/engine 테스트: `fake_git_test.go`의 fake 구현 7개(`PrimaryCheckout` 포함), `push_test.go`(파일 전체, `attachPushGit`은 부르는 곳 없음), `fake_git_contract_test.go`의 `contractPush` branch Push 부분과 `contractGraph`의 `MergeBase`·`RevList` 호출과 그 기대값, `fake_git_contract_more_test.go:223`의 `FastForwardCheckout` 사례를 지운다.
- `fixture_test.go`의 `pushGit`은 `repo_test.go:149`(잠금 공유)·`run_state_test.go:69`(Upstream 오류 주입)가 쓰므로 남긴다. embedding·`Upstream`·`upstreamErr`·`PushCommit` 계측·`GitRepo`는 두고, `Push` 메서드와 그것만 쓰는 필드(`calls`·`remote`·`branch`·`head`·`locked`·`pushErr`)만 지운다. `engine` 필드는 쓰는 곳이 없어지면 지운다(`run_state_test.go:80`의 대입 포함).
- `RevList`를 조회 도구로만 쓰는 `fake_git_contract_test.go`의 `count()`와 `fixture_git_test.go`의 `commitCount`는 "base의 조상이 아닌 head의 조상 commit 수"라는 지금 뜻을 유지해야 한다(contract `b`는 두 부모를 포함한 3개를 기대하고, fake에는 실제 `.git`이 없다). `fixture_git_test.go`에 `CommitParents`로 head에서 거슬러 올라가며 `IsAncestor(id, base)`가 거짓인 commit을 세는 helper 하나를 두고 두 곳이 쓴다.
- DESIGN §9: `FastForwardCheckout(ctx, path, commit, expectedOld)` 문단(09-git.md:16)을 지운다.

완료 조건:
- `git grep -nE '\b(MergeBase|RevList|UpdateBranch|FastForwardCheckout|StashCheckout|PrimaryCheckout|ErrDirtyCheckout|ErrMainCheckoutDirty)\b' -- core cmd`가 0줄이고, `\bPush\(`는 `PushCommit` 밖에 없다.
- `TestHooksAreDisabled`가 `AdvanceBranch`로 통과한다. 확인: `core/gitops` git 호출의 `core.hooksPath` 설정을 잠시 빼면 이 테스트가 실패하는 것을 한 번 보고 되돌린다(summary에 원문).
- contract `b`의 commit 수 3과 `fixture_git_test.go`·`unchanged_round_test.go`의 `commitCount` 기대값이 그대로 통과한다(fake·real 모두).
- `TestForbiddenGitArgumentVariants`가 stash push 금지 사례로 통과하고, `PushCommit` 비강제 push 규칙 테스트(`TestGitPushCommitToBranch`)와 `contractPush`의 PushCommit 부분은 그대로 통과한다.
- implementer는 `go test ./core/gitops -count=1`, `go test ./core/engine -run 'Contract|FakeGit|Fixture|Push|Advance|Repo|RunState|Unchanged' -count=1`만 돌린다.

남는 보호: 비강제 push는 `TestGitPushCommitToBranch`·`contractPush`(PushCommit), 로컬 모드 ff는 `TestLocalModeDirtyCheckoutDelaysAdvance`·contract `advance`, hook 차단은 다시 쓴 `TestHooksAreDisabled`.

변경 허용 경로: `core/engine/types.go`, `core/engine/fake_git_test.go`, `core/engine/fixture_test.go`, `core/engine/fixture_git_test.go`, `core/engine/fake_git_contract_test.go`, `core/engine/fake_git_contract_more_test.go`, `core/engine/push_test.go`, `core/engine/run_state_test.go`, `core/gitops/`, `docs/core/design/09-git.md`.
touches: `core/engine/types.go`, `core/engine/fake_git_test.go`, `core/engine/fixture_test.go`, `core/engine/push_test.go`, `core/gitops/push.go`, `core/gitops/release.go`, `core/gitops/integration.go`, `core/gitops/checkout.go`, `core/gitops/safety_test.go`. deps: `tick-free-engine/goal-review`.

brief — 왜: main-merge·land-removal 뒤로 엔진 Git의 메서드 7개를 아무도 부르지 않는데 구현·fake·contract·실제 git 테스트 6개가 남아 있다. 무엇을: 그 메서드와 전용 코드·테스트를 지우고 hook 테스트만 살아 있는 `AdvanceBranch`로 옮긴다. 어떻게: interface와 gitops 구현을 지우고, 조회용 RevList 개수는 `CommitParents`·`IsAncestor`로 base의 조상이 아닌 commit을 세는 helper로 바꾸며, stash 허용 규칙을 금지로 바꾼다.

### engine-obsolete — 지워진 흐름을 보던 core/engine 테스트를 지운다

읽을 것: 본 설계 §0·§1, `core/engine/no_land_test.go`, `watch_test.go`, `lessons_test.go`, `lessons_size_test.go`, `lessons.go`(`lessonsFile`·`parseLessons`·`parseDigest`·`localDigest`), `maestro_packet.go:39-54`, `real_git_cases_test.go`, `real_git_count_test.go`, `inherit_test.go:123`, `rebuild_test.go:327`, `provider_test.go:401`, `inherit_answer_test.go:64`.

구현:
- 지운다: `no_land_test.go`(`TestE2ENoLandRunOrSyncTask`), `watch_test.go`의 `TestNoWatchRunDuringImplement`(같은 파일의 다른 테스트는 둔다), `lessons_size_test.go`(`TestLessonsCRLFSizeBoundary`)와 production `parseLessons`·`lessonsFile`.
- `lessons_test.go`의 `TestDigestHasNoSizeLimit`에 CRLF 줄끝 digest 사례 하나를 더한다(`parseDigest`가 `\r\n` 파일을 같은 항목으로 읽는다).
- `TestLessonsReadFromBaseCommit`을 `TestLessonsKeepPrepareDigest`로 다시 쓴다: 커밋된 `theora.lessons.md`·`commitLessons` 없이 `.theora/lessons/digest.md`만 바꾸는 fake Git fixture로, prepare 때 뽑은 교훈이 병합 tree round와 재시작 뒤에도 같은지 지금과 같은 단언으로 본다.
- `maestro_packet.go:39-54`의 `run.Stage == "land"` 분기(`fix_limit`·`empty_touches`)를 지운다.
- 부르는 곳 없는 helper를 지운다: `cross_goal_test.go`의 `markOtherGoalLanded`·`otherGoalTask`·`assertOtherGoalMerge`·`assertOtherGoalPacket`(같은 파일의 `newOtherGoalFixture`·`assertOtherGoalDefinitions`는 `main_merge_test.go`가 쓰므로 둔다. 파일은 지우지 않는다), `goal_branch_test.go`의 `gitOK`·`goalAttemptRuns`·`remoteMainAhead`·`danglingCommit`, `inherit_test.go`의 `outputOnlyNoted`. 지우기 전 패키지 안 호출 0을 grep으로 확인한다.
- 중복: `inherit_test.go:123`의 `t.Run("conflict", TestInheritKeepsWorktreeOnConflict)` 한 줄(최상위가 따로 돈다), `rebuild_test.go:327` `TestRebuildBuildsWithoutVCSStamp`(=`TestRebuildTriggersOnCoreChange/core/change.go`와 같은 호출), `provider_test.go:401` `TestE2EAskUserBlocksAndAnswerContinues`(지우기 전에 `BlockedReason == "needs_input: Which behavior?"` 단언 한 줄을 `TestAnswerContinuesAttempt/round1`의 blocked 확인 뒤로 옮긴다).
- `real_git_cases_test.go`에서 지운·옮긴 테스트 이름을 빼고, `TestRealGitFixtureCount`의 상한 88과 주석을 이 Task 뒤 실측 개수(테스트 로그의 `N tests reach real Git`)로 낮춘다.

완료 조건:
- 위 이름이 core/engine에 없다. `TestRealGitFixtureCount`·`TestRealGitFixtureGraph`가 새 상한으로 통과한다.
- `TestDigestHasNoSizeLimit`의 CRLF 사례: `parseDigest`(lessons.go)의 첫 줄 `strings.TrimSuffix(first, "\r")`를 잠시 빼면 이 사례가 실패하는 것을 한 번 보고 되돌린다.
- `TestLessonsKeepPrepareDigest`가 fake Git으로 통과하고 `realGitTests` 목록에 없다.
- `TestAnswerContinuesAttempt/round1`이 옮긴 `BlockedReason` 단언으로 통과한다.
- implementer는 `go test ./core/engine -run 'Lessons|Digest|RealGit|Inherit|Rebuild|Answer|Maestro|Watch' -count=1`만 돌린다.

남는 보호: 충돌 round·병합 tree gate는 `TestE2EMergeConflictOpensRound`·`TestCaptureSyncConflictOpensRound`, 두 Goal의 main 병합은 `TestE2ETaskMergesIntoMain`, 경로 밖 쓰기 알림은 core/agent `TestRuleAllowedOutsidePath`·`TestRuleNoticesOnlyForImplementer`와 `TestSpecCarriesAllowed`, 옛 watch 행은 `TestResetClosesOpenWatchRun`.

변경 허용 경로: `core/engine/no_land_test.go`, `core/engine/watch_test.go`, `core/engine/lessons.go`, `core/engine/lessons_test.go`, `core/engine/lessons_size_test.go`, `core/engine/maestro_packet.go`, `core/engine/cross_goal_test.go`, `core/engine/goal_branch_test.go`, `core/engine/inherit_test.go`, `core/engine/inherit_answer_test.go`, `core/engine/rebuild_test.go`, `core/engine/provider_test.go`, `core/engine/real_git_cases_test.go`, `core/engine/real_git_count_test.go`.
touches: `core/engine/no_land_test.go`, `core/engine/watch_test.go`, `core/engine/lessons.go`, `core/engine/lessons_test.go`, `core/engine/maestro_packet.go`, `core/engine/real_git_cases_test.go`, `core/engine/real_git_count_test.go`. deps: `git-unused`, `tick-free-engine/goal-review`.

brief — 왜: 착륙 worker·babysitter·커밋된 교훈 파일이 없어졌는데 그것을 가정한 e2e와 helper가 실제 git·`go test`를 돌리며 남아 있고, 두 번 도는 e2e도 있다. 무엇을: 공허한 테스트·helper·land 분기를 지우고, 교훈 테스트는 fake Git으로 옮기며, 중복 e2e를 하나씩만 남긴다. 어떻게: 지우기 전에 남는 테스트의 단언을 읽어 확인하고, 빠지는 한두 줄은 남는 테스트로 옮긴다.

### store-unused — 테스트에서만 불리던 store·graph 코드를 지운다

읽을 것: 본 설계 §0·§1, `core/store/release.go`·`release_test.go`, `design_decisions.go:133-162`·`design_decisions_test.go`, `goal_publish.go`·`goal_publish_test.go`, `seq.go`(Goal scan), `maestro.go:91-108`·`maestro_test.go`, `core/graph/model.go`, `core/briefer/landing_test.go`, `core/store/changes_test.go:76`, `core/codex/retry_test.go:108`.

구현:
- `core/store/release.go`(`GoalIDsWithPrefix`)와 `release_test.go`를 지운다(`startReleaseRun`도 부르는 곳 없음). `briefings_test.go`·`watch_test.go`·`design_chats_test.go`의 `GoalIDsWithPrefix` 루프만 지운다.
- `FinishDesignDecision`과 `TestDesignDecisionFinish`의 success·failure 사례·`checkDecisionFinishAtomic`을 지운다. `interrupted` 사례(`CancelDesignRegistration` 경로)는 둔다.
- `SetGoalPR`, `graph.Goal.PR`·`LandedCommit` 필드와 그 scan을 지운다. DB 열은 남긴다(옛 DB 열 존재 검사 `TestGoalColumnsAddedOnOldDB`는 그대로). 그 필드를 읽던 단언(`goal_publish_test.go`, `goal_complete_test.go`, `core/engine/goal_issue_test.go:246`)을 지운다. `goal_land_test.go`의 옛 DB 값 보존 검사(:70에서 쓴 `8`·`deadbeef`를 재open 뒤 :177이 필드로 비교)는 `SELECT pr, landed_commit FROM goals WHERE id='kept'` 값 비교로 옮겨 남기고, 같은 파일의 부르는 곳 없는 `mustGoalTasks`·`assertReadyTask`도 지운다.
- `CountMaestroRuns`와 그 테스트 줄을 지우고, DESIGN §17.5 store 조회 문단(`docs/core/design/17-05-maestro.md:26`)의 `CountMaestroRuns` 문장을 지운다. DESIGN §5(`docs/core/design/05-storage.md:149`)의 "`FinishDesignDecision`은 등록 성공/실패 답과 등록 표식을 함께 저장한다" 문장도 지운다.
- `core/briefer/landing_test.go`의 `TestPacketHasNoLandingGoal` 뒤쪽 절반(`landed_commit` 직접 쓰기와 두 번째 단언)을 지운다.
- 중복 subtest 다시 부르기 두 줄: `core/store/changes_test.go:76`, `core/codex/retry_test.go:108`.

완료 조건:
- `git grep -nE '\b(GoalIDsWithPrefix|FinishDesignDecision|SetGoalPR|CountMaestroRuns)\b' -- '*.go' docs/core/design`와 Go 코드의 `\.LandedCommit\b`·`Goal\)\.PR\b`·`\.PR\b`(graph.Goal 필드 사용) 0줄. DB schema 열은 그대로다.
- `TestDesignDecisionFinish/interrupted`, `TestGoalColumnsAddedOnOldDB`, 옮긴 옛 DB 값 비교, issue 번호 기록(`SetGoalIssue`) 검사가 통과한다.
- implementer는 `go test ./core/store ./core/graph ./core/briefer ./core/codex -count=1`과 `go test ./core/engine -run 'GoalIssue' -count=1`. (cmd/theora는 두 필드를 읽지 않는다.)

남는 보호: 예약 Goal 숨김은 boundary 테스트의 `Goals`·`Usage`·`TaskTimes` 단언, 옛 처리 중 행 정리는 `interrupted` 사례, done Goal 숨김은 `core/briefer/packet_test.go`의 `TestBriefPacketGoalOutcomes`(done이 된 g3가 packet 전체에 없음), 자동 Maestro 한도는 `CountAutomaticMaestroRuns` 테스트.

변경 허용 경로: `core/store/`, `core/graph/model.go`, `core/briefer/landing_test.go`, `core/codex/retry_test.go`, `core/engine/goal_issue_test.go`, `docs/core/design/17-05-maestro.md`, `docs/core/design/05-storage.md`.
touches: `core/store/release.go`, `core/store/design_decisions.go`, `core/store/goal_publish.go`, `core/store/seq.go`, `core/store/maestro.go`, `core/graph/model.go`. deps: 없음.

brief — 왜: release fix 번호·옛 등록 확인·Goal PR·착륙 기록·Maestro 개수 질의가 production에서 쓰이지 않는데 테스트가 붙잡고 있다. 무엇을: 그 함수·필드와 테스트를 지우고 DB 열은 둔다. 어떻게: grep으로 production 호출 0을 확인하고, 남는 거부·정리 사례만 둔다.

### cmd-obsolete — cmd/theora의 release 흔적과 중복 테스트를 지운다

읽을 것: 본 설계 §0·§1, `cmd/theora/release_test.go`, `run_release_test.go`, `core/config/config.go`(`Project.ReleaseBranch`, Validate)·`core/config/release_test.go`, `cmd/theora/execution_contract_test.go:611`, 아래 각 테스트.

구현:
- `release_test.go`: `TestRunRefusesReleaseWithoutUpstreamOrGh`·`TestRunReleaseDisabledSkipsChecks`를 지운다(`TestRunReleaseHostingWiring`의 on/no-upstream/gh-failed가 같은 분기를 본다). 지우기 전에 그 테스트만 보던 조건 하나를 옮긴다: checkout이 upstream 있는 `topic`이고 `project.branch=main`에 upstream이 없으면 gh 호출 0·hosting off다(`run.go`는 checkout이 아니라 설정 브랜치의 upstream을 본다). `run_release_test.go`의 `TestRunReleaseHostingWiring/no-upstream` 준비에 topic checkout·topic upstream을 더하고 gh 0회·hosting off 단언을 둔다. `TestOtherCommandsSkipReleaseChecks`는 두고 내는 코드가 없는 문자열 단언 한 줄을 지운다.
- `config.Project.ReleaseBranch`·`engine.Deps.ReleaseBranch` 필드와 Validate 분기, `TestConfigReleaseBranchMustDifferFromBranch`·`TestConfigRejectsReleaseHeadBranch`·`TestConfigReleaseBranchOptionalString`, `run_release_test.go:54-56`의 단언을 지운다. 옛 키 거부 `TestConfigRejectsReleaseBranch`는 둔다.
- `TestExecutionActivation`의 최상위 테스트 다시 부르기 10줄을 지우고 `rollback-and-endpoints` subtest만 둔다(이름은 task-execution-parallel 완료 조건이라 유지).
- `console_done_test.go:21`의 `t.Run("API", TestConsoleProjectDonePage)` 한 줄, `console_project_route_test.go`(파일 전체: `TestConsoleProjectViews`가 같은 fixture를 같은 인자로 돌린다).
- 단언이 다른 테스트에 다 들어 있는 테스트를 지운다(필요한 줄은 먼저 옮긴다):
  - `TestRunCancellationReleasesLock`(run_test.go:906): run.lock 부재 검사 3줄을 `TestRunWithOnlyXAIAuth`의 첫 `runEngine` 뒤로 옮긴다.
  - `TestConsoleGoalAddSuggestsTouches`(tasks_touches_test.go:142): `TestGoalAddTouchesUsesProjectHead/console`과 `TestGoalAddSuggestsTouchesFromSpec/ordered`가 덮는다.
  - `TestRunStartAllowsAbsentGate`의 `invalid`·`go` mode와 그 분기: `TestRunRequiresGateFile/invalid`, `TestRunAbsentGateMarkers`(markers 쪽 문자열을 전체 문장으로 한 줄 고친다)가 덮는다.
  - `TestRunParentStopsOnConfigurationError`(parent_boundary_test.go:22): 대기 0회와 `"restarts":0,"last_exit":2` 검사를 `TestRunParentClearsPIDOnExit/error`로 옮긴다.
  - `TestStatusShowsSeq`(seq_test.go:25): `TestStatusAndLogOutputs`의 전체 문자열 일치가 덮는다.
  - `TestTaskRetryResetsAttemptAndRejectsReady`(tasks_test.go:377): `TestTaskCommandsUseTransactionsWithoutFileLock/retry`와 `TestTaskCommandErrorsDoNotCreateFileLock`가 덮는다.
  - `TestLoginAddsAccountLeavesExistingFile`(run_test.go:497): `TestLoginProviderFlag/adds account`가 덮는다.
  - `TestRunStartsWithoutJudgeKey`(judge_test.go:78): `deps.Judge.(liveJudge).Ready()==false`와 기본 모델 `jev-latest` 확인 한 줄을 `checkCooldownStart`로 옮긴다.
- `babysitter_role_test.go`의 `TestBrieferOnlyCodexCatalog`: 사례 하나짜리 표를 단일 본문으로 줄이고 파일을 `briefer_catalog_test.go`로 옮긴다.

완료 조건:
- `git grep -nE 't\.Run\([^,]+, *Test[A-Za-z0-9_]+\)' -- cmd/theora ':!cmd/theora/console_view_test.go' ':!cmd/theora/cross_goal_test.go' ':!cmd/theora/ui_test.go'`가 0줄이다(`ui_test.go`의 `TestUITestsIgnoreRealPort`는 범위 밖, 나머지 제외 두 줄은 짝 Goal `console-behavior-tests`의 `settings-tests`·`board-detail-tests`가, core 쪽은 `engine-obsolete`·`store-unused`가 지운다).
- 위 지운 테스트 이름이 없고, 옮긴 단언을 가진 테스트가 통과한다. 옮긴 단언 하나(`run.lock` 부재)를 잠시 반대로 바꾸면 `TestRunWithOnlyXAIAuth`가 실패하는 것을 한 번 보고 되돌린다.
- implementer는 `go test ./core/config -count=1`과 `go test ./cmd/theora -run 'Release|ExecutionActivation|ConsoleProjectViews|ConsoleProjectDonePage|RunWithOnlyXAIAuth|GoalAdd|AbsentGate|RequiresGateFile|RunParent|Status|TaskCommand|LoginProvider|Cooldown|Judge|BrieferOnlyCodexCatalog' -count=1`만 돌린다.

남는 보호: 각 항목에 적은 남는 테스트. release hosting on/off는 `TestRunReleaseHostingWiring`, 옛 `release_branch` 키 거부는 `TestConfigRejectsReleaseBranch`.

변경 허용 경로: `cmd/theora/release_test.go`, `cmd/theora/run_release_test.go`, `cmd/theora/execution_contract_test.go`, `cmd/theora/console_done_test.go`, `cmd/theora/console_project_route_test.go`, `cmd/theora/run_test.go`, `cmd/theora/tasks_touches_test.go`, `cmd/theora/parent_boundary_test.go`, `cmd/theora/parent_signals_test.go`, `cmd/theora/seq_test.go`, `cmd/theora/tasks_test.go`, `cmd/theora/main_test.go`, `cmd/theora/judge_test.go`, `cmd/theora/account_switch_start_test.go`, `cmd/theora/babysitter_role_test.go`, `cmd/theora/briefer_catalog_test.go`(새), `core/config/config.go`, `core/config/release_test.go`, `core/engine/types.go`.
touches: `cmd/theora/release_test.go`, `cmd/theora/execution_contract_test.go`, `cmd/theora/run_test.go`, `core/config/config.go`, `core/config/release_test.go`, `core/engine/types.go`. deps: `git-unused`, `tick-free-engine/goal-review`.

brief — 왜: release 시작 검사가 없어졌는데 그 이름의 테스트가 git 프로젝트와 `run --child`를 돌리고, 최상위 테스트 10개가 한 번 더 돌며, 같은 분기를 보는 테스트가 둘씩 있다. 무엇을: release 흔적과 채우지 않는 config 필드를 지우고 중복을 하나씩만 남긴다. 어떻게: 지우기 전에 남는 테스트의 단언을 확인하고 빠지는 줄만 옮긴다.

## 3. 설계 리뷰 네 질문

1. 엔진 밖 행위자: 사람·운영 DB의 옛 행은 그대로다. DB 열·옛 키 거부·옛 행 표시 검사는 남긴다.
2. 엔진 자기 수정: `core/engine`·`core/gitops`·`core/store`·`core/config` 변경이라 Task 병합마다 재빌드된다. 지우는 코드는 production에서 불리지 않으므로 각 Task 뒤에도 엔진 동작이 같다. `core/engine/types.go`의 interface 축소는 구현을 함께 지우는 같은 Task 안에서 끝난다.
3. 전환: 저장 형식·설정 키·DB 열이 바뀌지 않는다. `ReleaseBranch`는 `json:"-"`라 설정 파일에 없다.
4. 다른 Goal: G-201 tick-free-engine이 `core/engine/types.go`·`core/config/config.go`·cmd/theora wake를 바꾸므로 `git-unused`·`engine-obsolete`·`cmd-obsolete`는 `tick-free-engine/goal-review` 뒤다. G-200 screen-push는 `core/store/events.go`·`store.go`·`console.go`·`changes.go`를 바꾸지만 `store-unused`의 touches와 겹치지 않는다(`changes_test.go`는 한 줄). 짝 Goal `console-behavior-tests`와는 파일을 나눴다(`cmd/theora/console_*` 가운데 이 Goal은 `console_done_test.go`·`console_project_route_test.go`만 고친다).
