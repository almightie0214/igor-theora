---
description: 결정·advisor 질문·advisor 요청·사람 질문·Task 입력·답 대기·실패 선택이 events note가 아니라 각자의 표에 있는 현재 구조, 쓰는 곳과 읽는 곳, 남은 note를 설명한다
---

# 도메인 상태 표

설계는 `docs/design/cleanup-store.md` §1-3, §2의 "도메인 표" 절(Goal `cleanup-store`의 정리 b)이다. 이 페이지는 **현재 코드**에서 구현 결정·검토자(advisor) 질문과 요청·사람 질문·Task 입력·답 대기·실패 선택 상태가 어디에 있는지를 적는다. 예전에는 이 상태를 `events`의 note JSON(`decision`, `advisor_question`, `advisor_request`, `human_question`, `operator_message`, `answer_wait`, `attempt_advice` 등)에서 SQL JSON 함수로 다시 읽었다. 지금 `core/store`와 `core/engine`은 그 상태를 note에서 읽지 않으며 `events`는 실행 로그다. 사용량 표는 [[usage-table]], 저장 전체는 [[storage-sqlite]]에 있다.

## 표와 소유 파일

| 표 | 한 행 | 쓰는 곳 | 읽는 곳 |
| --- | --- | --- | --- |
| `decisions` | 구현자 결정 하나, 또는 실패 분할 작성자의 선택(`split`). `id`가 화면의 `D<id>`다 | `recordDecision`(`core/store/decisions.go`: `(run_id, call_id)`가 같으면 내용 비교로 멱등, 다르면 `DecisionInputError`), 실패 선택은 `recordAttemptChoice` | `Decisions`·`decisionRows`, `decision_view.go`의 목록·상세, `decision_history.go`, `decision_links.go`, 엔진 `decisions.go`·`decision_advisor.go` |
| `advisor_questions` | 구현 run이 검토자에게 한 질문 | `RecordDecisionQuestion`(`advisor_questions.go`) | `AdvisorSources`, `AdvisorHistory` |
| `advisor_requests` | advisor 자식 run 하나. 출처가 결정·질문·실패 run 중 정확히 하나(CHECK) | `startAdvisorTx`(`advisor_requests.go`), 같은 출처의 반복 요청은 `priorAdvisor`가 앞 자식을 재사용 | `advisorRequest`, 답 연결, `decisionAdvice`, 실패 선택 |
| `human_questions` | 사람에게 가는 질문 하나(`advisor_run`이 유일) | `linkHumanQuestion`(`human_question.go`), advisor 종료 transaction 안 | `HumanQuestions`·`HumanQuestionsByTask`, Task 대화, 받은편지함, 회고 |
| `task_inputs` | tell·advisor 답·redirect·사람 답 하나 | `Tell`(`task_input.go`), `AnswerTaskChat`(`task_chat_answer.go`), `linkAdvisorResult`의 `advisorInputSQL` | `taskInputProjection`(`task_input_delivery.go`), 답 대기, 실패 후속 |
| `answer_waits` | 사람 질문 하나에 대한 구현 run의 답 대기 | `BeginAnswerWait`(`answer_wait.go`) | `TaskAnswerWait`, `AnswerWaitInput` |
| `attempt_advice` | 소진 실패한 루트 run의 실패 선택 요청과 적용 결과 | `RecordAttemptAdvice`·`StartAttemptAdvice`(`attempt_advice.go`), 적용은 `attempt_choice.go`(재시도)·`attempt_split.go`(분할) | `PendingAttemptChoice`, `attemptChoiceApplied` |

선언은 `core/store/schema.sql`이다. 출처 열은 외래키라 "요청 본문이 출처 note와 같아야 한다" 같은 비교 검사가 필요 없다.

## 흐름

