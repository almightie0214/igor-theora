# 사람에게 보이는 글에서 역할은 화면 역할명, 채팅은 대화로 부른다 (screen-terms)

사람이 읽는 글(콘솔·Telegram·agent가 사람에게 쓰는 글)에서 역할은 콘솔의 화면 역할명(설계자·구현자·검토자·조율자·보고자·정리자·회고자)으로, 대화는 "대화"로 부른다. Maestro·리뷰어 같은 내부 이름과 "채팅"이 섞여 보이지 않는다.

## 0. 결과

사용자 결정(2026-10-26, 운영 세션, 원문): "그리고 '구현자', '채팅', '비서' 등 단어가 혼재돼있어." 뒤에 "채팅은 '대화'로, 역할은 화면 역할명(구현자·검토자·조율자)으로 통일해. Maestro도 화면에서는 조율자로." 비서는 G-423 `assistant-name`이 다룬다.

지금의 동작(코드 확인, origin/main `88766aec`):

- 콘솔의 역할 표(`12-names.js`의 `roleNames`·`stageRoles`)는 이미 화면 역할명이다: designer 설계자, implementer 구현자, reviewer 검토자, maestro 조율자, briefer 보고자, curator 정리자, retro 회고자, checker 착륙 확인. 언어 표가 번역한다(영어 표는 `조율자` → `Maestro`).
- 이 표를 거치지 않고 내부 이름이 사람에게 보이는 곳:
  - 받은편지함 조율자 행: `consoleMaestroRow`(console_snapshot.go)의 한도 글 ` limit reached`가 한국어 화면에도 영어로 보인다. 행의 원시 title `Maestro`는 화면에서 `inboxTitle`이 이미 `roleName('maestro')`로 바꾸므로 화면 결함이 아니다(snapshot 값만 내부 이름).
  - Telegram `/status`: `telegramStatus`가 실행 목록에 `r.Stage`를 그대로 넣는다. 목록은 `LatestTaskRuns`(조율자·보고·설계·회고·확인 run 제외)의 `implement`·`review`·`merge` 등이다.
  - 콘솔 로그 행: `consoleEventSummary`가 `briefer.EventSummary`로 note를 요약해 `{"maestro":"limit reached"}`가 `maestro`·`limit reached`로 보이고, 주체 역할 값을 앞에 붙이는 두 요약이 있다: Goal 갱신(`consoleGoalUpdateText`의 `update.By`)과 줄 예산 승인(`line_grant.by`, 조율자의 `GrantBudget`이 `maestro`로 기록, 예: `줄 예산 승인 · maestro: sqlite_tables +1`).
  - retro 카드 상담: 대화 제목 표시(`08-assistant-turn.js`의 `chatTitle`), 첫 턴 본문 표시(`design.js.d/00-templates.js`의 `turnRequest`가 저장 글 `retro 카드 12를 상담하자`를 그대로 보임), 상담 시작 대화상자(`views.js.d/34-accounts.js`의 `retroStartDialog`)가 `retro 카드 …`를 보인다. 저장되는 글 `retro 카드 <id>…`(`24-inbox.js`의 `submitRetroStart`가 보내는 첫 입력, 대화 제목이 된다)는 `retro_cards.go`가 `DesignChatGoalsByPrefix`로 카드와 잇는 접두라 저장 형식은 바꿀 수 없다.
  - 엔진 정지 알림: `consoleStopNotice`가 저장된 종료 사유 `stop_reason=maestro`를 `이유: maestro`로 만들고, 받은편지함(`consoleSystemInbox`)과 Telegram(`telegramSystemNotices`)이 그대로 보인다(DESIGN §19.6은 저장된 `maestro` 종료 기록도 표시한다고 적는다).
  - 보고자(briefer) 요청의 고정 안내: `telegram_brief.go`의 `briefRequest`("엔진이 꺼져 있어 담당자가 없습니다"), `sendBriefings`와 `core/store/briefings.go`("담당자가 답하지 못했습니다(시간 초과)"), `telegramControlHelp`의 도움말("담당자" 브리핑). 이 요청은 `runBrief`가 briefer 역할로 실행한다.
  - 전수 확인(2026-10-26): 언어 표 다섯 개의 모든 키와 `cmd/theora`·`core`의 사람용 문자열에서 담당자·agent·Maestro·maestro·리뷰어·역할 영문명·retro·채팅을 검색했고, 위 목록과 아래 제외 항목 밖의 사람용 경로는 없다. 역할·stage 값이 사람용 글에 끼워지는 곳은 `telegramStatus`(stage), `consoleStopNotice`(종료 사유), `consoleEventSummary`의 주체(Goal 갱신·줄 예산 승인)와 note 머리이고, `output.go`의 run 라벨은 CLI 표다.
  - CLI `theora status`와 UI 서버의 텍스트 `/status`(`ui.go`의 `uiRead`→`statusOutput`, 같은 `output.go`의 `maestroOutput`·`taskRow`)도 `MAESTRO`·stage 값·`limit reached`를 쓴다. 이 표는 비서 run 규칙(`theora status` 허용)과 운영 스크립트가 읽는 도구 출력이며, 콘솔 화면은 이 표가 아니라 snapshot을 그린다.
  - Telegram 한도 알림: `telegramMaestroNotices`의 ` Maestro 한도 도달`.
  - 설계 대화의 검토 실패 안내: `리뷰어가 답하지 못했습니다 (%s).`(design_review.go).
  - 넘김 대화: 첫 입력 글 `handoverRequest`(G-420 뒤 "…Maestro에게 지시를 보내…")와 첨부 `handover.md`의 `Maestro run:`·`## Maestro 넘김 사유`(handover_chat.go). 사람이 대화 화면에서 읽는다.
  - agent가 사람에게 쓰는 글: 모든 역할 지시문 끝의 `# Language`(agent `loop.go`)는 "Write human-facing text in 한국어."뿐이다. 역할 계약은 내부 이름(Maestro, implementer, reviewer)으로 쓰여 있어 agent 답·escalate 사유·브리핑에 "Maestro"·"리뷰어"·"채팅"이 그대로 나온다(운영 예: 넘김 대화 답 "Maestro가 부탁한 …").
