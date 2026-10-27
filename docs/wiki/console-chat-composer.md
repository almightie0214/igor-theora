---
description: 설계 대화 입력 줄의 현재 구성(모델 버튼 게이지·모델 선택창·휴대폰 키보드 자리 패널), 열기·포커스·스크롤 유지 규칙과 설정 줄이 사라진 경위를 설명한다
---

# 대화 입력부와 모델 선택창

정본은 `docs/core/design/20-design-chat.md` §20.9, 모양은 `docs/core/ui-design-standard.md` §5.7·§5.9다. 코드는 `cmd/theora/console/design.js.d/`(`00-templates.js` 템플릿, `24-models.js` 모델 목록·저장, `12-panels.js`, `14-draw.js`, `30-send.js`)와 `console.css.d/38-design.css`·`18-settings-menus.css`다. 대화 자체의 흐름은 [[design-chat]], 말풍선 본문·대기 글·목록 행은 [[console-chat-thread]]를 본다.

## 현재 구성

입력 줄은 상자 밖 왼쪽 첨부 `plus` 원 버튼, textarea와 **모델 버튼**을 담은 입력 상자, 상자 밖 오른쪽 보내기/중지 버튼이다. `00-templates.js`의 템플릿이 이를 확인해 준다(`design-attach`, `design-text`, `design-model`, `design-send`, `design-stop`). 프로젝트 선택은 새 대화에서만 입력 줄 위의 독립 한 줄(`design-project-line`)이고 기존 대화에는 없다. DESIGN §20.9는 "별도 설정 줄은 두지 않는다"고 적으며, 컨텍스트 값은 모델 버튼 둘레의 게이지와 선택창 읽기 블록(`.design-menu-context`)으로 보인다.

모델 버튼은 `<모델> · <강도>`를 보이고(강도가 비면 모델만) 접근 이름에 모델·추론·컨텍스트 값을 담는다. 버튼으로 연 `#design-model-menu`(native popover)는 위에서 아래로 **컨텍스트 읽기 블록 → `추론` 슬라이더(`#design-reasoning`) → Fast 버튼(`#design-fast`) → 검색칸 → provider별 모델 목록**이다. 터치 배치에서는 같은 popover가 키보드 높이 기준 `data-docked` 패널로 열린다.

## 설정 줄이 없어진 경위

`console-trim`의 `compose-row` Task는 추론 슬라이더를 설정 줄에서 모델 목록 맨 위로 옮기고 설정 줄을 늘 한 줄로 두는 설계였다 (`docs/design/console-trim.md` §5). 뒤의 `chat-bubbles` Goal의 `compose-line` Task가 설정 줄 `#design-tools`·`#design-context`를 없애고 입력 줄을 `[+] [입력 · 모델 버튼] [보내기/중지]`로 바꾸면서 Fast·컨텍스트까지 선택창으로 모았다 (`docs/design/chat-bubbles.md` §8). 그래서 설정 줄의 배치·막대 정렬 규칙은 대체되었고, `console-trim`에서 남은 결과는 "강도를 바꿔도 목록이 열린 채 즉시 저장되고 버튼이 갱신된다", "슬라이더가 선택창에 있다"는 부분이다.

## 모델 버튼 게이지

`12-panels.js`의 `paintContext`가 컨텍스트 값을 모델 버튼의 `data-used`와 `--used`(0–100)로 옮기고 `V.quotaTone`이 정하는 class(75% 이상 경고, 90% 이상 위험)를 붙인다. `38-design.css`의 `#design-model::before`가 `conic-gradient` 고리로 그린다. 측정이 없거나 창 크기를 모르면 채움 0·class 없음이다. 접근 이름은 `모델 <provider/model> · 추론 <강도> · 컨텍스트 <값>[ · <비율>]`이고, 같은 값이면 속성·노드를 다시 쓰지 않아 포커스를 지킨다. 선택창의 `.design-menu-context`에는 값·비율·설명 문장이 같은 계산으로 들어간다.

## 휴대폰 키보드 자리 패널

터치 배치(`(hover: none), (pointer: coarse)`)에서 모델 버튼을 누르면 `24-models.js`의 `modelMenu(true)`가 같은 `#design-model-menu`를 `data-docked`로 연다.