- **결정과 질문.** 구현자의 `record_decision`은 `decisions` 행이 된다(`source_decision`·`source_input`은 다른 D나 Task 입력을 가리키는 참조로, `decision_links.go`가 같은 Goal·Task 소속과 전달 여부를 검증한다). 검토자에게 보낸 질문은 `advisor_questions`다. 결정 기록 규칙은 [[implementation-decisions]], 화면은 [[decision-view]]에 있다.
- **advisor 요청과 종료.** `StartAdvisor`가 자식 run과 `advisor_requests` 행을 한 transaction으로 만든다. 자식이 끝나면 `finishAdvisor`가 `finishRun`과 `linkAdvisorResult`를 같은 transaction에서 실행한다: 실패 분할은 `split` 선택을 `decisions`에 기록하고(`recordAttemptChoice`), 구현 중 질문의 `human` 판정은 `human_questions`에 넣고, 그 밖의 결과(`answer`·`redirect`, 실패로 끝난 advisor의 오류 결과)는 `task_inputs`에 넣는다(`ok`는 입력 없음). 예전에 끝난 advisor run 전체를 시작마다 다시 연결하던 `LinkAdvisorInputs`는 이 구조로 필요가 없어져 없어졌다.
- **사람 답.** `Tell`은 `humanQuestionsSQL`로 가장 오래된 미답 질문을 한 문장 안에서 찾아 있으면 `human_answer`(+`source_question`), 없으면 `tell`로 `INSERT`한다. `AnswerTaskChat`은 명시한 질문에 `human_answer`를 쓰고 접수한 설계 턴을 `source_turn`에 남긴다. `task_inputs.source_turn`은 방이 삭제된 뒤에도 남는 턴 신원이라 외래키가 없다(`design_turns.id`가 AUTOINCREMENT여서). 유일 인덱스 `task_inputs_answer`(질문당 사람 답 하나)와 `task_inputs_advisor`(advisor run당 답 하나)가 중복 접수를 막고 `task_inputs_add` trigger와 `operator_message`·`task_chat_answer` note는 없다. `Tell`의 `by`는 검사만 하고 저장하지 않는다.
- **전달.** `AppendTaskRequest`는 `model_request` 이벤트 기록과 `task_inputs.delivered_run` 표시, 해당 `answer_waits.ended_at` 채움을 한 transaction으로 한다. 표시와 요청이 따로 어긋나지 않게 하는 경계다.
- **답 대기.** `BeginAnswerWait`는 `INSERT … ON CONFLICT(question_id) DO UPDATE SET run_id, ended_at=NULL`이라 같은 질문은 처음 기한을 유지한다. `TaskAnswerWait`는 events를 훑지 않고 `ended_at IS NULL`인 행을 읽는다.
- **실패 선택.** `attempt_advice`는 실패한 루트 run을 기본키로 정의 hash·명령 세대를 두고(사람 답 입력 열 `answer_input`은 없다), 적용 때 `applied_verdict`(`continue`/`split`)와 `applied_at`이 함께 채워지고 `applied_decision`은 `split`일 때만 채워진다(CHECK `(applied_verdict IS NULL) = (applied_at IS NULL) AND (applied_decision IS NULL) = (applied_verdict IS NOT 'split')`). 재시도에는 결정 기록이 없다. 흐름은 [[fresh-attempt]]에 있다.
- **검토자 packet의 원천.** `AdvisorSources`·`AdvisorHistory`가 돌려주는 `Event`는 표의 투영이다. `Seq`는 표의 id이고 payload는 요청 시점의 투영이며 events note가 아니다(`advisorQuestionPayload`·`advisorDecisionPayload` 주석).

## 사람 질문 범위 조회는 그대로다

"현재 실행에서 아직 답이 없는 질문" 판정(`humanExecutionSQL`·`humanQuestionsSQL`)은 대상 Task의 루트 후보에서 시작한다는 구조를 유지하고 note JSON 대신 `human_questions`와 `task_inputs`를 조인한다. 그 이유와 소비자는 [[human-question-scope]]에 있다. 콘솔 받은편지함의 Task별 반복 조회는 `HumanQuestionsByTask` 한 번으로 모았다(`human_question.go`, 설계 9-2). 이 조회는 모든 Task에 같은 실행 범위를 한 번 적용한다.

## 아직 note로 남은 것

모든 note가 없어진 것은 아니다. `operator_action`(reopen 경계, `human_question.go`가 읽는다), 실패 선택 알림(`failure_choice`, source run에 붙는 note이며 `FailureChoiceNotices`가 읽는다), 착륙 확인 요청·결과, 위키 note, 자산 후보·게시(`asset_*`), 비서 관련 note와 `provider_tried`(로그로 남고 `usage` 행도 함께 쓰인다)는 여전히 runs/events의 note다. 모델 순환 전용 `model_cycle` note는 실패 선택 알림으로 흡수되어 코드에 없다.

## 확인하지 못한 것

설계는 D 번호와 질문 id를 DB 초기화 뒤 1부터 다시 센다고 하고 이력 이전을 하지 않는다고 적었다(§5). 이 위키는 그 초기화 절차의 실행 결과를 읽지 못했다. 위 표의 동작은 코드를 읽어 적은 것이며 테스트를 실행하지 않았다.