- 코드의 사람용 글에 "채팅"은 없고, README의 "설계 채팅"(2곳)과 그 옆 "리뷰어 검토"가 사람이 읽는 문서에 남아 있다.
- 역할 계약 중 사람에게 쓸 표현을 지정한 문장이 내부 이름을 쓴다: 보고자 `roles/briefer/agent.md`의 보고 순서 "blocked/waiting (Maestro handling)", `roles/briefer/skills/explain-stuck.md`의 "say stopped/waiting (Maestro handling)". G-420이 고친 뒤의 `roles/designer/skills/handover.md`도 보고 예시에 "Maestro에 전달됨"을 쓴다(G-420 §0 결과 6). DESIGN의 "채팅 방식·채팅 provider·채팅 모델"은 Chat Completions 방식의 API 종류를 가리키는 기술어다.

결과(착륙 뒤 참이어야 하는 것):

1. **agent가 사람에게 쓰는 글.** `# Language` 절이 언어 한 줄과 함께 용어 한 줄을 갖는다: 사람에게 쓰는 글에서 역할은 `<화면 역할명 목록>`으로, 대화는 `<대화>`로 부르고, 식별자·명령·경로·인용 원문은 그대로 둔다. 목록과 대화 낱말은 현재 언어의 언어 표에서 콘솔과 같은 키로 읽는다(한국어 설계자·구현자·검토자·조율자·보고자·정리자·회고자·착륙 확인, 대화. 영어는 영어 표의 값이라 조율자가 `Maestro`다). 이 줄은 `# Language`를 만드는 한 곳에만 있으며 모든 역할(설계자 대화·Theora 대화 포함)에 같이 붙는다. 역할 계약의 내부 역할 설명은 바꾸지 않되, 사람에게 쓸 표현을 지정한 문장(보고자의 "(Maestro handling)" 두 곳, handover skill의 보고 예시)은 "조율자 역할이 처리 중 — 이름은 `# Language`의 화면 역할명"으로 바꿔 용어 줄과 어긋나지 않게 한다. G-420의 자동 전송 동작은 그대로다.
2. **화면·Telegram의 고정 글.** 화면 경계에서 내부 값을 이름으로 바꾼다. `cmd/theora`에 역할·stage 값을 화면 역할명으로 바꾸는 표 하나를 두고(콘솔 `stageRoles`와 같은 값, 언어 표로 번역) 다음이 쓴다: Telegram `/status` 실행 목록의 stage, 콘솔 로그 행에서 역할 값이 사람용 글에 들어가는 모든 자리(`maestro` note 머리, Goal 갱신 주체 `update.By`, 줄 예산 승인 주체 `line_grant.by`), 받은편지함 조율자 행 snapshot title. 한도 글은 받은편지함·로그 모두 `한도 도달`(언어 표). 엔진 정지 알림의 종료 사유가 역할 값(`maestro`)이면 같은 표로 `조율자`로 보인다(저장값은 그대로, 다른 사유 값은 지금처럼). 보고자 요청 안내는 `엔진이 꺼져 있어 보고자가 없습니다`, `보고자가 답하지 못했습니다(시간 초과)`, 도움말의 브리핑 담당도 `보고자`다(G-423이 바꾼 도움말의 표시 이름 부분은 그대로). Telegram 한도 알림은 ` 조율자 한도 도달`. 검토 실패 안내는 `검토자가 답하지 못했습니다 (%s).` 넘김 대화 첫 입력과 `handover.md`는 `조율자`(`조율자에게 지시를 보내…`, `조율자 run:`, `## 조율자 넘김 사유`)를 쓴다. retro 카드 상담의 화면 글은 `회고 카드 …`다: 대화 제목 표시와 첫 턴 본문 표시는 같은 표시 함수 하나가 저장 글의 정확한 꼴(`retro 카드 <id>`, `retro 카드 <id>를 상담하자`)만 바꾸고(사용자가 직접 쓴 다른 글은 바꾸지 않는다), 상담 시작 대화상자 글은 언어 표다. 저장되는 첫 입력·대화 제목 `retro 카드 <id>…`와 그 접두 연결은 그대로다. 모두 언어 표에 번역을 둔다.
3. **README.** "설계 채팅"을 "설계 대화"로, "리뷰어 검토"를 "검토자 검토"로 쓴다. DESIGN의 API 종류 기술어("채팅 방식" 등)는 그대로다.
4. 저장 키·API 필드·이벤트 이름·snapshot 원시 값·저장된 대화 제목·코드 식별자(`maestro`, `reviewer` 등)와 DESIGN·역할 계약의 내부 역할 설명은 바꾸지 않는다. CLI `theora status`와 같은 표를 내는 UI 텍스트 `/status`는 agent·스크립트가 읽는 도구 출력이라 바꾸지 않는다(사용자가 정한 범위는 "화면"이고, 콘솔 화면은 snapshot을 그린다).

