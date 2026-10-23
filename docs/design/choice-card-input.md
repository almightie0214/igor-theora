# 결정 카드를 추천 먼저·선택 아래 입력으로 한다 (choice-card-input)

결정 카드는 추천 선택지를 항상 맨 위에 보이고, 고른 선택지 바로 아래에 1~3줄짜리 `[+][글][보내기]` 입력 상자를 열며, 카드 어디서든 Ctrl+Enter나 상자 안 버튼 하나로 다음 미답 질문을 열거나 답을 보낸다.

## 0. 결과

**처음 요청**: "카드 규칙 1. 항상 추천 항목이 1번으로. 2. 입력창은 고정위치가 아니라 선택 항목 아래에, 초기치 1줄 최대 3줄. 컨트롤 엔터로 보내기 가능하게." 이어서 "첨부파일과 보내기 버튼은 입력창 안쪽으로. 채팅 입력란과 같이."

**사람이 정한 것**
- 추천을 1번에 두는 일은 화면이 맡는다. designer 규칙·서버는 바꾸지 않는다.
- 3줄을 넘으면 3줄에서 멈추고 상자 안에서 스크롤한다. 손으로 늘리는 손잡이는 없앤다.
- 첨부(+)와 보내기 버튼은 채팅 입력란처럼 입력 상자 안에 둔다.
- 미답 질문이 남았을 때 Ctrl+Enter와 상자 안 버튼은 똑같이 다음 미답 질문을 연다. 모두 답했으면 둘 다 보낸다.
- 카드 아래 `선택 보내기`와 입력창 밑 `다음 질문` 버튼은 없애고 상자 안 버튼 하나만 둔다. 오류 줄은 카드 아래에 남긴다.

**결과(관찰 가능한 상태)**
1. 미답 결정 카드의 각 질문에서 추천 선택지가 첫 자리에 있다. 나머지 선택지는 모델이 보낸 순서를 지키고 `직접 입력`은 마지막이다. 이미 저장된 카드에도 같다.
2. 선택지나 `직접 입력`을 고르면 그 항목 바로 아래에 입력 상자가 열린다. 다른 항목으로 바꾸면 상자가 그 항목 아래로 옮겨 가고 쓰던 글·첨부는 그대로다.
3. 입력 상자는 한 줄(28px)에서 시작해 글에 따라 3줄(68px)까지 늘고, 그 뒤에는 상자 안에서 스크롤한다. 크기 조절 손잡이는 없다.
4. 입력 상자는 채팅 입력란과 같은 테두리 상자 하나에 `+` 첨부 버튼·글 칸·보내기 버튼이 이 순서로 들어 있다. 카드 안 다른 보내기·다음 질문 버튼은 없다.
5. 카드 안 어디에 포커스가 있든(선택지·질문 제목·글 칸·첨부 버튼) Ctrl+Enter를 누르면, 미답 질문이 남았을 때 다음 미답 질문을 열고, 모두 답했으면 답을 보낸다. 상자 안 버튼도 똑같이 동작한다. 한글 조합 중에는 아무것도 하지 않는다. 질문을 모두 접은 채 보내다 실패해도 같은 답을 다시 확인할 버튼이 보인다.

**확인 방법**
- 리뷰 전 필수(동작) — 구현자, Task worktree, `go test ./cmd/theora -run TestConsoleScreen/rowsBrowser -count=1`(현재 main에서 exit 0 확인). `cmd/theora/console_rows_test.mjs`에 §7의 동작 단언(추천 선택의 option_id, 작성값 유지, 다음 미답 질문 열기, IME 무동작, 보내기·잠금·같은 요청 재확인, 접힌 카드 재확인)이 추가되어 통과하고, 엔진의 candidate gate 기록이 증거로 남는다.
- 리뷰 전 필수(diff 리뷰) — 리뷰어, 후보 diff. 입력 영역이 고른 label 바로 뒤에 놓이는지, 상자 안 `+`·글 칸·버튼 순서, 28px 시작·68px 상한·`resize:none`, 카드 아래 버튼과 `다음 질문` 버튼 제거를 코드로 확인한다. DESIGN §3.3에 따라 이 모양·배치·px는 자동 단언하지 않는다.
- 착륙 뒤 운영 관찰 — 운영자, 실제 콘솔(데스크톱·좁은 화면), REVIEW-PROTOCOL §8 화면 검수. 추천이 첫 자리, 고른 항목 아래 상자, 1줄 시작·3줄 뒤 스크롤, 상자 안 `+`·보내기 정렬, 선택지에 포커스가 있을 때 Ctrl+Enter로 다음 질문·보내기, 실제 한글 IME 조합 중 Ctrl+Enter 무동작을 보고 검수 결과에 화면 캡처를 남긴다.

