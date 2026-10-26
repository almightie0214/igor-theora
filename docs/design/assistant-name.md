# 비서를 설정한 이름으로, 없으면 Theora로 부른다 (assistant-name)

화면·Telegram·모델 입력에서 대화 상대를 "비서"라고 부르던 곳을 모두, 설정에 이름이 있으면 그 이름으로, 없으면 `Theora`로 부른다. 사용자는 한 대상이 "비서"와 "코리스"로 섞여 보이지 않게 된다.

## 0. 결과

사용자 결정(2026-10-26, 운영 세션, 원문): "그리고 '구현자', '채팅', '비서' 등 단어가 혼재돼있어." 뒤에 "이름이 있으면 이름으로, 없으면 Theora 라고 하자." 이 Goal은 그중 대화 상대의 이름만 다룬다. 채팅·대화, 구현자·Maestro·조율자는 사용자가 아직 단어를 정하지 않아 범위 밖이다.

지금의 동작(코드 확인, origin/main `8468ad59`):

- 이름 설정은 `assistant.name`(1–20 rune, 빈칸 허용)이다. 엔진은 대화 run 입력의 `# Turn`에 `네 이름: <name>`을 넣고 이름이 없으면 `비서`를 쓴다(`designer.go`의 대화 준비). 이전 턴을 다시 싣는 `assistantTurnBlock`은 답 앞에 `비서: `를 붙이고, 이를 묶는 `assistantConversation`은 대화 입력(`designer_packet.go`의 `writeDesignContext`, 일반·이어받기 모두)과 대화 압축(`chat_checkpoint.go`의 `compactChat`, 길이 계산 포함)이 부른다. `assistantDisabled`("비서가 꺼져 있습니다…")는 선언만 있고 쓰는 곳이 없다(대화 설정에 켜기·끄기가 없다, DESIGN §11.5).
- 콘솔은 이름과 사진을 대화 머리·답 머리에 보이고(`assistantIdentity`·`assistantPhoto`), 이름이 없으면 `t('비서')`를 쓴다(사진 alt, 머리 접근 이름, 설정의 이름 입력란 placeholder 포함). 받은편지함 넘김 행의 종류 이름은 `비서 분석`이고, 설정 저장 실패는 `비서 설정을 저장하지 못했습니다.`다. 이 설정 탭의 이름은 `대화`다(DESIGN §18).
- Telegram은 `🔐 비서 승인 요청`(승인 카드 첫 줄), `🔐 비서 승인 요청이 길어 콘솔에서 결정하세요`, `비서 모델을 확인하지 못했습니다`, `비서에게 전달하지 못했습니다`, `비서 승인 요청 조회 실패`, `비서 결정 저장 실패`, `비서 %s을 기록했습니다`, `⚠ 비서가 주입 의심 내용을 표시해 넘겼습니다: `, 도움말의 `비서 분석·비서 출력 메시지에 답장하면 해당 대화로 이어집니다`를 쓴다(`telegram_assistant.go`, `telegram_poll.go`). 승인 카드(`telegramAssistantCard`)는 항상 허용 규칙이 있으면 `telegramAssistantInstructions`, 없으면 `telegramRunInstructions`로 끝나고, 답장(`assistantReply`)은 `telegramCardText`로 첫 줄 `🔐 비서 승인 요청`(언어별 표)과 두 끝 줄 중 하나를 비교해 알아본다. 비서 알림 후보(`telegramAssistantNotices`)는 `telegramProjectCandidates`에서 프로젝트 경로 없이 불린다. DESIGN §20.9는 이름이 "빈칸이면 `비서`"이고 "Telegram 이름·사진과 승인 머리 문구는 콘솔 프로필과 별개로 유지한다"고 적는다.
- G-420 `handover-autosend`의 `auto-tell`이 넘김 Telegram 머리(`🧭 … 비서 분석`)를 `넘김 처리`·`넘김 처리 못 함`으로 바꾸고, 같은 파일들(`telegram_assistant.go`, `telegram_poll.go`가 읽는 도움말, `core/lang/`, DESIGN §19)을 고친다. 그 Goal은 대기열 정지 알림 본문 `비서 대화가 멈췄습니다`를 새로 더한다.
- 한국어 조사는 앞 글자의 받침에 따라 바뀐다(코리스가, Theora가는 맞지만 이름에 따라 이/가가 달라진다).

결과(착륙 뒤 참이어야 하는 것):

