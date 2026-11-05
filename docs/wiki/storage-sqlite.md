---
description: core/store의 SQLite 구성, schema.sql 정본과 user_version 확인 Open, 표 그룹, 단일 writer 규칙, 읽기 전용 연결과 커밋 알림, DB 밖 파일을 설명한다
---

# 저장소 (SQLite)

정본은 `docs/core/design/05-storage.md`(§5)이고 구현은 `core/store/`다. 스키마의 정본은 `core/store/schema.sql` 하나이며, Go 코드에는 표를 더하거나 열을 보충하는 설치 코드가 없다. 정리 Goal `cleanup-store`(설계 문서는 지워졌다)가 옛 보충 코드·입력 활성화 표식·여러 사용량 저장소를 걷어내고 사용량과 도메인 상태를 표로 옮긴 결과가 아래다.

## DB 위치

- 프로젝트 실행 자료(Goal·Task·run·events·사용량·도메인 상태·설계 대화)는 `<project>/.theora/data/core.sqlite3`.
- PC·계정 단위 사용량 관측(`quotas`)은 홈 `~/.theora/data/core.sqlite3`. 호스트의 provider 하나가 홈 Store를 공유하고 콘솔 계정·한도 화면도 이것을 읽는다 ([[providers-and-accounts]]). 판정 월 비용은 홈이 아니라 프로젝트 `usage`의 합산이다 ([[usage-table]]).

## Open: 스키마 적용과 판본 확인

`Open`(`core/store/store.go`)은 다음 순서다.

1. 연결마다 `journal_mode=WAL; foreign_keys=ON; busy_timeout=5000`, 연결 수는 하나(`SetMaxOpenConns(1)`)다. 쓰기 연결은 `_txlock=immediate`라 `BeginTx`가 writer 잠금을 바로 잡는다. 읽다가 쓰기로 넘어갈 때 다른 프로세스가 끼어들어 실패하는 일을 없애려는 것이다.
2. 그 transaction 안에서 `PRAGMA user_version`을 읽는다. **0이고 `sqlite_master`에 표가 없으면** 새 DB, **2이면** 기존 DB로 보고 `schema.sql` 전체를 실행한다. 0인데 표가 있거나 2가 아니면 `DB 초기화 필요: user_version=N (expected 2)` 오류로 거부한다. Go 상수 `schemaVersion`과 `schema.sql`의 마지막 줄 `PRAGMA user_version = 2;`이 같은 값이어야 한다 (`core/store/contract_store_schema_test.go`가 새 DB의 값을, `contract_store_open_test.go`가 empty/기존/미지원 판본을 검사한다).
3. commit 뒤 `PRAGMA optimize=0x10012`(조회하지 않은 표도 후보로 보고, 필요한 분석만, 임시 analysis limit)를 실행한다. 예전의 무조건 전체 `ANALYZE`는 요청마다 Open하는 콘솔 쓰기의 비용이어서 바꿨다. 한편 `schema_version`이 바뀐 statement 뒤에는 같은 연결에서 곧바로 `ANALYZE`해 새 인덱스와 통계를 같은 commit으로 공개한다(`core/store/changes.go`). 통계 없는 인덱스는 플래너가 선택도를 모른 채 계획을 뒤집을 수 있기 때문이다. 자세한 이유와 알림 조회·입력 위치 보충을 줄인 이력은 [[task-batch-execution]]에 있다.

`schema.sql`의 문장은 모두 `IF NOT EXISTS`·`INSERT OR IGNORE`라 이미 있는 DB에 다시 실행해도 같다. 그러나 이미 있는 표의 열은 바꾸지 않으므로, **기존 표의 정의를 바꾸는 변경은 판본 숫자를 올리고 DB를 새로 만드는 일**이다. 예전에는 직전 설치 바이너리가 같은 DB를 계속 열 수 있도록 열 삭제·값 의미 변경을 여러 판본에 나눠 했지만([[exec-control-selection]]), 지금은 판본이 맞지 않으면 열기를 거부하는 단순한 규칙이다. 기존 DB를 초기화하는 절차 자체와 그 실행 결과는 이 위키가 읽은 코드 밖에 있어 확인하지 못했다. 설계는 D 번호·질문 id가 초기화 뒤 1부터 다시 세어진다고 적는다.

## 표 그룹 (`schema.sql`)

