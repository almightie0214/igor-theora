# 중지 버튼을 보내기 자리 아이콘으로 한다 (send-slot-stop)

설계 대화 입력 상자 오른쪽 끝의 한 자리가 입력이 있으면 보내기 아이콘, 응답 중인데 입력이 비어 있으면 강조색 중지(■) 아이콘이 된다.

## 0. 결과

**처음 요청** — "중지 버튼은 보내기 버튼의 위치에 있었으면 좋겠는데? 아이콘으로. 입력창에 뭔가 써져있으면 보내기 버튼이고, 모델이 대답하고있는데 채팅 입력창이 비었으면 중지버튼이고." (첨부: 응답 중 화면. 입력칸 위 줄 오른쪽에 글자 `중지` 버튼이 있다.)

**사람이 정한 것**
- 중지 아이콘은 보내기와 같은 강조색 버튼(`--accent-fill`)에 흰(`--on-accent`) 꽉 찬 ■이다.
- 입력칸 위 상태 줄의 `응답 중` 글자는 남긴다. 버튼만 아래로 옮긴다.
- 결정 카드에 답하는 중의 동작은 바꾸지 않는다.

**결과(관찰할 수 있는 상태)** — 설계 대화 입력 상자(`.design-compose`) 오른쪽 끝 버튼 자리 하나가 상황에 따라 바뀐다.
- 공백이 아닌 글이나 첨부가 있으면(또는 전송 결과 확인 재시도 중이면) 보내기 아이콘이다. 응답 중이면 지금처럼 `끝나면 보내기`·`지금 끼어들기`에서 고른 방식으로 보낸다.
- 모델이 응답 중인데 입력이 비어 있으면(공백만 있어도 빈 것) 같은 자리에 중지 아이콘(■)이 보인다. 누르면 지금처럼 `/design/stop`으로 그 턴을 중지한다.
- 중지를 처리하는 동안(생성 정리 중)에는 중지 아이콘이 비활성이고, 이름·툴팁은 `생성 정리 중`이며, 상태 줄 본문에도 `생성 정리 중`이 보인다.
- 정리가 끝나면 두 버튼은 숨는다. 중지로 대기열이 멈춰 있으면 상태 줄에는 지금처럼 대기열 자동 전송 정지 안내가 남는다.
- 응답 중이 아니고 입력도 비어 있으며 다른 안내도 없으면 그 자리에 버튼이 없고 상태 줄도 숨는다(지금과 같다).
- 상태 줄의 글자 `중지` 버튼은 없다.

**확인 방법**
- 리뷰 전 필수 — 구현자가 attempt worktree에서 `go test ./cmd/theora -run "^(TestConsoleScreen|TestConsoleChat)$" -count=1`을 돌리고, 엔진이 기록한 후보 gate 결과가 리뷰어에게 간다. 단언 내용은 §7 Task의 완료 조건이다(두 버튼의 상호 배타적 표시, 비활성, 접근 이름·툴팁, 상태 줄 안내, 실제 `/design/stop` 요청). 버튼의 자리·모양·소속 영역은 자동 단언하지 않는다. 설계자가 현재 main에서 같은 명령을 실행해 exit 0을 보았다(2026-10-23).
- 리뷰 전 코드 리뷰 — 리뷰어가 diff에서 상태 줄 마크업에 중지 버튼이 없고 입력 상자 안 보내기 옆에 있는지, 보내기 CSS 규칙에 중지가 함께 들어갔는지(§3) 본다.
- 착륙 뒤 운영 관찰 — 운영자(코리스)가 실제 콘솔에서 [REVIEW-PROTOCOL §8](../core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)대로 본다. 라이트·다크·좁은 폭(모바일)에서 ① 중지 아이콘이 입력 상자 오른쪽 끝 보내기와 같은 자리·같은 28 크기·같은 강조색이고 ■이 흰색으로 꽉 차 있으며 글자 라벨이 없는지, 상태 줄 위에 글자 `중지`가 없는지, ② 한국어 IME로 첫 글자를 조합하기 시작하면 보내기로 바뀌고 지우면 중지로 돌아오는지, ③ 누른 뒤 비활성 `생성 정리 중`이 보이고 끝나면 사라지는지 본다. 증거는 화면 캡처를 설계 대화에 남긴다.

## 1. 부족한 것

1-1. 중지가 상태 줄의 글자 버튼이다.
- 상태 줄 `design-delivery-tools` 안에 `<button id="design-stop" class="small-label" hidden>중지</button>`가 있다: `cmd/theora/console/design.js.d/00-templates.js:35`.
- 입력 상자 안에는 첨부·textarea·보내기만 있다: `00-templates.js:36`.
- 상태 줄 오른쪽 끝에 두는 CSS: `cmd/theora/console/console.css.d/38-design.css:94` (`#design-stop{margin-left:auto;flex:none}`).