1. **이름 하나.** `core/config`의 함수 하나가 표시 이름을 정한다: `assistant.name`의 앞뒤 공백을 자른 값, 비었거나 설정이 없으면 `Theora`. 엔진은 대화 준비에서 한 번 구한 이름을 `네 이름:`과 `assistantConversation`(→`assistantTurnBlock` 답 머리)에 넘기며, 대화 입력과 대화 압축(길이 계산 포함) 모두 같은 이름을 쓴다. Telegram 글은 그 메시지·답장이 속한 프로젝트 경로의 설정으로 이 함수를 부른다(`telegramProjectCandidates`가 가진 프로젝트 경로를 `telegramAssistantNotices`까지 넘긴다). 콘솔은 이미 받는 프로필 name이 비면 `Theora`를 쓴다(번역하지 않는 고유 이름).
2. **사용자에게 보이는 "비서"가 없다.** 대화 상대를 가리키던 글은 모두 표시 이름으로 바뀐다. 이름이나 %s 자리 뒤에 받침에 따라 바뀌는 조사(이/가, 을/를, 은/는, 과/와)를 붙이지 않는다. `에게`처럼 바뀌지 않는 조사는 쓴다. 주어로 쓰던 문장은 `<이름>: <문장>` 꼴로 쓴다. 바뀌는 글:
   - 엔진: 이전 턴 답 머리 `<이름>: `. 쓰이지 않는 `assistantDisabled`는 지운다(새 꺼짐 경로를 만들지 않는다).
   - 콘솔: 이름 없음 대체값 `Theora`(대화 머리·답 머리·사진 alt·설정 이름 입력란 placeholder), 받은편지함 넘김 행 종류 `<이름> 분석`(이름은 서버가 그 행의 프로젝트 설정으로 표시 이름 함수를 불러 행에 싣는다. 받은편지함은 대화 프로필을 읽지 않기 때문이다), 설정 저장 실패 `대화 설정을 저장하지 못했습니다.`(탭 이름).
   - Telegram: `🔐 <이름> 승인 요청`, `🔐 <이름> 승인 요청이 길어 콘솔에서 결정하세요`, `<이름> 모델을 확인하지 못했습니다`, `<이름>에게 전달하지 못했습니다`, `<이름> 승인 요청 조회 실패`, `<이름> 승인 결정 저장 실패`, `<이름> 승인 결정 기록: %s`(%s는 사람이 답한 승인·항상·거부), `⚠ <이름>: 주입 의심 내용을 표시해 넘겼습니다: `, 도움말 `넘김 처리·<이름> 답 메시지에 답장하면 해당 대화로 이어집니다`, G-420의 대기열 정지 알림 본문 `<이름> 대화가 멈췄습니다`.
   - 언어 파일(en·ja·zh-Hans·zh-Hant)도 같은 자리에 이름을 넣는다(영어의 "Assistant"·"assistant"도 이름으로).
3. **승인 카드 답장은 이름과 무관하게 알아본다.** 승인 카드 답장 판정은 첫 줄이 `🔐 `로 시작하고 끝 줄이 지금과 같은 두 안내 중 하나(`telegramAssistantInstructions` 또는 `telegramRunInstructions`, 언어별 표)인지로 본다. 첫 줄의 이름 글자는 비교하지 않는다. 그래서 이름을 바꾼 뒤에도, 착륙 전에 보낸 `🔐 비서 승인 요청` 카드(항상 규칙 있음·없음 둘 다)에 답장해도 지금처럼 처리된다. 저장된 메시지 연결 검사(`TelegramAssistantAsk`)는 그대로라 카드 모양을 흉내 낸 다른 메시지는 승인 요청이 되지 않는다. 안내 끝 줄이 없는 콘솔 안내 카드(`… 승인 요청이 길어 콘솔에서 결정하세요`)는 지금처럼 답장 대상이 아니고, `🔧` 명령 승인 카드 판정은 그대로다.
4. 저장 키·API 필드·코드 식별자(`assistant`, `assistant-out:` 등)와 DESIGN의 내부 개념어 "비서"는 바꾸지 않는다. DESIGN은 사용자에게 보이는 글이나 모델 입력의 이름을 정한 문장만 고친다. 기본 이름을 정한 문장은 §11.5(이름이 없으면 표시 이름), §12.6(`네 이름:` 기본값), §18(대화 탭 이름 칸), §19(받은편지함 종류 이름, `🔐` 승인 요청 제목), §20.4(Turn 이름 기본값), §20.9(대화 프로필 기본값)이며 모두 고친다(DESIGN 전체 검색으로 확인). `비서 분석`·`비서 출력` 같은 메시지 종류의 내부 이름은 그대로다. Telegram 봇 계정의 이름·사진은 콘솔 프로필과 별개로 남는다(메시지 글만 바뀐다).

