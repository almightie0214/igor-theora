# 표 열을 내용 폭으로 시작하고 캐시 적중을 보인다 (table-fit)

## 0. 결과

**원래 요청 (사용자, 2026-10-22)**
- 사용량 표 캡처를 보고: "테이블 컬럼의 초기설정이 너무 자유로워. 컬럼 resize 손잡이도 안보이고."
- 이어서: "cache hit %도 표시하고 싶어."

**사람이 정한 것**
- 범위: 공통 표 틀(`table.js`)로 그리는 모든 표.
- 내용 맞춤은 폭이 저장되지 않은 열만 한다. 사용자가 끌어 저장한 폭은 그대로 이긴다.
- 손잡이는 늘 보이게 하고, 머리 글자가 열보다 길면 열 안에서 말줄임한다.
- 캐시 적중은 사용량 표의 열과 머리 합계 줄에 보인다.

**계기 (직접 잰 관찰, 2026-10-22 실제 `/usage`)**
- table-unify 설계 §2 "새 열의 폭"이 기본 폭을 최소 폭과 같게 정했다. 그래서 사용량 표의 숫자 열이 64px로 시작한다. `6,181,001,367` 같은 값이 `146,…`으로 잘리고, `전체 입력 (캐시 포함)` 머리는 88px가 필요한데 64px라 옆 머리와 겹친다. 남는 폭은 모두 첫 열(Goal)이 받는다.
- 손잡이 선은 `.column-size::after`의 1px `--line`이다(`console.css:268`). light 테마에서 `#e6e6ea` 선이 머리 배경 `#f7f7f8` 위에 있어 사실상 보이지 않는다. 머리 글자가 열보다 넓으면 글자가 손잡이 위를 덮는다.
- 사용량 행에는 이미 `uncached`와 `input`(캐시 포함 전체 입력)이 있다. 캐시 적중률은 서버 변경 없이 `(input − uncached) / input`으로 계산된다. 캡처의 합계로는 93.0%다.

**결과 (관찰할 상태)**
- **처음 폭은 내용에 맞는다.** 폭이 저장되지 않은 고정 열(남는 폭 열이 아닌 열)은 표가 처음 맞춰질 때 그 열의 머리(정렬 버튼·chevron·필터 버튼·손잡이 자리 포함)와 칸 중 가장 넓은 내용 폭으로 시작한다. 이 값은 그 열의 최소 폭 이상, 320px 이하로 자른다. 남는 폭 열은 지금처럼 나머지를 받는다. 영역이 모자라면 지금의 비례 축소(`fitWidths`)가 그대로 적용된다.
- 저장된 열은 저장값을 쓴다. 손잡이로 저장하는 규칙·저장 키·페이지 메모리 규칙은 바꾸지 않는다.
- 내용 폭은 표 DOM이 새로 들어와 처음 폭을 맞출 때 한 번 재고 그 표 DOM에 붙여 둔다. 영역 크기가 바뀌어 다시 맞출 때는 다시 재지 않는다. 표를 다시 그리면(새 DOM) 다시 잰다. 칸만 바꾸는 갱신은 다시 재지 않는다.
- 잴 수 없으면(잰 값이 0이거나 숫자가 아니면) 지금처럼 정의의 `width`(없으면 `min`)를 쓴다.
- **손잡이가 보인다.** 경계 선은 늘 1px `--line-strong`이고, 손잡이에 hover·포커스가 있거나 끄는 중이면 `--accent`다. 머리 글자가 열보다 넓으면 그 열 안에서 `…`로 줄이고 손잡이를 덮지 않으며, 정렬 버튼의 `title`이 전체 머리 글자를 보인다.
- **캐시 적중이 보인다.** 사용량 표(Goal별·역할별·모델별)에 `전체 입력 (캐시 포함)` 바로 뒤 `캐시 적중` 열이 있다. 값은 `input > 0`이면 `(input − uncached) / input`을 소수 한 자리 %로(`93.0%`), 아니면 `—`다. 정렬은 서식 없는 `data-sort-value`(비율 숫자, `—`는 빈 값)로 한다. 머리 합계 줄(`usageSummary`)은 `전체 입력 (캐시 포함) …` 뒤에 `캐시 적중 93.0%`를 같은 규칙으로 보인다.

**확인 방법**
- **리뷰 전 필수** (담당: Task 구현자, 환경: attempt worktree의 엔진 candidate gate)
  - 명령: `go test ./cmd/theora -run '^TestConsoleTables$' -count=1` exit 0. 이 테스트가 `console_table_test.mjs`와 `console_table_views_test.mjs`를 돌린다. designer가 2026-10-22 현재 main에서 그대로 실행해 exit 0을 확인했다.
  - 단언할 내용(가짜 DOM이 돌려주는 머리 폭을 내용 폭으로 쓴다):
    1. 저장값이 없는 표에서 고정 열은 잰 내용 폭을 받고, 최소 폭보다 작은 값은 최소 폭으로, 320보다 큰 값은 320으로 잘린다. 남는 폭 열이 나머지를 받아 합계는 영역 폭이다.
    2. 저장값이 있는 열은 잰 값과 다른 저장값을 그대로 쓴다.
    3. 영역 폭만 바뀐 다시 맞춤은 내용 폭을 다시 재지 않는다(잰 횟수가 늘지 않는다).
    4. 사용량 표의 머리 목록에 `캐시 적중`이 `전체 입력 (캐시 포함)` 바로 뒤에 있고, `input 1000 · uncached 70` 행의 칸 글자는 `93.0%`, `input 0` 행은 `—`다. 캐시 적중 머리를 누르면 비율 순으로 정렬된다. `usageSummary`의 글자에 `캐시 적중 93.0%`가 있다.
  - 전체 검사는 gate가 한다.