1-2. 중지 표시가 입력과 무관하고 글자를 바꾼다.
- `stop.hidden=!pendingTurn()&&!stopWaiting()`, 정리 중이면 `textContent='생성 정리 중'`: `cmd/theora/console/design.js.d/30-send.js:4`.
- 상태 줄 표시가 중지 버튼에 묶여 있다(`note.parentElement.hidden=!note.textContent&&!!stop?.hidden`): `30-send.js:26`.
- 상태 줄 안내 우선순위는 수정 중 > 재시도 > 대기열 정지 > 끼어들기 안내이고 비면 `응답 중`이다: `30-send.js:7,26`. 대기열 정지 안내는 응답 중 여부와 무관하게 `queue_paused`만 본다(`30-send.js:7`). `/design/stop`은 queue_paused를 설정하므로(`docs/core/design/20-design-chat.md:138`), 버튼 글자를 빼면 정리 중 상태 줄에는 대기열 정지 안내가 먼저 나와 비활성 이유가 본문에 보이지 않게 된다.

1-3. 다시 쓰는 기존 동작(관찰).
- 보내기 표시 조건 `button.hidden=!hasDraft()&&!editor?.retry?.uncertain`: `30-send.js:9`. `hasDraft`는 공백 아닌 글 또는 첨부: `design.js.d/28-choice.js:92`.
- 결정 카드 잠금 중 보내기 분기: `30-send.js:14-25`.
- 응답 중 판정 `pendingTurn`·정리 중 판정 `stopWaiting`: `28-choice.js:86-93`.
- 중지 요청 `stop()`은 버튼과 무관하게 대상 턴에 `/design/stop`을 보낸다: `30-send.js:28-42`. 클릭 연결 `$('design-stop').onclick=stop`: `design.js.d/14-draw.js:94`.
- 보내기 아이콘 버튼 모양: `console.css.d/38-design.css:142-143`, `console.css.d/46-controls.css:7-8`(28, `--accent-fill`, `--on-accent`).
- 네모 아이콘 `V.icons.square`가 있으나 공통 아이콘은 `fill="none"` 선 모양이다: `cmd/theora/console/views.js.d/04-icons.js:1,4`.

1-4. DESIGN과 UI 표준이 지금 동작을 정본으로 적고 있다.
- §20.9: "상태 줄에는 전달 안내와 수정 닫기, 단일 `중지` 버튼을 두며 … 안내도 정지도 없으면 상태 줄을 숨긴다 … 전송은 글·첨부·재시도 확인 중일 때만 보이고 어떤 상태에서도 정지로 바뀌지 않는다": `docs/core/design/20-design-chat.md:176`.
- §20.7: "화면 상태 줄의 정지 버튼은 비활성 `생성 정리 중`으로 바뀐다": `20-design-chat.md:140`.
- UI 디자인 표준 §5.7 작성창은 "첨부·전송 아이콘 버튼은 28"만 적는다: `docs/core/ui-design-standard.md:278`.

1-5. 테스트가 지금 배치와 글자를 단언한다.
- 상태 줄 자식 `['design-delivery-note','design-edit-cancel','design-stop']`, 입력 상자 자식 `['design-attach','design-text','design-send']`: `cmd/theora/console_rows_test.mjs:474-475`. 중지 자리를 고정하는 배치 단언이라 새 구조와 맞지 않는다.
- 중지 글자 `중지`·`생성 정리 중` 단언: `console_rows_test.mjs:491,512,517`.
- 정리 종료 뒤 queue_paused가 없는 유휴 상태에서 두 버튼·상태 줄이 숨고(`console_rows_test.mjs:519-520`), queue_paused를 켜면 대기열 정지 안내와 상태 줄이 보인다(`console_rows_test.mjs:521`).
- ChatDOM은 `쓰던 글`을 입력에 남긴 채(`cmd/theora/console_chat_test.mjs:193`) 응답 중 턴의 중지가 보이는지 확인한다(`console_chat_test.mjs:222-228`). 새 규칙에서는 입력이 있으면 중지가 숨는다.

