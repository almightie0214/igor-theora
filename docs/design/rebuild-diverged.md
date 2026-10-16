# 엔진 재빌드를 병합된 main만 따라가게 한다 (rebuild-diverged)

엔진 재빌드는 엔진이 병합·발행한 main head만 따라간다. upstream이 있으면 사람이 로컬 main에 직접 만든 commit으로 엔진을 빌드하지 않는다. 실행 중인 바이너리의 revision이 main과 갈라져 있어도 재빌드가 멈추지 않는다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**요청 (운영자, 2026-10-16).** "지금 UI 교체가 안되고있는것 같아. 확인좀 해줘." 원인을 들은 뒤 "빌드 전에 메인을 싱크하는 단계가 분명 있는데 어쩌다 이렇게 됐지?" 그리고 이 Goal 진행을 지시했다.

**관측 (main b7994c5d, 운영 `.theora/runtime/run.log`, main checkout reflog).**

| 시각 (2026-10-16) | 로컬 main | 엔진 |
|---|---|---|
| 09:08 | main checkout에서 직접 commit `0b94a02b` (origin보다 앞섬) | `advanceLocal`이 "local main is not behind tracking head"로 건너뜀. 재빌드는 로컬 head `0b94a02b`를 빌드("rebuild ready")한다 |
| 10:06 | 직접 commit `b7889e21` | 빌드 |
| 10:18 | `git revert` → `4443d68e` | 빌드하고 그 바이너리로 교체. `run.state` `binary_revision` = `4443d68e` |
| 10:27 | `git reset` → `0b94a02b` | "rebuild skipped: head is not a descendant" |
| 10:30 이후 | rebase onto origin, 이후 엔진 병합으로 ff | 16:13까지 같은 경고가 이어졌다(10:27부터 29회). 그동안 병합된 Task(claude-api-key, board-filter-bar 등)는 엔진·UI에 반영되지 않았다. 2026-10-10 22:14에도 같은 경고가 있었다 |

- 재빌드 판정 head는 로컬 브랜치다: `judgmentHead`(`core/engine/rebuild.go:241`)가 `Git.BranchHead(project.branch)`를 읽는다. Task base와 병합의 기준 head는 `goalHead`(`core/engine/goal_branch.go:15`)이며, upstream이 있으면 remote-tracking `<remote>/<branch>`, 없으면 엔진 소유 `refs/theora/<branch>`다.
- 로컬 main 싱크 `advanceLocal`(`core/engine/main_merge.go:116`)은 로컬 main이 기준 head의 조상일 때만 앞으로 당긴다. 로컬 main이 앞서거나 갈라지면 WARN만 남긴다(`:141-147`). 그래서 로컬 commit은 싱크로 막히지 않고 재빌드 대상이 된다.
- "앞으로만 간다" 판정 `rejectOlderHead`(`core/engine/rebuild.go:245`)는 `buildTried`가 head의 조상이 아니면 건너뛴다. head가 `buildTried`의 조상인 경우(진짜 옛 head)와 서로 조상이 아닌 경우(갈라짐)를 구별하지 않는다. `buildTried`는 시작 때 `state.BinaryRevision`이고(`:296`), 빌드를 시작할 때만 바뀐다(`:271`). 그래서 갈라진 revision으로 한 번 빌드되면 엔진을 재시작할 때까지 재빌드가 멈춘다. 같은 revision으로 재시작해도 그대로다.
- 현행 설계 [task-to-main §6](task-to-main.md)은 "main의 모든 commit은 Task gate·리뷰를 통과했다"는 전제로 로컬 main을 판정 head로 둔다. 로컬 main에 직접 만든 commit에서는 이 전제가 깨진다. p2-rebuild-main의 결정("리뷰를 통과해 main에 들어간 코드로만 엔진이 바뀐다")과도 어긋난다.

