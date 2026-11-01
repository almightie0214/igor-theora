---
description: 설계 대화(designer)의 저장 모델, 초안·결정 카드·독립 리뷰·등록 흐름, 입력 대기열과 정지, 옛 넘김 대화의 일반 정책 전환, 비서 이름 규칙을 설명한다
---

# 설계 대화와 비서

정본은 `docs/core/design/20-design-chat.md`(§20), 역할 계약은 `roles/designer/`(`agent.md`, `theora.md`, `tools.md`, `skills/*.md`)다. 모든 대화는 **designer 경로 하나**를 쓰며 사용자 PC에서 행동할 수 있는 비서이기도 하다 (kind별 별도 assistant 역할 없음, [[roles-and-agent-loop]]).

## 코드 위치

| 책임 | 위치 |
| --- | --- |
| 저장(대화·턴·초안·첨부·질문 카드) | `core/store/design_*.go`, `assistant*.go`, `schema.sql` ([[storage-sqlite]]) |
| 설계자 실행·packet·이어받기·정지·새 대화 | `core/engine/designer*.go`, `assistant*.go`, `chat_checkpoint.go` |
| 채팅 루프·대화별 실패 대기 ([[chat-standby]]) | `core/engine/chat_dispatch.go`, `chat_wait.go` |
| 독립 리뷰와 등록 | `core/engine/design_review*.go`, `core/store/design_reviews.go`, `design_goal.go` |
| 에이전트 쪽 대화 턴·스트림·선택 카드 | `core/agent/designer.go`, `assistant*.go`, `design_choice.go`, `design_stream.go`, `reply_prefix.go` |
| HTTP·화면 | `cmd/theora/console_design*.go`, `console_chat*.go`, `console/design.js.d/` ([[console-chat-composer]]) |
| 오염 표시·옛 넘김 입력 접두 | `core/engine/assistant.go`(`untrustedInput`, `assistantStartTaint`), `core/store/assistant.go`(`HandoverTurn`, `AssistantTaintedRuns`) |

## 저장 모델 (왜)

화면의 대화 기록과 모델 문맥은 다르다. 화면은 저장된 턴을 계속 보여 주고 모델 문맥만 예산에 맞춰 잇거나 새로 만든다(checkpoint/compaction). 그래서 브라우저 전환이나 압축이 대화 기록을 지우지 않는다. 초안 정본은 `design_drafts`(대화마다 여러 초안, 키 `(chat_id,id)`, 저장마다 그 초안의 revision만 올림)이다. 턴의 `answer`는 모델 내용만, 엔진의 안내는 `notice`에 따로 두고 어떤 모델 문맥에도 넣지 않는다. 안내를 모델의 말로 잘못 이어 주지 않기 위해서다. 입력은 `ready`·`queued`·`steer`·`running`·`done`·`steered`·`cancelled` 전달 상태를 가진다. 응답 중 전송은 queue, 멈춘 대화의 전송은 steer다.

대화의 작업 범위는 `mode`(sandbox/unrestricted)와 `folders`다. 설정 해석은 호출자(`cmd/theora`)가 하고 store는 검증과 저장만 한다(`core/store`는 `core/config`를 import하지 않는다).

## 초안 → 리뷰 → 등록

1. designer가 초안(설계 Markdown + Goal JSON)을 제안하면 사람이 결정 카드에 답하거나 수정한다. `save_draft` 결과에는 엔진이 계산한 `width:` 줄(Task 수·가장 긴 사슬·바로 시작 가능한 수·`goal-review` 교차 선행 수)이 붙고 일직선이면 `warning:`이다 (`core/engine/designer.go`, [[deps-graph-width]]).
2. 등록은 사람이 요청한 초안만이다. 요청 전에 reviewer 계약으로 **독립 설계 리뷰**(`design_review` run)를 한 번 거친다. 같은 초안 id·revision이 이미 PASS면 다시 리뷰하지 않는다. 검토 packet에는 저장 카드에서 다시 계산한 `# Graph width` 절이 들어가고, 검토 질문은 다섯이며 다섯째가 지울 수 있는 선행이다 ([[deps-graph-width]]). 사람에게 보이는 글(대화의 검토 턴·답·안내)에서는 이 과정을 "설계 검토"라 부르며 저장 머리는 `설계 검토 r<n> …`이다. 옛 `설계 리뷰 …` 머리 기록도 화면이 같이 읽는다 ([[screen-terms]]의 검토 활동어 절).
   설계자 요청(새 요청·이어받기)과 검토 packet은 후보 카드의 `related_goals`로 정한 관련 Goal의 책임·Task spec·실제 deps도 같은 조립 함수(`designGoalContext`)로 읽는다. 최근 목록·파일 겹침·done/closed 필터와 무관하며 명시 `[]`는 빈 문맥, 같은 id 초안의 생략만 등록 목록을 상속한다 ([[related-goals-context]]).
