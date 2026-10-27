# 작업 기록 줄과 보내기 버튼을 얇게 바꾼다 (chat-work-line)

설계 대화의 작업 기록은 답 말풍선 위의 테두리 없는 얇은 한 줄이 되고, `다른 프로젝트로 보내기`는 답 말풍선 시각 줄 왼쪽의 작은 아이콘 버튼이 된다.

## 0. 결과

**사용자 요청(2026-10-27, 대화 107).** "'n분동안 작업' 이라고 써있는 버튼이 쓸데없이 크고 두껍게 붙어있어. 두번째 이미지처럼, 얇게, 테두리 없이 보여주면 깔끔하고 좋잖아. 마지막 '진짜 대답'의 위쪽에 놓으면 좋겠고. '다른 프로젝트로 보내기' 도 쓸데없이 두껍지. 차라리 말풍선 아래쪽에 작게 놓던가, 우클릭 컨텍스트 메뉴로 놓던가 하는게 낫겠어." 첨부 1은 지금 화면(답 말풍선 안 테두리 버튼 `다른 프로젝트로 보내기`, 말풍선 밑 테두리 카드 `16분 27초 동안 작업`, 응답 중 카드 `생각 중 · 1분 30초 …`와 그 안의 `실시간 응답 · 미확정`), 첨부 2는 원하는 모양(답 위의 테두리 없는 한 줄 `… ›`)이다.

**사용자 결정.**
- 작업 기록은 테두리 없는 얇은 한 줄로, 답 말풍선 위에 둔다.
- 보내기는 "말풍선 안 시각 줄 왼쪽에 작은 아이콘"(결정 카드 답). 우클릭 메뉴는 두지 않는다.

**결과(관찰 가능한 상태).**
1. 작업 기록은 테두리·배경·안쪽 여백이 없는 한 줄이다. 끝난 턴은 `16분 27초 동안 작업 ›`처럼 글 뒤에 펼침 화살표가 있고 보조 글자색이다. 접힘에서는 오른쪽, 펼침에서는 아래를 가리킨다.
2. 그 줄은 같은 답 열에서 답 말풍선 **앞**에 온다. 펼치면 기록이 줄 바로 아래, 답 말풍선 위에 열린다. 승인·결정 카드는 지금처럼 답 말풍선 뒤다.
3. 응답 중에는 같은 줄에 `생각 중 · <경과>`와 진행 설명이 나오고, 실시간 답 후보(또는 `실시간 응답 · 미확정` 상태 글)는 그 줄 다음에 흐른다. 답이 저장되면 답 말풍선이 그 자리를 잇는다.
4. `다른 프로젝트로 보내기`는 답 말풍선 시각 줄 왼쪽의 테두리 없는 아이콘 버튼이다. 접근 이름·툴팁은 `다른 프로젝트로 보내기`이고 아이콘은 입력 줄 보내기(`send`)와 다른 꺾인 오른쪽 화살표 `forward`(메일·메신저의 공통 '전달' 모양)다. 모델·토큰 메타가 접혀 있어도 버튼이 보이고, 그 상태에서 누르면 지금과 같은 프로젝트 목록 메뉴가 화면에 열린다. 터치에서는 44×44 누름 대상이다. `forwardable`이 참인 답에만 있는 조건은 그대로다.
5. DESIGN §20.8·§20.9·§20.12, UI 표준 §5.18과 테두리 상자 예외 목록, UI/UX 원칙의 아이콘 단독 버튼 예시, TESTS.md ConsoleChat 문장이 위 동작을 말한다.

