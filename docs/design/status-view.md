# theora status를 지금 할 일과 엔진 바이너리 상태로 줄인다 (status-view)

`theora status`는 기본으로 끝나지 않은 Goal과 사람이 답해야 하는 Maestro 알림만 보여 준다. 둘째 줄에는 엔진 프로세스가 켜져 있는지와, 엔진 바이너리가 main과 같은지 아니면 몇 commit 뒤인지가 나온다. `--all`을 주면 지금처럼 전체 장부를 보여 준다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**요청 (사용자, 2026-10-14).** "cli status는 뭘 보여주는 건지 모르겠어. 그리고 바이너리가 최신인지 아닌지 확인하는 방법은 필요 없나? 자동으로 재시작하던가?" 운영 세션이 답했다: 자동 재빌드·재시작은 이미 있다(아래 관측). 다만 CLI에서 그것을 확인할 방법이 없고, status는 지금 할 일을 보여 주지 않는다. 그래서 status를 이 범위로 줄이자고 제안했고 사용자가 "응 초안 써줘"로 승인했다.

**관측 (2026-10-14, main ec0e033b).**
- `theora status`는 593줄이다. Goal 148개(done 133, closed 15)와 Task 389개를 ID 순으로 전부 쓴다. 지금 진행 중인 Goal은 0개라 593줄 가운데 현재 일은 없다 (`statusOutput`, `cmd/theora/output.go:20`).
- 가장 긴 줄은 1,193자다. `BLOCKED_REASON` 칸은 `displayCell`(`output.go`)이 `%q`로 감싼 값 전체라서, 사유 하나(G-106 closed 사유)가 표 전체 폭을 정한다. `MERGED_COMMIT`도 따옴표를 붙인 40자다.
- 끝의 `MAESTRO` 절은 `store.MaestroNotices`(Task마다 가장 최근 Maestro run)의 `reply`·`escalate`·`limit reached`를 Task 상태와 상관없이 쓴다. 지금 48줄이고 모두 이미 done이거나 closed인 Task다. 콘솔 받은편지함은 §17.20-2에서 `engine.TaskHandedOver`(`core/engine/maestro.go:83`)로 이미 거른다. status는 §17.20-4에서 "기록"으로 남겨 두었다.
- 같은 절의 (1)은 `run.state`의 null이 아닌 키를 원문 JSON으로 쓴다(`stateLines`, `cmd/theora/state.go:56`): `binary_revision: "ec0e…"`, `parent: {"restarts":19,…,"binary_revision":"dbe7…"}`, `touch_waits: {}`. 이어서 부모 revision이 main head와 다르면 `부모 바이너리 revision ≠ head`를 쓴다 (§10 38행, §17.5 58행). 부모는 스스로 바뀌지 않으므로 이 줄은 main이 움직일 때마다 뜬다. 부모 코드가 바뀌었는지와는 상관이 없다.
- 자동 재빌드는 이미 있다 (`core/engine/rebuild.go`). 엔진은 tick마다 로컬 `refs/heads/<project.branch>`를 읽는다. head가 바뀌었으면 마지막 빌드 시도 revision(`buildTried`, 처음에는 실행 바이너리 revision)의 자손인지 보고, `BuildChanged(buildTried, head)`(`core/gitops/build.go:28`, `core`·`cmd/theora`·`go.mod`·`go.sum`의 diff)가 참이면 `.theora/runtime/theora-<12자>`를 빌드한다 (`rebuild.go:208-263`). `buildTried`는 빌드가 성공하기 전에 갱신되고, 빌드에 실패한 head는 다시 시도하지 않는다 (`rebuild_test.go:123`). 그래서 status는 "엔진이 재빌드할 것"을 단정할 수 없고, 실행 바이너리와 main 사이의 사실(몇 commit 뒤, 빌드 대상 변경 유무)만 보일 수 있다. 안전한 지점(최대 30분)에서 exit 3으로 자식을 교체하고, 새 자식이 `run.state`의 `binary_revision`을 쓴다. 이 세션 중에도 40c47206에서 ec0e033b로 바뀌었다 (parent `restarts` 17 → 19). CLI에는 "지금 엔진 바이너리가 main과 같은가"를 읽기 좋게 보여 주는 곳이 없다. 콘솔 헤더는 UI 바이너리와 엔진 revision만 비교한다 (`consoleEngine`, `cmd/theora/console_snapshot.go:484`).
- 첫 줄 `실행 상태: 실행 중`(`controlLine`, `cmd/theora/run_control.go:64`)은 store의 run control 모드다. 엔진 프로세스가 죽어 있어도 그대로 나온다.

