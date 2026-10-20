# 콘솔 테마를 28가지 세트에서 고른다 (console-theme-picker)

## 0. 결과

사용자 요청(2026-10-20): 로그 run 제목줄이 바탕과 구분되지 않는다(다크가 특히). 색 하나를 손보는 대신 테마를 여러 세트로 두고 고르게 한다. 테마 버튼을 누르면 알림처럼 패널이 뜨고, 미리보기가 여럿 있어 마우스를 올리면 화면 색이 바뀌고 클릭하면 저장된다. refero(styles.refero.design)의 사이트별 DESIGN.md 색 표를 참고하되 비슷한 계열은 피한다.

- 테마는 CSS 토큰 블록 하나다. `[data-theme=<id>]{--bg…--accent-strong;color-scheme}`로 UI 표준 §3.1 기본 색 토큰 15개(`--accent-ring` 제외, `--on-accent` 포함)와 `color-scheme`만 정한다. 기본 라이트도 같은 모양의 블록 `:root,[data-theme=light]{…}`을 가져 다크 화면 안의 라이트 카드가 자기 색을 지킨다. 셀렉터에 `:root`를 붙이지 않으므로 `data-theme`를 단 어떤 요소도 그 안을 그 테마 색으로 그린다(미리보기 카드가 이것으로 그려진다).
- scheme 색(§3.2 상태 색 18개와 `--danger-text`·`--add-text`·`--del-text`·`--shadow-pop` 22개, 그리고 `:root`의 `--danger*`·`--log-*` 별칭)은 테마마다 두지 않고 `[data-scheme=light]`·`[data-scheme=dark]` 두 블록이 기본값으로 준다. 지금의 `:root[data-theme=dark]` 블록(사용자 속성 37개)은 `[data-theme=dark]`(기본 색 15개)와 `[data-scheme=dark]`(scheme 색 22개)로 나뉜다. `--accent-ring`·`--danger*`·`--log-*` 별칭도 두 scheme 블록 안에 둔다(`:root`에만 두면 별칭이 루트에서 계산되어 다크 화면 안의 라이트 카드 칩이 페이지 색을 받는다). 기본값이 그 테마의 바탕에서 UI 표준 §3.9 대비(글자 4.5:1, 단독 아이콘 `--*-icon`·테두리·선택 링 3:1. 점은 라벨과 짝이라(§3.2) 판정하지 않는다)에 못 미치면 테마 블록이 그 토큰만 보정값으로 덧씌운다. 판정 배경은 §3.1 메타 글자 규칙과 §3.9가 자기 값을 계산한 조합을 따른다(`--muted`·단독 아이콘·`--line-strong`·diff 글자색은 기본·보조 위, `--text-sub`·`--accent-text`는 거기에 hover·누름·선택(각각 기본 위와 보조 위 합성) 추가, `--text`는 강한 선택까지, 선택 링 `--accent-ring`은 기본·보조·hover·누름·선택). 보정값은 설계 시점에 계산해 부록에 들어 있다(기준 미달 색은 `--text` 쪽으로 2%씩 섞어 해당 배경 전부에서 기준을 넘는 가장 가까운 값, hex 반올림 여유 포함). 같은 규칙으로 기본 라이트·다크도 검산했고 보정이 필요 없다. 구현은 부록을 그대로 옮기며 다시 계산하지 않는다.
- 테마 목록은 `views.js`의 `themes` 배열 하나다: `{id, name, scheme}` 28개(기본 라이트·기본 다크 + 본 설계 부록 26개). 콘솔은 `documentElement`에 `data-theme=<id>`와 `data-scheme=<light|dark>`를 함께 둔다. 저장은 지금과 같은 localStorage `theme`이며 모르는 id는 `light`로 본다(기존 저장값 `light`·`dark`는 그대로 유효하다).
- 헤더의 테마 버튼은 라이트/다크 토글이 아니라 테마 패널을 연다. 패널은 네이티브 `popover`(열기·닫기·바깥 클릭·Esc를 브라우저가 처리)이고 버튼 아래 오른쪽에 붙는다. 패널 요소는 헤더가 아니라 `#toasts` 옆 body 끝에 둔다(top layer라 위치는 CSS로 잡고, 헤더 구조와 그 fixture 단언은 그대로다). 안은 카드 격자이고 카드마다 `data-theme=<id>`로 자기 색을 입은 축소 목업(run 제목줄 · 로그 행 2개 · 종류 칩 · 주 동작 버튼 · 링크)과 이름이 있다. 선택된 테마 카드는 `aria-pressed=true`다.
- 카드에 포인터를 올리거나 포커스가 가면 `documentElement.dataset.theme`·`dataset.scheme`이 그 테마로 바뀌어 화면 전체가 미리보기가 된다. 패널에서 포인터가 나가거나 패널이 닫히면 저장된 테마로 돌아간다. 카드 클릭·Enter·Space는 저장하고 패널을 닫는다. 포인터가 패널을 벗어나는 것은 저장 테마 복원만 하고 포커스는 건드리지 않는다. 패널이 닫히면(선택·Esc·바깥 클릭 모두) 포커스는 `#theme` 버튼으로 돌아온다. 네이티브 popover는 스택의 첫 패널에만 이전 포커스를 돌려주므로 `⋯` 메뉴 안에서 연 경우를 위해 콘솔이 명시적으로 돌린다(UI/UX 원칙 §12).
- 휴대폰·극단 넘침에서 테마 버튼이 `⋯` 메뉴로 접히는 규칙은 그대로이며, 접힌 자리에서도 같은 패널이 열린다.
- markdown 그림(`mdVisual`) iframe은 그릴 때 토큰을 복사하므로 테마를 바꿔도 이미 그린 그림은 이전 색으로 남는다. 지금 라이트/다크 토글과 같은 상태라 이번 범위 밖이다.
- 확인: (1) 테마 버튼이 패널을 열고 카드 28개가 있으며 각 카드의 `data-theme`이 `themes`의 id와 같다, (2) 카드 `pointerover`/`focusin`이면 `documentElement`의 `data-theme`·`data-scheme`이 그 테마가 되고 패널 `pointerleave`·닫힘이면 저장값으로 돌아온다, (3) 카드 click이면 localStorage `theme`이 그 id가 되고 다시 시작해도 같으며 그 카드만 `aria-pressed=true`다, (4) 저장값이 `dark`인 옛 브라우저는 기본 다크로, 모르는 id는 기본 라이트로 뜬다, (5) 패널이 닫힌 뒤 `document.activeElement`가 `#theme`이다 — (1)~(5)는 Node 모의 DOM 검사다(`runConsoleBrowser`는 실제 브라우저가 아니라 `console_project_route_test.mjs`의 모의 DOM이며 CSS 계산·네이티브 popover·키 기본 동작이 없다), (6) 착륙 뒤 운영자가 실제 브라우저에서 본다: 카드가 자기 색으로 그려지는지(`getComputedStyle`의 `--bg`와 읽기 칩의 `background-color`, 다크 화면 안의 라이트 카드로), Tab+Enter가 click과 같은지, `⋯` 메뉴 안에서 연 패널이 Esc로 닫히며 포커스가 돌아오는지, 라이트·다크·중간 바탕(종이비행기) 테마 각 하나의 로그 화면 캡처에서 제목줄·칩·버튼이 읽히는지.