**확인 방법.**
- 리뷰 전 필수(구현자, Task `checks` `go test ./cmd/theora -run ^TestConsoleChat$ -count=1`, 그 안의 `ChatDOM`): `console_chat_test.mjs`가 실제 화면 모듈이 그린 DOM에서 확인한다. 전체 검사는 gate가 한다.
  - 답과 작업 기록이 있는 턴에서 `[data-progress]`가 답 말풍선의 앞 형제이고 `design-turn-card` class가 없다. 승인 카드·결정 카드는 말풍선 뒤에 그 순서로 온다. 답 없는 진행 턴은 말풍선 없이 작업 기록 줄만 있다.
  - 응답 중 턴의 답 후보 말풍선은 처음 생길 때와 갱신·재그리기 뒤 모두 작업 기록 줄의 다음 형제다. 답 후보가 없을 때 스트림 상태 글도 작업 기록 줄 안이 아니라 그 뒤에 있다.
  - 보내기 버튼은 답 말풍선의 `.design-bubble-meta` 안 `icon-btn`이고 글자 없이 `svg[data-icon="forward"]`를 담으며 접근 이름·`data-tip`이 `다른 프로젝트로 보내기`다. 메타가 접힌 상태와 펼친 상태에서 모두 같은 버튼이 있다.
  - 메타(`[data-fold="turn:<id>"]`)의 직속 자식은 `[data-fold-content]`와 `data-fold-keep` 줄뿐이다. 보내기 버튼과 메뉴 div(`aria-controls` 대상)는 둘 다 그 keep 줄의 자식이다(`menu.parentElement===button.parentElement`이고 그 부모가 `data-fold-keep`을 가진다). 접힘 CSS(`[data-folded]>:not(.design-fold):not([data-fold-keep])`)가 숨기는 자리에 둘 다 없다는 뜻이다. `aria-haspopup="menu"`가 유지되고, 기존 행(현재 출처 제외 목록·Esc 포커스 복귀·전송·이동)이 메타를 펼치지 않은 기본 상태에서 그대로 통과한다.
- 착륙 뒤(운영자, REVIEW-PROTOCOL §8, evidence `.theora/evidence/chat-work-line/`): PC 폭(1440)과 휴대폰 폭(390)에서 끝난 턴·응답 중 턴·펼친 작업 기록을 본다. 메타를 펼치지 않은 채 보내기 아이콘을 눌러 메뉴가 실제로 보이는지 확인한다. 테두리 없음, 답 위 위치, 아이콘 크기·툴팁, 터치 대상을 확인한다. 색·px·간격은 자동 단언하지 않는다(TESTS.md ConsoleChat의 기존 원칙).

## 1. 부족한 것

1. 작업 기록이 테두리 카드다. 자리와 노드 모두 `design-turn-card`를 쓰고(`cmd/theora/console/design.js.d/00-templates.js:164`, `20-progress.js:9`), 그 class가 1px 테두리·`--r-lg`·안쪽 여백 8/12를 준다(`console.css.d/38-design.css:92`).
2. 작업 기록이 답 말풍선 뒤에 온다. 답 열 순서가 `answerBubble` → `work` → 승인 → 결정이다(`00-templates.js:165`).
3. 펼침 화살표가 글 앞에 있다(`20-progress.js:10`의 `.design-progress-arrow`가 버튼 첫 자식).
4. 스트림 배치가 카드 기준이다. 답 후보가 있으면 말풍선을 카드 **앞**에 끼우고, 없으면 상태 글 노드를 카드 **안**에 붙인다(`22-stream.js:14-15`). 줄이 답 위로 가면 답 후보가 줄보다 위에 뜬다.
5. 보내기가 본문과 시각 줄 사이의 테두리 글자 버튼이다(`00-templates.js:151`의 `small-label`과 메뉴 div, `:152`에서 `${body}${forward}<div class="design-bubble-meta" …>`). 메타는 세로 flex(`38-design.css:87`)다. 접힘 때는 `.design-fold`도 `data-fold-keep`도 아닌 직속 자식을 `display:none!important`로 숨기고(`38-design.css:190`), `folds`에 없는 턴은 기본이 접힘이다(`14-draw.js:192`). author `!important`가 popover의 열림 표시보다 우선한다. 그래서 버튼이든 메뉴 div든 메타의 직속 자식으로 두면 접힘에서 사라지거나 열리지 않는다. 원인은 "메타 직속 자식 = 접히면 숨김"이라는 규칙이고, 메타에 들어가는 모든 동작 요소가 이 규칙을 같이 받는다.
6. 꺾인 오른쪽 화살표 아이콘이 없다. 있는 것은 `send`(`views.js.d/04-icons.js:14`)와 왼쪽 `reply`(`:27`)뿐이다.
7. 문서가 지금 모양을 말한다.
   - DESIGN §20.8: "답 말풍선 바깥의 별도 작업 기록 카드… 바로 다음 형제"(`docs/core/design/20-design-chat.md:211`), "답 후보는… 답 말풍선 안, 작업 기록 카드 앞"(`:221`).
   - DESIGN §20.9: "말풍선 다음에 작업 기록 카드, 승인 카드, 결정 카드 순"과 답 말풍선 구성의 "다른 프로젝트로 보내기"(`:255`).
   - DESIGN §20.12: "답 말풍선에 … 버튼"(`:345`).
   - UI 표준 §5.18: "같은 폭 별도 카드… 1px `--line` 테두리"(`docs/core/ui-design-standard.md:417`). 테두리 상자 예외 목록의 "설계 대화의 작업 기록 카드(§5.18)"(`:520`).
   - UI/UX 원칙: 아이콘 단독 버튼은 "누구나 알아보는 동작"에만 쓰고 예시 목록에 '전달'이 없다(`docs/core/uiux-principles.md:111`). "뜻을 짐작해야 하는 아이콘 하나로 Theora 고유 동작을 맡기기"를 금지한다(`:126`).
   - TESTS.md ConsoleChat: "작업 기록은 답 말풍선 밖 다음 형제", "작업 기록 카드 앞", 보내기 버튼 문장(`docs/core/TESTS.md:356`).