**관측할 결과.**
- 인자 없는 `theora status`(UI `/status`도 같은 함수):
  ```text
  실행 상태: 실행 중
  엔진: 켜짐 · 바이너리 ec0e033baa9e = main
  NO     ID                     STATUS   ATTEMPT  STAGE      BLOCKED_REASON              MERGED_COMMIT
  G-153  status-view            open     -        -          -                           -
  T-400  status-view/status     running  1        implement  -                           -
  숨긴 Goal: done 133 · closed 15 (--all)

  MAESTRO
  push_failed: {"count":2}
  some-goal/some-task  escalate: <첫 줄>
  ```
- 끝나지 않은 Goal(`graph.GoalStatus`가 `open`·`blocked`)이 없으면 표 대신 `진행 중인 Goal 없음`이 나오고, 그다음 숨긴 줄이 나온다.
- `theora status <goal>`은 그 Goal이 done이어도 보여 준다 (지금 그대로).
- `theora status --all`은 지금 같은 전체 표와 거르지 않은 MAESTRO 절을 쓴다. 칸 형식(아래)은 기본과 같다.
- 엔진 줄은 하나다. 다음 경우가 있다:
  - `엔진: 켜짐 · 바이너리 <12자> = main`
  - `엔진: 켜짐 · 바이너리 <12자> · main보다 <n> commit 뒤, 빌드 대상 변경 있음` / `…, 빌드 대상 변경 없음`. 재빌드·재시작을 단정하는 문구는 쓰지 않는다 (관측 참고. 변경이 있는데 이 줄이 오래 남으면 엔진 로그의 `automatic rebuild failed`를 본다)
  - `엔진: 켜짐 · 바이너리 <12자> · main의 조상이 아님`
  - `엔진: 꺼짐 · 마지막 바이너리 <12자>` (켜짐/꺼짐 판정은 콘솔과 같다)
  - revision 기록이 없으면 `바이너리 기록 없음`, git 비교에 실패하면 `main 비교 실패: <오류 한 줄>` (status는 실패하지 않는다)
  - 부모 revision 이후 main에서 부모 코드(`cmd/theora/parent*.go`, 테스트 제외)가 바뀌었을 때만 줄 끝에 ` · 부모 <12자> 코드 바뀜 → run 재시작 필요`를 붙인다. `부모 바이너리 revision ≠ head` 줄은 없어진다.
- 표 칸: `MERGED_COMMIT`는 따옴표·말줄임 없이 앞 12자. `BLOCKED_REASON`는 따옴표 없이, 줄바꿈·탭은 공백으로 바꾸고 80 rune을 넘으면 79 rune + `…`. 값이 없으면 `-`.
- `MAESTRO` 절: 기본에서는 Task가 done이거나 closed(`closed: ` 사유의 blocked)인 notice를 뺀다. 나머지(`reply`·`escalate`·`limit reached`)는 지금 형식 그대로 쓴다. 지금 쌓인 48줄은 모두 이 규칙으로 빠진다. 사람이 처리할 알림은 Task가 끝나지 않은 동안 남는다: blocked Task의 escalate·limit, running Task에서 `task tell`에 대한 escalate·limit(`core/engine/maestro_tell.go:15`, Task 상태를 바꾸지 않는다), 부모가 연 Maestro의 escalate(`maestro_once.go`, Task 상태를 바꾸지 않는다). 부모 Maestro가 고른 Task(`parentTask`, 가장 최근 run의 Task)가 이미 done이면 그 escalate는 숨는다. 그때도 엔진 줄이 `꺼짐`이고 사유는 부모 stderr(`parent Maestro escalate: …`)에 남는다. 이미 답한 escalate가 Task가 끝날 때까지 남는 것은 받아들인다 (콘솔의 `TaskHandedOver` 규칙은 running Task의 tell 알림을 숨기므로 status에는 쓰지 않는다). (1)의 `run.state` 줄에서 `binary_revision`·`parent`는 빠지고(엔진 줄로 옮겼다), 값이 `{}`·`[]`인 키도 빠진다. 나머지 키(`auth_paused`·`push_failed`·`last_restart`·`touch_waits` 비어 있지 않을 때 등)는 지금 형식 그대로다. 쓸 것이 없으면 절을 생략한다 (지금 그대로).
- `RELEASE` 절은 바꾸지 않는다.

