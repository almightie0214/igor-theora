# 입력창 아래 컨텍스트·선택 버튼을 정돈한다 (composer-refine)

설계 대화에서 답마다 붙던 컨텍스트 글자가 사라지고, 입력창 아래에는 `컨텍스트 42.8k / 1M 4%` 한 줄과 그 아래 폭 있는 막대가 보이며, 프로젝트·모델 버튼은 테두리와 화살표 없이 옅은 배경으로 보이다가 마우스를 올리면 더 진해진다.

## 0. 결과

- 원래 요청(2026-10-25): "전체 누적 컨텍스트를 각 채팅에서도 보여줄 필요는 없을 것 같고, 입력창 하단의 컨텍스트 정보도 조금 더 세련되게, 알기 쉽게 했으면 좋겠어. 지금은 '컨텍스트'와 1000.k 사이가 너무 멀어서 어색해. 그리고 프로젝트 선택이나 모델 선택 같은 버튼은 outline 없이 배경만 살짝 진하게 바꾸고, v 같은 인디케이터 없이, 마우스 오버하면 좀 더 진해지게 했으면 좋겠어."
- 사용자가 정한 것(결정 카드 답):
  1. 각 답에서 빼는 것은 답 메타 줄의 `마지막 완료 요청 컨텍스트 …` 부분이다. 대화 머리의 `누적 사용량`은 남긴다.
  2. 입력창 아래 컨텍스트는 글자 한 줄을 쓰되, 그 아래에 폭이 있는 막대를 둔다(목업 기준, 얇은 선이 아니라 6px 막대).
  3. 100만 이상의 수는 M 단위로 쓴다(`1000.0k` → `1M`).
- 관찰 가능한 결과:
  - 설계 대화의 각 답 아래 메타 줄은 `시각 · 모델 · 소요 · 입력 (캐시) · 출력`에서 끝난다. 대화 머리의 `누적 사용량 · 입력 … · 출력 …`은 그대로 있다.
  - 입력창 아래 설정 줄 가운데에 `컨텍스트 116.6k / 1M 12%`처럼 라벨·값·비율이 한 줄로 붙어 있고, 그 바로 아래 같은 폭의 6px 막대가 비율만큼 채워진다. 75% 이상은 경고색, 90% 이상은 위험색이다. 측정이 없으면 `컨텍스트 — / 1M`, 창을 모르면 `컨텍스트 116.6k / 창 크기 미확인`, 둘 다 없으면 `컨텍스트 측정값 없음`이고 막대는 비어 있다.
  - 설계 대화 화면의 모든 토큰 수는 100만 이상이면 `1.2M`, `2M`처럼 M으로 쓴다(머리 누적 사용량 포함). 100만 미만은 지금처럼 `116.6k`다.
  - 새 대화의 프로젝트 버튼과 모델 버튼은 테두리가 없고 옅은 배경(`--bg-hover`)이며, 프로젝트 버튼의 chevron이 없다. 마우스를 올리거나 목록이 열려 있으면 배경이 한 단계 진해진다(`--bg-active`). 키보드 포커스 링은 그대로다.
- 확인 방법:
  - 리뷰 전(구현자, Task worktree, 엔진이 기록하는 candidate gate): §7의 완료 조건 테스트 `TestConsoleScreen`(rowsBrowser 컨텍스트 값·비율·상태·접근 이름·포커스)과 `TestConsoleChat`(ChatDOM 답 메타 줄 전체 글자·머리 M 표기). 둘 다 DOM 글자·속성·상태 클래스만 본다.
  - 리뷰(독립 리뷰어): 막대 높이·간격·색, 버튼 테두리·배경·hover 규칙은 DESIGN §3.3에 따라 테스트로 단언하지 않고 diff의 CSS를 UI 디자인 표준 §3.4·§3.5·§5.7과 대조한다.
  - 착륙 뒤(운영 세션, REVIEW-PROTOCOL §8): UI를 새 판본으로 바꾼 뒤 1440×900·1024×768·390×844 × 라이트·다크 캡처로 설정 줄의 컨텍스트 한 줄·막대(채움·경고색 포함), 테두리·chevron 없는 프로젝트·모델 버튼, 컨텍스트 없는 답 메타 줄을 확인하고 `.theora/evidence/composer-refine/`에 남겨 사용자에게 보낸다. hover·열림 때 진해짐은 정적 캡처로 보이지 않으므로 사용자가 실제 마우스로 확인한다.

