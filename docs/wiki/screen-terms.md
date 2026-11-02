---
description: 사람에게 보이는 글에서 역할은 화면 역할명, 채팅은 대화, 리뷰 활동은 검토로 부르는 규칙이 어느 경계에서 적용되고 무엇이 원문으로 남는지 설명한다
---

# 화면 용어 규칙 (screen-terms)

설계 `docs/design/screen-terms.md`의 결과다. 사람이 읽는 글(콘솔·agent가 사람에게 쓰는 글, 당시에는 Telegram도)에서 역할은 **화면 역할명**(설계자·구현자·검토자·조율자·보고자·정리자·회고자·착륙 확인)으로, 채팅은 **대화**로 부른다. Maestro·리뷰어·`maestro` 같은 내부 이름이 같은 화면에 섞이지 않게 하려는 것이다. 사용자 결정은 "채팅은 대화로, 역할은 화면 역할명으로 통일, Maestro도 화면에서는 조율자"다. 비서 이름은 별도 Goal이다 ([[design-chat]]의 비서 이름 절).

## 원칙: 보이는 곳만 바꾸고 저장·식별자는 원문

- 바꾸는 것은 **화면 경계**다. 저장 키, API 필드, 이벤트 이름, snapshot 원시 값, 저장된 대화 제목, 코드 식별자(`maestro`, `reviewer`)와 DESIGN·역할 계약의 내부 역할 설명은 그대로다.
- 파싱·연결·트리거 키로 쓰이는 저장 글은 번역하지 않는다. 표시할 때만 번역한다 (DESIGN §20 "판정·파싱에 쓰는 저장 글은 원문 유지, 화면에서만 번역"). 아래 retro 카드 접두와 넘김 대화 제목 줄이 그 사례다.
- 활동어는 "검토"로 통일했다(설계 검토·Goal 최종 검토, 아래 "검토 활동어" 절). DESIGN의 API 종류 기술어 "채팅 방식·채팅 모델"은 바꾸지 않았다. 후자는 Chat Completions 방식을 가리키는 기술어다 ([[judge-service]]).
- CLI `theora status`와 같은 표를 내는 UI 텍스트 `/status`(`cmd/theora/output.go`·`ui.go`)는 agent·스크립트가 읽는 도구 출력이라 이번 범위 밖이다. 콘솔 화면은 이 표가 아니라 snapshot을 그린다.

## 이름 표 두 벌

| 쪽 | 표 | 위치 |
| --- | --- | --- |
| 콘솔 JS | `roleNames`·`stageRoles` | `cmd/theora/console/views.js.d/12-names.js` (이 Goal 이전부터 있던 화면 역할명 표, 읽기만 확인) |
| Go (화면 경계) | `consoleRoleName(code, value)` | `cmd/theora/console_roles.go` (Telegram 채널이 있던 때는 `telegram_status.go`에 있었다) |

`consoleRoleName`은 역할 값(`designer`·`implementer`·`reviewer`·`curator`·`retro`·`checker`·`librarian`)과 stage 값(`implement`·`review`·`advisor`·`merge`·`design_review`·`check`·`gate`·`grade`…)을 한국어 화면 이름으로 옮긴 뒤 `lang.Text(code, …)`로 현재 언어에 번역한다. 표에 없는 값(예: 정지 사유 `exit`)은 그대로 돌려준다. 한 값이 영어에서는 `조율자` → `Maestro`처럼 번역된다 (`core/lang/en/board.json`). `merge` stage는 `조율자`로 보이고 `advisor`는 `검토자`, `gate`는 `Gate`, `grade`는 `심판`이다. `maestro`·`briefer`·`brief` 값은 `drop-maestro-briefer` 뒤 이 표에 없어 표에 없는 값처럼 원문으로 돌아간다(`merge` stage의 화면 이름 `조율자`는 남아 있다). 언어 표 쪽 `core/lang/en/board.json`에는 `조율자`·`보고자` 번역 항목이 남아 있다.

## 적용 지점 (Go)

| 화면 | 코드 | 결과 |
| --- | --- | --- |
| 엔진 정지 알림 | `consoleStopNotice`가 종료 사유를 `consoleRoleName`에 통과 | 표에 있는 값은 화면 이름으로, `exit`처럼 없는 값은 그대로. 받은편지함과 푸시 사건(`push_notices.go`의 `pushSystemNotices`)이 같은 함수를 쓴다 (`console_snapshot.go`) |
| 콘솔 로그 행 | `console_event_text.go`의 `consoleEventSummary`, `console_log_summary.go`의 `consoleGoalUpdateText` | Goal 갱신과 줄 예산 승인(`line_grant.by`)의 주체도 화면 역할명(예전의 `{"maestro":"limit reached"}` note 요약 분기는 없다) |
| 설계 검토 실패 안내 | `core/engine/design_review.go` | `검토자가 답하지 못했습니다 (<failure>).` |
| 설계 검토 턴 글·단계 이름 | `design_review.go`, `designer_continue.go`, `00-templates.js`, `12-names.js` | `설계 검토 r<n>: …`, `Goal 최종 검토` (아래 "검토 활동어" 절) |

