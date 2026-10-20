# 결정 카드 하나로 질문 여럿을 묻고 한 번에 답한다 (choice-multi)

## 0. 결과

사용자 요청(2026-10-20): 설계자가 정할 것이 둘 이상이면 결정 카드를 포기하고 평문으로 늘어놓는다(운영 대화 "컨텍스트 창" 질문: `정할 것 1`·`정할 것 2`를 글로 쓰고 사용자가 `1: A / 2: …`를 손으로 적음). 카드는 한 답변에 하나뿐이고 질문도 하나뿐이기 때문이다. Claude Code `AskUserQuestion`(질문 1~4개)과 Codex `request_user_input`(질문 1~3개)처럼 호출 하나에 질문 여럿을 담고, 화면은 질문 하나씩 보여 주며, 답은 모아서 한 번에 보낸다.

결정(사용자, 2026-10-20):
- 데이터는 카드 하나다. 그 안에 질문이 여럿이다.
- 대기 중에는 질문마다 카드 하나로 보인다. 겹쳐 쌓이고 맨 위 미답 질문만 펼쳐진다.
- 직접 입력은 카드 안 textarea가 아니라 기존 채팅 입력창으로 받는다.
- 모든 질문에 답한 뒤 한 번만 보낸다.
- 답한 뒤에는 카드 하나로 합쳐 `✓ 제목: 답` 줄을 질문 수만큼 남긴다.

결과(착륙 뒤 참이어야 하는 것):
1. 설계자 reply의 `decision`은 `questions` 배열(1~4개)을 가진 객체 하나다. 질문마다 지금의 `title`(1~160자)·`description`(0~400자)·`options`(2~5개, id·label·description)·`recommended`다. 전체 16 KiB 상한, `draft_action`과 동시 금지, reviewer 금지, `accepts_choices` 조건은 그대로다.
2. 답은 출처 턴당 `kind=answer` 턴 하나다. `/design/choice/answer`는 `answers` 배열을 질문 순서대로 받고, 항목은 `{option_id}` 또는 `{text}` 중 하나다. 최상위 `text`·`option_id`는 비어 있어야 한다. 길이가 질문 수와 다르거나, 항목에 둘 다·둘 다 없음·없는 option·공백뿐인 text가 있거나, text 합이 32 KiB를 넘으면 콘솔 서버가 400으로 거부한다(store는 같은 조건을 다시 검사한다). `request_hash`는 지금의 기본 요청 hash(chat·mode·text·model·accepts_choices·첨부)에 source와 answers JSON을 더한 것이다.
3. 답 턴의 글은 질문마다 `<title>: <고른 label 또는 입력 글>`이고 질문 사이를 줄바꿈으로 잇는다. 질문이 하나여도 같다. 머리말·JSON은 없다. 입력 글 안의 줄바꿈은 `\n` 뒤에 공백 두 칸을 붙여 저장한다(이어지는 줄은 들여쓴다). 카드의 title과 option label은 줄바꿈을 가질 수 없고 앞뒤 공백도 가질 수 없다(파서가 거부). 따라서 들여쓰기 없이 줄머리에 오는 `<title>: `만 질문 경계이고, 입력 글이 `B: y` 같은 줄을 품어도 `  B: y`로 저장되어 경계와 섞이지 않는다.
4. 대기 중 카드: 출처 턴 아래 `data-choice="<턴 id>"` 묶음 하나 안에 질문별 카드 `data-question="<i>"`가 세로로 쌓인다. 맨 위 미답 질문만 펼쳐져 선택지 라디오와 `직접 입력` 항목을 보인다. 답한 질문은 `✓ 제목: 답` 한 줄 카드로 접히고 누르면 다시 펼쳐 고칠 수 있다. 아직 차례가 아닌 질문은 제목 한 줄 카드다. 추천 표시·추천 미선택은 지금과 같다. 카드 안에 textarea·보내기 버튼은 없다.
5. 직접 입력: 펼친 질문에서 `직접 입력`을 고르면 채팅 입력창(`#design-text`)이 열리고 초점이 간다. placeholder는 `<title>에 답 입력`, 보내기 버튼(`#design-send`)의 aria-label은 `이 답 적기`다. 버튼 또는 Ctrl+Enter가 입력창 글을 그 질문의 답으로 접고 입력창을 비운다. 공백뿐이면 접지 않는다. 다른 질문이 열려 있거나 `직접 입력`을 고르지 않았으면 입력창은 지금처럼 잠긴다. 첨부·queue/steer·대기 메시지 편집은 카드가 끝날 때까지 잠긴 채다.
6. 전송: 모든 질문이 답을 가지면 입력창 안내가 `모두 답했습니다 · 선택 보내기`가 되고 보내기 버튼의 aria-label이 `선택 보내기`가 된다. 그 버튼이 `/design/choice/answer`를 한 번 보낸다. 미답이 있으면 보낼 수 없다. busy(`답 확인 중…`)·불확실 결과 뒤 같은 요청 재확인·409 수렴·오류 표시는 지금 `answerChoice`와 같다.
7. 사용자가 카드 전에 쓰던 작성값·첨부는 지금처럼 지워지지 않는다. 직접 입력 모드에 들어갈 때 입력창 값을 화면 메모리에 보관하고 입력창을 비우며, 그동안 IndexedDB 작성값 저장(`saveCompose`)·복원(`loadCompose`)은 하지 않는다. 모드를 나갈 때(답 확정, 다른 질문으로 이동, `pending_choice` 소멸, 대화 이동) 보관값을 입력창에 돌려놓는다. 카드 선택 상태는 화면 메모리다. 새로고침하면 처음부터 다시 고른다.
8. 답한 카드: 질문별 카드는 없고 성공 배경 카드 하나에 `✓ <title>: <답>` 줄이 질문 수만큼 있다. 줄 경계는 답 글을 질문 순서대로 들여쓰기 없는 줄머리의 `<title>: `에서 나눈 것이다(결과 3). 입력 글 안의 줄바꿈과 들여쓰기는 그 줄 안에 pre-wrap으로 남는다. 경계를 하나도 못 찾으면(옛 형식 답) 글 전체를 `✓` 한 줄로 보인다. 지금과 같다. 답 턴 말풍선은 같은 글이고 위에 `결정 카드에 답함` 표시가 있다. 답도 없고 대기 중도 아닌 카드는 질문 제목들만 보인다.
9. 리뷰 packet의 `# User messages`와 비서 판단 요청(`designReviewMessage`를 같이 쓴다)은 답 턴 글을 그대로 싣는다. 글에 이미 제목이 있으므로 `질문: <title>` 접두는 지운다. 설계자 packet의 `결정 카드: <json>`과 이어 가기 문맥은 그대로다.
10. 설계자 계약: 정할 것이 여럿이면 한 카드에 질문을 여럿 담고 평문으로 늘어놓지 않는다. 질문은 서로 독립인 것만 담는다.

