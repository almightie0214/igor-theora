# 한도 줄을 한 막대로 한다 (quota-one-bar)

사이드바 사용현황과 설정 › 계정 표의 한도 창마다 `| 라벨 | 리셋 | 사용량 |`이 한 막대가 되고, 사용량 색이 막대 왼쪽 끝부터 라벨 배경을 덮으며 차오른다.

## 0. 결과

사용자 요청(2026-10-23, 사이드바 사용현황 캡처 첨부):

- "라벨부터 %를 감싸는 큰 bar 대신 | 라벨 | 리셋 | 사용량 | 을 하나의 bar 로 놓고 채워나가면 될 것 같아. 라벨의 배경색은 그대로 있고, 그 위로 차는거야."
- "라벨 칸 배경은 채움 아래로. 0%일땐 라벨색대로 보이지만, 그 위로 사용량 bar의 색이 들어차는거야. 구분선은 없어도 돼."
- "라벨 칸 배경은 각 라벨에 맞는 사이즈로 놓는게 좋을것같아."
- 목업 비교 뒤 "B로 가져가자." 막대 전체에는 배경을 두지 않는다.
- "설정의 프로바이더쪽도 이렇게 바꾸는게 낫겠는데?"
- "리셋 시간은 퍼센트쪽으로 맞추자. 우측정렬하되, 퍼센트가 1자리일때와 3자리일때에도 같은 위치에 있어야 해."
- 결정 카드: 설정 화면의 `건너뜀`·`크레딧` 칩은 막대 밖 오른쪽에 둔다. 칩이 없는 줄도 그 자리를 비운다.

결과:

- 사이드바 사용현황 목록과 설정 › 계정 표의 사용량 칸에서 한도 창 하나는 막대 요소 하나다. 그 안에 라벨, 리셋 남은 시간, 사용량이 이 순서로 놓인다. 막대에는 바탕색·테두리·칸 구분선이 없다.
- 라벨 칸은 라벨 글자 길이에 맞는 폭이다. 0%일 때는 라벨 칸만 옅은 사용량 색으로 보인다. 사용률만큼 막대 왼쪽 끝부터 사용량 색이 차오르고, 찬 부분에서는 라벨 배경이 보이지 않는다. 그래서 찬 곳의 색이 라벨 칸 안과 밖에서 같다.
- 사용량은 너비가 고정된 칸에 오른쪽 정렬로 놓인다. 리셋 시간은 그 칸 바로 왼쪽에 오른쪽 정렬로 붙는다. 그래서 0%, 8%, 100% 어느 줄이든 리셋 글자가 끝나는 위치가 같다.
- 색 판정은 지금과 같다. 반올림 사용률 75% 이상 또는 `severity`가 `normal`이 아니면 경고색이고, 90% 이상이면 위험색이며, 나머지는 기본색이다. 설정 표의 `<progress>`는 없어진다.
- 설정 표에서는 `건너뜀`·`크레딧` 칩이 막대 밖 오른쪽 고정 폭 자리에 놓인다. 그래서 칩이 있든 없든 모든 막대의 오른쪽 끝이 같다.

확인:

1. 리뷰 전 필수(구현자, attempt worktree, 엔진 후보 gate에 포함): `go test ./cmd/theora -run '^(TestConsoleQuota|TestConsoleSettings|TestThemeContrast)$' -count=1` exit 0. 설계자가 현재 main `53e32870`에서 이 명령을 돌려 exit 0을 봤다. 이 명령은 `console_usage_panel_test.mjs`(TestConsoleQuota/ConsoleUsagePanelJS)와 `console_account_quota_test.mjs`(TestConsoleSettings/settingsBrowser)를 돌린다. 이 두 파일에 Task의 동작 단언을 더한다. 동작 단언은 표시 구조와 순서, 값과 색 판정, 리셋 문구, 툴팁과 포커스, 실제 그리기 경로의 CSSOM `--used` 전달을 본다.
2. 코드 리뷰(독립 리뷰): 모양은 CSS 글자 단언으로 고정하지 않는다(DESIGN §3.3). 바탕 없음, 라벨 배경이 채움 아래에 놓임, 사용량 칸 고정 폭, 리셋 오른쪽 정렬, 허용 굵기는 리뷰어가 §2.2와 [UI 디자인 표준](../ui-design-standard.md)에 맞춰 diff로 확인한다.
3. 착륙 뒤 운영 관찰(운영자, UI 재시작 뒤 실제 브라우저, [REVIEW-PROTOCOL §8](../REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)): 사이드바 사용현황과 설정 › 계정을 연다. 다음을 눈으로 확인하고 화면 캡처를 `.theora/evidence/quota-one-bar/`에 남긴다.
   - 0%·한 자리·두 자리·100% 막대에서 리셋 글자 끝 위치가 같은가.
   - 0%면 라벨 칸만 보이고, 채움이 라벨 칸을 지나 차오르며 찬 부분에서 경계가 생기지 않는가.
   - 선택된 계정 줄과 hover 줄에서도 채움이 보이는가.
   - 밝은 테마와 어두운 테마에서 라벨·리셋·% 글자가 읽히는가.
   - 설정 표에서 칩이 있는 줄과 없는 줄의 막대 끝이 같은가.

