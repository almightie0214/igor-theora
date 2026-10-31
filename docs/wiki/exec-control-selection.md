---
description: 실행 제어가 저장된 실행 선택 하나라는 현재 구조, 지워진 계약·mode·긴급종료 경로, DB 판본 호환 규칙, 비교 Goal 시작·종료의 예외를 설명한다
---

# 실행 제어는 저장된 실행 선택 하나

Task를 돌릴지 말지는 DB에 저장된 **실행 선택** 하나로만 정한다. 설계는 `docs/design/simplify-exec-control.md`(Goal `simplify-exec-control`)이고 규칙 정본은 `docs/core/design/04-execution.md` §4.10, `05-storage.md` §5.1·§5.2, `15-engine.md` §15.1·§15.2다. 이 페이지는 그 결과를 현재 코드 위치로 연결한다. Task 상태와 스케줄러는 [[task-lifecycle]], 저장 구성은 [[storage-sqlite]], 프로세스 경계는 [[engine-process]]를 본다.

## 왜 하나로 줄였나

예전에는 프로젝트 DB의 "실행 계약 번호"(0/1)에 따라 옛 `mode`·`target` 계획(`run --until`, `stop --now`, drain, `runtime/halt` 긴급종료)과 저장된 실행 선택이 갈라졌다. 등록된 프로젝트가 모두 계약 1인데도 두 번째 제어 경로가 CLI·호스트·엔진·콘솔 JS(당시에는 Telegram도)에 남아 매 판정이 두 갈래였다. 그래서 계약 번호와 활성화·백업, 옛 mode 계획, 긴급종료를 쓰는 쪽과 소비하는 쪽을 함께 지웠다 (설계 §0·§1).

## 지금 있는 것

- **의도의 정본**: `tasks.execution_selected`·`command_generation`, `goals.first_request_order`·`priority`, `run_control.auto_start`·`command_generation`. `run_control`에는 이 세 열과 실행 제어가 아닌 입력 준비 비트 `task_inputs_active`, 실패 판단 전환 표식 `attempt_choices_active`가 있다. 두 표식 모두 기본 0으로 설치되고 엔진 초기화에서 활성화된다 ([[storage-sqlite]], [[fresh-attempt]], `core/store/store.go`).
- **쓰기 경계**: `Store.SelectExecution`·`SetExecutionAutoStart`·`SetGoalPriority`가 generation만 보고 저장하며 어긋나면 `ErrExecutionGeneration`으로 거부한다 (`core/store/execution.go`의 `lockExecutionRequest`). 계약 번호 검사는 없다.
- **쓰기 Open의 행 보장**: `ensureExecutionSchema`(`core/store/execution_schema.go`)가 한 `BEGIN IMMEDIATE` 안에서 실행 열을 더하고, `run_control`에 `mode`·`target`·`execution_contract` 열이 있으면 지우고, `INSERT INTO run_control(id) VALUES(1) ON CONFLICT(id) DO NOTHING`으로 행을 보장한다. 호스트가 맡기 전 DB도 선택 열 기본값이 0이라 사람이 시작할 때까지 새 attempt가 없다.
- **읽기**: `ExecutionControl`은 `Supported`·`AutoStart`·`Generation`이다. 실행 열 다섯 개가 모두 있으면 지원, 하나도 없으면 미지원, 일부만 있으면 `ErrExecutionSchemaUnsupported`다 (`core/store/execution_schema.go`, 읽기 전용 쪽은 `core/store/read.go`의 `ReadExecutionControl`).
- **엔진**: `readControl`(`core/engine/run_control.go`)은 `readExecution`(`core/engine/execution.go`) 하나를 부른다. `control`에는 선택 집합(`scope`)·`live`·`order`·`priority`·`chains`·`continued`가 남고 `allows`는 `live`만 본다. mode 계획과 `graph.UpTo`는 없다. 사서·정리자·회고자·착륙 확인·심판 같은 보조 worker는 mode 조건 없이 자기 시작 조건만 본다.
- **사람의 명령**: CLI `start`·`stop [goal[/task]]`, 일반 Goal의 `goal start|stop`은 `executionCommand`(`cmd/theora/run_control.go`) → `/execution` 경계를 지난다(이 Goal 때는 Telegram `/run`·`/stop`도 같은 길이었으나 이후 Telegram 채널이 통째로 사라졌다, [[push-notifications]]). `--until`·`--now`는 없다. `controlTarget`(`run_control.go`)은 대상 문자열 검사로 남았다.
- **status 첫 줄**: `theora status`는 DB와 무관하게 `실행 선택: generation=… auto_start=… · running … paused … waiting … stopping … unselected …`로 시작한다 (`cmd/theora/console_execution_view.go`의 `statusExecution`). 실행 자료가 없는 행은 세지 않는다. 같은 첫 줄을 쓰던 Telegram `/status`는 이제 없다.
- **콘솔 row**: 실행 제어 row는 `supported`·`available`·`auto_start`·`generation`이고 `available`은 `supported`와 같다 (`consoleExecutionControl`). Go의 `consoleGoal`(`cmd/theora/console_goal.go`)과 JS(`console.js.d/04-execution.js`, `30-goal-board.js`, `execution.js`, `views.js.d/16-board.js`, `24-projects.js`)는 `available`로만 판정하고 `contract` 필드는 없다. 화면 모양과 문구(`실행 제어 불가` 등)는 그대로다 ([[console-board-and-detail]]).
- **Task 목록 범위**: `ExecutionRequest`와 `graph.ExecutionScope`는 scalar 범위 외에 `scope:"tasks"`(`Targets`, start/stop만)를 받는다. 목록 전체를 한 transaction·generation 하나로 선택하거나 전부 거부한다. 상태별 보드 헤더의 일괄 요청이 쓰며 자세한 구조는 [[task-batch-execution]]에 있다.
- **부모 확인**: 자식의 `checkChildExecution`(`cmd/theora/child_start.go`)이 부모 protocol 3과 부모 생존만 본다. 콘솔 실행 요청의 부모 확인도 protocol만 본다(`cmd/theora/console_execution.go`). 공유 UI의 계약 검사(`checkParentUIExecution`), 실행 파일 내부 `__execution-contract`, `parent.state.execution_contract`는 없다. `Theora-Execution-Control: 1` 응답 헤더는 앱 실행기가 UI를 알아보는 데 쓰이므로 남아 있다.

