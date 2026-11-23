---
description: Goal마다 하나인 설계 대화(Goal 대화)의 저장 규칙·생성 경로·구현자 질문 게시·답 접수·설계자 문맥·삭제 규칙·콘솔 연결
---

# Goal 대화

Goal 하나에는 Goal 대화(코드 이름 `goal room`)가 많아야 하나 있다. 구현자의 사람 질문은 Task마다 따로 만들던 Task 방 대신 그 Task가 속한 Goal의 대화에 올라가고, 사람의 답은 그 대화의 설계자 답글로 접수된다. 같은 Goal의 질문·답·설계가 대화 하나에 모이게 하려는 변경이다. 화면 배치(Goal 목록·진행·대화를 한 작업 공간에 두는 일)는 이 변경의 몫이 아니며, 옛 콘솔은 링크만 Goal 대화로 고쳤다. 설계 대화 자체의 규칙(send·queue·steer·결정 카드·초안·리뷰)은 [[Goal-설계-대화]]에 있고 이 변경으로 바뀌지 않았다.

## 저장: 열 하나와 색인·trigger

- `design_chats.goal_id`가 연결의 정본이다(`core/store/schema.sql`). 옛 Task 방 열(`task_goal_id`·`task_id`)과 그 색인·trigger는 schema에서 사라졌고 코드에도 쓰는 곳이 없다.
- 고유 부분 색인 `goal_room`(`goal_id IS NOT NULL`)이 "Goal 하나에 대화 많아야 하나"를 DB가 보장한다. 질문 표시 턴은 `design_turns.task_question_seq`의 고유 색인 `task_chat_question` 때문에 질문 하나에 하나뿐이다.
- trigger `goal_room_delete`가 그 Goal에 끝나지 않은 Task가 있으면 대화 삭제를 거부한다(아래 "삭제 규칙" 절).
- `schemaVersion`은 3이다(`core/store/store.go`). v2 DB는 "DB 초기화 필요"로 거부되고, 바이너리에 이관·옛 열 판독 코드는 없다(호환 코드 없음, [[저장소-Store]]). 기존 DB를 옮기는 일은 바이너리 밖 일회성 스크립트의 몫이며 이 위키는 그 적용 결과를 확인하지 못했다.

Goal 대화를 찾거나 만드는 곳은 `core/store/goal_room.go`의 함수 하나다(`findOrCreateGoalRoomWithScope`; 질문 게시는 같은 몸통의 `findOrCreateGoalRoom`). 호출자가 writer 트랜잭션을 쥐고 있어야 하며, 예약 Goal(`reservedGoals`)이나 없는 Goal이면 행이 없어 `sql.ErrNoRows`다. 만들 때 제목은 `G-<seq> · <제목>`이고 모델·모드는 호출자가 넘긴다.

## Goal 대화는 어떻게 생기나

세 경로가 있고 모두 위 함수나 같은 조건을 쓴다.

1. **설계 대화의 첫 등록.** `writeDesignGoal`(`core/store/design_goal.go`)이 새 Goal을 만들 때 같은 트랜잭션에서 `linkGoalRoom`을 부른다. 이 대화가 아직 어느 Goal의 대화도 아니고 그 Goal에 대화가 없을 때만 `goal_id`가 채워진다. 이미 있는 Goal의 갱신(다른 대화에서 같은 id를 `save_draft`로 고치는 것 포함)이나 한 대화의 두 번째 Goal 등록은 연결을 바꾸지 않는다. 테스트: `core/store/contract_goal_registration_test.go`의 `GoalRoomRegistration`·`DesignCrossChatUpdate`.
2. **구현자의 사람 질문.** 아래 "구현자 질문은 Goal 대화에 표시된다" 절.
3. **사람이 콘솔에서 Goal에 처음 말을 보낼 때.** `/design/send`가 `chat` 대신 `goal`을 받아 한 요청 안에서 대화를 찾거나 만들고 메시지를 접수한다. 아래 "콘솔: 첫 전송은 요청 한 번" 절.

CLI(`theora goal add`)·`/goal/add`·비교·되돌리기로 등록된 Goal은 연결 없이 시작하고 2·3의 첫 사용 때 대화가 생긴다. Goal을 보기만 해서는 만들어지지 않는다. 기존 대화가 어느 Goal을 처음 등록했는지는 남은 자료로 증명할 수 없어서(갱신 때마다 덮어쓰는 `registered_at`, 지워질 수 있는 대화) 이관으로 연결하지 않기로 했다는 것이 설계의 이유다.