확인: 계약 테스트(agent·store·engine·console)가 1~4·6·8·9를 고정하고, 착륙 뒤 운영자가 §3대로 실제 대화에서 5~7을 본다.

### 관측 (2026-10-20, main ad27e58d)

- reply 도구의 `decision`은 객체 하나이고 title·options·recommended가 바로 그 안에 있다(`core/agent/designer.go:167-176`). 파서도 객체 하나만 받고 title·label의 줄바꿈을 막지 않는다(`core/agent/design_choice.go:26-60`). 설계자 계약은 카드를 blocking 선택에 쓰라는 규칙·16 KiB·draft_action 동시 금지·권한 제한을 적지만(`roles/designer/tools.md:11`), 정할 것이 여럿일 때의 규칙은 없고 "카드를 쓸 수 없으면 평문으로 물어라"뿐이다(`roles/designer/agent.md:90`).
- 답 수용은 `designInput`(최상위 `text` 포함)에 `source_turn_id`·`option_id`를 더해 받고(`cmd/theora/console_design_choices.go:60-73`), `designChoiceOption`이 저장 카드의 최상위 `options`에서 option을 찾아 400을 낸다(`console_design_choices.go:93-125`). store 오류는 `designWriteError`가 알려진 오류 외에는 500으로 돌린다(`cmd/theora/console_design.go:193-211`). `request_hash`는 기본 요청 hash(chat·mode·text·model·accepts_choices·첨부, `core/store/design_delivery.go:130-145`)에 source와 option을 더한 것이다(`core/store/design_choices.go:50-65`). request-id 재조회 `FindDesignRequest`도 `option string`을 받아 같은 hash를 만들고(`core/store/design_attachments.go:131-138`), 일반 send는 `source 0, option ""`으로 부른다(`cmd/theora/console_design.go:237`, `252`). 답 글은 label 또는 text 그대로다(`design_choices.go:128-149`). 출처 턴당 답 하나는 `design_answer_source` 유일 인덱스가 지킨다(`core/store/design_fields.go:29`).
- 화면 카드는 질문 하나를 그리고 textarea와 `선택 보내기` 버튼을 카드 안에 둔다(`cmd/theora/console/design.js:52-56`). 선택 상태·전송·재확인은 `mountChoice`·`answerChoice`다(`design.js:874-908`). `pending_choice`가 있으면 입력창·첨부·모드·보내기를 잠그고 `결정 카드에 먼저 답하세요 · 작성 중인 메시지와 첨부는 유지됩니다`를 보인다(`design.js:918-933`). `send`는 `pending_choice`면 바로 돌아가고 그 뒤는 queue/edit/retry 경로다(`design.js:950`, `966-985`). 입력창의 모든 input 이벤트가 `saveCompose`로 IndexedDB 작성값을 덮고(`design.js:334`, `135-139`), `loadCompose`는 카드 상태를 보지 않고 복원한다(`design.js:141`). 입력창 요소는 `#design-text`·`#design-send`(aria-label `보내기 (Ctrl+Enter)`)다(`design.js:24-27`).
- `designReviewMessage`는 답 턴 앞에 source 카드의 `title`로 `질문: <title>` 한 줄을 붙이며(`core/engine/design_review.go:185-197`), 리뷰 packet과 비서 판단 요청이 함께 쓴다(`core/engine/assistant.go:129`). 설계자 packet은 질문 턴의 답 뒤에 `결정 카드: <json>`을 붙인다(`core/engine/designer_packet.go:99-101`).
- DESIGN §20.1은 질문 답 hash가 source와 option을 포함한다고 적고(`docs/core/design/20-design-chat.md:25`), §20.5 결정 카드 문단은 카드 안 `직접 입력` 칸·`선택 후 보내기를 눌러주세요`·`선택 보내기` 버튼과 `option_id 또는 text 하나`를 적으며(`20-design-chat.md:101-103`), API 표도 같다(`20-design-chat.md:184`).
- 옛 모양을 고정한 테스트·fixture: `checkDesignChoiceValidation`(`core/agent/contract_designer_reply_test.go:24`), store `choiceCard`(`core/store/design_fixture_test.go:31`)와 `contract_design_decisions_test.go:124-262`, `checkReviewPacket`의 `질문: …` 단언(`core/engine/contract_design_review_test.go:142`), 비서 판단 요청의 `질문: send to Alice?\nyes, send` 단언(`core/engine/contract_assistant_test.go:404`), quota 테스트의 답 글 `chosen answer` 단언(`core/engine/contract_design_quota_test.go:106`), 콘솔 모델 테스트의 최상위 `option_id`와 답 글 `yes` 단언(`cmd/theora/console_design_models_test.go:114-120`), 콘솔 행 테스트의 카드 블록(`cmd/theora/console_rows_test.mjs:285-330`).
- 운영 DB(`.theora/data/core.sqlite3`)에 decision 행 11개, 답 턴 10개(모두 `<title>: ` 접두 없음), 미답 카드 1개(턴 76, 대화 14)가 옛 객체 모양이다.
- Codex `request_user_input`: 질문 1~3개(`Prefer 1 and do not exceed 3`), 서버가 모든 질문에 Other 강제, TUI는 한 질문씩 ←/→로 오가고 마지막 Enter가 전체 제출, 미답 제출은 확인 뒤 허용, 답은 `id → [label, "user_note: …"]`. Claude Code `AskUserQuestion`: 질문 1~4개, 선택지 2~4개, Other는 클라이언트가 추가, 답은 `질문 글 → label` 맵 하나.

