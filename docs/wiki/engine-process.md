---
description: 감독 부모와 엔진 자식, 홈 단일 엔진 호스트, wake, 바이너리 재빌드와 교체 시점, 공유 설정 판본, UI 수명을 설명한다
---

# 엔진 프로세스와 바이너리 교체

정본은 `docs/core/design/15-engine.md`(§15)다. 이 페이지는 프로세스 경계를 요약하고 구현 위치를 가리킨다. Task 단계 자체는 [[task-lifecycle]]을 본다.

## 부모·자식·UI

- `theora run`은 홈 `~/.theora`에서 등록 프로젝트 전체를 맡는 **foreground 감독 부모**다. 같은 바이너리를 `run --child ...`로 띄워 기다린다 (`cmd/theora/parent.go`의 `launchChild`, `runChild`). 부모는 프로젝트 Store·worktree를 만지지 않는다.
- **자식**이 호스트 하나를 만들어 등록 프로젝트마다 `engine.Engine`을 들인다 (`cmd/theora/engine_host.go`, `engine_host_slots.go`). Store·Git·gate·worktree·병합은 프로젝트 엔진이, provider·계정 상태·설정 판본·동시 Task 한도·바이너리 교체는 호스트가 소유한다.
- **UI**(`theora ui`, 기본 `127.0.0.1:7470`)는 엔진과 별개 프로세스라 엔진이 꺼져도 조회·설정이 된다 ([[console-ui]]). 기기 푸시 알림의 사건 감시와 발신도 이 UI 프로세스가 소유해 엔진이 꺼져도 계속된다 (`cmd/theora/ui_lifecycle.go`의 `serveConsoleControl`이 `watchNotices`를 띄우고 UI 종료 때 합류한다, [[push-notifications]]).
- 소유권은 OS 파일 잠금이 정한다. 부모는 `parent.lock`, 자식은 `engine.lock`을 `codex.TryLockFile`로 기다리지 않고 얻는다. pid나 파일 존재로 배타 소유를 판정하지 않는다.
- 냉기동은 사람이 켠 부모가 표시를 넘긴 첫 자식에서만 실행 선택·자동시작을 비우고 generation을 올린다. 호스트의 `resetColdStart`가 프로젝트마다 `.theora/data/execution-control.lock`을 잡고 `writeChildControl` → `Store.ResetExecution` 한 번을 하며, `--start`이면 이어서 프로젝트 전체 시작을 선택한다(`writeExecutionColdStart`). 자동 교체와 실패 재시도는 선택을 그대로 둔다. DB가 어떤 판본이든 같은 길이며 실행 계약 번호 판정·활성화·백업·공유 UI 확인은 없다 (`cmd/theora/child_start.go`, `engine_host.go`). 자세한 이유는 [[exec-control-selection]].

## 자식 종료 코드

0이면 부모도 종료, 2(인자·설정 오류)도 재시작 없이 종료, 3은 교체 요청이다. 사람의 긴급종료 신호(`runtime/halt`)와 그에 따른 exit 3 재기동은 없어졌다. 진행 중 Task를 끊는 사람의 명령은 사용자 정지뿐이다 ([[exec-control-selection]]). 교체 요청이면 부모가 `<bin>.new` 후보를 `<bin>`으로 옮기고 같은 경로로 다시 띄운다. 그 밖의 종료는 10초 뒤 재시도하고 10분 안에 3회 모이면 `restart_failing`을 기록해 알린다. 교체한 바이너리가 빠른 실패 구간에 죽으면 직전 바이너리로 되돌리고, 복귀한 호스트가 `replace-<head 12자>` 수정 Goal(Task `startup-fix`)을 등록·선택한다. 부모 코드 변경은 사람이 부모를 재시작해야 한다.

## wake

엔진은 버퍼 1의 wake 채널과 context 취소만 기다린다. 중복 wake는 하나로 합친다. 시각이 정해진 일(backoff 만료, 설계/위키 게시 재시도 1분, 로컬 main 전진 오류 1분, 교체 상한 3분 등)은 스스로 wake를 예약한다 (`core/engine/wake.go`, `scheduler.go`). 외부 신호는 홈 `runtime/execution.json`의 loopback endpoint로 들어온다 (`cmd/theora/execution_endpoint.go`, `wake.go`). 화면 변경 신호는 별도 허브(`change_hub.go`, `core/store/changes.go`)로 UI에 전달된다.

## 재빌드와 교체

- 실행 바이너리 revision을 가진 등록 소스 프로젝트가 있을 때만 자동 재빌드가 켜진다. 판정 head가 자기 revision의 자손(또는 갈라짐)이고 `core`·`cmd/theora`·`go.mod`·`go.sum`·`contracts.go`·`AGENTS.md`·`roles`가 바뀌었을 때만 빌드한다. docs만 바뀌면 빌드하지 않는다 (`core/engine/rebuild.go`).
- 빌드는 소스 프로젝트의 detached `.theora/worktrees/build`에서 `go build -ldflags "-X ...engine.BuildRevision=<head>"`로 `<bin>.build`를 만들고 `<bin>.new`로 게시한다.
- **교체는 안전 경계에서만.** 호스트가 최초 대기 시각과 3분 상한을 하나로 소유하고, 등록 프로젝트 전체의 `LockSwitch`를 잡은 채 `CanSwitch`로 판정한다 (`cmd/theora/engine_host_replace.go`의 `decide`, `engine_host.go`의 `switchDeadline`). 상한 전에는 모든 조건이, 상한 뒤에는 모든 attempt의 안전 조건이 참일 때만 교체한다.
- **진행 중인 gate·병합은 끊지 않는다.** 대기 중에는 새 attempt·Maestro·Goal review·보조 worker 시작을 보류하되, 이미 capture·gate·review·merge에 든 attempt는 끝까지 간다. 구현을 마친 attempt는 구현 run을 연 채 `held`로 멈추고 다음 엔진이 그 대화를 잇는다. 이 동작이 `switch-keep-stages` Goal의 결과이며 안전 판정은 `canSwitchAttempt`·`readWorkersActive`·`switchAttempts`에 있다.
- 상한을 넘기는 순간의 forced 판정이 사라지지 않도록 `switchDeadline`은 후보별로 forced 판정 시작 여부를 mutex 아래 기록한다 ([[review-lessons]]의 L13872.0).

## 공유 설정 판본

호스트가 wake마다 홈 `config/theora.json`을 한 번 읽어 hash와 계정 있는 provider 집합으로 판본을 정하고 모든 엔진에 `Settings{Roles, Retro, Limits, RunIdleTimeout}`를 전달한다 (`core/engine/settings.go`). 열린 run은 시작 snapshot으로 끝나고 다음 run부터 새 값을 쓴다. 필수 역할(implementer·reviewer·maestro)이 비면 새 실행을 열지 않고 `setup_needed`로 대기한다 ([[first-run-and-hosting]], [[config-and-home]]).

## 관찰 상태

부모는 `~/.theora/data/parent.state`, 자식 호스트는 `~/.theora/data/run.state`만 쓴다 (`core/engine/run_state.go`, `cmd/theora/state.go`). 서로의 snapshot으로 덮지 않는 단일 writer 경계다. 콘솔은 두 파일과 프로젝트 관찰 파일을 따로 읽는다.