## 구현자 질문은 Goal 대화에 표시된다

- `FinishTaskAdvisor`(`core/store/task_chat.go`)는 advisor 결과·`human_questions`·대화·표시 턴을 한 트랜잭션에 쓴다. `completeTaskQuestion`은 질문이 현재 열려 있거나 이미 표시됐을 때만 `putTaskQuestion`으로 간다. 표시되지 않은 채 더는 현재가 아닌 질문은 만들지 않는다.
- `putTaskQuestion`은 먼저 `existingTaskQuestion`으로 같은 질문의 표시가 있는지 보고(있으면 대화의 Goal·Task·본문이 정본과 같은지 확인), 없으면 질문 출처를 읽은 뒤 `findOrCreateGoalRoom`으로 방을 정하고 `kind='task_question'`, `request_id='task-question:<seq>'`, `task_question_seq`가 있는 턴을 넣는다. 본문(`display`)은 턴을 넣은 뒤 `answer`에 채우며, 그 갱신이 다른 답글과 같은 읽지 않음 trigger(`design_turn_unread`)를 켠다. 사용자 입력의 `task-question:` 접두 `request_id`는 거부된다(`checkDesignUserRequest`).
- 질문의 Task는 대화가 아니라 턴이 안다. 턴의 `task_question_seq`가 `human_questions`의 Goal·Task를 가리키므로 표시 일치 확인, 답 접수, 결정 보기 연결이 모두 이 연결로 Task를 읽는다.
- 재시작 때 `Engine.resetTaskQuestions`(`core/engine/task_chat.go`, 호출은 `core/engine/reset.go`)가 끝나지 않은 Task의 열린 질문을 같은 `CompleteTaskQuestion`으로 다시 표시한다. 이미 표시됐으면 그대로다.
- 방을 만들 때의 모델·모드는 `taskChatDefaults`(`cmd/theora/task_chat_defaults.go`)가 정한다. 모드는 프로젝트 설정의 비서 기본값이고 초기 모델이 없어도 사람의 질문을 버리지 않는다. 설정을 읽지 못하면 `storeTaskAdvice`(`core/engine/task_chat.go`)가 표시 없이 정본 결과만 남기고, 표시는 재시작 때 다시 시도된다.
- 사람 답이 들어오기 전 게시만으로 설계자를 자동 실행하지 않는다.

## 사람 답은 이 대화의 설계자 답글로 접수된다

