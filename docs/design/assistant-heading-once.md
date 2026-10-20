# 비서 화면의 머리 줄을 헤더에 합친다 (assistant-heading-once)

비서 화면에서는 헤더 아래 대화 머리 줄이 사라지고, 이름·사진은 헤더 제목에, 누적 사용량·컨텍스트는 헤더 오른쪽 상태 요약에 한 번씩만 보인다.

## 0. 결과

- 요청: "비서가 두번 써져있는게 좀 별로야." (첨부 화면: 헤더 제목 `비서` 바로 아래 대화 머리에 `비서`가 한 번 더 보임) → 이어서 "누적 사용량도 그냥 헤더 정보쪽에 넣는게 나을것 같아."
- 사람의 결정:
  - 헤더 제목·대화 머리·답 머리 세 곳 중 **대화 머리의 이름·사진을 뺀다**. 답 머리의 이름·사진은 남긴다.
  - **누적 사용량도 헤더로 옮긴다**.
  - 바꾸는 범위는 **비서 화면만**이다. 설계 대화 화면은 그대로 둔다.
- 결과:
  - 비서 화면을 열면 헤더 아래 대화 머리 줄이 보이지 않는다. 답을 받는 중이라도 `새 응답으로 이동`이 실제로 보일 때가 아니면 그 자리에 빈 띠가 생기지 않는다.
  - 비서 이름·사진은 헤더 제목과 각 답 머리에만 있다.
  - `누적 사용량 · 입력/캐시/출력 · 컨텍스트 표시`는 헤더 오른쪽 상태 요약 자리(`#page-summary`)에 보인다. 다른 화면으로 옮기면 그 요약은 비워지고 숨겨진다.
  - 좁은 화면에서는 기존 헤더 접기 규칙대로 요약이 `⋯` 메뉴 안으로 들어간다.
  - 설계 대화 화면의 대화 머리(대화 제목·등록 표시·누적 사용량)는 바뀌지 않는다.
- 확인 방법
  - 리뷰 전 필수 — 구현자가 로컬 `go test ./cmd/theora` 브라우저 계약 테스트 환경에서 확인한다. 증거는 테스트 출력이다.
    - `TestConsoleAssistant/ConsoleAssistantSettingsInitialOffDOM`(실행 파일 `console_assistant_settings_test.mjs`)이 비서 화면에서 다음을 단언한다.
      - `#title`·`.assistant-answer-heading`에는 이름·사진(alt=이름)이 있다.
      - `.design-heading`에는 `h2`·`img`·`.design-chat-stats`가 없다.
      - `#page-summary`는 숨겨지지 않았고, 글이 `누적 사용량`으로 시작하며, `#design-context`를 담는다.
      - `/settings/assistant`로 옮기면 `#page-summary`가 숨겨지고 빈다. 다시 비서 화면에 들어오면 같은 요약이 다시 채워진다.
    - 기존 단언은 바꾸지 않고 통과한다.
      - 설계 대화 머리의 대화 제목: `TestUILifecycle/restartBrowser`의 `console_restart_test.mjs:120`
      - 프로젝트·사용량 화면의 요약: `TestConsoleNavigation/navigationBrowser`의 `console_toolbar_test.mjs:67-77`
  - 착륙 뒤 운영 관찰 — 운영자(사용자)가 실제 브라우저 콘솔에서 [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)으로 본다. 결과는 이 대화나 Goal 화면에 남긴다.
    - 넓은 화면: 비서 화면 위쪽에 이름이 한 번만 보이는지, 누적 사용량·컨텍스트가 헤더 오른쪽에 한 줄로 놓이는지 본다.
    - 좁은 화면: 요약이 `⋯` 메뉴로 접히고 헤더가 두 줄이 되지 않는지 본다.
    - 답을 받는 중: 맨 아래를 보고 있을 때는 헤더 아래 빈 띠가 없고 대화가 위아래로 밀리지 않는지 본다. 위로 스크롤했을 때만 `새 응답으로 이동`이 나타나는지도 본다.
    - 설계 대화 화면 머리가 그대로인지 본다.

## 1. 부족한 것

1-1. 비서 화면의 대화 머리가 헤더 제목과 같은 이름·사진을 다시 그린다.
- `cmd/theora/console/design.js:65`가 비서일 때 heading을 `V.assistantIdentity(profile)`로 정한다. `:76`은 그것을 `<h2>`로 누적 사용량 위에 넣는다.
- 헤더 제목은 이미 `cmd/theora/console/console.js:2254`에서 같은 identity를 쓴다.
- 이는 [UI/UX 원칙 4](../../docs/core/uiux-principles.md)의 "같은 정보는 한 곳에만 쓴다"(`docs/core/uiux-principles.md:50`)와 어긋난다.

1-2. 누적 사용량과 컨텍스트 표시가 대화 머리 안에 있다.
- 위치는 `design.js:76`의 `<small class="design-chat-stats">…<span id="design-context">`이다.
- 헤더 오른쪽 상태 요약 자리 `#page-summary`(`cmd/theora/console/index.html:42`)는 프로젝트·사용량 화면에서만 보인다(`console.js:216`). 화면을 옮기면 `console.js:222`가 그 안을 비운다.
- 컨텍스트 글은 `design.js:246-254`의 `paintContext`가 id `design-context`로 찾아 글과 title을 채운다.

