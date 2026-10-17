# 설계 채팅의 답이 그림과 위젯을 그려 보여 준다 (design-visuals)

설계 채팅의 설계자가 답에 그림(SVG)이나 작은 인터랙티브 화면(HTML)을 넣으면 콘솔이 그 자리에서 그려 보여 준다. 웹 접근은 이 Goal에 없고 MCP 연결 Goal에서 다룬다(사용자 결정 2026-10-17).

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**관측 (운영 세션, 2026-10-17, main e3503e32).**
- 콘솔의 Markdown 변환 `md()`는 입력 전체를 먼저 escape하고 코드 블록을 `<pre><code>`로 둔다(`cmd/theora/console/views.js:7`·`:42`). 원문 HTML은 글자로만 보인다(`TestConsoleMarkdownEscapes`).
- 모든 콘솔 응답은 `Content-Security-Policy: default-src 'self'`를 받는다(`cmd/theora/ui.go:56`). srcdoc iframe은 이 정책을 물려받으므로 인라인 스크립트·스타일을 쓸 수 없다.

**사용자 결정 (2026-10-17).** 설계 채팅 도구를 보완한다: 시각화 위젯. 웹(검색·페이지 읽기·GitHub)은 MCP로 통일해 별도 Goal에서, PC 제어는 만능 비서 모드에서 다룬다.

**결과.** 설계자가 답에 ```` ```svg ```` 또는 ```` ```html ```` 코드 블록을 넣으면 콘솔은 그 블록을 sandbox iframe으로 그린다. iframe 문서는 전용 경로 `/visual`에서 오며 그 응답만의 CSP(인라인 스크립트·스타일 허용, 외부 리소스 로딩 금지)를 받고, 콘솔과 origin이 다르며(`allow-same-origin` 없음, 응답 CSP의 `sandbox`), 콘솔의 색 변수를 받고, 높이는 내용에 맞춘다. 같은 `md()`를 쓰는 Goal 설계 보기에서도 같다.

**범위 밖.** 웹 접근(MCP 연결 Goal). PC 제어. mermaid 등 새 JS 의존성. 실행 중 테마 전환 때 이미 그린 iframe의 색 갱신. 문서의 자기 이동 차단.

**확인 방법.** 완료 조건 테스트(§2), Task gate exit 0. 브라우저 동작은 gate 밖이므로 착륙 뒤 운영 세션이 설계 채팅에서 확인해 남긴다: (a) "흐름을 그림으로" → 그려진 SVG, (b) 작은 HTML 위젯(버튼으로 값이 바뀌는 것)이 동작하고 높이가 맞으며 `fetch`가 CSP로 막히고 `parent.document` 접근이 실패함, (c) `/visual#<script>…localStorage…</script>`를 주소창으로 직접 열어도 `localStorage` 접근이 SecurityError로 막힘.

## 1. 부족한 것

1-1. 설계자 계약이 그림 블록을 모른다.
1-2. 콘솔이 svg·html 블록을 글자로만 보이고, 콘솔 CSP 아래에서는 인라인 스크립트가 도는 iframe을 만들 수 없다.

## 2. Task

### chat-visuals — 답의 svg·html 블록을 sandbox iframe으로 그린다

읽을 것: 본 설계 §0·§1, `cmd/theora/console/views.js`(`esc`, `md`, `mdBlocks`), `cmd/theora/console/console.js`(전역 이벤트 등록부), `cmd/theora/console/console.css`(`:root` 색 변수), `cmd/theora/ui.go`(헤더), `cmd/theora/console_api.go`(`uiKnownPath`, 정적 자산 제공), `cmd/theora/console_pages_test.go:20`·`console_test.go:205`(CSP 단언), `cmd/theora/console_detail_tabs_test.go`(`TestConsoleMarkdownEscapes`), node로 도는 콘솔 테스트 예(`cmd/theora/console_engine_menu_test.go`와 .mjs), `roles/designer/agent.md`, `docs/core/ui-design-standard.md`.