## 1. 부족한 것

근거 줄은 통합 head `origin/main`(2a0c943) 기준으로 직접 읽었다.

1-1. 답 메타 줄이 그 턴의 컨텍스트를 붙인다. `cmd/theora/console/design.js.d/00-templates.js:138`의 `detail`이 `tokens(turn)` 뒤에 `t('마지막 완료 요청 컨텍스트')`와 `contextValue(...)`를 잇는다. 번역 표 `core/lang/{en,ja,zh-Hans,zh-Hant}/chat.json:48`에 이 키가 있다.
1-2. 입력창 아래 컨텍스트는 사용현황 공용 막대(`quota-bar`) 모양이라 라벨과 값이 양 끝으로 벌어진다. 템플릿 `00-templates.js:40`은 `quota-label`과 `context-value` 두 자식이고, `cmd/theora/console/console.css.d/38-design.css:134-135`가 막대를 240px 폭에 두고 값을 `margin-left:auto`로 오른쪽 끝에 붙인다. 채움은 글자 뒤 배경(`04-sidebar.css:36-41`의 `::before`와 라벨 gradient)이라 별도의 막대가 없다.
1-3. 수 표기가 100만 이상도 k다. `00-templates.js:5`의 `count`는 `n>=1000`이면 `(n/1000).toFixed(1)+'k'`이므로 1,000,000이 `1000.0k`가 된다. `contextValue`(`00-templates.js:8-12`)는 비율을 `(12%)`로 값 문자열 안에 붙인다.
1-4. `paintContext`(`cmd/theora/console/design.js.d/12-panels.js:74-91`)는 값과 비율을 한 문자열로 쓰고 `quota-bar context-bar` 클래스를 두며 `V.quotaFill(node.parentElement)`로 채움을 넣는다. 재사용할 것: 측정 선택(`c.context_model`·`context_used`·`context_window`), 창 대체(`currentModel`·`modelCapability`), 툴팁(`마지막 완료 요청 · 턴 N · 모델`, 선택 모델이 다르면 앞 안내), `V.quotaTone`의 75/90 판정, 같은 값이면 노드를 다시 쓰지 않는 포커스 보존.
1-5. 프로젝트·모델 버튼은 기본 버튼 테두리와 chevron을 가진다. `cmd/theora/console/console.css.d/02-base.css:5`가 모든 버튼에 `border:1px solid var(--line)`·`background:var(--bg)`를, `:11`이 hover `--bg-hover`를 준다. `38-design.css:148-150`의 `#design-model,#design-project`는 크기·글자만 바꾼다. `cmd/theora/console/design.js.d/14-draw.js:136`의 `paintProject`가 이름 뒤에 `V.chevron(false)`를 붙인다. 모델 버튼에는 이미 chevron이 없다(`24-models.js`의 `put(select,'<span>…</span>')`).
1-6. 현재 계약 문서가 옛 모양을 정한다. DESIGN §20.9 `docs/core/design/20-design-chat.md:223`은 `quota-bar context-bar` 막대·오른쪽 정렬 값·`116.6k / 1000.0k (12%)` 표기·§18.10 공용 막대 규칙을 쓰고, `:192`는 설정 줄의 컨텍스트 막대 위치를 쓴다. UI 디자인 표준 `docs/core/ui-design-standard.md:282`는 프로젝트 버튼이 모델 버튼과 테두리를 공유하고 SVG chevron을 붙인다고 쓴다.
1-7. 테스트가 옛 값을 단언한다. `cmd/theora/console_rows_test.mjs:694-743`은 `quota-label`·`context-value` 자식 글자와 `116.6k / 1000.0k (12%)`·`1200.0k / 1000.0k (120%)` 같은 값을 단언한다(`:708`, `:713`, `:719-722`, `:730`, `:740`). `cmd/theora/console_chat_test.mjs:244`는 넓은 화면 답 메타 줄의 시작(`/\d\d:\d\d · gpt-6\.1-sol · 소요/`)만 보고 줄 전체를 보지 않는다.

관찰: 로컬 checkout(브랜치 `fix/assistant-name-label`, origin/main과 다름)에서 `go test ./cmd/theora -run "TestConsoleScreen|TestConsoleChat|TestConsoleNavigation" -count=1`이 exit 0이었다. origin/main 자체에서 실행하지는 않았다.

## 2. 답 메타 줄

