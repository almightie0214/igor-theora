# 테마 편집기와 뱃지·표 색을 쓰임새대로 정리한다 (theme-list-badges)

_revision 3 (2026-10-21, r3 PASS 뒤 minor 반영: UI 표준 포커스 규칙의 선택 행 예외): r2 지적 반영 — 선택+포커스 행은 안쪽 2px 링, 팔레트 위치를 실제 폭으로 제한, 색 영역 `touch-action:none`과 끌기 종료·취소, `table-colors`에 DESIGN 경로(샘플 표에 그룹 행), 뱃지 안 메타 글자는 `color:inherit`._
_revision 2 (2026-10-21): r1 지적 반영 — 뱃지 안 `time`도 뱃지 글자색을 받는다, 값 출처는 섞기 초기값이 아니라 실제 선언에서 읽고 모든 변경 뒤 다시 그린다, 뱃지 글자 줄은 팔레트를 열지 않는다, 첫 Task에도 DESIGN 경로, 쓰임새 글 정정. 사용자 요청 셋 추가 — 표 머리와 그룹 행 색 분리, 선택 행 위 테두리, 큰 색 고르기._

## 0. 결과

사용자 요청(2026-10-21), `/settings/theme`와 Task 표를 써 본 뒤:
- "경고 바탕이라고 써 놓고 경고 뱃지의 바탕을 안 입히면 잘못된 게 맞잖아." (`경고 바탕`의 `쓰인 곳`을 켜도 샘플의 `경고` 뱃지가 바뀌지 않음)
- "파생 접어 놓는 거 불편해. 왜 파생인지 모르겠는 게 더 많고." → 묶음은 **쓰이는 자리별**, 모두 펼친다.
- "뱃지마다 검은색/흰색 글자를 사용하고 싶어." → **뱃지마다 고른다.**
- "스타일시트 규칙이라고 써 있는 이유도 잘 모르겠고, 정렬 안 돼 있는 것도 좀 불편해. 그리고 쓸데없이 높이가 두꺼워."
- "선택 바탕을 읽기/시작 뱃지에서 같이 쓰는 것도 이상해. 의미가 전혀 안 맞는데."
- "선택 영역이 상단 테두리가 없어." (Task 표 선택 행)
- "테이블 헤더랑 카테고리는 다른 색으로 가져가는 게 더 좋을 것 같은데, 둘이 같은 클래스로 묶여 있는 것 같아."
- "색상 고르는 피커, 더 좋은 거 없나? 작기도 하고, 세세하게 컨트롤 못하겠어."

### 뱃지

- **상태 뱃지는 모두 자기 연한 바탕 위에 그려진다.** 경고 뱃지(`.badge.warning`)도 `--warn-bg`를 쓴다. 대기·실행 중·막힘·완료(일시정지·닫힘·중지는 대기, 성공은 완료와 같음)는 지금처럼 `--<상태>-bg`다. `열림`(`open`) 뱃지는 선택 바탕(`--accent-soft`)을 쓰지 않고 `--ready-bg` 바탕에 `--ready` 점이다.
  - 오른쪽 샘플의 뱃지 줄은 실제 이름으로 보인다: `읽기·시작` 대신 `열림`. 샘플 전용 점 규칙(`.theme-sample .badge.open::before`)은 없다.
- **뱃지 글자는 뱃지마다 정하는 색이다.** 새 토큰 6개 `--pending-label` `--ready-label` `--running-label` `--blocked-label` `--done-label` `--warn-label`. 기본값은 모두 `var(--text)`(라이트 검정 계열, 다크 흰색 계열)이며 `:root,[data-theme]` 블록에 둔다.
  - 대기(일시정지·닫힘·중지 포함) → `--pending-label`, 실행 중 → `--running-label`, 막힘 → `--blocked-label`, 완료·성공 → `--done-label`, 경고 → `--warn-label`, 열림 → `--ready-label`.
  - 뱃지 안의 시간·메타 글자(`time`·`small`·`.muted`)도 뱃지 글자색을 받는다: `.badge :is(time,small,.muted){color:inherit}`. 지금은 선택·hover 행 안의 메타 글자를 `--text-sub`로 두는 규칙(`console.css` 845행 `:is(tr,…,.quota-account,…):is(:hover,.selected,…) :is(small,…,time,…)`)이 계정 소진 뱃지 안 `time`까지 덮는다. 이 규칙은 id 선택자를 포함해 우선순위가 높으므로 고르는 쪽에서 `.badge` 안의 글자를 뺀다.
  - 표·`#counts` 안의 뱃지는 지금처럼 바탕이 없고 글자는 `--text-sub`다(`table .badge.badge`·`#counts .badge.badge`). 클래스 없는 `.badge`와 `.kind-chip`도 지금처럼 `--text-sub`다.
  - 점은 지금처럼 상태 기본색이다.
