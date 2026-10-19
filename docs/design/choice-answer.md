# 결정 카드 답을 보통 대화처럼 저장하고 답한 카드를 접는다 (choice-answer)

## 0. 결과

사용자 요청(2026-10-20): 결정 카드에 답하면 대화 말풍선에 `# Choice answer · source 67 / option: contract / # Question {json}` 원문이 그대로 보인다. 카드 제목이 곧 질문이므로 질문은 이미 대화에 있고, 답은 사용자가 직접 쓴 말처럼 들어가면 보통 대화로 이어진다. 답한 카드는 시안(`.theora/drafts/chat-experience-research/2026-10-15-chat-prototype`)처럼 제목·설명과 고른 답 한 줄로 접는다.

- 결정 카드에 답하면 답 턴의 글은 고른 선택지의 label이거나 직접 입력한 글 그대로다. `# Choice answer`·`source N`·`option: <id>`·질문 JSON이 없다.
- 대화에서 그 답 턴은 보통 사용자 말풍선이고, 위에 작은 `결정 카드에 답함` 표시가 붙는다.
- 답한 카드는 제목·설명과 `✓ <답 글>` 한 줄만 보인다. 선택지·직접 입력칸·보내기 버튼은 없다. 답 글은 그 카드를 `source_turn_id`로 가리키는 답 턴의 글이다.
- 대기 중 카드는 선택지를 고르는 목록과 `직접 입력` 항목을 가진다. 직접 입력칸은 `직접 입력`을 골랐을 때만 보인다. 아래 줄에 `선택 후 보내기를 눌러주세요` 안내와 `선택 보내기` 버튼이 있다. 추천 표시·추천 미선택·잠금·재시도 동작은 지금과 같다.
- 설계자는 다음 턴에서 자기 질문(이미 문맥에 있음)과 사용자 답을 보통 대화로 읽는다.
- 등록 리뷰어 packet의 `# User messages`에서 답 턴은 `질문: <카드 제목>` 한 줄 뒤에 답 글이 온다. 리뷰어는 설계자 답을 보지 않기 때문이다.
- 카드 답으로 등록·삭제를 승인하지 않는 규칙, 단일 답 수용, request id 재전송, 모델 snapshot은 그대로다.
- 확인: store 테스트에서 option 답의 글이 label이고 자유 답의 글이 입력 그대로다. engine 테스트에서 리뷰 packet의 답 턴 앞에 질문 제목이 붙는다. 실제 `design.js`를 실행하는 콘솔 테스트에서 답한 카드에 선택지가 없고 `✓ <답>`이 보이며, 대기 중 카드의 직접 입력칸이 `직접 입력` 선택 때만 보인다.

### 관측 (2026-10-20, main 79fe8f10 코드와 운영 화면)

- 답 글은 `designChoiceText`가 `# Choice answer · source %d\n<option: id 또는 자유 글>\n\n# Question\n<질문 JSON>`으로 만든다(`core/store/design_choices.go:128-150`). 선택지는 id만 저장되므로 뜻을 알려면 질문 JSON이 필요했다.
- 설계자는 질문을 이미 본다. 새 packet은 질문을 낸 턴의 답 뒤에 `결정 카드: <json>`을 붙이고(`core/engine/designer_packet.go:99-101`), 이어 가기 대화에는 설계자가 낸 reply 도구 호출이 남아 있다. 답 턴은 `# Message`/`## Message`로 들어간다(`designer_packet.go:51`, `designer_continue.go:198`). 답 턴의 질문 JSON은 중복이다.
- 어느 카드의 답인지는 `design_turns.source_turn_id`가 가진다(`core/store/design_delivery.go:70`).
- 리뷰 packet의 `# User messages`는 사용자 턴과 답 턴의 글만 싣고 설계자 답은 싣지 않는다(`core/engine/design_review.go:152-168`).
- 카드 답의 등록·삭제 승인 거부는 `kind=answer`로 판정한다(`core/engine/designer.go:383`, `docs/design/chat-experience.md:72`).
- 답한 카드는 모든 선택지와 빈 직접 입력칸을 disabled로 남기고 `답변 수용됨`만 보인다. 무엇을 골랐는지 없다(`cmd/theora/console/design.js` `decisionCard`). 직접 입력 textarea는 대기 중에도 항상 보인다.
- 운영 대화 8·12에 옛 형식 답 턴이 있다(턴 45·47·53·58·68).

## 1. 부족한 것

1. 답 글에 모델용 머리말과 질문 JSON이 들어가 화면과 문맥에 원문이 보인다.
2. 리뷰 packet은 답 턴의 질문을 답 글 안의 JSON에 기대고 있다.
3. 답한 카드가 접히지 않고 고른 답을 보이지 않는다. 대기 중 카드의 직접 입력칸이 늘 보인다.

## 2. Task

### choice-answer — 결정 카드 답을 보통 글로 저장하고 답한 카드를 접는다

읽을 것: 본 설계 §0~2, DESIGN §20.5의 결정 카드 문단과 §20.6의 리뷰 packet 문단(`docs/core/design/20-design-chat.md`), DESIGN §20.4(packet과 이어 가기), `docs/core/ui-design-standard.md`(색·글꼴 토큰).

store (`core/store/design_choices.go`):
- `designChoiceText`는 option 답이면 질문 JSON에서 그 option의 `label`을, 자유 답이면 입력 글을 그대로 돌려준다. 머리말·source·질문 JSON을 붙이지 않는다. 없는 option·빈 답·둘 다 있는 입력·32 KiB 초과 거부는 그대로다. `source` 인자가 필요 없어지면 지운다.

