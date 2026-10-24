# 착륙한 Goal을 실제 앱을 띄워 확인한다 (landing-check)

Goal이 착륙(done)하면 Theora가 그 프로젝트의 앱을 main head에서 직접 띄운다. Goal 설계의 착륙 뒤 확인 항목을 해 보고, 스크린샷·출력을 `.theora/evidence/<goal>/check-<run>/`에 남기고, 항목마다 통과·실패·사람 몫을 판정한다. 실패가 있으면 그 결과로 수정 Goal을 등록하고 시작한다. 지금 사람이 하는 "착륙 뒤 운영 관찰" 가운데 앱을 띄워 볼 수 있는 것은 사람 손을 거치지 않는다.

## 0. 결과

사용자 요청(2026-10-25): 빠진 기능 목록 가운데 "대상 프로젝트의 착륙 뒤 사용 확인 자동화"를 두고 "1,2,3 진행하는게 좋겠다." 확인이 실패하면 어떻게 할지 묻자 "수정 Goal 자동 등록"을 골랐다.

관측:

- `theora uicheck`는 Theora 콘솔 fixture 전용이다(DESIGN §14.2). 대상 프로젝트의 앱을 띄워 보는 수단이 없다.
- OPERATOR-BRIEF §1의 "착륙 뒤 운영 관찰(미실행, 운영자 담당)"과 §6의 2~5는 모두 사람 몫이다. 메모리에는 착륙 뒤 확인이 밀린 Goal 기록이 수십 건 있다.
- 두 프로젝트의 앱은 종류가 다르다. Theora는 웹 콘솔이다(headless Edge 캡처는 `uicheckCapture`가 한다). board-game은 Godot .NET 게임이며 README에 `--screenshot`·`--smoke` 인자가 있다.

결과:

- **착륙 확인 정의.** 프로젝트 루트에 커밋한 `theora.check.json`이 앱을 띄우는 방법을 정한다.
  - `run_allow`는 확인 역할이 실행할 수 있는 argv 접두 목록이다.
  - 선택 키 `serve`는 `{argv, url}`이다. 확인 동안 엔진이 띄워 두는 서버와 그 주소이며, `{port}`는 엔진이 고른 빈 포트다.
  - 선택 키 `timeout`(기본 `30m`, gate 정의와 같은 형식)은 serve가 응답할 때까지의 한도다.
  - 모르는 키·빈 argv는 정의 오류다. 정의는 확인 worktree(main head)에서 읽는다. gate 정의처럼 신뢰하는 저장소의 파일이며 sandbox가 아니다(§13.1).
- **언제 하나.** 엔진은 Goal의 마지막 Task 완료를 저장하기 직전에, 다음 조건이 모두 맞으면 그 완료 run에 확인 요청 note를 쓴다.
  - `roles.checker`가 설정되어 있다.
  - 병합된 head에 `theora.check.json`이 있다.
  - Goal에 설계가 있거나, 그 Goal이 착륙 확인이 등록한 수정 Goal이다.

  조건이 맞지 않으면 INFO 한 줄만 남긴다. 요청은 Goal이 done이 된 뒤에만 실행 대상이 된다. 그래서 완료 저장 전에 끊겨도 요청은 남고, 완료가 저장됐는데 요청이 없는 경우는 생기지 않는다. 기능이 들어오기 전에 done이 된 Goal에는 요청이 없다.
- **무엇을 하나.** 슬롯 밖 확인 run을 한 번에 하나, 오래된 요청부터 연다(retro와 같은 ancillary 조건). run은 예약 Task `theora-check/check`의 stage `check`이며 엔진 소유 detached worktree `.theora/worktrees/check`(main head)에서 돈다.
  - 엔진이 정의를 읽고 `serve`를 띄우며, 주소가 응답하면 checker 역할을 시작한다.
  - checker는 packet의 Goal 등록본·설계·병합 commit·정의를 읽고 설계의 착륙 뒤 확인 항목을 고른다. 그 항목을 정의의 명령과 화면(`look`)으로 확인한다.
  - 판정은 항목마다 `pass`·`fail`·`manual`이다. `manual`은 이 임시 환경에서 재현할 수 없는 항목이다(운영 엔진 재시작, 실제 운영 데이터, 휴대폰 화면, 브라우저 없음 등).
- **앱이 뜨지 않으면.** 정의가 틀렸거나, serve가 응답 전에 끝났거나, timeout 안에 응답하지 않으면 앱(저장소)의 실패다. 이때 엔진은 checker를 부르지 않고 `fail` 항목 하나(`앱 시작`, 이유는 정의 오류 또는 `serve.log` 끝부분)를 결과로 낸다. 그래서 앱이 시작조차 못 하는 결함도 수정 Goal로 간다. 브라우저 없음·캡처 불가는 확인 환경의 제약이므로 `look`의 tool_error가 되고 checker가 `manual`로 낸다.
- **증거.** `.theora/evidence/<goal>/check-<run>/`에 `look`으로 본 이미지(`look-<n>.png` 등), `serve.log`, `report.md`(항목·판정·이유·증거 이름 표)가 남는다.
- **실패하면.** 결과에 `fail`이 있고 확인한 Goal이 수정 Goal이 아니면, 엔진이 수정 Goal `check-<run>`(Task 하나 `fix`)을 등록하고 실행을 선택한다.
  - 등록·선택과 확인 run과의 연결은 한 transaction이다.
  - 수정 Task의 implementer·reviewer packet에는 그 확인 결과(실패 항목·이유)와 실패 항목의 이미지가 실린다. 증거를 경로로 넘기지 않는다.
  - 수정 Goal이 done이 되면 그것도 확인하며, 원 Goal의 실패 항목을 다시 본다. 다시 실패하면 새 수정 Goal을 만들지 않고 사람에게 넘긴다. 반복은 이 규칙 하나로 막는다.