**확인 방법.**
1. 테스트: 4절의 완료 조건 테스트.
2. 착륙 뒤 운영 확인: 엔진이 새 바이너리로 교체된 뒤 `theora status`를 실행한다. (a) 출력이 수십 줄 이하이고 진행 중 Goal과 숨긴 개수가 맞는지, (b) 엔진 줄이 `= main`인지, (c) main이 바뀐 직후 다시 실행해 `main보다 n commit 뒤`가 나왔다가 교체 뒤 `= main`으로 돌아오는지, (d) `theora status --all | wc -l`이 지금(593)과 비슷한지 본다.

## 1. 부족한 것

1-1. **기본 표가 끝난 Goal까지 다 쓴다.** status에 걸러 내는 규칙과 `--all` 플래그가 없다 (`flagAllowed`의 `default`는 `project`만 허용).
1-2. **칸 하나가 표 폭을 정한다.** `displayCell`이 전체 값을 `%q`로 쓴다.
1-3. **MAESTRO 절이 끝난 Task의 알림을 쓴다.** Task 상태로 거르는 규칙이 status에는 없다.
1-4. **엔진 바이너리 상태를 사람이 읽을 형태로 보여 주지 않는다.** `run.state` 원문과, main이 움직일 때마다 뜨는 부모 줄만 있다.

## 2. 설계

2-1. **플래그 (`cmd/theora/main.go`).** `flagAllowed`에 `case "status": return name == "project" || name == "all"`. `a.all`은 이미 있다 (gate용). `--all`의 usage 문구는 그대로 둔다. 문서 10-cli.md에 적는다.

2-2. **표 (`cmd/theora/output.go`).**
- `statusOutput(ctx, s, args, out, project...)`의 시그니처는 그대로 두고, 전체 여부를 넘기는 `statusOutputAll(ctx, s, args, all bool, out, project...)`를 둔다. `statusOutput`은 `all=false`로 그것을 부른다. `tasks.go:49`는 `a.all`을 넘긴다. UI `/status`(`ui.go:232`)는 지금처럼 `statusOutput`이다.
- Goal 행을 쓰기 전에 `graph.GoalStatus(tasks)`를 구한다. `!all && len(args) == 0`이고 상태가 `done`·`closed`이면 그 Goal을 건너뛰고 상태별로 센다. 표를 다 쓴 뒤 센 것이 있으면 `숨긴 Goal: done <n> · closed <m> (--all)`을 한 줄 쓴다 (0인 항목은 뺀다). 쓴 Goal이 0개면 머리 행 대신 `진행 중인 Goal 없음` 한 줄을 쓴다.
- BLOCKED_REASON은 `reasonCell(value)`: 빈 값은 `-`, `\r`·`\n`·`\t`는 공백, 80 rune을 넘으면 79 rune + `…`. MERGED_COMMIT은 빈 값이면 `-`, 아니면 앞 12자 그대로 (말줄임 없음). `displayCell`을 쓰는 다른 곳이 있으면 그대로 둔다.

2-3. **엔진 줄 (`cmd/theora/state.go`).**
- `func engineLine(ctx context.Context, project string) string`. 오류를 돌려주지 않고 줄 안에 쓴다. `run.state`를 읽지 못하면 지금처럼 `stateLines`가 오류를 낸다.
- 켜짐/꺼짐과 revision은 `consoleEngine(ctx, project)`의 `state`·`revision`을 쓴다 (판정을 새로 만들지 않는다). 부모 revision은 `run.state`의 `parent.binary_revision`이다.
- main head는 지금 `stateLines`처럼 `config.Load` → `gitops.Open(ctx, project, cfg.Project.Branch)` → `repo.Head(ctx)`로 얻는다 (엔진이 보는 것과 같은 로컬 branch ref).
- revision == head → `= main`. 아니면 `git merge-base --is-ancestor <revision> <head>`. 거짓이면 `main의 조상이 아님`. 참이면 `git rev-list --count <revision>..<head>`로 n을 구하고, `repo.BuildChanged(ctx, revision, head)`로 빌드 대상 변경 유무를 판정한다 (엔진과 같은 함수·경로 목록. 비교 기준은 엔진의 `buildTried`가 아니라 실행 바이너리 revision이다). git 호출은 콘솔 `consoleNextReadyFrom`처럼 `exec.CommandContext(ctx, "git", "-C", project, …)`로 해도 된다. gitops에 새 API를 더하지 않는다.
- 부모: 부모 revision이 있고 head와 다르며 조상이면 `git diff --name-only <parent> <head> -- cmd/theora/parent*.go ':(exclude)*_test.go'`가 비어 있지 않을 때만 꼬리를 붙인다. 조상이 아니면 붙이지 않는다.
- `statusOutputAll`이 `controlLine` 바로 다음 줄에 쓴다. `project`가 없으면(테스트의 인자 없는 호출) 쓰지 않는다.
- `stateLines`: `binary_revision`·`parent` 키를 건너뛰고, compact 값이 `{}`·`[]`인 키도 건너뛴다. `부모 바이너리 revision ≠ head` 줄과 그것을 위한 config·gitops 호출을 지운다.

