---
description: 사람에게 보이는 글에서 역할은 화면 역할명, 채팅은 대화로 부르는 규칙이 어느 경계에서 적용되고 무엇이 원문으로 남는지 설명한다
---

# 화면 용어 규칙 (screen-terms)

설계 `docs/design/screen-terms.md`의 결과다. 사람이 읽는 글(콘솔·Telegram·agent가 사람에게 쓰는 글)에서 역할은 **화면 역할명**(설계자·구현자·검토자·조율자·보고자·정리자·회고자·착륙 확인)으로, 채팅은 **대화**로 부른다. Maestro·리뷰어·`maestro` 같은 내부 이름이 같은 화면에 섞이지 않게 하려는 것이다. 사용자 결정은 "채팅은 대화로, 역할은 화면 역할명으로 통일, Maestro도 화면에서는 조율자"다. 비서 이름은 별도 Goal이다 ([[design-chat]]의 비서 이름 절).

## 원칙: 보이는 곳만 바꾸고 저장·식별자는 원문

- 바꾸는 것은 **화면 경계**다. 저장 키, API 필드, 이벤트 이름, snapshot 원시 값, 저장된 대화 제목, 코드 식별자(`maestro`, `reviewer`)와 DESIGN·역할 계약의 내부 역할 설명은 그대로다.
- 파싱·연결·트리거 키로 쓰이는 저장 글은 번역하지 않는다. 표시할 때만 번역한다 (DESIGN §20 "판정·파싱에 쓰는 저장 글은 원문 유지, 화면에서만 번역"). 아래 retro 카드 접두와 넘김 대화 제목 줄이 그 사례다.
- 활동어 "리뷰"/"검토"(`설계 리뷰 …` 안내, `Goal 리뷰` 단계)와 DESIGN의 API 종류 기술어 "채팅 방식·채팅 모델"은 바꾸지 않았다. 후자는 Chat Completions 방식을 가리키는 기술어다 ([[judge-service]]).
- CLI `theora status`와 같은 표를 내는 UI 텍스트 `/status`(`cmd/theora/output.go`·`ui.go`)는 agent·스크립트가 읽는 도구 출력이라 이번 범위 밖이다. 콘솔 화면은 이 표가 아니라 snapshot을 그린다.

## 이름 표 두 벌

| 쪽 | 표 | 위치 |
| --- | --- | --- |
| 콘솔 JS | `roleNames`·`stageRoles` | `cmd/theora/console/views.js.d/12-names.js` (이 Goal 이전부터 있던 화면 역할명 표, 읽기만 확인) |
| Go (화면 경계) | `consoleRoleName(code, value)` | `cmd/theora/telegram_status.go` |

`consoleRoleName`은 역할 값(`designer`·`maestro`…)과 stage 값(`implement`·`review`·`merge`·`design_review`·`brief`·`check`…)을 한국어 화면 이름으로 옮긴 뒤 `lang.Text(code, …)`로 현재 언어에 번역한다. 표에 없는 값(예: 정지 사유 `exit`)은 그대로 돌려준다. 한 값이 영어에서는 `조율자` → `Maestro`처럼 번역된다 (`core/lang/en/board.json`). `merge` stage는 `조율자`로 보이고 `gate`는 `Gate`, `grade`는 `심판`이다.

## 적용 지점 (Go)

| 화면 | 코드 | 결과 |
| --- | --- | --- |
| Telegram `/status` 실행 목록 | `telegramStatus`가 `r.Stage`를 `consoleRoleName`에 통과 | `T-<n> 구현자 r<round> <경과>` |
| 받은편지함 조율자 행 | `console_snapshot.go`의 `consoleMaestroRow` | title이 화면 역할명, 한도 글은 `한도 도달` (원시 `limit_seq` 등은 그대로) |
| 엔진 정지 알림 | `consoleStopNotice`가 종료 사유를 `consoleRoleName`에 통과 | 저장된 `stop_reason=maestro`는 `이유: 조율자`, `exit`는 그대로. 받은편지함과 Telegram이 같은 함수를 쓴다 (`console_snapshot.go`, `telegram_notices.go`) |
| 콘솔 로그 행 | `console_log_summary.go`의 `consoleEventSummary`·`consoleGoalUpdateText` | `{"maestro":"limit reached"}` note는 `조율자`·`한도 도달`, Goal 갱신과 줄 예산 승인(`line_grant.by`)의 주체도 화면 역할명 |
| Telegram 한도 알림 | `telegram_notices.go` | ` 조율자 한도 도달` |
| 보고자 요청 고정 안내 | `telegram_brief.go`의 `briefRequest`·`sendBriefings`, `core/store/briefings.go` | `엔진이 꺼져 있어 보고자가 없습니다`, `보고자가 답하지 못했습니다(시간 초과)`. `telegramControlHelp`(`telegram_poll.go`)의 마지막 줄도 `보고자 브리핑` |
| 설계 검토 실패 안내 | `core/engine/design_review.go` | `검토자가 답하지 못했습니다 (<failure>).` |

콘솔 로그에서 문장으로 요약하는 것은 이 세 가지(조율자 한도 note, Goal 갱신, 줄 예산 승인)뿐이다. 그 밖의 note·도구 결과는 기록 원문을 잘라 보이는 기술 기록이라 `briefer.EventSummary`가 하던 대로 둔다.

