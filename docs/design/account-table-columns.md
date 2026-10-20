# 계정 표의 막대를 맞추고 열 폭을 조절한다 (account-table-columns)

설정 › Provider 계정 표에서 모든 한도 창의 막대는 같은 가로 위치에서 시작하고 같은 위치에서 끝나며, 운영자는 이 표의 열 폭을 드래그나 키보드로 바꿀 수 있고 바꾼 폭은 다시 열어도 남는다.

## 0. 결과

**요청.**
- "bar 정렬좀 하고싶어. 앞뒤로 길이가 다른 텍스트가 있어도 같은 곳에서 시작해서 같은 곳에서 끝날 수 있게."
- 첨부 화면은 설정 › Provider 계정이다. 다음 막대들의 시작점과 끝점이 서로 다르다.
  - `5h`·`1주`·`1주 · Fable` 칩 뒤의 막대
  - `4일 후`·`1시간 39분 후` 앞의 막대
- 이어서 "그에 더해서 테이블 컬럼 resize도 가능했으면 좋겠어."라고 했다.

**사용자 결정.**
- 정렬 방식은 고정 폭 칸이다. 기간 칸은 `1주 · Fable`이 들어가는 폭으로 고정한다. 더 긴 이름은 말줄임하고 툴팁으로 전체를 보인다. 사용률·칩·리셋 칸도 고정 폭이다.
- 열 폭 조절은 Provider 계정 표에만 넣는다.

**결과(관찰 가능한 상태).** 운영자가 설정 › Provider 계정을 열면 다음과 같다.
1. Codex·Claude·xAI 계정의 모든 한도 창 줄에서 막대는 같은 가로 위치에서 시작하고 같은 위치에서 끝난다. 계정이 달라도 같다.
   - 기간 칩, 사용률, `건너뜀`·`크레딧` 칩, 리셋 문구의 길이는 막대 위치를 바꾸지 않는다.
   - 기간 칩·사용률·리셋 문구도 각자 세로로 줄이 맞다.
   - 칩이 없는 줄도 칩 자리를 비워 둔다.
2. `1주 · Fable`보다 긴 기간 이름은 말줄임된다. 마우스를 올리거나 키보드로 포커스하면 전체 이름이 툴팁으로 보인다.
3. 표 머리의 `계정`·`상세` 오른쪽 경계에 열 너비 손잡이가 있다.
   - 드래그, 또는 화살표·Shift+화살표·Home/End로 폭을 바꾼다. Enter로 확정하고 Esc로 취소한다.
   - 바꾼 폭은 설정을 다시 그리거나 새로고침해도 남는다.
   - 남는 폭은 `사용량` 열이 받으므로 막대 길이만 달라진다. 1의 정렬은 유지된다.
4. 폭을 조절하는 도중에 설정 다시 읽기가 와도 표와 손잡이가 바뀌지 않는다. 조절이 끝나면 새 값으로 그린다.

**확인 방법.**
1. `리뷰 전 필수`
   - 담당·환경: 구현자, Task worktree.
   - 실행: `go test ./cmd/theora -run 'TestConsoleTables|TestConsoleSettings' -count=1`.
   - 관찰 결과: §6 Task의 완료 조건 테스트가 다음을 단언한다.
     - 계정 표 폭의 키보드 조절이 저장되고, 작업 표의 저장 값과 섞이지 않는다.
     - 잘못 저장된 값이면 기본값을 쓴다.
     - 영역이 좁아져도 저장 폭을 덮지 않는다.
     - 손잡이는 계정·상세에만 있다.
     - 다시 그린 표에는 저장 폭을 영역에 맞춘 값이 들어가고, 저장 값은 그대로다.
     - 조절 중의 설정 다시 읽기는 끝난 뒤 그린다.
     - 긴 기간 이름 전체가 포커스 가능한 툴팁으로 남는다.
   - 남는 증거: run 기록의 테스트 출력.
   - 막대 정렬 자체는 픽셀 배치다. DESIGN §3.3은 자동 테스트로 픽셀 배치를 단언하지 않으므로 아래 운영 관찰로 본다.