## 1. 부족한 것

관측(main `53e32870`):

- 1-1. **사이드바는 틀 안에 채움과 칩이 따로 있다.** `quotaWindows`는 창마다 `quota-window` 틀 안에 `row`를 두고, 그 안에 `chip quota-label`, `quota-reset-time`, `<strong>%`를 넣는다(`cmd/theora/console/views.js.d/22-quota.js:4`). 틀에는 바탕색과 테두리가 있고(`cmd/theora/console/console.css.d/04-sidebar.css:36`), 채움은 틀의 `::before`다(`:37-39`). 리셋은 `flex:1`이라 라벨 바로 뒤에서 왼쪽 정렬로 시작한다(`:43`). 옛 `.quota-window` 여백 규칙이 설정 메뉴 CSS에도 남아 있다(`console.css.d/18-settings-menus.css:80-81`).
- 1-2. **설정 표는 다섯 칸 격자에 기본 `<progress>`를 쓴다.** `quotaCells`는 창마다 `quota-line` 안에 라벨 칩, `<progress>`, `%`, `quota-reset`, `quota-mark`를 둔다(`22-quota.js:44-49`). 격자는 `7em minmax(40px,1fr) 3em 8.5em 5em`이다(`console.css.d/24-projects.css:9-11`). 칸별 보정은 `console.css.d/22-providers.css:19-22`에 있다. 라벨은 7em으로 잘려 길이에 맞지 않고, 리셋은 % 오른쪽에 있다.
- 1-3. **설정 표는 채움 값을 넣지 않는다.** `accountQuotas`는 `quotaCells` 결과를 넣기만 하고 `quotaFill`을 부르지 않는다(`console.js.d/40-accounts.js:7`). 사이드바만 넣은 뒤 `V.quotaFill`을 부른다(`console.js.d/26-quotas.js:34`). `quotaFill`은 `[data-used]` 요소에 CSSOM으로 `--used`를 넣는다(`22-quota.js:6-8`).
- 1-4. **테스트가 옛 구조를 단언한다.** 사이드바 테스트는 `chip quota-label` 바로 뒤 `quota-reset-time`(`cmd/theora/console_usage_panel_test.mjs:21`)과 `quota-window` 클래스(`:58`, `:107`, `:120`)를 찾는다. 계정 테스트는 다섯 자식 `['span','progress','strong','small','span']`(`cmd/theora/console_account_quota_test.mjs:55-56`)과 `quota-line`의 색 클래스(`:60-62`)를 단언한다.
- 1-5. **DESIGN이 옛 모양을 현재 동작으로 적는다.** §18.9는 "기간·막대·정수 사용률·리셋 남은 시간·표시 칩의 다섯 고정 칸"과 "리셋은 사용률 칸 바로 뒤", 기간 칸 폭 `1주 · Fable`을 적는다(`docs/core/design/18-console.md:248`). §18.10은 "창 줄 전체가 … 차는 막대"와 `chip quota-label` 배지를 적는다(`18-console.md:292`). TESTS.md의 ConsoleQuota 계약은 막대 구조를 말하지 않는다(`docs/core/TESTS.md:294`).

재사용할 것(관측):

- 색 판정 `quotaTone`(`22-quota.js:39-42`)과 0–100 자르기(`:4`의 `data-used`)를 두 화면이 그대로 쓴다.
- 채움 색은 지금 사이드바와 같은 `--accent-soft`·`--warn-bg`·`--blocked-bg`다(`04-sidebar.css:37-39`). `--accent-soft`를 `--bg` 위에 얹은 면에서 `--text`·`--text-sub` 대비 4.5 이상은 이미 테마 대비 검사가 본다(`cmd/theora/console_theme_contrast_test.go:105-112`). 반투명이라 선택 줄(`--accent-soft`, `console.css.d/44-dense.css:7`) 위에서는 겹쳐 더 진해지므로 채움이 사라지지 않는다.
- 리셋 문구는 화면마다 지금 함수를 쓴다. 사이드바는 `quotaReset`(지난 리셋은 `갱신 대기`, `22-quota.js:1`), 설정은 `resetText`(지난 리셋은 `리셋 지남`)다(DESIGN §18.6, `18-console.md:154`).
- 숫자는 오른쪽 정렬과 tabular-nums를 쓴다([UI 디자인 표준](../ui-design-standard.md) `ui-design-standard.md:108`, `:225`). 굵기는 400·500·600만 쓴다(`ui-design-standard.md:120`, `:465`). 접힌 요약의 사용률도 이미 600이다(`04-sidebar.css:22`).

