---
description: 설계 대화(designer)의 저장 모델, 초안·결정 카드·독립 리뷰·등록 흐름, 입력 대기열과 정지, 넘김 대화 자동 지시, 비서 이름 규칙을 설명한다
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
| 넘김 대화 저장·받은편지함 행 | `core/store/assistant.go`(`AddHandoverChat`), `cmd/theora/console_inbox.go`(`consoleHandoverInbox`), `core/engine/assistant.go`(`assistantHandover`) |

## 저장 모델 (왜)

화면의 대화 기록과 모델 문맥은 다르다. 화면은 저장된 턴을 계속 보여 주고 모델 문맥만 예산에 맞춰 잇거나 새로 만든다(checkpoint/compaction). 그래서 브라우저 전환이나 압축이 대화 기록을 지우지 않는다. 초안 정본은 `design_drafts`(대화마다 여러 초안, 키 `(chat_id,id)`, 저장마다 그 초안의 revision만 올림)이다. 턴의 `answer`는 모델 내용만, 엔진의 안내는 `notice`에 따로 두고 어떤 모델 문맥에도 넣지 않는다. 안내를 모델의 말로 잘못 이어 주지 않기 위해서다. 입력은 `ready`·`queued`·`steer`·`running`·`done`·`steered`·`cancelled` 전달 상태를 가진다. 응답 중 전송은 queue, 멈춘 대화의 전송은 steer다.

대화의 작업 범위는 `mode`(sandbox/unrestricted)와 `folders`다. 설정 해석은 호출자(`cmd/theora`)가 하고 store는 검증과 저장만 한다(`core/store`는 `core/config`를 import하지 않는다).

## 초안 → 리뷰 → 등록

1. designer가 초안(설계 Markdown + Goal JSON)을 제안하면 사람이 결정 카드에 답하거나 수정한다. `save_draft` 결과에는 엔진이 계산한 `width:` 줄(Task 수·가장 긴 사슬·바로 시작 가능한 수·`goal-review` 교차 선행 수)이 붙고 일직선이면 `warning:`이다 (`core/engine/designer.go`, [[deps-graph-width]]).
2. 등록은 사람이 요청한 초안만이다. 요청 전에 reviewer 계약으로 **독립 설계 리뷰**(`design_review` run)를 한 번 거친다. 같은 초안 id·revision이 이미 PASS면 다시 리뷰하지 않는다. 검토 packet에는 저장 카드에서 다시 계산한 `# Graph width` 절이 들어가고, 검토 질문은 다섯이며 다섯째가 지울 수 있는 선행이다 ([[deps-graph-width]]). 사람에게 보이는 글(대화의 검토 턴·답·안내)에서는 이 과정을 "설계 검토"라 부르며 저장 머리는 `설계 검토 r<n> …`이다. 옛 `설계 리뷰 …` 머리 기록도 화면이 같이 읽는다 ([[screen-terms]]의 검토 활동어 절).
3. changes_requested면 지적과 이전 지적 판정을 담은 revise 턴이 이어지고 반복 횟수 상한은 없다. 사용자 입력·정지·같은 revision 재요청 또는 실패에서 멈춘다. run의 토큰·누적시간 예산은 없다 ([[roles-and-agent-loop]]).
4. PASS 뒤 등록은 한 writer transaction에서 초안 revision 대조, Goal 추가/갱신, 새 Task와 필요한 선행 Task의 실행 선택까지 함께 한다. 같은 판본의 중복 등록은 `design_draft_register_once` 트리거가 막는다. 같은 id의 등록된 Goal을 갱신할 때 기존 Task의 비어 있지 않은 초안 deps는 최종 목록이라 빠진 저장 선행을 `drop_deps`로 지운다. 빈 deps나 생략한 Task는 저장값을 유지한다 (`core/store/design_goal.go`의 `designTaskDeps`).
5. 등록 뒤 Goal 설계는 엔진이 `docs/design/<goal>.md`로 발행한다 ([[git-and-publishing]]). Goal issue 사본은 hosting이 있을 때만 만든다 ([[first-run-and-hosting]]).

## 정지와 끼어들기

