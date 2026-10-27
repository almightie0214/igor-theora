---
description: 설계 대화 입력부의 현재 구성(PC 한 상자·전송 자리 도넛 게이지·고정 설정과 오른쪽 모델 목록, 비PC 모델 버튼 게이지·휴대폰 패널), 열기·포커스·스크롤 유지 규칙
---

# 대화 입력부와 모델 선택

정본은 `docs/core/design/20-design-chat.md` §20.9(배치는 `docs/core/design/18-console.md` §18.4), 모양은 `docs/core/ui-design-standard.md` §5.7–§5.10이다. 코드는 `cmd/theora/console/design.js.d/`(`00-templates.js` 템플릿, `24-models.js` 모델 목록·저장·모드 전환, `12-panels.js` 컨텍스트 표시, `14-draw.js` 프로젝트 선택기, `30-send.js` 보내기/중지)와 `console.css.d/38-design.css`·`18-settings-menus.css`, 오른쪽 배치 함수 `views.js.d/10-shell.js`의 `placeSurface`다. 대화 자체의 흐름은 [[design-chat]], 말풍선·대기 글·목록 행은 [[console-chat-thread]]를 본다. 목표와 착륙 뒤 확인 계획은 `docs/design/compact-chat-input.md`에 있고, 이 위키는 실제 브라우저 관찰을 하지 않았다.

## 두 모드

`compact-chat-input` Goal이 입력부를 PC 모드와 그 밖의 모드로 갈랐다. **PC 모드**는 창 폭 689px 이상이고 터치 배치(`hover: none` 또는 `pointer: coarse`)가 아닌 경우다. CSS는 `38-design.css`의 `@media (width >= 689px) and (not (hover: none)) and (not (pointer: coarse))` 블록이, JS는 `24-models.js`의 `modelPC()`가 같은 조건을 판정한다. PC가 아니면 옛 배치(상자 밖 첨부·전송, 별도 프로젝트 줄, 모델 버튼 둘레 게이지, 단일 모델 표면)가 그대로다. 모드 경계를 넘어도 저장·탐색·작성값 초기화는 없고, 입력 DOM을 다시 만들지도 않는다.

## 입력 DOM과 PC 한 상자

`00-templates.js`의 `composer()`가 DOM을 만든다. 순서는 첨부 미리보기 `#design-files`, 한 줄 `.design-compose-row`(첨부 `#design-attach` → `.design-compose`{수정 닫기 `#design-edit-cancel`, textarea `#design-text`, 모델 트리거 `#design-model`} → 동작 자리 `#design-action`)이고 그 아래 모델 설정 `#design-model-menu`와 오류·안내 줄이다. `#design-project-line`은 비어 있다가 새 대화에서만 `14-draw.js`의 `bindProject`가 프로젝트 선택기(`#design-project`)를 붙이며 기존 대화에는 없다. 프로젝트의 출처·기본 선택·첫 전송 검증은 이 Goal 전후로 같다.

PC 블록은 `.design-input`을 grid로 바꾼다. 좌우 padding이 `max(var(--chat-pad), (100% - 880px)/2)`라 입력부가 최대 880px로 가운데 선다(답 열·말풍선 폭은 그대로). `.design-input::before`가 8px 모서리 입력 테두리 상자(포커스 시 강조 테두리)를 그리고 프로젝트 줄(grid 1열)과 `.design-compose-row`(2열)가 그 안에 놓이므로 프로젝트 버튼→첨부→textarea→모델 트리거→동작 자리 순서가 한 상자다. 여러 줄에서는 `align-items:flex-end`로 버튼이 맨 아래 줄에 선다. 첨부 미리보기·모델 안내·오류는 같은 작성 폭을 grid 행으로 공유한다.

### 좁은 칸에서는 프로젝트가 먼저 줄어든다 (L14544.0)

처음 구현은 작성 열의 최소 폭을 0으로 두고 프로젝트 열을 `auto`로 두어, 긴 프로젝트 이름이 작성 공간을 소진했다. 현재 `.design-input`의 `--entry-min`(첨부·수정 제어·모델·동작 자리 등 고정 요소와 간격, textarea 최소 몫의 합)이 작성 열의 `minmax(min(100%, var(--entry-min)), 1fr)` 하한이 되고, 프로젝트 열은 `minmax(0, auto)`라서 폭이 모자라면 프로젝트(`#design-project`의 말줄임)와 모델 트리거가 먼저 줄어든다. 자료는 시각 배치를 실측하지 않았다고 적는다.

