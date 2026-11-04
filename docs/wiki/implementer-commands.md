---
description: 구현자 run의 run 도구가 허용 목록·사람 승인 없이 argv를 실행하는 구조, 고정 거부 정책, 좁은 go test만 허용하는 구현자 정책, POSIX 파일 명령 안내, 무출력 한도, 제거된 승인 경로
---

# 구현 명령 자유 실행

구현자·위임 lane·비교 구현 run의 `run` 도구는 `tools.run_allow` 대조나 Task 명령 승인 없이 argv를 실행한다. 대신 엔진은 Git 상태를 직접 바꾸는 호출만 예방하고, 출력이 오래 없는 명령을 끝낸다. 설계는 `docs/design/free-commands.md`(Goal `free-commands`), 정본은 `docs/core/design/06-gate.md`·`07-agent.md`·`11-config.md`·`13-security.md`다. 이 경계가 만들었던 기대 Git 상태 검증·저널은 이후 지워졌고, 지금의 worktree 확인은 [[task-git-state]]에 있다.

## 무엇을 하고 무엇을 하지 않는가

- **하는 것**: 일반 argv 실행, 직접 위험한 `gh`·`theora`·Git 하위 명령의 사전 거부와 대안 안내, 무출력 시간 종료, 구현 명령 전용 환경 축소. 자기 Task worktree의 기대 Git 상태를 기록·대조하는 검증은 지워졌다.
- **하지 않기로 한 것**: sandbox, 스크립트·별칭 내부 호출 추적, 원격 쓰기 차단 보장, 공유 ref 변화의 행위자 추정과 자동 원복. 정상 스크립트의 named remote SSH·로컬 bare push를 놓칠 수 있음을 설계가 수용했다. 보호는 사고 예방이지 악의적 우회 방어가 아니다 ([[project-overview]]의 신뢰 경계).
- **그대로 둔 것**: 설계 대화의 PC 명령 승인(비서), 착륙 확인의 별도 명령 허용 목록 `run_allow`([[mcp-and-landing-check]]). attempt 횟수 상한은 현재 없고 소진 실패는 재시도 뒤 분할로 이어진다 ([[fresh-attempt]]). 역할 전체의 토큰·누적 실행 시간 한도는 없다 ([[roles-and-agent-loop]]).

## run 도구 경로

`core/agent/task_command.go`의 `runTool`이 역할로 갈린다.

| 역할 | 정책 | 수명 |
| --- | --- | --- |
| checker | `argvAllowed(argv, spec.RunAllow)` 접두 대조, 불일치는 `tool_denied` | 총시간 `Limits.RunTimeout`(없으면 15분) |
| 그 밖의 run 사용 역할(구현자 계열) | `TaskCommandPolicy` | `IdleTimeout = spec.RunIdleTimeout`(0이면 30분), 총시간 없음, `Clock`·`TaskEnv` 지정 |

`{tmp}`는 인자 검증 뒤 `expandTempArgs`가 확장하고, 확장된 argv를 정책에 보낸 뒤 기존 `runCommandTool`·`commandExecutor`로 실행한다.

### 구현자 run의 `go test` 정책 (`run-test-policy`)

구현자(`spec.Role == "implementer"`, 위임 lane 포함)의 `run`은 `go test`와 `go -C <dir> test`를 **좋은 형태로만** 실행한다. `implementerTestPolicy`(`core/agent/task_command.go`)가 `TaskCommandPolicy` 뒤에서 부른다. 이유는 전체·반복 테스트를 구현자가 반복하지 않게 하고, 그것이 필요하면 Task `checks`로 두어 엔진이 review 단계에서 실행하게 하려는 것이다 ([[gate-reuse-and-task-checks]]).