| 그룹 | 표 |
| --- | --- |
| 작업 그래프 | `goals`, `tasks`, `task_edges` |
| 실행 증거 | `runs`, `events`, `usage` — 호출 하나가 행 하나 ([[usage-table]]) |
| 결정·질문 | `decisions`, `advisor_questions`, `advisor_requests`, `human_questions` ([[domain-tables]]) |
| Task 입력·대기 | `task_inputs`, `answer_waits` |
| 실패 판단 | `attempt_advice` |
| 계정 | `quotas`, `quota_observations` |
| 대화 표식 | `chat_marks` |
| 실행 제어 | `run_control` |
| 설계 대화 | `design_chats`, `design_drafts`, `design_turns`, `design_attachments` |

표 개수의 규모 예산은 없다 ([[gate-and-quality-rules]]). 예약 Goal 중 `theora-designer`·`theora-retro`·`theora-lanes`는 `schema.sql`이 `INSERT OR IGNORE`로 만들고, `theora-check`·`theora-wiki` 행은 필요할 때 만들어진다(스키마 파일 주석). 예약 행은 일반 Goal 목록에서 제외된다. `theora-briefer` 예약 행을 만들던 스키마 문장과 `BriefGoal` 상수는 없다(`core/store`에서 검색되지 않음, [[roles-and-agent-loop]]). 없어진 것: `model_usage`, `judge_usage`, 홈 `jev_spend`, `runs`의 토큰 열과 `cache` 열, `task_inputs`의 `source_event`·`maestro_run`, `run_control`의 `task_inputs_active`·`attempt_choices_active`, `task_inputs_add`·`runs_cache_add`·`model_usage_add` trigger. `task_inputs`는 tell·advisor 답·redirect·사람 답을 Task 입력 순서 하나로 모으는 유일한 정본이다 (`kind` CHECK 네 값).

## 지워진 입력 활성화 표식

예전에는 Task 입력 경로의 새 동작을 `run_control.task_inputs_active`, 실패 판단 전환을 `attempt_choices_active` 표식으로 켜고 엔진 초기화(`resetTasks`)가 `ActivateTaskInputs`·`ActivateAttemptChoices`로 1을 확정했다. 입력과 실패 판단이 각자의 표로 옮겨 가 분기가 필요 없어지면서 두 열, 그 활성화 API, 입력 위치 보충(`fillTaskInputPositions`), 호출 지점이 모두 사라졌다. `run_control`의 열은 `id`·`auto_start`·`command_generation`뿐이다. 현재 `Engine.resetTasks`는 `validateDeps` → `mainRemote` → 임시 정리 → 자산 상태 → 보조 run 초기화 → 멈춘 비교 arm 중단 → 실행 중 Task의 열린 run 닫기(`resetRunningTasks`, Task는 `running` 그대로) → 통합 준비 → `resetTaskQuestions` 순이다 (`core/engine/reset.go`, [[engine-process]]).

## 쓰기 소유