제안(측정 아님): 라벨 배경은 채움 색의 절반 농도(`color-mix(in srgb, var(--quota-fill) 50%, transparent)`)로 한다. 테마별 대비는 재지 못했다(측정 명령이 이번 대화에서 실행되지 않음). 그래서 착륙 뒤 관찰 3에서 본다.

## 2. 막대 하나

### 2.1 표시 구조

`views.js.d/22-quota.js`에 막대 하나를 만드는 함수 `quotaBar(w, reset)`를 두고, `quotaWindows`와 `quotaCells`가 함께 쓴다.

```
<div class="quota-bar <tone>" data-used="<0–100 반올림>">
  <span class="quota-label" tabindex="0" data-tip="<라벨>"><라벨></span>
  <small class="quota-reset-time | quota-reset"><리셋 문구></small>
  <strong class="quota-percent"><반올림>%</strong>
</div>
```

- `<tone>`은 `quotaTone(w)` 값(``·`warning`·`critical`)이다. `data-used`는 지금처럼 반올림 사용률을 0–100으로 자른다. `%` 글자는 자르지 않은 반올림 값이다.
- 라벨은 `chip` 클래스를 떼고, 툴팁(`data-tip`)과 키보드 포커스(`tabindex="0"`)는 지금처럼 둔다(원칙 12, [UI/UX 원칙](../uiux-principles.md)).
- 사이드바 `quotaWindows`: 창마다 `quotaBar(w, quotaReset(...))` 하나다. 리셋 요소 클래스는 `quota-reset-time`이다. `quota-window`·`row` 감싸개는 없앤다.
- 설정 `quotaCells`: 창마다 `<div class="quota-line">` 안에 `quotaBar(w, …)`와 `<span class="quota-mark">`(칩 또는 빈 자리) 둘을 둔다. 리셋 요소 클래스는 `quota-reset`이며, 내용은 지금처럼 `timeTag(w.resets_at, Date.now(), resetText(w.resets_at))`다. `<progress>`는 없앤다. 색 클래스는 `quota-line`이 아니라 `quota-bar`에 붙는다.
- `accountQuotas`는 `use.innerHTML=…` 바로 뒤에 `V.quotaFill(use)`를 불러 `--used`를 넣는다. HTML style 속성은 쓰지 않는다(CSP, §18.10).

### 2.2 모양(CSS)

막대 규칙은 두 화면이 함께 쓴다. `04-sidebar.css`의 `#quota-list .quota-window…` 규칙(`:36-44`) 자리를 `#quota-list` 범위 없는 `.quota-bar` 규칙으로 바꾼다. 이 절은 구현과 코드 리뷰의 기준이며, 테스트가 CSS 선언 글자를 고정하지 않는다(DESIGN §3.3).