- **대비.** 뱃지 글자는 자기 바탕을 `--bg`·`--bg-sub`·`--accent-soft`(선택 행, `--bg`에 얹은 면) 위에 얹은 색 위에서 4.5:1이다. `TestThemeContrast`가 28개 테마 전부에서 같은 수식으로 센다. 기본값 `var(--text)`로 못 미치는 테마만 그 블록에 보정값을 적는다(UI 표준 §3.1의 덧씌움 규칙).

### 표

- **그룹 행은 표 머리와 다른 바탕이다.** 새 토큰 `--bg-group`(기본 `color-mix(in srgb, var(--bg-sub) 50%, var(--bg))`, `:root,[data-theme]` 블록)을 `tr.group td`가 쓴다. 표 머리(`th`)는 지금처럼 `--bg-sub`다. 기본값은 표 머리와 같은 색 계열에서 한 단계 옅어 모든 테마에서 둘이 구분된다.
  - `--text`·`--text-sub`·`--muted`가 `--bg-group` 위에서 4.5:1이다(`TestThemeContrast`의 글자 면에 더한다).
- **선택 행 테두리는 사방이 보인다.** `tr.selected`의 1px `--accent-ring` 안쪽 테두리를 `box-shadow:inset` 대신 `outline:1px solid var(--accent-ring);outline-offset:-1px`로 그린다. `border-collapse:collapse` 표에서는 칸 경계선(`td` border)이 행의 `box-shadow` 위에 칠해져, 윗행 경계선이 선택 테두리 위쪽을 덮는다(125% 배율에서 위만 사라지는 것이 관측됨). outline은 경계선 뒤에 칠해진다. 테마 샘플의 선택 행(`.theme-sample .theme-selected`, 표 행)도 같다. 선택되지 않은 행의 키보드 포커스(`tr[tabindex]:focus-visible`, 2px·바깥 2px)는 그대로다. 선택된 행에 키보드 포커스가 오면 안쪽 링이 사라지지 않도록 `tr.selected:focus-visible`(선택 행 규칙과 같은 대상)은 `outline:2px solid var(--accent-ring);outline-offset:-2px`로, 안쪽 2px 링이 선택과 포커스를 함께 보인다(가로 스크롤 경계에서도 잘리지 않는다).
- **테마 샘플 표에 그룹 행이 있다.** 오른쪽 샘플 표는 머리, 그룹 행(상태 점 + `실행 중` + 개수), 일반 행, 선택 행 순이다. `그룹 행 바탕`의 `쓰인 곳`이 샘플에서도 보인다.

### 편집기 목록

- **묶음은 쓰이는 자리별이고 접지 않는다.** `<details>`와 `파생 n` 요약이 없다. 묶음과 순서:
  1. 바탕: `--bg` `--bg-sub` `--bg-group` `--bg-hover` `--bg-active` `--accent-soft`
  2. 선: `--line` `--line-strong` `--accent-ring`
  3. 글자: `--text` `--text-sub` `--muted` `--accent-text` `--danger-text` `--add-text` `--del-text`
  4. 버튼: `--accent-fill` `--on-accent` `--danger-fill`
  5. 점·아이콘: `--accent`, 상태 기본색 6(`--pending` `--ready` `--running` `--blocked` `--done` `--warn`), 단독 아이콘 6(`--<상태>-icon`)
  6. 뱃지: 상태마다 바탕과 글자 한 쌍(`--pending-bg` `--pending-label` … `--warn-bg` `--warn-label`, 순서는 대기·읽기·시작·실행 중·막힘·완료·경고)
  7. 로그 태그: `--log-read` `--log-edit` `--log-cmd` `--log-submit` `--log-flag`
- **쓰임새 글은 실제로 쓰이는 자리다.** 바뀌는 글:
  - `--bg-sub`: "사이드바, 표 머리, 실행 머리줄"(그룹 행 제외). `--bg-group`: 이름 "그룹 행 바탕", 쓰임새 "표의 상태·Goal 묶음 행".
  - `--text-sub`: "보조 본문, 아이콘 기본, 표·요약 안 상태 라벨, 로그 종류 태그 글자".
  - `--<상태>-bg`: "<상태> 뱃지 바탕"에 그 밖의 자리를 붙인다(대기: 일시정지·닫힘·중지 뱃지, 로그 종류 태그 기본 / 읽기·시작: "열림 뱃지 바탕", 시작 칩, 읽기 로그의 근원 / 실행 중: 명령 로그의 근원 / 막힘: 지적 로그의 근원, 중단 진행 바탕 / 완료: 제출 로그·메모 칩의 근원, 고른 설계 선택지 / 경고: 수정 로그의 근원).
  - `--<상태>-label`: "<상태> 뱃지 글자"(읽기·시작은 "열림 뱃지 글자").
  - 상태 기본색: "상태 점, 같은 상태의 바탕·아이콘의 근원"(읽기·시작은 "열림 뱃지 점, …").
  - 나머지 글은 지금 그대로다.