## 1. 부족한 것

1. reply schema·파서·`DesignChoice` 타입이 질문 하나만 받는다.
2. 답 수용 API·option 검증·store 글 조립·`request_hash`·request-id 재조회가 option/text 하나만 받는다.
3. 화면 카드가 질문 하나이고 직접 입력·보내기가 카드 안에 있다. 입력창은 카드 중 잠기기만 하고, 작성값 저장·복원이 카드 입력과 구분되지 않는다.
4. `designReviewMessage`가 카드 `title`을 따로 붙인다. 답 글이 제목을 가지면 중복이다.
5. 설계자 계약에 "여럿이면 한 카드에 질문 여럿" 규칙이 없다.
6. DESIGN §20.1·§20.5·API 표가 질문 하나 모양이다. 옛 모양을 고정한 테스트·fixture가 위 관측대로 있다.
7. 운영 DB의 옛 decision 행과 답 글은 코드가 아니라 1회 운영 작업으로 새 모양이 되어야 한다.

## 2. Task

### choice-multi — 결정 카드 하나로 질문 여럿을 묻고 한 번에 답한다

읽을 것: 본 설계 §0~3, DESIGN §20.4(packet)·§20.5(결정 카드)·§20.6(리뷰 packet)·§20.10 API 표(`docs/core/design/20-design-chat.md`), DESIGN §3(§3.5), `docs/core/ui-design-standard.md`(토큰), `docs/core/TESTS.md`의 DesignerReply·DesignDecisions·ConsoleDesign 계약.