확인(운영자, 착륙 뒤):

- 이름이 `코리스`인 운영 홈에서 콘솔 대화 머리·받은편지함·Telegram 승인 카드·도움말(`/help`)에 "비서"가 없고 `코리스`로 보인다. 설정에서 이름을 비우면 같은 자리가 `Theora`로 보인다(확인 뒤 이름을 되돌린다). 착륙 전 승인 카드가 남아 있으면 답장해 처리되는지 본다.

## 1. 부족한 것

1-1. 같은 대화 상대를 "비서"(기본값·Telegram·받은편지함·오류)와 설정한 이름으로 섞어 부른다.
1-2. 승인 카드 답장 판정이 "비서"라는 글자에 묶여 있어 이름으로 바꾸면 답장을 알아보지 못한다.

## 2. 변경 (`name-display`)

- `core/config/assistant.go`: 표시 이름 함수.
- `core/engine/designer.go`·`core/engine/assistant.go`·`core/engine/designer_packet.go`·`core/engine/chat_checkpoint.go`: `네 이름:`과 `assistantConversation`·`assistantTurnBlock`에 같은 이름을 넘기고, `assistantDisabled`를 지운다.
- `cmd/theora/telegram_assistant.go`·`cmd/theora/telegram_poll.go`·`cmd/theora/telegram_notices.go`: 결과 2의 Telegram 글과 결과 3의 판정, 프로젝트 경로를 `telegramAssistantNotices`까지 넘김. 표시 이름은 그 메시지가 속한 프로젝트 경로의 설정으로 읽는다(대화 준비와 같은 경로).
- `cmd/theora/console_inbox.go`: 넘김 행에 표시 이름 칸.
- 콘솔: `views.js.d/40-assistant.js`, `design.js.d/00-templates.js`, `console.js.d/24-inbox.js`, `console.js.d/64-assistant.js`.
- `core/lang/` 다섯 언어 표.
- DESIGN: §11.5(이름이 비면 `Theora`), §12.6(`네 이름:` 기본값), §18(대화 탭 이름 설명 "빈칸이면 비서", 대화 머리·사진 alt), §19(받은편지함 넘김 행 종류 이름, Telegram 승인 카드 첫 줄·답장 판정·도움말·주입 표시 글·대기열 정지 알림), §20.4(모델 입력 Turn의 "이름(기본 비서)" → 기본 `Theora`), §20.9(이름 "빈칸이면 `비서`" → `Theora`, "Telegram 이름·사진과 승인 머리 문구는 콘솔 프로필과 별개" → 봇 계정 이름·사진만 별개이고 메시지 승인 머리·글은 표시 이름). TESTS.md의 해당 문장.

## 3. 하지 않는 것

- 채팅·대화, 구현자·Maestro·조율자 용어 통일(사용자 결정 대기).
- 저장 키·API·코드 식별자·DESIGN 내부 개념어의 이름 변경.
- 조사 자동 선택(받침 판정). 조사가 필요 없는 문장 꼴로 쓴다.
- 이름 길이·형식 규칙 변경.

## 4. Task

Task 하나라 `goal-review`는 붙지 않는다.