2-4. **MAESTRO 거르기 (`output.go` `maestroOutput`).** 시그니처에 `all bool`을 더한다 (`maestroOutput(ctx, s, args, all, out, project...)`, 호출부 `output.go`와 `telegram_status_test.go:49`). `!all`이면 notice마다 `s.Task(ctx, notice.Task)`로 Task를 읽고, `Status == done`이거나 `Status == blocked`이고 `BlockedReason`이 `closed: `로 시작하면 건너뛴다. action·limit 종류로는 거르지 않는다 (`Action == ""`이고 `Limit`인 notice도 같은 규칙, `core/store/maestro_status.go:46`). `all`이면 지금 그대로다.

2-5. **문서.**
- [10-cli.md](../core/design/10-cli.md) 14행: `theora status [goal] [--all]` — 끝나지 않은 Goal의 Goal/Task 표와 숨긴 개수, 둘째 줄 엔진 줄, `--all`은 전체 (status-view). 38행: (1)에서 `binary_revision`·`parent`·빈 값 제외, 부모 줄 문장을 엔진 줄의 부모 꼬리로 바꾸고, 기본 MAESTRO는 done·closed Task의 notice를 빼고 `--all`은 전체라고 적는다.
- [17-05-maestro.md:58](../core/design/17-05-maestro.md)의 괄호 `(status의 MAESTRO 절에 "부모 바이너리 revision ≠ head"를 보인다)` → `(status 엔진 줄에 부모 코드가 바뀌었을 때 "부모 … 코드 바뀜 → run 재시작 필요"를 보인다, status-view)`.
- [17-05-maestro.md:71](../core/design/17-05-maestro.md)의 `MAESTRO` 절 문장: (1)은 `binary_revision`·`parent`·빈 값을 뺀 `run.state` 항목, (2)·(3)은 기본에서 done·closed Task를 빼고 `--all`에서 전체라고 고치고 status-view를 참조한다.
- [17-20-console-fixes.md:16](../core/design/17-20-console-fixes.md)의 `theora status의 MAESTRO 절(… 기록이다)` 뒤에 `→ status-view에서 기본은 done·closed Task의 notice만 빼고(콘솔의 TaskHandedOver 규칙과 다르다), --all이 전체 기록이다`를 덧붙인다.
- [OPERATOR-BRIEF.md:52](../core/OPERATOR-BRIEF.md)의 `부모 바이너리 revision ≠ head면 사람이 run 부모를 재시작한다` → `status 엔진 줄에 "부모 … 코드 바뀜 → run 재시작 필요"가 보이면 사람이 run 부모를 재시작한다`.

2-6. **바꾸지 않는 것.** `store.MaestroNotices`, `controlLine` 문구, `RELEASE` 절, 콘솔·Telegram·브리핑 packet, 엔진의 재빌드·재시작 동작, `run.state` 형식, `usage`·`log`.

## 3. 하지 않는 것

- 콘솔(UI)·부모 프로세스의 자동 교체. 부모는 코드가 바뀌었을 때만 엔진 줄로 알리고 사람이 재시작한다 (§17.5 그대로).
- `origin/main`과의 비교. 엔진은 로컬 branch ref를 보므로 status도 그것을 본다. 로컬 main이 뒤처지는 문제는 따로 다룬다.
- UI `/status?all=1`. 콘솔은 자체 보드가 있다. 필요해지면 그때 더한다.
- 재빌드가 지금 진행 중인지(빌드 중·안전 지점 대기)를 `run.state`에 새로 쓰는 것. 엔진 상태 형식이 바뀐다. 이번에는 "main보다 n commit 뒤 + 빌드 변경 있음"으로 충분하다.
- 칸 순서·이름 바꾸기, 색, JSON 출력.

## 4. Task

