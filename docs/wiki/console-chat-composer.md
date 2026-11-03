---
description: 설계 대화 입력부의 현재 구성(PC 한 상자의 한 줄/본문+조작 줄 두 상태·선 아이콘 전송 자리 도넛 게이지·입력창 위 공통 하단의 280/288 모델 설정과 오른쪽 목록, 비PC 모델 버튼 게이지·휴대폰 패널), 프로젝트 선택기 수명, 포커스·스크롤 유지 규칙
---

# 대화 입력부와 모델 선택

정본은 `docs/core/design/20-design-chat.md` §20.9(배치는 `docs/core/design/18-console.md` §18.4), 모양은 `docs/core/ui-design-standard.md` §5.7–§5.10이다. 코드는 `cmd/theora/console/design.js.d/`(`00-templates.js` 템플릿, `24-models.js` 모델 목록·저장·모드 전환, `12-panels.js` 컨텍스트 표시, `14-draw.js` 프로젝트 선택기, `30-send.js` 보내기/중지)와 `console.css.d/38-design.css`·`18-settings-menus.css`, 오른쪽 배치 함수 `views.js.d/10-shell.js`의 `placeSurface`다. 대화 자체의 흐름은 [[design-chat]], 말풍선·대기 글·목록 행은 [[console-chat-thread]]를 본다. PC 입력부의 구조는 `docs/design/compact-chat-input.md`, 중심 정렬·선 아이콘·모델 패널 외형·공통 하단은 `docs/design/chat-design-align.md`가 정한 목표와 착륙 뒤 확인 계획이다. `docs/design/chat-surface-density.md`(`model-panels`·`compose-footer`)가 모델 패널 폭·머리 띠와 PC 입력의 두 상태를 현재 모양으로 바꾸었고 결과 요약은 [[recent-goals]]에 있다. 이 위키는 실제 브라우저 관찰을 하지 않았고 px·정렬·색은 코드 규칙만 읽었다.

## 입력 표면과 되돌림의 경계

PC와 비PC 모두 `00-templates.js`의 `textarea#design-text`가 실제 입력이며 별도의 PC `contenteditable` 표면이나 선택 offset 변환 계층은 없다. `docs/design/undo-pc-entry.md`는 중단된 UX의 준비 변경도 회수하고 이후에 다시 설계하기로 한 사용자 결정을 담는다. 마지막 줄 분할 같은 새 UX는 구현하지 않으며 기존 두 상태 배치와 후속 제스처를 보존하는 범위다.

`14-draw.js`의 `bindEditor`는 textarea의 `input`·composition과 이미지 paste를 연결한다. `10-compose.js`는 `editor.input.value`를 저장·복원하고 `26-files.js`는 대기 글을 같은 입력으로 불러온다. `30-send.js`의 `send`는 조합 중 요청을 막고 복원·첨부 대기 뒤에도 다시 확인하며 원문을 payload에 담는다. 공백뿐인 값은 첨부가 없으면 전송할 수 없지만, 이 판정과 아래 raw value 기반 배치는 별개다. 전송 중 새 편집이 생기면 이전 요청의 수용이 새 글을 지우지 않도록 변경 세대를 비교한다. 저장과 이탈 보호의 상세는 [[console-pull-refresh]], 제스처 취소 뒤 복원은 [[console-mouse-gestures]]를 본다.

## 두 모드

`compact-chat-input` Goal이 입력부를 PC 모드와 그 밖의 모드로 갈랐다. **PC 모드**는 창 폭 689px 이상이고 터치 배치(`hover: none` 또는 `pointer: coarse`)가 아닌 경우다. CSS는 `38-design.css`의 `@media (width >= 689px) and (not (hover: none)) and (not (pointer: coarse))` 블록이, JS는 `24-models.js`의 `modelPC()`가 같은 조건을 판정한다. PC가 아니면 옛 배치(상자 밖 첨부·전송, 별도 프로젝트 줄, 모델 버튼 둘레 게이지, 단일 모델 표면)가 그대로다. 모드 경계를 넘어도 저장·탐색·작성값 초기화는 없고, 입력 DOM을 다시 만들지도 않는다.

## 입력 DOM과 PC 한 상자