- **줄 하나는 한 줄 높이다.** 왼쪽 정렬로 `견본 · 이름(아래 쓰임새) · 값 출처 · 쓰인 곳 · 모드`가 놓인다.
  - 이름 버튼 내용은 왼쪽 정렬이다(지금은 전역 `button`의 `justify-content:center`를 받아 가운데로 몰린다).
  - `자동`이면 별도 줄 없이 머리줄 안에 **값 출처**를 짧게 적는다. `스타일시트 규칙` 글은 없다. 값 출처는 섞기 초기값(`mixParts`)이 아니라 **지금 base·scheme의 실제 선언**(`declarations()`의 그 토큰 값, 비율 변수는 편집 맵의 현재 비율)에서 읽는다:
    - `var(--x)`(별칭): 토큰에 닿을 때까지 따라가 그 토큰의 이름 — 예 `경고 바탕`(`--log-edit`), `강조색`(`--accent-ring`), `본문`(`--warn-label`).
    - `color-mix(…)`: `ruleMix`로 풀어 `<근원 이름> n% · <방향 이름 또는 투명>` — 예 `경고 12% · 투명`(`--warn-bg`, 라이트), `경고 75% · 본문`(`--warn-icon`, 라이트), `본문 5% · 투명`(`--bg-hover`), `보조 배경 50% · 기본 배경`(`--bg-group`).
    - 그 밖(고정색 보정 등): `테마 값`.
  - 값 출처는 모든 성공한 변경(모드·섞기 부분·팔레트·비율 슬라이더) 뒤와 scheme 전환 뒤 모든 자동 줄에서 다시 그린다. 순환으로 거부된 변경은 출처를 바꾸지 않는다.
  - `섞기`·`직접`일 때만 그 아래에 지금의 조절 줄(근원·비율·방향 / 색 고르기·값)이 붙는다.
  - `순환` 경고 자리는 비어 있으면 높이를 차지하지 않는다.
  - 줄 위아래 여백은 4px다. 좁은 화면에서는 지금처럼 줄바꿈된다.
- **뱃지 글자 줄의 모드는 `자동 | 검정 | 흰색`이다.** 검정은 inline `#000000`, 흰색은 `#ffffff`, 자동은 inline 없음이다. 이 줄의 이름·견본은 팔레트를 열지 않는다(누르는 동작 없는 견본과 글). 다른 줄은 지금처럼 `자동 | 섞기 | 직접`과 팔레트다. 순환 검사·`쓰인 곳`·저장·CSS 복사는 다른 줄과 같다.

### 색 고르기

- **팔레트 popover의 `직접 색`은 페이지 안에 그리는 큰 색 고르기다.** 브라우저 기본 `<input type="color">`를 쓰지 않는다. 외부 라이브러리 없이 `theme.js` 안에 둔다.
  - 위: 지금처럼 기존 테마 값 견본(`themeRules()`).
  - 가운데: 채도(가로)·명도(세로) 영역. 지금 색상(hue)의 HSV 면을 CSS 그라디언트로 그리고 포인터 누름·끌기로 고른다(`setPointerCapture`). 영역 폭은 popover 폭, 높이 160px.
  - 아래: `색상`(0~360)·`채도`(0~100)·`명도`(0~100) 세 줄. 줄마다 range 슬라이더와 정수 숫자 입력이 같은 값을 가진다. 화살표 키는 1씩 움직인다.
  - 맨 아래: hex 입력(`#theme-color-input`, `type="text"`, `#rrggbb`). 올바른 hex를 입력하면 바로 적용되고 영역·슬라이더가 따라간다. 잘못된 입력은 적용하지 않는다.
  - 어느 조작이든 결과는 `#rrggbb` 하나이며 지금의 `chooseColor`로 적용된다(순환 검사 포함). 열 때 그 토큰의 현재 inline 값이 `#rrggbb`이면 그 색, 아니면 `#000000`에서 시작한다(지금과 같음).
  - popover 폭은 320px(좁은 화면은 지금처럼 `calc(100vw - 32px)` 안). 여는 위치의 left는 고정값 280이 아니라 열린 팔레트의 실제 폭으로 제한해 오른쪽이 화면 밖으로 나가지 않는다. 터치 환경에서 슬라이더·입력은 44px 대상이다.
  - 영역은 `touch-action:none`이라 터치 끌기가 스크롤로 바뀌지 않는다. `pointerdown`에서 capture하고 `pointermove`로 고르며 `pointerup`·`pointercancel`·`lostpointercapture`에서 끝낸다(`.column-size`·`.panel-size`와 같은 방식).