**바뀐 뒤.**
1. **판정 head = `goalHead`.** (upstream 모드 기준. upstream이 없는 로컬 모드는 `refreshMain`·`resetMain`이 로컬 main의 앞선 commit을 `refs/theora/<branch>`로 받아들이는 것이 그 모드의 정의이며(`goal_branch.go:54,75`, `TestLocalModeUserCommitFastForwardsTheoraRef`) 이 Goal은 그 동작을 바꾸지 않는다. 로컬 모드에서도 `refs/theora/<branch>`는 ff로만 움직이므로 로컬 reset이 판정 head를 되돌리지 않는다.) 재빌드 판정 head는 `goalHead`와 같은 값이다. upstream이 있으면 remote-tracking head, 없으면 `refs/theora/<branch>`다. upstream이 있으면 로컬 main 브랜치의 위치(앞섬·갈라짐·뒤처짐)는 재빌드에 영향을 주지 않는다. remote-tracking head는 엔진의 fetch·push가 옮기며 재빌드 판정이 따로 fetch하지 않는다(지금도 판정은 git 원격 호출을 하지 않는다). `goalHead`가 실패하거나 빈 값이면 지금의 `BranchHead` 실패·없음과 같이 그 tick은 판정하지 않는다.
2. **옛 head만 건너뛴다.** head가 `buildTried`의 후손이면 지금처럼 빌드 판정(`BuildChanged`)으로 간다. head가 `buildTried`의 조상(같지 않음)이면 지금처럼 건너뛰고 WARN `rebuild skipped: head is not a descendant`를 head마다 한 번 남긴다. 둘 다 아니면(갈라짐) 빌드 판정으로 가고, 빌드를 시작할 때 INFO `rebuild from diverged revision`(head, revision) 한 줄을 남긴다. 이 경우 `BuildChanged`는 지금처럼 `buildTried`와 head 사이 diff로 판정한다. `skippedHead`는 `buildTried`가 바뀌면 비운다(건너뛰기 판정은 그때의 revision 기준이므로).
3. 바뀌지 않는 것: 빌드 경로 판정, 빌드 절차·`version` 확인·`.revision` 파일, 교체 대기와 3분 상한(§17.10), `advanceLocal`의 동작과 WARN, `run.state` 형식, 부모의 교체.

**확인 방법.**
1. 테스트: 2절의 완료 조건.
2. 전제(운영): 지금 실행 중인 엔진은 옛 판정이라 이 Goal의 착륙 commit으로도 재빌드하지 못한다. 운영 세션이 2026-10-16 16:15 main `b7994c5d`에서 엔진과 같은 방식(`go build -buildvcs=false`, `.revision` 파일)으로 `.theora/runtime/theora-b7994c5d43fe.exe`를 만들어 두었다. 운영자가 엔진·UI를 재시작해 `run.state` `binary_revision`이 `b7994c5d…`(main의 조상)가 된 뒤라야 이후 착륙이 자동 재빌드된다.
3. 착륙 뒤 운영 확인(운영 세션): 엔진이 이 Goal로 재빌드·교체된 뒤 `run.state`의 `binary_revision`이 착륙 commit인지, run.log에 "rebuild skipped"가 새로 없는지 본다.

## 1. 부족한 것

1. `judgmentHead`가 로컬 브랜치를 읽는다 (0절 관측).
2. `rejectOlderHead`가 갈라짐을 옛 head로 다룬다 (0절 관측).
3. 테스트가 없고, 기존 재빌드 테스트가 로컬 브랜치를 기준으로 쓴다: upstream이 있을 때 로컬 main에만 있는 commit을 빌드하지 않는지, 갈라진 revision에서 기준 head를 빌드하는지. 기존 `TestE2ERebuildSkipsOlderHead`(`core/engine/rebuild_main_test.go:39`)는 head가 revision의 조상인 경우이므로 그대로 통과해야 한다. 로컬 브랜치만 옮기는 준비 도우미 `commitOnMain`(`rebuild_main_test.go:33`)·`commitBuildFile`(`rebuild_test.go:90`)과 로컬 HEAD를 비교하는 `checkBuildCheckout`(`rebuild_test.go:118`), 직접 commit하는 `TestRebuildUsesProjectExecutor`(`:185`)는 기준 head를 옮기도록 맞춘다. `TestRebuildPendingRebuildsOnNewHead/merged core`(`rebuild_boundary_test.go:162`)는 엔진 병합 뒤 재빌드하지 않고 로컬 main을 손으로 옮겨야 재빌드한다고 기대하므로, 엔진 병합(기준 head 전진)만으로 재빌드하도록 기대를 바꾼다. `resetHead`는 로컬 전용 그대로 둔다. fake push는 이미 tracking을 옮긴다(`fake_git_test.go:473`).
4. 현행 설계 문장이 로컬 main을 판정 head로 정한다: `docs/design/task-to-main.md` §6 첫 줄(`:142`)과 셋째 줄(`:144`)의 전제, `docs/core/design/17-10-rebuild.md:3`(머리말)과 `:15`("로컬 main에 빌드 경로 변경"). 과거 기록(`docs/design/p2-rebuild-main.md`)은 고치지 않는다.