## 1. 부족한 것

1-1. 선택지는 모델이 보낸 순서대로 그려지고 추천은 `추천` 표시만 붙는다 — `cmd/theora/console/design.js.d/00-templates.js:91`. 추천 id는 항상 선택지 중 하나로 검증된다 — `core/agent/design_choice.go:65`(재사용할 전제).
1-2. 입력 영역(`data-choice-entry`)은 모든 선택지와 `직접 입력` 뒤 고정 자리에 있다 — `cmd/theora/console/design.js.d/28-choice.js:20`.
1-3. 글 칸은 `rows="3"`이고(`28-choice.js:20`) CSS가 최소 72px·`resize:vertical`·최대 `40cqh`다 — `cmd/theora/console/console.css.d/38-design.css:88`. 내용에 맞춰 높이를 바꾸는 코드가 없다.
1-4. 첨부 버튼은 글 칸 아래 별도 줄(`design-choice-tools`)에 있고(`28-choice.js:20`, `38-design.css:89`), `다음 질문`은 입력 영역 맨 아래(`28-choice.js:20`, `28-choice.js:85-87`), `선택 보내기`는 카드 아래 `design-choice-foot`에 있다 — `00-templates.js:104`, `28-choice.js:45-47`, `38-design.css:93-96`.
1-5. Ctrl+Enter는 글 칸의 keydown에만 걸려 있어 선택지·제목에 포커스가 있으면 동작하지 않는다 — `28-choice.js:60`. 또 보내기만 시도하므로 미답 질문이 남으면 `answerChoice`가 그냥 돌아간다 — `28-choice.js:90`.
1-6. 보내는 중·재확인 대기에는 모든 질문 머리가 잠기고 열기 핸들러도 돌아간다 — `28-choice.js:23`, `28-choice.js:30-31`. 보내기 버튼을 열린 질문의 상자 안에만 두면, 모두 접은 채 보낸 뒤 실패했을 때 재확인 버튼을 열 길이 없다. 하단 입력부는 결정 카드 중 전송을 막는다 — `cmd/theora/console/design.js.d/30-send.js:18-20`, `30-send.js:43`.
1-7. DESIGN §20.5가 현재의 `다음 질문`·`design-choice-foot`의 `선택 보내기`·글 칸 Ctrl+Enter를 정본으로 적고 있다 — `docs/core/design/20-design-chat.md:103`, `docs/core/design/20-design-chat.md:105`. UI/UX 원칙은 Ctrl+Enter를 보내기로만 적고(`docs/core/uiux-principles.md:217`), UI 디자인 기준에는 채팅 작성창 규격만 있고 결정 카드 입력 상자 규격이 없다 — `docs/core/ui-design-standard.md:280`.
1-8. 기존 화면 테스트가 바뀌는 구조에 묶여 있다: `[data-choice-send]`와 foot 위치(`cmd/theora/console_rows_test.mjs:397`, `console_rows_test.mjs:400`, `console_rows_test.mjs:429`, `console_rows_test.mjs:437`, `console_rows_test.mjs:500`, `console_rows_test.mjs:512-516`), `data-choice-next` 클릭(`console_rows_test.mjs:418`, `console_rows_test.mjs:509`), 보내기 버튼 글자(`console_rows_test.mjs:485`, `console_rows_test.mjs:490`), 글 칸 keydown(`console_rows_test.mjs:481-484`), 선택지 위치 색인과 기대 답(`console_rows_test.mjs:508`, `console_rows_test.mjs:510`, `console_rows_test.mjs:517`). 테스트 카드는 질문 1 추천 `a`, 질문 2 추천 `b`다 — `console_rows_test.mjs:336-337`.