- **알림.** 받은편지함 `착륙 확인` 행은 실패·수정 Goal 등록, 다시 실패, 사람 몫 항목, 확인 실행 포기 가운데 해당하는 것을 보인다. 수정 Goal이 있으면 그 Task로 이동하고, 없으면 항목 이름과 증거 폴더를 글로 보인다. 모두 통과하고 사람 몫이 없으면 행이 없다.
- **비용.** checker는 선택 역할이며 기본은 꺼짐이다. 끄면 요청도 run도 없다. 모델은 역할 설정에서 고르고, 사용량은 `/usage`의 `theora-check`에 보인다. run 한도는 다른 역할과 같은 `limits`이며 새 한도는 두지 않는다. 확인 run이 실패(interrupted 제외)하면 같은 요청을 한 번 더 열고, 두 번 실패하면 포기한다(retro slot과 같은 규칙).
- **Theora 자신의 정의.** 이 저장소의 `theora.check.json`은 `theora uicheck --serve {port}`로 fixture 콘솔을 띄운다. `run_allow`는 `node`(`{tmp}`에 쓴 CDP 조작 스크립트)와 `go run ./cmd/theora uicheck`다.

확인 방법:

- 리뷰 전 필수: 각 Task 단락의 테스트(§4). 설계자가 현재 main에서 아래 명령이 모두 exit 0임을 확인했다. 새 테스트 이름은 `[no tests to run]`, 기존 계약은 통과다.
  - `go test ./core/agent -run '^(TestRoleTools|TestRoleFiles|TestRoleInstructions|TestCompaction)$' -count=1`
  - `go test ./core/config -run '^TestRoleConfiguration$' -count=1`
  - `go test ./core/gate -run '^TestGateProcess$' -count=1`
  - `go test ./core/store -run '^(TestRunEvents|TestStoreOpen|TestGoalRegistration)$' -count=1`
  - `go test ./core/engine -run '^TestLandingCheck$' -count=1`
  - `go test ./cmd/theora -run '^(TestConsoleInbox|TestUICheck)$' -count=1`
  - `go test ./core/gitops -run '^TestOwnedWorktree$' -count=1`
- 전체 검사는 gate가 한다.
- 착륙 뒤 운영 관찰(운영자): 아래 운영자 단계. 증거는 `.theora/evidence/landing-check/`.

운영자 단계(착륙 뒤):

1. 설정의 역할 탭에서 `착륙 확인`(checker) 모델을 고른다. 고르지 않으면 이 기능은 꺼진 채다.
2. 다음 Goal 하나가 done이 된 뒤 받은편지함과 `.theora/evidence/<goal>/check-<run>/report.md`를 보고 판정이 화면과 맞는지 확인한다.
3. board-game의 `theora.check.json`은 board-game 프로젝트의 별도 Goal로 등록한다. 예: `run_allow`에 `["dotnet","build","game/BoardGame.sln"]`·`["godot","--headless","--path","game/godot"]`·`["godot","--path","game/godot"]`. headless 모드에서 `--screenshot`이 렌더링하는지는 그 Goal에서 정한다.

## 1. 부족한 것

1. 선택 역할 checker가 설정·실행 경로에 없다. retro가 지나는 경로는 다음과 같다.
   - 설정: `config.Roles.Retro`, `optionalRole`, `Roles.MarshalJSON`, `SaveRole`, `context.go` 역할 검증.
   - 엔진 연결: `cmd/theora/run.go`의 `runRoles`·contracts INFO → `engine.Roles.Retro`(`types.go`, 역할 이름 목록 포함).
   - 실행 모델: `stages.go`의 `agentModel`.
   - 인증: `provider.go`의 stage→provider 판정과 `authRole`.
   - 교체 대기: `rebuild.go`의 `readWorkersActive`·`waitingRuns`.
   - 콘솔: `consoleRoleLists`·`consoleRoleEntries`와 JS `roleNames`·`offRoles`·`roleOrder`·`roleTableOrder`·`roleNotes`.
2. 확인 역할의 계약·tool·제출 형식이 없다(`prepareSpec`의 역할 목록). run 중에 이미지를 볼 수 없다. 이미지는 첫 packet·round 메시지(`Spec.Images`·`RoundImages`)로만 들어가고, compaction(`compactionGroups`·`checkpointRequest`)은 이미지 메시지를 요약에 넘기지 못한다.
3. 오래 사는 서버를 창 없이 띄우고 엔진 수명에 묶을 수단이 없다. `gate.StartDesktop`은 stop만 돌려주고 조기 종료를 알리지 않는다. Windows의 `startProcess`는 `desktop` 값 하나로 창 표시와 `KILL_ON_JOB_CLOSE`를 함께 정한다.
4. store에 `check` stage가 없다. `schema.sql`·`runs_rebuild.go`의 `runsNextSQL` stage 목록, `checkRunStage`의 attempt 0 목록에 없다. gitops `maestroPath`는 detached `check` 경로를 거부한다. 완료 경로(`applyCompleted`·`completeGoalReview`)는 확인 요청을 남기지 않는다.
5. 확인 run을 여는 코드가 없다. 예약 Task, 요청 대기열, worktree, 정의 읽기, serve, 캡처(cmd/theora의 `uicheckCapture`만 있다), 결과·증거, reset이 모두 없다.
6. 실패를 수정 Goal로 만들 코드가 없다. 수정 Task packet에 확인 결과를 실을 자리가 없고, 받은편지함에 착륙 확인 행이 없다.
7. Theora 저장소에 확인 정의가 없고, uicheck fixture 콘솔을 띄워 둘 방법이 없다.