## 2. Task

### rebuild-head — 재빌드 판정 head를 기준 head로 바꾸고 갈라짐에서 멈추지 않게 한다

읽을 것: 본 설계 §0~1, DESIGN §17.10(`docs/core/design/17-10-rebuild.md`), `docs/design/task-to-main.md` §6, `core/engine/rebuild.go`의 `checkRebuild`~`initRebuild`, `core/engine/goal_branch.go`의 `goalHead`·`mainRemote`.

새 dependency 없이 고친다. 생산 변경 예상 약 15~30줄. 테스트 준비 변경은 도우미 몇 개에 모인다. 전체 검사는 gate가 한다.

변경 허용 경로:
- `core/engine/rebuild.go`
- `core/engine/rebuild_main_test.go`
- `core/engine/rebuild_test.go`
- `core/engine/rebuild_boundary_test.go`
- `core/engine/rebuild_pending_test.go`
- `core/engine/rebuild_state_test.go`
- `core/engine/rebuild_worker_test.go`
- `core/engine/main_merge_test.go`
- `core/engine/wake_test.go`
- `core/engine/fixture_test.go`
- `core/engine/fixture_git_test.go`
- `core/engine/fake_git_test.go`
- `docs/design/task-to-main.md`
- `docs/core/design/17-10-rebuild.md`

touches: `core/engine/rebuild.go`, `core/engine/rebuild_main_test.go`, `docs/design/task-to-main.md`, `docs/core/design/17-10-rebuild.md`. deps: 없음.

완료 조건:
- `TestE2ERebuildIgnoresLocalOnlyCommit`: upstream이 있는 실제 git fixture에서 로컬 main 브랜치에만 빌드 경로 commit을 더하고 tick하면 빌드가 시작되지 않는다. 이어서 같은 변경이 기준 head(remote-tracking)에 들어가면 빌드가 그 head로 시작된다.
- `TestE2ERebuildBuildsAfterDivergedRevision`: 바이너리 revision이 기준 head의 조상도 후손도 아닌 commit(기준 head에서 갈라진 빌드 경로 commit)일 때 tick하면 기준 head로 빌드가 시작되고, "rebuild skipped"가 없고 "rebuild from diverged revision"이 한 번 남는다.
- `TestE2ERebuildSkipsOlderHead`가 그대로 통과한다.
- §1의 4번 문서를 0절에 맞춘다.

brief — 왜: 사람이 로컬 main에 직접 만든 commit으로 엔진이 빌드되고, 그 commit이 reset으로 사라지자 재빌드가 6시간 멈춰 병합된 Task가 엔진·UI에 반영되지 않았다. 무엇을: 재빌드 판정 head를 Task base와 같은 기준 head로 바꾸고, 갈라진 revision에서는 건너뛰지 않고 빌드한다. 어떻게: `judgmentHead`를 `goalHead`로, `rejectOlderHead`는 head가 revision의 조상일 때만 건너뛰게 하고 실제 git fixture 테스트로 확인한다.

## 3. 이 Goal 밖

- 사람이 main checkout에서 직접 commit하는 것을 막는 장치(hook 등). 운영 규칙(OPERATOR-BRIEF "사람은 main 직접 push로 절차를 우회하지 않는다")으로 둔다.
- `advanceLocal`이 앞선·갈라진 로컬 main을 고치는 동작.