- HSV↔hex 변환은 `theme.js`의 작은 함수 둘이다. 색 공간을 더 두지 않는다. HSV 상태는 반올림하지 않은 값으로 들고, 숫자 입력·슬라이더는 정수로 보인다. 한 성분을 바꾸면 나머지 두 성분은 반올림 전 값을 유지한다.

### 바뀌지 않는 것

비율 슬라이더, scheme 토글, 저장·삭제·복사, 테마 패널, `쓰인 곳` 토글, 오른쪽 샘플의 구성(뱃지 라벨 `열림` 외에는 그대로이고, 샘플은 새 바탕·글자 규칙을 그대로 받는다).

### 확인

1. `go test ./cmd/theora -run '^(TestConsoleTheme|TestThemeContrast)$' -count=1` exit 0. 이 검사에는 다음이 들어 있다.
   - `TestThemeContrast`: 28개 테마 각자의 scheme에서 뱃지 글자 6종이 `대비`의 면들 위에서 4.5:1, `--text`·`--text-sub`·`--muted`가 `--bg-group` 위에서 4.5:1.
   - `console_theme_test.mjs`의 CSS 문자열 검사(이미 읽는 `console.css`):
     - 상태 뱃지 `pending`·`running`·`blocked`·`done`·`warning`의 바탕이 `var(--<상태>-bg)`(`warning`은 `--warn-bg`), 글자가 `var(--<상태>-label)`(`warning`은 `--warn-label`). `open`의 바탕이 `var(--ready-bg)`, 점이 `var(--ready)`, 글자가 `var(--ready-label)`이고 `.badge.open` 규칙 어디에도 `--accent-soft`가 없다. `.theme-sample .badge.open` 규칙이 없다.
     - 선택·hover 행 메타 글자 규칙(`.quota-meta`를 고르는 규칙)의 선택자가 `.badge` 안을 제외한다.
     - `tr.group td`의 바탕이 `var(--bg-group)`, `th`의 바탕이 `var(--bg-sub)`.
     - `tr.selected` 규칙과 `.theme-sample .theme-selected` 규칙이 `outline:1px solid var(--accent-ring)`·`outline-offset:-1px`를 가지고 `box-shadow`를 가지지 않는다. `tr.selected:focus-visible` 규칙이 `outline-offset:-2px`다.
     - `.badge :is(time,small,.muted)` 규칙이 `color:inherit`다.
   - `console_theme_test.mjs`의 샘플 검사: 샘플 표에 `tr.group` 한 줄이 머리 다음, 일반 행 앞에 있다.
   - `console_theme_test.mjs`의 편집기 검사:
     - `summary`·`details`가 0개, 묶음 제목이 위 일곱 개 순서, 줄 토큰 집합이 지금 42개 + 뱃지 글자 6개 + `--bg-group`.
     - `--warn-bg`·`--warn-icon`·`--bg-hover`·`--log-edit`·`--accent-ring`·`--bg-group`·`--warn-label`·`--line` 줄의 값 출처 글이 위 예와 같고(`--line`은 `테마 값`), `스타일시트 규칙` 글이 화면에 없다. 상태 바탕 비율 슬라이더를 40으로 옮기면 `--warn-bg` 줄 출처가 `경고 40% · 투명`이 되고, scheme을 다크로 바꾸면 다크 블록 선언 기준으로 다시 그려진다. 순환으로 되돌려진 변경 뒤에는 출처 글이 그대로다.
     - `--warn-label` 줄: `검정` → inline `#000000`, `흰색` → `#ffffff`, `자동` → inline 없음. 그 줄에는 `섞기`·`직접` 버튼과 `[data-palette]`가 없다. 자동 줄의 `.theme-color-controls`는 비어 있다.
     - 색 고르기: 영역에 `pointerdown`(capture stub과 영역 `getBoundingClientRect` stub) 뒤 `pointermove`로 오른쪽 위 끝을 고르면 채도 100·명도 100이고 `pointerup` 뒤의 `pointermove`는 값을 바꾸지 않는다. `#theme-color-input`에 `#123456`을 넣으면 inline 값과 세 숫자 입력(색상 210·채도 79·명도 34, 반올림 표시)이 맞고, `색상` 숫자 입력을 0으로 바꾸면 inline 값이 `#561212`(반올림 전 채도·명도 유지)다. 잘못된 hex(`#12`)는 inline 값을 바꾸지 않는다. popover 안에 `input[type=color]`가 없다.
2. 전체 검사는 gate가 한다. 한 줄 높이·왼쪽 정렬, 선택 행 사방 테두리(125% 배율, 선택+키보드 포커스, 가로 스크롤 양끝 포함), 좁은 화면(390px) 팔레트 위치, 터치 끌기, 그룹 행과 표 머리의 구분, 색 영역 끌기의 실제 모양과 손맛은 착륙 뒤 운영자가 화면으로 본다.