agent (`core/agent/design_choice.go`, `core/agent/designer.go`):
- `DesignChoice`는 `Questions []DesignQuestion`(1~4)이 되고, 지금의 title·description·options·recommended는 `DesignQuestion`으로 옮긴다. `ParseDesignChoice`는 질문 수와 질문마다 지금 규칙을 검사하고, title·option label에 줄바꿈이 있거나 앞뒤 공백이 있으면(`strings.TrimSpace`와 다르면) 거부한다. 16 KiB 상한은 전체다.
- `designerChoiceSchema`는 `{questions:[…]}`(minItems 1, maxItems 4)이고 질문 객체는 지금 schema다. reply 설명은 "decision asks one to four blocking questions; put every independent decision in one card"로 바꾼다.

store (`core/store/design_choices.go`, `core/store/design_attachments.go`):
- `DesignAnswer{OptionID, Text}`를 두고, `AnswerDesignChoice`·`designChoiceHash`·`FindDesignRequest`의 `option string`을 `answers []DesignAnswer`로 바꾼다. hash intent는 `["choice", 기본 hash, source, answers]`다. 일반 send 호출부(`cmd/theora/console_design.go:237`, `252`)는 `nil`을 넘긴다.
- `designChoiceText`는 decision의 questions와 answers를 짝지어 `<title>: <label 또는 text>`를 줄바꿈으로 잇는다. text 안의 `\n`은 `\n  `로 바꾼다(결과 3). 길이 불일치·둘 다/둘 다 없음·없는 option·공백뿐인 text·text 합 32 KiB 초과는 지금 오류와 같은 경로로 거부한다(콘솔 서버가 먼저 400을 내므로 보통 닿지 않는다).

console 서버 (`cmd/theora/console_design_choices.go`):
- 입력은 `chat, source_turn_id, request_id, answers[], model?, accepts_choices?`다. 최상위 `text`·`option_id`는 비어 있어야 한다. `designChoiceOption`을 `designChoiceAnswers`로 바꿔 저장 카드의 `questions[i].options`에 대해 길이·항목·option·공백 text·text 합을 검사하고 400 `질문 답은 chat, source_turn_id와 질문 수만큼의 answers(option_id 또는 text 하나, text 합 32 KiB 이하)가 필요합니다`를 낸다. request-id 재조회는 지금처럼 이 검증보다 먼저다.

engine (`core/engine/design_review.go`):
- `designReviewMessage`에서 답 턴 앞의 `질문: <title>` 접두를 지우고 글만 돌려준다. 비서 판단 요청도 같은 함수를 쓰므로 같이 바뀐다.

