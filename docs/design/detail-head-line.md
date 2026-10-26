# Task 상세 머리의 버튼 줄을 맥락 줄에 합친다 (detail-head-line)

넓은 화면의 Task 상세에서 버튼만 있던 위쪽 빈 줄을 없앤다. 동작 버튼·확대·닫기는 맥락 줄(`프로젝트 · Goal 번호 · Goal 이름`) 오른쪽 끝에 붙는다.

## 0. 결과

**원래 요청**: "이거 한줄로 안되나? 여백이 없는게 나을것 같은데." 스크린샷이 함께 왔다. 오른쪽 위의 일시정지·확대·닫기 버튼이 따로 한 줄을 차지한다. 그 아래에 `igor-theora · G-439 · 언어 파일 잠금을 바꾸는 영역 파일로 좁힌다` 맥락 줄과 `언어 표 touches를 영역 파일로 적는 규칙을 넣는다 T-1144` 제목 줄이 있다.

**사람의 결정**
- 버튼은 맥락 줄 오른쪽에 붙인다. 제목 줄 오른쪽에 붙이는 안과 프로젝트 상세식 띄우기(float)는 고르지 않았다.
- 맥락 줄이 길면 버튼 앞에서 잘리고 끝이 …로 표시된다. 제목 줄은 지금처럼 패널 폭을 다 쓴다.
- 좁은 배치(내용 폭 900 미만, 689 미만)와 프로젝트 상세·우선순위 패널은 바꾸지 않는다.

**관찰 가능한 결과**
- 넓은 배치는 Task 상세가 목록과 나란히 열린 경우다(내용 폭 900 이상, 확대한 상세 포함). 이 배치의 머리는 맥락 줄(버튼 포함) → 제목 줄 → 상태 줄 순서다. 버튼만 있는 줄은 없다.
- 맥락 줄 오른쪽 끝에 한 묶음으로 가로로 이어서 둔다:
  - `#detail-actions`의 동작 버튼(시작·일시정지 등)
  - 확대(`#expand`)
  - 닫기(`#close-detail`)
- 이 버튼들은 서로 겹치지 않고, 세로 가운데가 맥락 줄과 맞는다.
- 맥락 줄은 한 줄로 유지되고, 넘치면 버튼 앞에서 말줄임(…)으로 잘린다. 정밀 포인터에서는 마우스를 올리면 툴팁(title)으로 맥락 전체 글을 볼 수 있다. Goal 전체 이름은 지금처럼 Goal 탭에서도 읽는다.
- 동작 영역에 오류 글이 함께 보이면 맥락 줄에 최소 80px을 남긴다. 오류 글은 버튼 묶음 안에서 줄바꿈한다.
- 다음은 지금과 같다:
  - 키보드 포커스 순서(동작 → 확대 → 닫기 → 제목)
  - 버튼 동작
  - 휴대폰의 한 줄 머리
  - 900 미만의 `뒤로` 줄 배치

**확인 방법**
- 리뷰 전(구현자·리뷰어):
  - gate의 `cmd/theora` 테스트가 통과해야 한다. 맥락 글을 읽는 `console_route_prefix_test.mjs`·`console_route_list_test.mjs`와 동작 영역을 쓰는 `console_language_detail_test.mjs`가 여기에 든다.
  - gate의 `uicheck`가 `/task/<goal>/<task>` 화면을 1440×900에서 판정한다. Jev 설정이 없으면 SKIPPED다.
  - DESIGN §3.3은 UI 모양(배치·px)의 자동 단언을 금지한다. 그래서 배치는 테스트로 단언하지 않는다.
  - 리뷰어는 diff에서 다음을 대조한다:
    - 넓은 배치 규칙이 900 이상에만 적용되는가
    - 툴바가 한 묶음으로 남는가
    - 900 미만·689 미만 규칙과 `#page-detail` 규칙이 그대로인가
  - 필요하면 `go run ./cmd/theora uicheck --serve <port>` fixture에서 Task 상세를 열어 확인한다.
- 착륙 뒤(운영 세션): REVIEW-PROTOCOL §8에 따라 1440×900·1024×768·390×844 화면을 라이트·다크로 캡처한다. Task 상세에서 확인할 것:
  1. 1440: 버튼이 맥락 줄 오른쪽에 겹치지 않고 이어져 있고, 빈 줄이 없다.
  2. 긴 Goal 이름이면 맥락 줄이 말줄임으로 잘린다.
  3. 1024(내용 폭 900 미만, 전체 폭 상세)와 390: 기존 배치가 유지된다.

  결과는 `.theora/evidence/detail-head-line/`에 남기고 캡처를 사용자에게 보낸다.

## 1. 차이

1. Task 상세 머리의 `.detail-head` 안에서는 `.detail-toolbar`가 `#detail-heading`보다 먼저 온다(`cmd/theora/console/index.html:71-77`).
   - 툴바의 자식은 뒤로, `#detail-actions`, 확대, 닫기로 각각 따로 있다(`index.html:72-75`).
   - 툴바는 `display:flex;justify-content:flex-end`인 블록이다(`console.css.d/14-detail.css:5`). 그래서 오른쪽 정렬된 버튼만 한 줄을 차지하고 왼쪽이 빈다.
