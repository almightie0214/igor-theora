---
description: 사람 질문·답 대기·입력 연결 조회가 대상 Task의 실행 계보만 읽는 Store 구조, 질문이 human_questions 표가 된 뒤의 소비자와 검증 소유 위치, 남은 확인을 설명한다
---

# 사람 질문 조회의 Task 범위 제한

`human-query-scope` Goal(`task-scope`, `boundary-checks`, `goal-review`)의 결과이고, 뒤이은 `cleanup-store`가 질문·답을 표로 옮기며 같은 범위 구조를 새 표 위에 유지했다. 설계는 `docs/design/human-query-scope.md`, 근본 원인과 회귀 소유 위치는 `docs/solutions/performance/task-scoped-human-input.md`에 있다. 이 페이지는 **현재 코드**가 어떻게 범위를 좁히는지와 그 이유를 적는다. 질문·입력 표의 전체 구조는 [[domain-tables]]에 있다.

## 무엇이 문제였나

사람 질문·답 대기·답 입력 연결은 모두 "대상 Task의 현재 실행에서 아직 답이 없는 질문"을 판정한다. 예전 구현은 질문을 events note(`human_question`)로 두고, 이미 대상 Task를 알면서도 전체 프로젝트의 `run_owners`(모든 루트에서 재귀한 귀속)와 root별 retry note JSON·prepare 경계를 먼저 계산한 뒤 마지막 SELECT에서만 Task 조건을 붙였다. 반환 행은 작아도 무관 Task의 run·큰 `model_request` 이력까지 읽는다. 콘솔 snapshot이 Task마다 같은 조회를 부르고, 입력 trigger와 `BeginAnswerWait` 같은 writer 안에서도 같은 SQL이 돌아 UI와 엔진 쓰기가 함께 느려질 수 있었다.

원인은 UI가 아니라 "소유 Task를 아는 호출이 전역 귀속을 먼저 계산한 책임 배치"다. 그래서 UI만 질문을 숨기거나 캐시하는 길, 질문 개수 상한, 타임아웃 증액, 이력 삭제는 택하지 않았다.

## 현재 구조: 한 소유 지점(`core/store`)

범위 선택은 `core/store/runs.go`에 있다.

- `scopedRunsSQL(columns, task)` — 바인딩된 `target_task`(goal/task)를 `MATERIALIZED` CTE로 먼저 고정하고 `runs_task`로 루트 후보를 제한한 뒤 `runs_parent`로 자손을 따라 내려간다. 공통 재귀 본체는 `runAttributionSQL`이다.
- `runTaskSQL(id)` — run에서 시작해 `parent_run`을 거슬러 올라 **루트 소유 Task**를 구한다. 자식 run의 goal/task 열은 lane 등 예약 저장 위치이지 소유 Task가 아니므로 쓰지 않는다.
- `attributedRunsSQL`은 전역 귀속이 실제로 필요한 소비자(`Usage`의 `usageRunsSQL`, `attempt_ledger.go` 등)만 남아 쓴다. 프로젝트 전체 집계의 의미는 Task 하나로 잘라내지 않았다.
- `core/store/schema.sql`의 `runs_parent` 인덱스는 자손 탐색이 전체 runs를 읽어 자동 인덱스를 만들지 않게 한다.

판정은 `core/store/human_question.go`가 소유한다.