3. changes_requested면 지적과 이전 지적 판정을 담은 revise 턴이 이어지고 반복 횟수 상한은 없다. 사용자 입력·정지·같은 revision 재요청 또는 실패에서 멈춘다. run의 토큰·누적시간 예산은 없다 ([[roles-and-agent-loop]]).
4. PASS 뒤 등록은 한 writer transaction에서 초안 revision 대조, Goal 추가/갱신, 새 Task와 필요한 선행 Task의 실행 선택까지 함께 한다. 같은 판본의 중복 등록은 `design_draft_register_once` 트리거가 막는다. 같은 id의 등록된 Goal을 갱신할 때 기존 Task의 비어 있지 않은 초안 deps는 최종 목록이라 빠진 저장 선행을 `drop_deps`로 지운다. 빈 deps나 생략한 Task는 저장값을 유지한다 (`core/store/design_goal.go`의 `designTaskDeps`).
5. 등록된 Goal 카드의 설계(`design`)는 Goal 등록본(DB)이 정본이고 엔진은 이를 `docs/design/<goal>.md`로 main에 발행하지 않는다 (`core/engine/goal_branch.go`의 `syncDocuments`는 결함 교훈 기록과 위키 동기화만 한다, [[git-and-publishing]]). 현재 등록본은 `theora goal show <goal>`로 읽고, Task·검토 packet은 등록 카드의 설계를 직접 싣는다 (`core/engine/stages.go`, `core/agent/packet.go`). Goal issue 사본은 hosting이 있을 때만 만든다 ([[first-run-and-hosting]]).

## 정지와 끼어들기

정지는 언어와 무관하게 같은 취소 경로(`DesignTurnStopped` 표식)를 따른다. 실행 중인 대화 삭제는 거부된다(`ErrDesignChatRunning`). 엔진 교체 대기 중에도 설계 턴은 시작한다. 사람이 기다리는 대화이기 때문이다 ([[engine-process]]). 설계 턴의 시작·정지·완료 수거는 태스크 관리 Tick과 분리된 채팅 루프가 `chatMu` 아래서 하므로 관리 작업이 진행 중이어도 새 채팅의 첫 provider 요청이 시작된다. 이 구조와 실패한 턴의 재시도 대기는 [[chat-standby]]에 있다.

`chat-bubbles` Goal 이후의 대기열 규칙은 이렇다 (화면은 [[console-chat-thread]]).

- **중지는 그 답만 멈춘다.** `core/store/design_stops.go`의 `StopDesignTurn`은 턴을 `done`+`DesignTurnStopped`로 끝내고 `queue_paused`를 건드리지 않는다. 그래서 대기·끼어들기 글은 그대로 남고 run 정리 뒤 디스패치 우선순위(`designDispatchCandidate`: 열린 run → answer → steer → ready → queued → review/revise 순)대로 다음 글이 간다. 실패로 끝난 턴을 기록하는 경로(`core/store/design_chats.go`의 실패 기록 뒤 `pauseDesignQueue`)와 `PauseDesignQueue`는 여전히 큐를 멈추고 미실행 steer를 queued로 돌린다. 실패 경로의 멈춤은 이 Goal에서 바꾸지 않았다(`docs/design/chat-bubbles.md` §10).
- **끼어들기 되돌리기(hold)**: `Store.HoldDesignQueue`가 `changeDesignQueue`의 `hold` 동작으로, run에 묶이지 않은 미실행 `steer`를 `queued`로 바꾸고 `edit_version`을 올린다. 같은 직전 version의 재요청은 현재 결과를 주고(`designQueueRepeated`), queued·ready·running이나 실행에 묶인 대상은 `ErrDesignQueueChanged`다. 미실행 steer의 `edit`·`cancel`도 `checkDesignQueue`가 받는다. HTTP는 `POST /design/queue/hold {chat, turn, edit_version}`(`cmd/theora/console_design_delivery.go`의 `consoleDesignQueueWriteRoutes`가 주소·정책을 선언한다, [[console-route-contract]])이고 처리 뒤 `wakeEngine`을 부른다(같은 핸들러, 다른 큐 동작과 공통). 끼어들기 경계 판정(`designSteerQuery`)은 매번 다시 읽으므로 되돌린 글은 끼어들지 않고 고친 글은 고친 내용으로 claim된다.
- **취소한 글은 숨긴다**: 화면은 `cancelled` 턴을 그리지 않고 문맥에도 없다. 모델에 닿기 전 글만 고칠 수 있고 이미 도착한 글은 고치지 않는다.

## 대화 목록 미리보기

`GET /api/design` 행은 `preview`·`preview_mine`을 싣는다. 원료는 `core/store/design_chats.go`의 `designChatPreviewColumns`가 `DesignChats` 질의 한 번에 읽는다. 마지막 **비취소** 턴(id 내림차순 첫 행)의 답, 없으면 오류, 그것도 없으면 사용자 글의 앞 1,000자와, 답·오류가 없는 내 글인지 여부다(`DesignChat.Preview`, `PreviewMine`). `cmd/theora/console_design.go`의 `designListPreview`가 한 줄로 다듬는다. 줄머리 인용·제목·목록·번호 표시와 `*`·`_`·백틱을 지우고 공백을 접은 뒤 코드 블록 시작 줄(백틱 세 개 또는 `~~~` 펜스)을 건너뛰고 첫 글 줄을 취하며, 80 rune을 넘으면 80 rune + `…`다. 접두 제거와 공백 정규화를 코드 표식 검사보다 먼저 해야 인용·목록 안의 코드 블록 시작 줄이 본문으로 뽑히지 않는다(L13770.0). 외부 출처 프로젝트도 같은 변환을 쓴다(`consoleDesignList`).