- Task 상태 전이는 `core/graph.Next`를 적용하는 store 메서드 한 곳이 소유한다 (`core/store/actions.go`, `tasks.go`). 실행 선택(`start`/`stop`/`restart`)은 `execution.go`가 `run_control`의 generation 검사와 함께 쓴다. `run_control` 행 하나는 `schema.sql`이 `INSERT OR IGNORE`로 보장한다 ([[task-lifecycle]], [[exec-control-selection]], [[fresh-attempt]]).
- Goal 우선순위는 `goals.priority`에 저장되고 순위를 바꾸는 모든 쓰기가 generation을 올린다. 그래야 엔진이 판단 도중 바뀐 순위를 알아챈다.
- Task 정의의 `switch_on_merge`는 없다. `tasks` 표에 그 열이 없고(`schema.sql`), 카드 파서 `graph.ParseGoalSpec`(`core/graph/spec.go`)의 Task 필드 허용 목록(`id title spec deps touches brief allowed checks`)과 patch `parsePatchTasks`(`goal_patch.go`)도 그 이름을 필드로 알지 못한다(허용 목록에 없음). 저장·변경 기록(`insertTask`, `UpdateGoal`)·`goal show` 카드·비교 arm 복사가 모두 이 값을 다루지 않는다. 이 값이 필요했던 실행 바이너리 revision 게이트가 지워졌기 때문이다 ([[engine-process]]의 "지워진 장치").
- 계정 한도 최신값과 직접 관측 이력은 `quotas`·`quota_observations`에 기록된다. 응답 표본과 한도 이력의 조회·해석 경계는 [[usage-analysis]]에 있다.
- 설계 초안 정본은 `design_drafts`이고 등록 판정은 같은 Goal writer transaction에서 초안의 id·revision을 비교한다 ([[design-chat]]). Goal의 관련 Goal 목록은 `goals.related_goals TEXT NOT NULL DEFAULT '[]'` 열 하나다 ([[related-goals-context]]).
- 실패 선택 요청·적용은 `attempt_advice` 표다. 모델 계획(`model_turn`)은 아직 events note이고, 재시도·분할 적용 transaction이 source run에 받은편지함 알림 note `failure_choice`를 함께 쓴다(인덱스 `events_failure_choices`, 예전 `model_cycle` note는 없다) ([[fresh-attempt]]; `core/store/attempt_advice.go`, `attempt_choice.go`, `model_turn.go`, `design_notices.go`).
- 위키 요청 순서와 실패 횟수는 `goals.wiki_request`·`wiki_failures`, issue 사본 본문 hash와 닫힘 상태는 `goals.issue_card`·`issue_closed`, Task 댓글 전송 여부는 `tasks.issue_noted`다. 상태 비교와 재시도는 [[project-wiki]]와 [[git-and-publishing]]에 있다 (`core/store/wiki.go`, `core/store/goal_issue.go`).
- 구현 결정은 `decisions` 표다([[implementation-decisions]]). 위키 run note(`wiki_goals`, `wiki_commit`, `wiki_dropped`), 후보 저장(`asset_candidate`), 게시 요청·결과(`asset_request`·`asset_result`), 스킬 선택(`skills`)은 runs/events의 note로 남는다. `asset_requests.go`의 `PendingAssetRequests`가 done Task의 미소비 게시 요청과 그 결과 note만 고른다 ([[agent-assets]], [[project-wiki]]).
- `chat_marks(key,goal_id,task_id,at)` TABLE 하나가 대화 생성·삭제 중복 방지·넘김 소유·지시와 전달 첫 입력의 알림 출처를 담는다. 유효 key는 `newchat`·`forward`·`handover`·`handover-chat`·`handover-told`·`delivery:<대상 chat>:<대상 turn>`이고(넘김 계열 key는 조율자가 없어진 뒤에도 저장된 옛 넘김 대화의 이력을 위해 검사가 받아 준다, [[design-chat]]), `schema.sql`의 BEFORE INSERT trigger `chat_marks_validate`가 key 모양을 검사한다 (`core/store/notice_data.go`의 `chatMarkSelect`). 표식은 대화를 지운 뒤에도 남아 삭제 중복 방지의 의미를 유지한다. 출처를 기록하지 않은 과거 턴에는 `delivery`를 소급해 쓰지 않는다. 이 표식을 읽는 알림 쪽은 [[push-notifications]]에 있다.
- 옛 Task 명령 승인(`run_request` note)을 쓰는 writer·조회·타입은 없다. `runs.stage` CHECK에는 지금 `maestro`도 `brief`도 없다(`prepare implement capture gate review merge curate goal_review design retro design_review check wiki grade advisor`). 그 stage 행이 남아 있는 옛 DB가 이 코드에서 어떻게 되는지는 `Open`이 기존 표를 바꾸지 않는다는 위의 규칙에 따른다 ([[roles-and-agent-loop]]의 "없어진 조율자"). 비서 승인 transaction은 `assistant_asks.go`가 직접 시작한다 ([[implementer-commands]]). 예전에 run note로 기록하던 기대 Git 상태(`task_git_*`)와 이를 재생하는 코드는 지워졌다 ([[task-git-state]]).
- 결정·질문·입력·대기·실패 판단의 현재 상태를 찾을 때는 `events`가 아니라 위 표를 본다. 생산 코드의 `events` note는 실행 로그와 위에 나열한 남은 note의 저장소다 ([[domain-tables]]).

## run 이벤트와 run 헤더 읽기는 필요한 행만 (`engine-note-reads`)

`events`는 run마다 모델 요청·응답·도구 호출 행이 쌓이는 표인데(`kind`는 `model_request`·`model_response`·`tool_call`·`tool_result`·`note`, `schema.sql`의 CHECK), 읽는 쪽이 필요한 종류는 보통 한두 가지다. 그래서 읽기가 쓰는 행만 가져온다.