`00-templates.js`의 `composer()`가 DOM을 만든다. 순서는 첨부 미리보기 `#design-files`, 작성 상자 `.design-compose-row`이고 그 아래 모델 설정 `#design-model-menu`와 오류·안내 줄이다. 상자 안에는 프로젝트 줄 `#design-project-line`과 `.design-compose-controls`(첨부 `#design-attach` → `.design-compose`{수정 닫기 `#design-edit-cancel`, textarea `#design-text`, 모델 트리거 `#design-model`} → 동작 자리 `#design-action`)가 있다. `#design-project-line`은 비어 있다가 새 대화에서만 `14-draw.js`의 `bindProject`가 프로젝트 선택기(`#design-project`)를 붙이며 기존 대화에는 없다. 프로젝트의 출처·기본 선택·첫 전송 검증은 이 Goal 전후로 같다.

### 프로젝트 선택기의 수명

`bindProject(root, id, options)`는 선택기를 만들기만 하지 않고 현재 대화 정체성에 맞춰 **생성·갱신·닫기·제거**를 모두 맡는다. `id`가 있거나 후보 프로젝트가 없으면 열린 `#design-project-menu`를 닫고 `#design-project-pick`을 지우고 줄을 `hidden`으로 하며, 포커스가 선택기 안에 있었으면 `editor.input`으로 옮긴다. id 0이고 기존 버튼이 있으면 `paintProject`로 표시만 갱신하고(출처만 바뀐 새 대화에서 작성값과 선택기 유지), 없으면 새로 만든다. 호출 자리는 셋이다: `draw`가 같은 입력 DOM을 유지하는 `sameChat` 경로, 새 DOM을 만든 직후, 그리고 `30-send.js`의 `showAccepted`가 새 대화 첫 전송 수용에서 `navigate`의 `adopt` 콜백으로 `chatID`를 채택하는 즉시(`bindProject(document, chatID, {})`)다. 채택 직후 지우므로 이어지는 상세 조회가 실패해도 기존 대화에 선택기가 남지 않는다. 처음에는 생성 때만 표시 수명을 관리해서, `chatID`를 먼저 바꾼 다음 draw가 `sameChat`으로 판단해 입력 DOM을 유지하면 선택기가 남을 수 있었다는 것이 설계의 진단이다(사용자 화면의 발생 경로는 재현하지 않았다고 설계가 적는다). 이 정리는 저장키·Blob·`request_id`·전송 상태를 바꾸지 않고, 작성값 이동은 기존 `acceptedCompose`(`10-compose.js`)가 소유한다.

### 작성 프레임과 한 줄/본문+조작 줄 두 상태

`38-design.css`의 PC 블록은 `.design-conversation{--compose-width:880px}`를 두고(그 밖의 폭은 `100%`) `.design-input`의 첨부 미리보기·`.design-compose-row`·모델 안내·오류가 `width:min(100%,var(--compose-width));margin-inline:auto`로 같은 작성 프레임을 쓴다. 승인·결정 카드도 같은 변수를 읽으므로 입력과 카드의 양 끝이 맞는다([[console-chat-thread]]의 "결정·승인 카드와 작성 프레임"). `#design-thread`와 `.design-input`은 둘 다 `scrollbar-gutter:stable`이라 본문 스크롤바 자리가 양쪽에 같게 예약된다.

`.design-compose-row`는 8px 모서리 테두리·배경을 가진 grid 상자다. `.design-compose-controls`와 `.design-compose`가 PC에서 `display:contents`라 프로젝트 줄·첨부·수정 닫기·textarea·모델 트리거·동작 자리가 모두 이 grid의 직접 칸이 된다. 열은 `minmax(0,auto) auto auto minmax(28px,1fr) minmax(0,auto) 36px`이고 상자의 focus-within 강조 테두리는 없다.

- **빈 값**: textarea의 raw value가 빈 문자열이면 모든 칸이 1행이다(`#design-text`는 `grid-area:1/4`). 한 줄의 중심은 36px 동작 자리 하나이며 `#design-text`는 `min-height:36px`, 28px 제어(`#design-attach`·`#design-edit-cancel`·`#design-model`)는 `margin-bottom:4px`로 맞춘다. 글 없이 첨부만 있어도 이 상태다.
- **비어 있지 않은 값**: `24-models.js`의 `resizeText`가 `input.value!==''`일 때 `.design-compose-row`에 `data-writing` 속성을 켠다(공백·줄바꿈만 있어도 켜지고 포커스·전송 가능 여부와 무관하다). 그러면 `#design-text`가 `grid-area:1/1/2/-1`로 윗행 전폭을 쓰고 프로젝트 줄·첨부·수정 닫기·모델·동작 자리는 2행으로 내려가 왼쪽에 프로젝트·첨부·수정 닫기, 오른쪽에 모델·전송/중지가 놓인다. 버튼이 본문 폭을 예약하지 않게 하려는 구분이다.
- **같은 DOM**: 전환은 속성 하나라 textarea·파일 입력·버튼의 DOM과 id가 그대로이며 글·선택 범위·IME·Blob·모델·저장키·`request_id`를 바꾸거나 POST·줄바꿈을 만들지 않는다. `resizeText`는 입력, composition 종료(`14-draw.js`), 작성값·거절 복원, 대기 수정, 전송 뒤 비움이 이미 부르는 함수라 새 호출 자리는 없다. `changeReading` 안에서 속성과 높이를 갱신하므로 읽던 위치 보존 경계 안이다.