`thread`의 `detail`은 `실제 모델 · 소요 · 입력 (캐시) · 출력`까지만 만든다. 턴의 `context_used`·`context_window` 필드와 서버 응답은 그대로 두고 화면에서만 쓰지 않는다. 좁은 화면의 `모델·토큰` 펼침, 답 시각 `data-fold-keep`, 대화 머리 `누적 사용량`은 바꾸지 않는다. 쓰이지 않게 된 번역 키 `마지막 완료 요청 컨텍스트`는 네 언어 표에서 지운다(`TestLanguageTables`는 쓰이는 키의 누락만 검사한다).

## 3. 입력창 아래 컨텍스트 표시

DOM(id `design-context`는 유지해 설정 줄 순서 검사 `console_rows_test.mjs:626`과 접힘 밖 배치를 잇는다):

```html
<div id="design-context" class="context-meter" tabindex="0">
 <span class="context-line"><span class="context-label">컨텍스트</span><strong class="context-value"></strong><span class="context-percent"></span></span>
 <span class="context-track" aria-hidden="true"><span class="context-fill"></span></span>
</div>
```

- 글자 줄: 라벨(11, `--muted`)·값(11/500, `--text`, tabular-nums)·비율(11, `--text-sub`, tabular-nums)을 간격 4로 붙이고 줄바꿈하지 않는다. 비율이 비면 숨는다.
- 막대: 글자 줄 아래 간격 4, 높이 6, 모서리 `--r-sm`, 트랙 `--line`, 채움 `--accent`. `warning`이면 채움 `--warn`, `critical`이면 `--blocked`. 채움 폭은 노드 자신의 CSSOM `--used`(0–100)이며 HTML style 속성은 쓰지 않는다. 간격은 모두 UI 디자인 표준 §3.4의 4px 그리드 단계다.
- 배치: 설정 줄에서 프로젝트 버튼과 모델 도구 사이 가운데(`margin-inline:auto`), 폭은 글자 줄 내용만큼이되 최소 140·최대 240이고 막대는 그 폭 전체다. 800px 미만에서는 지금처럼 마지막 줄 전체 폭을 쓴다(`order:1`, 최대 폭 해제).
- 값 규칙(`paintContext`): 측정과 창이 있으면 값 `count(used) / count(window)`, 비율 `반올림%`(자르지 않음), 채움은 반올림을 0–100으로 자른 값, 색 상태는 `V.quotaTone`. 측정은 있고 창이 0이면 값 `116.6k / 창 크기 미확인`, 비율 없음. 측정이 없으면 방 모델 창 → 설정 모델 능력 창으로 `— / 1M`, 비율 없음. 둘 다 없으면 `측정값 없음`. 미측정·창 미확인은 채움 0·상태 없음.
- 접근성: `aria-label`은 `컨텍스트 <값>[ · <비율>] · <툴팁>`. 툴팁은 지금 규칙 그대로다. 같은 값·비율·채움·상태면 노드를 다시 쓰지 않아 포커스를 지킨다. 채움은 `node.style.setProperty('--used',fill)`로 노드 자신에 넣고 `data-used`에도 같은 값을 둔다. `quotaFill`은 부르지 않는다.
- 공용 `quota-bar` 규칙(§18.10, `04-sidebar.css`)은 사용현황 패널·계정 표에 그대로 남고 컨텍스트 표시는 그것을 쓰지 않는다.

## 4. 수 표기

`count(n)`: `n>=1000000`이면 `(n/1000000).toFixed(1)`에서 끝의 `.0`을 떼고 `M`을 붙인다(1,000,000 → `1M`, 1,200,000 → `1.2M`, 2,000,000 → `2M`). 그 밖은 지금 규칙(`116.6k`, `900.0k`, `999`) 그대로다. `count`를 쓰는 설계 대화 화면의 토큰 수(답 메타 줄·머리 누적 사용량·컨텍스트)에 같이 적용된다. `contextValue`는 비율을 빼고 값만 돌려준다.

## 5. 프로젝트·모델 버튼

- `#design-model`, `#design-project`: 테두리 0, 배경 `--bg-hover`, 모서리 `--r-md`, 좌우 여백 8, 높이 28, 글자 12. hover와 `aria-expanded="true"`(목록 열림)는 배경 `--bg-active`. id 선택자라 기본 `button:hover`(`02-base.css:11`)보다 우선한다. 전환은 UI 표준 hover 전환(120ms)을 쓴다.
- `paintProject`는 이름 `<span>`만 넣고 chevron을 넣지 않는다. 접근 이름·툴팁·`aria-haspopup`·`aria-expanded`·키보드 열기는 그대로다.
- 포커스 링(`.design-layout button:focus-visible`)과 터치 44×44 규칙(§3.7)은 그대로다. 터치에는 hover가 없으므로 기본 옅은 배경이 버튼임을 알린다.
- Fast 아이콘 토글, 전달 시점 버튼, 설정 화면의 모델 트리거는 바꾸지 않는다.