2. 머리 글은 `V.detailFacts`가 만든다(`cmd/theora/console/views.js.d/16-board.js:78-83`).
   - 마크업 순서: 제목 줄(`.detail-title-line`) → `.detail-meta`. `.detail-meta` 안에는 맥락(`.detail-context>.detail-path`), 상태, 완료가 있다.
   - `#detail-facts`는 세로 flex이고 `order`로 맥락(0) → 제목(1) → 상태(2) → 완료(3)를 보인다. `.detail-meta`·`.detail-path`는 `display:contents`다(`14-detail.css:17-22`).
3. 넓은 화면의 맥락 줄은 줄바꿈(`overflow-wrap:anywhere`)만 하고 말줄임은 없다(`14-detail.css:16`). 맥락 마크업에 title이 없어서 전체 글을 볼 툴팁도 없다(`16-board.js:79,82`).
4. 프로젝트 상세는 이미 툴바를 오른쪽에 띄워 글과 같은 줄에 둔다(`#page-detail .detail-head>.detail-toolbar{float:right}`, `console.css.d/24-projects.css:16`). 빈 줄은 Task 상세에만 있다.
5. 좁은 배치는 별도 규칙이 정하며, 이 Goal은 두 규칙을 유지한다.
   - 내용 폭 900 미만: 툴바를 `float:none;display:flex;width:100%`로 두어 `뒤로`를 왼쪽에 보인다(`console.css.d/48-toolbar.css:42`).
   - 689 미만: 확대·닫기를 숨겨 동작 영역 하나만 남긴다(같은 줄). 그 뒤 툴바를 `display:contents`로 펼쳐 grid 한 줄을 만든다(`14-detail.css:44-71`). 버튼이 하나뿐이어서 칸 하나에 놓을 수 있는 구조다. 넓은 배치에서는 확대·닫기가 보이므로 이 방식을 그대로 쓸 수 없다.
6. 동작 영역에는 실행 오류 글(`#detail-actions .error-text`)이 들어갈 수 있다(`cmd/theora/console_language_detail_test.mjs:71`). 같은 줄에 두면 이 글이 맥락 줄의 폭을 빼앗을 수 있다.
7. UI 표준은 넓은 화면의 머리를 이렇게 적는다: "맥락 경로(12 muted) → 제목(15/600) + id(muted 모노) → 상태 한 줄. 오른쪽 위에 아이콘 동작을 둡니다."(`docs/core/ui-design-standard.md:244`) 버튼이 어느 줄에 붙는지는 정하지 않았다.
8. DESIGN §18.4는 휴대폰 상세 머리를 정한다(`docs/core/design/18-console.md:83`).
   - 정하는 것: 제목 펼침, 맥락 경로·상태를 한 줄로 두기, Goal 전체 이름은 Goal 탭에서 읽기.
   - 넓은 화면은 "배치는 유지한다"고만 적는다.
   - 넓은 Task 상세의 맥락을 한 줄 말줄임으로 바꾸고 전문을 title·Goal 탭에서 읽는 일은 표시·읽기 약속이 바뀌는 것이다. 그래서 이 절도 같은 Task에서 고친다.

## 2. 넓은 배치의 머리

- 적용 범위: `#detail`, 내용 폭 900 이상(48-toolbar.css:42와 같은 container 기준). 확대한 상세도 같다. 900 미만과 689 미만 규칙은 손대지 않는다.
- `.detail-head`를 두 열 grid(`minmax(80px,1fr) auto`)로 바꾼다.
  - `#detail-heading`·`#detail-facts`는 `display:contents`로 펼쳐 맥락·제목·상태 조각을 grid 칸에 놓는다.
  - `.detail-toolbar`는 펼치지 않는다. 지금의 flex 묶음(동작·확대·닫기가 가로로 이어지고 틈은 기존 값) 하나로 두어 grid item 하나가 되게 한다. 버튼들이 같은 칸에 겹치지 않는다.
  - 1행: 맥락(`.detail-context`)은 1열, `.detail-toolbar` 묶음은 2열에 둔다. 세로 가운데로 맞춘다.
  - 2행부터: 제목 줄 → 상태 줄 → 완료 줄 → `답변 · 지시`(`#task-compose`)가 전체 폭(`1/-1`)을 쓴다.
  - `뒤로`는 이 폭에서 지금처럼 숨는다(`14-detail.css:43`; 900 미만에서만 보임).
- 폭 배분은 묶음이 정한다. 1열의 최소 80px은 휴대폰 규칙 `#detail .detail-context{min-width:80px}`(`14-detail.css:62`)와 같은 값이다. 2열(`auto`)은 그 나머지 안에서만 넓어진다.
  - 묶음 안의 버튼은 줄지 않는다.
  - `#detail-actions .error-text`는 묶음 안에서 줄어들며 줄바꿈한다.
  - 그래서 오류 글이 길어도 맥락에 80px이 남고, 버튼은 한 줄로 남는다.
