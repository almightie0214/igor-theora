---
description: cmd/theora 바이너리의 CLI 명령, 감독 부모·엔진 자식 프로세스, engineHost의 다중 프로젝트 소유, 바이너리 교체와 관찰 파일
---

# 엔진 호스트와 CLI

`cmd/theora`는 CLI, 감독 부모, 엔진 자식, 콘솔 서버를 한 바이너리에 담는다. UI는 별도 프로세스(`theora ui`)라 엔진이 꺼져도 조회·설정이 된다([[콘솔]]). 이 패키지는 `main` 패키지 하나이며 기능별 파일로 나뉜다(예: `account_*.go`, `console_*.go`, `engine_host*.go`, `parent*.go`, `project*.go`).

## CLI

`main.go`의 `parseArguments`/`dispatch`가 명령을 풀어 처리한다. 종료 코드는 0 성공, 1 실행 실패, 2 인자·설정 오류다. 기본 대상 프로젝트는 cwd이고 `--project`로 바꾼다. 명령마다 허용 플래그가 닫혀 있다(`flagAllowed`).

| 명령 | 하는 일 |
| --- | --- |
| `project add\|list\|remove\|rename\|path` | 프로젝트 등록·조회·제거(디렉터리와 DB는 남김). 기존 저장소·빈 디렉터리·`--clone` 모두 가능 |
| `login`·`logout` | provider 계정 자격 추가·삭제 → [[Provider와-계정]] |
| `goal add\|update\|show\|close\|revert\|stop\|start` | Goal 등록·부분 갱신·카드 출력(`goal show G-<n>`은 `design`을 뺀 카드, `--design`은 설계 본문만)·닫기·되돌림(완료·닫힌 Goal의 착륙분)·범위 정지/시작 → [[Goal-설계-대화]] |
| `compare add` | 비교 Goal 등록(계획 JSON에 `id` 없이 `title`) |
| `run [--start]` | 홈 감독 부모. 냉기동은 실행 선택을 비운다 |
| `start`·`stop [G-<n>[/T-<m>]]` | 실행 선택. 출력은 접수이지 완료가 아니다. 끝난 Goal의 `stop`은 대기·진행 중 landing check가 있을 때만 그 확인을 취소한다 → [[엔진-스케줄러#멈춘 명령이 남을 붙잡지 않는다]] |
| `task reopen\|tell` | closed Task 다시 열기, Task 입력 저장 |
| `status`·`log`·`usage [goal]`·`retro metrics\|attempts` | 상태·로그·Goal별 `usage` 표 집계·회고 지표 |
| `usage chat <id>` | 대화 하나의 턴별 사용량과 합계([[엔진-호스트와-CLI#대화 사용량 읽기]]) |
| `help` | 명령 목록·인자 형식·설명 한 줄씩 |
| `ui`·`ui stop`·`window`·`gate`·`uicheck`·`version` | 콘솔, 앱 창, gate 실행([[Gate와-검사]]), UI 판정, 판본 |

Goal·Task 인자는 번호만 받는다. Goal은 `G-<n>`이거나 이 프로젝트에 등록된 접두 `<PREFIX>-<n>`, Task는 `T-<m>`, `G-<n>/T-<m>`, `<PREFIX>-<n>/T-<m>`이다(`resolveGoalArg`·`resolveTaskArg`, `cmd/theora/seq.go`). `start`·`stop`·`log`·`task reopen`·`task tell`은 대상을 정본 `G-<n>`·`G-<n>/T-<m>`으로 바꾼 뒤 store와 `CheckExecution`에 넘기고(`runControlCommand`, `cmd/theora/run_control.go`) 영문 slug는 `unknown goal`로 종료 코드 2다. 프로젝트 접두는 대문자 1~3자이며 정본 번호와 겹치는 `G`·`T`는 쓸 수 없다(`projectPrefixValid`, `cmd/theora/project_prefix.go`) → [[번호-정본-식별자#명령·경로·주소]]. `status` 표와 `usage`는 번호·제목만 보이고 예약 내부 행은 역할 이름으로 보인다.

`login`, `project *`, `gate`, `uicheck`, `version`, `help`는 프로젝트 설정 파일 없이도 돈다(`dispatchSettingsFree`) — gate worktree처럼 `<project>/.theora/config`가 없는 곳에서 `uicheck`가 돌아야 하기 때문이다. 나머지는 프로젝트 `config.Load`를 먼저 한다([[설정]]).

### 명령 표 하나와 `theora help`

명령 이름·인자 형식·설명·허용 인자 수는 `cmd/theora/usage_chat.go`의 `cliCommands()` 한 곳에 있다. `validateCommandValues`가 인자 검증에, `helpOutput`이 `theora help` 출력에 같은 표를 쓰므로 명령을 더하면 도움말에서 빠질 수 없다. `commandWords`가 `goal`·`task`·`ui`·`retro`·`compare`·`project` 다음 낱말을 명령 이름에 붙이고, `usage`는 `chat` 다음에 인자가 하나 더 있을 때만 `usage chat`으로 읽는다. 그래서 인자가 하나인 `theora usage chat`은 이름이 `chat`인 Goal 조회로 남는다. `parseArguments`는 인자 오류 끝에 `theora help` 안내를 붙인다(`cmd/theora/main.go`). 비서가 명령을 스스로 찾을 수 있게 하려는 것이다.

### 대화 사용량 읽기

`theora usage chat <id>`(`usageChatOutput`)는 대화의 턴을 id 순서로 한 줄씩 내고 `judge` 줄(판정기 호출)과 `합계` 줄을 붙인다. 열은 턴·종류·만든 시각·상태(답함·실패·중단·대기)·모델·요청·입력·캐시 읽기·캐시 쓰기·출력이다. 숫자가 아닌 id는 인자 오류(종료 코드 2)이고 `design_chats`에 없는 대화는 `ChatUsage`가 `sql.ErrNoRows`를 돌려주어 "대화 <id>가 없다"(종료 코드 1)다. provider가 값을 주지 않은 열(NULL)은 0이 아니라 `-`로 쓰고 한 턴의 일부 행만 NULL이면 있는 값의 합이다(`ChatUsageRow`의 `sql.NullInt64`).

- **한 턴의 run이 여럿일 수 있다.** 엔진이 중단된 턴을 다시 처리하면 새 run을 만들고 `design_turns.run_id`가 새 run으로 바뀐다. `claimDesignQueue`(`core/store/design_delivery.go`)가 `run_id`를 바꾸는 같은 트랜잭션에서 앞 run이 있었으면 새 run에 note `turn_prior_run`(앞 run id)을 쓴다. 대화 복원 기록인 `continued_from`은 "이 턴이 쓴 모든 run"을 뜻하지 않아 사용량 조회가 읽지 않는다.
- **쿼리 하나.** `chatUsageSQL`(`core/store/usage.go`)이 `turn_runs` 재귀 CTE로 `run_id`에서 `turn_prior_run`을 따라 앞 run을 모으고(`events_run_kind` 인덱스, note 행만) `usage_run` 인덱스로 `usage` 행을 더한다. 모델 요청·응답 기록은 읽지 않는다. 본 응답, 캐시 갱신, 전환 전 시도가 모두 요청 수에 들어가고 캐시 쓰기는 5분·1시간 열의 합이다. 판정기 행은 같은 run 목록으로 찾아 턴 줄이 아닌 `judge` 줄로 합친다(`owner_run`은 인덱스가 없어 쓰지 않는다). run이 없는 턴은 값이 `-`인 줄이다.
- **한계.** 이 연결이 생기기 전에 run이 교체된 턴은 마지막 run의 사용량만 나오고 옛 기록을 다른 방법으로 잇지 않았다. 턴을 지운 대화의 run은 어느 턴도 가리키지 않아 합계에 들어가지 않는다.
- **쓰는 이.** 설계자 비서가 자기 대화의 사용량을 읽는 길이다. 대화 id는 packet의 `# Chat` 줄에 있고 `roles/designer/agent.md`·`roles/designer/tools.md`가 `theora help`와 이 명령을 안내한다 → [[Goal-설계-대화#개인 PC 비서]].

## 프로세스 구조

- **부모**(`theora run`, 홈 `parent.lock`): `runParent`(`cmd/theora/parent.go`)가 잠금을 잡고 자식을 `run --child`로 띄운 뒤 기다린다(`superviseChildren`).
- **자식**: 홈 `engine.lock`을 쥐고 등록된 모든 프로젝트를 맡는 `engineHost`를 돌린다(`startRun` → `runChild`). 잠금은 OS 파일 잠금이다.
- 자식 종료 코드(`runChild`와 `parentReplacement.next`): 0이면 부모도 종료, 2는 설정 오류라 종료, 3은 `engine.ErrRestartInto`로 `<bin>.new`를 설치하고 재시작, 그 밖은 10초 뒤 재시작한다. 새 바이너리가 시작에 실패하면 사람이 백업 바이너리·DB를 복원한다(자동 복귀 없음).
- 콘솔 `127.0.0.1:7470`은 `run`이 재사용하거나 시작한다(`startParentUI`). `--project`는 콘솔 시작 프로젝트일 뿐 엔진 범위를 좁히지 않는다. Ctrl+C는 부모·자식을 모두 끝내며 Task의 stop과 다르다.

## engineHost

`engineHost`(`cmd/theora/engine_host.go`)는 프로세스 하나가 여러 프로젝트를 맡는 구조의 소유자다.

- 홈 DB(계정·한도), provider(`fileProvider`), 판정기(`engine.Judge`), 설정 reader를 한 번 만들고 프로젝트마다 `engine.Deps`를 조립해(`buildProject`) `engine.Engine`을 만든다. 프로젝트 참가 실패는 그 프로젝트만 unavailable로 두고 나머지는 계속 돈다.
- 동시 Task 한도는 모든 프로젝트 합산이라 호스트의 `hostSlots`(`engine_host_slots.go`)가 `engine.Slots`로 나눠 준다.
- 바이너리 교체는 호스트가 모든 프로젝트를 한꺼번에 점검한다(`engine_host_replace.go`의 `hostReplace`, 엔진의 `LockSwitch`/`CanSwitch`) → [[엔진-스케줄러]].
- 프로젝트 추가는 필요한 commit을 만들고 게시하며, 원격이 없으면 로컬 bare origin을 준비한다(`project.go`, [[Git-경계]]).
- 설정은 wake마다 바이트를 비교해 바뀌면 새 snapshot을 모든 엔진에 준다(`settings_reload.go`).

## 관찰 파일과 변경 알림

- `parent.state`·`run.state`는 단일 writer가 내용이 바뀔 때만 쓰는 관찰 파일이다(`parent.go`의 `writeParentState`, 엔진의 `run_state.go`). 엔진의 결정은 이 파일을 읽지 않는다(관찰 전용). `run.state`의 `binary_revision`은 현재 실행 중인 바이너리가 어느 commit에서 빌드됐는지 알려 준다.
- 호스트 모드에서 엔진의 프로세스 관찰은 `deps.HostState`(`engine_host.go`)로 호스트에 모여 홈 `run.state`의 `projects[i].observation`(`engine.HostState`)에 들어간다. 여기에 지금 도는 백그라운드 일(`background`)과 교체 대기 이유(`switch_waits`)가 실린다. 프로젝트 몫인 `push_failed`·`touch_waits`·`switch_held`는 프로젝트 `run.state`에 쓴다 → [[엔진-스케줄러#관찰 파일]].
- `theora status`의 Goal·Task 표(`statusTable`)는 Goal·Task 수와 관계없이 고정된 읽기 몇 번으로 그린다 → [[목록-읽기-경계#개수에 비례하지 않는 목록 경로]].
- `theora status`는 관찰을 원문 JSON 줄로 보인다. `stateLines`(`cmd/theora/state.go`)는 홈 관찰 키(rebuild 등 제외)와 프로젝트 `run.state`의 `push_failed`·`touch_waits`·`switch_held`를 줄로 내고, `merge_lock`이 있으면 "병합 잠금: <보유자> <run> <경과>" 줄로 보인다(시간 상한 없이 멈춘 gate가 잠금을 쥐고 있는지 알아보는 자리다). 백그라운드·교체 대기 이유는 `projects:` 줄의 각 `observation`에 들어 있고, 보류된 Task는 `switch_held:` 줄로 나온다. 콘솔에서 보이는 모양은 [[콘솔#엔진 상태 메뉴와 헤더 라벨]].
- Store commit 알림(`store.SetCommitNotifier`)을 `changeHub`(`change_hub.go`)가 받아 같은 프로세스의 콘솔에는 바로, 다른 프로세스에는 주소 파일을 통해 전달한다.
- 그 밖: 트레이(`tray.go`)·앱 창(`app_window*.go`, Windows 전용)·알림 push(`push_*.go`, 구조는 [[Web-Push-알림]])·gh 인증 확인(`ghAuthStatus`)이 있다.

## 앱 창 (`theora window`)

앱 창은 콘솔(`127.0.0.1:7470`)을 WebView2로 보여 주는 별도 프로세스다. 책임은 두 파일로 나뉜다.

- `cmd/theora/app_window.go`(모든 플랫폼): 이동 대상 판정(`appWindowTarget`), 콘솔이 보내는 창 명령 검증(`appWindowCommand`: `titlebar`·`minimize`·`maximize`·`close`만 허용), 틀 바꾸기 판단 `windowFrameChange`와 `SetWindowPos` 플래그 상수.
- `cmd/theora/app_window_windows.go`(Windows 전용): Win32·WebView2 호출을 쥔 `appWindowHost`. 같은 클래스의 창이 이미 있으면 `appWindowRun`이 새 창을 만들지 않고 `foreground`로 그 창을 앞으로 꺼낸 뒤 끝난다(실패하면 작업 표시줄 깜빡임).

### 틀 바꾸기는 창을 활성화하지 않는다

창 틀은 두 경로에서 바뀐다. 콘솔 안 주소로 이동을 시작하면 `navigation`이 `windowFrame(false)`(기본 틀)를, 페이지가 보낸 `titlebar` 메시지를 받은 `webMessage`가 `windowFrame(true)`(자체 제목줄)를 부른다. 둘 다 `windowFrame`을 거치고, `windowFrame`은 `windowFrameChange(&h.titlebar, titlebar, setPos)` 하나만 부른다. `setPos`는 실제 `SetWindowPos(h.window, 0,0,0,0,0, flags)` 한 줄이다.

`windowFrameChange`의 규칙은 다음과 같다.

- 상태(`*current`)가 원하는 값과 같으면 아무것도 부르지 않는다.
- 다르면 상태를 먼저 바꾸고(`WM_NCCALCSIZE`가 새 상태를 보게 하려는 것) `windowPosNoSize|NoMove|NoZOrder|NoActivate|FrameChanged`(`0x37`)로 `setPos`를 부른다. 실패하면 상태를 되돌리고 오류를 낸다.

**왜 `NoActivate`인가.** 설계 자료는 이전 플래그(`0x27`)에 `SWP_NOACTIVATE`가 없어 이 호출이 창을 활성화했고, 그래서 엔진 교체로 UI가 바뀌어 콘솔이 `ui_page` 변경을 보고 페이지를 다시 불렀을 때(`location.reload()`) Theora 창이 앞으로 튀어나왔다고 **추정**한다. 감시 기록에 `navigation`·`titlebar` 호출 시각이 없어 호출과 앞으로 나옴을 하나씩 짝짓지는 못했다. 플래그를 공통 파일의 한 함수와 상수에 두는 것은 Windows가 아닌 빌드에서도 테스트가 컴파일되고, production 경로가 테스트가 확인하는 경로와 같게 하려는 것이다.

의도된 활성화·표시 호출은 그대로다: 창을 처음 만들 때의 `ShowWindow(5)`, 다시 열 때의 `foreground`, 최소화·최대화 버튼의 `ShowWindow(6/3/9)`. 틀 바뀜 자체(이동 중 기본 틀 → 콘솔이 뜨면 자체 제목줄)도 바뀌지 않았다.

### 테스트와 아직 확인하지 못한 것

`cmd/theora/app_window_test.go`의 `TestAppWindow` 하위 테스트 `frame changes`(`checkWindowFrameChanges`)가 기록하는 `setPos`로 `windowFrameChange`를 부른다. 상태가 바뀌면 플래그 `0x37`로 정확히 한 번 부르고 호출 중 상태가 이미 새 값인지, 같으면 부르지 않는지, `setPos` 실패 시 상태가 되돌아가는지 확인한다. 실제 창을 띄우는 자동 테스트는 두지 않는다. 그 창이 사용자 창의 포커스를 흔들기 때문이다.

실제 창에서 재로드 때 앞으로 나오지 않는지는 이 위키를 쓴 시점에 확인한 기록이 없다. 수정 코드는 UI가 아니라 `theora window` 프로세스에 있어 UI 교체(`ui`만 다시 뜸)로는 창 프로세스가 바뀌지 않는다. 그래서 설계는 사용자가 기존 창을 닫고 다시 연 뒤, 다음 UI 교체로 재로드가 실제로 일어날 때 관찰하도록 정했다. 재로드가 없었으면 판정하지 않는다. 콘솔 쪽 재로드는 엔진 보기의 `ui_page`가 처음 값과 달라지면 문서를 다시 읽는 것이며(`web/src/header/ReloadBoundary.tsx`, 입력 중인 초안이 있으면 확인을 거친다), `ui_page`는 `cmd/theora/console/assets.go`가 `dist`의 비-CSS 파일 경로와 내용으로 해시한 값이다. 콘솔 전체는 [[콘솔]]을 본다.

## 테스트

CLI·host의 계약 테스트는 임시 HOME·임시 포트를 쓰고 운영 엔진·DB·자격을 건드리지 않는다(`docs/core/DESIGN.md` §14). 폴더 구조의 책임은 [[패키지-지도]]를 본다.