`.design-compose-row`는 모델 패널 배치의 기준이기도 하다. 본문이 전폭 윗행으로 늘어도 패널은 조작 줄이 아니라 상자 전체의 윗선 위에 놓인다("설정이 움직이지 않는 이유"). 이 값들은 `38-design.css`·`24-models.js`에서 읽은 규칙이며 렌더 결과는 확인하지 못했다.

### 포커스 강조 예외

PC 입력부는 사용자 결정에 따라 입력부 버튼·컨텍스트 읽기·모델 설정·오른쪽 목록(검색칸 포함)에 별도의 키보드 포커스 강조 outline/링을 두지 않는다(`38-design.css`의 `.design-input :is(#design-project,…,#design-context-read):focus-visible{outline:none}`, `#design-model-menu :is(button,input):focus-visible`, `#design-model-search:focus`). Tab·Enter·Esc·화살표, 접근 이름, 포커스 이동·복귀는 그대로이며 비PC와 다른 화면의 포커스 스타일은 바뀌지 않았다. UI 표준과 UI/UX 원칙 12는 이 좁은 예외를 명시한다.

### 좁은 칸에서는 프로젝트가 먼저 줄어든다 (L14544.0)

처음 구현은 작성 열의 최소 폭을 0으로 두고 프로젝트 열을 `auto`로 두어, 긴 프로젝트 이름이 작성 공간을 소진했다는 것이 교훈이다. 이후 입력부가 두 상태 grid로 바뀌면서 그때의 `--entry-min` 변수는 코드에 없다. 지금은 작성 열이 `minmax(28px,1fr)`로 최소 28px를 보장하고 프로젝트 열은 `minmax(0,auto)`(프로젝트 줄 최대 180px, `#design-project`는 말줄임), 모델 트리거는 `min-width:0;max-width:180px`라서 폭이 모자라면 프로젝트와 모델 트리거가 먼저 줄어든다. 자료는 시각 배치를 실측하지 않았다고 적는다.

## 전송 자리 도넛 게이지

PC에서는 맨 오른쪽 36×36 `#design-action` 하나가 컨텍스트 도넛의 소유자다(`#design-action::before`의 `conic-gradient` 고리, 두께 2px, `pointer-events:none`). 비PC에서는 `#design-action`이 `display:contents`라서 고리가 옛 `#design-model::before`로 남는다. PC에서는 `#design-model::before`를 `display:none`으로 끈다.

