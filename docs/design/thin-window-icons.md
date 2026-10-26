# 창 버튼·패널 아이콘 선을 1px로 줄인다 (thin-window-icons)

자체 창의 최소화·최대화/이전 크기·닫기 버튼과 사이드바·대화 화면의 패널 버튼 아이콘을 1px 선으로 그리고, 창 버튼 도형은 같은 약 10px 틀에 맞춘다. 다른 아이콘은 지금 굵기를 유지한다.

## 0. 결과

**원래 요청**: "아이콘이 좀 두꺼워. 이 최소화, 이전 크기, 닫기 아이콘이랑 패널 열고닫을때 쓰는 아이콘만 특히 선이 굵은것 같아." (자체 창 머리줄 스크린샷 첨부)

**사람의 결정**
- 범위: 창 버튼 3개(최소화, 최대화/이전 크기, 창 닫기)와 패널 버튼만 바꾼다. 패널 버튼은 사이드바 접기와 대화 화면의 패널 토글이다. 상세 패널·토스트·첨부 제거 같은 다른 `x`와 나머지 아이콘은 그대로 둔다.
- 굵기: 1px로 한다. 윈도우 기본 창 버튼과 같으며, viewBox 24·16px 크기에서 `stroke-width` 1.5다.
- 창 버튼 도형: 최대화와 이전 크기를 같은 크기 틀(약 10px)에 맞춘다.

**관찰 가능한 결과**
- `minimize`·`maximize`·`restore`·창 닫기 아이콘과 `panel` 아이콘의 SVG는 `stroke-width="1.5"`다. 그 밖의 콘솔 아이콘은 `stroke-width="2.25"`를 유지한다. 상세 패널 닫기(`#close-detail`), 프로젝트 상세 닫기, 토스트·알림·첨부의 `x`, 종·지구본·달이 여기에 든다.
- 창 닫기 버튼은 공유 `x`가 아닌 전용 `close` 아이콘을 쓴다.
- 최소화 가로선, 최대화 사각형, 이전 크기의 두 사각형 묶음, 닫기 X의 바깥 범위는 모두 viewBox 좌표 5.25–18.75 안에 같은 폭으로 있다. 선 중심은 100% 배율에서 픽셀 중앙에 놓이는 좌표(0.75 + 1.5k)다.
- 창 버튼의 동작은 바뀌지 않는다. 호스트 확인 뒤 표시, 명령 전송, 최대화 상태에 따른 아이콘·접근 이름·툴팁 교체가 모두 그대로다. 사이드바 접기·대화 패널 토글의 동작도 그대로다.

**확인 방법**
- 리뷰 전(구현자·리뷰어): gate의 `cmd/theora` 테스트가 통과해야 한다. 여기에는 `console_route_window_test.mjs`(TESTS.md ConsoleNavigation의 자체 창 항목)도 든다. 리뷰어는 diff에서 위 속성·좌표와 UI 표준 §7 갱신을 대조한다. DESIGN §3.3은 UI 모양(px·선 굵기 등) 자동 단언을 금지하므로 굵기·좌표를 테스트로 단언하지 않는다.
- 착륙 뒤(운영 세션): REVIEW-PROTOCOL §8에 따라 headless 캡처로 사이드바 접기 버튼과 대화 화면 패널 토글의 선 굵기를 확인하고, 상세 닫기 `x`가 그대로인지도 확인한다. 창 버튼은 일반 브라우저에서 숨겨지므로 headless로 확인하지 못한 항목으로 남긴다. `.theora/evidence/thin-window-icons/`에 둔다.
- 착륙 뒤(사용자): 실제 Theora 자체 창의 배율 100%와 150%에서 창 버튼 3개와 패널 버튼을 보고 윈도우 기본 버튼과 굵기가 맞는지 확인해 답한다. 스크린샷은 선택이다.

## 1. 차이

1. 모든 아이콘이 한 함수의 고정 굵기 `stroke-width="2.25"`로 그려진다. 아이콘별로 굵기를 정할 수 없다(`cmd/theora/console/views.js.d/04-icons.js:1`).
2. `minimize`(`04-icons.js:8`), `maximize`(`:9`), `restore`(`:10`), `panel`(`:29`)은 정수 좌표의 가로·세로 직선이다. 16px에서 1.5px 선이 픽셀 경계에 걸쳐 두 줄을 채우므로 곡선 아이콘보다 굵어 보인다. 이것은 렌더링 원리에서 나온 추정이며 화면 측정은 하지 않았다.
3. `restore`의 범위는 3–21이고 `maximize`의 범위는 5–19다(`04-icons.js:9-10`). 그래서 이전 크기 아이콘만 크게 보인다.
4. 창 닫기 버튼은 공유 `x`를 쓴다(`cmd/theora/console/index.html:61`, `04-icons.js:18`). 같은 `x`를 상세 닫기(`index.html:68,75`), 토스트(`console.js.d/18-toast.js:38`), 알림(`24-inbox.js:36`), 우선순위·첨부·결정 카드에서도 쓰므로 창 닫기만 얇게 할 수 없다.
5. 최대화 상태 메시지는 `V.icons[maximized?'restore':'maximize']`로 아이콘을 바꾼다(`console.js.d/12-shell.js:141`). 정적 버튼은 `paintIcons`가 `data-icon` 이름으로 채운다(`console.js.d/20-viewport.js:1`). 이 경로는 그대로 쓴다.
6. `panel`은 사이드바 접기(`index.html:36`)와 대화 화면 토글(`design.js.d/00-templates.js:24`, `design.js.d/14-draw.js:52`)이 함께 쓴다. 두 곳 모두 범위 안이므로 `panel` 정의 하나만 바꾸면 된다.
7. UI 표준에는 다음이 적혀 있다.
   - §7은 모든 아이콘을 stroke-width 2.25로 정한다(`docs/core/ui-design-standard.md:431`).
   - 헤더 규칙은 창 닫기를 `x`로 적는다(`:237`).
   - 아이콘 표에는 `close`가 없고 개수 문장이 있다(`:436-477`).