- 높이 `--panel-height`는 textarea 포커스 중 `innerHeight − visualViewport.height`로 잰 직전 키보드 높이(`measureModelKeyboard`, 확대 배율이 1일 때만)이고, 없으면 가시 영역(`--view-height`)의 40%다. 순서는 높이 재기 → textarea blur → 열기이며 검색칸에는 포커스를 주지 않는다.
- 입력 줄이 패널 위에 남도록 `.design-input:has(#design-model-menu[data-docked])`가 `padding-bottom`에 패널 높이를 더한다(`38-design.css`).
- 휴대폰에서 textarea가 blur되면 셸이 아래 내비 `#bottom-tabs`를 `#workspace` 흐름으로 되돌린다. 패널을 viewport 바닥에 두면 입력 줄과 패널 사이에 내비 높이만큼 띠가 생기고 패널이 내비를 덮으므로, `syncDock`/`dockClearance`가 내비의 실제 높이를 `--dock-offset`으로 패널 `bottom`에 더한다. 내비는 셸 이벤트 뒤에 읽어야 해서 `focusin`·`focusout`·`resize`·폭 media 변화 뒤 microtask로 동기화한다. 검색 포커스로 내비가 다시 접히면 여백은 0이고, 689px 이상에서 내비는 `display:none`이라 높이 0이다. 셸의 `--view-*`는 바꾸지 않는다 (L14238.0).
- 닫기: textarea `pointerdown`·`focus`는 패널을 닫고 키보드는 브라우저가 올린다. 버튼 재누름·Esc는 닫고 포커스를 버튼에 둔다. 모델을 고르면 저장 뒤 닫고 textarea에 포커스를 주지 않는다. 입력부가 숨는 패널 전환(`paintPanels`의 `modelMenu(false,false)`)에서도 닫힌다. 휴대폰 뒤로 가기로 닫지는 않는다.
- 열려 있는 동안 viewport 변화는 위치만 다시 맞추고 검색어·활성 옵션·작성값을 바꾸지 않는다(`placeSurface`는 비docked 팝오버에만 호출).

## 열림·포커스 규칙

- 정밀 포인터에서 버튼으로 열면 검색칸에 포커스가 가고 Fast·슬라이더는 Shift+Tab으로 거슬러 닿는다. 검색칸의 Esc와 모델 고르기는 목록을 닫고 포커스를 버튼으로 돌린다. 강도·Fast를 바꾸면 즉시 `/design/model`로 직렬 저장하고 선택창은 열린 채다.
- 열기·닫기·활성 이동만으로는 탐색·전송·모델 저장·작성값 초기화를 하지 않는다.
- 같은 값의 노드는 다시 쓰지 않아 포커스를 지킨다 (컨텍스트 값 갱신 포함).

## 사용 중 스크롤을 빼앗지 않는다 (리뷰 교훈)

`24-models.js`의 `markModelOption(reveal)`은 활성 옵션 표시와 스크롤을 구분한다. `paintModelList(reveal=false)`가 기본으로 스크롤하지 않으며 `reveal`이 참일 때만 `active.scrollIntoView({block:'nearest'})`를 실행한다. 메뉴 열기·검색·키보드 목록 탐색만 `reveal`을 켠다. 같은 `paintModels`를 쓰는 강도 슬라이더 입력, 저장 응답, 같은 대화 갱신, Fast 경로는 스크롤하지 않는다. 이전에는 모든 표시 갱신이 활성 옵션으로 스크롤해 조작 중인 슬라이더를 화면 밖으로 보냈다. UI/UX 원칙 11(갱신 중 읽던 위치·조작 맥락 유지)·12(포커스가 항상 보임)와 DESIGN §20.9의 "열린 모델 메뉴 입력·포커스 유지"에 근거한다 ([[review-lessons]]의 L13439.0).

## 검사

동작은 `console_rows_test.mjs`(ConsoleScreen), `console_chat_test.mjs`(ConsoleChat)가 검사한다: 슬라이더 변경 저장, 버튼 글자 갱신, 목록 열림 유지, 긴 목록에서 End로 마지막 옵션을 드러낸 뒤 슬라이더 입력·지연 저장 응답·대화 재조회 각각의 스크롤·포커스·노드 유지. 폭·정렬·px는 자동 단언하지 않는다 ([[gate-and-quality-rules]]). 최근 레이아웃을 바꾼 Goal의 전체 목록은 [[recent-goals]]를 본다.