## 전송 자리 도넛 게이지

PC에서는 맨 오른쪽 36×36 `#design-action` 하나가 컨텍스트 도넛의 소유자다(`#design-action::before`의 `conic-gradient` 고리, 두께 2px, `pointer-events:none`). 비PC에서는 `#design-action`이 `display:contents`라서 고리가 옛 `#design-model::before`로 남는다. PC에서는 `#design-model::before`를 `display:none`으로 끈다.

- `12-panels.js`의 `paintContext`는 한 계산(마지막 완료 요청의 사용량/창, 선택 모델과 측정 모델 불일치, 미측정·창 미확인, 0–100으로 자른 채움과 자르지 않은 비율 글자, `V.quotaTone`의 75%·90% class)을 모델 버튼, `#design-action`(class, `data-used`, `--used`, title), 읽기 노드 `#design-context-read`, 설정의 `.design-menu-context`에 같은 값으로 쓴다. 값이 같으면 속성·텍스트를 다시 쓰지 않는다. 새 측정이나 서버 필드는 없다.
- `30-send.js`의 `paintSend`는 보내기·중지 중 하나만 보이게 하고 `aria-label`·`disabled`·`aria-busy`를 소유한다. 정리 중 spinner로 바뀌어도 고리는 wrapper에 있어 사라지지 않는다. 두 동작이 모두 숨은 유휴 입력에서도 자리는 수동적인 고리로 남으며 빈 입력 전송이나 가짜 활성 버튼을 만들지 않는다.
- 읽기 경로 `#design-context-read`(`tabindex=0`)는 PC에서만 보이는 자리 안 투명 노드다. 보내기·중지의 `aria-describedby`가 이 노드를 가리키므로 `paintSend`(이름)와 `paintContext`(값·출처)가 서로의 이름을 덮지 않는다. 보내기가 비활성이거나 결정 카드 잠금 중에도 포커스해서 읽을 수 있다.
- 접근 이름 `모델 <provider/model> · 추론 <강도> · 컨텍스트 <값>[ · <비율>]`은 모델 버튼에 계속 담는다.

## 고정 설정 표면과 오른쪽 모델 목록

PC에서 `#design-model`을 누르면 `#design-model-menu`(native `popover=auto`)가 **설정 표면**으로 열린다. 표시 제목과 닫기 ×는 없고 접근 이름만 있다. 위쪽 `.design-model-heading`은 강도 이름 `#design-effort-name`(14px·600)과 모델명 버튼 `#design-model-name`(15px·500, 한 줄 말줄임)이며, 그 아래 실제 지원 단계 수만큼 점을 그리는 추론 슬라이더 `#design-reasoning`, 한 줄 컨텍스트 `.design-menu-context`가 온다. 빠른 모드 `#design-fast`는 24px 번개 아이콘 하나의 토글로 두 줄 높이에 세로 가운데이고, 가로는 `paintEffort`가 설정하는 `--fast-at`(= 지원 단계 n≥2면 `1/(2(n−1))`, 아니면 0)로 첫·둘째 점 중간에 맞춘다. 추가 사용량 설명은 보이는 줄 없이 title과 접근 설명에만 있다. 최초 포커스는 슬라이더이고 미지원이면 모델명이다.

모델명 `#design-model-name`을 누를 때만 **오른쪽 목록** `#design-model-side`가 열린다. 같은 menu DOM 안에 있지만 `popover=manual`이고 `data-place="right"`다(288px 폭·최대 280px, 검색칸 고정, 결과 `#design-model-list`만 스크롤, 제공자 머리는 `18-settings-menus.css`의 기존 `menu-head` 배경 띠 재사용). 새 번역 키와 서버 변경은 없고 모델 후보·정렬·체크·빈 결과 문구는 기존 `paintModelList`다.

### 설정이 움직이지 않는 이유

