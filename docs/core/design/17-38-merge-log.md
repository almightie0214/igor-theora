### 17.38 Task 로그: 병합 tree gate는 merge run 안에 접는다

**사용자 질문 (2026-10-10, 콘솔 Task 로그 run 1619·1620 화면).** `merge-r1 [running]`과 `gate-r1 [running]`이 나란히 보여 merge와 gate가 동시에 도는 것처럼 읽힌다. 사용자 결정: 화면에서는 merge 하나로 보인다 ("merge 중으로 퉁친다"). 저장소의 run 행은 그대로 둔다 (병합 tree gate run은 실패 출력을 갖고 §17.22·§17.32·Maestro가 그 행을 읽는다).

**지금 (`1a2ba433`).** 병합 tree gate(§4.3-6-2, §17.22-1의 재실행 포함)는 열린 `merge` run 안에서 따로 `gate` run을 연다. 그래서 run 1619 merge(01:25:53~01:32:17)와 run 1620 gate(01:25:54~01:32:15, worktree `.theora/worktrees/integration`)가 겹친다. 이 merge run은 event가 없고 gate run은 명령 결과 `tool_result`만 갖는다 (merge run에도 §17.22-1 재실행 note `merged_gate_rerun`이나 stash note가 붙을 수 있다). `consoleLog`는 run마다 구역 하나를 만들고 닫힌 run을 열린 run 앞에 두므로, gate가 먼저 끝나면 gate 구역이 merge 구역 위로 올라간다. Task 카드의 단계(`console_snapshot.go`, `LatestTaskRuns`의 가장 큰 running run)는 그동안 `gate · r1`이다. 엔진은 병합 tree gate를 `stage`가 `gate`이고 worktree 이름이 `integration`인 run으로 가린다 (`core/engine/restart_stages.go integrationGate`). `TaskLog`의 run 머리는 worktree를 읽지 않는다.

#### 17.38-1 로그 API

- `store.TaskLog`·`LatestTaskLog`는 run 머리에 `worktree`(NULL이면 빈 값)를 더 읽는다.
- `consoleLog`는 응답의 run 목록에서 병합 tree gate run(`stage` `gate`, `filepath.Base(worktree)` `integration`)의 부모를 찾는다: 그 run보다 id가 작은 `merge` run 가운데 id가 가장 큰 것이고, attempt·round가 같아야 한다. 부모가 응답에 있으면 gate run은 최상위 행이 되지 않고 부모 행의 `gates` 배열에 id 순서로 들어간다 (모든 행은 `gates`를 갖고 없으면 빈 배열). 부모가 응답에 없으면(`run=` 필터) 지금처럼 단독 행이다. `TaskLog`는 `after` 뒤 event가 없는 run도 머리를 돌려주므로 증분 받기에서도 부모는 응답에 있다.
- 접힌 gate 행의 `header`는 `병합 tree gate · run 1620 [succeeded]`이고 `run`·`open`·`events`는 지금 행과 같다. 부모 merge 행의 `header` 뒤에는 열린 접힌 gate가 있으면 ` · 병합 tree gate 중`을 붙인다.
- 닫힌 행을 열린 행 앞에 두는 정렬은 최상위 행에만 적용한다. 접힌 gate의 열림 여부는 부모의 자리를 바꾸지 않는다.

#### 17.38-2 화면

- `console.js loadLog`는 run 하나를 그리는 부분을 함수로 떼어 최상위 행과 `gates`의 행에 같이 쓴다. `gates`의 행은 부모 구역 안 끝의 `.run-nested` 구역(`id` `log-run-<gate run>`)에 그린다. 머리는 `.run-heading`이 아닌 `.run-nested-heading`(틀고정 없음, muted 글자, 왼쪽 경계선)이고, 줄 그리기·짝짓기·펼치기·닫힌 run 마무리는 지금 run 구역과 같다. 부모 merge 자신의 event(note 등)는 지금처럼 부모 구역에 그리고, 증분 받기에서 새로 온 부모 event도 `.run-nested` 구역들 위(부모 구역의 첫 `.run-nested` 앞)에 넣는다. 증분 받기에서 이미 있는 `.run-nested`는 다시 만들지 않는다.
- Task 카드: `consoleSnapshot`은 Task의 열린 run이 병합 tree gate면 `stage`를 `merge`로 싣는다 (round는 그대로). 카드는 `merge · r1`이다.
- 바뀌지 않는 것: run 행·event·엔진, Task 개요의 run 표(모든 run을 그대로 보인다), `theora log`(CLI) 출력, briefer log tool.

#### 17.38-3 예산과 Task (Goal `p2-merge-gate-view`)

- 예산: §3.1 상한을 넘으면 쪼개지 않고 같은 PR에서 측정값으로 상한을 올린다.
- Node 기반 브라우저 테스트는 쓰지 않는다 (2026-10-08 사용자 결정). httptest 응답과 제공되는 정적 자원 내용으로 단언한다.

1. **`merge-gate-view`** (17.38-1~2). 완료 조건: `TestTaskLogReadsWorktree`(`TaskLog`·`LatestTaskLog`의 run 머리에 worktree, NULL은 빈 값), `TestConsoleLogFoldsMergedGate`(merge run 하나와 병합 tree gate 두 개(재실행)가 merge 행의 `gates`에 id 순서로 들어가고 최상위 행에 없다, 접힌 gate의 `header` `병합 tree gate · run N [status]`, 열린 접힌 gate가 있으면 merge `header` 끝 ` · 병합 tree gate 중`, gate가 닫히고 merge가 열려 있어도 gate가 최상위로 merge 앞에 오지 않는다, `after` 증분 받기에서도 `gates`에 들어간다, 같은 attempt·round에서 `merge M1 → gate G1 → merge M2 → gate G2`(재기동)면 G1은 M1, G2는 M2의 `gates`에 들어간다(`after` 응답 포함), 후보 worktree의 gate는 단독 행, attempt나 round가 다른 merge는 부모가 아니다, `run=<gate id>`면 단독 행), `TestConsoleSnapshotMergedGateStage`(열린 병합 tree gate의 Task 카드 `stage`는 `merge`, 후보 worktree gate는 `gate`), `TestConsoleLogNestedSections`(`console.js`가 `gates`를 부모 구역 안 `.run-nested`에 같은 그리기 함수로 그리는 분기와 `.run-nested-heading`, 이미 있는 `.run-nested`를 다시 만들지 않는 분기, 부모의 새 event를 첫 `.run-nested` 앞에 넣는 분기, `console.css`의 `.run-nested`·`.run-nested-heading`). 기존 `TestConsoleLogRowsJoin`·`TestConsoleLogToolSummaries`·`task_log` 테스트는 새 필드에 맞춰 고친 뒤 통과한다. 변경 허용 경로: `cmd/theora/console/**`, `cmd/theora/console*.go`, `cmd/theora/console*_test.go`, `core/store/task_log.go`, `core/store/task_log*_test.go`, `core/policy/**`(§3.1 상한만), `docs/core/DESIGN.md`(§17.38, §3.1의 측정한 상한 변경만).
- 운영 확인(Goal 뒤 운영 세션): UI 재시작 뒤 병합 tree gate가 도는 Task의 로그에서 gate가 merge 구역 안에 접혀 보이고, merge 머리에 ` · 병합 tree gate 중`, 카드에 `merge · rN`이 보이는지 light·dark 둘 다 본다. 근거는 `.theora/evidence/`에 남긴다.

