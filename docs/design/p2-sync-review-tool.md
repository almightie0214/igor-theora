# sync 리뷰는 diff를 packet에 붙이지 않고 도구로 읽는다 (p2-sync-review-tool)

이 파일이 이 Goal의 설계 정본이다. [p2-goal-branch](p2-goal-branch.md) 4-5의 "Task review packet은 충돌 파일마다 두 부모 쪽 diff를 모두 넣는다" 문단을 이 파일이 대체한다.

## 0. 관측과 결정 (2026-10-11)

- p2-git-concurrency/sync-1의 review run 2576·2598·2620(attempt 1~3)이 모두 토큰 0, 1~3초 만에 `internal_error`로 끝났다. 원인은 기록되지 않았다.
- 재현: `SyncDiff`(core/gitops/changes.go)가 충돌 파일 `docs/core/DESIGN.md`의 Goal head 쪽 diff(826,541 bytes, DESIGN 분할 때문)를 `syncFileDiff`의 512 KiB 상한에서 **바이트 단위로** 잘랐다. 잘린 자리가 한글 글자 중간(`\xec\x95`)이라 packet에 잘못된 UTF-8이 남았다. request 기록(`requestPayload`)이 JSON으로 바꾼 뒤 원문과 비교하는데, JSON 인코딩이 잘못된 바이트를 U+FFFD로 바꾸므로 "inline request does not match sent request"가 되고 `internal_error`다. 입력이 같으니 attempt를 다시 해도 같다.
- 일반 Task review는 packet에 diff 통계만 넣고, 리뷰어가 `diff` 도구(base..candidate, 512 KiB, 글자 경계에서 자름)로 읽는다. 현재 candidate의 리뷰용 diff 본문을 packet에 직접 붙이는 곳은 sync review뿐이다 (이전 attempt의 salvage patch는 별개다).
- **결정 (사용자, 2026-10-11).** sync review도 diff를 packet에 붙이지 않는다. 리뷰어가 `diff` 도구로 비교 기준과 경로를 골라 읽는다.

## 1. `diff` 도구의 선택 인자

1. `diff`에 선택 인자 `from`(문자열), `path`(문자열)를 더한다. 둘 다 없으면 지금과 같다 (`git diff <base>..<candidate>`).
2. `from`은 이 run이 허용한 commit 중 하나여야 한다: `BaseCommit`, 그리고 `agent.Spec`의 새 필드 `DiffBases []string`(전체 commit id). 그 밖의 값이면 도구 오류 `diff from must be one of: <목록>`이다 (리뷰어가 임의의 commit을 읽지 못하게 한다).
3. `path`가 있으면 `git diff <from>..<candidate> -- <path>`이며 `--literal-pathspecs`로 넘긴다. 절대 경로·`..`가 든 경로는 도구 오류다 (`read_file`의 경로 검사와 같은 규칙).
4. 상한과 자름은 지금과 같다 (512 KiB, `countedOutput`의 글자 경계 자름과 `[truncated N bytes]`).
5. 도구 설명: `Read <from>..candidate diff, optionally one path (512 KiB cap). from defaults to base; allowed values are listed in the packet.`

## 2. sync review packet

1. `landTaskReview`(core/engine/land_tasks.go)는 `SyncDiff`를 부르지 않는다. 대신 `a.diffBases = [Goal head, main]`(land result의 `head`·`main`)을 두고, `agentSpecWith`가 reviewer일 때 `spec.DiffBases`로 넘긴다.
2. `packet.SyncReview`는 다음 글만 담는다 (diff 본문 없음):

   ```
   이 Task는 main 동기화 충돌 해소다. 각 충돌 파일에서 양쪽 변경이 모두 지켜졌는지 본다.
   Goal head: <head>
   main: <main>
   충돌 파일:
   <파일 목록>
   각 충돌 파일을 diff from=<head> path=<파일>(main에서 들어온 것과 해소)과 diff from=<main> path=<파일>(Goal 쪽 변경과 해소)로 읽는다. 한쪽을 그대로 고른 해소는 한쪽 diff가 비어 보인다. 충돌 파일 밖의 변경도 아래 목록의 파일마다 diff from=<head> path=<파일>로 본다.
   ```

3. 충돌 파일 밖의 변경 목록은 `git diff --name-only <Goal head> <candidate>`에서 충돌 파일을 뺀 것으로 packet에 둔다 (`## Changes outside conflict files` 제목과 목록. 본문은 없다).
4. `core/gitops`의 `SyncDiff`·`syncFileDiff`와 그 테스트(`sync_diff_test.go`)는 지운다. 다른 호출자는 없다.

## 3. 문서

- `docs/core/design/07-agent.md`의 도구 표 `diff` 행: 인자 `from`·`path`(선택), `from`은 `BaseCommit`과 `DiffBases`만.
- [p2-goal-branch](p2-goal-branch.md) 4-5의 packet 문단을 2절로 바꾼다 (한 줄: "Task review packet은 2절(p2-sync-review-tool)대로 충돌 파일과 비교 기준만 적고, 리뷰어가 `diff` 도구로 읽는다").

## 4. Task (Goal `p2-sync-review-tool`)

설계는 이 파일이 정본이다. 테스트는 운영 `.theora/`와 네트워크를 쓰지 않는다. §3.1 상한은 `theora.budget.json`의 측정값으로 올린다. DESIGN §3.5의 딸린 변경을 적용한다.

1. **`sync-review-tool`** (약 80줄, 줄이는 쪽이 더 크다) — 1·2·3절. 완료 조건 테스트: `TestDiffToolFromAllowedBase`(DiffBases의 commit에서 candidate까지), `TestDiffToolRejectsUnlistedFrom`, `TestDiffToolPathLimitsFiles`(경로 하나만, `..`·절대 경로 거부), `TestDiffToolDefaultUnchanged`, `TestSyncReviewPacketListsFilesWithoutDiff`(packet에 충돌 파일·두 기준·밖 변경 목록이 있고 diff 본문 `@@`가 없다), `TestSyncReviewReadsBothSidesWithTool`(e2e: 리뷰어가 `diff from=<head> path=` 와 `from=<main> path=`로 한쪽을 고른 해소를 본다. 지금의 `TestE2ESyncTaskReviewShowsBothSides`·`TestSyncReviewIncludesEditsOutsideConflictFiles`는 이 방식으로 고친다), `TestSyncReviewLargeConflictDiffStartsReview`(충돌 파일 diff가 512 KiB를 넘고 상한 자리에 여러 바이트 글자가 걸려도 review run이 model_request를 남긴다). 변경 허용 경로: `core/agent/schema.go`·`search.go`·`tools.go`·`types.go`와 그 테스트, `core/engine/land_tasks.go`·`stages.go`·`attempt.go`(`attemptState`의 `diffBases`)와 그 테스트(`land_tasks_test.go`·`land_tasks_paths_test.go` 등 sync review 테스트), `core/gitops/changes.go`(`SyncDiff` 삭제)·`sync_diff_test.go`(삭제), `docs/core/design/07-agent.md`, `docs/design/p2-goal-branch.md`(4-5의 한 줄), `theora.budget.json`. touches: `core/agent/`, `core/engine/land_tasks.go`, `core/engine/stages.go`, `core/engine/attempt.go`, `core/engine/land_tasks_test.go`, `core/engine/land_tasks_paths_test.go`, `core/gitops/changes.go`, `core/gitops/sync_diff_test.go`.

## 5. 착륙 뒤

이 Goal이 착륙하고 엔진이 재빌드되면 운영 세션이 `task retry p2-git-concurrency/sync-1`을 한다.