정지는 언어와 무관하게 같은 취소 경로(`DesignTurnStopped` 표식)를 따른다. 실행 중인 대화 삭제는 거부된다(`ErrDesignChatRunning`). 엔진 교체 대기 중에도 설계 턴은 시작한다. 사람이 기다리는 대화이기 때문이다 ([[engine-process]]). 설계 턴의 시작·정지·완료 수거는 태스크 관리 Tick과 분리된 채팅 루프가 `chatMu` 아래서 하므로 관리 작업이 진행 중이어도 새 채팅의 첫 provider 요청이 시작된다. 이 구조와 실패한 턴의 재시도 대기는 [[chat-standby]]에 있다.

`chat-bubbles` Goal 이후의 대기열 규칙은 이렇다 (화면은 [[console-chat-thread]]).

- **중지는 그 답만 멈춘다.** `core/store/design_stops.go`의 `StopDesignTurn`은 턴을 `done`+`DesignTurnStopped`로 끝내고 `queue_paused`를 건드리지 않는다. 그래서 대기·끼어들기 글은 그대로 남고 run 정리 뒤 디스패치 우선순위(`designDispatchCandidate`: 열린 run → answer → steer → ready → queued → review/revise 순)대로 다음 글이 간다. 실패로 끝난 턴을 기록하는 경로(`core/store/design_chats.go`의 실패 기록 뒤 `pauseDesignQueue`)와 `PauseDesignQueue`는 여전히 큐를 멈추고 미실행 steer를 queued로 돌린다. 실패 경로의 멈춤은 이 Goal에서 바꾸지 않았다(`docs/design/chat-bubbles.md` §10).
- **끼어들기 되돌리기(hold)**: `Store.HoldDesignQueue`가 `changeDesignQueue`의 `hold` 동작으로, run에 묶이지 않은 미실행 `steer`를 `queued`로 바꾸고 `edit_version`을 올린다. 같은 직전 version의 재요청은 현재 결과를 주고(`designQueueRepeated`), queued·ready·running이나 실행에 묶인 대상은 `ErrDesignQueueChanged`다. 미실행 steer의 `edit`·`cancel`도 `checkDesignQueue`가 받는다. HTTP는 `POST /design/queue/hold {chat, turn, edit_version}`(`cmd/theora/console_design_delivery.go`의 `consoleDesignQueueWriteRoutes`가 주소·정책을 선언한다, [[console-route-contract]])이고 처리 뒤 `wakeEngine`을 부른다(같은 핸들러, 다른 큐 동작과 공통). 끼어들기 경계 판정(`designSteerQuery`)은 매번 다시 읽으므로 되돌린 글은 끼어들지 않고 고친 글은 고친 내용으로 claim된다.
- **취소한 글은 숨긴다**: 화면은 `cancelled` 턴을 그리지 않고 문맥에도 없다. 모델에 닿기 전 글만 고칠 수 있고 이미 도착한 글은 고치지 않는다.

## 대화 목록 미리보기

`GET /api/design` 행은 `preview`·`preview_mine`을 싣는다. 원료는 `core/store/design_chats.go`의 `designChatPreviewColumns`가 `DesignChats` 질의 한 번에 읽는다. 마지막 **비취소** 턴(id 내림차순 첫 행)의 답, 없으면 오류, 그것도 없으면 사용자 글의 앞 1,000자와, 답·오류가 없는 내 글인지 여부다(`DesignChat.Preview`, `PreviewMine`). `cmd/theora/console_design.go`의 `designListPreview`가 한 줄로 다듬는다. 줄머리 인용·제목·목록·번호 표시와 `*`·`_`·백틱을 지우고 공백을 접은 뒤 코드 블록 시작 줄(백틱 세 개 또는 `~~~` 펜스)을 건너뛰고 첫 글 줄을 취하며, 80 rune을 넘으면 80 rune + `…`다. 접두 제거와 공백 정규화를 코드 표식 검사보다 먼저 해야 인용·목록 안의 코드 블록 시작 줄이 본문으로 뽑히지 않는다(L13770.0). 외부 출처 프로젝트도 같은 변환을 쓴다(`consoleDesignList`).

## Task 질문 대화

사람 질문은 Task별 연결 대화에 표시하고 설계자가 확정 답을 기존 Task 입력에 접수한다. 표시와 정본 질문은 다르며 질문 자료는 문맥 오염 보호를 받는다. 게시·접수·알림과 옛 넘김 대화의 차이는 [[task-question-chat]]을 본다.