### 관측 (2026-10-20, main 8fb829f5)

- `console.css:14`의 `:root` 블록에 기본 색 15개·scheme 색 22개·`--accent-ring`·`--danger*`·`--log-*` 별칭·치수·폰트가, `:33`의 `:root[data-theme=dark]`에 사용자 속성 37개(기본 색 15 + scheme 색 22)와 `color-scheme:dark`가 있다. `:root[data-theme=dark]`를 쓰는 규칙이 `:793`에 하나 더 있다. JS에서 `dataset.theme`을 읽는 곳은 `console.js:287-291`뿐이다.
- `console.js:287-291`: 시작 때 localStorage `theme`(없으면 `light`)을 `documentElement.dataset.theme`에 두고, `#theme` 클릭은 `light`↔`dark` 토글 뒤 `remember('theme',t)`다. `#theme`는 `aria-pressed`로 다크 여부를 보인다(`index.html:47`, 달 아이콘).
- `#toolbar-menu`·`#bottom-menu`가 이미 네이티브 `popover`를 쓴다(`console.js:322-348`). `foldTool`이 좁은 화면에서 `#theme`를 `#toolbar-menu` 안으로 옮긴다.
- run 제목줄 `.run-heading`은 `--bg-sub` 배경이다. 다크 `--bg-sub #151618` 대 `--bg #0f1011`, 라이트 `#f7f7f8` 대 `#fff`로 구분이 약하다. 이번 Goal은 제목줄 규칙을 바꾸지 않고 테마로 푼다(다수 테마에서 `--bg-sub`가 바탕과 뚜렷하게 다르다). 제목줄 자체의 보강(굵은 역할명·위 경계선)은 로그 뷰 Goal에서 한다.
- 대비 계산(2026-10-20): 28개 테마에서 위 배경 조합대로 `--text`·`--text-sub`·`--muted`·`--accent-text`·`--danger-text`·`--add-text`·`--del-text` 4.5:1, `--line-strong`·단독 아이콘 3:1, 선택 링 `--accent-ring` 3:1(미달이면 `--accent`를 `--text` 쪽으로 섞은 값으로 덧씌움, `--accent`와 틴트는 그대로), `--on-accent` 대 `--accent-fill` 4.5:1을 계산했다. 선택 배경은 기본 위와 보조(사이드바) 위 합성을 모두 본다. 같은 계산에서 기본 라이트·다크의 최저값은 라이트 `--muted` 4.531·링 4.312·아이콘 4.29, 다크 링 4.179·`--line-strong` 4.789·아이콘 5.439다. 섞은 뒤 hex로 반올림한 값으로 다시 검산했다. 출처 값 그대로는 살구 흰 버튼 글자 2.68, 점토 보조 글자 3.47, 종이비행기 바탕의 `--danger-text` 1.49 등 미달이 있어 부록 값은 보정 뒤의 값이다(종이비행기는 보조·누름 배경도 밝혀 검정 글자가 4.5를 넘게 했다). 보정 뒤 미달 조합은 없다.
- 테마 후보 선정: refero 수집 목록(design-styles 10개 분류, 187개)에서 바탕 색조(흰·크림·틴트·회색·검정·남색·유채색)와 accent 색상환이 겹치지 않게 26개를 골랐다. 흰 바탕+파랑 SaaS 계열(Notion·Calendly·Stripe·Lightdash)과 검정+파랑(Mercury·GitHub)은 뺐다. 표에 없는 값은 파생이며 `.theora/drafts/console-themes.md`에 `*`로 표시했다. 미리보기 `console-themes-preview.png`로 28개 모두 버튼·칩·제목줄이 읽히는 것을 확인했다(sweetgreen은 라임 버튼이 안 읽혀 Whimsical로 바꿨다).