1. **`name-display` — 대화 상대를 설정한 이름으로, 없으면 Theora로 보인다** (production 약 90줄, 언어 표 별도). 선행: `handover-autosend/auto-tell`(같은 Telegram 파일·언어 표·DESIGN §19를 고치고 넘김 머리 글을 바꾼다). 읽기: 이 설계 §0~3, DESIGN §11.5 assistant 설정, §12.6 비서 정책(`네 이름:`), §18 대화 탭·대화 머리, §19 받은편지함·Telegram 승인·도움말, §20.4 대화 입력 Turn, §20.9 대화 프로필. 코드: `core/config/assistant.go`의 `DefaultAssistant`, `core/engine/designer.go`의 대화 준비(`네 이름:`), `core/engine/assistant.go`의 `assistantTurnBlock`·`assistantConversation`·`assistantDisabled`, `core/engine/designer_packet.go`의 `writeDesignContext`, `core/engine/chat_checkpoint.go`의 `compactChat`·`chatCompactCount`, `cmd/theora/telegram_notices.go`의 `telegramProjectCandidates`, `cmd/theora/telegram_assistant.go`의 `telegramAssistantCard`·`assistantReply`·`telegramAssistantNotices`, `cmd/theora/telegram_assistant.go`, `cmd/theora/telegram_poll.go`의 `telegramCardText`·도움말, `cmd/theora/console/views.js.d/40-assistant.js`의 `assistantPhoto`·`assistantIdentity`, `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/console.js.d/24-inbox.js`, `cmd/theora/console_inbox.go`의 넘김 행, `cmd/theora/console/console.js.d/64-assistant.js`. 부족한 것: 1-1, 1-2. 완료 조건: §0 결과 1~4가 반영되고, `TestHarnessConfiguration`에 표시 이름 함수(이름 있음·공백뿐·설정 없음 → `Theora`) 사례가, `TestChatPacket`·`TestDesignConversation`에 이름이 없을 때 `네 이름: Theora`와 이전 턴 답 머리 `Theora: `(일반·이어받기 문맥), 이름이 있을 때 그 이름인 사례가, `TestChatCheckpoint`에 압축 입력의 답 머리가 표시 이름인 사례가, `TestTelegramChat`에 이름이 있는 승인 카드 첫 줄 `🔐 <이름> 승인 요청`과 그 카드 답장 처리(항상 규칙 있음·없음 두 끝 줄 모두), 옛 `🔐 비서 승인 요청` 카드 답장도 두 끝 줄 모두 처리, 첫 줄이 `🔐 `가 아니거나 끝 줄 안내가 없으면(콘솔 안내 카드 포함) 카드가 아님, 결정 기록 답 `<이름> 승인 결정 기록: 거부`, 이름이 없으면 `Theora` 사례가, `TestHandoverNotice`에 대기열 정지 알림 본문이 `<이름> 대화가 멈췄습니다`인 사례가, `TestTelegramNotices`에 도움말과 주입 표시 글이 표시 이름인 사례가, `TestConsoleChat`(대화 DOM, 설정 이름 입력란 placeholder 포함)·`TestConsoleNavigation`(받은편지함)에 이름이 없을 때 `Theora`, 있을 때 그 이름이 보이고 "비서"가 보이지 않는 사례가 있다. 리뷰 전 필수 검사: `go test ./core/config -run '^TestHarnessConfiguration$' -count=1`, `go test ./core/engine -run '^(TestChatPacket|TestDesignConversation|TestChatCheckpoint|TestAssistantTurn)$' -count=1`, `go test ./cmd/theora -run '^(TestTelegramChat|TestTelegramNotices|TestHandoverNotice|TestConsoleChat|TestConsoleNavigation|TestConsoleScreen)$' -count=1`. 변경 허용 경로: `core/config/assistant.go`, `core/config/contracts_test.go`, `core/engine/designer.go`, `core/engine/assistant.go`, `core/engine/designer_packet.go`, `core/engine/chat_checkpoint.go`, `core/engine/contract_designer_turn_continue_test.go`, `core/engine/contract_assistant_test.go`, `core/engine/contract_chat_packet_test.go`, `core/engine/contract_chat_checkpoint_test.go`, `core/engine/contract_designer_continue_test.go`, `cmd/theora/telegram_assistant.go`, `cmd/theora/telegram_poll.go`, `cmd/theora/telegram_notices.go`, `cmd/theora/console_inbox.go`, `cmd/theora/telegram_assistant_contract_test.go`, `cmd/theora/handover_notice_contract_test.go`, `cmd/theora/telegram_project_contract_test.go`, `cmd/theora/contracts_test.go`, `cmd/theora/console/views.js.d/40-assistant.js`, `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/console.js.d/24-inbox.js`, `cmd/theora/console/console.js.d/64-assistant.js`, `cmd/theora/console_assistant_test.mjs`, `cmd/theora/console_route_inbox_test.mjs`, `cmd/theora/console_rows_test.mjs`, `cmd/theora/console_dom_fixture.mjs`, `core/lang/`, `docs/core/design/11-config.md`, `docs/core/design/12-roles.md`, `docs/core/design/18-console.md`, `docs/core/design/19-notify.md`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`.