화면 (`cmd/theora/console/design.js`, `cmd/theora/console/console.css`):
- `decisionCard`: 답 턴이 있으면 카드 하나에 답 글을 결과 8의 규칙으로 나눠 `✓ 줄`로 그린다(text, `data-user`, pre-wrap). 대기 중이면 묶음 안에 질문별 카드를 그린다. 펼친 질문은 라디오 목록(`data-choice-option`, 질문 index 포함)과 `직접 입력` 항목, 접힌 답은 `✓ title: 답` 버튼, 차례 전 질문은 제목만. 대기 중도 아니고 답도 없으면 제목들만.
- `choiceState`는 `{chat, source, answers:[null|{option_id}|{text}], open, typing, stash, retry, busy, error}`다. 라디오 선택 → 그 질문 답 확정·다음 미답으로 `open` 이동. `직접 입력` 선택 → `typing=true`, `stash=입력창 값`, 입력창 비움·활성·초점(결과 5). 답 확정·질문 이동·`pending_choice` 소멸·대화 이동 → `typing=false`, 입력창에 `stash` 복원. 접힌 답 클릭 → 그 질문을 `open`으로. 전송·재확인·409 수렴은 기존 `answerChoice`를 answers 배열로 바꿔 쓴다.
- `saveCompose`·`loadCompose`: `choiceState.typing`이면 바로 돌아간다(IndexedDB 작성값을 읽지도 쓰지도 않는다).
- `send`: 맨 앞에서 `pending_choice`면 카드 분기로 가고 queue/edit/retry 경로에는 가지 않는다. `typing`이면 입력창 글을 열린 질문의 답으로 확정하고 보관값을 복원한 뒤 돌아간다(전송하지 않는다). `typing`이 아니고 모두 답했으면 `answerChoice`를 불러 전송한다. 그 외에는 아무것도 하지 않는다. 즉 마지막 질문을 직접 입력으로 답해도 `이 답 적기`와 `선택 보내기`는 따로 두 번 누른다. Ctrl+Enter도 같은 `send`다.
- `paintSend`: `pending_choice`일 때 입력창은 `typing`이면 활성(placeholder `<title>에 답 입력`), 아니면 잠김. 보내기 버튼은 `typing`이면 보이고 aria-label `이 답 적기`, 모두 답했으면 보이고 aria-label `선택 보내기`(busy면 `답 확인 중…`, 재확인이면 `같은 답 재확인`), 그 외에는 지금처럼 숨긴다. 안내는 `typing`이면 비우고, 모두 답했으면 `모두 답했습니다 · 선택 보내기`, 그 외에는 기존 `결정 카드에 먼저 답하세요 · 작성 중인 메시지와 첨부는 유지됩니다`. 첨부·파일 제거·모드 버튼·대기 편집은 지금처럼 잠근다.
- CSS: 질문별 카드는 기존 `.design-choice` 토큰·둥글기·간격을 쓰고, 접힌 카드는 `padding`만 줄인다. 새 색 값을 만들지 않는다.

계약·문서:
- `roles/designer/tools.md`의 decision 문단: "정할 것이 여럿이면 한 카드의 questions에 모두 담고 평문으로 늘어놓지 않는다. 서로 독립인 질문만 담는다." `roles/designer/agent.md:90`도 같은 뜻으로 한 문장 고친다.
- DESIGN §20.1: 질문 답 hash는 source와 answers를 포함한다. §20.5: 카드는 질문 1~4개, 대기 중 화면은 질문별 카드·맨 위 미답만 펼침·직접 입력은 채팅 입력창·모두 답한 뒤 `선택 보내기` 한 번, 답은 `answers[]`, 답 글은 `<title>: <답>` 줄, 답한 카드는 카드 하나로 접힘. §20.6: 답 턴은 글 그대로. §20.10 API 표의 `/design/choice/answer` 행을 `answers[]`로.
- `docs/core/TESTS.md`의 DesignerReply·DesignDecisions·ConsoleDesign 문구는 바꿀 필요가 없으면 그대로 둔다.

생산 변경 예상: Go 약 90줄(agent +20, store +30, console 서버 +25, engine −8), JS 약 110줄, CSS 약 10줄, 계약·DESIGN 약 25줄.