- `.quota-bar`: `position:relative`, `container-type:inline-size`, `display:flex`, `align-items:center`, 둥근 모서리, `overflow:hidden`, `white-space:nowrap`. **`background`·`border`·`padding`은 두지 않는다**(B안). 색 변수는 `--quota-fill:var(--accent-soft)`, `.warning`이면 `var(--warn-bg)`, `.critical`이면 `var(--blocked-bg)`다.
- 채움 `.quota-bar::before`: 지금처럼 `position:absolute;inset:0 auto 0 0;width:calc(var(--used,0) * 1%);background:var(--quota-fill);pointer-events:none`.
- 라벨 `.quota-bar .quota-label`: 글자 길이에 맞는 폭(`flex:none`)에 좌우 안쪽 여백을 둔다. 막대 높이를 채우며, 둥근 모서리를 막대와 맞춘다. 긴 라벨은 `max-width:50%`에서 말줄임한다. 배경은 `linear-gradient(to right, transparent calc(var(--used,0) * 1cqw), color-mix(in srgb, var(--quota-fill) 50%, transparent) 0)`다. `1cqw`는 막대 폭의 1%이고 채움 폭과 같은 기준이다. 그래서 라벨 배경은 채움이 닿지 않은 부분에만 칠해진다. 반투명 채움이 라벨 배경과 겹쳐 찬 곳의 라벨 칸만 진해지는 일이 없다. 막대에 padding·border가 없어야 이 두 기준이 같다.
- 리셋 `.quota-bar :is(.quota-reset-time,.quota-reset)`: `margin-left:auto`(오른쪽 정렬로 % 칸에 붙음), `min-width:0`, 말줄임, 왼쪽 안쪽 여백, `color:var(--text-sub)`.
- 사용량 `.quota-bar .quota-percent`: `flex:none`, 고정 `width`(content-box에 `100%`가 들어가는 폭, `5ch`), 오른쪽 안쪽 여백, `text-align:right`, `font-variant-numeric:tabular-nums`, `font-weight:600`(UI 디자인 표준의 허용 굵기, `ui-design-standard.md:120`), `color:var(--text)`.
- 글자 요소는 `position:relative`로 채움(`::before`) 위에 그린다.
- 설정 `.quota-line`(`24-projects.css:9-11`): 격자를 `display:flex;align-items:center;gap:8px`로 바꾼다. 막대는 `flex:1;min-width:0`, `.quota-mark`는 지금 칩 칸과 같은 고정 폭 `5em`(`flex:none`)이다. `.quota-line progress` 규칙은 지운다. `22-providers.css:19-22`의 라벨·칸 보정은 막대 규칙과 겹치는 것을 지우고 `.quota-line` 위 여백만 남긴다.
- `18-settings-menus.css:80-81`의 `.quota-window` 규칙을 지운다.

### 2.3 경계

- 사이드바 사용현황의 배치·열림·포커스·조회(§18.10)와 계정 표의 정렬·열 폭·드래그(§18.9)는 바꾸지 않는다. 바뀌는 것은 한도 창 줄의 표시 구조와 CSS뿐이다.
- 사용량 칸의 `data-sort-value`(가장 높은 사용률)는 지금처럼 `accountQuotas`가 쓴다.
- 키 계정의 잔액 줄, 조회 오류 줄, `한도 정보 없음`은 바꾸지 않는다.

### 2.4 DESIGN 고칠 곳

- §18.9(`18-console.md:248`): "사용량 칸은 … 다섯 고정 칸 … 칩 자리를 비운다"와 "기간 칸은 `1주 · Fable`이 들어가는 폭" 문장을 지금 동작으로 바꾼다. 한도 창마다 §18.10과 같은 막대 하나와 그 오른쪽 고정 폭 칩 자리를 두고, 칩이 없는 줄도 자리를 비워 막대 끝이 같다. 긴 라벨은 막대 폭 절반에서 말줄임하고 툴팁으로 전체를 보인다.
- §18.10(`18-console.md:292`): "창 줄 전체가 … 차는 막대"와 `chip quota-label` 배지 문장을 바꾼다. 막대 하나에 라벨·리셋·사용량이 놓이고 막대 바탕은 없다. 라벨 배경은 채움이 닿지 않은 곳에만 있다. 사용량은 고정 폭 칸에 오른쪽 정렬로 놓이고, 리셋은 그 왼쪽에 오른쪽 정렬로 붙는다. 채움 값은 두 화면 모두 CSSOM `--used`로 넣는다.
- TESTS.md ConsoleQuota(`TESTS.md:294`): 한도 창 하나가 막대 요소 하나이고 라벨·리셋·사용량 순서의 세 자식을 가지며 `--used`가 `data-used`와 같다는 문장을 더한다.

## 3. 하지 않는 것

1. 색 판정 경계(75%·90%·`severity`)와 채움 색 토큰 값을 바꾸지 않는다. 새 테마 토큰과 대비 검사 항목을 더하지 않는다.
2. 사용량 화면(`.usage-table progress`, `24-projects.css:24`)과 사이드바 접힌 요약(`.quota-pct`)은 바꾸지 않는다.
3. 계정 표의 열 구성·정렬·폭 저장·순서 드래그, 사용현황 패널의 배치·조회 동작은 바꾸지 않는다.
4. 리셋 문구 형식(§18.6)과 지난 리셋 표시(`갱신 대기`·`리셋 지남`)는 바꾸지 않는다.
5. 좁은 화면에서 막대를 두 줄로 나누는 배치는 하지 않는다. 좁아지면 리셋 글자를 말줄임한다.
6. 막대 모양(CSS 선언 글자, 지워진 클래스·선택자의 부재)을 고정하는 테스트를 더하지 않는다(DESIGN §3.3). 모양은 코드 리뷰와 착륙 뒤 관찰로 확인한다.

## 4. Task