- **`Store.Events(ctx, runID, kinds...)`** (`core/store/events.go`): `kinds`를 주면 질의에 `kind IN (…)`(값은 바인딩)을 붙여 요청한 종류의 행만 `seq` 순으로 읽고, 나머지 행은 시각 해석 같은 디코딩에 닿지도 않는다. 조건 열 `run_id`·`kind`에는 인덱스 `events_run_kind`가 선언돼 있다(`schema.sql`). `kinds`가 없으면 그 run의 모든 행을 읽는다. `core/store/contract_task_logs_test.go`의 `checkRunNotes`가 요청하지 않은 종류의 `at`을 망가뜨려 놓고도 note·tool_result 읽기가 통과해야 함을 고정한다.
- **엔진·콘솔 호출부는 자기 종류만 요청한다.** `note`만 읽는 곳은 `retro.go`(`RetroHistory`의 트리거 note, 이 함수를 `retro_admission.go`의 `retroAdmission`과 `planRetroWake`·콘솔 `consoleRetroSettings`가 부른다), `lessons.go`, `relevant_used.go`, `skill_select.go`, `task_stop.go`, `curator.go`, `wiki.go`, `asset_publish.go`, `asset_review.go`의 `reviewAssetNotes`, 콘솔의 `cmd/theora/console_assistant.go`(`assistantTurnFields`)다. `tool_result`만 읽는 곳은 `submit_scope.go`(`storedSubmitNotice`)와 `asset_review.go`의 `joinedAssetLanes`다. `attempt_advice.go`의 `attemptAdviceHistory`는 note와 `model_response` 둘만 읽는다. 반대로 `cache_refresh.go`·`designer.go`·`designer_continue.go`·`model_turn.go`는 코드상 종류 제한 없이 읽는다(grep으로만 확인했고 좁히지 않은 이유는 읽지 않았다).
- **화면 run 헤더**는 `Store.ScreenRuns(ctx, ids, after)`다. 자세한 규칙은 [[screen-demand-read]]의 "출처 읽기의 증분 범위"에 있다.

호출부가 note 하나만 필요한데 모든 행을 가져와 걸러 내면 모델 호출이 많은 run일수록 읽는 행과 디코딩이 늘어난다. 이 구조는 그 양을 필요한 행으로 줄이는 쪽이라고 읽히지만 시간·행 수 이득은 이 위키가 측정하지 않았다.

## 엔진 wake의 일괄 읽기

엔진 Tick은 Goal·Task 수에 비례하는 쿼리를 쓰지 않는다 (DESIGN §16). `Store.Graph`는 `tasks`와 `task_edges`에서 `reservedGoals`(`theora-designer`·`theora-retro`·`theora-lanes`·`theora-check`·`theora-wiki`)를 뺀 행을 문장 두 개로 읽고, `Store.TaskSelections`는 `tasks`와 `goals`를 조인한 한 문장으로 `{goal, task}`별 선택·generation·최초 요청 순서를 읽는다. 예약 Goal에서 오는 교차 Goal 의존 edge는 그것을 가진 Goal의 `goal_id`에 속해 그대로 들어온다. 쓰는 곳과 이유는 [[task-lifecycle]]의 "스케줄러"에 있다 (`core/store/tasks.go`, `core/store/execution_schema.go`).

## 읽기 전용과 변경 신호

`OpenReadOnly`(`core/store/read.go`)는 존재하는 일반 DB만 `mode=ro`로 열고 schema를 적용하지 않으며 `user_version`이 `schemaVersion`과 다르면 `DB 초기화 필요` 오류로 닫는다(예전의 열 존재 검사와 `ErrReadSchemaUnsupported`는 없다). 여러 프로젝트를 합산하는 읽기는 이 오류를 읽지 못한 출처로 돌려준다(사용량 분석은 출처별 `error`와 `partial`, Jev 월 상한은 판정 건너뜀, [[usage-table]]). 프로세스 시작 때 한 번 `store.SetCommitNotifier`를 설정하면 쓰기 Store가 commit 뒤 `{project, tables}`를 알린다 (`core/store/changes.go`). 콘솔 Task 읽기 `ConsoleTasks`(`core/store/console.go`)는 상태와 `updated_at`을 한 SELECT 행에서 읽어 완료 전이가 겹쳐도 상태·시각이 같은 판본이게 한다. generation이나 priority는 이 일관성의 근거가 아니며 run·event까지 묶는 전역 snapshot도 아니다 ([[console-done-history]]). 알림은 사실 값이 아닌 **재조회 신호**이며 거짓 알림을 허용한다. 콘솔은 이를 변경 허브로 받아 SSE로 화면을 갱신한다 ([[console-ui]], [[engine-process]]). 사용량 패널은 표 신호 `usage`로 갱신되며 지운 `judge_usage`를 구독하지 않는다 (`cmd/theora/console/console.js.d/70-screen.js`).

## DB 밖 파일

실패 patch는 `.theora/salvage/`, 전체 tool 출력은 `.theora/outputs/`, worktree는 `.theora/worktrees/`, 비교 계약 사본은 `.theora/compare/contracts/<sha256>/`다. 큰 본문을 DB에 넣지 않는다.