- `humanExecutionSQL(task)` — 위 범위 안에서 "현재 실행"을 정한다. attempt 번호는 retry/reopen 뒤 재사용되므로 attempt만 비교하지 않고, 대상 Task의 최신 `operator_action`(retry·reopen) note 뒤의 루트 run과 새 `prepare` 경계(interrupted-only 준비는 새 실행으로 보지 않음)로 정하며 그 루트의 자식만 포함한다. 이 retry/reopen 경계는 아직 events note를 읽는 몇 안 되는 곳이다([[domain-tables]]의 "아직 note로 남은 것"). 같은 실행의 round 변경·stop/start·DB 재Open은 질문과 기한을 유지한다. 닫힌 Task의 `reopen`은 새 실행 경계이므로 이전 질문을 되살리지 않는다 ([[fresh-attempt]]).
- `humanQuestionsSQL(task)` — 위 실행의 `advisor` 자식 run과 짝인 `human_questions` 행 가운데 같은 Task에 그 질문을 가리키는 `human_answer` 입력(`task_inputs.source_question`)이 없는 것. 가장 작은 id가 답할 질문이다. 질문이 표가 된 뒤에는 note JSON 파싱이 없고 질문과 답의 연결이 외래키 조인이다.
- `HumanQuestions(ctx, ref)`는 `humanQuestionsListSQL`을 `?1,?2`로 바인딩해 읽고, `HumanQuestionsByTask`는 같은 판정을 `SELECT goal_id,id FROM tasks`로 모든 Task에 한 번 적용해 보드 snapshot이 Task마다 조회하지 않게 한다. 예전 입력 활성 비트가 0이면 `HumanQuestions`가 SQL을 실행하지 않던 분기는 비트와 함께 없어졌다.

## 소비자는 같은 판정을 쓴다

| 소비자 | 위치 | 범위를 정하는 방식 |
| --- | --- | --- |
| UI Task 행·받은편지함 | `cmd/theora/console_snapshot.go`(`HumanQuestionsByTask`), `console_inbox.go` | 보드 snapshot은 `HumanQuestionsByTask` 한 번 |
| 질문 유무·대기 시작·기한·답 후보 | `core/store/answer_wait.go`(`BeginAnswerWait`, `TaskAnswerWait`, `AnswerWaitInput`)와 `human_question.go`의 `HasHumanQuestion` | run으로는 `runTaskSQL("?1")`, Task로는 `humanTaskSQL`. `BeginAnswerWait`의 조회는 immediate writer transaction 안이다 |
| 검토자(advisor) 원천 | `core/store/advisor_questions.go`(`advisorSourcesSQL`, `AdvisorSources`) | `runTaskSQL("?1")`; 이전 root·lane의 허용된 원천만 현재 부모에 잇는다 |
| advisor 결과 입력 | `core/store/advisor_requests.go`(`advisorInputSQL`) | 부모 run의 `runTaskSQL`로 루트 소유 Task에 직접 연결 |
| Task 질문 표시·대화 reset | `core/store/task_chat.go`(`putTaskQuestion`, `taskQuestionSourceSQL`), `design_checkpoint.go`(`ResetDesignChat`, `taskQuestionResetSQL`) | 연결된 대화의 Task를 먼저 정한 뒤 `humanQuestionsSQL(humanTaskSQL)`. 일반 설계 대화에는 Task 질문 계보를 만들지 않는다 |
| 사람 입력 연결 | `core/store/task_input.go`(`Tell`), `task_chat_answer.go`(`AnswerTaskChat`) | trigger가 아니다. `Tell`은 같은 transaction의 `INSERT … SELECT`가 `humanQuestionsSQL`의 최소 미답 질문을 `human_answer`로 연결하고, `AnswerTaskChat`은 명시한 질문이 현재 미답인지 같은 SQL로 확인한 뒤 쓴다 |

예전에는 `task_inputs_add` trigger가 이벤트 INSERT 안에서 같은 판정을 실행했다. 지금은 trigger와 note 기반 입력(`operator_message`, `task_chat_answer`)이 없고 `Tell`·`AnswerTaskChat`이 직접 `task_inputs`에 쓴다. 질문 해소와 입력 저장을 transaction 밖 선조회로 나누지 않는 이유는, 나누면 비용은 줄어도 답 신원과 rollback 원자성이 깨지기 때문이다.

## 검증이 놓인 곳