8. 테스트가 지금 배치를 단언한다. `console_chat_test.mjs:324`(말풍선 다음 형제·`design-turn-card`), `:339`·`:342`(답 후보 말풍선의 다음 형제가 작업 기록), `:775`(버튼이 말풍선 안).

재사용하는 것:
- 작업 기록 펼침·로그 읽기·따라가기(`20-progress.js` 전체, §20.8)
- 메타 접힘(`14-draw.js:175-205`의 `applyFolds`)
- 보내기 메뉴 동작(`18-assistant.js:1-36`의 `bindForward`)
- 아이콘 버튼·툴팁(UI 표준 §5.4)
- 터치 44 규칙(`38-design.css:8`과 같은 형식)

## 2. 설계

1. **답 열 순서(`00-templates.js` `thread`).** `${work}${answerBubble(…)}${V.assistantTurn(turn)}${decisionCard(…)}`로 바꾼다. `work` 자리의 class는 `design-work`로 바꾸고 `data-progress`는 유지한다. 표시 조건(`run_id`가 있거나 미완료 턴)은 그대로다.
2. **작업 기록 줄(`20-progress.js`, `38-design.css`).**
   - 노드 class를 `design-progress design-work`로 바꾼다.
   - 버튼 안 순서를 typing 점 → 진행 글 → 진행 설명 → 화살표로 바꾼다. 화살표는 접힘에서 오른쪽, 펼침에서 아래를 가리킨다(기존 `chevron`·`folded` class 재사용).
   - `design-progress-head`·`design-progress-log`·`design-progress-text`·`design-progress-activity` class와 펼침·로그 동작은 바꾸지 않는다(다른 fixture가 이 이름으로 누른다).
   - CSS는 `.design-turn-card` 규칙을 지운다. `.design-work`에는 테두리·배경·안쪽 여백 없이 아래 간격만 준다.
   - 진행 줄의 기존 글자 크기·보조 글자색과 휴대폰 가로 스크롤 규칙(`38-design.css:325-326`)은 유지한다.
