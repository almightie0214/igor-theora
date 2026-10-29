---
description: Task별 사람 질문의 게시, 대화 문맥 보호, 명시적 답 접수와 전달 및 알림 경계를 설명한다
---

# Task 질문과 대화

사람이 해야 할 선택이나 행동은 구현 중 검토자(advisor)가 질문하고, 사람과의 왕복 및 확정 답 접수는 설계자가 맡는다. 최종 독립 검토와 역할을 합치지 않는다. 설계의 결정과 제외 범위는 `docs/design/escalate-chat.md` §0–§6, 공통 대화는 [[design-chat]], 현재 미답과 실행 계보의 판정은 [[human-question-scope]]에 있다.

## 질문에서 표시까지

- `core/agent/advisor.go`의 `submit_advice`는 새 `human` 결과에 `login`, `account`, `outcome` 중 범주와 공백이 아닌 한 줄 `need`, `reason`, `recommendation`을 요구한다. CR·LF·NUL과 잘못된 UTF-8을 거부하고 Task 번호와 현재 언어 라벨을 붙인 각 완성 줄이 120 Unicode rune을 넘으면 같은 자식에서 수정하게 한다. 검증 시 `lang.Current()`로 만든 `Display`가 저장까지 이어지므로 나중 언어 변경으로 원문을 다시 만들지 않는다. 기술 선택이나 검사 실패를 사람 몫으로 미루는 것은 역할 계약의 판단 문제이며 형식 검증만으로 사람 몫임이 증명되지는 않는다.
- 정본은 advisor의 `human_question` event와 Task 입력이다. `core/engine/task_chat.go`의 `storeTaskAdvice`와 `core/store/task_chat.go`의 `FinishTaskAdvisor`는 정상 경로에서 결과·질문과 표시 연결을 한 transaction에 확정한다. 설정을 읽지 못하면 정본 결과를 남기고 표시 보충을 기다린다. reset의 `CompleteTaskQuestion`은 writer 안에서 현재 미답과 기존 표시를 다시 검사해 이미 해소·폐기된 미표시 질문을 되살리지 않는다. 실제 오류와 본문·소유 충돌은 숨기지 않는다.
- `design_chats`의 Task 소유 키는 프로젝트의 같은 Task에 하나의 방을 연결하며 등록용 Goal 연결과 다르다. `task_question` 완료 턴의 `task_question_seq`는 정본 event를 가리키는 표시다. run 없는 이 턴은 설계자를 자동 실행하지 않는다. 새 방은 초기 모델·mode만 가져오고 `folders=[]`로 시작하며, 기존 방의 모델·mode·명시 폴더는 후속 게시로 덮지 않는다. 미완료 Task의 방은 정지나 선택 해제만으로 삭제할 수 없다. 저장 및 삭제 보호는 `core/store/task_chat.go`, `core/store/task_chat_schema.go`, `core/store/design_drafts.go`에 있다.
- 기존 미답 보충은 저장된 원문과 시각을 사용한다. 새 세 줄 제한이나 범주를 과거 질문에 소급하지 않는다.

## 문맥과 접수

`core/engine/assistant.go`와 `task_chat_context.go`는 질문을 사용자 요청이나 설계자의 이전 답이 아닌 Task·정본 seq가 붙은 다른 agent 자료로 조립한다. 실제로 실린 질문은 run이 없어도 오염으로 취급하고 PC 행동에 기존 보호를 적용한다. `chat_checkpoint.go`는 질문을 요약할 때도 오염을 checkpoint에 남긴다. `core/store/design_checkpoint.go`의 `ResetDesignChat`은 현재 미답의 압축 표시를 저장 상태에서 풀고 `context_version`을 원자적으로 올린다. `designer_continue.go`는 이어받는 사슬 판본을 비교하고 `CompactDesignChat`은 요약 시작 판본이 바뀌면 게시를 거부한다. packet 사본만 고치면 이어받기와 압축이 서로 다른 문맥을 보기 때문이다.

사람의 확정 답에 한해 `answer_task{question,text}`를 쓴다. `question`은 화면 턴 id가 아니라 정본 질문 seq다. 모호하면 되묻고 추천이나 외부 자료를 사람의 답으로 취급하지 않는다. `core/engine/task_answer.go`는 유효한 Task 방의 실제 사람 입력 턴에만 callback을 연결한다. `core/store/task_chat_answer.go`의 `AnswerTaskChat`은 같은 writer transaction에서 방·턴·run과 현재 미답을 확인하고 `task_chat_answer` 원천 event를 기록한다. trigger가 기존 `task_inputs`의 `human_answer`를 만들며 실패하면 함께 rollback된다. 같은 질문·사람 턴·본문의 재처리는 같은 입력 id를 반환하고 다른 답은 기존 접수와 충돌한다. 여러 미답은 명시한 seq마다 접수하며 상세 `tell`의 최소 미답 선택 경로도 남아 있다.

`core/store/design_chats.go`는 `task_inputs.source_question`으로 `TaskAnswerInput`을 읽기 계산한다. 따라서 상세 `tell`로 먼저 접수한 답도 대화 화면과 새 packet·이어받기·중단 재진입의 최신 접수 현황에 반영된다. **접수는 실제 구현 반영이나 Task 성공이 아니다.** `core/store/task_input_delivery.go`의 공통 `taskInputProjection`은 원래 질문 event와 답 원천 event를 결합해 구현 요청과 입력 이력 양쪽에 신원을 보존한다. `AppendTaskRequest`는 실제 요청 기록과 전달 표시를 함께 저장하면서 실행 선택·정지를 재검사한다. `core/engine/answer_wait.go`도 대기 중 선택을 재검사하므로 답 접수 자체가 `user_stop`이나 선택 해제를 풀지는 않는다.

## 화면, 알림과 집계

`cmd/theora/console_task_question.go`는 미답 Task마다 최신 질문 seq의 `human-question:<seq>` 행을 만든다. `core/store/design_notices.go`의 `TaskQuestionChatID`가 **해당 seq의 완료 표시**와 방 소유를 확인한 경우에만 질문 전문 없는 대화 링크를 쓴다. 방이 없거나 방은 있어도 해당 표시가 누락되면 질문·추천·이유·run을 포함한 상세 행을 유지한다. 방의 존재만으로 표시 완료를 추정하면 답할 질문을 찾지 못하기 때문이다. 숨김·읽음은 답이 아니다. `cmd/theora/console_design.go`와 `console/design.js.d/00-templates.js`는 질문과 접수 현황을 표시한다. 기존 대화 사건을 이용한 알림 경로는 [[push-notifications]]를 본다.

`core/store/retro_questions.go`는 회고 snapshot에서 성공한 advisor의 범주 있는 정본 질문 event를 수용 시각으로 읽어 `escalations`와 세 범주별 수를 계산한다. 대화 표시나 삭제는 집계 원천이 아니며 범주 없는 이전 기록은 포함하지 않는다. 횟수 자체로 자동 차단하지 않는다.

## 확인 범위

관련 회귀 계약은 `core/engine/task_chat_context_test.go`, `core/store/task_chat_answer_test.go`, `core/store/task_input_delivery_test.go`, `cmd/theora/console_inbox_contract_test.go`, `cmd/theora/console_task_question_test.mjs`에 있다. 이 위키 작업에서는 테스트나 실제 화면·기기 PWA 수신을 실행하거나 관찰하지 않았다. 설계의 착륙 뒤 화면·기기 확인 요구를 실행 증거로 취급하지 않는다.