2. `착륙 뒤 운영 관찰`
   - 담당·환경: 운영 세션이 REVIEW-PROTOCOL §8에 따라 진행한다. headless Chromium/Edge에서 1440×900, 1024×768, 390×844 × 라이트·다크로 설정 › Provider 계정을 캡처한다.
   - 관찰 결과:
     - 모든 창 줄의 막대 양 끝이 세로로 일직선이다. `건너뜀` 칩이 있는 줄과 없는 줄도 같다.
     - `23시간 59분 후` 길이의 리셋 문구와 `100%`가 잘리지 않는다.
     - `계정` 손잡이를 넓히고 좁힌 뒤에도 막대 양 끝이 일직선이다.
     - 390 폭에서는 표 안 가로 스크롤이 생긴다.
   - 남는 증거: `.theora/evidence/account-table-columns/`의 캡처와 확인·미확인 항목 목록. 캡처는 사용자에게 보낸다.

## 1. 부족한 것

1. 막대 위치가 앞뒤 글자 길이에 따라 바뀐다.
   - `cmd/theora/console/views.js:566`의 `quotaCells`는 창마다 `.quota-line` 안에 다음을 차례로 둔다.
     - 기간 `<span class="chip">`
     - `progress`
     - 사용률 `strong`
     - 조건부 `quotaSkipChip`
     - 값 `small`
     - 리셋 `small.quota-reset`
   - `.quota-line`은 flex이고 막대가 `flex:1`로 남는 폭을 모두 받는다(`console.css:433-434`). 사용률은 `min-width:40px`뿐이다(`console.css:435`). 그래서 칩·리셋 글자의 폭이 막대의 시작·끝을 밀어낸다.
   - `quotaSkipChip`은 100% 이상이고 리셋 전일 때만 요소를 만든다(`views.js:561`). 그래서 칩이 붙은 줄만 막대 끝이 앞으로 당겨진다.
   - 리셋 칸은 `flex:none`이고 줄어들지 않는다(`console.css:415`).
2. 줄 안에 항상 빈 값 칸이 있다.
   - `quotaValue`는 `w.used`·`w.limit`가 있을 때만 글자를 만든다(`views.js:558`).
   - 화면이 받는 창은 `store.QuotaWindow`(label·used_percent·resets_at·severity)이다(`core/store/quotas.go:24-29`, `cmd/theora/console_settings.go:51`). used·limit 필드가 없다. 그래서 이 `small`은 늘 비어 있다.
3. 기간 이름의 길이를 미리 알 수 없고, 잘렸을 때 전체를 볼 곳이 없다.
   - Codex는 `"1주 · " + name`으로 모델 이름을 붙인다(`core/codex/quota.go:177`). Claude는 `1주 · Fable`이다(`core/claude/quota.go:54`).
   - 계정 표의 말줄임 규칙은 `.quota-line small`에만 있다(`console.css:538`). 기간 칩에는 전체 이름 툴팁이 없다.
   - 재사용: 포커스 가능한 툴팁 형식 `tabindex="0" data-tip`이 있다(`views.js:314`, `views.js:328`).
4. 열 폭 조절이 작업 표에만 묶여 있다.
   - `table.js`의 열·화면 정의는 작업 표 셋뿐이다(`cmd/theora/console/table.js:2-11`).
   - 저장 대상 열 목록은 `readWidths` 안에 작업 표 기준으로 박혀 있다(`table.js:19`).
   - 남는 폭 열은 `task`로 고정되어 있다(`table.js:27`, `:30`, `:37`, `:41`, `:44`, `:114`).
   - 손잡이를 빼는 열은 `task`·`actions`뿐이다(`table.js:44`).
   - 정렬·필터 열 표는 작업 표만 안다(`table.js:47-48`).
   - 영역 폭은 `.table-scroll`에서 잰다(`table.js:81`).
   - colgroup은 저장 값 또는 기본값을 그대로 width로 그린다(`table.js:68`). 영역에 맞춘 값은 `bindSizing`의 `layout`·`applyWidths`가 넣는다. 손잡이의 `aria-valuemax`도 이때 바뀐다(`table.js:70-77`, `:82-90`).
   - 계정 표 쪽 사정은 다음과 같다.
     - 계정 표는 `colgroup`·`data-table` 없는 머리 한 줄이다(`views.js:734`).
     - 폭은 CSS의 20%·22%·150px이다(`console.css:401-404`).
     - 감싼 요소는 `.provider-scroll`이며 최소 폭은 880px이다(`console.css:537`, `:539`).
     - 손잡이 위치 규칙(`th[data-col]` relative, 오른쪽 여백)은 `.task-table`에만 있다(`console.css:205-206`).
   - 재사용: 포인터·키보드 조절, 확정·취소, 저장 실패, 영역 축소 시 저장 폭 보존(`table.js:79-164`). 이 동작을 검사하는 테스트가 있다(`cmd/theora/console_table_test.mjs:1-44`).