## 2. 설계

### 2.1 checker 설정·연결 (부족한 것 1)

- `roles.checker`는 retro와 같은 선택 역할이다(부모 maestro, 생략은 꺼짐).
- §1의 1에 적은 retro 경로의 모든 자리에 checker를 같은 방식으로 더한다. stage `check`의 provider·모델·인증 중단 역할은 checker다.
- 자리 찾기는 목록에 기대지 않는다. `config.Roles.Retro`·`engine.Roles.Retro` 필드 사용처와 역할 이름 `"retro"`·`'retro'` 리터럴을 Go·콘솔 JS에서 모두 찾아 따라간다. 위 목록은 현재 찾은 결과다.
- 콘솔 역할 이름은 `착륙 확인`, 설명은 `착륙 뒤 앱 확인 · 모델의 끄기를 선택하면 끄기`다(다섯 언어 표).

### 2.2 checker agent (부족한 것 2)

- `roles/checker/agent.md`는 일·판단 기준·제출 형식만 적는다(4,000 rune 하한). 정할 것은 다음과 같다.
  - 설계의 착륙 뒤 확인 항목(운영 관찰·운영자 단계·확인 방법 가운데 앱에서 볼 수 있는 것)을 고른다.
  - 수정 Goal이면 packet의 이전 실패 항목을 다시 본다.
  - 정의 명령과 `look`으로 확인한다.
  - 재현할 수 없는 항목은 `manual`이다.
  - 증거 없이 `pass`라고 하지 않는다.
  - 코드를 고치지 않는다.
- tool 안내는 retro처럼 코드 상수다. 하네스는 붙이지 않는다.
- tool:
  - `read_file`·`list_dir`: worktree와 `{tmp}`. `search`: 지금처럼 worktree만(`{tmp}` 예외는 search에 적용하지 않는다, §7.3).
  - `write_file`·`edit_file`·`delete_file`: `{tmp}`만. worktree 쓰기는 `tool_denied`다. implementer 전용인 `{tmp}` 예외를 checker에도 연다.
  - `run`: implementer와 같은 실행 경로. `Spec.RunAllow`에 정의의 `run_allow`를 넣는다.
  - `look{path?, url?, evidence?, width?, height?}`: 셋 중 정확히 하나.
  - `submit_check{items}`: 종료 tool.
- tool 노출·실행의 자리: 역할별 목록은 `toolSpecs`의 checker 분기와 `toolAvailable`, `look`은 `specTools`가 `Spec.Look`이 있는 run에만 덧붙인다(역할과 무관한 한 자리). 종료는 `dispatchTerminal`의 checker 분기, 실행은 `executeToolObserved`, `{tmp}` 판정은 `paths.go`의 implementer 전용 검사를 implementer·checker로 넓히고, checker의 worktree 쓰기 거부는 같은 쓰기 경로에서 한다.
- `look`은 엔진 콜백 `Spec.Look`이 처리한다.
  - path는 worktree·`{tmp}` 경로 문법을 따르는 PNG·JPEG다.
  - url은 이 run의 serve 주소와 같은 origin만 받는다.
  - path·url이면 엔진이 파일을 복사하거나 캡처해 증거 폴더에 `look-<n>.<ext>`로 두고 `codex.Image`를 돌려준다.
  - evidence는 연결된 확인 run 증거 폴더의 이미지 이름이다. checker는 자기 run의 것을, 수정 Goal의 implementer·reviewer는 연결된 확인 run의 것을 받는다. 이름은 그 폴더에 실제로 있는 `look-<n>.<ext>`만 받으며 경로 문법은 받지 않는다. 그래서 한 번 본 화면은 같은 바이트로 다시 볼 수 있고, 파일 tool의 `.theora` 경계는 그대로다.
  - 이미지 검사는 §20.2 첨부 이미지 규칙(5 MiB, 가로·세로 2,000 이하, MIME 일치)을 재사용한다.
- **이미지는 전달될 때까지 보호하고, 전달된 뒤에는 이름만 남긴다.** 루프는 `look` 결과(`look-<n>.png`) 뒤에 `Images`를 가진 user message를 하나 덧붙인다.
  - 이 항목은 다음 본 응답이 성공할 때까지 compaction에서 현재 지시와 같이 보호한다(`protectCompactionGroups`). 그래서 창 부족 compaction(`compactToWindow`)이 그 요청 전에 일어나도 이미지는 그 요청에 실린다.
  - 본 응답이 성공하면 그 항목의 `Images`를 비우고 글을 `look-<n>.png을 보였다. 다시 보려면 look{evidence}를 부른다`로 바꾼다.
  - 그래서 그 뒤의 compaction·checkpoint·입력 문자 셈은 지금 그대로 맞고, 대화가 길어져도 이미지가 창을 채우지 않는다. 다시 볼 때는 같은 파일을 evidence로 부른다.
  - provider codec은 바꾸지 않는다. 엔진 notice가 이미 tool 결과 뒤에 user message를 덧붙이고, Messages codec(`toolResultsFirst`)·Chat Completions codec(`completionToolsFirst`)·Responses codec이 그 순서를 처리한다.
- `submit_check.items`는 0–20개다. 각 항목은 `item`(1–200자), `result`(pass|fail|manual), `reason`(1–600자), `evidence`(이번 run에서 `look`이 만든 이름만)다. 형식이 틀리면 tool_error를 돌려주고 run을 계속한다(retro `CheckCards`와 같은 방식). 결과는 `Result.Check`다.

### 2.3 serve 실행 (부족한 것 3)