하지 않는 것:
- 질문마다 따로 보내기, Codex의 선택 뒤 메모(`user_note`), 미답인 채 제출 확인, 질문 간 의존, 선택 상태 저장, Telegram 카드.
- 저장된 옛 decision 행을 코드로 읽어 주지 않는다(§3의 운영자 1회 작업).
- 잠금·등록/삭제 권한·모델 snapshot·request-id 재조회 순서는 바꾸지 않는다.

테스트 (기존 계약 테스트 안에서 고친다. 새 테스트 파일을 만들지 않는다):
- `checkDesignChoiceValidation`(`core/agent/contract_designer_reply_test.go`): `validChoice`를 questions 모양으로 바꾸고, 질문 0개·5개 거부, title·label의 줄바꿈·앞뒤 공백 거부, 질문 하나 안의 지금 변형 거부를 단언한다.
- store `choiceCard` fixture(`core/store/design_fixture_test.go`)를 questions 둘 모양으로 바꾼다. `checkDesignChoiceAnswerOnce`·`checkDesignChoiceInvalidAnswer`·`checkDesignChoiceAtomic`(`core/store/contract_design_decisions_test.go`): `[{option_id:"a"},{text:"직접\n<title1>: 가짜"}]`로 답하면 글이 `<title1>: 첫째\n<title2>: 직접\n  <title1>: 가짜`이고, 길이 불일치·둘 다·없는 option·공백 text가 거부되며, 같은 answers의 request-id 재전송은 같은 행을 돌려준다.
- `checkReviewPacket`(`core/engine/contract_design_review_test.go`): 답 턴 글이 그대로 실리고 `질문:` 접두가 없다. 비서 판단 요청 단언(`core/engine/contract_assistant_test.go:404`)과 quota 테스트의 답 글 단언(`core/engine/contract_design_quota_test.go:106`)을 새 글 모양으로 바꾼다.
- `cmd/theora/console_design_models_test.go`의 card answer 사례를 questions 카드와 `answers:[{option_id:"a"}]`로 바꾸고 답 글이 `choose: yes`임을 단언한다.
- `cmd/theora/console_rows_test.mjs`의 결정 카드 블록: 질문 둘인 대기 카드에서 첫 질문만 라디오가 있고 둘째는 제목만이다. 첫 라디오 선택 → 첫 카드가 `✓`로 접히고 둘째가 펼쳐진다. 둘째에서 `직접 입력` → `#design-text`가 활성이고 값이 비며(카드 전 작성값은 보관) placeholder가 `<title2>에 답 입력`, `#design-send` aria-label이 `이 답 적기`. 글을 넣고 버튼 → 둘째가 접히고 입력창에 보관값이 돌아오며 aria-label이 `선택 보내기`. 버튼 → `/design/choice/answer` body의 `answers`가 `[{option_id:'a'},{text:'…'}]`이고 최상위 `option_id`·`text`가 없다. 503 뒤 `같은 답 재확인`, 409 뒤 다른 곳의 답으로 수렴. 답한 카드는 input·button이 없고 `✓` 줄이 정확히 둘이며(둘째 답 안의 `\n  <title1>: 가짜`는 둘째 줄에 남는다), 옛 형식 답(`# Choice answer` 머리)의 카드는 `✓` 한 줄이다. 마지막 질문을 직접 입력으로 답할 때 `이 답 적기` 클릭은 POST를 내지 않고 다음 `선택 보내기` 클릭이 POST를 낸다. 직접 입력 중 input 이벤트가 IndexedDB 작성값을 바꾸지 않는다.
- 전체 검사는 gate가 한다. 리뷰 전 필수 검사는 `go test ./core/agent -run TestDesignerReply -count=1`, `go test ./core/store -run TestDesignDecisions -count=1`, `go test ./core/engine -run 'TestDesignRegistration|TestAssistantTurn|TestDesignQuota' -count=1`, `go test ./cmd/theora -run Console -count=1`이다.