## Task 질문 대화

사람 질문은 Task별 연결 대화에 표시하고 설계자가 확정 답을 기존 Task 입력에 접수한다. 표시와 정본 질문은 다르며 질문 자료는 문맥 오염 보호를 받는다. 게시·접수·알림은 [[task-question-chat]]을 본다.

## 옛 넘김 대화 (remove-coordinator)

조율자가 사람에게 넘기던 시절에는 "T-<n> 넘김 분석" 대화가 있었고, 비서가 원인을 찾아 `theora task tell`로 조율자에게 바로 지시를 보낼 수 있었다 (`docs/design/handover-autosend.md`). 조율자 실행이 없어지면서 이 연결은 끊겼다. 설계 `docs/design/remove-coordinator.md` §4의 결과는 이렇다.

- **새 넘김 대화를 만들지 않는다.** 전용 생성 함수 `AddHandoverChat`, 받은편지함의 `handover` 행(`consoleHandoverInbox`), 자동 지시 callback(`assistantHandover`)과 그 승인 예외, 설계자 `handover` skill(`roles/designer/skills/`에는 없다)이 모두 지워졌다. 번역 표에서도 넘김 자동 처리 보고·실패·Telegram 도움말 문구를 걷었고, 실제로 이력 표시가 쓰는 `{0} 넘김 분석`·`조율자`는 남겼다 ([[screen-terms]]).
- **이미 저장된 대화는 일반 대화로 읽고 쓴다.** 입력·첨부·`chat_marks`의 `handover`·`handover-chat`·`handover-told` 표식은 지우지 않는다 (`core/store/chat_marks.go`의 `HandoverKeys`, `core/store/assistant.go`의 `HandoverTurn`). 새 입력의 `theora task tell` 같은 PC 행동은 소유 표식이 있어도 자동 허용되지 않고 설정의 일반 ask/allow/deny 규칙과 오염 판정을 따른다. 오염 계승은 유지된다: `handover:`·`forward:`·`carried:` 접두 request id의 입력은 `untrustedInput`(`core/engine/assistant.go`)이 다른 agent 자료로 분류해 시작·이어받기·압축에서 오염을 넘긴다. `core/engine/contract_assistant_handover_test.go`가 소유 표식이 있는 대화의 새 입력과 끊긴 턴 재진입을 ask 승인·거부, 허용 규칙의 판정, deny 우선, 소유 표식 없음으로 나누어 확인하며, `task_chat_context_test.go`는 Task 대화가 옛 넘김 예외를 받지 않음을 단언한다.
- **예약 접두는 여전히 막는다.** `handover:`·`forward:`·`newchat:`·`carried:` request id는 전용 함수만 만들 수 있고 일반 입력 경로는 거부한다 (`core/store/design_chats.go`의 `checkDesignUserRequest`).
- **저장 제목은 한국어 원문이다.** 첫 줄 `T-<n> 넘김 분석`은 화면의 제목 변환 키라 언어와 무관하게 원문으로 남고 표시만 번역한다 (`cmd/theora/console/views.js.d/08-assistant-turn.js`의 `chatTitle`).

새 Task 대화의 사람 답은 이것과 별개로 `answer_task`가 접수한다 ([[task-question-chat]]). 이 위키는 위 계약 테스트를 다시 실행하지 않았다.

## 비서 이름 (assistant-name)

설정 `assistant.name`(1–20 rune, 빈칸 허용, `core/config/assistant.go`)이 있으면 화면·모델 입력의 대화 상대 이름이 그 값이고 없으면 `Theora`다. 엔진 packet의 `# Turn`에 `네 이름: <name>`을 넣고 이전 턴 답 앞 접두도 같은 이름을 쓴다. `core/engine/contract_assistant_test.go`가 이름 없음→`Theora`, 이름 있음→그 이름을 검사한다. 대화 상대 이름만 다룬다. "채팅/대화", "구현자/Maestro" 같은 용어 통일은 별도 Goal이며 [[screen-terms]]에 있다.

## 다른 프로젝트로 보내기

대화는 §20.12의 명시한 대상에만 다른 프로젝트로 전달할 수 있고, 전달 대화는 `AddForwardChat`이 만든다. 삭제된 대화의 자동 재생성을 막으려고 `chat_marks`에 전달 키를 남기고(`keep`일 때), 실제 새 대상 턴에는 같은 transaction에서 `delivery:<chat>:<turn>` 알림 출처 표식도 쓴다 (`core/store/assistant.go`의 `addInputChat`, [[storage-sqlite]], [[push-notifications]]).