3. **스트림 배치(`22-stream.js` `placeStream`).** 스트림 노드는 늘 작업 기록 줄의 다음 형제로 둔다. 답 후보가 있으면 지금처럼 `design-bubble theirs`를 켜고, 없으면 끈 채 상태 글만 보인다. 카드 안에 붙이는 분기는 없앤다. 작업 기록 노드가 없으면(지금 `column` 없음과 같이) 붙이지 않는다.
4. **보내기 아이콘(`00-templates.js` `answerBubble`, `04-icons.js`, `38-design.css`).**
   - **아이콘**: `04-icons.js`에 `forward: icon('forward','<path d="M15 17l5-5-5-5M4 18v-2a4 4 0 0 1 4-4h12"/>')`를 더한다(`reply`의 좌우 반전).
   - **메타 구성 규칙**: `.design-bubble-meta`의 직속 자식은 둘뿐이다.
     - 접힘 펼침 글 `[data-fold-content]`: 시각 위에 둔다.
     - 그 아래 `data-fold-keep` 줄 하나: 시각 버튼과 모든 동작 요소를 담는다.
     - 접힘 CSS(`38-design.css:190`)가 숨기는 자리에 동작 요소를 두지 않기 위한 규칙이다. 버튼만이 아니라 popover 메뉴처럼 메타에 들어가는 요소는 모두 이 줄 안에 둔다.
   - **보내기 버튼과 메뉴**: keep 줄 왼쪽에 버튼을 두고, 바로 뒤 같은 줄 안에 메뉴 div를 둔다. 버튼은 `<button class="icon-btn design-forward" data-forward-turn … aria-haspopup="menu" aria-expanded="false" aria-controls="design-forward-<id>" aria-label="다른 프로젝트로 보내기" data-tip="다른 프로젝트로 보내기">`이고 아이콘만 담는다. 메뉴 div는 `<div id="design-forward-<id>" class="row-menu" popover="auto" role="menu" …>`이다. 오른쪽 끝에는 시각 버튼 `.design-fold`를 둔다.
   - **접힘 동작**: 접힘 버튼 찾기는 `applyFolds`가 `.design-fold`로 하므로 그대로 동작한다. 줄이 keep이라 시각 버튼은 지금처럼 접힘에서도 보인다.
   - **forwardable이 아닌 답**: keep 줄에 시각 버튼만 둔다.
   - **크기**: 버튼은 테두리 없는 UI 표준 §5.4의 24 아이콘 버튼이고, 터치(`(hover:none),(pointer:coarse)`)에서는 44×44다.
   - **메뉴 동작**: `bindForward`(`18-assistant.js`)는 같은 속성을 읽으므로 바꾸지 않는 것이 기본이다. 메뉴 위치를 새 버튼 기준으로 잡는 데 필요할 때만 고친다.
   - **언어 표**: 번역 키는 기존 `다른 프로젝트로 보내기`를 그대로 쓰므로 바꾸지 않는다.
5. **문서.** 같은 Task가 그 자리에서 고친다.
   - **DESIGN §20.8**: 진행 줄은 답 말풍선 앞의 테두리 없는 작업 기록 줄이고 글 뒤 화살표로 접고 펼친다. 펼친 기록은 줄 아래·답 위에 열린다. 답 후보는 작업 기록 줄 다음에 둔다.
   - **DESIGN §20.9**:
     - 답 말풍선은 본문 또는 오류와 시각 줄을 담는다.
     - 시각 줄은 메타 접힘에서도 남는 한 줄이고, 왼쪽에 보내기 아이콘과 그 메뉴, 오른쪽에 시각 버튼을 둔다.
     - 답 열 순서는 작업 기록 줄 → 말풍선(또는 답 후보) → 승인 카드 → 결정 카드다.
   - **DESIGN §20.12**: 버튼 자리를 "답 말풍선 시각 줄 왼쪽의 아이콘 버튼(접근 이름·툴팁 `다른 프로젝트로 보내기`)"으로 고친다.
   - **UI 표준 §5.18**:
     - 작업 기록 항목을 테두리·배경 없는 한 줄, 답 말풍선 앞, 글 뒤 화살표로 다시 쓴다.
     - 보내기는 시각 줄 왼쪽의 §5.4 아이콘 버튼으로 적는다. 아이콘 근거를 함께 쓴다: 꺾인 오른쪽 화살표는 메일·메신저에서 같은 뜻으로 쓰는 '전달'이고, 툴팁과 접근 이름이 같은 `다른 프로젝트로 보내기`다.
     - `:520`의 예외 목록에서 작업 기록 카드를 지운다.
   - **UI/UX 원칙**(`uiux-principles.md:111`): 아이콘 단독 버튼의 예시 목록에 '전달'을 더한다. 원칙과 화면이 어긋나지 않게 하기 위해서다.
   - **TESTS.md ConsoleChat**: 작업 기록은 앞 형제, 답 후보는 작업 기록 줄 뒤, 보내기는 시각 줄 아이콘 버튼이며 메뉴와 함께 접힘에서도 남는 줄 안에 있다는 것으로 문장을 고친다.
6. **경계.** 서버·API·`forwardable` 판정·`/design/forward`·로그 읽기는 바꾸지 않는다. 화면 모듈과 CSS, 아이콘 표, 문서, DOM 테스트만 바꾼다.

