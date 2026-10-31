---
description: core/store의 SQLite 구성, 표 그룹, 단일 writer 규칙, 읽기 전용 연결과 커밋 알림, DB 밖 파일을 설명한다
---

# 저장소 (SQLite)

정본은 `docs/core/design/05-storage.md`(§5)이고 구현은 `core/store/`다. 스키마 본문은 `core/store/schema.sql`이며 열을 보충하는 `Open` 로직이 뒤따른다.

## DB 위치

- 프로젝트 실행 자료(Goal·Task·run·events·모델 사용량·설계 대화)는 `<project>/.theora/data/core.sqlite3`.
- PC·계정 단위 사용량 관측(`quotas`)은 홈 `~/.theora/data/core.sqlite3`. 호스트의 provider 하나가 홈 Store를 공유하고 콘솔 계정·한도 화면도 이것을 읽는다 ([[providers-and-accounts]]).

## 연결 규칙 (왜)

- 연결마다 `journal_mode=WAL; foreign_keys=ON; busy_timeout=5000`, 연결 수는 하나(`SetMaxOpenConns(1)`)다. 쓰기 연결은 `_txlock=immediate`라 transaction을 시작할 때 writer 잠금을 잡는다. 읽다가 쓰기로 넘어갈 때 다른 프로세스가 끼어들어 실패하는 일을 없애기 위해서다.
- 쓰는 경로가 없는 읽기 함수는 `ReadOnly` transaction이라 다른 쓰기 중에도 기다리지 않는다. 쓰기 Store의 조회도 그 연결을 쥐므로 events를 행마다 다시 훑는 상관 조회는 두지 않는다.
- 시각은 RFC3339 UTC 문자열이다. `Open`은 schema를 멱등 적용하고 마지막에 `PRAGMA optimize=0x10012`(native optimize: 조회하지 않은 표도 후보로 보고, 필요한 분석만, 임시 analysis limit)를 실행한다. 예전의 무조건 전체 `ANALYZE`는 요청마다 Open하는 콘솔 쓰기의 비용이어서 바꿨다. schema_version이 바뀐 statement 뒤에는 같은 연결에서 곧바로 `ANALYZE`해 새 인덱스와 통계를 같은 commit으로 공개한다(`core/store/changes.go`). 통계 없는 인덱스는 플래너가 선택도를 모른 채 계획을 뒤집을 수 있기 때문이다. 자세한 이유와 함께 줄인 알림 조회·입력 위치 보충은 [[task-batch-execution]]에 있다.
- `Open`의 저장 변경은 직전 설치 바이너리(빠른 실패 복귀 대상)가 같은 DB를 계속 열고 쓸 수 있어야 한다. 그래서 열 삭제·값 의미 변경은 그 자료를 쓰지 않는 판본이 먼저 설치된 다음 판본에서만 한다. 실행 계약 번호는 더 이상 없다 (§5.2, [[exec-control-selection]]).

## 표 그룹 (`schema.sql`)

| 그룹 | 표 |
| --- | --- |
| 작업 그래프 | `goals`, `tasks`, `task_edges` |
| 실행 증거 | `runs`, `events`, `model_usage` |
| 계정·판정 | `quotas`, `quota_observations`, `judge_usage`, `jev_spend` |
| 대화 표식 | `chat_marks` |
| Task 입력 | `task_inputs` |
| 실행 제어 | `run_control` |
| 설계 대화 | `design_chats`, `design_drafts`, `design_turns`, `design_attachments` |

표 개수의 규모 예산은 없다 ([[gate-and-quality-rules]]). 홈 `jev_spend`의 PC 월 비용과 프로젝트 `judge_usage` 감사의 연결은 [[judge-service]]에 있다. 예약 Goal(`theora-lanes/lanes`, `theora-wiki/wiki` 등)은 보조 역할 run을 담는 행이며 일반 Goal 목록에서 제외된다. `theora-briefer` 예약 행은 새로 만들지 않지만 이미 있는 행과 그 이력은 `Open`이 지우지 않는다 (`core/store/briefings.go`의 `BriefGoal` 상수, [[roles-and-agent-loop]]). `task_inputs`는 tell·advisor 답·사람 답을 Task 입력 순서 하나로 모으는 표다(`schema.sql`; 이 흐름은 이 페이지가 자세히 다루지 않는다).

## Task 입력 준비 비트

`run_control.task_inputs_active`(0/1 CHECK, 기본 0, `core/store/schema.sql`)는 Task 입력 경로의 새 동작을 켜는 일회 표식이다. 사용자 설정도 실행 계약 번호도 아니다. 0이면 Tell의 미시작 거부와 입력 위치 보충 같은 준비 이전 의미가 그대로고, 1이면 입력이 큐에 직접 저장되고 구현 본 요청에 id 순으로 전달된다 (`docs/core/design/05-storage.md` §5.1·§5.3). 소비자는 `Store.TaskInputsActive`(`core/store/task_input.go`, 열이 없으면 false)와 SQL의 `task_inputs_active=1` 조건이다.