1-3. 대화 영역의 `put`을 `#page-summary`에 그대로 쓸 수 없다.
- `put`은 노드에 기억한 `designHTML`이 같으면 다시 쓰지 않는다(`design.js:199-203`).
- 화면을 옮길 때 `console.js:222`가 노드를 비워도 이 캐시는 남는다. 그래서 다시 들어왔을 때 요약이 비게 된다.
- `paintContext`가 채운 뒤에는 노드의 `innerHTML`이 조각과 늘 다르다. 그래서 단순한 innerHTML 비교로는 매 갱신마다 다시 쓰게 된다. 그때마다 `#filters`의 MutationObserver(`console.js:368`)가 헤더 맞춤을 다시 예약한다.

1-4. 스트림 중에는 `.design-heading`이 비어 있지 않다.
- 스트림의 `새 응답으로 이동` 버튼은 `stream.done`이 될 때까지 `.design-heading`에 붙어 있다(`design.js:538-541`).
- 보일지는 `hidden` 속성으로만 정한다(`design.js:547`). 버튼이 빠지는 때는 `closeStream`(`:519`)과 terminal 처리(`:571`)뿐이다.
- `.design-heading`은 위아래 여백 12px를 가진다(`cmd/theora/console/console.css:618`). 그래서 머리 내용을 비우고 `:empty`로만 숨기면, 답을 받는 동안 hidden 버튼 때문에 빈 띠가 그려진다.

1-5. 비서 대화 머리 스타일과 헤더 줄바꿈 문제가 있다.
- `console.css:484`의 `.assistant-layout .design-heading h2` 선택자와 `:500` 규칙은 1-1을 고치면 쓰이지 않는다.
- `#page-summary`는 `white-space:normal`이다(`console.css:389`). 그래서 긴 비서 요약이 헤더를 두 줄로 만들 수 있다.
- 헤더는 한 줄이어야 한다(`docs/core/ui-design-standard.md:171`, `docs/core/design/18-console.md:60`).

1-6. 테스트가 대화 머리의 이름을 요구한다.
- `cmd/theora/console_assistant_settings_test.mjs:133`이 `.design-heading h2`에 이름·사진이 있다고 단언한다.
- 이 파일은 `runAssistantSettingsDOM`(`cmd/theora/console_assistant_settings_contract_test.go:157-178`)이 실행한다. 그 함수는 `caseConsoleAssistantSettingsInitialOffDOM`(`:133-134`)을 거쳐 `TestConsoleAssistant/ConsoleAssistantSettingsInitialOffDOM`(`cmd/theora/contracts_test.go:43,48`)에서 불린다.

1-7. 현행 설계 문서가 대화 제목에도 이름을 쓴다고 적는다. `docs/core/design/20-design-chat.md:158`(DESIGN §20.9)의 "화면 제목·대화 제목·답 머리에 쓴다"이다.

재사용(관찰):
- 헤더 넘침 접기는 `fitToolbar`가 맡는다. `console.js:345-363`에서 `#page-summary`를 `⋯` 메뉴로 옮긴다(`:354`).
- `#filters` 안의 내용·hidden 변화는 `console.js:368`이 다시 맞춘다.
- `body.dataset.screen`은 `console.js:213`에서 정해진다.
- `docs/core/design/18-console.md:60`의 "오른쪽은 상태 요약"과 `:203`의 "비서 화면 제목과 답 머리(28px)"는 이 변경 뒤에도 맞으므로 고치지 않는다.

## 2. 화면 변경

- `thread()`의 반환값:
  - 비서일 때는 대화 머리 HTML을 빈 문자열로 둔다. 누적 사용량 글 `누적 사용량 · ${tokens(c)}`는 따로 돌려준다.
  - 설계 대화일 때는 지금과 같은 `<h2>` + `.design-chat-stats`이다.
- 헤더 요약 갱신(비서 화면, 1-3):
  - `#page-summary` 안에 `#design-context`가 없으면, 즉 처음이거나 화면을 옮겨 비워졌으면, 전체를 `<span class="assistant-usage">누적 사용량 · …</span><span id="design-context"></span>`로 쓴다.
  - 이미 있으면 `.assistant-usage`의 글이 다를 때만 그 글을 바꾸고 `#design-context`는 건드리지 않는다.
  - `designHTML` 캐시는 쓰지 않는다. `paintContext`는 지금처럼 `#design-context`를 찾아 채운다.
- 화면 전환: `console.js`가 `#page-summary`를 `projects`·`usage`·`assistant` 화면에서 보인다. 다른 화면으로 가면 기존 `:222`가 비운다.
- 빈 대화 머리 숨김(1-4):
  - 비서 화면의 `.design-heading` 요소는 남겨 `새 응답으로 이동`의 자리로 쓴다.
  - 숨기지 않은 자식이 하나도 없으면 `.assistant-layout .design-heading:not(:has(> :not([hidden]))){display:none}`으로 숨긴다. 버튼이 붙어도 hidden이면 띠가 없다. 버튼이 보일 때만 머리가 나타난다.
  - 버튼의 붙임·hidden·제거 로직(`design.js:538-571`)은 바꾸지 않는다.