## 1. 부족한 것

1. 테마가 라이트·다크 둘뿐이고 토큰이 `:root` 셀렉터에 묶여 있어 요소 단위 미리보기를 그릴 수 없다.
2. 상태 색이 다크 블록에 섞여 있어 테마마다 37개를 다시 써야 한다.
3. 테마 버튼이 토글이라 여러 세트 중에서 고를 수 없고, 고르기 전에 볼 수도 없다.

## 2. Task

### theme-tokens — 테마를 `data-theme` 토큰 블록 28개로 두고 상태 색을 scheme별로 나눈다

읽을 것: 본 설계 §0~1·부록, UI 표준 §3.1~3.2(`docs/core/ui-design-standard.md`), DESIGN §18.4(`docs/core/design/18-console.md`).

- `cmd/theora/console/console.css`: `:root[data-theme=dark]` 블록을 둘로 나눈다. 기본 색 15개 + `color-scheme:dark`는 `[data-theme=dark]`, scheme 색 22개는 `[data-scheme=dark]`. `:root`의 기본 색 15개와 `color-scheme:light`는 `:root,[data-theme=light]` 셀렉터로 바꾸고, `:root`의 scheme 색 22개와 `--accent-ring`·`--danger*`·`--log-*` 별칭은 `[data-scheme=light]`로 옮기고 같은 별칭을 `[data-scheme=dark]`에도 둔다(`:root`에는 치수·폰트만 남는다). `:793`의 `:root[data-theme=dark] .icon-btn.icon-danger:hover`는 `[data-scheme=dark] …`로 바꾼다. 포커스 외곽선 `outline:2px solid var(--accent)` 16곳과 `:696`의 `outline:1px solid var(--accent)`는 `var(--accent-ring)`으로 바꾼다(테마가 링을 보정하면 포커스도 같이 보이게). 부록의 테마 블록 26개를 한 줄씩 그대로 더한다(각 블록 앞 주석에 이름·출처 유지, 블록 안 보정값 포함).
- `cmd/theora/console/views.js`: `export const themes=[{id:'light',name:'기본 라이트',scheme:'light'},{id:'dark',name:'기본 다크',scheme:'dark'},…]` 28개(부록 순서). 다른 데이터는 두지 않는다(색은 CSS가 가진다).
- `cmd/theora/console/console.js:287-291`: 시작 때 저장값을 `themes`에서 찾아(없으면 `light`) `dataset.theme`·`dataset.scheme`을 둔다. 토글 핸들러는 지운다(다음 Task가 패널로 대체하므로 이 Task에서는 `#theme` 클릭이 아무것도 하지 않아도 된다). `applyTheme(id)` 하나를 두어 두 속성을 함께 바꾼다.
- 생산 변경 예상: CSS 약 +30줄(블록 26 + 라이트 셀렉터·scheme 분리)과 외곽선 치환 17곳, views.js 약 +30줄, console.js ±5줄.

테스트:
- `cmd/theora/console_toolbar_test.mjs`(ConsoleNavigation browser, Node 모의 DOM): 저장값 `dark`로 시작하면 `documentElement`가 `data-theme=dark`·`data-scheme=dark`이고, 저장값이 모르는 id면 `light`·`light`인 사례, `applyTheme('paper-clay')` 뒤 두 속성이 `paper-clay`·`light`인 사례. CSS 계산은 모의 DOM에 없으므로 요소 단위 색 적용은 §0 확인 (6)의 운영자 몫이다.
- 새 테스트 함수·TESTS.md 항목은 만들지 않는다(ConsoleNavigation 계약 안).
- 전체 검사는 gate가 한다.