## 넘김 대화와 자동 지시 (handover-autosend)

넘김 대화는 전용 생성 함수 `AddHandoverChat`(`core/store/assistant.go`)만 만든다. 첫 입력은 엔진 고정 글이며 근거 자료(`handover.md`)는 첨부로만 싣는다. 첫 입력의 첫 줄 `T-<n> 넘김 분석`은 대화 제목이자 화면의 제목 변환 키라 언어와 무관하게 한국어 원문으로 저장하고, 그 뒤 줄과 첨부 머리의 역할 이름은 화면 역할명 `조율자`다 ([[screen-terms]]). `handover:`·`forward:` request id는 전용 함수만 만들 수 있고 일반 입력 경로는 거부한다 (`core/store/design_chats.go`의 `checkDesignUserRequest`).

**현재 상태 주의.** 예전에는 UI의 Telegram 감시가 이 함수를 부르고 Telegram으로 알렸다. Telegram 경로가 사라진 뒤 운영 코드에서 `AddHandoverChat`을 부르는 곳은 찾지 못했다(정의와 테스트 호출뿐). 그래서 새 넘김 대화를 여는 경로가 있는지는 이 위키가 확정하지 못했다. 이미 있는 넘김 대화는 그대로 동작한다. 엔진은 `chat_marks`의 `handover-chat:<chat>` 소유 기록과 `handover:<goal>/<task>:<run>` 입력이 함께 있는 대화에서만 정확한 `theora task tell`을 허용하고(`core/engine/assistant.go`의 `assistantHandover`) 성공하면 `handover-told:<turn>`을 기록한다. 현재 넘김이 있는 Task의 첫 턴이 끝난 답은 받은편지함의 `handover` 행으로 보인다 (`cmd/theora/console_inbox.go`의 `consoleHandoverInbox`; 넘김이 풀리거나 대화를 지우면 행이 빠진다).

설계 `docs/design/handover-autosend.md`의 결정은 이렇다. 비서가 원인을 찾아 `theora task tell <goal>/<task> "<지시>"`로 Maestro에게 바로 지시를 보낸다. 보내기 허용은 argv 모양(정확히 5개 인자), 대상 Task, 대화의 프로젝트 cwd가 모두 맞을 때만 판정 없이 허용된다. 받아들인 위험은 다른 agent가 쓴 근거 글의 영향을 받은 지시가 사람 확인 없이 갈 수 있다는 점이며 남는 방어는 Maestro 계약, 리뷰·gate, 사람의 사후 수정이다. 설계가 정한 "짧은 처리 보고를 Telegram으로 알린다"는 부분은 Telegram 제거로 현재 코드에 없다. 허용 쪽 코드는 `core/engine/maestro_tell.go`의 `TaskHandoverWaiting`과 위 `assistantHandover`에서 확인했다.

## 비서 이름 (assistant-name)

설정 `assistant.name`(1–20 rune, 빈칸 허용, `core/config/assistant.go`)이 있으면 화면·모델 입력의 대화 상대 이름이 그 값이고 없으면 `Theora`다. 받은편지함 비서 분석 행도 현재 설정의 이름을 `assistant_name`으로 싣는다 (`consoleHandoverInbox`). 엔진 packet의 `# Turn`에 `네 이름: <name>`을 넣고 이전 턴 답 앞 접두도 같은 이름을 쓴다. `core/engine/contract_assistant_test.go`가 이름 없음→`Theora`, 이름 있음→그 이름을 검사한다. 대화 상대 이름만 다룬다. "채팅/대화", "구현자/Maestro" 같은 용어 통일은 별도 Goal이며 [[screen-terms]]에 있다.

## 다른 프로젝트로 보내기

대화는 §20.12의 명시한 대상에만 다른 프로젝트로 전달할 수 있고, 전달 대화는 `AddForwardChat`이 만든다. 삭제된 대화의 자동 재생성을 막으려고 `chat_marks`에 전달 키를 남기고(`keep`일 때), 실제 새 대상 턴에는 같은 transaction에서 `delivery:<chat>:<turn>` 알림 출처 표식도 쓴다 (`core/store/assistant.go`의 `addInputChat`, [[storage-sqlite]], [[push-notifications]]).