## 6. 문서 갱신

- DESIGN §20.9(`docs/core/design/20-design-chat.md`): 설정 줄 문단의 컨텍스트 위치 문장과 사용량 문단의 컨텍스트 표시 계약을 §3·§4 내용으로 바꿔 쓴다(DOM 구조, 한 줄 글자+6px 막대, 값·비율 분리, M 표기, 노드 자신의 CSSOM 채움, §18.10 공용 막대를 쓰지 않음). 답 메타 줄에 컨텍스트가 없다는 것과 프로젝트·모델 버튼 모양(테두리·chevron 없음, 기본 `--bg-hover`, hover·열림 `--bg-active`)을 적는다. 날짜·이전 모양은 쓰지 않는다.
- UI 디자인 표준 §5.7(`docs/core/ui-design-standard.md`): `새 대화 프로젝트 버튼` 항목을 위 버튼 모양으로 고치고(chevron·테두리 문구 삭제), 같은 절에 `설계 대화 컨텍스트 표시` 항목(글자 크기·색, 글자 사이·막대 위 간격 4, 막대 높이 6·`--r-sm`·트랙·채움·경고/위험색, 폭 140–240)을 더한다.

## 7. 검증(완료 조건 테스트)

완료 조건은 DOM 글자·속성·상태 클래스로 관찰되는 동작만 본다. CSS 선언·색·치수·버튼 모양은 DESIGN §3.3에 따라 테스트로 단언하지 않고 독립 리뷰의 diff 대조와 §0의 착륙 뒤 관찰로 확인한다.

- `TestConsoleScreen`/rowsBrowser — `console_rows_test.mjs`의 컨텍스트 블록을 새 값으로 바꾼다. `#design-context` 안의 `.context-label`·`.context-value`·`.context-percent` 글자를 읽는다. 116,600/1,000,000 → 라벨 `컨텍스트`, 값 `116.6k / 1M`, 비율 `12%`, `data-used`와 노드 자신의 `--used`가 `12`, 상태 클래스 없음. 900,000 → `900.0k / 1M`·`90%`·`critical`, 740,000 → `740.0k / 1M`·상태 없음, 750,000 → `warning`, 1,200,000 → `1.2M / 1M`·`120%`·채움 `100`·`critical`. 미측정 → `— / 1M`·비율 빈칸·채움 `0`, 방 창 0 → `— / 2M`, 둘 다 없음 → `측정값 없음`, 창 0 → `116.6k / 창 크기 미확인`·비율 빈칸, 새 대화 → `— / 1M`. `aria-label`이 `컨텍스트 116.6k / 1M · 12% · 마지막 완료 요청 · 턴 80 · codex/saved`이고 비율이 없으면 ` · 비율` 없이 이어진다. 포커스·값 노드 보존과 툴팁 단언은 유지한다. 옛 구현은 `1000.0k`·`(12%)`를 붙인 값과 `.context-percent` 부재로 실패한다.
- `TestConsoleChat`/ChatDOM — `console_chat_test.mjs`의 넓은 화면 답 메타 단언(`:244`)에서 턴에 `context_used:42800, context_window:1000000`을 주고, 메타 줄 전체 글자가 `^\d\d:\d\d · gpt-6\.1-sol · 소요 0분 10초 · 입력 0 \(캐시 0\) · 출력 0$`과 맞음을 단언한다. 대화에 `uncached:1200000`을 주어 머리 `.design-chat-stats` 글자가 `누적 사용량 · 입력 1.2M (캐시 0) · 출력 0`임을 단언한다. 옛 구현은 줄 끝의 `마지막 완료 요청 컨텍스트 42.8k / 1000.0k (4%)`와 `1200.0k`로 실패한다.
- 프로젝트·모델 버튼 모양(테두리·배경·hover·chevron 제거)은 DOM으로 관찰되는 동작 변화가 아니므로 완료 조건 테스트를 두지 않는다. 기존 접근 이름·`aria-expanded`·키보드 열기 단언(`console_route_design_source_test.mjs`, `console_chat_test.mjs`의 모델 목록 테스트)은 그대로 통과해야 한다.
- 전체 검사는 엔진 gate가 한다. 착륙 뒤 화면 확인은 §0대로 운영 세션과 사용자가 한다.