### 관측 (2026-10-21, main 606e59ae)

- `console.css` 129~135행: `.badge`의 바탕은 `--bg-sub`. `.badge.pending`·`.running`·`.blocked`·`.done,.closed,.success`는 `--<상태>-bg`를 적는데 135행 `.badge.warning{color:var(--warn)}`만 바탕이 없다. 2·273·482행이 일시정지·닫힘·중지를 `--pending-bg`로, 481행이 `.badge.open`을 `--accent-soft`(선택 바탕)·`--accent`로 둔다. `open`은 `views.js` `statusNames`에서 `열림`(Goal 열림)이다. 테마 샘플(`theme.js` `sample`)만 이 뱃지를 `읽기·시작`이라 적고, `.theme-sample .badge.open::before{background:var(--ready)}`로 샘플에서만 점을 읽기 색으로 바꾼다. 838행이 모든 상태 뱃지와 `.kind-chip` 글자를 `--text-sub`로 덮고 843행이 경고 점을 `--warn`으로 둔다. 301행 `table .badge.badge,#counts .badge.badge`가 표 안 뱃지 바탕을 투명, 글자를 `--text-sub`로 둔다. 845행이 선택·hover 행 안 메타 글자(`time` 포함)를 `--text-sub`로 둔다. `views.js`의 계정 뱃지(소진·거부 `warning`)는 안에 `time`을 가진다.
- `--warn-bg`를 쓰는 곳은 지금 `--log-edit` 별칭뿐이다. 다른 `-bg`의 쓰임: `--pending-bg` 일시정지·닫힘·중지 뱃지와 `.kind-chip` 기본, `--ready-bg` `.kind-start`·`--log-read`, `--running-bg` `--log-cmd`, `--blocked-bg` `.halt::before`·`--danger-bg`·`--log-flag`, `--done-bg` `.kind-note`·`.design-choice-done`·`--log-submit`.
- 앞선 초안(경고 바탕만 고치는 안)의 리뷰 계산: `rust` 테마에서 선택된 소진·거부 계정 뱃지(선택 행 `--accent-soft`)에 `--warn-bg`를 얹으면 지금 글자 `--text-sub`의 대비가 3.73:1로 4.5:1에 못 미친다.
- 표: 115행 `table{border-collapse:collapse}`, 117행 `th{…background:var(--bg-sub)}`, 118행 `th,td{border-bottom:1px solid var(--line)}`, 123행 `tr.selected,tr[data-task].selected{background:var(--accent-soft);box-shadow:inset 0 0 0 1px var(--accent-ring)}`, 124행 `tr.group td{background:var(--bg-sub);…}`. 300행 `tr[tabindex]:focus-visible{outline:2px solid var(--accent-ring);outline-offset:2px}`. 실행 중 콘솔(DPR 1.25)에서 선택 행의 `td` 경계선은 0.8px이며 사용자 화면에서 위 테두리만 보이지 않는다. 같은 행에 `box-shadow` 대신 `outline:1px solid var(--accent-ring);outline-offset:-1px`를 inline으로 넣으면 네 변이 그려진다(앱 브라우저, 확대 정밀도 한계로 위 변 픽셀은 육안 확인 수준). 테마 샘플 선택 행은 1012행 같은 `box-shadow` 꼴이다.
- `cmd/theora/console/theme.js`:
  - 3~25행 `tokens`: `[키, 이름, 쓰임새, 묶음, 근원, 섞기]`. 묶음은 바탕·선·글자·강조·상태 다섯이고, 근원이 있는 토큰은 근원 줄 아래 `<details><summary>파생 n</summary>`로 접힌다. `--log-*`는 근원이 상태라 `수정 로그`가 `경고` 아래 접힌다.
  - 96행 `mixParts`는 선언을 못 풀면 섞기 편집용 기본값을 돌려준다. 그래서 고정색 보정(예 peach `--warn-icon`, mint `--add-text`)이나 별칭(`--accent-ring`, 일부 테마 `--danger-fill`)의 출처로 쓸 수 없다. 85행 `ruleMix`는 별칭 한 단계와 두 `color-mix` 꼴을 푼다. 65행 `declarations`는 `:root`·`:root,[data-theme]`·현재 scheme·base 테마 블록 선언을 합친다.
  - 119행 `controls`가 자동이면 `<small>스타일시트 규칙</small>`을 그린다. 125행 `row`의 머리는 이름 버튼(`data-palette`)·`쓰인 곳`·모드 세그먼트, 그 아래 `.theme-color-controls`와 `[data-cycle]` 경고 줄이다.
  - 모드 변경(162행)은 그 줄의 controls와 모드 버튼만, 팔레트 선택(`chooseColor`, 199행)은 그 줄만, 비율(209행)·scheme(217행)은 슬라이더만 다시 그린다.
  - 133행 `settingsTheme`의 팔레트는 `<div id="theme-palette" popover>` 안 견본 목록과 `<label>직접 색<input type="color" id="theme-color-input"></label>`이다. `console.css` 1017행 `#theme-palette{…width:240px…}`, 1019행 견본 28px.