5. 설정을 다시 그리면 조절 중인 손잡이가 사라질 수 있고, 다시 그린 표에는 맞춘 폭이 적용되지 않는다.
   - 설정 읽기는 `state.dragging`만 보고 다시 그리기를 미룬다(`cmd/theora/console/console.js:1145`, `:1153`). `paintSettings`가 `#content`를 통째로 바꾼다(`console.js:1184`).
   - 자동 저장의 409 분기도 최신 설정을 다시 읽고 `paintSettings`를 부른다(`console.js:2065-2076`). 이 분기는 행 드래그를 끝낼 뿐(`:2068`, `:2071`) 열 조절 중인지는 보지 않는다.
   - `bindSizing`의 끝 콜백은 작업 이력(`done`)만 다시 그린다(`console.js:2451-2455`). 작업 표는 조절 중 갱신을 `state.tablePending`으로 미룬다(`console.js:1121`).
   - `paintSettings`는 `tableSizing.layout()`을 부르지 않는다(`console.js:1181-1196`). 그래서 새 표에는 영역에 맞춘 폭이 들어가지 않는다. 작업 표는 `markSelected`가 부른다(`console.js:608`).
6. 문서가 작업 표만 적는다.
   - DESIGN §18.5의 표 폭 규칙은 "제목이 남는 폭"과 board·done 키만 말한다(`docs/core/design/18-console.md:84-85`).
   - §18.9 계정 문단에는 열 폭 조절과 칸 정렬이 없다(`18-console.md:187`).
   - UI 디자인 표준 §4 표 항목은 "제목 열이 남는 폭"이라고만 한다(`docs/core/ui-design-standard.md:178`). 계정 표는 막대를 비교하는 표라 남는 폭을 사용량 열이 받아야 한다.
   - TESTS.md의 `ConsoleTables` 계약은 §18.5·§18.8만 적는다(`docs/core/TESTS.md:252`).
7. 테스트가 계정 표의 새 동작을 보지 않는다.
   - `console_table_test.mjs`는 board 화면만 다룬다(`:12-43`).
   - `console_account_table_test.mjs`는 머리 글자만 확인한다(`:89`). 손잡이·저장 폭·조절 중 갱신은 보지 않는다.
   - 이 테스트의 가짜 DOM은 요소 `clientWidth=1168`과 메모리 localStorage를 준다(`cmd/theora/console_project_route_test.mjs:77`, `:222`).
   - 가짜 DOM의 `bindSizing`용 ResizeObserver는 observe 때 콜백을 부르지 않는다(`console_project_route_test.mjs:132`). 그래서 `layout`은 화면 코드가 직접 불러야만 실행된다.

관찰한 사실: 설정 계정 표 밖의 `.quota-line`은 없다(`views.js:566`에서만 만든다). 사이드바 사용현황은 `quotaWindows`의 `.quota-window`를 쓴다(`views.js:528`). 그래서 이 Goal은 사이드바를 바꾸지 않는다.

## 2. 창 줄의 고정 칸

`quotaCells`(`views.js`)와 `console.css`만 고친다.

- **창 줄 구성.** `.quota-line`의 자식을 다섯 칸으로 고정한다. 순서는 다음과 같다.
  1. 기간: `<span class="chip quota-label" tabindex="0" data-tip="<전체 이름>">`
  2. `progress`
  3. 사용률 `strong`
  4. 표시 칸: `<span class="quota-mark">`. 안에 `quotaSkipChip` 결과를 넣고, 없으면 비워 둔다.
  5. 리셋 `small.quota-reset`(지금과 같음)
  - 비어 있던 값 `small`(`quotaValue`)은 뺀다. `quotaValue` 함수도 다른 곳에서 쓰지 않으므로 지운다(§1-2).
