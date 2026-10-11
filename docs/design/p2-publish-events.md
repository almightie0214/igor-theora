# GitHub 게시는 issue 하나, 사건 때 한 번씩 (p2-publish-events)

이 파일이 이 Goal의 설계 정본이다. [p2-goal-branch](p2-goal-branch.md)의 Goal PR(3-3 publish의 PR 부분, 3-4 PR 코멘트, 4-1의 게시 대기 조건, 4-3의 결과 PR 코멘트·draft ready)을 이 파일이 대체한다. Goal `p2-publish-ahead`(G-98)는 이 Goal로 대체되어 닫는다.

**용어.** 이 문서에서 **Goal 브랜치 병합**은 Task가 `goal/<goal>`에 병합되는 것, **main 병합**은 Goal 브랜치 전체가 `main`에 들어가는 것이다 (지금 문서·코드의 "착륙"). main 병합은 squash 없이 Goal 브랜치 head를 force 없는 ff push로 main에 넣는다 (p2-goal-branch 4-3, 바꾸지 않는다).

## 0. 관측과 결정 (2026-10-11)

- 지금 게시는 착륙 worker의 tick마다 상태를 폴링한다. `publicationPending`은 모든 Goal을 돌며 (a) 착륙 전이고 PR이 0이며 Goal 브랜치가 있는지, (b) PR이 있으면 그 Goal의 성공 또는 `review_rejected` review run마다 이벤트를 읽어 `task_review_pr` note가 없는 것이 있는지 본다. `Publish`는 착륙 전이고 Goal 브랜치가 있으며 PR이 0인 Goal마다 push → issue(없으면, 예약 Goal 제외) → PR을 만든다.
- 그래서 design 없는 새 Goal은 첫 Task 병합 전(브랜치가 main과 같음) tick마다 `gh pr create`가 거부되어 약 3.5초마다 WARN이 남았다 (p2-publish-ahead의 관측, issue #575).
- main 병합도 PR에 묶여 있다: `Release`는 `goal.PR == 0`이면 run을 열지 않고 돌아가며(`run.go:66`), `goalTarget`은 PR이 0인 Goal을 후보로 보지 않고, `validatedFor`는 `PR > 0`을 요구한다. GitHub이 실패하면 main 병합이 멈춘다.
- PR은 기록일 뿐이다: main 병합은 엔진의 ff push이고 GitHub merge를 쓰지 않는다 (GitHub merge는 gate·Goal review를 거치지 않은 새 merge commit을 main에 만든다).
- Task의 Goal 브랜치 병합은 그 attempt의 review가 PASS한 뒤다 (stage 순서: implement → capture → gate → review, `changes_requested`면 같은 attempt의 fix round가 implement부터 다시, PASS 뒤에만 merge). 다만 store의 done 전이는 merge stage가 끝난 뒤 scheduler가 한다(`scheduler.go:232`).
- **결정 (사용자, 2026-10-11).** PR을 없앤다. Goal 카드의 정본은 로컬 store이고 GitHub issue가 사본이다. 게시는 사건이 일어날 때 그 사건을 처리하는 코드가 한 번 한다: 등록 때 issue를 만들고(만들 때까지 그 Goal의 Task는 시작하지 않는다), Goal 브랜치 병합(지적 수정 뒤) 때 issue를 갱신하고, main 병합 뒤 issue를 닫는다. main 병합의 판단은 로컬 store만 본다. 폴링 게시는 없앤다.

## 1. 사건과 동작

GitHub 호출의 실패는 WARN(Goal·사건·exit code. stderr 원문은 남기지 않는다)이고 그 사건의 일(등록·병합·main 병합)을 막지 않는다. 다시 시도하는 곳은 아래에 적은 곳뿐이다. 예약 Goal(`theora-` 접두)은 issue를 만들지 않는다 (지금과 같다). 엔진 시작 때의 `gh auth status` 검사(`cmd/theora/run.go`, p2-goal-branch 2-3)는 그대로 둔다: 인증이 없으면 issue를 하나도 만들 수 없으므로 시작에서 막는 것이 맞다 (이 WARN 규칙의 예외).

1. **등록 (`goal add`, 콘솔 `/goal/add`).** Goal JSON 검사(`ParseGoalSpec`)와 같은 id가 store에 없는지 확인한 뒤, **`AddGoal` 전에** 같은 프로세스가 `gh issue create --title <Goal title> --body-file <카드>`를 한다. 실패하면 12초 뒤 다시 하며 모두 5번까지 시도한다 (재시도 대기 합계 48초에 각 gh 실행 시간이 더해진다. 콘솔 요청도 그동안 기다린다). 성공하면 받은 번호를 `AddGoal`의 Goal 행에 함께 넣는다 (`goals.issue`를 INSERT에서 채운다). Goal이 store에 생기기 전에 issue가 정해지므로 엔진과 경합하지 않는다. issue를 만든 뒤 `AddGoal`이 실패하면 그 issue를 `gh issue close`로 닫는다(실패는 WARN). 5번 모두 실패하면 `goals.issue = 0`으로 등록하고(등록 자체는 성공, exit 0), CLI는 stderr에, 콘솔은 등록 응답에 `issue not created (exit <n>); the Goal waits until 'theora goal issue <goal>' succeeds` 한 줄을 남긴다. 카드는 지금의 `goalCard`에서 Task를 체크리스트로 쓴 것이다: 첫 줄 "This is a backup copy; the local Theora Goal card is authoritative.", `## Summary`, `## Specification`, `## Tasks`(`- [ ] <task id>: <title>`, done이면 `- [x]`), `## Design`. CLI와 콘솔은 새 파일 `cmd/theora/goal_issue.go`의 함수 하나(시도 5번 포함)를 부른다.
2. **issue 없는 Goal은 대기한다.** 엔진의 `ready`(scheduler.go)는 `goals.issue == 0`이고 예약 Goal이 아닌 Goal의 Task를 시작하지 않는다 (상태는 그대로 `ready`/`pending`이며 전이를 만들지 않는다). 콘솔 Goal 카드와 `theora status`는 그 Goal에 `issue 없음 — 대기`를 보인다. 엔진은 issue를 만들지 않는다 (엔진의 GitHub 호출은 1-3·1-4·1-5뿐이다).
   **`theora goal issue <goal>`** 은 그 Goal의 `issue`가 0이고 main 병합 전일 때 1의 생성(5번 시도)을 하고, 성공하면 새 store 메서드 `SetGoalIssueIfMissing`(issue가 0일 때만 쓰고, 이미 있으면 false)으로 적은 뒤 엔진을 깨운다 (`connectWake`). false면 방금 만든 issue를 닫는다 (두 명령이 겹친 경우). issue가 이미 있으면 아무것도 하지 않고 그 번호를 출력한다. 나중에 콘솔의 Goal 시작 버튼이 생기면 같은 함수를 부른다 (이 Goal 범위 밖).
3. **Goal 브랜치 병합 (scheduler가 `AttemptMerged`로 done 전이를 마친 뒤).** `goals.issue != 0`이면, Goal별 잠금 하나 안에서 차례로:
   (a) store에서 지금 카드를 읽어 issue 본문을 바꾼다: `gh issue edit <n> --body-file <카드>`. done 전이 뒤이고 잠금 안에서 읽고 쓰므로, 같은 Goal의 Task 둘이 거의 동시에 병합돼도 마지막 편집은 두 전이를 모두 본 카드다. 엔진이 더한 sync·fix Task와 `goal update`의 변경도 이때 들어간다.
   (b) 그 Task의 이번 attempt review run들의 판정·findings를 코멘트 하나로 남긴다: `gh issue comment <n> --body-file`. 머리 `## Task merged: <goal>/<task>`와 병합 commit, 그 아래 round마다 지금 `commentReviews`의 본문(판정, findings).
4. **main 병합 run의 기록.** Goal review 결과와 fix·sync Task 추가를 남기던 결과 코멘트(`Comment(in, review, …)`)는 issue에 남긴다 (`goals.issue != 0`일 때).
5. **main 병합 뒤 (`MarkGoalLanded` 뒤).** `gh issue close <n> --comment "Merged into main: <commit>"` 한 번이다. 다시 시도하지 않는다. 실패하면 WARN이고 그 main 병합 run의 result에 `issue_close_failed: <n>`을 적으며, main 병합 알림(콘솔 Goal 카드·Telegram)은 이 값이 있으면 "main 병합됨, issue #<n>을 닫지 못함 — 직접 닫아 주세요"를 덧붙인다. 닫는 것은 사람이 한다. `MarkGoalLanded`와 이 호출 사이에 프로세스가 멈추면 issue는 열린 채 남고 알림도 없다 (드물고, main 병합 자체는 끝났으므로 받아들인다).

## 2. 지우는 것

- `core/release/publish.go`의 `publicationPending`·`Publish`·`publishGoal`·`publishPR`·`pendingReviews`·`commentReviews`·`checkPRState`. 남는 것은 `goalCard`(체크리스트)와 issue 생성 함수다.
- `Release`의 `rn.Publish(ctx)` 호출과 `goal.PR == 0`이면 돌아가는 분기, runner의 `pending` 조건 (worker는 main 병합 후보와 로컬 main 뒤처짐만 본다).
- `goalTarget`의 `goal.PR == 0` 조건, `validatedFor`의 `v.PR > 0`, `run.go`의 `pr`(OpenPR·PRState 확인)과 merge 단계의 `ReadyPR`, `landed`의 `checkPRState`·`CommentPR`(→ 1-4·1-5의 issue). `Result.PR`·`Input.PR`·`Input.URL`은 지운다 (옛 run의 JSON에 남은 `pr` 키는 읽을 때 무시된다).
- `Hosting`(core/release·core/engine)의 PR 메서드 `OpenPR`·`CreatePR`·`CommentPR`·`PRHead`·`PRState`·`ReadyPR`·`MergePR`와 `core/gitops/hosting.go`의 구현. review run의 `task_review_pr` note는 더 쓰지 않는다 (기존 note는 그대로 둔다). `goals.pr` 컬럼은 남긴다 (스키마를 바꾸지 않는다. 더 쓰지 않는다).
- 표시의 PR: 콘솔 Goal 카드의 PR 링크(`console/views.js`의 `pr` 링크, `console_snapshot.go`·`console_landing.go`의 `pr`·`pr_url`), Telegram 착륙 알림의 `PR #n`·URL(`telegram_landing.go`·`telegram_notices.go`), `theora status` 출력의 PR(`output.go`). issue 링크는 그대로 둔다.

## 3. Hosting

`gitops.GitHub`에 `EditIssue(ctx, n, bodyFile)`, `CommentIssue(ctx, n, bodyFile)`, `CloseIssue(ctx, n, comment)`을 더한다 (`gh issue edit|comment|close --comment`, 다른 메서드와 같은 `run`과 `CommandResult` 기록). 인터페이스에는 쓰는 것만 둔다.

## 4. 전환

- 이미 열린 Goal PR(577·579·583·585)은 엔진이 더 쓰지 않는다. 그 Goal의 main 병합 ff push로 GitHub이 merged로 표시하며, 남으면 운영 세션이 닫는다. 이 Goal들의 issue는 이미 있으므로 다음 Goal 브랜치 병합부터 1-3이 적용된다. 2026-10-11 기준 main 병합 전의 열린 일반 Goal은 모두 issue가 있다 (issue가 0인 것은 닫힌 Goal과 예약 Goal뿐). 그래도 대기에 걸린 Goal이 보이면 운영 세션이 `theora goal issue`를 한다.
- AGENTS.md의 "Goal 하나가 `goal/<goal-id>` → `main` draft PR 하나다"를 "Goal 하나가 `goal/<goal-id>` 브랜치 하나와 GitHub issue 사본 하나다"로 바꾼다.
- G-98 `p2-publish-ahead`는 이 Goal을 등록한 뒤 `goal close`하고, PR #577과 issue #575는 이 Goal을 가리키는 코멘트와 함께 닫는다 (운영 세션).

## 5. Task (Goal `p2-publish-events`)

설계는 이 파일이 정본이다. 테스트는 운영 `.theora/`와 실제 `gh`·네트워크를 쓰지 않는다 (fake Hosting·fake gh). §3.1 상한은 `theora.budget.json`의 측정값으로 올린다. DESIGN §3.5의 딸린 변경을 적용한다.

1. **`issue-on-add`** (약 80줄) — 1-1, 1-2의 `theora goal issue`, 3절의 `CloseIssue`, 체크리스트 카드. 완료 조건 테스트: `TestGoalAddCreatesIssue`(Goal 행이 처음부터 issue 번호를 갖는다), `TestGoalAddRetriesIssueFiveTimes`(fake clock으로 12초 간격, 4번 실패 뒤 성공), `TestGoalAddClosesIssueWhenAddFails`, `TestGoalAddIssueFailureKeepsGoal`(5번 실패 → exit 0, 경고 한 줄, `goals.issue == 0`), `TestGoalIssueCommandCreatesMissing`, `TestGoalIssueCommandKeepsExisting`, `TestGoalIssueCommandClosesDuplicate`(`SetGoalIssueIfMissing`이 false면 닫는다), `TestGitHubIssueClose`(core/gitops, fake gh), `TestConsoleGoalAddCreatesIssue`, `TestGoalAddSkipsIssueForReservedGoal`, `TestGoalCardChecklist`(done Task와 지정한 병합 Task는 `[x]`). 변경 허용 경로: `cmd/theora/tasks.go`·`console_write.go`·새 `goal_issue.go`와 그 테스트, `cmd/theora/main.go`(명령 분기)와 DESIGN §10의 CLI 표 한 줄(`docs/core/design/10-cli.md`), `core/store/tasks.go`(`AddGoal`의 INSERT에 `issue`)·`goal_publish.go`(`SetGoalIssueIfMissing`)와 그 테스트, `core/gitops/hosting.go`(`CloseIssue`)와 그 테스트, `core/release/publish.go`의 `goalCard`, `theora.budget.json`. touches: `cmd/theora/tasks.go`, `cmd/theora/console_write.go`, `cmd/theora/goal_issue.go`, `cmd/theora/main.go`, `core/store/tasks.go`, `core/store/goal_publish.go`, `core/gitops/hosting.go`, `core/release/publish.go`, `docs/core/design/10-cli.md`.
2. **`issue-on-merge`** (deps `issue-on-add`, 약 120줄) — 1-2의 대기(엔진 `ready`, 콘솔·status 표시)·1-3, 3절의 `EditIssue`·`CommentIssue`. 완료 조건 테스트: `TestE2EMergeUpdatesIssueChecklist`(방금 병합한 Task가 `[x]`), `TestE2EParallelMergesKeepChecklist`(같은 Goal의 Task 둘이 동시에 병합되면 마지막 본문에 둘 다 `[x]`), `TestE2EGoalWithoutIssueWaits`(issue 0인 일반 Goal의 ready Task는 시작하지 않고, 예약 Goal은 시작한다, 번호가 생기면 시작한다), `TestStatusShowsIssueWait`, `TestE2EMergeCommentsTaskReviews`(fix round가 있으면 코멘트 하나에 두 판정), `TestE2EIssueFailureDoesNotBlockMerge`, `TestGitHubIssueEditComment`(core/gitops, fake gh). 변경 허용 경로: `core/engine/scheduler.go`(`ready`의 대기 조건, done 전이 뒤 호출 한 줄)·`types.go`(Hosting)와 새 `goal_issue.go`, `core/gitops/hosting.go`, `cmd/theora/`의 대기 표시(`output.go`·`console_snapshot.go`·`console/views.js`), 그 테스트, `theora.budget.json`. touches: `core/engine/scheduler.go`, `core/engine/types.go`, `core/engine/goal_issue.go`, `core/gitops/hosting.go`, `cmd/theora/output.go`, `cmd/theora/console_snapshot.go`, `cmd/theora/console/views.js`.
3. **`issue-close-no-pr`** (deps `issue-on-merge`, 약 80줄 추가·약 250줄 삭제) — 1-4·1-5, 2절, 1-1에서 만든 `CloseIssue`에 `--comment`를 쓰는 main 병합 닫기, 4절의 AGENTS.md 문장. 완료 조건 테스트: `TestE2EMainMergeWithoutPR`(PR이 0인 Goal이 main 병합되고 PR 호출이 없다), `TestE2EMainMergeClosesIssue`(`--comment`가 든 호출 하나), `TestE2EIssueCloseFailureRecorded`(닫기 실패 → result의 `issue_close_failed`, 다시 시도하지 않음, main 병합은 성공), `TestTelegramMainMergeIssueCloseFailed`(알림에 직접 닫으라는 문장), `TestConsoleGoalCardWithoutPR`, `TestE2EMainMergeCommentsOnIssue`, `TestE2ENoPublicationPolling`(Goal 브랜치가 main과 같은 Goal이 여러 tick 동안 `gh` 호출을 만들지 않는다). 지금의 `TestE2EPublish*`·`TestE2ETaskReviewCommentedOnGoalPR`·`land_publish_order_test.go`와 PR을 전제로 한 착륙 테스트는 새 방식에 맞게 고치거나 지운다. 변경 허용 경로: `core/release/`(publish.go·run.go·runner.go·land_push.go·input.go·text.go·host.go와 그 테스트), `core/engine/release.go`·`types.go`와 PR을 쓰는 engine 테스트(`land_publish_test.go`·`land_publish_order_test.go` 등), `core/gitops/hosting.go`와 그 테스트, `cmd/theora/`의 PR 표시 파일(`console_landing.go`·`console_snapshot.go`·`output.go`·`telegram_landing.go`·`telegram_notices.go`·`console/views.js`)과 그 테스트, `AGENTS.md`(4절의 한 문장), `docs/design/p2-goal-branch.md`(3-3·3-4·4-1·4-3에서 이 파일을 가리키는 줄), `theora.budget.json`. touches: `core/release/`, `core/engine/release.go`, `core/engine/types.go`, `core/engine/land_publish_test.go`, `core/engine/land_publish_order_test.go`, `core/gitops/hosting.go`, `cmd/theora/console_landing.go`, `cmd/theora/console_snapshot.go`, `cmd/theora/output.go`, `cmd/theora/telegram_landing.go`, `cmd/theora/telegram_notices.go`, `cmd/theora/console/views.js`, `AGENTS.md`, `docs/design/p2-goal-branch.md`.