1. **`status`** — 2-1~2-5. 완료 조건:
   - `TestStatusHidesFinishedGoals` (`cmd/theora`, store fixture): done Goal 1·closed Goal 1·open Goal 1 → 기본 출력에 open Goal과 그 Task만 있고 `숨긴 Goal: done 1 · closed 1 (--all)`이 있다. `--all`이면 셋 다 있고 숨긴 줄이 없다. 이것을 함수 직접 호출과 실제 CLI(`invoke(t, dir, "status", "--all")`, exit 0) 둘 다로 단언해 parser·dispatch 연결을 확인한다. `status <done goal>`은 그 Goal을 쓴다. 모두 done이면 `진행 중인 Goal 없음`.
   - `TestStatusCells`: 200 rune·줄바꿈 포함 blocked_reason → 칸이 80 rune이고 `…`으로 끝나며 줄바꿈·따옴표가 없다. merged commit 40자 → 칸이 정확히 `commit[:12]`이고 따옴표·`…`가 없다.
   - `TestStatusMaestroFilter`: (a) escalate notice가 있는 Task 셋 — done, closed, blocked → 기본에는 blocked 것만, `--all`에는 셋 다. (b) blocked Task의 blocking run에 `{"maestro":"limit reached"}` note만 있고 action이 없는 notice → 기본에 `limit reached`가 보이고, 그 Task를 done으로 바꾸면 기본에서 사라진다 (`seedTask`·`seedRun`·`FinishRun`·`AppendEvent`로 구성). (c) running Task의 `reply`·`escalate`(tell에 대한 답)·`limit reached`는 기본에 보이고, 그 Task가 done이 되면 기본에서 사라진다.
   - `TestStatusEngineLine` (`gitProject` fixture로 실제 git repo): (a) `run.state` revision = main head → `= main`, (b) main에 `core/x.go` commit 하나 더 → `main보다 1 commit 뒤, 빌드 대상 변경 있음`, (c) `docs/x.md`만 바뀐 commit → `빌드 대상 변경 없음`, 어느 경우에도 `재빌드`·`재시작` 단정 문구가 없다, (d) main의 조상이 아닌 commit → `main의 조상이 아님`, (e) revision 없음 → `바이너리 기록 없음`, (f) 부모 revision 이후 `cmd/theora/parent.go`가 바뀜 → `코드 바뀜 → run 재시작 필요`, `cmd/theora/parent_test.go`만 바뀜 → 꼬리 없음, (g) 엔진 프로세스 없음 → `엔진: 꺼짐`.
   - 기존 `TestStatusRunStateAndParentRevision`(state_test.go)는 `binary_revision`·`parent`·`부모 바이너리 revision ≠ head` 대신 엔진 줄을 단언하도록 고친 뒤 통과. 따옴표 붙은 칸이나 done Goal 행을 단언하던 기존 status 테스트(`cross_goal_test.go`·`issue_close_test.go`·`issue_wait_test.go`·`telegram_brief_test.go`·`ui_test.go`)는 새 형식이나 `--all`로 고친 뒤 통과. 그 밖에 바뀌는 기존 테스트: `gate_affected_test.go:130`(`status --all` 거부 단언 → `--all`이 gate·status 밖 명령, 예 `usage --all`에서 거부되는지로), `telegram_status_test.go:49`(새 `maestroOutput` 시그니처), `tell_test.go:101`(running Task의 `reply`는 기본에 그대로 보여야 하므로 통과해야 한다. 고칠 필요가 있으면 형식만), `tasks_test.go:165`·`seq_test.go:28`(control 줄 다음이 바로 표라고 가정 → 엔진 줄을 건너뛰도록).
   - 문서 다섯 곳(2-5)이 바뀐다.
   - gate exit 0.
   - 변경 허용 경로: `cmd/theora/main.go`(flagAllowed만), `cmd/theora/tasks.go`(status 호출만), `cmd/theora/output.go`, `cmd/theora/state.go`, `cmd/theora/output_test.go`, `cmd/theora/state_test.go`, `cmd/theora/main_test.go`, `cmd/theora/cross_goal_test.go`, `cmd/theora/issue_close_test.go`, `cmd/theora/issue_wait_test.go`, `cmd/theora/telegram_brief_test.go`, `cmd/theora/ui_test.go`, `cmd/theora/gate_affected_test.go`, `cmd/theora/telegram_status_test.go`, `cmd/theora/tell_test.go`, `cmd/theora/tasks_test.go`, `cmd/theora/seq_test.go`, `docs/core/design/10-cli.md`(14·38행), `docs/core/design/17-05-maestro.md`(58·71행), `docs/core/design/17-20-console-fixes.md`(16행), `docs/core/OPERATOR-BRIEF.md`(52행). touches: 같은 파일.
   - 줄 상한은 엔진의 자동 grant와 `Budget` commit에 맡긴다.

Task가 하나라 `goal-review`를 붙이지 않는다. 2026-10-14 기준 열린 Goal이 없어 경로가 겹치는 Goal도 없다.

## 5. 측정 (착륙 뒤 운영 세션이 적는다)

0절 확인 방법 2의 (a)~(d) 결과와 그때의 `theora status` 원문 앞 10줄.