확인(운영자, 착륙 뒤):

- 한국어 화면에서 받은편지함·콘솔 로그 행·Telegram 한도 알림·`/status`·넘김 대화 첫 입력·retro 카드 상담에 "Maestro"·"maestro"·"리뷰어"·"limit reached"·"retro 카드"가 없다. 다음 넘김 대화 답과 다음 escalate 사유(❓)에서 역할이 화면 역할명(조율자·구현자·검토자)으로 쓰인다. agent 글은 모델이 따르는 지시이므로 한두 건을 보고 어긋나면 기록한다(`.theora/evidence/screen-terms/`).

## 1. 부족한 것

1-1. 화면 경계 일부(받은편지함 한도 글, Telegram 고정 글·`/status`, 콘솔 로그 행, 검토 실패 안내, 넘김 대화, retro 카드 상담)가 내부 값(Maestro·maestro·리뷰어·limit reached·retro)을 그대로 쓴다.
1-2. agent에게 사람용 글의 용어를 알려 주는 곳이 없고, 사람용 표현을 지정한 역할 계약 문장이 내부 이름을 써서 agent 글이 내부 이름과 "채팅"을 그대로 쓴다.
1-3. README가 "설계 채팅"이라고 부른다.

## 2. 변경 (`terms-display`)

- `core/agent/loop.go`: `# Language` 절에 결과 1의 용어 줄(언어 표에서 읽음). `roles/briefer/agent.md`·`roles/briefer/skills/explain-stuck.md`·`roles/designer/skills/handover.md`의 사람용 표현 지정 문장.
- `cmd/theora`: 역할·stage 화면 이름 표 하나와 그것을 쓰는 `telegram_status.go`의 `telegramStatus`, `console_log_summary.go`의 `consoleEventSummary`·`consoleGoalUpdateText`, `console_snapshot.go`의 `consoleMaestroRow`·`consoleStopNotice`. 보고자 안내 글: `telegram_brief.go`의 `briefRequest`·`sendBriefings`, `telegram_poll.go`의 `telegramControlHelp`, `core/store/briefings.go`.
- 콘솔: retro 카드 저장 글의 표시 함수 하나를 `views.js.d/08-assistant-turn.js`의 `chatTitle`과 `design.js.d/00-templates.js`의 `turnRequest`가 쓰고, `views.js.d/34-accounts.js`의 `retroStartDialog` 글(표시 글만).
- `cmd/theora/console_snapshot.go`의 조율자 행, `cmd/theora/telegram_notices.go`의 한도 알림, `core/engine/design_review.go`의 검토 실패 안내, `cmd/theora/handover_chat.go`의 첫 입력 글·첨부 머리.
- `core/lang/` 다섯 언어 표.
- README, DESIGN §12(사람에게 쓰는 글 단락에 용어 줄, 보고자 보고 순서), §18(받은편지함 조율자 행 글, 로그 행 요약, retro 카드 대화 제목·첫 턴 표시), §19(§19.2 상담 시작 대화상자 글 `retro 카드 <id>를 상담할 모델과 추론을 고릅니다.`, §19.5 Telegram `/status` 실행 목록 `T-<n> <stage> r<round> <경과>`의 stage를 화면 역할명으로·보고자 요청 안내·도움말, §19.6 엔진 정지 알림의 `maestro` 사유 표시, 한도 알림 글), §20.1(넘김 첫 입력 글), §20.6(검토 실패 안내 `리뷰어가 답하지 못했습니다 (<failure>).` → `검토자가 …`), TESTS.md의 해당 문장.