구현:
- 새 자산 `cmd/theora/console/visual.html`: 고정 문서. 인라인 loader 하나가 `location.hash`를 `decodeURIComponent`해 `document.open()`·`document.write()`·`document.close()`로 쓴다. 다른 것은 없다.
- `GET /visual`: `uiKnownPath`에 더하고 `visual.html`을 `text/html; charset=utf-8`로 준다. 이 응답만 CSP를 `sandbox allow-scripts; default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; font-src data:`로 덮어쓴다(document.write로 쓴 내용에도 같은 문서의 정책이 적용된다). CSP의 `sandbox`가 있으므로 `/visual#…`을 iframe 밖에서 직접 열어도 문서는 opaque origin이라 콘솔의 저장소·쿠키·API에 닿지 못한다. 보장은 콘솔 DOM·저장소 격리와 외부 리소스 로딩(fetch·이미지·스크립트·스타일 파일) 차단까지다. 문서가 자기 자신을 다른 URL로 이동시키는 것은 CSP로 막지 않는다. iframe 안에는 모델이 쓴 내용뿐이고 콘솔 데이터에 닿을 수 없으므로 이 한계를 받아들인다. 다른 모든 응답의 `default-src 'self'`는 그대로다. 콘솔 페이지는 `default-src 'self'`라 같은 origin의 `/visual`을 frame으로 열 수 있다. host 검사는 다른 경로와 같다.
- `mdBlocks`: 여는 줄이 정확히 ```` ```svg ```` 또는 ```` ```html ````이고 내용이 200,000자 이하인 블록은 `<pre>` 대신 `<iframe class="md-visual" sandbox="allow-scripts" src="/visual#…" title="그림">`으로 낸다. hash는 `encodeURIComponent(머리 + 원문)`이다. 원문은 `md()`가 escape한 블록 줄에서 `esc`의 다섯 치환을 되돌려 얻는다. `encodeURIComponent` 결과에는 `"`·`<`·`>`·`&`가 없으므로 속성을 끝내지 못한다. 상한을 넘거나 다른 언어 표시는 지금처럼 `<pre><code>`.
- 머리: 콘솔 `:root`의 색 변수 여덟 개(`--text`·`--text-sub`·`--bg-sub`·`--line`·`--accent`·`--done`·`--warn`·`--blocked`)와 투명 배경·글꼴을 담은 `<style>`, 높이 알림 `<script>`(`load`와 `ResizeObserver`에서 `parent.postMessage({mdVisualHeight: document.documentElement.scrollHeight}, '*')`). 색 값은 렌더할 때 `getComputedStyle(document.documentElement)`에서 읽는다. `md()`는 node 테스트에서도 돌아야 하므로 `document`가 없으면 변수 없이 낸다.
- `console.js`: `message` 이벤트에서 `event.source`가 `iframe.md-visual`의 `contentWindow`인 것을 찾아 높이를 `min(값, 800)`px로 둔다. 숫자가 아니거나 해당 iframe이 없으면 무시한다.
- `console.css`: `.md-visual{width:100%;border:0;display:block}`.
- `roles/designer/agent.md`에 한 문장: "For a diagram or a small interactive view, put a ```svg or ```html block in reply text; the console renders it in a sandbox isolated from the console that cannot load external resources, so use inline styles and the console color variables (var(--text), var(--text-sub), var(--bg-sub), var(--line), var(--accent), var(--done), var(--warn), var(--blocked)) and no external resources."
- production 약 40줄. 전체 검사는 gate가 한다. implementer는 이 Task의 node·Go 테스트와 `go test ./cmd/theora -run 'ConsoleMarkdown|ConsoleVisual|ConsolePages' -count=1`, `go test ./core/agent -run TestRoleContractsLengthAndContent -count=1`만 돌린다.