- 배치 소유는 `views.js.d/10-shell.js`의 `placeSurface`에 좁게 더한 두 갈래다. `data-place="right"`면 열 때 opener 오른쪽 변+8px, 자기 높이만 가시 영역에 제한한다. 설정 `#design-model-menu`는 `data-reserve="296"`으로 최초 배치부터 오른쪽 목록 몫의 가로 공간을 예약하고, 위/아래 판정은 설정 자신의 높이로만 한다. 목록 열기·닫기·검색·저장 응답은 설정을 다시 배치하지 않고, 실제 viewport 변화(셸의 `surfaceAnchor` 재배치)만 두 표면을 다시 맞춘다. 일반 위/아래 메뉴·dialog·터치 dock의 결과는 바뀌지 않는다.
- 열기·닫기·모드 전환은 `24-models.js` 한 곳이 소유한다. `modelSide(open, returnFocus)`이 오른쪽 열림/닫힘(검색 초기화·`paintModelList(true)`·검색칸 포커스)을, `syncModelMode()`가 PC↔비PC 전환을, `modelMenu(open)`이 부모 설정을 맡는다. `menu.onbeforetoggle`가 부모가 닫힐 때 목록을 먼저 닫는다.
- 목록은 manual이다: 처음에는 auto popover라서 부모의 강도/Fast를 포인터로 조작하면 자식이 light-dismiss되어 열린 목록·활성 항목·스크롤을 잃었다. 두 표면의 수명을 같은 controller가 소유하게 해 설정 안 누름은 설정을 열어 두고, 두 실제 표면 밖 누름만 양쪽을 닫는다 (L14774.1).
- 보이지 않는 예약 여백은 누름을 가로채지 않는다(예약은 위치 계산의 값이지 표면이 아니다).

### 키보드·포커스

- 목록의 Esc는 목록만 닫고 모델명으로, 설정의 Esc는 양쪽을 닫고 입력 상자의 `#design-model`로 돌아가며 대화의 두 번 Esc 중지로 전파하지 않는다.
- 모델 확정은 `chooseModel`의 기존 한 번 `/design/model` 저장 → 양쪽 닫기 → 입력 상자 트리거 복귀다. 강도·Fast 입력도 같은 직렬 큐(`saveModel`)를 쓰며 열린 상태·검색·활성 항목·스크롤을 유지한다. 열기·검색·닫기·활성 이동만으로는 저장·전송·탐색을 하지 않는다.
- 닫힌 목록·늦은 toggle·다른 대화로 이동한 뒤의 이벤트는 선택이나 포커스 이동을 만들지 않는다(각 핸들러가 현재 `$('…')` 노드와 `sideOpen()`을 확인).

## 모드 전환을 지키는 방법 (L14774.0, L14804.0)

`bindModels`는 대화 이동·새 대화·화면 재진입마다 새 입력 DOM에서 호출되고 `resize`·두 media query 변화에도 `syncModelMode`를 부른다. 이 함수의 규칙은 다음과 같다.

- 모드가 같아도 **새 menu 노드**마다 한 번은 오른쪽 예약과 숨김을 다시 적용한다. `modelModeMenu`에 마지막으로 초기화한 menu를 기억해 비교한다. controller의 모드 값만 비교하던 처음 구현은 대화 DOM을 교체한 뒤 최초 예약을 건너뛰었다.
- 전환 직전의 포커스를 읽어 이어 준다. PC→비PC에서는 목록 안 또는 모델명 포커스는 단일 표면의 검색칸으로, PC 전용 컨텍스트 읽기(`#design-context-read`) 포커스는 같은 값을 접근 이름에 담은 `#design-model`로 간다. 비PC→PC에서 목록 안 포커스는 오른쪽 목록의 검색칸으로 간다. 처음에는 목록 안 포커스만 다뤄 PC 전용 모델명·컨텍스트 읽기가 숨는 순간 포커스를 잃었다.
- 전환은 검색어·작성 선택·작성값을 바꾸지 않고 요청도 보내지 않는다.

## 비PC: 모델 버튼 게이지와 단일 표면

비PC에서는 `#design-model`이 `<모델> · <강도>`를 보이고 둘레 고리가 컨텍스트를 읽는다. 버튼으로 연 `#design-model-menu`는 위에서 아래로 컨텍스트 읽기 블록 → `추론` 슬라이더 → Fast 버튼 → 검색칸 → provider별 모델 목록의 단일 표면이고 `#design-model-side`는 `popover` 속성 없이 같은 표면의 일부로 보인다. 정밀 포인터는 열 때 검색칸에 포커스한다. 위 우선 배치와 검색 결과·후보 갱신 뒤 최종 목록 기준 재배치는 기존 규칙이다.

## 휴대폰 키보드 자리 패널