- **착륙 뒤 운영 관찰** (담당: 운영자, 환경: 실제 브라우저의 새 판본)
  - 저장 폭이 없는 상태에서 `/usage` Goal별·역할별·모델별과 보드·작업 이력을 1440px light/dark로 캡처해 숫자가 잘리지 않고 머리가 겹치지 않으며 경계 선이 보이는지 본다. 결과는 `.theora/evidence/table-fit/`에 둔다.
- 화면을 바꾸는 Goal이므로 모양은 [UI 디자인 표준](../core/ui-design-standard.md) §4(표)·§5.1을 따른다.

## 1. 부족한 것

- 1-1. 처음 폭이 내용을 보지 않는다. `fitWidths`의 기본값은 `saved[key] ?? column.width`다(`cmd/theora/console/table.js:74`). table-unify가 더한 열은 `width`가 최소 폭과 같아 숫자·긴 머리가 잘린다.
- 1-2. `bindSizing`의 `fit`(`table.js:222`)과 `begin`(`table.js:256`)이 내용 폭을 재거나 기억하는 자리가 없다.
- 1-3. 손잡이 선이 `--line`이라 머리 배경 위에서 보이지 않는다(`console.css:268`). hover·포커스·끄는 중의 표시가 없다.
- 1-4. 머리 글자가 열보다 넓으면 말줄임 없이 넘쳐 손잡이를 덮는다. 정렬 버튼은 `inline-flex`(`console.css:94`)이고 라벨은 버튼의 직접 텍스트라(`table.js:98`, `drawHead`의 `table.js:213`) `text-overflow`만으로는 `…`가 나오지 않는다.
- 1-5. 사용량 표와 머리 합계에 캐시 적중이 없다(`cmd/theora/console/views.js:644-660`).
- 1-6. DESIGN §18.4 열 폭 항목(`docs/core/design/18-console.md:81`)이 "기존 네 표의 최소 폭·기본 폭은 유지한다"만 적고 내용 맞춤을 적지 않는다. §18.8 사용량 단락(`18-console.md:181`)의 열 목록에 캐시 적중이 없다.
- 1-7. UI 디자인 표준 §5.1(`docs/core/ui-design-standard.md:219` 근처)이 표 경계 손잡이의 모양을 적지 않는다.
- 1-8. `docs/core/TESTS.md:274`의 ConsoleTables 계약이 내용 맞춤과 캐시 적중을 적지 않는다.
- 1-9. `console_table_views_test.mjs`의 사용량 검사는 머리 목록과 숫자 열 목록을 고정해 새 열을 반영하지 않는다(`console_table_views_test.mjs:90-98`).

## 2. Task

**`table-fit` — 표 열을 내용 폭으로 시작하고 캐시 적중을 보인다** — §0 전부. 부족한 것 1-1~1-9.

- `cmd/theora/console/table.js`
  - 표마다 내용 폭을 한 번 잰다. 권장 방법: 표에 잠시 인라인 `table-layout:auto; width:max-content; min-width:0`을 주고 colgroup의 `width`를 뗀 상태에서 각 열 머리 `th`의 폭을 읽은 뒤 인라인 스타일과 colgroup을 되돌린다. 브라우저가 자동 배치로 머리·칸 중 가장 넓은 내용 폭을 계산한다. 같은 결과를 내는 더 짧은 방법이면 써도 된다.
  - 잰 값은 표 DOM 기준 WeakMap(지금의 `drawn`처럼)에 둔다. 영역 크기 변화로 다시 맞출 때는 그 값을 다시 쓴다.
  - 기본 폭 = 저장값 ?? clamp(잰 값, min, 320) ?? `width` ?? `min`. `fitWidths`가 이 기본 폭을 받게 하고, 나머지 비례 축소·저장·경계 규칙은 바꾸지 않는다. 320은 모듈 상수 하나로 둔다.
  - 표 정의의 `width` 값은 지우지 않는다(잴 수 없을 때의 값이다).
- `cmd/theora/console/console.css`
  - `.column-size::after`의 선을 `--line-strong`으로, `.column-size:is(:hover,:focus-visible)::after`와 끄는 중인 손잡이는 `--accent`로 한다.
  - 정렬 버튼(`.column-sort`, 지금 `inline-flex`)은 `min-width:0`으로 줄어들 수 있게 하고, 버튼 안의 라벨 span(`.clip`과 같은 `display:block; overflow:hidden; text-overflow:ellipsis; white-space:nowrap; min-width:0`)이 말줄임된다. chevron과 필터 버튼은 `flex:none`으로 줄지 않는다. 표 머리 높이와 정렬·필터 버튼 동작은 바꾸지 않는다.