완료 조건 테스트:
- `TestConsoleVisualRoute` (`cmd/theora`): `GET /visual`은 200, `text/html`, `visual.html` 본문, CSP가 위 문자열(`sandbox allow-scripts`로 시작)과 정확히 같다. `/`와 `/static/console.js`의 CSP는 그대로 `default-src 'self'`다. 허용되지 않은 host는 지금처럼 403이다.
- `TestConsoleVisualBlocksJS` (`cmd/theora`, `console_visual_test.mjs`를 node로 실행): 실제 `views.js`의 `md()`에 대해 (a) ```` ```svg ````·```` ```html ```` 블록은 `sandbox="allow-scripts"`이고 `allow-same-origin`이 없으며 `src`가 `/visual#`로 시작하는 iframe 하나이고, hash를 `decodeURIComponent`하면 원문(`<svg …>`, `"`·`<`·`&` 포함)이 그대로 나온다. (b) 원문에 `"><script>`가 있어도 iframe 속성 밖에 `<script`가 생기지 않는다. (c) ```` ```go ````·언어 없는 블록과 200,000자를 넘는 svg 블록은 `<pre><code>`. (d) 블록 밖 원문 HTML은 지금처럼 글자다.
- `TestConsoleVisualHeight` (같은 mjs): 높이 처리기가 자기 iframe의 메시지에만 반응하고 800px 상한·숫자 아닌 값 무시를 지킨다.
- `TestConsoleMarkdownEscapes`가 그대로 통과한다(escape 뒤 변환 순서 유지).
- 역할 계약 테스트(`TestRoleContractsLengthAndContent`)가 통과한다.

변경 허용 경로: `cmd/theora/console/views.js`, `cmd/theora/console/console.js`, `cmd/theora/console/console.css`, `cmd/theora/console/visual.html`(새), `cmd/theora/ui.go`, `cmd/theora/console_api.go`, `cmd/theora/console_visual_test.go`(새), `cmd/theora/console_visual_test.mjs`(새), `cmd/theora/console_detail_tabs_test.go`, `roles/designer/agent.md`, `core/agent/packet_test.go`.
touches: `cmd/theora/console/views.js`, `cmd/theora/console/console.js`, `cmd/theora/console/console.css`, `cmd/theora/ui.go`, `cmd/theora/console_api.go`, `roles/designer/agent.md`. deps: 없음.

brief — 왜: 설계 대화에서 흐름·구조를 글로만 설명해 이해가 느리다. 무엇을: 답의 svg·html 블록이 콘솔에서 그림·위젯으로 보인다. 어떻게: `md()`가 그 블록을 `/visual#<내용>` sandbox iframe으로 내고, `/visual`은 그 응답만의 CSP를 받아 내용을 document.write하며, console.js가 높이를 맞춘다.

## 3. 설계 리뷰 네 질문

1. 엔진 밖 행위자: 그림 블록은 sandbox iframe 안에서만 돈다. 모델이 쓴 HTML은 opaque origin이라 콘솔 DOM·쿠키·API에 닿지 못하고, `/visual`의 CSP로 외부 리소스를 불러오지 못한다(자기 문서 이동은 막지 않는다. 보낼 콘솔 데이터가 없다).
2. 엔진 자기 수정: `cmd/theora` 변경이라 착륙 뒤 재빌드되고, 콘솔 자산·UI 서버(`/visual`)는 UI 재시작 때 반영된다. 엔진의 스케줄·실행 동작은 바뀌지 않는다.
3. 전환: DB·설정 변경 없음.
4. 다른 Goal: G-193 console-standard의 goal-review와 screen-push의 `browser-board`·`goal-review`가 `console.js`·`console.css`를 touches로 갖는다. 실행 중인 Task와 touches가 겹치면 동시에 돌지 않을 뿐, 독립 Goal review가 끝나는 순서는 보장되지 않는다(Goal review는 Task를 ready에 둔 채 run을 만든다, `core/store/goal_review.go:64`). `chat-visuals`는 그 Goal들의 결과에 기대지 않으므로 deps 없이 둔다. 같은 파일을 동시에 고치지 않는 것만 필요하다. `roles/designer/agent.md`·`cmd/theora/ui.go`·`cmd/theora/console_api.go`를 touches로 가진 실행 중 Task는 없다(2026-10-17 조회).