DESIGN:
- `docs/core/ui-design-standard.md` §2-1 "강조색은 인디고 하나"를 "강조색은 테마의 accent 하나"로 고친다(인디고는 기본 테마의 값). §3.1 표 앞에 한 문단: "표의 라이트·다크는 기본 테마 둘의 값이다. 테마는 `[data-theme=<id>]` 블록이 이 표의 토큰(`--accent-ring` 제외)과 `color-scheme`만 정하고, §3.2 상태 색과 diff·그림자 토큰·별칭(`--accent-ring`·`--danger*`·`--log-*`)은 `[data-scheme=light|dark]`의 기본값을 받되 그 테마의 바탕에서 §3.9에 못 미치는 토큰만 블록 안에서 덧씌운다. 테마 목록은 `views.js`의 `themes`이며 색은 CSS에만 있다." §3.2 첫 줄에 "scheme별 기본값이며 테마는 §3.9 미달인 것만 덧씌운다."를, §3.1 표의 `--accent` 용도에서 "포커스 외곽선, 선택 링"을 빼고 `--accent-ring` 용도를 "포커스 외곽선, 선택 행 1px 안쪽 테두리. 테마의 `--accent`가 기본·보조·hover·누름·선택 배경에서 3:1 미달이면 테마 블록이 `--text` 쪽으로 섞은 값을 덧씌운다"로 고친다. §3.9에 "테마 28개 모두 같은 조합에서 위 기준을 계산해 맞췄다(보정값은 테마 블록 안): `--muted`·단독 아이콘·`--line-strong`·diff 글자색은 기본·보조면(점은 라벨과 짝이라 판정하지 않음), `--text-sub`·`--accent-text`는 거기에 hover·누름·선택(각각 기본 위·보조 위 합성), `--text`는 강한 선택까지, 선택 링은 기본·보조·hover·누름·선택(강한 선택 제외)."를 더한다.

변경 허용 경로:
- `cmd/theora/console/console.css`
- `cmd/theora/console/views.js`
- `cmd/theora/console/console.js`
- `cmd/theora/console_toolbar_test.mjs`
- `docs/core/ui-design-standard.md`

### theme-picker — 테마 버튼이 미리보기 패널을 열고 올리면 바뀌고 누르면 저장된다

읽을 것: 본 설계 §0, DESIGN §18.4, UI/UX 원칙의 팝오버·키보드 항목(`docs/core/uiux-principles.md`), `console.js`의 `#toolbar-menu` popover 처리(`:322-348`).

- `cmd/theora/console/index.html:47`: `#theme`에 `popovertarget="theme-menu"`를 두고 `aria-pressed`를 뺀다(라벨 `테마`). `#toasts` 옆 body 끝에 `<div id="theme-menu" popover>`를 둔다(헤더 자식 목록은 그대로라 `console_project_route_test.mjs`의 헤더 단언이 유지된다). 카드 28개는 `views.js`의 `themeCards(themes, current)`가 만든다: `<button class="theme-card" data-theme="<id>" data-scheme="<scheme>" aria-pressed>` 안에 축소 목업(§0)과 `<span>이름</span>`. 목업은 로그 화면 DOM을 흉내 낸 작은 정적 조각이며 `--bg-sub`·`--line`·`--text`·`--text-sub`·`--muted`·`--log-read`·`--accent-fill`·`--on-accent`·`--accent-text`·`--accent-soft`를 쓴다.
- `cmd/theora/console/console.js`: 패널 이벤트 셋. `pointerover`/`focusin`(카드) → `applyTheme(id)`; `pointerleave`(패널) → `applyTheme(saved)`; popover `toggle`(닫힘) → `applyTheme(saved)` 그리고 `$('theme').focus()`; `click`(카드) → `remember('theme',id)`, `saved=id`, 카드 `aria-pressed` 갱신, `hidePopover()`. Enter·Space는 버튼 요소라 click으로 온다. 좁은 화면에서 `#theme`가 `#toolbar-menu` 안으로 접혀도 `popovertarget`으로 같은 패널이 열린다(중첩 popover는 조상 관계로 함께 열려 있다). 패널 위치는 `#theme`의 `getBoundingClientRect()`로 열 때 한 번 잡는다(`#toolbar-menu`와 같은 방식).
- `cmd/theora/console/console.css`: `#theme-menu`는 `#toolbar-menu`와 같은 틀(고정 위치·`--shadow-pop`·`--bg`·`--line`)에 카드 격자 `grid-template-columns:repeat(auto-fill,minmax(150px,1fr))`, 최대 폭 `min(680px, 100vw - 16px)`, 세로는 `max-height:calc(100dvh - 56px)` 안에서 스크롤. 카드는 `background:var(--bg);color:var(--text);border:1px solid var(--line-strong);border-radius:var(--r-md)`이고 `aria-pressed=true`·포커스는 `--accent-ring` 2px 링이다(카드는 자기 테마의 `--accent-ring`으로 그려진다). 목업 치수는 §UI 표준 최소 터치 대상과 무관한 장식이므로 카드 전체가 하나의 버튼이다.
- 생산 변경 예상: HTML 약 3줄, views.js 약 20줄, console.js 약 20줄, CSS 약 15줄. 서버·설정·API 변경 없음.