- **허용.** `-run`이 비어 있지 않은 값으로 정확히 한 번, 패키지는 생략하거나 한 덩어리로만(`...` 금지, 플래그 뒤 패키지 재등장 금지), 플래그는 값을 받는 `-run`·`-timeout`(분리형·`=`형)과 값 없는 단독 `-v`·`-race`·`-short`·`-failfast`·`-json`(`-name`·`--name`)뿐이다. 전역 `-C`는 첫 인자일 때만(`-C <dir>`·`-C=<dir>`·`--C`) 건너뛴다.
- **거부.** `-count`·`-test.*`·`-args`·`--` 등 나머지 플래그, 불리언 플래그의 `=true`·`=false`, `-run` 없음·빈 값·중복. 거부는 허용 형태를 적은 `tool_error:`로 돌아오고 `denied`는 false라 누적 권한 거부로 세지 않는다. `-run` 패턴의 의미는 따지지 않는다(`-run=...`도 허용).
- **적용 범위.** 공유 `TaskCommandPolicy`는 바뀔 것이 없고 비서·checker·후보 검사·submit 2a 검사·gate는 이 제한을 받지 않는다. 그래서 후보 검사와 gate는 전체·반복 테스트를 여전히 돌릴 수 있다. 역할 계약(`roles/implementer/agent.md`·`tools.md`·스킬)도 같은 내용을 안내한다.
- **검사.** `core/agent/contract_run_tool_test.go`의 `checkRunGoTestPolicy`가 허용·거부 표를 일반 구현자와 lane 둘 다에서 보고, `checkGoTestOtherCallers`가 checker가 `go test ./... -count=100`을 여전히 실행함을 본다. 이 위키는 테스트를 실행하지 않았다.

### POSIX 파일 명령은 파일 도구로 안내한다 (`run-file-tools`)

이 호스트의 `run` PATH에는 grep·ls·cat·sed·bash 같은 POSIX 도구가 없다(rg는 있다). 모델이 이 명령을 `run`에 넣고 실행 실패를 겪은 뒤에야 알게 하지 않으려고, 구현자 역할의 `runTool`은 실행 전에 `runFileToolHint`(`core/agent/task_command.go`)로 이름을 대조해 대신 쓸 도구를 `tool_error:`로 알려 준다. 설계는 `docs/design/run-file-tools.md`(Goal `run-file-tools`)이며 이 파일은 저장소에서 읽지 못했으므로 아래는 코드와 테스트에서 확인한 내용이다.

| 실행 파일 이름 | 안내 |
| --- | --- |
| `grep`, `awk` | `search`(Go 정규식, path·glob 지정) |
| `cat`, `head`, `tail`, `sed` | `read_file`(offset·limit, 여러 파일은 paths) |
| `ls` | `list_dir` |
| `wc` | `read_file` 머리의 전체 줄 수 |
| `bash`, `sh` | POSIX 셸이 없으니 실행할 프로그램과 인자를 argv로 바로 넘김 |
| `pwd` | 경로는 worktree 기준 상대 경로 |