재사용할 기존 동작(관찰):
- 채팅 입력 상자 `.design-compose`(1px `--line-strong` 테두리, `--r-md`, 여백·틈 4, 버튼 아래 정렬) — `38-design.css:113`, 규격 `ui-design-standard.md:280`. 한 줄 높이 28px = 줄 높이 20px + 위아래 여백 4px — `38-design.css:121`.
- 높이 맞춤 방식(`height=auto` 뒤 `scrollHeight`) — `cmd/theora/console/design.js.d/24-models.js:3`.
- 다음 미답 질문 찾기 `nextOpen`·답 성립 `validChoiceAnswer`·완료 `choiceDone` — `28-choice.js:11-12`, `28-choice.js:115`.
- 보내기·재확인·409 수렴 `answerChoice` — `28-choice.js:89-106`.
- 채팅 작성창의 `plus`·`send` 아이콘 버튼 — `00-templates.js:36`. 아래 화살표 `V.icons.down` — `00-templates.js:138`.
- 테스트 경로: `TestConsoleScreen/rowsBrowser`가 `console_rows_test.mjs`를 `rows_dom.mjs`와 함께 실행한다 — `cmd/theora/contracts_test.go:422`, `cmd/theora/browser_contract_test.go:60-61`. `rows_dom.mjs`는 `insertBefore`·`closest`를 제공한다 — `cmd/theora/rows_dom.mjs:10`, `rows_dom.mjs:45`.
- 테스트 규칙: UI 모양(px·배치)·소스 글자·지워진 기능의 부재는 단언하지 않는다 — `docs/core/design/03-budgets.md:62`.

## 2. 선택지 순서

`choiceRadios`(00-templates.js)가 선택지를 그리기 전에 순서를 정한다: `question.recommended`와 id가 같은 선택지를 맨 앞에, 나머지는 받은 순서대로, 마지막에 `직접 입력`. 추천 id가 선택지에 없으면(서버 검증상 없는 경우) 받은 순서를 그대로 쓴다. 순서는 화면 표시에만 쓰며 답은 지금처럼 `option_id`로 보내므로 서버·저장 형식·답 턴 글은 바뀌지 않는다. `추천` 표시는 그대로 첫 선택지에 붙는다. 답한 카드(`✓` 줄)는 답 글을 그대로 보이므로 영향이 없다.

## 3. 선택 아래 입력 상자

**구조.** 입력 영역 `data-choice-entry`는 이름표(`덧붙이기 (선택)`/`직접 입력`), 입력 상자, 첨부 칩 순서다. 입력 상자는 채팅과 같은 `.design-compose` 상자 하나에 `[data-choice-attach]`(plus 아이콘 28px)·`[data-choice-note]`(textarea, `rows="1"`)·`[data-choice-advance]`(아이콘 28px)를 이 순서로 담는다. `design-choice-tools` 줄과 `data-choice-next` 버튼은 없앤다. 파일 input은 상자 안에 hidden으로 둔다.

**위치.** `paintChoiceEntry`는 답이 있으면 선택된 라디오의 `label` 바로 다음 형제로 입력 영역을 놓는다(`직접 입력`이면 마지막 label 다음). 이미 그 자리면 옮기지 않아, 화면 갱신 때 글 칸 노드·포커스·선택 범위가 그대로다(`console_rows_test.mjs:446-447`의 기존 단언 유지). 선택을 바꿀 때만 같은 노드를 옮기므로 글·첨부 칩이 유지된다. 답이 없으면 지금처럼 숨긴다.

**높이.** 글 칸은 입력·그리기마다 `style.height='auto'` 뒤 `Math.min(Math.max(scrollHeight,28),68)+'px'`로 정한다. 28px는 채팅 작성창 한 줄(줄 높이 20 + 여백 4×2, `38-design.css:121`)이고 68px는 같은 기준의 3줄(20×3+8)이다. CSS는 `[data-choice-note]`에 `min-height:28px; max-height:68px; line-height:20px; padding:4px; resize:none; overflow-y:auto; border:0`을 두어 3줄 뒤에는 상자 안에서 스크롤한다. 터치 기기의 16px 글자 규칙(`38-design.css:97`)은 유지하되 높이 상한은 같은 68px다.

구조·위치·높이는 모양이므로 diff 리뷰와 착륙 뒤 §8 화면 검수로 확인하고 자동 단언하지 않는다(§0, `03-budgets.md:62`).

## 4. 다음 질문·보내기 한 동작

**한 함수.** `advanceChoice(state,node,from)` 하나가 키와 버튼의 동작을 맡는다. `from`은 동작을 받은 요소가 속한 질문 번호(`closest('[data-choice-question]')`)이고, 질문 밖이면 -1이다.
- `choiceDone(state)`이면 `answerChoice(state,from)`을 부른다(보내는 중·첨부 읽는 중 차단과 재확인은 기존 그대로).
- 아니면 잠금(`busy`·`retry`) 중이 아닐 때 `nextOpen(state,state.open+1)`, 없으면 `nextOpen(state,0)`을 열고 그 질문 제목에 포커스를 둔다. 미답 질문이 지금 열린 질문 하나뿐이면 그 질문을 그대로 둔다.