- 마크업 순서(툴바가 먼저)는 바꾸지 않는다. 키보드 포커스 순서, `focusListTarget` 같은 기존 동작이 그대로 남는다.
- 맥락 줄은 `white-space:nowrap; overflow:hidden; text-overflow:ellipsis`의 한 줄이다.
- 다른 화면 규칙(틈 4/6, 아이콘 버튼 28, 터치 배치 44)은 기존 값을 쓴다. 새 치수는 만들지 않는다.

## 3. 맥락 전체 글

- `V.detailFacts`(`16-board.js:79,82`)가 `.detail-path`에 title을 붙인다. 값은 맥락 글 그대로(프로젝트 이름 · Goal 번호 · Goal 이름)이고, 같은 `esc`로 이스케이프한다. 보이는 글과 마크업 구조는 바뀌지 않으므로 맥락 글을 읽는 기존 테스트에 영향이 없다.
- 터치에서 잘린 Goal 이름은 지금처럼 Goal 탭에서 전문을 읽는다.

## 4. 문서

- DESIGN §18.4(`docs/core/design/18-console.md:83`)의 상세 머리 문장을 현재 규칙으로 고친다.
  - 넓은 화면의 Task 상세는 상세 동작·확대·닫기를 맥락 경로 줄 끝에 두어 버튼만의 줄을 두지 않는다.
  - 맥락 경로는 한 줄로 잘리고, 전문은 정밀 포인터의 title과 Goal 탭에서 읽는다.
  - 내용 폭 900 미만의 `뒤로` 줄과 휴대폰 한 줄 머리는 유지한다.
  - grid·px 같은 시각 세부는 적지 않는다.
- UI 표준 §4 상세 패널의 넓은 화면 머리 구성(`ui-design-standard.md:244`)을 고친다. 맥락 경로 줄 오른쪽 끝에 상세 동작·확대·닫기를 한 묶음으로 둔다. 맥락 경로는 한 줄 말줄임이고 최소 80을 남긴다. 오류 글은 묶음 안에서 줄바꿈한다.
- 두 문서 모두 지금의 내용만 적는다. 경위·날짜·Goal 이름은 적지 않는다.

## 5. 제외

1. 프로젝트 상세·우선순위 패널(`#page-detail`)의 머리는 바꾸지 않는다. 이미 버튼이 글 줄에 있다.
2. 내용 폭 900 미만의 `뒤로` 줄과 689 미만의 한 줄 머리는 바꾸지 않는다.
3. 제목 줄·상태 줄·탭 줄의 높이와 글자, 버튼의 종류·크기·동작은 바꾸지 않는다.
4. 배치·px 자동 테스트는 두지 않는다(DESIGN §3.3). uicheck 질문 표에 새 질문을 더하지 않는다.

## 6. Task

1. **`context-buttons` — 상세 버튼을 맥락 줄 오른쪽에 붙인다** (~30)
   - 읽을 것: DESIGN §3(§3.2·§3.3)·§18.4·§18.6, UI 표준 §3.7·§4(상세 패널)·§5.4, UI/UX 원칙 12·14, 이 설계 §2–§5.
   - 차이: 1–8.
   - 완료 조건 테스트: 다음 기존 테스트가 그대로 통과한다.
     - `cmd/theora/console_route_prefix_test.mjs`·`console_route_list_test.mjs`(맥락 글)
     - `console_language_detail_test.mjs`(동작 영역·오류 글)
     - `console_panel_head_test.mjs`(프로젝트 상세 머리)

     배치는 DESIGN §3.3에 따라 자동 단언하지 않는다.
   - 리뷰어가 diff에서 대조할 것:
     - 넓은 배치 규칙이 `#detail`·내용 폭 900 이상에만 적용되는가
     - `.detail-toolbar`가 펼쳐지지 않은 한 묶음으로 1행 2열에 있는가
     - 맥락 줄이 한 줄 말줄임이고 최소 80을 남기는가. 오류 글은 묶음 안에서 줄바꿈하는가
     - `.detail-path`에 title이 붙었는가
     - 900 미만·689 미만·`#page-detail` 규칙이 그대로인가
     - DESIGN §18.4·UI 표준 :244가 갱신되었는가
   - 허용 경로: `cmd/theora/console/console.css.d/14-detail.css`, `cmd/theora/console/console.css.d/48-toolbar.css`, `cmd/theora/console/views.js.d/16-board.js`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`.
   - touches: `cmd/theora/console/console.css.d/14-detail.css`, `cmd/theora/console/views.js.d/16-board.js`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`.
   - deps: 없음.

   brief
   - 이유: 넓은 Task 상세에 버튼만 오른쪽에 있는 줄이 따로 있어서 위쪽 왼편이 비고, 머리가 한 줄 더 높다.
   - 결과: 버튼 묶음이 맥락 줄 오른쪽 끝에 붙어 머리가 맥락+버튼 → 제목 → 상태로 준다. 긴 맥락은 말줄임과 툴팁으로 읽는다.
   - 방법: 머리를 두 열 grid로 바꾸되 툴바는 기존 flex 묶음 하나로 두고, 글 조각만 `display:contents`로 펼친다. 마크업 순서와 기존 동작은 그대로 둔다.