테스트:
- `cmd/theora/console_toolbar_test.mjs`(Node 모의 DOM): §0 확인 (1)~(5) 사례 — 카드 28개와 `data-theme` 목록, 카드 `pointerover`·`focusin` 뒤 `documentElement.dataset.theme`·`dataset.scheme`, 패널 `pointerleave` 뒤 복귀(포커스는 그대로), `toggle`(newState `closed`) 뒤 복귀와 `activeElement`가 `#theme`, click 뒤 localStorage `theme`과 `aria-pressed`. 모의 DOM에 없는 것(CSS 계산, 네이티브 popover 열림, Tab·Enter 기본 동작, 중첩 popover)은 검사하지 않고 §0 확인 (6)으로 넘긴다.
- 새 테스트 함수·TESTS.md 항목은 만들지 않는다. 색 조합의 가독성(§0 확인 (6))은 착륙 뒤 운영자 캡처다.
- 전체 검사는 gate가 한다.

DESIGN:
- `docs/core/design/18-console.md` §18.4 헤더 문단의 "테마" 자리에 "테마 버튼은 테마 패널(popover)을 연다. 패널은 테마 28개의 자기 색 미리보기 카드이며 포인터·포커스가 닿은 카드의 테마를 화면 전체에 미리 적용하고, 패널을 벗어나거나 닫으면 저장된 테마로 돌아가며, 카드를 누르면 localStorage `theme`에 저장한다. 선택된 카드는 `aria-pressed`다."를 더한다.
- `docs/core/uiux-principles.md` §11 맥락을 지킵니다의 저장 목록(검색어·필터·정렬·펼침 상태 줄 근처)에 "테마 id는 브라우저 localStorage에 저장하고 미리보기는 저장하지 않는다." 한 줄을 더한다.

변경 허용 경로:
- `cmd/theora/console/index.html`
- `cmd/theora/console/views.js`
- `cmd/theora/console/console.js`
- `cmd/theora/console/console.css`
- `cmd/theora/console_toolbar_test.mjs`
- `docs/core/design/18-console.md`
- `docs/core/uiux-principles.md`

deps: `console-theme-picker/theme-tokens`(같은 파일을 고치고 `applyTheme`·`themes`를 쓴다).

touches(Goal): 위 두 Task의 변경 허용 경로 합집합. 다른 열린 Goal 중 `cmd/theora/console/console.js`·`console.css`를 고치는 것(로그 뷰 Goal 등록 시)과는 파일 대기로 순서가 잡힌다.

## 부록. 테마 블록 26개

출처는 refero 스타일 id 앞 8자리다. 값은 각 사이트 DESIGN.md 색 표 그대로이며, 표에 없어 파생한 값은 `.theora/drafts/console-themes.md`에 `*`로 표시되어 있다(여기서는 값만 싣는다). `bg-hover`는 `--text` 5%, `accent-soft`·`accent-strong`은 `--accent`의 16%·30% 알파이고(현재 다크 블록과 같은 규칙), `bg-active`는 출처에 고정값이 없을 때만 `--text` 9% 알파다. `on-accent`는 흰·검·`--text`·`--bg` 중 `--accent-fill` 위 대비가 가장 큰 값이다. 블록 끝의 상태·diff 토큰은 그 테마에서 §3.9 미달인 scheme 기본값을 덧씌우는 보정값이다.

