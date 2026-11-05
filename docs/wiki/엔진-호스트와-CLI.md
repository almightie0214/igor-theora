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
| `goal add\|update\|show\|close\|revert\|stop\|start` | Goal 등록·부분 갱신·카드 출력·닫기·되돌림·범위 정지/시작 → [[Goal-설계-대화]] |
| `compare add` | 비교 Goal 등록 |
| `run [--start]` | 홈 감독 부모. 냉기동은 실행 선택을 비운다 |
| `start`·`stop [goal[/task]]` | 실행 선택. 출력은 접수이지 완료가 아니다 |
| `task reopen\|tell` | closed Task 다시 열기, Task 입력 저장 |
| `status`·`log`·`usage`·`retro metrics\|attempts` | 상태·로그·`usage` 표 집계·회고 지표 |
| `ui`·`ui stop`·`window`·`gate`·`uicheck`·`version` | 콘솔, 앱 창, gate 실행([[Gate와-검사]]), UI 판정, 판본 |

`login`, `project *`, `gate`, `uicheck`, `version`은 프로젝트 설정 파일 없이도 돈다(`dispatchSettingsFree`) — gate worktree처럼 `.theora/config`가 없는 곳에서 `uicheck`가 돌아야 하기 때문이다. 나머지는 프로젝트 `config.Load`를 먼저 한다([[설정]]).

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
- `theora status`는 관찰을 원문 JSON 줄로 보인다. `stateLines`(`cmd/theora/state.go`)는 홈 관찰 키(rebuild 등 제외)와 프로젝트 `run.state`의 `push_failed`·`touch_waits`·`switch_held`를 줄로 낸다. 백그라운드·교체 대기 이유는 `projects:` 줄의 각 `observation`에 들어 있고, 보류된 Task는 `switch_held:` 줄로 나온다. 콘솔에서 보이는 모양은 [[콘솔#엔진 상태 메뉴와 헤더 라벨]].
- Store commit 알림(`store.SetCommitNotifier`)을 `changeHub`(`change_hub.go`)가 받아 같은 프로세스의 콘솔에는 바로, 다른 프로세스에는 주소 파일을 통해 전달한다.
- 그 밖: 트레이(`tray.go`)·앱 창(`app_window*.go`, Windows 전용)·알림 push(`push_*.go`)·gh 인증 확인(`ghAuthStatus`)이 있다.

## 테스트

CLI·host의 계약 테스트는 임시 HOME·임시 포트를 쓰고 운영 엔진·DB·자격을 건드리지 않는다(`docs/core/DESIGN.md` §14). 폴더 구조의 책임은 [[패키지-지도]]를 본다.