- **배치.** `.quota-line`을 grid로 바꾸고 칸 폭을 고정한다. 기준은 아래와 같다.
  - 기간 칸: `1주 · Fable` 칩이 말줄임 없이 들어가는 폭이다. 칩은 칸 안에서 왼쪽 정렬이며 `max-width:100%`, 넘치면 말줄임한다.
  - 막대 칸: `minmax(40px,1fr)`. 남는 폭을 모두 받고 최소 40은 지금과 같다(`console.css:434`).
  - 사용률 칸: `100%`가 들어가는 폭이다. 오른쪽 정렬과 tabular-nums를 쓴다(UI 표준 §5.1 숫자 열).
  - 표시 칸: `건너뜀`·`크레딧` 칩 중 넓은 것이 들어가는 폭이다.
  - 리셋 칸: `23시간 59분 후`가 말줄임 없이 들어가는 폭이다. `relative`의 하루 미만 최장 형식이다(`views.js:288-290`). 오른쪽 정렬한다.
  - 폭은 글자 크기에 따라 함께 변하는 단위(em)로 적는다. 구현자가 위 기준 문자열로 정하고, 착륙 뒤 관찰로 확인한다.
- **칸이 고정되므로** 같은 표 안의 모든 계정 줄은 사용량 열 폭이 같은 한 막대의 시작·끝이 같다.
- `.provider-table .quota-line small` 말줄임(`console.css:538`)과 `.quota-reset` 규칙(`console.css:415`)은 새 칸 규칙으로 바꾼다. 리셋 문구는 잘리지 않는다.
- 키 계정의 잔액 줄, 조회 오류, `한도 정보 없음`은 바꾸지 않는다.

UI/UX 원칙 §12에 따라 툴팁은 포커스로도 열려야 한다. 그래서 기간 칩에 `tabindex="0"`를 둔다. 원칙 §14의 "줄인 내용 전체를 볼 곳"은 이 툴팁과 사이드바 사용현황의 같은 창 이름이다.

## 3. 계정 표의 열 폭 조절

기존 `table.js` 조절기를 화면 하나 더로 넓힌다. 새 조절기를 만들지 않는다.

- **화면 정의.** `table.js`에 `accounts` 화면을 더한다. 열은 `account`(계정)·`usage`(사용량)·`detail`(상세)·`accountActions`(동작)이다.

  | 열 | 기본 폭 | 최소 | 손잡이 |
  | --- | --- | --- | --- |
  | account | 240 | 160 | 있음 |
  | usage | 남는 폭 | 430 | 없음 |
  | detail | 264 | 140 | 있음 |
  | accountActions | 150 | 150 | 없음 |

  - 기본 폭 240·264는 지금의 20%·22%(`console.css:402-403`)를 1200 폭 영역에서 환산한 값이다. 동작 150은 지금 값이다(`console.css:404`).
  - 최소 합 880은 지금 가로 스크롤이 시작되는 폭(`console.css:539`)과 같다. usage 최소 430은 §2의 다섯 칸과 셀 여백이 들어가는 폭으로 잡은 제안값이다. 착륙 뒤 관찰에서 막대 최소 40이 지켜지는지 본다.
- **화면별 규칙으로 바꾸는 것.** 지금 `task`·`actions`·board 열 목록으로 박혀 있는 자리를 화면별 표 하나에서 읽는다(§1-4).
  - 남는 폭 열: 작업 표는 `task`, 계정 표는 `usage`.
  - 손잡이·저장 열: board는 `id·goal·stage·status`, done은 지금 목록, accounts는 `account·detail`.
  - 정렬·필터 열: accounts는 없음.
  - 작업 표의 동작·저장 키(`theora.table.board`·`theora.table.done`)는 그대로다.
- **저장.** 계정 표의 저장 키는 `theora.table.accounts`이며 작업 표 키와 섞지 않는다. 다음 규칙은 §18.5 그대로다.
  - 잘못된 JSON, 모르는 열, 범위 밖 값, storage 예외면 기본값을 쓴다.
  - 영역이 좁아지면 비례 축소하되 저장 값을 덮지 않는다.
  - 드래그, 화살표 10px, Shift 50px, Home/End로 조절한다. Enter·포커스 이탈·키를 떼면 확정하고, Esc·포인터 취소면 되돌린다.
- **표 마크업.** `accountGroups`(`views.js:734`)를 다음처럼 바꾼다.
  - 감싼 요소: `<div class="table-scroll" tabindex="0" role="region" aria-label="Provider 계정 표 가로 스크롤">`
  - 표: `<table class="provider-table" data-table="accounts">`
  - 그 안에 `colgroup`과 `tableHead('accounts')`를 둔다. provider별 `tbody` 묶음은 지금 그대로다.
  - 머리 글자는 `계정`·`사용량`·`상세`·`동작` 그대로다.