```css
/* 점토 · Anthropic d469cba4 */
[data-theme=paper-clay]{--bg:#faf9f5;--bg-sub:#f0eee6;--bg-hover:rgba(20,20,19,0.05);--bg-active:rgba(20,20,19,0.09);--line:#cccbc8;--line-strong:#87867f;--text:#141413;--text-sub:#605f5a;--muted:#6b6b65;--accent:#d97757;--accent-text:#914a32;--accent-fill:#c6613f;--on-accent:#000000;--accent-soft:rgba(217,119,87,0.16);--accent-strong:rgba(217,119,87,0.3);--add-text:#227a46;--accent-ring:#b26349;color-scheme:light}
/* 양피지 · Superhuman 418b374a */
[data-theme=parchment]{--bg:#f2f0eb;--bg-sub:#ffffff;--bg-hover:rgba(41,40,39,0.05);--bg-active:rgba(41,40,39,0.09);--line:#e3e3e2;--line-strong:#666666;--text:#292827;--text-sub:#5d5d5d;--muted:#666666;--accent:#714cb6;--accent-text:#6d4aad;--accent-fill:#421d24;--on-accent:#ffffff;--accent-soft:rgba(113,76,182,0.16);--accent-strong:rgba(113,76,182,0.3);--add-text:#237b47;color-scheme:light}
/* 신문 · Monocle 9165ecb1 */
[data-theme=newsprint]{--bg:#fdfcf3;--bg-sub:#fdfbe4;--bg-hover:rgba(0,0,0,0.05);--bg-active:rgba(0,0,0,0.09);--line:#d9d9d9;--line-strong:#6e6e6e;--text:#000000;--text-sub:#636363;--muted:#6e6e6e;--accent:#ffc500;--accent-text:#7c5f00;--accent-fill:#ffc500;--on-accent:#000000;--accent-soft:rgba(255,197,0,0.16);--accent-strong:rgba(255,197,0,0.3);--accent-ring:#9e7a00;color-scheme:light}
/* 민트 · User Interviews 376baf20 */
[data-theme=mint]{--bg:#f2f8f7;--bg-sub:#e4f0f1;--bg-hover:rgba(40,51,56,0.05);--bg-active:rgba(40,51,56,0.09);--line:#cae1e2;--line-strong:#549384;--text:#283338;--text-sub:#333333;--muted:#5e6d72;--accent:#156152;--accent-text:#156152;--accent-fill:#1c5d5f;--on-accent:#ffffff;--accent-soft:rgba(21,97,82,0.16);--accent-strong:rgba(21,97,82,0.3);--add-text:#237a47;color-scheme:light}
/* 살구 · Headspace 035a098b */
[data-theme=apricot]{--bg:#f9f4f2;--bg-sub:#ffffff;--bg-hover:rgba(45,44,43,0.05);--bg-active:rgba(45,44,43,0.09);--line:#e2ded9;--line-strong:#8f8b86;--text:#2d2c2b;--text-sub:#44423f;--muted:#63605d;--accent:#0061ef;--accent-text:#0759d0;--accent-fill:#f47d31;--on-accent:#000000;--accent-soft:rgba(0,97,239,0.16);--accent-strong:rgba(0,97,239,0.3);color-scheme:light}
/* 자주 · Whimsical 8e153a14 */
[data-theme=plum-ink]{--bg:#ffffff;--bg-sub:#f5f4f5;--bg-hover:rgba(37,8,53,0.05);--bg-active:rgba(37,8,53,0.09);--line:#ebe6ee;--line-strong:#6a5b72;--text:#250835;--text-sub:#473054;--muted:#6a5b72;--accent:#ab2fed;--accent-text:#9027c8;--accent-fill:#250835;--on-accent:#ffffff;--accent-soft:rgba(171,47,237,0.16);--accent-strong:rgba(171,47,237,0.3);color-scheme:light}
/* 산딸기 · Airbnb c2325884 */
[data-theme=raspberry]{--bg:#f7f7f7;--bg-sub:#ffffff;--bg-hover:rgba(34,34,34,0.05);--bg-active:rgba(34,34,34,0.09);--line:#ebebeb;--line-strong:#8b8b8b;--text:#222222;--text-sub:#5e5e5e;--muted:#6a6a6a;--accent:#e00b41;--accent-text:#ba103b;--accent-fill:#ff385c;--on-accent:#000000;--accent-soft:rgba(224,11,65,0.16);--accent-strong:rgba(224,11,65,0.3);color-scheme:light}
/* 잔디 · Duolingo 7088d695 */
[data-theme=grass]{--bg:#ffffff;--bg-sub:#f7f7f7;--bg-hover:rgba(75,75,75,0.05);--bg-active:rgba(75,75,75,0.09);--line:#e5e5e5;--line-strong:#8d8d8d;--text:#4b4b4b;--text-sub:#676767;--muted:#717171;--accent:#58cc02;--accent-text:#457226;--accent-fill:#58cc02;--on-accent:#000000;--accent-soft:rgba(88,204,2,0.16);--accent-strong:rgba(88,204,2,0.3);--accent-ring:#529322;color-scheme:light}
/* 라벤더 · Lusion 1b44386e */
[data-theme=lavender]{--bg:#f0f1fa;--bg-sub:#ffffff;--bg-hover:rgba(0,0,0,0.05);--bg-active:rgba(0,0,0,0.09);--line:#e4e6ef;--line-strong:#2b2e3a;--text:#000000;--text-sub:#2b2e3a;--muted:#696d7d;--accent:#1a2ffb;--accent-text:#1a2ffb;--accent-fill:#c1ff00;--on-accent:#000000;--accent-soft:rgba(26,47,251,0.16);--accent-strong:rgba(26,47,251,0.3);--add-text:#227b47;color-scheme:light}
/* 복숭아 · Monad fc84e9f0 */
[data-theme=peach]{--bg:#f6f3f1;--bg-sub:#cfdaf5;--bg-hover:rgba(36,36,36,0.05);--bg-active:rgba(36,36,36,0.09);--line:#cecac8;--line-strong:#797776;--text:#242424;--text-sub:#4e4d4d;--muted:#5f5e5d;--accent:#2b59d1;--accent-text:#294ba4;--accent-fill:#ff9473;--on-accent:#000000;--accent-soft:rgba(43,89,209,0.16);--accent-strong:rgba(43,89,209,0.3);--add-text:#236a40;color-scheme:light}
/* 이끼 · PostHog 56cd3725 */
[data-theme=moss]{--bg:#eeefe9;--bg-sub:#fdfdf8;--bg-hover:rgba(35,37,29,0.05);--bg-active:#e5e7e0;--line:#bfc1b7;--line-strong:#65675e;--text:#23251d;--text-sub:#4d4f46;--muted:#65675e;--accent:#b17816;--accent-text:#7e5a19;--accent-fill:#eb9d2a;--on-accent:#000000;--accent-soft:rgba(177,120,22,0.16);--accent-strong:rgba(177,120,22,0.3);--add-text:#237a46;--accent-ring:#a67117;color-scheme:light}
/* 라임 · Linear 90ce5883 */
[data-theme=lime-void]{--bg:#08090a;--bg-sub:#0f1011;--bg-hover:rgba(255,255,255,0.05);--bg-active:#161718;--line:#23252a;--line-strong:#606265;--text:#ffffff;--text-sub:#d0d6e0;--muted:#8a8f98;--accent:#e4f222;--accent-text:#e4f222;--accent-fill:#e4f222;--on-accent:#000000;--accent-soft:rgba(228,242,34,0.16);--accent-strong:rgba(228,242,34,0.3);color-scheme:dark}
/* 에메랄드 · Supabase 632249f1 */
[data-theme=emerald]{--bg:#121212;--bg-sub:#242424;--bg-hover:rgba(250,250,250,0.05);--bg-active:rgba(250,250,250,0.09);--line:#2e2e2e;--line-strong:#707070;--text:#fafafa;--text-sub:#b4b4b4;--muted:#8b8b8b;--accent:#3ecf8e;--accent-text:#00c573;--accent-fill:#3ecf8e;--on-accent:#000000;--accent-soft:rgba(62,207,142,0.16);--accent-strong:rgba(62,207,142,0.3);color-scheme:dark}
/* 산호 · Raycast 3b6a17f0 */
[data-theme=coral-void]{--bg:#040506;--bg-sub:#07080a;--bg-hover:rgba(255,255,255,0.05);--bg-active:#111214;--line:#1b1c1e;--line-strong:#5d5e5e;--text:#ffffff;--text-sub:#9c9c9d;--muted:#797a7b;--accent:#ff6363;--accent-text:#ff6363;--accent-fill:#ff6363;--on-accent:#000000;--accent-soft:rgba(255,99,99,0.16);--accent-strong:rgba(255,99,99,0.3);color-scheme:dark}
/* 자두 · Doppler 10654184 */
[data-theme=plum]{--bg:#1c1624;--bg-sub:#2d2734;--bg-hover:rgba(241,240,236,0.05);--bg-active:rgba(241,240,236,0.09);--line:rgba(229,231,235,.12);--line-strong:#77737b;--text:#f1f0ec;--text-sub:#d0c9c4;--muted:#a5a2a5;--accent:#b997ff;--accent-text:#b997ff;--accent-fill:#6b13f5;--on-accent:#ffffff;--accent-soft:rgba(185,151,255,0.16);--accent-strong:rgba(185,151,255,0.3);color-scheme:dark}
/* 호두 · ORYZO 1f204e95 */
[data-theme=walnut]{--bg:#100904;--bg-sub:#382416;--bg-hover:rgba(255,237,215,0.05);--bg-active:rgba(255,237,215,0.09);--line:#40372e;--line-strong:#817364;--text:#ffedd7;--text-sub:rgba(255,237,215,.75);--muted:#9d9080;--accent:#dc5000;--accent-text:#ea8f56;--accent-fill:#dc5000;--on-accent:#000000;--accent-soft:rgba(220,80,0,0.16);--accent-strong:rgba(220,80,0,0.3);--accent-ring:#df5d11;color-scheme:dark}
/* 심해 · Copilot Money 91b110da */
[data-theme=deep-sea]{--bg:#000814;--bg-sub:#010d1e;--bg-hover:rgba(255,255,255,0.05);--bg-active:#001533;--line:#11263b;--line-strong:#5c6f8a;--text:#ffffff;--text-sub:#ccced0;--muted:#999ca1;--accent:#1c6cff;--accent-text:#3c81ff;--accent-fill:#1c6cff;--on-accent:#000000;--accent-soft:rgba(28,108,255,0.16);--accent-strong:rgba(28,108,255,0.3);color-scheme:dark}
/* 밤하늘 · Reflect e7f92774 */
[data-theme=night-sky]{--bg:#030014;--bg-sub:#060317;--bg-hover:rgba(244,240,255,0.05);--bg-active:#10093a;--line:rgba(244,240,255,.12);--line-strong:#72707b;--text:#f4f0ff;--text-sub:#a8a6b7;--muted:#918ea0;--accent:#9382ff;--accent-text:#9382ff;--accent-fill:#5046e4;--on-accent:#ffffff;--accent-soft:rgba(147,130,255,0.16);--accent-strong:rgba(147,130,255,0.3);color-scheme:dark}
/* 심록 · Sauce Labs d271a6c4 */
[data-theme=deep-green]{--bg:#132322;--bg-sub:#0e1a19;--bg-hover:rgba(255,255,255,0.05);--bg-active:rgba(255,255,255,0.09);--line:rgba(255,255,255,.1);--line-strong:#828786;--text:#ffffff;--text-sub:#d0d3d3;--muted:#848988;--accent:#3ddc91;--accent-text:#3ddc91;--accent-fill:#3ddc91;--on-accent:#000000;--accent-soft:rgba(61,220,145,0.16);--accent-strong:rgba(61,220,145,0.3);color-scheme:dark}
/* 무대 · MasterClass 4367b4cd */
[data-theme=stage]{--bg:#222326;--bg-sub:#191c21;--bg-hover:rgba(255,255,255,0.05);--bg-active:#272c33;--line:#43454c;--line-strong:#9ea0a9;--text:#ffffff;--text-sub:#d3d4d8;--muted:#9ea0a9;--accent:#e32652;--accent-text:#ed708d;--accent-fill:#e32652;--on-accent:#000000;--accent-soft:rgba(227,38,82,0.16);--accent-strong:rgba(227,38,82,0.3);--accent-ring:#e42a55;color-scheme:dark}
/* 흑연 · Huly d018e81d */
[data-theme=graphite]{--bg:#303236;--bg-sub:#111111;--bg-hover:rgba(255,255,255,0.05);--bg-active:rgba(255,255,255,0.09);--line:#4a4b50;--line-strong:#7d7e7f;--text:#ffffff;--text-sub:#d1d1d1;--muted:#999ba2;--accent:#ff8964;--accent-text:#ff9777;--accent-fill:#ff8964;--on-accent:#000000;--accent-soft:rgba(255,137,100,0.16);--accent-strong:rgba(255,137,100,0.3);color-scheme:dark}
/* 종이비행기 · Flying Papers 7d254296 */
[data-theme=paper-plane]{--bg:#8584bd;--bg-sub:#a3a2d0;--bg-hover:rgba(26,26,26,0.05);--bg-active:rgba(249,245,242,.15);--line:rgba(249,245,242,.3);--line-strong:#3e3d3d;--text:#1a1a1a;--text-sub:#1c1c1c;--muted:#222226;--accent:#f4ed36;--accent-text:#1a1a1a;--accent-fill:#f4ed36;--on-accent:#000000;--accent-soft:rgba(244,237,54,0.16);--accent-strong:rgba(244,237,54,0.3);--pending-icon:#3c3c40;--ready-icon:#2d3e5c;--running-icon:#1e4348;--blocked-icon:#5d2f31;--done-icon:#234331;--warn-icon:#4a391c;--danger-text:#282021;--add-text:#1c231f;--del-text:#282021;--accent-ring:#39381e;color-scheme:dark}
/* 녹 · Hungry Tiger 47f15da7 */
[data-theme=rust]{--bg:#823513;--bg-sub:#402011;--bg-hover:rgba(255,255,255,0.05);--bg-active:rgba(255,255,255,0.09);--line:#6b2e12;--line-strong:#c39472;--text:#ffffff;--text-sub:#f3d7b8;--muted:#e3b98f;--accent:#faae33;--accent-text:#fcd391;--accent-fill:#faae33;--on-accent:#000000;--accent-soft:rgba(250,174,51,0.16);--accent-strong:rgba(250,174,51,0.3);--pending-icon:#999ba4;--ready-icon:#689cf6;--blocked-icon:#ef777b;--danger-text:#ffa7ab;--add-text:#7fd0a2;--del-text:#ffa7ab;color-scheme:dark}
/* 포도주 · Impossible Foods 04961c7d */
[data-theme=wine]{--bg:#260212;--bg-sub:#4f0423;--bg-hover:rgba(255,255,255,0.05);--bg-active:rgba(255,255,255,0.09);--line:#000000;--line-strong:#ffc7c6;--text:#ffffff;--text-sub:#ffc7c6;--muted:#af8388;--accent:#e10600;--accent-text:#ffc7c6;--accent-fill:#e10600;--on-accent:#ffffff;--accent-soft:rgba(225,6,0,0.16);--accent-strong:rgba(225,6,0,0.3);--accent-ring:#e8423d;color-scheme:dark}
/* 청록 · Auros 21cfe0c1 */
[data-theme=teal-deep]{--bg:#012624;--bg-sub:#011d1c;--bg-hover:rgba(255,255,255,0.05);--bg-active:#003734;--line:rgba(255,255,255,.1);--line-strong:#707777;--text:#ffffff;--text-sub:#bbc7c6;--muted:#848a8a;--accent:#fde9ff;--accent-text:#edfffe;--accent-fill:#003734;--on-accent:#ffffff;--accent-soft:rgba(253,233,255,0.16);--accent-strong:rgba(253,233,255,0.3);color-scheme:dark}
/* 노랑별 · Index b136f0a0 */
[data-theme=indigo-star]{--bg:#04061c;--bg-sub:#0c0a2b;--bg-hover:rgba(255,255,255,0.05);--bg-active:#2c2b52;--line:#292a4d;--line-strong:#61616e;--text:#ffffff;--text-sub:#b4b4bb;--muted:#9b9ba4;--accent:#ffff00;--accent-text:#ffff00;--accent-fill:#665eff;--on-accent:#000000;--accent-soft:rgba(255,255,0,0.16);--accent-strong:rgba(255,255,0,0.3);color-scheme:dark}
```