- `cmd/theora/console/table.js`: `columnHead`와 `drawHead`(라벨을 다시 쓰는 곳) 모두 정렬 버튼의 머리 글자를 라벨 span 하나로 감싸고 chevron은 그 span 밖에 둔다. 정렬 버튼에 `title="<머리 글자>"`를 둔다. 정렬하지 않는 머리(글자만 있는 `th`)도 같은 라벨 span으로 감싼다.
- `cmd/theora/console/views.js`
  - `usage`: `input` 뒤에 `['cache','캐시 적중']` 열을 넣는다. 칸은 `numericCell('cache', 비율 또는 '', '93.0%' 또는 '—')`. 열 정의는 다른 숫자 열과 같은 `min:64,width:64`, `saved`에 포함한다.
  - `usageSummary`: `input` 뒤에 `캐시 적중 <값>`을 같은 규칙으로 넣는다.
- `docs/core/design/18-console.md`
  - §18.4 열 폭 항목(81행): "기존 네 표의 최소 폭·기본 폭은 유지한다. 기본 폭이 최소 폭인 동작 열은 먼저 넓힌 뒤에야 폭을 내줄 수 있다."를 "폭을 저장하지 않은 고정 열은 표 DOM이 처음 맞춰질 때 머리와 칸 중 가장 넓은 내용 폭(최소 폭~320)으로 시작하고, 그 값은 그 DOM에 두어 영역 크기 변화로 다시 맞출 때 다시 재지 않는다. 잴 수 없으면 정의의 기본 폭을 쓴다. 저장한 폭은 내용 폭보다 앞선다."로 바꾼다. 경계 항목(77행)에 "경계 선은 늘 보이는 1px `--line-strong`이고 hover·포커스·끄는 중에는 `--accent`다. 머리 글자는 열 안에서 말줄임하고 전체 글자는 정렬 버튼의 title이다."를 더한다.
  - §18.8 사용량 단락(181행): 열 목록의 `전체 입력(캐시 포함)` 뒤에 "캐시 적중(`(input − uncached) / input`, 소수 한 자리 %, 입력이 0이면 —)"을 넣고, 머리 합계 줄도 캐시 적중을 보인다고 적는다.
- `docs/core/ui-design-standard.md` §5.1 머리 정렬 항목 뒤에: "**열 경계**: 손잡이 선은 1px `--line-strong`으로 늘 보이고 hover·포커스·끄는 중에는 `--accent`입니다. 머리 글자는 열 안에서 말줄임합니다."
- `docs/core/TESTS.md` 274행 ConsoleTables 계약 끝에 "폭을 저장하지 않은 고정 열은 잰 내용 폭(최소~320)으로 시작하고 영역 변화로는 다시 재지 않으며, 사용량 표는 캐시 적중을 보인다."를 더한다. 근거 절은 그대로다(§18.4·§18.8 포함).
- `cmd/theora/console_table_test.mjs`: §0 단언 1~3. 가짜 `th`가 내용 폭을 돌려주게 하고, 잰 횟수를 센다.
- `cmd/theora/console_table_views_test.mjs`: §0 단언 4. 기존 사용량 검사의 머리·열 목록에 `캐시 적중`/`cache`를 넣는다. 새 테스트 파일·새 Go 테스트는 만들지 않는다.
- 변경 허용 경로: `cmd/theora/console/table.js`, `cmd/theora/console/console.css`, `cmd/theora/console/views.js`, `cmd/theora/console_table_test.mjs`, `cmd/theora/console_table_views_test.mjs`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`.
- touches: 위와 같다.
- 리뷰 전 필수 검사: `go test ./cmd/theora -run '^TestConsoleTables$' -count=1`. 전체 검사는 gate가 한다.
- 읽을 DESIGN 절: §18.4 "표"(`18-console.md` 73~82행), §18.8 사용량 단락(181·183행), §3.3 테스트 규칙, UI 디자인 표준 §4 표·§5.1.
- deps: `table-unify/goal-review` (같은 파일을 고치는 table-unify가 끝난 base에서 시작한다).

## 3. 다른 Goal과의 관계

- `table-unify`(G-297): 이 Goal은 그 Goal의 "따로 바꾸고 싶은 것은 모두 맞춘 뒤 다른 Goal에서 한다"에 따른 후속이다. 교차 선행 `table-unify/goal-review`.
- `role-model-tables`(G-309)의 model-table·role-table도 `table.js`·`views.js`·`console.css`를 고친다. 선행은 두지 않는다. 같은 파일은 엔진의 파일 대기와 충돌 round가 푼다. 그 Goal이 새로 더하는 표도 정의의 `width`를 그대로 두면 이 Goal의 내용 맞춤을 받는다.

## 4. 착륙 뒤 운영자 확인

- §0의 운영 관찰. 캡처는 `.theora/evidence/table-fit/`에 둔다.