- `console.css` 94행 `button,.btn{…justify-content:center…}`를 1000행 `.theme-color-name{display:flex;…}`이 덮지 않아 이름·쓰임새가 버튼 가운데로 몰린다. 998행 `.theme-color{padding:8px 0}`, 1003행 `.theme-color-controls{padding:4px}`, 1007·1008행 `details`·`summary` 규칙.
- `console_theme_test.mjs` 24~34행이 토큰 집합과 `파생 n` 요약 목록을 본다. 16·42·74행이 `#theme-color-input`에 값을 넣고 `input` 이벤트로 색을 고른다.
- UI 표준 59행 "상태 라벨 글자는 `--text-sub`", §5.3 "표·요약 안: 점 + 라벨(`--text-sub`), 배경 없음"과 "상태 태그"(상세 머리 `.status-tag`, `--bg-active` + `--text`). 뱃지의 바탕·글자 규정은 따로 없다. §3.1 28행 `--bg-sub` 쓰임새에 그룹 행이 있다. 201행 "선택은 `--accent-soft` 전체 틴트 + 1px `--accent-ring` 안쪽 테두리(사방)". DESIGN `docs/core/design/18-console.md` §18.9 `/settings/theme` 단락이 "바탕·선·글자·강조·상태 … 근원 아래 파생 토큰은 개수를 적은 details로 접는다", 팔레트가 "견본과 색 입력"이라고 적는다.

## 1. 부족한 것

1. 경고 뱃지만 상태 연한 바탕 규칙에서 빠져 있고, 열림 뱃지는 선택 바탕을 빌려 쓴다. 이를 잡을 검사가 없다.
2. 뱃지 글자가 모든 상태에 `--text-sub` 하나로 묶여 있어 뱃지마다 고를 수 없고, 바탕을 고친 뒤 선택 행 위 대비가 기준 아래로 떨어지는 조합이 생긴다(뱃지 안 `time` 포함). 뱃지 글자 대비를 세는 검사도 없다.
3. 표 머리와 그룹 행이 같은 토큰이라 따로 정할 수 없다.
4. 선택 행 테두리가 표 칸 경계선에 덮여 위 변이 사라진다.
5. 편집기 목록이 "어디서 계산되는가"로 묶이고 접혀 있어, 쓰이는 자리로 찾을 수 없다(`수정 로그`가 `경고` 아래).
6. 자동인 줄이 값의 출처를 말하지 않고(`스타일시트 규칙`), 이름이 가운데로 몰리며, 빈 줄 두 개가 줄을 두껍게 만든다.
7. 색 고르기가 작은 브라우저 기본 입력 하나라 크게 보거나 수치로 세세히 조절할 수 없다.

## 2. Task

### badge-label — 상태 뱃지에 자기 바탕과 뱃지별 글자색을 준다

읽을 것: 이 설계 §0의 `뱃지`와 `확인` 1, UI 표준 §3.1·§3.2·§3.9·§5.3, DESIGN §18.9의 `/settings/theme` 단락, `console.css` 1~40행·129~135행·273·301·481·482·838~845행·`.theme-sample` 규칙, `cmd/theora/console_theme_contrast_test.go`.

- `cmd/theora/console/console.css`:
  - `:root,[data-theme]` 블록에 `--<상태>-label:var(--text)` 6개.
  - `.badge.warning`에 `background:var(--warn-bg)`.
  - `.badge.open`을 `background:var(--ready-bg)`로, 점을 `--ready`로 바꾸고 샘플 전용 점 규칙을 지운다.
  - 상태 뱃지 글자: 838행의 상태 뱃지 부분을 상태별 `--<상태>-label`로 바꾸고(열림은 `--ready-label`), 클래스 없는 `.badge`와 `.kind-chip`은 `--text-sub`로 남긴다. 129~135·273·482행에 남은 상태 글자색 선언은 838행이 덮어 쓰이지 않으므로 지운다. 301행 표 규칙은 그대로다.
  - 845행 메타 글자 규칙의 고르는 글자 쪽에 `:not(.badge *)`를 더하고, `.badge :is(time,small,.muted){color:inherit}`를 둔다.
  - `TestThemeContrast`가 미달로 잡는 테마만 그 블록에 `--<상태>-label` 보정값.