- **판정**: `taskCommandName`을 거쳐 소문자로 보고 `.exe`를 뗀 이름이라 `GREP`, `cat.exe`, `LS.EXE`도 같은 안내를 받는다. 경로 구분자(`/`·`\`)가 들어 있는 실행 파일(`./tools/grep.exe`, `/tools/cat`, `{tmp}/bash.exe`)과 표에 없는 이름(`find`, `cp`, `go`, `rg`, `node`, `powershell`, `cmd`)은 안내 없이 평소처럼 실행된다. 이 판정은 PATH를 실제로 조회하지 않는 이름 표다.
- **자리**: 구현자(`spec.Role == "implementer"`, 위임 lane 포함)만 적용한다. `validateTaskArgv` 뒤, `{tmp}` 확장과 `TaskCommandPolicy`·`implementerTestPolicy`보다 앞이라 명령은 실행되지 않는다. 결과는 `denied`가 false인 `tool_error:`라 누적 권한 거부로 세지 않고, 다른 고정 거부처럼 같은 호출을 되풀이하는 무진전 감시만 받는다. checker는 `run_allow` 접두 대조 그대로이며 이 안내를 받지 않고, 공유 `TaskCommandPolicy`도 이 이름들을 막지 않는다(비서·checker 호출은 같은 argv를 실행).
- **미리 알림**: 같은 내용을 `core/agent/schema.go`의 `runDescription`(구현자 쪽 `run` 도구 설명)과 `roles/implementer/tools.md`가 모델에 먼저 알린다. checker용 설명은 바뀌지 않았다.
- **검사**: `core/agent/contract_run_tool_test.go`의 `checkRunFileTools`(이름·대소문자·`.exe` 변형이 일반 구현자와 lane 모두에서 실행 0회로 안내 문장을 받음), `checkRunFileToolPassthrough`(경로가 있는 실행 파일과 표 밖 이름은 그대로 실행), `checkGoTestOtherCallers`(공유 정책·checker·비서는 같은 이름을 막지 않음). 이 위키는 테스트를 실행하지 않았다.

### 고정 거부 정책 (`TaskCommandPolicy`)

- 실행 파일 이름은 경로 마지막 요소를 소문자로 보고 `.exe`를 뗀 값이다. `gh`와 `theora`는 전체 거부다.
- `git`은 `taskGitCommand`·`taskGitOption`이 `-c`·`-C`·`--git-dir`·`--work-tree`·`--namespace`·`--config-env`(분리·붙임 값) 같은 전역 옵션을 건너뛴 첫 하위 명령으로 판정한다. 모르는 전역 옵션이나 빠진 값은 수정 가능한 인자 오류다. `--` 뒤도 다시 판정한다.
- 거부 하위 명령: commit, push, checkout, switch, reset, rebase, merge, cherry-pick, am, update-ref, symbolic-ref, branch, tag, worktree, stash, fetch, pull, bisect, revert. 모델이 이 목록을 넓힐 수 없다.
- 거부는 `tool_error:` 결과로 돌아가고 `denied`가 false다. 그래서 누적 권한 거부 종료(`tool_denied`)로 세지 않는다. 같은 호출을 되풀이하는 기존 무진전 감시는 그대로 적용된다.
- 같은 함수가 submit의 2a 인접 검사 `check` argv(`core/agent/finish.go`)와 실제 실행 준비 `gateBaseCommands`(`core/engine/run_temp.go`)에도 쓰인다. 실행 도구만 자유롭게 하면 제출이 계속 막히기 때문이다. 저장소의 `theora.gate.json` 정의는 사용자가 정한 검증 계약이라 이 고정 거부를 전역 gate 정책으로 넓히지 않는다.

`roles/implementer/tools.md`가 이 정책을 모델에게 알리고, `contract_task_command_test.go`의 `TestTaskCommandPolicy`가 형식·옵션·거부 목록을 검사한다.

## 실행기: 무출력 종료와 좁힌 환경

`core/gate`에 추가된 부분이다.

- `Options.IdleTimeout`과 `Clock`: `command_idle.go`의 `startIdle`·`idleWatch`가 마지막 활동 시각을 들고 타이머가 만료될 때마다 최신 활동을 다시 확인한다. stdout·stderr에 길이가 0보다 큰 데이터가 오면 `cappedOutput`이 캡처 상한 적용 전에 `activity`를 부르므로 상한 뒤 출력도 활동이다. 시작 시점부터 센다. 종료는 기존 process group 종료를 쓰고 `watch.close()`가 타이머를 합류한다. 총시간 0과 양수 `IdleTimeout` 조합에는 총시간 기본값이 붙지 않는다 (`checkedOptions`). 출력이 이어지는 긴 명령을 고정 15분 때문에 끝내지 않기 위해서다. Clock 인터페이스는 소비자(gate)가 필요한 최소(`Now`, `WithTimeout`)만 갖는다.
- `TaskEnv`(`task_env.go`의 `taskEnvironment`): 닫힌 환경 허용 목록(`gate.Environment`)을 넓히지 않고 구현 명령에만 `GIT_TERMINAL_PROMPT=0`, `GIT_CONFIG_COUNT/KEY_0/VALUE_0`로 빈 `credential.helper`, run 임시 폴더 안의 빈 `GH_CONFIG_DIR`을 더한다. `GH_TOKEN` 같은 값은 상속하지 않는다. 임시 폴더를 못 만들면 실행 전 오류다. SSH·사용자 홈 접근을 새로 막지 않으며 모든 HTTPS 인증 차단 보장이 아니다. 일반 gate 정의 명령·엔진 gitops·호스팅 CLI·비서 PC 명령에는 적용하지 않는다. 2a 명령은 `CommandOptions.TaskEnv`로 명령별로 선택한다.

비서·착륙 확인의 내부 `RunTimeout`·기본 15분은 유지된다. 이 위키는 `go test`를 실행하지 않았고 테스트가 통과했다고 주장하지 않는다.

## 설정: `tools.run_idle_timeout`

- `core/config/config.go`: `Tools{RunIdleTimeout}`, 기본 30분(`Default`), 양수 duration만 받는다. 옛 `tools.run_allow`·`tools.run_timeout`은 모르는 키라 로드 오류다. 파일에 남아 있으면 사용자가 지워야 한다 ([[config-and-home]]).
- 적용: `engine.Settings.RunIdleTimeout`(`core/engine/settings.go`)이 설정 판본과 함께 바뀌고 `core/engine/compare.go`가 run의 `agent.Spec.RunIdleTimeout`에 고정한다. 열린 run은 시작 값으로 끝나고 이후 새로 여는 run부터 새 값을 쓴다. 이어 가는 대화에 옛 명령 목록이 있어도 새 run의 정책과 시작 snapshot 값을 쓴다 ([[engine-process]]).
- 화면: 콘솔 설정의 "명령 무출력 한도"는 기존 `/settings/limits` 요청·응답의 `run_idle_timeout`이다. `cmd/theora/console_limits.go`가 병렬 수·압축 비율과 함께 한 설정 잠금·검증·임시 파일·rename으로 원자 저장한다. 누락·null·파싱 실패·0·음수는 400이고 파일과 wake를 바꾸지 않는다. 오류 문구는 선택 언어로 번역한다(번역 키는 `core/lang/<code>/settings.json`, 교훈은 [[review-lessons]]). 입력은 `views.js.d/36-compare.js`, 저장 payload는 `console.js.d/56-settings-save.js`, 초안·응답 반영은 `34-settings.js`가 담당한다 ([[console-ui]]).

## Task 명령 승인 경로의 제거

예전에는 구현자가 허용 목록 밖 명령을 요청하면 사람이 승인하는 흐름과 엔진의 승인 실행 슬롯이 있었다. 지금 코드에서 `request_run` 도구, `task approve` CLI, `/task/approve_run`, 콘솔 승인 카드, scheduler의 승인 명령 기동, Task 승인 실행 함수·슬롯, 전용 writer·조회 타입이 없다(당시 있던 Telegram 승인 분기는 이후 Telegram 채널 제거로 함께 사라졌다). 제거 순서는 먼저 진입면과 기동을 함께 닫고 나서 실행 코드, 마지막으로 저장 코드를 지웠다. 중간 판본도 옛 승인 명령을 실행하지 않게 하려는 순서다.

- **남은 것**: 비서(설계 대화)의 PC 승인. `Deps.ApprovedCommand`(`core/engine/deps.go`, 기본 `gate.RunCommand`)는 `core/engine/designer.go`가 비서 `Assistant.Command`에 주입하므로 이름과 달리 비서 경로다. 비서 승인 transaction은 비서 writer(`core/store/assistant_asks.go`)가 직접 소유한다 ([[design-chat]]).
- **이력**: 옛 DB의 `run_request` note는 지우거나 다시 쓰지 않는다(과거 Telegram 전송 기록 표는 이후 알림 표 정리에서 사라졌다, [[storage-sqlite]]). 재기동 후에도 실행되지 않고 현재 승인 대기나 사람 넘김으로 되살아나지도 않는다. 이 기록을 현재 사람 대기에서 가려 주던 `noTaskCommandSQL` 판정과 조율자 알림 조회는 조율자 저장 API와 함께 사라졌다 ([[roles-and-agent-loop]]의 "없어진 조율자"). 지금은 이 note를 읽어 현재 상태를 만드는 코드가 없고 `TestTaskCommandHistory`(`core/store/contract_task_command_history_test.go`)가 과거 조율자 run 결과·사용량과 승인·거부·완료 note가 DB를 닫고 다시 열어도 그대로임을 검사한다.
- 이전 Telegram Task 승인 메시지에 답하면 폐지 안내로 끝낸다는 당시 설계 결정은, Telegram 채널 자체가 사라져 현재 코드에서는 해당 없다.

## 확인하지 못한 것

설계상 착륙 뒤 격리 uicheck serve와 브라우저로 설정 변경·재조회·오류 입력·PC 승인 유지를 확인하고, 운영 세션이 1440×900·1024×768·390×844 라이트·다크 캡처를 `.theora/evidence/free-commands/`에 남기게 되어 있다. 이 위키는 그 결과를 확인하지 못했다.

관련: [[roles-and-agent-loop]], [[gate-and-quality-rules]], [[recent-goals]].