## 적용 지점 (콘솔 JS)

retro 카드 상담의 화면 글은 `회고 카드 …`다. 저장되는 첫 입력·대화 제목은 `retro 카드 <id>…`로 남는다. `core/engine/retro_cards.go`가 이 접두로 카드와 대화를 잇기 때문이다 (`24-inbox.js`의 `submitRetroStart`가 `retro 카드 ${card.id}를 상담하자`를 보낸다).

- 표시 함수 하나 `retroCardText`(`views.js.d/08-assistant-turn.js`)가 저장 글의 정확한 꼴 `retro 카드 <id>`·`retro 카드 <id>를 상담하자`만 `회고 카드 …`로 바꾼다. 사용자가 직접 쓴 다른 글의 `retro 카드`는 그대로다.
- 대화 제목 표시 `chatTitle`(같은 파일)과 첫 턴 본문 표시(`design.js.d/00-templates.js`의 `V.retroCardText(turn.text)`)가 같은 함수를 쓴다.
- 상담 시작 대화상자 글은 `views.js.d/34-accounts.js`의 `retroStartDialog`가 언어 표 키 `회고 카드 {0}를 상담할 모델과 추론을 고릅니다.`로 직접 쓴다 (표시 글만 바뀌고 저장 접두는 그대로).

## 넘김 대화

`cmd/theora/handover_chat.go`의 `openHandoverChat`가 `AddHandoverChat`에 넘기는 첫 입력은 두 줄이다 ([[design-chat]]의 넘김 절).

- 첫 줄 `T-<n> 넘김 분석`은 **원문**(`fmt.Sprintf`)으로 저장한다. 이 줄이 대화 제목이 되고 화면의 `chatTitle`이 `^(T-\d+) 넘김 분석$`로 알아보기 때문이다. 영어 설정에서도 저장 제목은 한국어 원문이고 번역은 표시가 맡는다.
- 둘째 줄 `handoverRequest`("…조율자에게 지시를 보내…")와 첨부 `handover.md`의 `조율자 run: %d`·`## 조율자 넘김 사유`는 `lang.Text`로 번역해 저장한다. 파싱 키가 아니다.

리뷰에서 나온 교훈은 [[review-lessons]]의 "화면 용어" 절에 있다.

## agent가 사람에게 쓰는 글

agent 글은 사후 필터가 아니라 **지시 한 줄**로 맞춘다. `core/agent/loop.go`의 `languageSection`(`finishSpec`이 모든 역할 지시문 끝에 붙인다)이 만든다.

```
# Language

Write human-facing text in <언어>.
In text written for a person, call roles 설계자·구현자·검토자·조율자·보고자·정리자·회고자·착륙 확인 and a conversation 대화; leave identifiers, commands, paths and quoted source text unchanged.
```

각 낱말은 현재 언어 표에서 `lang.Text(code, …)`로 읽는다(영어에서는 `Maestro` 등). 이 줄은 `# Language`를 만드는 한 곳에만 있어 설계자 대화·Theora 대화를 포함한 모든 역할에 같이 붙는다 ([[roles-and-agent-loop]]).

역할 계약의 내부 역할 설명(Maestro, implementer, reviewer)은 그대로다. 대신 사람에게 쓸 표현을 지정한 문장만 용어 줄과 어긋나지 않게 고쳤다.

- 보고자 `roles/briefer/agent.md`의 보고 순서와 `roles/briefer/skills/explain-stuck.md`: "(Maestro handling)" 대신 `조율자 역할이 처리 중 — 이름은 `# Language`의 화면 역할명`.
- `roles/designer/skills/handover.md`의 보고 예시 순서(결과 항목).

모델이 지시를 따르는지는 이 위키가 관측하지 못했다. 설계는 착륙 뒤 운영자가 한두 건을 보고 어긋나면 `.theora/evidence/screen-terms/`에 기록하는 것으로 정했다.

## 테스트가 지키는 약속

`docs/core/TESTS.md`의 계약 이름과 테스트가 대응한다 (한 계약에 top-level 테스트 하나, 단언은 그 이름의 테스트에 둔다).

- `RoleInstructions`·`RoleFiles`·`SkillLoading` (`core/agent/contract_*_test.go`): 기대 지시문의 `# Language`가 언어 표의 화면 역할명(착륙 확인 포함)과 대화 낱말을 담고, 보고자 계약에 "(Maestro handling)"이 없다.
- `LanguageNotice`: `/status` 실행 목록이 `구현자`·`조율자`(영어 표 값)로 보인다. `TelegramNotices`: 정지 알림 `이유: 조율자`와 한도 알림. `TelegramConversation`: 보고자 안내와 도움말.
- `ConsoleInbox`·`LanguageLog`·`LanguageChat`(`console_language_chat_test.mjs`)·`HandoverChat`·`DesignRegistration`·`DraftRegister`: 위 표의 각 화면 글.

## 아직 확인하지 못한 것

설계의 "착륙 뒤 확인"(한국어 화면 전체에 `Maestro`·`리뷰어`·`limit reached`·`retro 카드`가 없는지, 다음 넘김 대화 답과 escalate 사유에서 화면 역할명이 쓰이는지)은 운영자 몫이며 이 위키는 실행 결과를 관측하지 못했다. 위 코드 위치와 테스트 이름은 현재 파일에서 확인했지만 테스트를 다시 실행하지는 않았다.