- `cmd/theora/console_theme_contrast_test.go`: §0 `대비`의 조합을 더한다. 기존 합성(`themeOver`)·대비(`themeRatio`) 함수를 쓴다.
- `cmd/theora/console/theme.js` `sample`: 뱃지 줄의 `['open','읽기·시작']`을 `['open','열림']`으로.
- `cmd/theora/console_theme_test.mjs`: 확인 1의 CSS 문자열 검사 중 뱃지·메타 글자 항목.
- `docs/core/ui-design-standard.md`: 59행 문장을 "표·요약 안의 상태 라벨 글자는 `--text-sub`, 상태 뱃지 글자는 `--<상태>-label`(기본 `--text`)"로, §3.2 표 아래에 뱃지 글자 토큰 6개와 대응 뱃지, §3.2 `--ready` 설명을 "열림 뱃지와 읽기 로그(`--log-read`)·시작 칩(`kind-start`) 색"으로, §5.3에 "상태 뱃지: 연한 바탕 `--<상태>-bg`(열림은 `--ready-bg`), 글자 `--<상태>-label`(뱃지 안 시간·메타 글자도 같음), 앞에 색 점. 표·요약 안에서는 바탕 없이 위 항목을 따른다", §3.9의 대비 조합 목록에 뱃지 글자 조합.
- `docs/core/design/18-console.md` §18.9 `/settings/theme` 단락: 샘플 문장의 "상태 뱃지"를 "상태 뱃지(대기·열림·실행 중·막힘·완료·경고, 실제 상태 이름)"로.

리뷰 전 필수 검사: `go test ./cmd/theora -run '^(TestConsoleTheme|TestThemeContrast)$' -count=1`. 전체 검사는 gate가 한다.

### table-colors — 그룹 행 바탕을 나누고 선택 행 테두리를 사방으로 그린다

읽을 것: 이 설계 §0의 `표`와 `확인` 1, DESIGN §18.9의 `/settings/theme` 단락, UI 표준 §3.1·§3.9·§5.1~§5.2와 201행, `console.css` 115~124행·255행·300행·`.theme-sample .theme-selected`, `theme.js` `sample`, `cmd/theora/console_theme_contrast_test.go`.

- `cmd/theora/console/console.css`: `:root,[data-theme]` 블록에 `--bg-group:color-mix(in srgb, var(--bg-sub) 50%, var(--bg))`. `tr.group td`의 바탕을 `var(--bg-group)`으로. `tr.selected,tr[data-task].selected`와 `.theme-sample .theme-selected`의 `box-shadow:inset 0 0 0 1px var(--accent-ring)`를 `outline:1px solid var(--accent-ring);outline-offset:-1px`로. 300행 뒤에 `tr.selected:focus-visible,tr[data-task].selected:focus-visible{outline:2px solid var(--accent-ring);outline-offset:-2px}`. `TestThemeContrast`가 미달로 잡는 테마만 그 블록에 `--bg-group` 보정값.
- `cmd/theora/console/theme.js` `sample`: 표 머리 다음에 그룹 행 하나(`<tr class="group"><td colspan="2">` 상태 점 + `실행 중` + 개수 `1`)를 둔다.
- `cmd/theora/console_theme_contrast_test.go`: 글자 면에 `--bg-group`.
- `cmd/theora/console_theme_test.mjs`: 확인 1의 CSS 문자열 검사 중 표 항목과 샘플 그룹 행 검사.
- `docs/core/design/18-console.md` §18.9 `/settings/theme` 단락: 샘플 문장의 "표의 일반/선택 행"을 "표의 머리·그룹 행·일반/선택 행"으로.
- `docs/core/ui-design-standard.md`: §3.1 `--bg-sub` 쓰임새에서 그룹 행을 빼고 `--bg-group` 행("보조 배경 50% + 기본 배경", 그룹 행)을 더한다. §5.2 그룹 행의 `--bg-sub`를 `--bg-group`으로. 201행 선택 설명에 "테두리는 `outline` -1px로 그린다(표 칸 경계선 위에 보이도록)"를 붙인다 바깥 포커스 외곽선 규칙·중첩 규칙·검수 항목(321·334·395행 부근)에 "선택된 표 행의 키보드 포커스는 안쪽 2px 링(`outline-offset:-2px`)" 예외를 넣는다. §3.9 글자 면 목록에 `--bg-group`.

리뷰 전 필수 검사: `go test ./cmd/theora -run '^(TestConsoleTheme|TestThemeContrast)$' -count=1`. 전체 검사는 gate가 한다.

### theme-list — 편집기 목록을 쓰이는 자리별 한 줄로 바꾼다

선행: `badge-label`, `table-colors`.