- `gate.Start(ctx, dir, argv, env, out) (*Background, error)`를 둔다.
  - `Background.Done()`은 프로세스 종료를 알리는 채널, `Background.Stop()`은 tree 종료다.
  - Stop이 끝낸 프로세스의 exit 오류는 오류가 아니다. terminate·release 실패만 오류다. 두 번째 Stop은 아무것도 하지 않는다.
  - Windows `startProcess`의 `desktop` 값을 창 표시와 Job 수명 두 옵션으로 나눈다. `StartDesktop`은 지금처럼 창 표시·Job 수명 둘 다, `Start`는 창 없이 Job 수명(`KILL_ON_JOB_CLOSE`)만 쓴다.
  - Windows에서는 엔진 프로세스가 비정상 종료해도 Job handle이 닫히면서 `go run`의 자손까지 끝난다. Unix는 지금 gate 명령과 같은 process group이며 Stop이 그룹을 끝낸다.
  - Unix에서 엔진이 강제 종료되면 그룹이 남을 수 있다. 이것은 gate 명령(`go test` 등)에도 이미 있는 엔진 전체의 프로세스 소유 경계이며, 이 Goal은 그 경계를 넓히거나 바꾸지 않는다. 다음 확인 run은 새 빈 포트를 고르므로 남은 서버가 확인을 막지 않는다. Unix 강제 종료 뒤 정리를 gate 자식과 함께 바꾸는 일은 별도 엔진 Goal의 범위다.
  - cwd·환경(gate 자식과 같은 허용 환경)·출력은 호출자가 정한다.

### 2.4 요청·store (부족한 것 4)

- **요청.** 완료 경로 두 곳이 같은 함수 `e.requestCheck(ctx, task, run, head)`를 완료 저장 직전에 부른다. `applyCompleted`는 merge 결과 저장 뒤·`transition` 전, `completeGoalReview`는 `CompleteReviewedTask` 전이다.
  - 조건: 그 Task 말고 남은 미완료 Task가 없다, `roles.checker` 설정, 병합 head에 `theora.check.json`(gate 정의를 읽는 `Git.FileAt`과 같은 읽기, `gitops.ErrFileNotFound`만 없음), Goal `design`이 비어 있지 않거나 수정 Goal이다.
  - 조건이 맞으면 완료 run에 `{"landing_check_request": "<goal>"}` note를 쓴다. 맞지 않으면 INFO `landing check: none <goal> <이유>`를 남긴다.
  - 같은 Goal의 요청이 이미 있으면 쓰지 않는다.
- **store.**
  - stage `check`를 `schema.sql`·`runsNextSQL`의 stage 목록과 `checkRunStage`의 attempt 0 목록에 더한다. 기존 DB는 `rebuildRuns`가 옮긴다.
  - `PendingChecks`는 요청 note 가운데 Goal이 done이고 소비되지 않은 것을 요청 순서로 돌려준다. 소비 조건은 그 요청을 가리키는 check run이 succeeded이거나, interrupted가 아닌 failed가 둘이다.
  - `StartCheckRun`은 예약 Goal·Task `theora-check/check`가 없으면 만들고(`reservedGoals`에 더함, 번호는 AddGoal과 같은 방식) run을 연다. 이 둘이 한 transaction이다. 예약 행을 열 때(open) 만들지 않으므로 새 DB의 사람 첫 번호는 그대로 5다.
- gitops `maestroPath`가 `check` detached worktree를 받는다.

### 2.5 확인 run (부족한 것 5)

- **startCheck**는 `startAncillary`의 retro 다음에 둔다. 조건은 retro와 같다(`roles.checker`, 진행 중 check 없음, `canStart`, `ctl.ancillary()`).
  1. `StartCheckRun`으로 run을 연다.
  2. `{"landing_check": "<goal>", "request": <요청 사건 seq>}` note를 먼저 쓴다.
  3. 배경 job으로 runCheck를 시작한다.
- **runCheck**는 다음 순서로 진행한다.
  1. worktree를 다시 만든다(retro와 같다).
  2. 정의를 읽는다.
  3. serve가 있으면 빈 포트로 `{port}`를 바꾸고 `gate.Start`로 띄운다. 출력은 `serve.log`에 쓴다.
  4. url이 HTTP로 응답할 때까지 기다린다. 앞의 "앱이 뜨지 않으면" 경우에는 엔진이 만든 `fail` 결과로 넘어간다.
  5. `checkPacket`을 만든다. Goal 등록 JSON, Goal 설계, 각 Task의 병합 commit, 정의(`run_allow`·serve URL), 수정 Goal이면 원 Goal 설계와 이전 확인의 실패 항목을 담는다.
  6. `agent.Run`을 돌린다.
  7. serve를 Stop하고 worktree를 지운다.
  8. 결과 `{goal, items}`를 run result로 저장하고, 성공이면 `report.md`를 쓴다.
- **캡처 주입.** `Deps.Screenshot func(ctx, url, png string, width, height int) error`를 둔다. cmd/theora `run.go`가 `uicheckBrowser`·`uicheckCapture`로 채운다. nil이거나 브라우저가 없으면 url `look`이 tool_error다.
- **reset**은 `resetRetro`처럼 처리한다. running check run은 interrupted, worktree는 정리, succeeded run의 report는 다시 쓴다. serve 프로세스는 엔진과 함께 끝났다(2.3).
- 교체 대기(`readWorkersActive`·`waitingRuns`)에 check job을 더한다.

### 2.6 수정 Goal·packet·받은편지함 (부족한 것 6)