- `12-panels.js`의 `paintContext`는 한 계산(마지막 완료 요청의 사용량/창, 선택 모델과 측정 모델 불일치, 미측정·창 미확인, 0–100으로 자른 채움과 자르지 않은 비율 글자, `V.quotaTone`의 75%·90% class)을 모델 버튼, `#design-action`(class, `data-used`, `--used`, title), 읽기 노드 `#design-context-read`, 설정의 `.design-menu-context`에 같은 값으로 쓴다. 값이 같으면 속성·텍스트를 다시 쓰지 않는다. 새 측정이나 서버 필드는 없다.
- `30-send.js`의 `paintSend`는 보내기·중지 중 하나만 보이게 하고 `aria-label`·`disabled`·`aria-busy`를 소유한다. 정리 중 spinner로 바뀌어도 고리는 wrapper에 있어 사라지지 않는다. 보내기는 `V.icons.arrowUp`(위 화살표, `04-icons.js`에 이 입력 전용으로 추가), 중지는 기존 `V.icons.square`(속이 빈 사각형 선 아이콘)이고 둘 다 `chat-action-icon` class다. 공용 `send` 아이콘은 그대로 두었다. `46-controls.css`의 `.chat-action-icon.icon-btn(:hover)`가 배경을 `transparent`로, 글자색을 `--p-chat-action-icon`(`01-parts.css`에서 `--accent-text`에 연결, 테마 편집기에서 바꿀 수 있는 부분 토큰)으로 고정한다. 템플릿의 `btn-accent`와 중지 `rect`의 fill 지정을 지운 것이 원인 수정이며, 앞쪽 CSS만 고치면 뒤의 최종 규칙이 다시 채운다는 점이 이 Goal의 진단이다. 그래서 컨텍스트 고리가 이 자리의 유일한 원형 테두리다. 선 두께는 코드에서 1.5(`arrowUp` 인자와 `.chat-action-icon svg{stroke-width:1.5}`)이고 UI 표준 문장은 1px이라고 적어 서로 다르다. 코드가 맞다. 두 동작이 모두 숨은 유휴 입력에서도 자리는 수동적인 고리로 남으며 빈 입력 전송이나 가짜 활성 버튼을 만들지 않는다.
- 읽기 경로 `#design-context-read`(`tabindex=0`)는 PC에서만 보이는 자리 안 투명 노드다. 보내기·중지의 `aria-describedby`가 이 노드를 가리키므로 `paintSend`(이름)와 `paintContext`(값·출처)가 서로의 이름을 덮지 않는다. 보내기가 비활성이거나 결정 카드 잠금 중에도 포커스해서 읽을 수 있다.
- 접근 이름 `모델 <provider/model> · 추론 <강도> · 컨텍스트 <값>[ · <비율>]`은 모델 버튼에 계속 담는다.

## 고정 설정 표면과 오른쪽 모델 목록

PC에서 `#design-model`을 누르면 `#design-model-menu`(native `popover=auto`)가 **설정 표면**으로 열린다. 표시 제목과 닫기 ×는 없고 접근 이름만 있다. 위쪽 `.design-model-heading`은 강도 이름 `#design-effort-name`(14px·600)과 모델명 버튼 `#design-model-name`(15px·500, 한 줄 말줄임)이며, 그 아래 실제 지원 단계 수만큼 점을 그리는 추론 슬라이더 `#design-reasoning`, 한 줄 컨텍스트 `.design-menu-context`가 온다. 빠른 모드 `#design-fast`는 24px 번개 아이콘 하나의 토글로 grid 첫 열(36px)에서 강도·모델명 두 줄의 세로 중심에 놓인다. 가로 위치를 슬라이더 점에 맞추던 `--fast-at` 계산은 현재 코드에 없다. 추가 사용량 설명은 보이는 줄 없이 title과 접근 설명에만 있다. 최초 포커스는 슬라이더이고 미지원이면 모델명이다.

모델명 `#design-model-name`을 누를 때만 **오른쪽 목록** `#design-model-side`가 열린다. 같은 menu DOM 안에 있지만 `popover=manual`이고 `data-place="right"`다(검색줄 고정, 결과 `#design-model-list`만 스크롤). 새 번역 키와 서버 변경은 없고 모델 후보·정렬·빈 결과 문구는 기존 `paintModelList`다.

### PC 모델 표면의 외형

기준 폭은 설정 280px·목록 288px, 간격 12px, 목록 최대 높이 348px이다(`chat-surface-density`가 사용자가 맞춘 시안 값으로 정한 것이며 측정한 최적값이 아니다. 코드는 `10-shell.js` `placeSurface`의 상수 280·288과 `38-design.css`의 `max-height:min(348px,…)`에 있다). 공용·비PC 메뉴의 외형(왼쪽 체크, 24px `menu-head`, 28px `--menu-item-height`)은 `18-settings-menus.css`에 그대로 두고 `38-design.css`의 PC 미디어 블록에서만 덮는다. 역할 slider와 언어 파일, 모델 후보 규칙은 건드리지 않았다.