## 2. 아이콘 정의

- `icon(name, body)`에 선택 인자 `width`(기본 `'2.25'`)를 더해 `stroke-width`에 쓴다. 다른 아이콘 정의와 호출 자리는 바꾸지 않는다.
- 1px 아이콘은 `width` `'1.5'`로 정의한다. 좌표는 모두 절대 명령(M·L·H·V)과 rect를 쓰고 선 중심은 0.75 + 1.5k에 둔다.
  - `minimize`: `M5.25 12.75H18.75`
  - `maximize`: rect `x=5.25 y=5.25 width=13.5 height=13.5`
  - `restore`: 앞 rect `x=5.25 y=8.25 width=10.5 height=10.5`와 뒤 경로 `M8.25 8.25V5.25H18.75V15.75H15.75`. 바깥 범위가 `maximize`와 같다.
  - `close`(새 이름): `M5.25 5.25L18.75 18.75M18.75 5.25L5.25 18.75`
  - `panel`: rect `x=3.75 y=3.75 width=16.5 height=16.5 rx=2`와 `M15.75 3.75V20.25`. 크기는 유지하고 선만 픽셀 중앙으로 옮긴다.
- 모서리 모양(round cap/join)과 `currentColor`는 유지하므로 hover·닫기 위험색 규칙(UI 표준 :237)도 그대로 적용된다.
- `index.html`의 창 닫기 버튼은 `data-icon="close"`로 바꾼다. 다른 `x` 사용 자리는 바꾸지 않는다.

## 3. 문서

- UI 표준 §7 "크기와 선" 줄에 예외를 적는다. 창 버튼(`minimize`·`maximize`·`restore`·`close`)과 `panel`은 stroke-width 1.5(16 크기에서 1px)이고, 윈도우 기본 창 버튼과 굵기를 맞추며, 선 중심을 100% 픽셀 중앙에 둔다. 창 버튼 도형은 Lucide가 아닌 자체 도형임도 적는다.
- 헤더 규칙(`:237`)의 창 닫기 아이콘 이름을 `close`로 고친다. 아이콘 표에 `close` 행(툴팁 `닫기`, 쓰임 `자체 창 닫기`)을 더하고 개수 문장을 표와 맞춘다.
- DESIGN은 바꾸지 않는다. §18.4는 창 버튼 모양을 UI 표준에 맡기고(`docs/core/design/18-console.md:76`) 선 굵기를 적지 않는다.

## 4. 제외

1. 다른 `x`(상세·토스트·알림·첨부·결정 카드 닫기)와 나머지 아이콘의 굵기·도형은 바꾸지 않는다.
2. 화면 배율 125%·150%에서의 픽셀 정렬 보정(배율별 도형 교체)은 하지 않는다. 좌표는 100% 기준이다.
3. 창 버튼의 크기(46×머리줄 높이)·hover 색·동작은 바꾸지 않는다.
4. 선 굵기·좌표의 자동 테스트는 두지 않는다(DESIGN §3.3).

## 5. Task

1. **`thin-icons` — 창 버튼·패널 아이콘을 1px 선으로 그린다** (~30) — DESIGN §3(§3.2·§3.3)·§18.4, UI 표준 §7·§3.7과 헤더 규칙(:237), UI/UX 원칙, 이 설계 §2·§3을 읽는다. 차이: 1–7. 완료 조건 테스트: 기존 `cmd/theora/console_route_window_test.mjs`(TESTS.md ConsoleNavigation)가 그대로 통과한다. 호스트 확인 뒤 창 버튼 셋 표시, 명령 전송, `maximized`·`restored`에 따른 `restore`·`maximize` 아이콘과 접근 이름 교체, 사이드바 접기 동작이 이에 해당한다. 굵기·좌표는 DESIGN §3.3에 따라 자동 단언하지 않는다. 리뷰어가 diff에서 §2의 속성·좌표, 창 닫기의 `data-icon="close"`, 다른 `x`·아이콘이 2.25로 남았는지, UI 표준 갱신을 대조한다. 허용 경로: `cmd/theora/console/views.js.d/04-icons.js`, `cmd/theora/console/index.html`, `docs/core/ui-design-standard.md`. touches: `cmd/theora/console/views.js.d/04-icons.js`, `cmd/theora/console/index.html`, `docs/core/ui-design-standard.md`. deps: 없음.

   brief — 이유: 창 버튼과 패널 아이콘의 직선이 1.5px로 픽셀 두 줄을 채워 윈도우 기본 버튼과 다른 아이콘보다 굵어 보이고, 이전 크기 도형만 크다. 결과: 이 다섯 아이콘이 1px 선과 같은 10px 틀로 보이고 나머지 아이콘은 그대로다. 방법: 기존 `V.icons` 정의 함수에 굵기 인자를 더하고 `paintIcons`·최대화 상태 교체 경로는 그대로 쓴다.