Telegram `/status`·한도 알림·보고자 요청 안내처럼 Telegram 채널에 있던 적용 지점은 채널과 함께 사라졌다 ([[push-notifications]]).

콘솔 로그에서 문장으로 요약하는 것은 이 두 가지(Goal 갱신, 줄 예산 승인)뿐이다(`consoleEventSummary`). 그 밖의 note·도구 결과는 기록 원문을 잘라 보이는 기술 기록이다. 로그 사건 요약은 예전 `briefer.EventSummary`가 아니라 콘솔이 소유한다 (DESIGN §12.5·§18.6).

## 적용 지점 (콘솔 JS)

retro 카드 상담의 화면 글은 `회고 카드 …`다. 저장되는 첫 입력·대화 제목은 `retro 카드 <id>…`로 남는다. `core/engine/retro_cards.go`가 이 접두로 카드와 대화를 잇기 때문이다 (`24-inbox.js`의 `submitRetroStart`가 `retro 카드 ${card.id}를 상담하자`를 보낸다).

- 표시 함수 하나 `retroCardText`(`views.js.d/08-assistant-turn.js`)가 저장 글의 정확한 꼴 `retro 카드 <id>`·`retro 카드 <id>를 상담하자`만 `회고 카드 …`로 바꾼다. 사용자가 직접 쓴 다른 글의 `retro 카드`는 그대로다.
- 대화 제목 표시 `chatTitle`(같은 파일)과 첫 턴 본문 표시(`design.js.d/00-templates.js`의 `V.retroCardText(turn.text)`)가 같은 함수를 쓴다.
- 상담 시작 대화상자 글은 `views.js.d/34-accounts.js`의 `retroStartDialog`가 언어 표 키 `회고 카드 {0}를 상담할 모델과 추론을 고릅니다.`로 직접 쓴다 (표시 글만 바뀌고 저장 접두는 그대로).

## 넘김 대화

넘김 대화를 새로 만드는 코드는 없다([[design-chat]]의 옛 넘김 대화 절). 이 입력을 만들던 `cmd/theora/handover_chat.go`의 `openHandoverChat`은 Telegram 경로와 함께 사라졌고 이후 조율자 제거로 자동 처리·받은편지함 행·관련 번역 문구도 걷혔다. 아래 규칙은 이미 저장된 넘김 대화와 `chatTitle` 표시가 지키는 약속이다.

- 첫 줄 `T-<n> 넘김 분석`은 **원문**으로 저장했다. 이 줄이 대화 제목이 되고 화면의 `chatTitle`(`views.js.d/08-assistant-turn.js`)이 `^(T-\d+) 넘김 분석$`로 알아보기 때문이다. 영어 설정에서도 저장 제목은 한국어 원문이고 번역은 표시가 맡는다.
- 둘째 줄과 첨부 `handover.md`의 `조율자 run`·`조율자 넘김 사유` 머리는 당시 `lang.Text`로 번역해 저장했다. 파싱 키가 아니며 이미 저장된 글은 고치지 않는다. 이 문구를 만들던 코드와 전용 번역 항목은 지워졌고 화면 제목 변환 `{0} 넘김 분석`과 역할명 `조율자`만 이력 표시를 위해 번역 표에 남아 있다.

리뷰에서 나온 교훈은 [[review-lessons]]의 "화면 용어" 절에 있다.

## 검토 활동어 (`review-terms`)

설계 `docs/design/review-terms.md`의 결과다. 사용자 결정은 "설계 리뷰는 설계 검토로 가고 골 리뷰는 골 최종 검토"다. 화면 역할명 "검토자"와 활동어가 같은 낱말이 된다.