- **헤더**: `#design-model-menu`는 `36px minmax(0,1fr) 36px` 3열 grid다. `.design-model-heading`이 가운데 열(`grid-area:1/2`)에서 강도 이름(첫 글자만 `::first-letter`로 대문자, 실제 effort id는 그대로)과 모델명을 가운데 정렬한 두 줄로 두고, Fast 번개 `#design-fast`는 첫 열에서 두 줄의 세로 중심에 놓인다. 좌우 열 폭이 같아 Fast가 미지원으로 `hidden`이어도 이름의 중심이 변하지 않으며 아이콘별 translate 보정과 `:has()` 열 이동은 없다.
- **추론 슬라이더**: `#design-reasoning`의 배경이 점 무늬(단계 점)와 연속 채움 트랙을 함께 그린다. 채움 길이는 `--at`, 단계 간격은 `--gaps`로 정해지며 `V.effortTrack`(range와 실제 지원 단계)이 이 변수를 쓴다. 손잡이는 바탕색 안쪽에 accent 테두리의 원이다. 단계 수를 하드코딩하지 않으며 `max="0"`이면 점 반복을 끈다.
- **컨텍스트**: `.design-menu-context`가 위 구분선(`border-top`) 아래에서 라벨을 왼쪽, 값·비율을 오른쪽(`.context-value{margin-left:auto}`)에 둔다. 긴 설명 `.context-note`는 시각적으로 숨긴 채 접근 설명으로 남는다.
- **검색줄**: PC에서만 `syncModelMode`가 `#design-model-search`에 `t('모델 검색')` placeholder를 달고(비PC는 제거), `paintModelList`가 현재 검색에 일치해 렌더하는 후보 수를 `#design-model-count`에 `t('{0}개', n)`로 쓴다. 0개도 표시한다. 개수는 검색칸 오른쪽에 겹쳐 놓이고 `pointer-events:none`이다. 검색줄은 `flex:none`이라 스크롤하지 않고 `#design-model-list`만 스크롤한다.
- **목록 행**: 제공자 머리 `.menu-head`는 `#design-model-side`에서 최소 높이 32px(`--menu-head-height`)의 sticky 띠이고 배경은 `--p-menu-head-bg`(`01-parts.css`에서 `--bg-sub`에 연결)로 옅은 중립색이며 보조 글자·600 굵기다. 불투명 배경이라 스크롤 중 아래 행을 가리고, `#design-model-list`의 `scroll-padding-top`이 같은 변수라 키보드 탐색 대상이 머리에 가리지 않는다. 머리 높이는 `min-height`라 글자 확대 때 늘어난다. 모델 행은 공용 `--menu-item-height` 28px를 그대로 쓴다. 저장된 선택(`aria-selected=true`)은 `--p-chat-model-on-bg`(기본 `--accent-soft`) 틴트와 보통 굵기 모델명이고, `.menu-check`에 `order:1`을 주어 체크가 오른쪽에 온다. 활성 탐색(`.active`)은 선택 틴트에 hover 색을 섞어 선택과 구별한다. 전에는 머리 배경을 팝오버 색으로 덮어 띠가 없었다.

#### 개수가 검색칸 배경에 가려지던 문제 (L15215.0)

공용 `.menu-search`(`18-settings-menus.css`)는 `position:sticky;z-index:2;background:var(--p-popover-bg)`다. 오른쪽 목록 안에서는 이 규칙이 flex 항목의 static 위치에서도 쌓임 순서를 만들어 검색칸 배경이 같은 칸에 겹쳐 놓인 개수 글자 위로 그려졌다. 소유 규칙인 `38-design.css`가 `#design-model-side .menu-search{position:static;z-index:auto}`로 입력의 쌓임을 되돌리고 `#design-model-count`에 `z-index:1`을 명시한다. `.menu-search`의 다른 사용처는 겹친 개수 표시를 쓰지 않아 공용·비PC 규칙은 그대로다. 자료에 따르면 같은 tree의 TestConsoleChat·TestConsoleScreen·TestConsoleTheme은 통과했고 실제 브라우저 외형은 착륙 뒤 관찰로 남는다 ([[review-lessons]]).

### 설정이 움직이지 않는 이유