- CSS:
  - 1-5의 비서 대화 머리 `h2` 선택자·규칙을 지운다.
  - 비서 화면 헤더 요약에만 `body[data-screen=assistant] #toolbar-right>#page-summary{white-space:nowrap}`을 둔다. 넘치면 기존 `fitToolbar`가 `⋯` 메뉴로 접는다. 메뉴 안 줄바꿈은 `console.css:836` 그대로다.
  - 프로젝트·사용량 화면의 요약 스타일은 바꾸지 않는다.
- 외형은 [UI 디자인 기준](../../docs/core/ui-design-standard.md)의 헤더(한 줄, 오른쪽 상태 요약 12px muted)를 따른다. 화면 이름은 헤더 제목과 답 머리에 남으므로 사라지지 않는다.

## 3. 현행 문서

DESIGN §20.9(`docs/core/design/20-design-chat.md`)의 비서 화면 문장을 제자리에서 고친다. 새 문장은 다음 내용을 담는다.
- 이름·사진은 화면 제목·답 머리에 쓴다.
- 대화 누적 사용량과 컨텍스트 표시는 헤더 오른쪽 상태 요약에 둔다.
- 대화 머리 줄은 두지 않고 `새 응답으로 이동`이 보일 때만 그 자리를 보인다.
- 설계 대화는 대화 머리에 제목과 누적 사용량을 둔다.

## 4. 하지 않는 것

- 헤더 제목·답 머리의 이름·사진 표시와 크기는 바꾸지 않는다.
- 설계 대화 화면의 대화 머리(제목·등록 표시·누적 사용량)는 바꾸지 않는다.
- 누적 사용량·컨텍스트 글의 문구와 계산(`tokens`, `paintContext`, DESIGN §20.9 사용량 문단)은 바꾸지 않는다.
- `새 응답으로 이동` 버튼의 표시 조건과 동작은 바꾸지 않는다.
- 프로젝트·사용량 화면의 헤더 요약은 바꾸지 않는다.
- 비서 단일 세션이 길어질 때의 컨텍스트 관리(다른 제품 사례 조사 포함)는 다루지 않는다. 별도 대화에서 다룬다.

## 5. Task

1. **`header-merge` — 비서 대화 머리를 헤더로 옮긴다** (약 35줄) — §2, §3. 부족한 것: 1-1, 1-2, 1-3, 1-4, 1-5, 1-6, 1-7. 완료 조건 테스트: `TestConsoleAssistant/ConsoleAssistantSettingsInitialOffDOM`(실행 파일 `console_assistant_settings_test.mjs`)이 비서 화면에서 다음을 단언한다. `#title`·`.assistant-answer-heading`은 저장 이름·사진(alt=이름, src `/api/assistant/avatar?v=`)을 보인다. `.design-heading` 안에는 `h2`·`img`·`.design-chat-stats`가 없다. `#page-summary`는 hidden이 아니고, 글이 `누적 사용량`으로 시작하며, `#design-context`를 담는다. `/settings/assistant`로 옮기면 `#page-summary`가 hidden이고 빈다. 다시 비서 화면으로 오면 요약이 다시 채워진다(비어 있으면 실패). 기존 `TestUILifecycle/restartBrowser`(`console_restart_test.mjs:120`, 설계 대화 제목)와 `TestConsoleNavigation/navigationBrowser`(`console_toolbar_test.mjs:67-77`, 프로젝트·사용량 요약) 단언은 바꾸지 않고 통과한다. 변경 허용 경로: cmd/theora/console/design.js, cmd/theora/console/console.js, cmd/theora/console/console.css, cmd/theora/console_assistant_settings_test.mjs, docs/core/design/20-design-chat.md. touches: cmd/theora/console/design.js, cmd/theora/console/console.js, cmd/theora/console/console.css, docs/core/design/20-design-chat.md. deps: 없음.

brief — 왜: 비서 화면에서 헤더 바로 아래 대화 머리 줄이 이름·사진을 한 번 더 그린다. 누적 사용량도 헤더 정보와 따로 떨어져 있다. 무엇을: 비서 화면에서는 대화 머리 줄을 없앤다. 이름은 헤더 제목과 답 머리에, 누적 사용량·컨텍스트는 헤더 오른쪽 상태 요약에 둔다. 어떻게: `thread()`의 비서 분기를 바꿔 누적 사용량 글을 기존 `#page-summary`에 넣는다. 비워졌으면 전체를 쓰고, 아니면 사용량 글만 바꾼다. 화면 전환의 표시 목록에 `assistant`를 더하고, 기존 `fitToolbar` 접기와 `paintContext`를 그대로 쓴다. 대화 머리는 보이는 자식이 없을 때 CSS로 숨긴다. 기존 `console_assistant_settings_test.mjs` 단언과 DESIGN §20.9 문장은 제자리에서 고친다.