- **CSS.** 다음을 바꾼다.
  - `.provider-table th:first-child`·`:nth-child(3)`·`:last-child` 폭 규칙(`console.css:402-404`)과 `.provider-scroll` 규칙(`:537`, `:539`)을 지운다.
  - 계정 표 최소 폭은 열 최소 합 880으로 둔다. 작업 표의 `min-width`와 같은 방식이다(`console.css:201-203`).
  - 손잡이 위치 규칙(`console.css:205-206`)을 계정 표 머리에도 적용한다.
- **다시 그리기.** `console.js`를 다음처럼 바꾼다.
  - 다음 세 경로는 `tableSizing.active`이면 표를 바꾸지 않는다. 대신 `state.settingsDirty`·`state.tablePending`을 남긴다. 드래그 중의 처리(`console.js:1145`, `:1153`)와 같다.
    - 설정 읽기
    - `redraw` 다시 그리기
    - 자동 저장 409 분기의 다시 그리기(`console.js:2076`). 이 분기가 이미 읽은 최신 설정은 `state.settings`에 그대로 두고, 조절이 끝난 뒤 다시 읽어 그린다.
  - `bindSizing`의 끝 콜백은 설정 화면이고 `state.tablePending`이면 그것을 지우고 다시 읽는다.
  - `paintSettings`는 표를 그린 뒤 `tableSizing.layout()`을 불러 영역에 맞춘 폭을 넣는다. 저장 값이 영역보다 크면 이 호출이 열을 비례로 줄여 사용량 열 최소 430을 지킨다. 저장 값은 덮지 않는다.
  - 계정 행 드래그(`console.js:1421`)는 `tr[data-account]`에만 걸리므로 머리 손잡이와 겹치지 않는다.

## 4. 문서

- DESIGN §18.9(`docs/core/design/18-console.md`)의 계정 문단을 제자리에서 고친다. 더할 내용은 다음과 같다.
  - 창 줄은 기간·막대·사용률·표시 칩·리셋의 고정 칸이라 막대 양 끝이 표 전체에서 맞는다.
  - 긴 기간 이름은 말줄임과 포커스 툴팁으로 보인다.
  - 열 폭은 §18.5의 조절·저장 규칙을 쓴다. 남는 폭은 사용량 열이 받고, 손잡이는 계정·상세에 있으며, 저장 키는 작업 표와 따로다.
  - 조절 중의 설정 다시 읽기(409 충돌 다시 읽기 포함)는 조절이 끝난 뒤 그린다.
- DESIGN §18.5(`18-console.md:84-85`)는 작업 표 규칙으로 그대로 둔다.
- UI 디자인 표준 §4 표 항목(`docs/core/ui-design-standard.md:178`)에 "제목 열이 없는 비교 표(Provider 계정)는 비교 내용 열(사용량)이 남는 폭을 가진다"를 더한다.
- `docs/core/TESTS.md:252`의 `ConsoleTables` 근거에 §18.9를 더한다.

## 5. 하지 않는 것

1. 다른 표(프로젝트·Goal·사용량 표)에는 열 폭 조절을 넣지 않는다. 사용자가 계정 표만 골랐다.
2. 가장 긴 기간 이름을 재서 칸 폭을 맞추는 JS 측정은 하지 않는다. 고정 칸과 말줄임을 쓴다.
3. 사이드바 사용현황(`quotaWindows`·`quotaDetails`)의 배치는 바꾸지 않는다.
4. 키 계정 잔액 줄, 조회 오류, 상세·동작 칸의 내용은 바꾸지 않는다.
5. 계정 행 드래그 미리보기(`console.js:1454`)의 열 폭은 손대지 않는다.
6. 화면 모양(px·폭·정렬 위치)은 자동 테스트로 단언하지 않는다(DESIGN §3.3). 착륙 뒤 운영 관찰로 본다.
7. 390 폭 전용 배치는 만들지 않는다. 표 안 가로 스크롤을 쓴다.
8. 409 분기에서 조절 중일 때 미루는 동작에는 별도 테스트를 두지 않는다. 같은 미루기 규칙을 설정 읽기 경로에서 (b)가 검사한다.

## 6. Task