**Ctrl+Enter.** 카드 `section[data-choice]`의 keydown 하나에서 처리하고 글 칸 자체의 keydown은 없앤다. `key==='Enter' && ctrlKey`이고 `event.isComposing`도 아니고 대상의 조합 표식(`designComposing`, 기존 compositionstart/end로 유지)도 없을 때만 `preventDefault` 뒤 `advanceChoice`를 부른다. 그 밖의 키와 Enter는 건드리지 않는다(글 칸 Enter는 줄바꿈).

**상자 안 버튼.** `[data-choice-advance]` 클릭도 `advanceChoice`다. 상태별 표시:
| 상태 | 아이콘 | aria-label·data-tip | 사용 가능 |
| --- | --- | --- | --- |
| 미답 질문 남음 | `V.icons.down` | `다음 질문 (Ctrl+Enter)` | 잠금 아닐 때 |
| 모두 답함 | `V.icons.send`, `btn-accent` | `선택 보내기 (Ctrl+Enter)` | 첨부 읽는 중이 아닐 때 |
| 보내는 중 | `V.icons.send` | `답 확인 중…` | 아니오 |
| 재확인 대기 | `V.icons.send` | `같은 답 재확인` | 예(같은 request_id·payload) |

**카드 아래 줄.** `design-choice-foot`에는 버튼 없이 상태 줄 `[data-choice-status]`(role=status; 보내는 중 `답 확인 중…`, 재확인 대기 `같은 답 재확인 · 보내기 버튼을 다시 누르세요`, 그 밖에는 비움)과 기존 오류 줄 `[data-choice-error]`만 둔다. 둘 다 비면 foot을 숨긴다.

**잠금 중에도 버튼이 보이는 규칙.** 보내기·재확인 버튼은 열린 질문의 상자 안에만 있으므로, 잠금 동안 열린 질문이 반드시 하나 있게 한다. `answerChoice`는 `state.busy=true` 전에 `state.open<0`이면 `from`이 0 이상일 때 그 질문을, 아니면 마지막 질문을 연다. 모든 질문이 답한 상태이므로 연 질문에는 입력 상자와 버튼이 보인다. 잠금 중에는 지금처럼 질문 머리를 눌러 열고 닫을 수 없으므로(`28-choice.js:30-31` 유지) 보내는 중·재확인 대기 내내 그 질문이 열려 있고, 재확인 버튼에 마우스로도 키보드로도 닿는다. 잠금은 답 편집(선택·글·첨부·머리 열고 닫기)만 막고 `[data-choice-advance]`의 재확인과 카드 Ctrl+Enter는 막지 않는다. 4xx로 `retry`가 풀리면 잠금도 풀려 지금처럼 다시 고칠 수 있다. 하단 입력부 안내 `모두 답했습니다 · 선택 보내기`(`30-send.js:20`)는 버튼 이름과 같으므로 그대로 둔다.

## 5. 문서

- DESIGN §20.5(`docs/core/design/20-design-chat.md`)의 103·105행 문단을 §2~§4의 현재 동작으로 고쳐 쓴다: 추천 첫 자리, 선택 아래 입력 상자와 높이, 상자 안 버튼 하나, 카드 어디서든 Ctrl+Enter의 다음 질문/보내기, 잠금 동안 열린 질문 하나 유지와 재확인 버튼, foot의 상태·오류 줄. 날짜·이전 동작은 적지 않는다.
- `docs/core/ui-design-standard.md` 280행 근처에 **결정 카드 입력 상자** 규격(채팅 작성창과 같은 상자, 28px 시작·68px 상한·안에서 스크롤·손잡이 없음, 첨부·보내기 28px 아이콘, 고른 선택지 바로 아래)을 한 항목으로 더한다.
- `docs/core/uiux-principles.md` 217행에 결정 카드 예외를 더한다: 미답 질문이 남으면 Ctrl+Enter가 다음 미답 질문을 열고 모두 답하면 보낸다.

## 6. 하지 않는 것

1. designer 역할 문서나 서버에서 추천을 첫 선택지로 보내게 하는 일(사람이 화면 정렬만 선택).
2. 결정 카드 답 API·저장 형식·답 턴 글 형식 변경.
3. 카드 작성값을 새로고침 뒤에도 남기는 일(현재처럼 메모리만, `20-design-chat.md:105`).
4. 하단 채팅 입력부(`#design-text`) 크기·버튼·안내 변경.
5. 선택지를 화살표 키로 고르는 별도 단축키나 숫자 키 선택.
6. 선택지를 받지 않는 클라이언트(Telegram 등)의 평문 질문 형식.
7. 잠금 중에도 질문 머리를 열고 닫게 하는 일(열린 질문 하나 유지로 재확인 접근을 보장한다).