## 3. 하지 않는 것

1. 우클릭 컨텍스트 메뉴는 두지 않는다(사용자가 시각 줄 아이콘 안을 골랐다).
2. 내 말풍선의 시각 줄·대기 버튼 줄, 결정·승인 카드 모양은 바꾸지 않는다.
3. 작업 기록 펼침 안의 로그 모양(`.design-progress-log` 왼쪽 선 등)은 바꾸지 않는다.
4. Telegram 표시는 다루지 않는다.
5. 위키(`docs/wiki/console-chat-thread.md`)는 정리자가 갱신하며 이 Goal이 고치지 않는다.

## 4. Task

1. **`work-line` — 작업 기록 줄과 보내기 버튼을 얇게 바꾼다** (~140)
   - **읽을 절**: DESIGN §3(예산·금지어), §20.8, §20.9, §20.12, UI 표준 §3.7·§5.4·§5.18, UI/UX 원칙 7.
   - **Gaps**: 1–8.
   - **checks**: `["go","test","./cmd/theora","-run","^TestConsoleChat$","-count=1"]`. 전체 검사는 gate가 한다.
   - **완료 조건 테스트**: `TestConsoleChat`(cmd/theora)의 `ChatDOM`(`console_chat_test.mjs`)에서 다음을 확인한다.
     - ① 작업 기록 `[data-progress]`가 답 말풍선의 앞 형제이고 `design-turn-card` class가 없다. 승인·결정 카드가 말풍선 뒤 순서다. 답 없는 진행 턴은 줄만 있다.
     - ② 답 후보 말풍선이 최초·갱신·재그리기 뒤 모두 작업 기록 줄의 다음 형제다. 후보가 없을 때 상태 글도 줄 밖 다음 형제다.
     - ③ 보내기 버튼이 `.design-bubble-meta` 안 글자 없는 `icon-btn`이다. `svg[data-icon="forward"]`를 담고 접근 이름·`data-tip`이 `다른 프로젝트로 보내기`이며, 메타 접힘·펼침 모두에 있다.
     - ④ 메타의 직속 자식이 `[data-fold-content]`와 `data-fold-keep` 줄뿐이다. 보내기 버튼과 `aria-controls` 메뉴 div가 둘 다 그 keep 줄의 자식이다.
     - ⑤ 기존 보내기 행(목록·Esc 포커스·전송·이동)이 메타를 펼치지 않은 상태에서 통과한다.
     - 이 단언들은 지금 코드에서 실패해야 한다. `TestConsoleChat`의 `ConsoleAssistantDOM`과 `.design-progress-head`를 누르는 기존 fixture(`console_rows_test.mjs`, `console_route_design_source_test.mjs`, `console_design_contract_test.go`)도 통과한다.
   - **변경 허용 경로**: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/design.js.d/18-assistant.js`, `cmd/theora/console/design.js.d/20-progress.js`, `cmd/theora/console/design.js.d/22-stream.js`, `cmd/theora/console/views.js.d/04-icons.js`, `cmd/theora/console/console.css.d/38-design.css`, `cmd/theora/console_chat_test.mjs`, `cmd/theora/console_assistant_test.mjs`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`, `docs/core/TESTS.md`.
   - **touches**: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/design.js.d/20-progress.js`, `cmd/theora/console/design.js.d/22-stream.js`, `cmd/theora/console/views.js.d/04-icons.js`, `cmd/theora/console/console.css.d/38-design.css`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`, `docs/core/TESTS.md`.
   - **deps**: 없음.
   - **brief**:
     - why: 작업 기록 카드와 보내기 글자 버튼이 테두리·여백 때문에 답보다 눈에 띄고 답 아래를 차지한다.
     - what: 작업 기록은 답 위의 테두리 없는 한 줄, 보내기는 시각 줄 왼쪽 아이콘 버튼이 된다. 메뉴 동작은 같다.
     - how: `thread`의 답 열 순서와 progress 노드 class를 바꾼다. `placeStream`이 줄 다음에 붙인다. `answerBubble` 메타의 keep 줄에 `forward` 아이콘 버튼과 메뉴를 함께 넣는다. 기존 `bindForward`·`applyFolds`를 그대로 쓴다.