1-6. 지켜야 할 원칙(관찰).
- 중단은 아이콘 단독 버튼으로 써도 되는 동작이고 툴팁과 `aria-label`이 같아야 한다: `docs/core/uiux-principles.md:105`.
- 잠시 할 수 없는 동작은 비활성으로 두고 꼭 알아야 하는 이유는 본문에도 쓴다: `uiux-principles.md:103`.
- 주 동작 아이콘 버튼은 `--accent-fill` + `--on-accent`이고 블록당 1개다: `docs/core/ui-design-standard.md:249`. 보내기와 중지는 동시에 보이지 않으므로 이 규칙을 지킨다.

1-7. 같은 파일을 고치는 다른 Goal의 Task가 남아 있다(관찰).
- `chat-row-delete/esc-stop`(ready)은 `00-templates.js`·`14-draw.js`·`30-send.js`·`console_chat_test.mjs`·§20.9를 고친다: `docs/design/chat-row-delete.md:208`. 그 Esc 두 번 중지는 기존 `stop()`을 부른다(`chat-row-delete.md:177`).
- `decision-card/card-input`(running)은 `28-choice.js`·`30-send.js`·`console_rows_test.mjs`·§20.9를 고친다: `docs/design/decision-card.md:200`.

## 2. 한 자리 규칙

입력 상자 오른쪽 끝에 `#design-send`와 `#design-stop` 두 아이콘 버튼을 나란히 두되 많아야 하나만 보인다. `paintSend`가 매번 아래 순서로 정한다.

| 상태 | 보내기 `#design-send` | 중지 `#design-stop` |
| --- | --- | --- |
| 보내기 표시 조건이 참(지금 규칙 그대로: 공백 아닌 글·첨부·전송 확인 재시도, 결정 카드 잠금 중에는 그 분기) | 보임 | 숨김 |
| 보내기가 숨었고 `pendingTurn()` 또는 `stopWaiting()` | 숨김 | 보임 |
| 그 밖 | 숨김 | 숨김 |

- 보내기의 표시·비활성·이름 규칙(`30-send.js:9-11,14-25`)은 바꾸지 않는다. 중지는 그 결과를 읽어서 정한다. 그래서 결정 카드 잠금 중에도 카드 동작은 그대로이고, 보내기가 숨은 동안 응답 중이면 중지가 보인다.
- 중지 비활성은 지금과 같이 `sending||stopWaiting()`이다.
- 중지 이름: 평소 `aria-label`·`data-tip` 모두 `중지`, 정리 중이면 둘 다 `생성 정리 중`. 버튼 글자는 없다(아이콘만).
- 입력 판정은 `hasDraft()`를 그대로 쓴다. 공백만 있으면 빈 것이다. textarea `input` 이벤트마다 이미 `paintSend`가 돌므로 글자를 쓰거나 지우면 바로 바뀐다.
- `stop()`·`send()`의 요청·대상·직렬화는 바꾸지 않는다. Esc 두 번 중지(`esc-stop`)는 입력 내용과 무관하게 지금처럼 `stop()`을 부른다.

## 3. 마크업·모양

- `00-templates.js`의 입력 상자 순서를 `첨부 · textarea · 보내기 · 중지`로 한다. 중지는 `<button id="design-stop" class="icon-btn btn-accent" aria-label="중지" data-tip="중지" hidden>${V.icons.square}</button>`이다. id를 그대로 두므로 `14-draw.js`의 클릭 연결과 다른 테스트의 선택자는 그대로 쓴다.
- 상태 줄에서 중지 버튼을 뺀다. 상태 줄은 안내와 `수정 닫기`만 담는다.
- CSS
  - `38-design.css:94`의 `#design-stop{margin-left:auto…}`를 지운다.
  - `38-design.css:142-143`의 `flex:none`·`[hidden]{display:none}` 규칙에 `#design-stop`을 함께 넣는다.
  - `46-controls.css:7-8`의 보내기 모양 규칙(28 정사각형, `--r-md`, `--accent-fill`, `--on-accent`)에 `#design-stop`을 함께 넣는다.
  - ■을 꽉 채우려고 `#design-stop svg rect{fill:currentColor}`를 둔다. 공통 `square` 아이콘은 바꾸지 않는다(다른 화면에서 선 모양으로 쓸 수 있다).
- 여러 줄 입력에서 양쪽 버튼이 아래에 붙는 규칙(`.design-compose{align-items:flex-end}`)은 중지에도 그대로 적용된다.
- 이 절의 내용(클래스, 입력 상자 안 자식 순서, 상태 줄에서 뺀 것을 포함한 버튼의 소속 영역, 아이콘 모양)은 구현 요구이며 코드 리뷰와 착륙 뒤 화면 관찰(§0)로 확인한다. 자동 테스트로 단언하지 않는다(DESIGN §3.3).

## 4. 상태 줄