## 8. 하지 않는 것

1. 대화 머리의 `누적 사용량`은 그대로 둔다(사용자 결정).
2. 서버의 턴별 `context_used`·`context_window` 저장과 API 필드는 바꾸지 않는다. 컨텍스트 측정 규칙(최신 본 요청 하나)도 그대로다.
3. 사용현황 패널·계정 표의 `quota-bar` 모양과 §18.10은 바꾸지 않는다.
4. Fast 토글, `끝나면 보내기`·`지금 끼어들기`, 설정 화면 역할·모델 트리거, 결정 카드 버튼의 모양은 바꾸지 않는다.
5. 100만 미만 k 표기의 소수 자리(`900.0k`)는 바꾸지 않는다.
6. 원형 게이지·실시간 컨텍스트 추정은 하지 않는다.
7. `docs/core/TESTS.md`의 ConsoleScreen 문장은 여전히 사실이므로 고치지 않는다.
8. `console_account_quota_test.mjs` 등 기존 테스트의 CSS 글자 단언은 이 Goal에서 고치지 않는다.

## 9. Task

1. **`context-and-pickers` — 컨텍스트 막대와 선택 버튼을 바꾼다** (~120) — 읽을 절: 이 설계 §2–§7, DESIGN §3(`docs/core/design/03-budgets.md`, 특히 §3.3)·§18.10·§20.9, UI 디자인 표준 §3.1·§3.4·§3.5·§5.5·§5.7·§5.9·§8·§10, UI/UX 원칙. 부족한 것: 1-1, 1-2, 1-3, 1-4, 1-5, 1-6, 1-7. 완료 조건 테스트: `TestConsoleScreen`(rowsBrowser 컨텍스트 블록: `.context-label`·`.context-value`·`.context-percent` 글자 `컨텍스트`·`116.6k / 1M`·`12%`, `data-used`와 노드 자신의 `--used`, 74/75/90/120% 상태 클래스, `1.2M / 1M`·채움 `100`, 미측정·창 미확인·측정 없음·새 대화 값과 빈 비율, aria-label, 포커스·값 노드 보존), `TestConsoleChat`(ChatDOM: 넓은 화면 답 메타 줄 전체 글자가 `… · 입력 0 (캐시 0) · 출력 0`으로 끝남, 머리 `누적 사용량 · 입력 1.2M (캐시 0) · 출력 0`). 버튼 모양·막대 치수·색은 독립 리뷰의 diff 대조와 착륙 뒤 화면 검수로 본다. 변경 허용 경로: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/design.js.d/12-panels.js`, `cmd/theora/console/design.js.d/14-draw.js`, `cmd/theora/console/console.css.d/38-design.css`, `core/lang/en/chat.json`, `core/lang/ja/chat.json`, `core/lang/zh-Hans/chat.json`, `core/lang/zh-Hant/chat.json`, `cmd/theora/console_rows_test.mjs`, `cmd/theora/console_chat_test.mjs`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`. touches: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/design.js.d/12-panels.js`, `cmd/theora/console/design.js.d/14-draw.js`, `cmd/theora/console/console.css.d/38-design.css`, `core/lang/en/chat.json`, `core/lang/ja/chat.json`, `core/lang/zh-Hans/chat.json`, `core/lang/zh-Hant/chat.json`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`. deps: 없음.

   brief — 왜: 답마다 컨텍스트가 반복되고, 입력창 아래 컨텍스트는 라벨과 값이 멀리 떨어져 읽기 어려우며 `1000.0k`가 어색하고, 선택 버튼의 테두리·화살표가 무겁다. 무엇을: 답 메타 줄에서 컨텍스트를 빼고, 입력창 아래에 한 줄 글자와 6px 막대를 두며, 100만 이상을 M으로 쓰고, 프로젝트·모델 버튼을 테두리·chevron 없는 옅은 배경과 진한 hover로 바꾼다. 어떻게: 기존 `composer()` 템플릿·`paintContext`의 측정·툴팁·상태 판정·포커스 보존, `count` 하나, `paintProject`, 설계 화면 CSS를 고치고 DESIGN §20.9·UI 표준 §5.7을 같은 Task에서 다시 쓴다.