## 냉기동과 복귀 수정 Goal

사람이 켠 냉기동은 프로젝트마다 `execution-control.lock` 아래 `ResetExecution` 한 번이다. 선택·자동시작을 비우고 실행 중 비교 arm을 paused로 두며 generation을 올린다. 요청 순서·paused·attempt·run은 유지한다 (`Store.ResetExecution`, `cmd/theora/child_start.go`의 `writeExecutionColdStart`). `--start`는 그 뒤 프로젝트 전체 시작 요청을 따로 저장한다(`selectExecutionColdStart`). 백업 파일은 만들지 않는다.

복귀한 자식 호스트의 `addStartupGoal`은 수정 Goal(`replace-<head 12자>`)을 등록하고 `SelectExecution`으로 시작한다. 이제 DB 계약과 무관하게 성공하며 선택 실패(세대 충돌·쓰기 오류)만 WARN이다 ([[engine-process]]).

## DB와 판본 사이 호환 규칙

`store.Open`의 저장 변경은 직전 설치 바이너리(부모의 빠른 실패 복귀 대상)가 같은 DB를 계속 열고 쓸 수 있게 한다. 그래서 열 삭제·값 의미 변경은 그 자료를 읽거나 쓰지 않는 판본이 먼저 설치된 다음 판본에서만 한다. 옛 바이너리가 지운 열을 다시 더하면 다음 쓰기 Open이 다시 지운다. 이 순서 때문에 Goal이 Task 넷으로 쪼개졌다(옛 명령 삭제 → 선택만 따르기 → 계약 삭제 → 열 삭제). 열 삭제는 마지막이었다 (설계 §3).

- 더 옛 공유 UI는 지원하지 않는다. 그 UI는 `parent.state.execution_contract`와 DB 계약 번호를 확인하므로 실행 요청 거부로 드러나고 UI 재시작으로 푼다. UI는 자동 교체되지 않는다.
- 열 제거는 `ALTER TABLE run_control DROP COLUMN`이며 지운 세 열(`mode`·`target`·`execution_contract`)에 인덱스·트리거·다른 표 참조가 없어서 SQLite가 허용한다. 실패하면 transaction 전체가 rollback되고 Open이 실패한다.
- 설계는 이 순서의 전제(`drop-run-columns` 시점에 설치된 바이너리가 `drop-contract` 이후 판본)를 자동으로 막지 않고 운영 관찰로 남겼다. 이 위키는 그 설치 상태를 확인하지 못했다.

## 비교 Goal은 따로 선택된다

비교 Goal만 `goals.stopped`를 쓴다. 일반 Goal은 `/run/goal`에서 409로 거부되고 `/execution`을 쓴다 (`cmd/theora/goal_stop.go`의 `goalStop`). 비교 Goal의 `goal start|stop`과 `/run/goal`은 `Store.SetGoalStopped`(`core/store/goal_stop.go`)가 맡고, 같은 transaction에서 `selectCompareGoal`(`core/store/execution.go`)이 미완료 arm의 `execution_selected`를 맞추고 generation을 올린다. 콘솔 쪽은 `lockExecutionControl`로 냉기동 reset과 직렬화한다.

`selectCompareGoal`은 `goals.stopped`가 바뀌었는지(`changed`)와 별개로, 요청과 다른 미완료 arm 선택이 있는지(`mismatch`)를 직접 읽는다. 둘 다 아니면 아무것도 쓰지 않는다. 계약 0 시절 DB처럼 `stopped`는 요청과 같은데 arm 선택이 다른 저장 상태에서도 명시적 시작·종료가 의도를 지키게 하려는 것이다. Open이나 참가만으로 비교를 선택하지는 않는다. 새 비교는 미선택으로 등록한다.

## 하지 않은 것

자리 양보 제거(`no-preempt`)와 `paused` 의미 변경, `goals.stopped` 열 삭제, 남은 `.theora/backups/execution-0-*.sqlite3`·`runtime/halt` 파일 정리, OPERATOR-BRIEF 전체 재작성은 이 Goal 밖이다(Telegram 전체 제거는 뒤의 `telegram-to-push` Goal이 했다). 옛 백업과 halt 파일은 사용자 자료라 지우지 않는다. 계약 관련 문장만 `docs/core/OPERATOR-BRIEF.md`에서 현재 동작으로 고쳤다.

## 확인하지 못한 것

설계의 착륙 뒤 운영 관찰(두 프로젝트의 콘솔 실행 조작 검수, `theora status` 첫 줄, UI 재시작 시점)은 운영자 몫이며 이 위키는 결과를 확인하지 못했다. 테스트도 다시 실행하지 않았다. 리뷰에서 깨진 가정은 [[review-lessons]]의 L14537.0·L14714.0에 있다.