- 안내 우선순위: 대기 메시지 수정 중 > 전송 재시도 > **`생성 정리 중`(`stopWaiting()`)** > 대기열 자동 전송 정지(`queue_paused`) > 끼어들기 안내 > `응답 중`(`pendingTurn()`). 결정 카드 잠금 안내는 지금처럼 이 모두를 덮는다.
- `생성 정리 중`을 대기열 정지보다 앞에 두는 이유: `/design/stop`이 queue_paused를 세우므로(1-2) 뒤에 두면 비활성 중지 아이콘의 이유가 본문에 나오지 않는다(1-6).
- 상태 줄은 안내가 있을 때만 보인다(`hidden=!note.textContent`). 중지 버튼에 묶인 조건을 뺀다. `수정 닫기`는 수정 중에만 보이고 그때는 수정 안내가 있으므로 따로 조건이 필요 없다.
- 상태별로 보면 다음과 같다.
  - 정리가 끝났고(`stopping=false`, 응답 중 턴 없음) `queue_paused=true`이면: 두 버튼은 숨고(입력이 비었을 때), 상태 줄은 보이며 안내는 `대기열 자동 전송 정지 · 보내기/지금 보내기로 재개`다. 대기열 정지 표시 규칙(`30-send.js:7`)은 바꾸지 않는다.
  - 정리가 끝났고 `queue_paused=false`이며 수정·재시도·카드 잠금 안내도 없으면: 두 버튼과 상태 줄이 모두 숨는다.

## 5. 문서

- DESIGN §20.9(`20-design-chat.md:176`): 상태 줄 구성에서 `중지` 버튼을 빼고, "안내도 정지도 없으면 상태 줄을 숨긴다"를 "안내가 없으면 상태 줄을 숨긴다"로, 입력 상자 순서를 `첨부 · textarea · 보내기/중지 한 자리`로, "어떤 상태에서도 정지로 바뀌지 않는다"를 §2의 한 자리 규칙으로 제자리에서 고쳐 쓴다. 상태 줄 안내 우선순위에 `생성 정리 중`을 대기열 정지 앞에 넣는다.
- DESIGN §20.7(`20-design-chat.md:140`): "화면 상태 줄의 정지 버튼은 비활성 `생성 정리 중`으로 바뀐다"를 "입력 상자의 중지 아이콘은 비활성이고 이름과 상태 줄 안내가 `생성 정리 중`이다"로 고친다.
- UI 디자인 표준 §5.7(`ui-design-standard.md:278`): 전송 자리의 중지 아이콘 버튼도 28이고 보내기와 같은 주 동작 모양이며 ■은 `--on-accent`로 채운다는 문장을 더한다.
- DESIGN이 이 Goal 설계 파일을 가리키게 하지 않는다.

## 6. 하지 않는 것

1. `stop()`·`/design/stop`·정지 저장·엔진 취소 동작. 그대로다.
2. Esc 두 번 중지. `chat-row-delete/esc-stop`이 만든다. 이 Goal은 그 뒤에 얹는다.
3. 결정 카드에 답하는 동안의 보내기·입력 동작. 사람이 바꾸지 않기로 했다.
4. 공통 `square` 아이콘 모양과 Task 보드 등 다른 화면의 정지 버튼.
5. 보내기 아이콘의 툴팁(`data-tip`) 누락(`00-templates.js:36`, 표준 `ui-design-standard.md:253`). 가까운 결함이지만 이 요청 밖이다.
6. 중지 아이콘에 포커스가 있는 채 응답이 끝나 버튼이 숨을 때의 포커스 이동. 지금 글자 버튼도 같은 방식으로 숨으므로 새 결함이 아니다.
7. 전송 확인 재시도 중(입력이 비어도 보내기가 보이는 상태)에는 중지 아이콘이 보이지 않는다. 이때 중지는 Esc 두 번으로 한다.
8. `TESTS.md` 계약 문장. 새 top-level 테스트를 만들지 않고 기존 `TestConsoleScreen`·`TestConsoleChat` 안의 단언을 바꾼다.
9. 중지 버튼의 클래스·아이콘 모양·입력 상자 안 자식 순서, 그리고 버튼이 어느 영역(상태 줄·입력 상자)에 속하거나 속하지 않는지를 자동 테스트로 고정하는 것. 코드 리뷰와 착륙 뒤 화면 관찰로 본다.

## 7. Task