터치 배치(`(hover: none), (pointer: coarse)`)에서 모델 버튼을 누르면 `24-models.js`의 `modelMenu(true)`가 같은 `#design-model-menu`를 `data-docked`로 연다. 이 동작은 이 Goal이 바꾸지 않았다.

- 높이 `--panel-height`는 textarea 포커스 중 `innerHeight − visualViewport.height`로 잰 직전 키보드 높이(`measureModelKeyboard`, 확대 배율이 1일 때만)이고, 없으면 가시 영역(`--view-height`)의 40%다. 순서는 높이 재기 → textarea blur → 열기이며 검색칸에는 포커스를 주지 않는다.
- 입력 줄이 패널 위에 남도록 `.design-input:has(#design-model-menu[data-docked])`가 `padding-bottom`에 패널 높이를 더한다(`38-design.css`).
- 휴대폰에서 textarea가 blur되면 셸이 아래 내비 `#bottom-tabs`를 `#workspace` 흐름으로 되돌린다. 패널을 viewport 바닥에 두면 입력 줄과 패널 사이에 내비 높이만큼 띠가 생기고 패널이 내비를 덮으므로, `syncDock`/`dockClearance`가 내비의 실제 높이를 `--dock-offset`으로 패널 `bottom`에 더한다. 내비는 셸 이벤트 뒤에 읽어야 해서 `focusin`·`focusout`·`resize`·폭 media 변화 뒤 microtask로 동기화한다. 689px 이상에서 내비는 `display:none`이라 높이 0이다. 셸의 `--view-*`는 바꾸지 않는다 (L14238.0).
- 닫기: textarea `pointerdown`·`focus`는 패널을 닫고 키보드는 브라우저가 올린다. 버튼 재누름·Esc는 닫고 포커스를 버튼에 둔다. 모델을 고르면 저장 뒤 닫고 textarea에 포커스를 주지 않는다. 입력부가 숨는 패널 전환(`paintPanels`의 `modelMenu(false,false)`)에서도 닫힌다. 휴대폰 뒤로 가기로 닫지는 않는다.
- 열려 있는 동안 viewport 변화는 위치만 다시 맞추고 검색어·활성 옵션·작성값을 바꾸지 않는다(docked가 아닌 팝오버에만 `placeSurface`).

## 사용 중 스크롤을 빼앗지 않는다 (리뷰 교훈)

`24-models.js`의 `markModelOption(reveal)`은 활성 옵션 표시와 스크롤을 구분한다. `paintModelList(reveal=false)`가 기본으로 스크롤하지 않으며 `reveal`이 참일 때만 `active.scrollIntoView({block:'nearest'})`를 실행한다. 메뉴 열기·검색·키보드 목록 탐색만 `reveal`을 켠다. 같은 `paintModels`를 쓰는 강도 슬라이더 입력, 저장 응답, 같은 대화 갱신, Fast 경로는 스크롤하지 않고, `paintModelList`는 기존 `scrollTop`을 복원하며 `placeSurface`도 오른쪽 목록의 `[role=listbox]` 스크롤을 보관·복원한다. UI/UX 원칙 11(갱신 중 읽던 위치·조작 맥락 유지)·12(포커스가 항상 보임)와 DESIGN §20.9에 근거한다 ([[review-lessons]]의 L13439.0).

## 검사

동작은 `cmd/theora/console_rows_test.mjs`(ConsoleScreen: 공통 자리의 측정/미측정/창 미확인/경고·위험 값과 같은 값 재그리기, 보내기·중지·정리 중·빈 입력·결정 잠금에도 읽기 값 유지, 강도·Fast payload), `cmd/theora/console_chat_test.mjs`(ConsoleChat: 새 대화 프로젝트 전환의 작성 text·첨부·모델·선택 범위 보존, PC 설정 열기→오른쪽 목록→검색·키보드·위임 클릭 선택→한 번 저장, 목록 Esc·바깥 닫기·빠른 재열림, 강도·Fast 포인터 입력 중 목록 유지, 새 DOM의 최초 예약, 모드 전환 포커스)가 검사한다. 계약 문장은 `docs/core/TESTS.md`의 ConsoleScreen·ConsoleChat 항목이다. 폭·정렬·px·색은 자동 단언하지 않고([[gate-and-quality-rules]]) 설계상 착륙 뒤 캡처 확인의 몫이다. 최근 Goal 목록은 [[recent-goals]]를 본다.