읽을 것: 이 설계 §0의 `편집기 목록`과 `확인` 1, DESIGN §18.9의 `/settings/theme` 단락, UI 표준 §5(세그먼트·버튼), `cmd/theora/console/theme.js` 전부, `console.css` 990~1025행.

- `cmd/theora/console/theme.js`:
  - `tokens`의 묶음을 §0의 일곱 묶음과 순서로 바꾸고 `--bg-group`과 `--<상태>-label` 6개를 더한다. 묶음 순서가 곧 화면 순서가 되게 하고 `<details>`를 그리지 않는다. 섞기 초기값 정보(`mix`)는 `mixParts`에 계속 쓴다.
  - 쓰임새 글을 §0대로 고친다.
  - 값 출처 함수 하나: 토큰 키 → 글. `declarations()`의 값을 §0 규칙(별칭 따라가기 → 이름, `ruleMix` → 비율 글, 그 밖 → `테마 값`)으로. 자동 줄 머리줄에 그리고, `update`가 성공한 뒤와 scheme 전환 뒤 모든 자동 줄의 출처를 다시 그린다. `controls`는 섞기·직접에서만 내용을 낸다.
  - 뱃지 글자 줄: 모드 세그먼트 `자동 | 검정 | 흰색`, `mode`·클릭 처리가 `#000000`·`#ffffff`·없음을 오간다(기존 `update` 경유). 이 줄의 이름·견본은 `data-palette` 없이 그린다.
- `cmd/theora/console/console.css`(테마 편집기 규칙만): 이름 버튼 `justify-content:flex-start`, 줄 여백 4px, 빈 `[data-cycle]`과 빈 `.theme-color-controls`가 높이를 차지하지 않게, `details`·`summary` 규칙과 터치 블록의 `summary` 부분 삭제.
- `cmd/theora/console_theme_test.mjs`: 24~34행의 토큰·요약 검사를 확인 1의 편집기 검사(색 고르기 항목 제외)로 바꾼다.
- `docs/core/design/18-console.md` §18.9 `/settings/theme` 단락: 목록 문장을 "왼쪽 목록은 바탕·선·글자·버튼·점·아이콘·뱃지·로그 태그 묶음으로 쓰이는 자리별 토큰을 접지 않고 보이며, 줄마다 이름·쓰임새와 자동일 때 현재 테마 선언에서 읽은 값 출처(근원·비율 또는 테마 값)를 한 줄로 보인다. 뱃지 글자 줄은 자동·검정·흰색이며 팔레트를 열지 않는다."로 고친다.

리뷰 전 필수 검사: `go test ./cmd/theora -run '^TestConsoleTheme$' -count=1`. 전체 검사는 gate가 한다.

### color-picker — 팔레트의 직접 색을 큰 색 고르기로 바꾼다

읽을 것: 이 설계 §0의 `색 고르기`와 `확인` 1의 색 고르기 항목, DESIGN §18.9의 `/settings/theme` 단락, UI 표준 §5와 터치 대상 규정, `cmd/theora/console/theme.js` `settingsTheme`·`openPalette`·`chooseColor`·`input` 처리, `console.css`의 `#theme-palette`·`.theme-palette-colors` 규칙.

- `cmd/theora/console/theme.js`: 팔레트 마크업의 `<input type="color">`를 §0의 영역·세 줄(range + number)·hex 입력(`#theme-color-input`, `type="text"`)으로 바꾼다. HSV↔hex 함수 둘. 영역은 포인터 누름·끌기(`setPointerCapture`)로 채도·명도를, 슬라이더·숫자 입력·hex는 `input` 이벤트로 같은 HSV 상태를 바꾸고, 바뀔 때마다 `#rrggbb`를 `chooseColor`에 넘긴 뒤 다른 조작부 값을 맞춘다. 열 때 시작 색은 지금 규칙과 같다.
- `cmd/theora/console/theme.js` `openPalette`: left 제한을 `palette.getBoundingClientRect().width` 기준으로.
- `cmd/theora/console/console.css`: `#theme-palette` 폭 320px, 영역 높이 160px와 그라디언트(색상 배경 위 흰→투명 가로, 투명→검정 세로), 표시점, 영역 `touch-action:none`, 터치 블록의 44px 대상.
- `cmd/theora/console_theme_test.mjs`: 확인 1의 색 고르기 항목. 기존 `#theme-color-input` 사용(16·42·74행)은 hex 입력으로 그대로 동작해야 한다.
- `docs/core/design/18-console.md` §18.9 `/settings/theme` 단락: 팔레트 문장의 "견본과 색 입력"을 "견본과 채도·명도 영역, 색상·채도·명도 슬라이더와 숫자 입력, hex 입력"으로.

리뷰 전 필수 검사: `go test ./cmd/theora -run '^TestConsoleTheme$' -count=1`. 전체 검사는 gate가 한다.