- **registerFix.** runCheck가 성공한 뒤, 그리고 reset이 succeeded run을 다시 볼 때 부른다. 결과에 `fail`이 있고 확인한 Goal이 수정 Goal이 아니면 store `AddCheckFix(ctx, checkRun, goal, tasks)`를 부른다. 이 함수의 한 transaction은 다음과 같다.
  1. check run에 `fix_goal` note가 이미 있으면 아무것도 하지 않는다.
  2. 없으면 Goal과 Task를 AddGoal의 공통 Task 삽입으로 넣는다.
  3. 그 Goal 범위 start 선택을 SelectExecution과 같은 규칙으로 저장한다. 현재 generation을 그 transaction 안에서 올린다.
  4. check run에 `{"fix_goal": "<id>"}` note를 쓴다.
  - 그래서 등록·선택·연결은 함께 남거나 함께 없고, 재기동이 사용자의 종료를 덮어 다시 시작하지 않는다.
  - id가 이미 다른 Goal의 것이면(연결 note 없음) 등록하지 않고 받은편지함에 `수정 Goal을 등록하지 못했습니다`를 보인다.
  - 수정 Goal인지는 그 Goal id를 가리키는 `fix_goal` note가 있는지로 판정한다.
- **수정 Goal의 내용.** 고정 문구는 작성 시점 언어의 `lang.Text`다.
  - id `check-<run>`, title `착륙 확인 실패를 고친다`, summary는 원 Goal id·제목.
  - spec: `docs/design/<원 id>.md`와 원 Task spec을 지키며 착륙 확인 run <run>의 실패 항목을 고친다, 실패 항목은 packet의 `# Landing check`에 있다, 전체 검사는 gate가 한다.
  - Task `fix` 하나: title `<원 Goal 제목> 착륙 확인 실패를 고친다`, spec은 위와 같은 참조, allowed·touches는 goal-review Task를 만드는 graph 함수가 계산하는 원 Goal의 합집합이다.
  - spec에 항목을 복사하지 않으므로 등록 상한(spec 64 KiB 등)과 무관하다.
- **packet.** Goal이 수정 Goal이면 implementer·reviewer spec 조립(`agentSpecWith`, head sync 안내를 packet에 넣는 같은 자리)이 연결된 check run의 결과를 `# Landing check`(항목·판정·이유·증거 이름)로 싣고, 그 run에 evidence 전용 `Spec.Look`을 준다. 이미지는 packet에 미리 싣지 않는다. 역할이 필요한 증거를 이름으로 `look`해 본다. 그래서 증거 수·크기와 무관하게 모든 실패 증거를 같은 방식으로 볼 수 있고, packet 상한 규칙을 따로 두지 않는다.
- **받은편지함.** `kind: landing_check` 행은 Goal마다 소비된 마지막 확인 하나로 만든다. key는 `landing-check:<goal>:<run>`, title은 Goal 제목이다.
  - text는 해당하는 것을 `·`로 잇는다.
    - `실패 n개 · 수정 Goal <번호>를 등록했습니다`
    - `다시 실패 n개 · 직접 확인이 필요합니다`
    - `수정 Goal을 등록하지 못했습니다`
    - `직접 볼 것: <항목 이름 최대 3개>(외 n개)`
    - `착륙 확인을 실행하지 못했습니다: <오류 첫 줄>`
  - 뒤에 증거 폴더 경로를 붙인다.
  - 수정 Goal이 있으면 행에 그 Goal·Task를 실어 기존 Task 상세 이동을 쓴다. 없으면 이동 없는 행이다.
  - 모두 통과하고 사람 몫이 없으면 행이 없다. 감추기는 기존 dismiss다. JS 종류 이름은 `착륙 확인`이다.

### 2.7 Theora 정의 (부족한 것 7)

- `theora uicheck --serve <port>`: uicheck와 같은 홈 격리·fixture로 콘솔을 `127.0.0.1:<port>`에 띄우고, 판정 없이 종료 신호까지 산다. 다른 uicheck 플래그와 함께 쓰면 exit 2다.
- 루트 `theora.check.json`:

  ```json
  {"run_allow": [["node"], ["go", "run", "./cmd/theora", "uicheck"]], "serve": {"argv": ["go", "run", "./cmd/theora", "uicheck", "--serve", "{port}"], "url": "http://127.0.0.1:{port}/"}}
  ```

### 2.8 DESIGN

- §1.1 역할 목록에 checker를 더한다.
- §12.10 Checker를 새로 쓴다(2.2·2.4–2.6의 규칙과 정의 형식).
- §7.3 tool 표에 checker와 `look`(수정 Goal의 implementer·reviewer는 evidence만)·`submit_check`, `{tmp}` 쓰기 예외를 더하고, §7.5에 이미지 전달 보호·전달 뒤 이름 규칙을 적는다.
- §6에 `gate.Start`를 적는다.
- §5 stage 목록에 `check`를 더한다.
- §9에 `check` worktree를 적는다.
- §11 선택 역할에 roles.checker를 더한다.
- §10.1에 예약 Goal(확인 run이 처음 만든다)과 `uicheck --serve`를 적는다.
- §14.2에 `--serve`를 적는다.
- §19.2에 `landing_check` 행을 더한다.
- TESTS.md는 각 Task 단락의 계약 문장을 갱신한다.

## 3. 하지 않는 것

- Telegram 전송은 이번 범위가 아니다. 받은편지함만 쓴다.
- 확인을 merge 조건으로 쓰지 않는다. 착륙 뒤에만 하며 gate·리뷰를 대신하지 않는다.
- 콘솔에 확인 run 로그·증거 화면을 새로 만들지 않는다. 증거는 폴더에, 요약은 받은편지함에 있다.
- 데스크톱 창 조작 tool은 두지 않는다. 정의가 허용한 명령(`node` CDP 스크립트, 게임 캡처 인자)으로 하고, 못 하는 항목은 `manual`이다.
- 확인 명령에 OS sandbox·홈 격리를 두지 않는다(§13.1, gate·implementer `run`과 같은 신뢰 경계).
- 기능이 들어오기 전에 done이 된 Goal은 소급해 확인하지 않는다.
- board-game 정의 파일은 이 Goal이 만들지 않는다(운영자 단계 3).