비트를 쓰는 production 경로는 둘이다. 하나는 쓰기 `Open`의 `ensureTaskInputs`(`core/store/task_input.go`)이며 열이 없으면 기본 0으로 더하고 `task_inputs_add` trigger·백필을 맞추되 **기존 값은 바꾸지 않는다**. 비트가 0인 동안에는 매 Open이 `fillTaskInputPositions`로 전달 위치만 보충하고(위치가 빈 입력의 Task 후보를 먼저 고른 뒤 그 Task의 요청만 JSON으로 읽는다, [[task-batch-execution]]), 이미 1이면 위치를 다시 해석하지 않는다. 다른 하나는 `Store.ActivateTaskInputs`이며 엔진 초기화만 부른다 ([[engine-process]]).

`ActivateTaskInputs`는 writer 잠금을 잡는 transaction 하나 안에서 비트를 **다시 읽고**, 이미 1이면 아무것도 하지 않고 끝낸다. 0이면 같은 transaction에서 최종 `fillTaskInputPositions`를 하고 이어 `UPDATE run_control SET task_inputs_active=1`을 해 함께 commit한다. 위치 보충과 비트 저장 사이에 구 writer가 입력을 끼워 넣을 수 없게 하려는 구조이며, 위치 보충·비트 저장·commit 어느 쪽이 실패해도 전체가 rollback되어 비트는 0으로 남는다. 비트가 켜진 뒤의 재호출·재Open은 활성 소비자가 아직 처리하지 않은 입력을 과거 성공으로 소진하지 않는다. 이 동작은 `core/store/task_input_activation_test.go`(`checkTaskInputActivationWriter`, `checkTaskInputActivationFailure`, 표는 `task_input_test.go`의 `TestTaskInputStorage` 사례 "activation writer serialization"·"activation position rollback"·"activation bit rollback")가 별도 연결의 writer 충돌(SQLite 코드 5)·rollback·재Open으로 검사한다.

이전에 초기화가 활성화 API를 불렀다가 운영에서 내린 비트를 재빌드·재시작이 다시 1로 만든 일이 있어 `input-cutover-rollback`이 그 API를 되돌렸다. `human-input-activation`(`enable-input`)은 `human-query-scope` 수리가 통합된 뒤 같은 API와 호출을 현재 소유 파일에 필요한 만큼만 복원했다. 수리한 조회(`scopedRunsSQL`·`runTaskSQL`, `runs_parent` 인덱스, `task_inputs_add` trigger)는 되돌리지 않았고 그 구조와 검증 소유는 [[human-question-scope]]에 있다. 설계가 요구한 실제 데이터 사본 검증의 원문은 이 위키가 읽을 수 있는 저장소 파일에서 찾지 못해 결과를 확인하지 못했다. 같은 설계가 운영 비트를 수동으로 먼저 켜지 않고 착륙 뒤 운영자가 실제 실행 revision·비트·네 API·입력 저장/전달·event 기록을 확인하게 한 것도 이 위키가 확인하지 못한 몫이다.

## 쓰기 소유