## 3. 하지 않는 것

- 활동어 "리뷰"/"검토"(`설계 리뷰 …` 대화 안내, `Goal 리뷰` 단계 이름 등)는 바꾸지 않는다. 사용자가 정한 범위는 역할 이름과 "채팅"이며, `설계 리뷰 …` 글은 저장된 대화 턴 글 형식이라 바꾸면 기존 턴 표시까지 다뤄야 한다. 따로 정한다.
- 역할 계약·DESIGN·코드 식별자의 내부 이름(Maestro, implementer, reviewer)은 바꾸지 않는다.
- 콘솔 로그 행에서 Theora가 문장으로 요약하는 세 가지(조율자 한도 note, Goal 갱신, 줄 예산 승인)만 바꾼다. 그 밖의 note·도구 결과는 `briefNote`·`briefCut`이 기록 원문(JSON 키·값)을 잘라 보이는 기술 기록이라 그대로다.
- 비서 이름(G-423)과 API 종류 기술어 "채팅"은 다루지 않는다.
- agent 글을 사후에 고쳐 쓰는 필터는 두지 않는다(지시 한 줄로 한다).

## 4. Task

Task 하나라 `goal-review`는 붙지 않는다.

1. **`terms-display` — 사람에게 보이는 역할·대화 이름을 화면 이름으로 쓴다** (production 약 110줄, 언어 표 별도). 선행: `assistant-name/name-display`(같은 언어 표·Telegram·DESIGN §19를 고치며, 그 선행 `handover-autosend/auto-tell`이 `handoverRequest`를 바꾼다). 읽기: 이 설계 §0~3, DESIGN §12 사람에게 쓰는 글·`# Language`·보고자, §18 받은편지함·로그·retro 상담, §19.2 retro 상담 시작, §19.5 Telegram `/status`·브리핑, §19.6 엔진 정지 알림, §19 한도 알림, §20.1 넘김 첫 입력, §20.6 설계 검토 실패. 코드: `core/agent/loop.go`의 `# Language` 절, `cmd/theora/console/views.js.d/12-names.js`의 `roleNames`, `core/lang`의 표 읽기(`lang.Text`), `cmd/theora/console_snapshot.go`의 `consoleMaestroRow`, `cmd/theora/telegram_notices.go`의 `telegramMaestroNotices`, `core/engine/design_review.go`, `cmd/theora/handover_chat.go`, `cmd/theora/telegram_status.go`의 `telegramStatus`, `cmd/theora/console_log_summary.go`의 `consoleEventSummary`·`consoleGoalUpdateText`, `core/briefer/log.go`의 `EventSummary`(읽기만), `core/engine/retro_cards.go`의 접두 연결(읽기만), `cmd/theora/console/views.js.d/08-assistant-turn.js`의 `chatTitle`, `cmd/theora/console/design.js.d/00-templates.js`의 `turnRequest`, `cmd/theora/console/console.js.d/24-inbox.js`의 `submitRetroStart`(읽기만), `cmd/theora/console/views.js.d/34-accounts.js`의 `retroStartDialog`, `cmd/theora/output.go`·`cmd/theora/ui.go`(읽기만, 제외 근거), `cmd/theora/telegram_brief.go`의 `briefRequest`·`sendBriefings`, `cmd/theora/telegram_poll.go`의 `telegramControlHelp`, `core/store/briefings.go`, `core/engine/brief.go`의 `runBrief`(읽기만), `roles/briefer/agent.md`, `roles/briefer/skills/explain-stuck.md`. 부족한 것: 1-1~1-3. 완료 조건: §0 결과 1~4가 반영되고, `TestRoleInstructions`·`TestRoleFiles`·`TestSkillLoading`의 기대 지시문이 용어 줄을 포함하고 한국어·영어 각각 그 언어 표의 역할명(착륙 확인 포함)·대화 낱말인 사례와 보고자 계약에 "(Maestro handling)"이 없는 사례가, `TestLanguageNotice`(`/status`)에 실행 중인 `implement`·`merge` run이 실행 목록에 `구현자`·`조율자`(영어 표 값)로 보이는 사례가, `TestTelegramConversation`(엔진 정지·시간 초과 브리핑 사례)에 `보고자가 없습니다`·`보고자가 답하지 못했습니다(시간 초과)`와 도움말의 `보고자` 사례가, `TestConsoleInbox`·`TestTelegramNotices`에 `stop_reason=maestro` 정지 알림이 `이유: 조율자`이고 `exit` 사유는 그대로인 사례가, `TestLanguageLog`에 `{"maestro":"limit reached"}` note, 조율자의 Goal 갱신, 조율자의 줄 예산 승인(`line_grant.by=maestro`)이 로그 행에 `조율자`·`한도 도달`로 요약되는 사례(한국어·영어)가, `TestLanguageChat`(`console_language_chat_test.mjs`)에 저장 제목 `retro 카드 12`와 첫 턴 글 `retro 카드 12를 상담하자`가 한국어 화면에서 `회고 카드 12`·`회고 카드 12를 상담하자`로 보이고(fixture에 그 첫 턴을 둔다), 다른 사용자 글의 `retro 카드`는 그대로이며, 상담 시작 글의 저장 접두는 `retro 카드 12`로 남는 사례가, `TestConsoleInbox`(`consoleInboxLimitReached`)에 조율자 행 title이 `조율자`이고 한도 글이 `한도 도달`이며 "Maestro"·"limit reached"가 없는 사례가, `TestTelegramNotices`(`caseTelegramWaitsForMaestroHandover`)에 한도 알림이 ` 조율자 한도 도달`인 사례가, `TestHandoverChat`에 첫 입력·`handover.md`가 `조율자`인 사례가, `TestDesignRegistration`(`checkReviewFailure`)과 `TestDraftRegister`에 검토 실패 안내가 `검토자가 답하지 못했습니다 (…)`인 사례가 있다. 리뷰 전 필수 검사: `go test ./core/agent -run '^(TestRoleInstructions|TestRoleFiles|TestSkillLoading)$' -count=1`, `go test ./core/engine -run '^(TestDesignRegistration|TestDraftRegister)$' -count=1`, `go test ./cmd/theora -run '^(TestConsoleInbox|TestTelegramNotices|TestTelegramConversation|TestHandoverChat|TestLanguageNotice|TestLanguageLog|TestLanguageChat)$' -count=1`. 변경 허용 경로: `core/agent/loop.go`, `core/agent/contract_role_files_test.go`, `core/agent/contract_role_instructions_test.go`, `core/agent/contract_skill_loading_test.go`, `core/engine/design_review.go`, `core/engine/contract_design_review_test.go`, `core/engine/draft_register_test.go`, `cmd/theora/console_snapshot.go`, `cmd/theora/telegram_notices.go`, `cmd/theora/telegram_status.go`, `cmd/theora/console_log_summary.go`, `cmd/theora/telegram_brief.go`, `cmd/theora/telegram_poll.go`, `cmd/theora/telegram_brief_contract_test.go`, `cmd/theora/telegram_contract_test.go`, `core/store/briefings.go`, `cmd/theora/handover_chat.go`, `cmd/theora/console/views.js.d/08-assistant-turn.js`, `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/views.js.d/34-accounts.js`, `cmd/theora/console_language_chat_test.mjs`, `cmd/theora/language_notice_contract_test.go`, `cmd/theora/language_log_contract_test.go`, `cmd/theora/language_chat_contract_test.go`, `roles/briefer/agent.md`, `roles/briefer/skills/explain-stuck.md`, `roles/designer/skills/handover.md`, `cmd/theora/handover_chat_contract_test.go`, `cmd/theora/contracts_test.go`, `cmd/theora/console_inbox_contract_test.go`, `cmd/theora/telegram_handover_contract_test.go`, `cmd/theora/language_notice_contract_test.go`, `cmd/theora/console_route_inbox_test.mjs`, `core/lang/`, `README.md`, `docs/core/design/12-roles.md`, `docs/core/design/18-console.md`, `docs/core/design/19-notify.md`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`.