## 4. Task

경로 산출 방법: Task마다 바꾸거나 새로 만드는 함수·타입·필드·목록을 적었다. 각각을 `git grep origin/main`으로 끝까지 따라가 나온 파일을 모두 넣었다. 따라간 대상은 호출자, 같은 값을 나열하는 다른 자리('retro' 역할·stage 목록), 검증 경계(top-level Test 파일, 계약 표, packet 조립, store 함수)다. Task 경계는 "계약 하나와 그 소비자 전부는 한 Task"다. 계약 변경으로 깨지는 기존 테스트의 준비 부분은 같은 디렉터리면 DESIGN §3.5가 덮고, 다른 디렉터리는 위 추적으로 찾아 넣었다.

### checker-role

계약: 선택 역할 `checker`가 있다. 설정에서 고르고 끌 수 있으며, 엔진의 역할·모델·인증·계약 출처로 이어지고, agent는 checker run을 계약·tool·`submit_check`로 끝낸다.

소비자 전부가 이 Task에 있다.

- 설정 저장·검증.
- `runRoles`·contracts INFO·`ContractSources`.
- `agentModel`, `authRole`.
- 콘솔 역할 표·이름.
- `prepareSpec`·`toolGuidance`·`finishTools`·`dispatchTerminal`.
- `toolSpecs`·`toolAvailable`.
- `{tmp}` 판정과 worktree 쓰기 거부.
- `roles/checker/agent.md`.

`ContractSources`가 checker 계약 파일을 요구하므로 계약 파일도 같은 Task에 둔다.

부족한 것 1과 2의 역할 부분. 변경 허용 경로:

- `core/config/config.go`
- `core/config/roles.go`
- `core/config/context.go`
- `core/config/role_contract_test.go`
- `core/config/files_contract_test.go`
- `core/config/settings_contract_test.go`
- `core/engine/types.go`
- `core/engine/stages.go`
- `core/engine/provider.go`
- `cmd/theora/run.go`
- `cmd/theora/run_contract_test.go`
- `cmd/theora/console_roles.go`
- `cmd/theora/console_write_contract_test.go`
- `cmd/theora/console_account_roles_test.mjs`
- `cmd/theora/console_account_setup.mjs`
- `cmd/theora/console/views.js.d/12-names.js`
- `cmd/theora/console/views.js.d/30-models.js`
- `cmd/theora/console/views.js.d/32-roles.js`
- `core/lang/en/board.json`
- `core/lang/ja/board.json`
- `core/lang/zh-Hans/board.json`
- `core/lang/zh-Hant/board.json`
- `core/lang/en/settings.json`
- `core/lang/ja/settings.json`
- `core/lang/zh-Hans/settings.json`
- `core/lang/zh-Hant/settings.json`
- `core/agent/loop.go`
- `core/agent/types.go`
- `core/agent/schema.go`
- `core/agent/paths.go`
- `core/agent/tools.go`
- `core/agent/check.go`
- `core/agent/contract_role_tools_test.go`
- `core/agent/contract_role_files_test.go`
- `core/agent/contract_role_instructions_test.go`
- `core/agent/contract_run_temporary_paths_test.go`
- `roles/checker/agent.md`
- `docs/core/design/01-scope.md`
- `docs/core/design/07-agent.md`
- `docs/core/design/11-config.md`
- `docs/core/design/12-roles.md`
- `docs/core/TESTS.md`

읽을 절: DESIGN §7.3, §7.7, §8, §11.2, §12.1, §12.8, §18.9.

완료 조건:

- `TestRoleConfiguration`: 다음을 확인한다.
  - roles.checker 생략은 꺼짐이다.
  - 부분 지정은 maestro를 상속한다.
  - 빈 provider는 거부한다.
  - `SaveRole`로 저장하고 끈다.
  - `runRoles`가 engine `Roles.Checker`로 옮긴다.
- `TestRoleTools`: checker tool 집합을 확인한다.
  - `read_file`·`list_dir`는 `{tmp}`를 받고, `search`는 worktree만 받는다.
  - worktree 쓰기는 거부되고 `{tmp}` 쓰기는 허용된다.
  - `run`은 정의 접두만 받는다.
  - `submit_check`는 형식 오류를 거절하고 정상 종료한다.
- `TestRoleFiles`·`TestRoleInstructions`: 계약 길이·판정 규칙, 하네스 없음, tool 안내 상수.
- 콘솔 역할 표의 기존 JS 테스트가 새 행을 포함해 통과한다.

생산 코드는 약 200줄로 본다.

### look-tool

계약: `Spec.Look`이 있는 run은 `look`으로 이미지를 한 번 보고, 같은 이미지를 이름으로 다시 본다.

소비자 전부가 이 Task에 있다.

- `specTools`의 노출.
- `executeToolObserved`의 실행.
- 루프의 이미지 message 덧붙이기와 전달 뒤 글로 바꾸기.
- `protectCompactionGroups`.
- `roles/tools.md`의 implementer·reviewer 안내.

부족한 것 2의 이미지 부분. 변경 허용 경로:

- `core/agent/types.go`
- `core/agent/maestro.go`
- `core/agent/tools.go`
- `core/agent/loop.go`
- `core/agent/compaction.go`
- `core/agent/look.go`
- `core/agent/contract_role_tools_test.go`
- `core/agent/contract_compaction_test.go`
- `roles/tools.md`
- `docs/core/design/07-agent.md`
- `docs/core/TESTS.md`

읽을 절: DESIGN §7.2, §7.3, §7.5, §20.2.