- Task 상태 전이는 `core/graph.Next`를 적용하는 store 메서드 한 곳이 소유한다 (`core/store/actions.go`, `tasks.go`). 실행 선택(`start`/`stop`/`restart`)은 `execution.go`가 `run_control`의 generation 검사와 함께 쓴다. `run_control`에는 `id`·`auto_start`·`command_generation`, 입력 준비 비트 `task_inputs_active`, 실패 판단 전환 표식 `attempt_choices_active`와 행 하나가 있다. 쓰기 `Open`의 `ensureExecutionSchema`가 행을 보장하고 옛 `mode`·`target`·`execution_contract` 열이 있으면 지운다 ([[task-lifecycle]], [[exec-control-selection]], [[fresh-attempt]]).
- Goal 우선순위는 `goals.priority`에 저장되고 순위를 바꾸는 모든 쓰기가 generation을 올린다. 그래야 엔진이 판단 도중 바뀐 순위를 알아챈다.
- Task 정의의 `switch_on_merge`(`tasks.switch_on_merge INTEGER NOT NULL DEFAULT 0`, 0·1만 허용)는 `checks`와 같은 경로로 오간다. 파서 `graph.ParseGoalSpec`(`core/graph/spec.go`)와 patch `parsePatchTasks`(`goal_patch.go`)가 bool만 받고, `Task.SwitchOnMerge`(`model.go`)를 `insertTask`(`tasks.go`)·`UpdateGoal`(`goal_update.go`, 변경 기록 note에 `switch_on_merge` 포함)가 저장하며 `goal show` 카드(`cmd/theora/goal_show.go`)가 되돌려 준다. 열이 없는 옛 DB는 `ensureDisplayColumns`(`core/store/seq.go`)가 채운다. 비교 arm 복사(`cmd/theora/compare.go`)도 이 값을 원본 Task에서 유지한다. 엔진이 이 값을 쓰는 방식은 [[engine-process]]를 본다.
- 계정 한도 최신값과 직접 관측 이력은 `quotas`·`quota_observations`에 기록된다. 응답 표본과 한도 이력의 조회·해석 경계는 [[usage-analysis]]에 있다.
- 설계 초안 정본은 `design_drafts`이고 등록 판정은 같은 Goal writer transaction에서 초안의 id·revision을 비교한다 ([[design-chat]]). Goal의 관련 Goal 목록은 `goals.related_goals` 열 하나이며 공통 schema transaction에서 `'[]'` 기본값으로 보충된다 ([[related-goals-context]]).
- 실패 판단 요청·적용과 모델 계획·첫 순환도 events note이며 별도 정본 표가 없다. source·결정·전이와 계획의 원자 적용은 [[fresh-attempt]]를 본다 (`core/store/attempt_advice.go`, `core/store/attempt_choice.go`, `core/store/model_turn.go`).
- 위키 note(`wiki_request`, `wiki_goals`, `wiki_commit`, `wiki_dropped`)는 runs/events의 note로 남는다 ([[project-wiki]]).
- 구현 결정(`{"decision":…}`), 후보 저장(`asset_candidate`), 게시 요청·결과(`asset_request`·`asset_result`), 스킬 선택(`skills`)도 새 표 없이 runs/events의 note다. `core/store/decisions.go`가 `(run, call_id)` 멱등 기록과 Task별 조회를, `asset_requests.go`의 `PendingAssetRequests`가 done Task의 미소비 게시 요청과 그 결과 note만 고르는 조회를 맡는다 ([[implementation-decisions]], [[agent-assets]]).
- `chat_marks(key,goal_id,task_id,at)` TABLE 하나가 대화 생성·삭제 중복 방지·넘김 소유·지시와 전달 첫 입력의 알림 출처를 담는다. 유효 key는 `newchat`·`forward`·`handover`·`handover-chat`·`handover-told`·`delivery:<대상 chat>:<대상 turn>`이고(넘김 계열 key는 조율자가 없어진 뒤에도 저장된 옛 넘김 대화의 이력을 위해 검사가 받아 준다, [[design-chat]]), 최종 BEFORE INSERT trigger `chat_marks_validate`가 key 모양을 검사한다 (`core/store/notice_data.go`의 `chatMarkSelect`). `Open`은 한 immediate transaction에서 옛 `chat_marks` VIEW·`telegram_messages`·`briefings` 표를 이 TABLE로 옮기고 지운다(chat_id·message_id가 모두 0인 유효 표식만 보존, `ensureNoticeSchema`). 표식은 대화를 지운 뒤에도 남아 삭제 중복 방지의 의미를 유지한다. 출처를 기록하지 않은 과거 턴에는 `delivery`를 소급해 쓰지 않는다. 이 표식을 읽는 알림 쪽은 [[push-notifications]]에 있다.
- 옛 Task 명령 승인(`run_request` note와 과거 Telegram 전송 기록)을 쓰는 writer·조회·타입은 없다. 승인 note는 지우지 않았고 `telegram_messages` 표는 위 이전에서 사라졌다. 그 기록은 이력으로만 열린다. 과거 `maestro` stage의 runs·events·사용량과 `task_inputs.maestro_run` 열도 역사 읽기를 위해 남아 있으며(`runs.stage` CHECK의 `maestro` 포함, 재구성 없음) 새 실행이나 현재 알림의 원천이 아니다 ([[roles-and-agent-loop]]의 "없어진 조율자"). 비서 승인 transaction은 `assistant_asks.go`가 직접 시작한다 ([[implementer-commands]]). 구현 run의 기대 Git 상태는 run note(`task_git_state`·`task_git_submit`·`task_git_capture`·`task_git_changed`)에 있고 새 표가 없다 ([[task-git-state]]).

## 읽기 전용과 변경 신호

`OpenReadOnly`(`core/store/read.go`)는 존재하는 일반 DB만 `mode=ro`로 열고 필요한 열이 없으면 `ErrReadSchemaUnsupported`로 해당 출처를 오류 출처로 제외한다. 프로세스 시작 때 한 번 `store.SetCommitNotifier`를 설정하면 쓰기 Store가 commit 뒤 `{project, tables}`를 알린다 (`core/store/changes.go`). 콘솔 Task 읽기 `ConsoleTasks`(`core/store/console.go`)는 상태와 `updated_at`을 한 SELECT 행에서 읽어 완료 전이가 겹쳐도 상태·시각이 같은 판본이게 한다. generation이나 priority는 이 일관성의 근거가 아니며 run·event까지 묶는 전역 snapshot도 아니다 ([[console-done-history]]). 알림은 사실 값이 아닌 **재조회 신호**이며 거짓 알림을 허용한다. 콘솔은 이를 변경 허브로 받아 SSE로 화면을 갱신한다 ([[console-ui]], [[engine-process]]).

## DB 밖 파일

실패 patch는 `.theora/salvage/`, 전체 tool 출력은 `.theora/outputs/`, worktree는 `.theora/worktrees/`, 비교 계약 사본은 `.theora/compare/contracts/<sha256>/`다. 큰 본문을 DB에 넣지 않는다.