1. **`stop-icon` — 중지를 보내기 자리 아이콘으로 한다** (약 120줄) — §2, §3, §4, §5. 부족한 것: 1-1, 1-2, 1-3, 1-4, 1-5, 1-6, 1-7. 완료 조건 테스트: `TestConsoleScreen/rowsBrowser`(`cmd/theora/console_rows_test.mjs`)의 composer 단언을 다음 동작·접근성 단언으로 바꾼다. 중지 자리를 고정하던 상태 줄·입력 상자 자식 순서 단언(`console_rows_test.mjs:474-475`)은 지우고, 버튼의 클래스·자식 순서·소속 영역(있음이든 없음이든)을 단언하는 코드를 새로 더하지 않는다. ① 응답 중(턴 84 running)·빈 입력: `design-send`는 숨고 `design-stop`은 보이며 활성이고, `design-stop`의 `aria-label`과 `data-tip`이 모두 `중지`이며, 상태 줄은 보이고 안내는 `응답 중`이다. ② 입력 `'   '`(공백만)이면 중지가 보이고 보내기는 숨는다. ③ 첨부만 넣으면 보내기가 보이고 중지는 숨으며, 첨부를 빼면 다시 중지가 보이고 보내기는 숨는다. ④ 글 `추가 지시`를 쓰면 보내기만 보이고, 보내기 전에 글을 지우면 중지만 보인다. ⑤ 전송 결과 확인 재시도 상태(빈 입력)에서는 보내기만 보이고 중지는 숨는다. ⑥ 중지를 누르면 `/design/stop` `{chat:7,turn:84}`이 한 번 가고, 응답 전과 정리 중(`chat.stopping=true`, `chat.queue_paused=true`, 응답 끝)에는 중지가 보이되 비활성이고 `aria-label`·`data-tip`이 `생성 정리 중`이며 상태 줄 안내도 `생성 정리 중`이다(대기열 정지 안내가 아니다). 정리 중에 중지나 보내기를 다시 눌러도 요청이 더 가지 않는다. ⑦ 정리 중에 글을 쓰면 보내기가 보이되 비활성이고 중지는 숨는다. ⑧ 정리가 끝나고(`stopping=false`, 응답 중 턴 없음) 입력이 빈 상태에서 `queue_paused=true`이면 두 버튼은 숨고 상태 줄은 보이며 안내는 `대기열 자동 전송 정지`로 시작한다. ⑨ 같은 상태에서 `queue_paused=false`이고 수정·재시도·결정 카드 안내도 없으면 두 버튼과 상태 줄이 모두 숨는다. 그리고 `TestConsoleChat/ChatDOM`(`cmd/theora/console_chat_test.mjs`)의 응답 중 단언에서 ⑩ `쓰던 글`이 남아 있으면 중지가 숨고 보내기가 보이며, 입력을 비우면 중지가 보이고 누르면 `/design/stop` `{chat:7,turn:1}`이 간다. 변경 허용 경로: cmd/theora/console/design.js.d/00-templates.js, cmd/theora/console/design.js.d/30-send.js, cmd/theora/console/console.css.d/38-design.css, cmd/theora/console/console.css.d/46-controls.css, cmd/theora/console_rows_test.mjs, cmd/theora/console_chat_test.mjs, docs/core/design/20-design-chat.md, docs/core/ui-design-standard.md. touches: cmd/theora/console/design.js.d/00-templates.js, cmd/theora/console/design.js.d/30-send.js, cmd/theora/console/console.css.d/38-design.css, cmd/theora/console/console.css.d/46-controls.css, docs/core/design/20-design-chat.md, docs/core/ui-design-standard.md. deps: chat-row-delete/esc-stop, decision-card/card-input.

brief — 왜: 사람이 응답 중에 입력이 비어 있으면 보내기 자리에서 바로 중지하길 원하고, 지금은 상태 줄 오른쪽 위 글자 버튼이라 손이 가는 자리가 다르다. 무엇을: 입력 상자 오른쪽 끝 한 자리가 입력 유무와 응답 상태에 따라 보내기 아이콘·강조색 ■ 중지 아이콘·없음 중 하나가 되고, 정리 중에는 비활성 이유 `생성 정리 중`이 이름과 상태 줄에 보이며, 정리 뒤 대기열이 멈춰 있으면 그 안내는 남는다. 어떻게: 보내기 표시 규칙(`hasDraft`·재시도·결정 카드 분기)은 그대로 두고 `paintSend`에서 그 결과와 `pendingTurn`·`stopWaiting`으로 중지 표시를 정하며, 상태 줄 표시는 안내 유무로만 정하고, id `design-stop`과 `stop()`을 그대로 써서 요청 경로와 Esc 중지를 건드리지 않고, 보내기 CSS 규칙에 중지를 함께 넣는다.