완료 조건:

- `TestRoleTools`: 다음을 확인한다.
  - `Spec.Look`이 없으면 tool이 없다.
  - path·url·evidence 중 하나만 받는다.
  - `look` 직후 요청에는 이미지 user message가 tool 결과 뒤에 있고, 본 응답이 성공하면 글로 바뀐다.
  - evidence는 콜백이 돌려준 같은 바이트를 다시 싣는다.
- `TestCompaction`: look 뒤 다음 요청 전에 창 부족 compaction이 일어나도 그 요청에 같은 이미지가 있다. 본 응답 뒤의 compaction 요청에는 이미지가 없다.

생산 코드는 약 120줄로 본다.

### check-start

계약: `gate.Start`는 창 없는 배경 프로세스 tree를 소유하고 끝낸다. 소비자 `StartDesktop`(옵션 분리)도 같은 Task에 있다.

부족한 것 3. 변경 허용 경로:

- `core/gate/gate.go`
- `core/gate/process_windows.go`
- `core/gate/process_unix.go`
- `core/gate/process_test.go`
- `docs/core/design/06-gate.md`
- `docs/core/TESTS.md`

읽을 절: DESIGN §3.2, §6.1, §6.6.

완료 조건: `TestGateProcess`에 다음 행을 더한다.

- `Start`의 cwd·환경·출력.
- 조기 종료를 Done으로 알린다.
- Stop이 손자까지 끝내고, 자기가 끝낸 exit를 오류로 내지 않는다.
- 두 번째 Stop은 아무것도 하지 않는다.
- Windows에서 소유 Job handle을 닫으면 손자까지 끝난다.
- `StartDesktop`의 기존 행은 그대로 통과한다.

생산 코드는 약 70줄로 본다.

### check-request

계약은 둘이다.

- **stage `check`가 있다.** 소비자는 stage 'retro'를 나열하는 모든 자리다. `schema.sql`·`runsNextSQL`의 CHECK, `checkRunStage`, `console.go`의 보조 stage 제외, `console_execution_view.go`의 보조 stage, `provider.go`의 stage→역할, JS `stageNames`와 그 다섯 언어 표, `maestroPath`의 detached 이름.
- **완료 전에 확인 요청이 남는다.** 소비자는 두 완료 경로(`applyCompleted`·`completeGoalReview`)와 대기열 `PendingChecks`·수정 Goal 판정이다.

부족한 것 4. deps: `checker-role`. 변경 허용 경로:

- `core/store/schema.sql`
- `core/store/runs.go`
- `core/store/runs_rebuild.go`
- `core/store/console.go`
- `core/store/check.go`
- `core/store/contract_store_open_test.go`
- `core/store/contract_run_events_test.go`
- `core/gitops/maestro.go`
- `core/gitops/smoke_test.go`
- `core/engine/check.go`
- `core/engine/scheduler.go`
- `core/engine/goal_review.go`
- `core/engine/provider.go`
- `core/engine/contracts_test.go`
- `core/engine/contract_landing_check_test.go`
- `cmd/theora/console_execution_view.go`
- `cmd/theora/console/views.js.d/12-names.js`
- `core/lang/en/board.json`
- `core/lang/ja/board.json`
- `core/lang/zh-Hans/board.json`
- `core/lang/zh-Hant/board.json`
- `docs/core/design/04-execution.md`
- `docs/core/design/05-storage.md`
- `docs/core/design/09-git.md`
- `docs/core/TESTS.md`

읽을 절: DESIGN §4.3-6, §4.9, §5, §9.3, §12.8.

완료 조건:

- `TestRunEvents`: `check` stage가 attempt 0으로 시작한다.
- `TestStoreOpen`: `check`가 없는 옛 runs 표를 rebuild한다.
- `TestOwnedWorktree`: 빈 branch로 `check` detached worktree를 만든다.
- `TestLandingCheck`(core/engine, 새 계약): 계약 문장은 `LandingCheck — 착륙 확인 요청이 있는 done Goal을 정의의 앱으로 확인해 증거와 결과를 남기고, 실패를 한 번만 수정 Goal로 등록·시작하며, 정의·설계가 없거나 역할이 꺼지면 요청하지 않고 두 번 실패하면 포기한다 — DESIGN §12.10`이다. 표는 `contract_landing_check_test.go`가 소유하고, top-level 함수는 다른 계약처럼 `contracts_test.go`에 둔다. 이 Task가 더하는 행은 다음과 같다.
  - 단일 Task Goal의 merge와 Goal review PASS 두 경로에서 완료 전에 요청이 생긴다.
  - 정의·설계·역할 중 하나라도 없으면 요청이 없다.
  - 요청을 저장한 뒤 완료 전에 끊기면, 완료 뒤 대기열에 나온다.
  - 이미 done인 Goal에는 요청이 없다.

생산 코드는 약 120줄로 본다.

### check-run

계약: 대기 요청 하나마다 확인 run 하나가 앱을 띄우고, checker로 판정하고, 증거와 결과를 남긴다.

소비자 전부가 이 Task에 있다.

- `StartCheckRun`(예약 행 생성)과 `reservedGoals`.
- `startAncillary`.
- `runCheck`·`checkPacket`.
- `Deps.Screenshot`과 그 주입(`run.go`).
- reset(`resetRetro` 옆).
- 교체 대기(`readWorkersActive`·`waitingRuns`).
- checker run의 `# Language`(RoleLanguage 계약).

부족한 것 5. deps: `checker-role`, `look-tool`, `check-start`, `check-request`. 변경 허용 경로:

- `core/store/check.go`
- `core/store/design_chats.go`
- `core/store/contract_run_events_test.go`
- `core/engine/check.go`
- `core/engine/check_packet.go`
- `core/engine/scheduler.go`
- `core/engine/reset.go`
- `core/engine/rebuild.go`
- `core/engine/types.go`
- `core/engine/contract_landing_check_test.go`
- `core/engine/role_language_contract_test.go`
- `core/engine/fake_git_test.go`
- `cmd/theora/run.go`
- `docs/core/design/10-cli.md`
- `docs/core/design/12-roles.md`
- `docs/core/design/15-engine.md`
- `docs/core/TESTS.md`

읽을 절: DESIGN §4.4, §4.5, §6.1, §10.1, §12.8, §12.10, §15.2, §15.4.

완료 조건:

- `TestRunEvents`: `StartCheckRun`이 예약 행과 run을 한 transaction으로 만들고, 다시 불러도 행을 늘리지 않는다.
- `TestLandingCheck`에 다음 행을 더한다.
  - 요청 하나에 run 하나가 열리고, 예약 Task는 처음 그때 생긴다.
  - serve가 응답한 뒤 checker가 checker 모델로 시작하고, 끝나면 serve가 멈춘다.
  - serve 조기 종료·정의 오류는 checker 없이 `앱 시작` fail 결과가 된다.
  - `look` 이미지와 `report.md`가 증거 폴더에 남는다.
  - failed가 두 번이면 포기하고, interrupted는 세지 않는다.
  - checker의 provider 거절은 checker 역할로 인증 중단을 기록한다(`authRole`).
  - 재기동하면 running이 interrupted로 바뀌고 report를 다시 쓰며, check job이 교체 대기에 든다.
- `TestRoleLanguage`: checker 요청이 `# Language`를 받는다.

생산 코드는 약 260줄로 본다.

### check-fix

계약: fail 결과는 수정 Goal 하나를 원자적으로 등록·선택한다. 수정 Task의 역할은 그 결과와 증거를 보고, 사람에게는 받은편지함으로 알린다.

소비자 전부가 이 Task에 있다.

- `AddCheckFix`(AddGoal 공통 삽입과 SelectExecution 규칙).
- `registerFix`와 reset의 재호출.
- `agentSpecWith`의 `# Landing check`와 evidence 전용 `Spec.Look`.
- 받은편지함 행, JS 종류 이름, 다섯 언어 표.

부족한 것 6. deps: `check-run`. 변경 허용 경로:

- `core/store/check.go`
- `core/store/tasks.go`
- `core/store/execution.go`
- `core/store/contract_goal_registration_test.go`
- `core/engine/check.go`
- `core/engine/check_fix.go`
- `core/engine/stages.go`
- `core/engine/reset.go`
- `core/engine/contract_landing_check_test.go`
- `cmd/theora/console_inbox.go`
- `cmd/theora/console_landing_check.go`
- `cmd/theora/console_inbox_contract_test.go`
- `cmd/theora/contracts_test.go`
- `cmd/theora/console_route_inbox_test.mjs`
- `cmd/theora/console/console.js.d/24-inbox.js`
- `core/lang/en/notice.json`
- `core/lang/ja/notice.json`
- `core/lang/zh-Hans/notice.json`
- `core/lang/zh-Hant/notice.json`
- `core/lang/en/board.json`
- `core/lang/ja/board.json`
- `core/lang/zh-Hans/board.json`
- `core/lang/zh-Hant/board.json`
- `docs/core/design/12-roles.md`
- `docs/core/design/19-notify.md`
- `docs/core/TESTS.md`

읽을 절: DESIGN §4.9, §4.10 계약 1, §7.7, §10.3, §12.10, §19.2, §19.3, §20.2.

완료 조건:

- `TestGoalRegistration`: `AddCheckFix`가 등록·선택·연결 note를 한 transaction으로 쓴다. 연결이 이미 있으면 아무것도 하지 않는다. id가 충돌하면 부분 행이 남지 않는다.
- `TestLandingCheck`에 다음 행을 더한다.
  - fail이면 `check-<run>`이 `GoalReviewPaths` 합집합 경로로 등록·선택된다.
  - 등록 뒤 재기동하거나 사용자가 종료한 뒤에도, reset이 다시 선택하지 않는다.
  - 같은 id의 무관한 Goal이 있으면 등록하지 않는다.
  - 수정 Task의 implementer·reviewer packet에 `# Landing check`가 있고, 그 run의 `look{evidence}`가 연결된 run의 증거를 돌려준다.
  - 수정 Goal의 확인이 다시 실패하면 새 수정 Goal이 없다.
  - 모두 pass면 등록이 없다.
- `TestConsoleInbox`: 경우별 행의 유무와 글, 수정 Goal 행의 Task 이동 필드, 같은 key의 dismiss.

생산 코드는 약 230줄로 본다.

### check-console

계약: `uicheck --serve`와 이 저장소의 정의. 소비자는 플래그 검증(`main.go`)과 check-run의 정의 읽기다.

부족한 것 7. deps: `check-run`. 변경 허용 경로:

- `theora.check.json`
- `cmd/theora/uicheck.go`
- `cmd/theora/main.go`
- `cmd/theora/uicheck_contract_test.go`
- `docs/core/design/10-cli.md`
- `docs/core/design/14-checks.md`
- `docs/core/TESTS.md`

읽을 절: DESIGN §10.1, §12.10, §14.2.

완료 조건: `TestUICheck`에 다음 행을 더한다.

- `--serve <port>`가 판정 요청 없이 fixture 콘솔을 그 포트에 띄우고, 종료 신호에 끝난다.
- 다른 플래그와 함께 쓰면 exit 2다.
- 루트 `theora.check.json`이 정의 검증을 통과한다.

생산 코드는 약 50줄로 본다.