1. **`one-bar` — 사용현황·계정 표의 한도 줄을 한 막대로 한다** (약 110~150줄) — §2.1~§2.4. 읽을 절: DESIGN §3, §18.6, §18.9, §18.10, [UI 디자인 표준](../ui-design-standard.md), [UI/UX 원칙](../uiux-principles.md) 3·12. 부족한 것: 1-1, 1-2, 1-3, 1-4, 1-5. 완료 조건 테스트:
   - `TestConsoleQuota/ConsoleUsagePanelJS`(`console_usage_panel_test.mjs`):
     - `quotaWindows`의 창 하나는 `quota-bar` 요소 하나다. 그 자식은 정확히 `quota-label`(`tabindex="0"`, 라벨 전체를 담은 `data-tip`), `quota-reset-time`, `quota-percent` 순서다.
     - 리셋 칸 문구는 미래 리셋이면 남은 시간이고, 지난 리셋이면 `갱신 대기`다.
     - 사용률 74/75/89/90/100/120/-5/74.6과 `severity` 경고 경계에서 `quota-bar`의 색 클래스, `data-used`(0–100 자름), `%` 글자(자르지 않은 반올림)가 지금 판정과 같다.
     - 패널을 그린 뒤 각 막대의 `--used`가 `data-used`와 같다.
   - `TestConsoleSettings/settingsBrowser`(`console_account_quota_test.mjs`):
     - 계정 표의 각 `quota-line` 자식은 정확히 `quota-bar`·`quota-mark` 둘이다. `quota-bar` 자식은 정확히 `quota-label`·`quota-reset`·`quota-percent` 순서다.
     - 긴 라벨(`1주 · Fable`)은 `data-tip`에 전체 글자가 있고 포커스를 받을 수 있다.
     - 74/75/89/90/100에서 색 클래스는 `quota-bar`에 있다.
     - `accountQuotas()` 뒤 각 막대의 `style` `--used`가 `data-used`와 같다. `accountQuotas`가 `quotaFill`을 부르지 않으면 이 단언이 실패한다.
     - `건너뜀`·`크레딧` 칩은 `quota-mark` 안에 있다(기존 99/100·리셋·크레딧 조합 단언 유지).
   - 모양(바탕 없음, 라벨 배경 위치, 고정 폭, 리셋 정렬, 굵기 600)은 CSS 글자 단언으로 고정하지 않는다. 독립 리뷰가 §2.2와 diff를 대조하고, 착륙 뒤 운영 관찰이 화면을 본다.
   - 리뷰 전 필수: `go test ./cmd/theora -run '^(TestConsoleQuota|TestConsoleSettings|TestThemeContrast)$' -count=1` exit 0.
   - 변경 허용 경로: `cmd/theora/console/views.js.d/22-quota.js`, `cmd/theora/console/console.js.d/40-accounts.js`, `cmd/theora/console/console.css.d/04-sidebar.css`, `cmd/theora/console/console.css.d/18-settings-menus.css`, `cmd/theora/console/console.css.d/22-providers.css`, `cmd/theora/console/console.css.d/24-projects.css`, `cmd/theora/console_usage_panel_test.mjs`, `cmd/theora/console_account_quota_test.mjs`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`.
   - touches: `cmd/theora/console/views.js.d/22-quota.js`, `cmd/theora/console/console.js.d/40-accounts.js`, `cmd/theora/console/console.css.d/04-sidebar.css`, `cmd/theora/console/console.css.d/18-settings-menus.css`, `cmd/theora/console/console.css.d/22-providers.css`, `cmd/theora/console/console.css.d/24-projects.css`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`.
   - deps: 없음.

   brief — 왜: 사이드바는 바탕 있는 틀 안에 채움과 칩이 따로 있다. 설정 표는 다섯 칸 격자에 기본 `<progress>`를 써서 두 화면의 모양이 다르다. 리셋 위치도 % 자릿수와 라벨 폭에 따라 흔들린다. 무엇을: 두 화면 모두 한도 창 하나를 바탕 없는 막대 하나로 그린다. 막대 안에 길이에 맞춘 라벨, 오른쪽 정렬 리셋, 고정 폭 사용량을 두고, 채움이 왼쪽 끝부터 라벨 배경을 덮게 한다. 어떻게: `22-quota.js`의 공용 `quotaBar`를 `quotaWindows`·`quotaCells`가 쓰게 한다. 기존 `quotaTone`·`quotaFill`·`--used` 채움과 색 토큰을 그대로 쓴다. 라벨 배경은 `1cqw` 기준 gradient로 채움이 닿지 않은 곳에만 칠한다. 설정 표는 `accountQuotas`에서 `quotaFill`을 부른다.
