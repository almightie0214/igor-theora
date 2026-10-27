---
description: 설계 대화 입력부의 현재 구성(입력 상자·모델 버튼·모델 선택창의 컨텍스트·추론·Fast), 열기·포커스·스크롤 유지 규칙과 console-trim 이후의 변화를 설명한다
---

# 대화 입력부와 모델 선택창

정본은 `docs/core/design/20-design-chat.md` §20.9, 모양은 `docs/core/ui-design-standard.md` §5.7·§5.9다. 코드는 `cmd/theora/console/design.js.d/`(`00-templates.js` 템플릿, `24-models.js` 모델 목록·저장, `12-panels.js`, `14-draw.js`, `30-send.js`)와 `console.css.d/38-design.css`·`18-settings-menus.css`다. 대화 자체의 흐름은 [[design-chat]]을 본다.

## 현재 구성

입력 줄은 상자 밖 왼쪽 첨부 `plus` 원 버튼, textarea와 **모델 버튼**을 담은 입력 상자, 상자 밖 오른쪽 보내기/중지 버튼이다. `00-templates.js`의 템플릿이 이를 확인해 준다(`design-attach`, `design-text`, `design-model`, `design-send`, `design-stop`). 프로젝트 선택은 새 대화에서만 입력 줄 위의 독립 한 줄(`design-project-line`)이고 기존 대화에는 없다. DESIGN §20.9는 "별도 설정 줄은 두지 않는다"고 적으며, 컨텍스트 값은 모델 버튼 둘레의 게이지와 선택창 읽기 블록(`.design-menu-context`)으로 보인다.

모델 버튼은 `<모델> · <강도>`를 보이고(강도가 비면 모델만) 접근 이름에 모델·추론·컨텍스트 값을 담는다. 버튼으로 연 `#design-model-menu`(native popover)는 위에서 아래로 **컨텍스트 읽기 블록 → `추론` 슬라이더(`#design-reasoning`) → Fast 버튼(`#design-fast`) → 검색칸 → provider별 모델 목록**이다. 터치 배치에서는 같은 popover가 키보드 높이 기준 `data-docked` 패널로 열린다.

## console-trim 이후의 변화

`console-trim`의 `compose-row` Task는 추론 슬라이더를 설정 줄에서 모델 목록 맨 위로 옮기고 버튼 글자를 `모델 · 강도`로 바꾸며 설정 줄을 늘 한 줄로 두는 설계였다 (`docs/design/console-trim.md` §5). 현재 템플릿과 DESIGN §20.9에는 설정 줄 자체가 없고 Fast·컨텍스트까지 선택창에 모여 있으므로, 설정 줄의 배치·막대 정렬 규칙은 뒤의 레이아웃 변경으로 대체된 것으로 읽는다. 어느 Goal이 그렇게 바꿨는지는 이 위키가 확인하지 못했다. 현재 코드가 맞다. 남아 있는 결과는 "강도를 바꿔도 목록이 열린 채 즉시 저장되고 버튼 글자가 갱신된다", "슬라이더가 선택창에 있다"는 부분이다.

## 열림·포커스 규칙

- 정밀 포인터에서 버튼으로 열면 검색칸에 포커스가 가고 Fast·슬라이더는 Shift+Tab으로 거슬러 닿는다. 검색칸의 Esc와 모델 고르기는 목록을 닫고 포커스를 버튼으로 돌린다. 강도·Fast를 바꾸면 즉시 `/design/model`로 직렬 저장하고 선택창은 열린 채다.
- 열기·닫기·활성 이동만으로는 탐색·전송·모델 저장·작성값 초기화를 하지 않는다.
- 같은 값의 노드는 다시 쓰지 않아 포커스를 지킨다 (컨텍스트 값 갱신 포함).

## 사용 중 스크롤을 빼앗지 않는다 (리뷰 교훈)

`24-models.js`의 `markModelOption(reveal)`은 활성 옵션 표시와 스크롤을 구분한다. `paintModelList(reveal=false)`가 기본으로 스크롤하지 않으며 `reveal`이 참일 때만 `active.scrollIntoView({block:'nearest'})`를 실행한다. 메뉴 열기·검색·키보드 목록 탐색만 `reveal`을 켠다. 같은 `paintModels`를 쓰는 강도 슬라이더 입력, 저장 응답, 같은 대화 갱신, Fast 경로는 스크롤하지 않는다. 이전에는 모든 표시 갱신이 활성 옵션으로 스크롤해 조작 중인 슬라이더를 화면 밖으로 보냈다. UI/UX 원칙 11(갱신 중 읽던 위치·조작 맥락 유지)·12(포커스가 항상 보임)와 DESIGN §20.9의 "열린 모델 메뉴 입력·포커스 유지"에 근거한다 ([[review-lessons]]의 L13439.0).

## 검사

동작은 `console_rows_test.mjs`(ConsoleScreen), `console_chat_test.mjs`(ConsoleChat)가 검사한다: 슬라이더 변경 저장, 버튼 글자 갱신, 목록 열림 유지, 긴 목록에서 End로 마지막 옵션을 드러낸 뒤 슬라이더 입력·지연 저장 응답·대화 재조회 각각의 스크롤·포커스·노드 유지. 폭·정렬·px는 자동 단언하지 않는다 ([[gate-and-quality-rules]]). 최근 레이아웃을 바꾼 Goal의 전체 목록은 [[recent-goals]]를 본다.
