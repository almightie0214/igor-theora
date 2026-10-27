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
| 독립 리뷰와 등록 | `core/engine/design_review*.go`, `core/store/design_reviews.go`, `design_goal.go` |
| 에이전트 쪽 대화 턴·스트림·선택 카드 | `core/agent/designer.go`, `assistant*.go`, `design_choice.go`, `design_stream.go`, `reply_prefix.go` |
| HTTP·화면 | `cmd/theora/console_design*.go`, `console_chat*.go`, `console/design.js.d/` ([[console-chat-composer]]) |
| Telegram 대화·넘김 | `cmd/theora/telegram_assistant.go`, `handover_chat.go` |

## 저장 모델 (왜)

화면의 대화 기록과 모델 문맥은 다르다. 화면은 저장된 턴을 계속 보여 주고 모델 문맥만 예산에 맞춰 잇거나 새로 만든다(checkpoint/compaction). 그래서 브라우저 전환이나 압축이 대화 기록을 지우지 않는다. 초안 정본은 `design_drafts`(대화마다 여러 초안, 키 `(chat_id,id)`, 저장마다 그 초안의 revision만 올림)이다. 턴의 `answer`는 모델 내용만, 엔진의 안내는 `notice`에 따로 두고 어떤 모델 문맥에도 넣지 않는다. 안내를 모델의 말로 잘못 이어 주지 않기 위해서다. 입력은 `ready`·`queued`·`steer`·`running`·`done`·`steered`·`cancelled` 전달 상태를 가진다. 응답 중 전송은 queue, 멈춘 대화의 전송은 steer다.

대화의 작업 범위는 `mode`(sandbox/unrestricted)와 `folders`다. 설정 해석은 호출자(`cmd/theora`)가 하고 store는 검증과 저장만 한다(`core/store`는 `core/config`를 import하지 않는다).

## 초안 → 리뷰 → 등록

1. designer가 초안(설계 Markdown + Goal JSON)을 제안하면 사람이 결정 카드에 답하거나 수정한다.
2. 등록은 사람이 요청한 초안만이다. 요청 전에 reviewer 계약으로 **독립 설계 리뷰**(`design_review` run)를 한 번 거친다. 같은 초안 id·revision이 이미 PASS면 다시 리뷰하지 않는다.
3. changes_requested면 지적과 이전 지적 판정을 담은 revise 턴이 이어지고 반복 횟수 상한은 없다. 사용자 입력·정지·같은 revision 재요청·실패·예산 한도에서 멈춘다.
4. PASS 뒤 등록은 한 writer transaction에서 초안 revision 대조, Goal 추가/갱신, 새 Task와 필요한 선행 Task의 실행 선택까지 함께 한다. 같은 판본의 중복 등록은 `design_draft_register_once` 트리거가 막는다.
5. 등록 뒤 Goal 설계는 엔진이 `docs/design/<goal>.md`로 발행한다 ([[git-and-publishing]]). Goal issue 사본은 hosting이 있을 때만 만든다 ([[first-run-and-hosting]]).

## 정지와 끼어들기

정지는 언어와 무관하게 같은 취소 경로(`DesignTurnStopped` 표식)를 따른다. 실행 중인 대화 삭제는 거부된다(`ErrDesignChatRunning`). 엔진 교체 대기 중에도 설계 턴은 시작한다. 사람이 기다리는 대화이기 때문이다 ([[engine-process]]).

## 넘김 대화와 자동 지시 (handover-autosend)

Maestro가 사람에게 넘긴 Task마다 UI 감시가 전용 생성 함수 `AddHandoverChat`(`core/store/assistant.go`)로 넘김 대화를 연다. 첫 입력은 엔진 고정 글이며 근거 자료(`handover.md`)는 첨부로만 싣는다. `handover:`·`forward:` request id는 전용 함수만 만들 수 있고 일반 입력 경로는 거부한다.

설계의 결과(`docs/design/handover-autosend.md`)는 이렇다. 비서가 원인을 찾아 `theora task tell <goal>/<task> "<지시>"`로 Maestro에게 바로 지시를 보내고, 사람에게는 "이런 일이 있었고 이렇게 처리했다"는 짧은 보고를 Telegram으로 알린다. 넘김 대화가 열릴 때는 알림을 보내지 않고 비서가 처리하지 못했을 때만 사람을 부른다. 보내기 허용은 argv 모양(정확히 5개 인자), 대상 Task, 대화의 프로젝트 cwd가 모두 맞을 때만 판정 없이 허용된다. 받아들인 위험은 다른 agent가 쓴 근거 글의 영향을 받은 지시가 사람 확인 없이 갈 수 있다는 점이며 남는 방어는 Maestro 계약, 리뷰·gate, 사람의 사후 수정이다. 코드 존재는 `core/engine/maestro_tell.go`의 `TaskHandoverWaiting`과 `cmd/theora/telegram_assistant.go`의 `telegramHandoverResult`로 확인했고 알림 문구·Markdown 서식의 세부는 확인하지 않았다.

## 비서 이름 (assistant-name)

설정 `assistant.name`(1–20 rune, 빈칸 허용, `core/config/assistant.go`)이 있으면 화면·Telegram·모델 입력의 대화 상대 이름이 그 값이고 없으면 `Theora`다. 엔진 packet의 `# Turn`에 `네 이름: <name>`을 넣고 이전 턴 답 앞 접두도 같은 이름을 쓴다. `core/engine/contract_assistant_test.go`가 이름 없음→`Theora`, 이름 있음→그 이름을 검사한다. 대화 상대 이름만 다룬다. "채팅/대화", "구현자/Maestro" 같은 다른 용어 통일은 범위 밖이다.

## 다른 프로젝트로 보내기

대화는 §20.12의 명시한 대상에만 다른 프로젝트로 전달할 수 있고, 전달 대화는 `AddForwardChat`이 만든다. 삭제된 대화의 자동 재생성을 막으려고 `telegram_messages`에 전달 키를 남긴다 (`core/store/assistant.go`).