- **설계 검토 글은 새 저장 글이 `설계 검토 …`다.** `core/engine/designer_continue.go`의 검토 요청 턴 `설계 검토 · <goal> r<n>`, `design_review.go`의 답 첫 줄(`설계 검토 r<n>: 수정 요청 — blocking …`·`: PASS.`·`: PASS (run <id> 재사용).`)과 반영 턴 글 `설계 검토 r<n> (run <id>)의 지적을 반영한다.`가 그렇다. 답 본문의 `**검토 요약**`·`다음 검토가 판정하지 않음`(`design_review_answer.go`)과 안내·오류 글(`design_review.go`·`designer.go`, 언어 표 키 `r%d 설계 검토를 시작합니다…`·`검토가 한도를 넘어…` 등)도 같은 낱말이다.
- **화면은 옛 머리와 새 머리를 모두 읽는다.** 저장된 대화 턴은 영구 기록이라 착륙 전 `설계 리뷰 …` 머리가 남는다. `cmd/theora/console/design.js.d/00-templates.js`의 `reviewText`(머리 다섯 꼴)와 `turnRequest`(반영 턴의 판본 추출)가 정규식 `설계 (?:리뷰|검토)`로 둘을 같이 읽어 언어 표 글(`설계 검토 …` 키)로 보인다. 머리 밖의 옛 본문(`**리뷰 요약**` 등)은 기록 원문 그대로 보이고 고치지 않는다. 콘솔 글 `검토 지적 반영 · {0}`·`검토 지적 보기`는 같은 파일이 쓴다.
- **Goal 최종 검토.** 콘솔 단계 이름 `goal_review`는 `Goal 최종 검토`(`views.js.d/12-names.js`의 `stageNames`)이고, 새로 등록하는 Goal의 goal-review Task 제목도 언어 표 키 `Goal 최종 검토`다(`core/store/tasks.go`의 `addGoalTx`와 `core/store/goal_update.go`가 `graph.WithGoalReview`에 넘긴다). Task id `goal-review`와 단계 값 `goal_review`는 그대로다. 영어 표는 `Goal final review`·`Design review`다(`core/lang/en/board.json`).
- **바꾸지 않은 것.** 이미 저장된 열린 Task 행의 옛 제목 `Goal 전체 리뷰`는 전환 코드 없이 운영자가 `theora goal update`로 한 번 바꾸는 것으로 설계에 정했다. 이 위키는 그 전환을 했는지 확인하지 못했다. Task spec·모델에게 주는 packet(`core/engine/goal_review.go`의 `Title: Goal 전체 리뷰`, `design_review.go`의 `# Design review` 입력), REVIEW-PROTOCOL·DESIGN의 과정 이름 "리뷰"는 agent·개발 문서의 글이라 그대로다.
- 테스트: `TestDesignRegistration`·`TestDraftRegister`·`TestDraftReviewHistory`(`core/engine/contract_design_review*_test.go`, `draft_register_test.go`), `TestLanguageTalk`(`language_talk_contract_test.go`, goal-review 제목), `TestGoalUpdate`(`core/store/contract_goal_update_test.go`), `TestLanguageChat`(`console_language_chat_test.mjs`) 등이 새 글을 단언한다. 테스트는 다시 실행하지 않았다.

## agent가 사람에게 쓰는 글

agent 글은 사후 필터가 아니라 **지시 한 줄**로 맞춘다. `core/agent/loop.go`의 `languageSection`(`finishSpec`이 모든 역할 지시문 끝에 붙인다)이 만든다.

```
# Language

Write human-facing text in <언어>.
In text written for a person, call roles 설계자·구현자·검토자·조율자·보고자·정리자·회고자·착륙 확인 and a conversation 대화; leave identifiers, commands, paths and quoted source text unchanged.
```

각 낱말은 현재 언어 표에서 `lang.Text(code, …)`로 읽는다(영어에서는 `Maestro` 등). 이 줄은 `# Language`를 만드는 한 곳에만 있어 설계자 대화·Theora 대화를 포함한 모든 역할에 같이 붙는다 ([[roles-and-agent-loop]]).

역할 계약의 내부 역할 설명(Maestro, implementer, reviewer)은 그대로다. 대신 사람에게 쓸 표현을 지정한 문장만 용어 줄과 어긋나지 않게 고쳤다.

- 보고자 `roles/briefer/agent.md`와 `roles/briefer/skills/explain-stuck.md`에 있던 "(Maestro handling)" 대체 문구는 보고자 역할 폴더가 사라지며 함께 없어졌다 ([[roles-and-agent-loop]]).

모델이 지시를 따르는지는 이 위키가 관측하지 못했다. 설계는 착륙 뒤 운영자가 한두 건을 보고 어긋나면 `.theora/evidence/screen-terms/`에 기록하는 것으로 정했다.

## 테스트가 지키는 약속

`docs/core/TESTS.md`의 계약 이름과 테스트가 대응한다 (한 계약에 top-level 테스트 하나, 단언은 그 이름의 테스트에 둔다).

- `RoleInstructions`·`RoleFiles`·`SkillLoading` (`core/agent/contract_*_test.go`): 기대 지시문의 `# Language`가 언어 표의 화면 역할명(착륙 확인 포함)과 대화 낱말을 담는다.
- `LanguageNotice`(`cmd/theora/language_notice_contract_test.go`): 영어 설정의 엔진 정지 받은편지함 행에 한국어가 없고, `consoleRoleName`이 `implement`→`Implementer`, `merge`→`Maestro`, `advisor`→검토자 표 값을 돌려주며, 준비된 설계 행과 회고 카드 언어 전환을 확인한다. 예전의 `TelegramNotices`·`TelegramConversation` 계약은 Telegram과 함께 사라졌다.
- `ConsoleInbox`·`LanguageLog`·`LanguageChat`(`console_language_chat_test.mjs`)·`DesignRegistration`·`DraftRegister`: 위 표의 각 화면 글.

## 아직 확인하지 못한 것

설계의 "착륙 뒤 확인"(한국어 화면 전체에 `Maestro`·`리뷰어`·`limit reached`·`retro 카드`가 없는지, 이전 넘김 대화 답과 escalate 사유에서 화면 역할명이 쓰이는지)은 당시 설계의 항목이며 지금은 새 넘김 대화가 생기지 않는다. 이 확인은 운영자 몫이며 이 위키는 실행 결과를 관측하지 못했다. 위 코드 위치와 테스트 이름은 현재 파일에서 확인했지만 테스트를 다시 실행하지는 않았다.