- 배치 소유는 `views.js.d/10-shell.js`의 `placeSurface`의 대화 PC 분기 하나다. `#design-model-menu`는 `data-reserve` 속성을 가진 설정이고 오른쪽 목록은 `data-place="right"`라서, 어느 쪽을 배치하든 `menu`(설정)를 구해 그 `closest('.design-input')`의 `.design-compose-row`를 **같은 입력 상자**로 삼는다. 목록 쪽 호출이 `placeSurface(side, menu)`처럼 opener로 설정을 넘기는 이유다. 다른 대화의 입력이나 표면 순회 순서에 기대지 않으므로 `console.js.d/20-viewport.js`의 `viewportFit`이 열린 `[popover]`를 `surfaceAnchor`로 재배치해도 같은 기준이 나온다.
- **공통 하단**: `end = min(bottom, row.top − 8)`이다(`bottom`은 셸 가시 하단에서 안전 영역과 8을 뺀 `edge`이고, 모델 표면 호출은 `before`를 넘기지 않는다). `row`는 `.design-compose-row`, 곧 두 상태에서 모두 전폭 본문을 포함한 작성 상자 전체라서 글을 쓰면 상자가 커져도 패널이 본문을 가리지 않는다. 두 표면 모두 `--surface-room = end − 안전 영역 상단`으로 높이를 제한(CSS의 `max-height`가 읽는다)한 뒤 최종 `getBoundingClientRect().height`를 재어 `top = end − height`에 둔다. 그래서 검색 결과가 줄거나 0개가 되어도 목록은 자기 윗선만 바꾸고 하단은 설정과 같다. 짧은 화면에서는 각 표면이 내부에서 스크롤한다.
- **좌우 예약**: `scale = min(1, (가시 폭 − 12)/(280+288))`로 두 폭을 같은 비율로 줄여 `--model-surface-width`에 쓴다. 설정의 왼쪽은 `#design-model` 트리거 오른쪽 변에서 설정 폭을 뺀 값이고 두 패널 합계가 가시 폭 안에 들도록 clamp하며, 목록은 설정 왼쪽 + 설정 폭 + 12다. 목록이 닫혀 있어도 설정이 처음부터 합계 폭을 기준으로 놓이므로 목록 열기·닫기·검색·저장 응답이 설정을 다시 배치하지 않는다.
- 일반 위/아래 메뉴·dialog·터치 dock 분기는 `else` 쪽에 그대로 남는다. 비PC 단일 모델 표면도 같다. 측정 전후의 `scrollTop`과 오른쪽 목록의 `[role=listbox]` 스크롤은 `placeSurface`가 보관·복원한다. 새 범용 배치 체계나 타이머·ResizeObserver는 없다.
- 이 기하는 코드에서 읽은 규칙이며 실제 입력 상자와의 간격·겹침은 설계상 착륙 뒤 캡처·요소 경계 측정으로 확인할 일이다. 테스트는 기하 수치를 단언하지 않는다.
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

동작은 `cmd/theora/console/console_rows_test.mjs`(ConsoleScreen: 공통 자리의 측정/미측정/창 미확인/경고·위험 값과 같은 값 재그리기, 보내기·중지·정리 중·빈 입력·결정 잠금에도 읽기 값 유지, 강도·Fast payload), `cmd/theora/console/console_chat_test.mjs`(ConsoleChat: 새 대화 프로젝트 전환의 작성 text·첨부·모델·선택 범위 보존, 첫 전송 수용의 `adopt` 직후와 같은 DOM draw·후보 없음 뒤 프로젝트 선택기·빈 줄 제거 및 열린 선택창 닫기, 상세 조회 실패에도 선택기 없음, 이탈 뒤 늦은 수용은 현재 화면 불변, 모델 목록의 검색·빈 결과·후보 갱신에서 `#design-model-count`가 렌더된 옵션 수와 같고 placeholder가 `모델 검색`임, PC 설정 열기→오른쪽 목록→검색·키보드·위임 클릭 선택→한 번 저장, 목록 Esc·바깥 닫기·빠른 재열림, 강도·Fast 포인터 입력 중 목록 유지, 새 DOM의 최초 예약, 모드 전환 포커스)가 검사한다. 계약 문장은 `docs/core/TESTS.md`의 ConsoleScreen·ConsoleChat 항목이다. `console_chat_test.mjs`의 ChatDOM 사례는 공백·끝 개행·Unicode의 저장과 payload, 거절 복원, 폭·터치 전환 중 조합과 역방향 선택, 대기 수정, 결정 카드 잠금과 이미지 paste, 같은 textarea의 입력·복원 및 전송을 검사한다. `cmd/theora/console/console_mouse_gestures_test.mjs`는 reload 취소 뒤 원래 textarea의 포커스와 선택 방향을 검사한다. 이 위키 작업에서 테스트는 실행하지 않았다. `cmd/theora/console/console_theme_test.mjs`는 대화 동작 아이콘 부분 토큰 `--p-chat-action-icon`을 테마 편집기가 `chat-action` 견본(`theme.js`, `arrowUp` 아이콘)에서 바꾸고 되돌리는지 본다. 폭·정렬·px·색은 자동 단언하지 않고([[gate-and-quality-rules]]) 설계상 착륙 뒤 캡처 확인의 몫이다(1440×900·1024×768·390×844 라이트·다크, 한 줄/여러 줄, 새/기존 대화, 보내기/정지/정리, 목록 열림·검색·빈 결과). 이 위키는 그 관찰 결과를 확인하지 못했다. 최근 Goal 목록은 [[recent-goals]]를 본다.