접수 규칙(`reply`의 `task_answers`, 한 쓰기에서 턴 완료와 Task 입력, 카드·`draft_action`과 함께 쓸 수 없음)은 [[Goal-설계-대화#Goal 대화의 사람 답은 답글이 결론 날 때 접수한다]]에 있다. Goal 대화에서 바뀐 점은 Task를 정하는 방식이다: 답마다 질문 seq로 `human_questions`를 찾고 그 질문이 이 대화의 Goal에 속하며 끝나지 않은 Task의 현재 열린 질문일 때만 접수한다(`taskAnswerQuestion`, `core/store/task_chat_answer.go`). 엔진은 대화에 Goal이 있고 그 Goal에 열린 질문이 있을 때만 접수를 연다(`bindTaskAnswer`, `core/engine/task_answer.go`). 사람이 직접 보내는 `Tell`(CLI·Task 상세의 답)은 그대로다. 접수 상태 줄은 [[Task-입력-표시]].

## 설계자가 받는 Goal 문맥

- Goal 대화의 턴 packet에는 그 Goal의 카드 요약(`G-<번호> id (제목); status`, summary), Task 줄(`Task <goal>/<task> <상태> — <제목>`), 열린 Task 질문 블록이 `Goal room` 구획으로 실린다(`designGoals`·`writeDesignGoalRoom`, `core/engine/design_goal_context.go`). 최근 Goal 목록(`designRecentGoals`개) 밖의 Goal이어도 이 대화의 Goal은 함께 읽는다. 일반 대화(`GoalID`가 빔)에는 이 구획이 없다.
- 열린 질문은 `Store.GoalOpenQuestions`(`core/store/human_question.go`)가 열린 질문 판정·Task id·seq·표시 본문을 한 SQL 문장에서 읽는다. 읽는 시점이 둘로 갈라지면 패킷 조립 중 게시된 질문이 본문 없이 seq만 실릴 수 있어서다. 질문은 `taskQuestionBlock`(`core/engine/task_chat_context.go`)이 "다른 agent 자료" 표시와 표식으로 감싸 사용자 요청이나 설계자의 과거 답과 구별한다. `taskQuestionAnswers`는 턴별 답 접수 현황("답 미접수"/"답 접수됨")을 붙인다.
- 중단된 턴을 복구할 때는 프로젝트 전체 Goal이 아니라 그 Goal 하나의 머리(`GoalHeading`)와 Task만 읽는다(`restartGoalRoom`, `core/engine/design_goal_context.go`; 호출은 `restartDesignChat`, `core/engine/designer_continue.go`).
- 질문 자료가 있으면 그 대화의 PC 동작은 노출된 대화처럼 판정을 거친다: 이 턴 packet에 열린 질문이 있거나 대화 기록에 `task_question` 턴이 있으면 `applyTaskQuestionTaint`(`core/engine/task_chat_context.go`)가 `Assistant.Tainted`를 켜고 note `assistant_taint: task_question`을 남긴다. 복구 턴은 지속된 taint와 질문 턴 포함 여부로 같은 결과를 낸다. 규칙의 의미는 [[Goal-설계-대화#오염된 대화와 도구 결과 주입 판정]].
- 설계자 지침: `roles/designer/agent.md`의 "Goal 대화에서 사람 답 접수", `roles/designer/tools.md`의 `task_answers` 설명. advisor가 질문을 올리는 규칙은 `roles/advisor/agent.md`에 있다 → [[역할-계약]].

## 삭제 규칙

Goal 대화는 그 Goal에 끝나지 않은 Task(done도 blocked `closed: `도 아님)가 있는 동안 지울 수 없다. 판정 식은 `core/store/goal_room.go`의 `taskUnfinishedSQL`·`goalRoomUnfinishedSQL` 하나이고 세 곳이 쓴다: 대화를 읽을 때 채우는 `DesignChat.GoalRoomUnfinished`, `DeleteDesignChat`(`core/store/design_drafts.go`, `ErrGoalRoomUnfinished`), 마지막 방어선인 trigger `goal_room_delete`. 질문을 올린 Task 하나가 끝나도 같은 Goal의 다른 Task가 남아 있으면 계속 막힌다. 콘솔은 같은 문구 하나로 알린다: 대화 행의 `delete_reason`과 삭제 409(`goalRoomDeleteMessage`, `cmd/theora/console_task_question.go`, 쓰는 곳은 `designWriteError`·`consoleGoalRoomFields`, `cmd/theora/console_design.go`). 연결 없는 일반 대화는 영향이 없다. 지워진 뒤 그 Goal에 다시 말을 보내거나 질문이 오면 위 조회가 방을 찾지 못해 새로 만든다.

## 콘솔: 첫 전송은 요청 한 번

- **API.** `designSend`(`cmd/theora/console_design.go`)는 `chat`(기존 대화), 둘 다 없음(새 일반 대화), `goal`(Goal 대화)을 받는다. 입력 해석은 `designSendInput`(`cmd/theora/console_design_delivery.go`)이다: `chat`과 `goal`을 함께 주면 400이고 `goal`은 비어 있지 않은 문자열이어야 한다. 대화를 여는 별도 경로는 없다.
- **원자성.** `Store.AcceptDesignTurn`(`core/store/design_chats.go`)이 Goal을 대상으로도 받는다. 한 트랜잭션에서 같은 `request_id`의 기존 입력을 먼저 찾고(있으면 그 대화·턴을 그대로 돌려주고, 내용이 다르면 `ErrDesignRequestChanged`), 없을 때만 대화를 찾거나 만들고 턴을 넣는다. 요청 해시에 Goal id가 들어가므로(`designRequestHash`, `core/store/design_delivery.go`) 다른 대상에 같은 id를 재사용하면 충돌이다. 접수가 실패하면 방도 남지 않는다. 같은 Goal의 동시 첫 전송은 방 하나로 모인다.
- **준비 실패의 범위.** 콘솔은 모델·범위(`prepareDesignSend`)를 미리 준비해 입력에 싣고, 실패는 오류로 함께 싣는다. 범위 준비 실패(`ScopeError`)는 방을 새로 만들어야 할 때만 접수를 막고, 모델 준비 실패는 저장된 모델이 적용되지 않을 때만 막는다(`designInputSnapshot`, `core/store/design_models.go`). 이미 방이 있으면 설정이 깨져도 새 메시지가 접수된다. Goal 대화의 범위 기본값은 대상 프로젝트 설정에서, 작업 폴더는 지정하지 않는다.
- **대화 행.** 목록·상세 행에 `goal`(id)·`goal_seq`·`goal_title`이 실린다(`designChatRow`). 연결된 대화의 목록 제목은 `G-<번호> · <Goal 제목>`이며 Goal 제목이 바뀌면 따라 바뀐다(`designChatColumns`의 `goalRoomTitleSQL`). 첫 등록으로 연결된 설계 대화도 같다.
- **콘솔의 Goal 대화 열기.** 받은편지함의 질문 줄(`consoleQuestionInbox`: 질문에 표시된 대화가 있으면 `chat`과 Goal 제목을 싣는다), 보드의 "답 대기" 줄과 Task 상세의 질문 영역(보드는 `web/src/screens/board/TaskCells.tsx`의 `Goal 대화` 링크; 서버 쪽 연결은 `consoleQuestionLinks`가 `Store.TaskQuestionChats`로 한다), 결정 보기의 "Goal 대화" 링크(`web/src/screens/decisions/DecisionDetail.tsx`의 `DecisionChatLink`, 값은 `projectDecision`이 읽는 Goal의 방 id `TaskChat`)가 모두 같은 Goal 대화를 연다. 질문 표시가 아직 게시되지 않았으면 링크가 없다(`goalRoomQuestionDisplaySQL`은 완료된 `task_question` 턴만 링크로 인정하고 질문의 Goal·Task가 맞아야 한다). 결정 보기의 질문별 대화·턴 id도 같은 조건이다(`decisionHumanQuestion`, `core/store/decision_history.go`). 번역 문구는 `core/lang/<언어>/talk.json`·`detail.json`·`api.json`·`notice.json`에 네 언어로 있다.
- **알림.** Web Push는 대화 단위 tag(`theora:chat:<project>:<chat>`)를 그대로 쓰고 제목만 Goal의 현재 제목이다(`designNoticeTurns`의 `COALESCE(g.title,c.title)`, `core/store/design_notices.go`). 범주(login·account·outcome)가 없는 옛 형식 질문의 `task_question` 턴은 같은 쿼리의 마지막 열 때문에 `Baseline`으로 기록만 하고 push는 요청하지 않는다(`checkPushTaskQuestions`, `cmd/theora/push_notices_contract_test.go`). 알림 전체 경로는 [[Web-Push-알림]].

## 하지 않은 것

- 엔진이 Task 착륙·실패 같은 진행 소식을 대화에 쓰지 않는다(새 콘솔이 Task 행에서 시간순으로 끼워 보인다는 것이 설계의 방침이며 이 위키는 그 화면을 읽지 않았다).
- 외부 대화(`kind`)·handover·forward 규칙은 바뀌지 않았다.
- `design_chats`의 다른 옛 열(`registered_at`·`registering_revision`) 정리는 하지 않았다.

## 테스트 자리와 확인하지 못한 것

- store: `core/store/goal_room_test.go`(첫 방과 턴의 롤백, 같은 요청 재시도), `core/store/task_chat_test.go`(v2 거부 `Goal room requires schema v3`, 질문 게시 저장), `core/store/task_chat_lifetime_test.go`(다른 Task가 남은 동안 삭제 거부, trigger), `core/store/task_chat_answer_test.go`, `core/store/contract_goal_registration_test.go`.
- engine: `core/engine/design_goal_context_test.go`(Goal 구획·복구 읽기 수·늦게 게시된 질문), `core/engine/goal_room_question_test.go`(Task 둘이 방 하나를 쓰는 질문·답 흐름), `core/engine/task_chat_context_test.go`.
- 콘솔: `cmd/theora/console_goal_room_contract_test.go`(`TestConsoleGoalRoomSend`), `cmd/theora/console_task_question_test.go`(삭제 409), `cmd/theora/push_notices_contract_test.go`, `web/src/screens/board/Navigation.test.tsx`(보드의 `Goal 대화` 링크), `web/src/screens/decisions/DecisionTab.test.tsx`(결정 보기의 `task_chat` 링크).
- 이 위키는 착륙 뒤 운영에서 열린 Goal의 다음 질문이 Goal 대화에 오르고 받은편지함 링크로 열어 답하면 접수되는지, 운영 DB 이관(v2→v3)이 실제로 어떻게 끝났는지 확인한 기록을 읽지 못했다.