1. **`account-columns` — 계정 표의 칸을 고정하고 열 폭을 조절한다** (약 140줄) — §2, §3, §4. 부족한 것: 1-1, 1-2, 1-3, 1-4, 1-5, 1-6, 1-7. 완료 조건 테스트:
   - (a) `TestConsoleTables`(`cmd/theora/console_table_test.mjs`)에 accounts 화면을 더한다.
     - `account` 손잡이에서 ArrowRight 뒤 keyup이 오면 `theora.table.accounts`의 `account`가 10 늘고, `theora.table.board` 값은 바뀌지 않는다.
     - `readWidths('accounts')`는 `{account:300,usage:900,accountActions:200,detail:1}`에서 `{account:300}`만 남기고, 깨진 JSON이면 `{}`이다.
     - `fitWidths('accounts',area)`는 영역 1168에서 usage에 남는 폭을 주고, 영역 600에서는 모든 열이 최소 이상이며 저장 값을 바꾸지 않는다.
     - 기존 board 단언은 그대로 통과한다.
   - (b) `TestConsoleSettings/settingsBrowser`(`cmd/theora/console_account_table_test.mjs`)에서 다음을 단언한다.
     - 계정 표 `th` 글자는 `계정·사용량·상세·동작` 그대로다. `.column-size`는 `data-size` `account`·`detail` 둘뿐이다.
     - localStorage `theora.table.accounts`에 영역보다 큰 `{"account":1000}`을 두고 설정을 다시 그린다. 그러면 다음이 성립한다.
       - `col[data-col="account"]` 폭은 `T.fitWidths('accounts',1168,{account:1000}).account`와 같고 1000보다 작다. 1168은 가짜 DOM의 영역 폭이다.
       - `col[data-col="usage"]`가 있으면 그 폭은 430 이상이다.
       - localStorage 값은 `{"account":1000}` 그대로다.
       - 이 값은 colgroup 마크업(저장 값 1000)이 아니라 `paintSettings` 뒤 `tableSizing.layout()`만 만든다. 가짜 ResizeObserver는 observe 때 layout을 부르지 않는다(`console_project_route_test.mjs:132`).
     - `account` 손잡이에 ArrowRight keydown만 보낸 조절 중에 설정 다시 읽기(`refresh(true)`)가 오면 같은 손잡이 요소가 표에 남는다. keyup 뒤에는 새 설정으로 다시 그려진다.
     - 기간 칩 `.quota-label`은 `tabindex="0"`이고 `data-tip`에 전체 이름이 있다. fixture에 `1주 · claude-opus-5-5` 같은 긴 이름 창을 더해 확인한다.
   - 요구 동작이 없는 구현은 다음처럼 실패해야 한다.
     - 저장 키를 board와 공유하면 (a)가 실패한다.
     - 손잡이를 사용량·동작에 두면 (b)가 실패한다.
     - 조절 중 다시 그리면 (b)가 실패한다.
     - `paintSettings`가 layout을 부르지 않으면 col 폭이 1000으로 남아 (b)가 실패한다.
     - 맞춘 폭을 저장 값에 덮어쓰면 (b)가 실패한다.
   - 기존 계정 표 단언(창 줄 수·리셋 문구·건너뜀/크레딧 칩·키 계정 잔액)도 그대로 통과한다.
   - 자동 저장 409 분기도 조절 중에는 다시 그리기를 미룬다(§3). 이 분기에는 별도 단언을 두지 않는다.

   변경 허용 경로: `cmd/theora/console/table.js`, `cmd/theora/console/views.js`, `cmd/theora/console/console.js`, `cmd/theora/console/console.css`, `cmd/theora/console_table_test.mjs`, `cmd/theora/console_account_table_test.mjs`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console/table.js`, `cmd/theora/console/views.js`, `cmd/theora/console/console.js`, `cmd/theora/console/console.css`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`. deps: 없음.

   brief — 왜: 계정 표의 창 줄은 flex라서 칩·사용률·리셋 글자 길이가 막대의 시작과 끝을 밀어낸다. 그래서 막대끼리 비교하기 어렵고, 열 폭도 CSS 비율로 고정되어 있다. 무엇을: 창 줄을 다섯 고정 칸으로 만들어 막대 양 끝을 표 전체에서 맞추고, 긴 기간 이름은 말줄임과 포커스 툴팁으로 보인다. 계정·상세 열 폭은 드래그·키보드로 조절해 따로 저장한다. 어떻게: 기존 `table.js` 조절기를 화면별 남는 폭 열·손잡이 열 규칙으로 넓혀 accounts 화면을 더한다. 설정 다시 그리기(409 포함)는 작업 표처럼 조절 중이면 미루고, 그린 뒤 layout을 부른다. DESIGN §18.9와 UI 표준 §4를 같은 Task에서 고친다.