## 7. Task

1. **`choice-entry-box` — 결정 카드 입력을 선택 아래 상자로 한다** (약 220줄) — §2, §3, §4, §5, DESIGN §20.5, §3. 부족한 것: 1-1, 1-2, 1-3, 1-4, 1-5, 1-6, 1-7, 1-8. 완료 조건 테스트: `go test ./cmd/theora -run TestConsoleScreen/rowsBrowser -count=1`의 `console_rows_test.mjs` 결정 카드 구간이 다음 동작을 단언한다 — (a) 추천 선택: 질문 1(추천 a)과 질문 2(추천 b)에서 각 질문의 첫 `[data-choice-option]`을 골라 보낸 답이 `[{option_id:'a'},{option_id:'b'}]`이고, 마지막 `[data-choice-option]`(`직접 입력`)을 고른 답은 option_id 없이 글·첨부로 보내진다. (b) 작성값 유지: 선택지를 다른 선택지·`직접 입력`으로 바꿔도 같은 글 칸 노드와 그 글·첨부 칩이 남고, 화면 갱신 뒤에도 글 칸 노드·포커스·선택 범위가 유지되며, 카드 첨부 한도를 넘는 파일은 더해지지 않고 `[data-choice-error]`에 이유가 보인다. (c) 다음 질문: 미답 질문이 남은 상태에서 상자 안 `[data-choice-advance]`를 누르거나 선택지를 대상으로 카드에 Ctrl+Enter를 보내면 다음 미답 질문의 머리가 `aria-expanded="true"`가 되고 POST가 없다. (d) IME: `isComposing` 또는 글 칸 조합 중의 Ctrl+Enter는 POST도 열린 질문 변경도 없다. (e) 보내기: 모두 답한 뒤 선택지 대상 Ctrl+Enter가 `/design/choice/answer`를 정확히 한 번 보내고, 보내는 중에는 `[data-choice-advance]`가 disabled이고 글 칸이 disabled이며 `[data-choice-status]`가 `답 확인 중…`이다. 503 뒤 `[data-choice-advance]`를 누르면 첫 요청과 같은 request_id·payload를 다시 보내고, 재확인 대기 중 머리 클릭이 열림을 바꾸지 않으며, 기존 409 수렴 단언이 유지된다. (f) 접힌 카드 재확인: 모든 질문을 답하고 전부 접은 뒤 질문 제목을 대상으로 Ctrl+Enter를 보내 503을 받으면, 그 질문의 머리가 `aria-expanded="true"`이고 그 안 `[data-choice-advance]`가 enabled이며, 누르면 첫 요청과 같은 request_id·payload를 다시 보낸다. 입력 영역의 위치·상자 자식 순서·높이 px·CSS·없앤 버튼은 자동 단언하지 않고 diff 리뷰와 착륙 뒤 §8 화면 검수로 확인한다. 변경 허용 경로: cmd/theora/console/design.js.d/28-choice.js, cmd/theora/console/design.js.d/00-templates.js, cmd/theora/console/console.css.d/38-design.css, cmd/theora/console_rows_test.mjs, cmd/theora/rows_dom.mjs, docs/core/design/20-design-chat.md, docs/core/ui-design-standard.md, docs/core/uiux-principles.md. touches: cmd/theora/console/design.js.d/28-choice.js, cmd/theora/console/design.js.d/00-templates.js, cmd/theora/console/console.css.d/38-design.css, docs/core/design/20-design-chat.md, docs/core/ui-design-standard.md, docs/core/uiux-principles.md. deps: 없음.

brief — 왜: 추천이 아무 자리에나 나오고, 입력창이 선택과 떨어진 고정 자리에 3줄로 열리며, 첨부·보내기·다음 질문이 상자 밖 여러 곳에 흩어져 있고, Ctrl+Enter가 글 칸에서만 보내기로 동작한다. 무엇을: 추천 첫 자리, 고른 항목 바로 아래 1~3줄 `[+][글][보내기]` 상자, 카드 어디서든 Ctrl+Enter와 상자 버튼이 같은 `advanceChoice`로 다음 미답 질문을 열거나 보내고, 잠금 동안 열린 질문 하나를 유지해 재확인 버튼에 늘 닿는다. 어떻게: `choiceRadios`에서 순서를 정하고, 채팅의 `.design-compose` 상자와 `scrollHeight` 높이 맞춤을 재사용하며, 기존 `nextOpen`·`choiceDone`·`answerChoice`를 한 함수로 묶어 카드 section keydown과 상자 버튼에 건다. 서버·API는 바꾸지 않는다.