engine (`core/engine/design_review.go`):
- `designReviewPacket`의 `# User messages`에서 `kind=answer` 턴은 `source_turn_id`가 가리키는 턴의 decision `title`로 `질문: <title>` 한 줄을 답 글 앞에 붙인다. 그 턴이 목록에 없거나 decision을 읽지 못하면 붙이지 않고 답 글만 싣는다.
- 설계자 packet·이어 가기 문맥은 바꾸지 않는다(질문은 이미 있다).

화면 (`cmd/theora/console/design.js`, `cmd/theora/console/console.css`):
- `decisionCard`: 그 카드를 `source_turn_id`로 가리키는 답 턴이 있으면 제목·설명과 `✓ <답 글>`(text로, `data-user`)만 그린다. 답 턴이 없고 대기 중도 아니면 제목·설명만 그린다. 대기 중이면 선택지 목록·`직접 입력` 항목·`선택 보내기`를 그리고, 직접 입력 textarea는 `직접 입력`을 골랐을 때만 보인다. 아래 줄에 `선택 후 보내기를 눌러주세요`를 둔다. 기존 `mountChoice`의 선택·작성값·busy·retry·오류·409 수렴은 유지한다.
- `turnRequest`: `kind=answer` 턴의 말풍선 위에 작은 `결정 카드에 답함`을 단다.
- 답한 카드의 배경은 기존 성공 계열 토큰(`--done-bg` 등)을 쓴다. 새 색 값을 만들지 않는다.

하지 않는 것:
- 이미 저장된 옛 형식 답 턴을 바꾸는 코드·DB 변경은 하지 않는다. 옛 턴은 원문 그대로 보인다.
- 결정 카드 schema·추천·잠금·등록/삭제 규칙·모델 snapshot을 바꾸지 않는다.

생산 변경 예상: Go 약 20줄(store 약 −5, engine 약 +15), JS 약 30줄, CSS 약 8줄.

테스트 (기존 계약 테스트 안에서 고친다):
- `checkDesignChoiceInvalidAnswer`·`checkDesignChoiceAnswerOnce`(`core/store/contract_design_decisions_test.go`): option `a` 답의 글이 정확히 그 option label(`첫째`)이고 `option:`·`# Question`이 없다. 자유 답의 글은 입력 그대로다.
- `checkReviewPacket`(`core/engine/contract_design_review_test.go`): fixture에 결정 카드 턴과 그 답 턴을 더하고 `# User messages`에 `질문: <title>` 다음 줄에 답 글이 있음을 단언한다.
- `cmd/theora/console_rows_test.mjs`의 설계 화면 검사: 답 턴이 있는 카드는 radio·textarea·보내기 버튼이 없고 `✓ <답>`을 보인다. 대기 중 카드는 `직접 입력`을 고르기 전 textarea가 숨겨지고 고른 뒤 보인다. 답 턴 말풍선 위에 `결정 카드에 답함`이 있다.
- 전체 검사는 gate가 한다.

DESIGN:
- §20.5: 카드 답은 고른 label 또는 자유 글 그대로 `kind=answer` 턴의 글이 된다. 답한 카드는 제목·설명·`✓ 답`으로 접힌다.
- §20.6: 리뷰 packet의 답 턴은 `질문: <title>` 한 줄 뒤에 답 글을 싣는다.

변경 허용 경로:
- `core/store/design_choices.go`
- `core/store/contract_design_decisions_test.go`
- `core/engine/design_review.go`
- `core/engine/contract_design_review_test.go`
- `cmd/theora/console/design.js`
- `cmd/theora/console/console.css`
- `cmd/theora/console_rows_test.mjs`
- `cmd/theora/rows_dom.mjs`
- `docs/core/design/20-design-chat.md`

touches: `core/store/design_choices.go`, `core/engine/design_review.go`, `cmd/theora/console/design.js`, `cmd/theora/console/console.css`, `docs/core/design/20-design-chat.md`. deps: 없음.

완료 조건:
- option 답의 글이 label이고 자유 답은 입력 그대로이며 머리말·질문 JSON이 없다.
- 리뷰 packet의 답 턴 앞에 질문 제목이 있다.
- 실제 `design.js` 실행 테스트에서 답한 카드가 `✓ 답`으로 접히고 대기 중 카드의 직접 입력칸이 선택 때만 보인다.

brief — 왜: 결정 카드 답이 모델용 원문(`# Choice answer`·질문 JSON)으로 저장되어 화면에 그대로 보이고, 답한 카드는 고른 답 없이 펼쳐진 채 남는다. 무엇을: 답을 사용자가 쓴 말처럼 label·자유 글로 저장하고, 답한 카드를 제목과 `✓ 답`으로 접는다. 어떻게: `designChoiceText`가 label을 돌려주고, 리뷰 packet이 source 질문 제목을 한 줄 붙이며, `decisionCard`가 source 답 턴으로 접힌 카드를 그린다.

## 3. 착륙 뒤 운영자 확인

- 설계 대화에서 결정 카드에 선택지로 한 번, 직접 입력으로 한 번 답해 말풍선이 그 글만 보이고, 카드가 `✓ 답`으로 접히며, 설계자가 질문을 다시 묻지 않고 이어 가는지 본다.