변경 허용 경로:
- `core/agent/design_choice.go`, `core/agent/designer.go`, `core/agent/contract_designer_reply_test.go`
- `core/store/design_choices.go`, `core/store/design_attachments.go`, `core/store/design_fixture_test.go`, `core/store/contract_design_decisions_test.go`
- `core/engine/design_review.go`, `core/engine/contract_design_review_test.go`, `core/engine/contract_assistant_test.go`, `core/engine/contract_design_quota_test.go`
- `cmd/theora/console_design_choices.go`, `cmd/theora/console_design.go`, `cmd/theora/console_design_models_test.go`
- `cmd/theora/console/design.js`, `cmd/theora/console/console.css`
- `cmd/theora/console_rows_test.mjs`, `cmd/theora/rows_dom.mjs`
- `roles/designer/tools.md`, `roles/designer/agent.md`
- `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`

touches: `core/agent/design_choice.go`, `core/agent/designer.go`, `core/agent/contract_designer_reply_test.go`, `core/store/design_choices.go`, `core/store/design_attachments.go`, `core/store/design_fixture_test.go`, `core/store/contract_design_decisions_test.go`, `core/engine/design_review.go`, `core/engine/contract_design_review_test.go`, `core/engine/contract_assistant_test.go`, `core/engine/contract_design_quota_test.go`, `cmd/theora/console_design_choices.go`, `cmd/theora/console_design.go`, `cmd/theora/console_design_models_test.go`, `cmd/theora/console/design.js`, `cmd/theora/console/console.css`, `cmd/theora/console_rows_test.mjs`, `roles/designer/tools.md`, `roles/designer/agent.md`, `docs/core/design/20-design-chat.md`. deps: 없음.

완료 조건: 결과 1~4·6·8·9가 코드·계약·문서에 있고 위 테스트가 통과한다.

brief — 왜: 정할 것이 둘 이상이면 설계자가 카드를 못 내고 평문으로 늘어놓아 사용자가 답을 손으로 적는다. 무엇을: `decision`을 질문 1~4개 배열로, 답을 `answers[]` 한 번 전송으로, 화면을 질문별 카드(맨 위만 펼침)와 채팅 입력창 직접 입력으로 바꾸고 답한 뒤 카드 하나로 접는다. 어떻게: `DesignChoice.Questions`·`ParseDesignChoice`·schema, `AnswerDesignChoice(answers)`·`<title>: <답>` 줄, `decisionCard`/`choiceState`/`paintSend` 연동, 리뷰 packet 접두 제거, 설계자 계약 한 줄.

## 3. 착륙 뒤 운영자 확인

- 새 바이너리로 바꾸기 전에 운영 DB를 한 번 새 모양으로 만든다(엔진·UI 정지 상태에서, 아래 순서대로):
  1. 옛 답 글에 질문 제목을 붙인다. 질문 JSON을 이미 품은 `# Choice answer` 형식 답(턴 45·47·53·58·68)은 choice-answer Goal의 결정대로 원문 유지이며, 결과 8의 규칙으로 `✓` 한 줄로 보인다. `UPDATE design_turns SET text=(SELECT json_extract(q.decision,'$.title')||': ' FROM design_turns q WHERE q.id=design_turns.source_turn_id)||text WHERE kind='answer' AND text NOT LIKE '# Choice answer%' AND EXISTS(SELECT 1 FROM design_turns q WHERE q.id=design_turns.source_turn_id AND json_type(q.decision,'$.title') IS NOT NULL);`
  2. 옛 decision 객체를 감싼다. `UPDATE design_turns SET decision=json_object('questions', json_array(json(decision))) WHERE decision IS NOT NULL AND decision<>'' AND json_type(decision,'$.questions') IS NULL;`
  (2026-10-20 기준 DB 사본에서 확인: 1이 5행, 2가 11행(미답 카드 턴 76 포함). 2가 끝나면 `$.title`이 없어 1은 더 바꾸지 않으므로, 둘을 이 순서로 다시 실행해도 0행이다. 1만 따로 반복하면 접두가 겹치니 반드시 쌍으로 실행한다.)
- 설계 대화에서 정할 것이 둘인 요청을 던져 설계자가 질문 둘짜리 카드 하나를 내는지, 첫 질문을 선택지로·둘째를 직접 입력(채팅 입력창)으로 답한 뒤 `선택 보내기` 한 번에 답 턴이 `<title1>: …\n<title2>: …`로 생기고 카드가 하나로 접히는지, 카드 전에 쓰던 작성값이 돌아오는지 본다.