기존 top-level 계약에 하위 사례를 보강했고 새 계측 프레임워크나 비용 상한은 만들지 않았다. 표의 정본은 `docs/core/TESTS.md`다.

- 범위 제한의 기계적 증거는 Store의 production 질의 `EXPLAIN QUERY PLAN` 검사다. `core/store/human_question_scope_test.go`의 `checkHumanQuestionScope`가 작은 대상 Task를 고정하고 무관 root·중첩 자식·retry note·큰 `model_request`와 무관한 `human_questions`·`advisor_questions`를 늘리며(`seedHumanQuestionNoise`) 결과 불변을 확인한다. `checkHumanQuestionPlans`는 list·has·현재 writer·wait·답 입력·표시 writer·reset writer 일곱 질의를 각각 `humanQuestionPlan`으로 분석해, 재귀 전에 `runs_task` 후보 제한이 없거나 자동 자식 인덱스·`events_kind`/전체 `events` scan이 있으면 실패시킨다. 작은 fixture의 벽시계 timeout은 범위 제한의 증거가 아니다.
- 질문 순서·실행 경계·원자성은 `core/store/human_question_test.go`, `human_question_execution_test.go`, `task_input_test.go`·`task_input_wait_test.go`, `advisor_flow_test.go`, `task_chat_test.go`(계약 이름 `TestHumanQuestionInput`, `TestTaskInputStorage`, `TestTaskInputDelivery`, `TestAdvisorFlow`, `TestTaskQuestionStorage`)가 맡는다.
- 소비 통합은 엔진의 `TestHumanAnswerWait`(`core/engine/answer_wait_scope_test.go`, `answer_wait_test.go`), `TestAdvisorRun`·`TestAdvisorFlow`, `TestTaskChatContext`, `TestTaskStop`, `TestRestart`와 UI의 `TestConsoleInbox`(`cmd/theora/console_inbox_contract_test.go`), `TestConsoleData`(`console_project_data_contract_test.go`)가 scripted provider·임시 DB·HTTP로 확인한다.

## 확인하지 못한 것과 하지 않기로 한 것

- 이 위키는 위 테스트를 실행하지 않았고 실제 운영 DB 사본의 수행 시간·개선 배율도 확인하지 못했다. 설계의 "90초 안에 끝나지 않았다"는 진단은 설계 자료의 서술이며 이 Goal에서 재측정하지 않았다고 설계가 밝힌다.
- 콘솔 snapshot의 Task별 반복은 `HumanQuestionsByTask` 한 번으로 모였지만, 전체 snapshot 비용이 실제 사본에서 충분히 작아졌는지의 측정은 읽지 못했다.
- DB/이력 삭제·`VACUUM`, 새 캐시·connection pool, 타임아웃·질문 상한 증액, 질문 숨김, 사용량 집계 의미 변경은 하지 않기로 했다.
- 소스에 수리가 있다는 것과 살아 있는 runtime이 포함한다는 것은 다르다. 후보 gate 통과도 실제 binary revision의 조상 관계 확인을 대신하지 않는다 ([[engine-process]]).
- 예전 입력 활성화 표식(`task_inputs_active`)과 그 `ActivateTaskInputs` 호출은 `cleanup-store`에서 사라졌다 ([[storage-sqlite]]). 이 Goal 때 설계가 요구했던 실제 DB 사본 검증의 원문과 결과는 이 위키가 읽을 수 있는 저장소 파일에서 찾지 못했다.

## 관련 페이지

[[task-question-chat]] — Task 대화 표시·명시 id 답 접수·전달과 받은편지함. [[domain-tables]] — 질문·입력·대기 표. [[storage-sqlite]] — `runs_parent` 인덱스를 포함한 저장 구조. [[engine-process]] — 초기화와 admission. [[roles-and-agent-loop]] — advisor 자식 run의 위치. [[console-board-and-detail]] — 보드가 Task 질문을 표시하는 화면 쪽. [[recent-goals]] — 이 Goal의 결과 줄.
