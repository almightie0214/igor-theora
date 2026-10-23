# 컨텍스트를 입력창 아래 막대로 한다 (context-bar)

대화 화면 입력창 아래 설정 줄 가운데에 컨텍스트 막대가 생기고, 마지막으로 끝난 요청의 사용량/창 비율만큼 채워지며 그 안에 `116.6k / 1000.0k (12%)` 같은 값이 보인다.

## 0. 결과

사용자 요청(2026-10-23, 대화 화면 캡처 첨부): "컨텍스트가 얼마나 찼는지 보여주는 bar그래프를 채팅 입력창 하단 가운데쪽에 놓자."

사람이 정한 것(결정 카드):

- 막대 옆 표시: `116.6k / 1000.0k (12%)` 전체를 보인다. "프로바이더 사용량과 마찬가지로 막대는 채우고 그 위치에 라벨 넣어주면" — 사용현황 막대처럼 글자를 막대 안에 두고 그 위로 채움이 차오른다.
- 색: "프로바이더 사용량과 같은 기준" — 반올림 비율 75% 이상 경고색, 90% 이상 위험색(`cmd/theora/console/views.js.d/22-quota.js:39-42`).
- 위쪽 사용량 줄의 컨텍스트 글자는 막대로 옮기고 위쪽에서는 뺀다. 누적 사용량은 위쪽에 남는다.
- 측정값이 없을 때(새 대화, 첫 답 전): 빈 막대 + `— / 1000.0k`. 0으로 보이지 않는다.

결과(관찰 가능한 상태):

- 대화 화면(새 대화 포함)의 설정 줄 `#design-tools`에서 왼쪽 묶음(프로젝트 버튼·`끝나면 보내기`·`지금 끼어들기`)과 오른쪽 모델·추론 묶음 사이 빈 자리의 가운데에 컨텍스트 막대 하나가 있다.
- 막대는 G-359(quota-one-bar)가 만드는 사용현황 막대와 같은 모양이다. 왼쪽에 `컨텍스트` 라벨이 있고, 오른쪽 정렬로 값이 있다. 막대 왼쪽 끝부터 비율만큼 채움 색이 차오른다.
- 값과 채움은 대화 상세의 마지막 완료 요청 측정(`context_used`·`context_window`·`context_model`)에서 온다. 답이 끝나 대화가 다시 그려지면 새 값으로 바뀐다.
  - 측정 있음·창 앎: `116.6k / 1000.0k (12%)`, 채움 12%, 색은 75%/90% 기준.
  - 측정 없음: 고른 모델의 창을 알면 `— / 1000.0k`, 모르면 `측정값 없음`. 채움 0, 기본색.
  - 측정 있음·창 모름: `116.6k / 창 크기 미확인`. 채움 0, 기본색.
- 막대는 키보드 포커스를 받고 툴팁으로 `마지막 완료 요청 · 턴 N · <모델>`을 보인다. 고른 모델이 측정한 모델과 다르면 툴팁 앞에 `선택 모델 컨텍스트: 다음 요청에서 확인`이 붙는다.
- 대화 머리의 사용량 줄에는 `누적 사용량 · 입력 … · 출력 …`만 남는다.

확인:

1. 리뷰 전 필수(구현자, attempt worktree, 엔진 후보 gate에 포함): `go test ./cmd/theora -run '^(TestConsoleScreen|TestConsoleQuota)$' -count=1` exit 0. 설계자가 현재 main `e85aa979`에서 이 명령을 돌려 exit 0을 봤다. `TestConsoleScreen/rowsBrowser`가 `console_rows_test.mjs`를 돌리며, 이 파일에 Task의 동작 단언을 더한다.
2. 코드 리뷰(독립 리뷰): 막대 위치·폭·글자 굵기는 CSS 글자 단언으로 고정하지 않는다(DESIGN §3.3). 리뷰어가 §2.3과 [UI 디자인 표준](../core/ui-design-standard.md)에 맞춰 diff로 확인한다.
3. 착륙 뒤 운영 관찰(운영자, UI 재시작 뒤 실제 브라우저, [REVIEW-PROTOCOL §8](../core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)): 대화 화면과 새 대화를 열고 다음을 확인한다. 화면 캡처를 `.theora/evidence/context-bar/`에 남긴다.
   - 넓은 화면에서 막대가 왼쪽 버튼·오른쪽 모델 선택과 겹치지 않고 그 사이 가운데에 있는가. 응답 중(`끝나면 보내기`가 보일 때)과 아닐 때 모두 본다.
   - 좁은 화면(800px 미만)에서 막대가 잘리거나 다른 컨트롤과 겹치지 않는가.
   - 채움이 라벨 칸을 지나 차오르고, 75%·90%를 넘는 대화에서 색이 바뀌는가.
   - 밝은 테마와 어두운 테마에서 라벨·값 글자가 읽히는가.

## 1. 부족한 것

관측(main `e85aa979`):

- 1-1. **컨텍스트는 대화 머리의 글자로만 나온다.** 머리 사용량 줄 `design-chat-stats` 안에 `<span id="design-context">`가 있다(`cmd/theora/console/design.js.d/00-templates.js:119`). `paintContext`가 여기에 ` · 마지막 완료 요청 · 턴 N · <모델> 컨텍스트 <값>` 글자를 넣는다(`design.js.d/12-panels.js:74-83`). 그래서 막대도 없고, 머리 줄이 길어진다(첨부 캡처).
- 1-2. **설정 줄 가운데에 자리가 없다.** 설정 줄 `#design-tools`의 자식은 파일 입력, `design-timing`, 모델 도구, 모델 메뉴다(`00-templates.js:37-40`). 모델 도구는 `margin-left:auto`로 오른쪽에 붙는다(`console.css.d/38-design.css:143`). 줄은 `flex-wrap`이다(`38-design.css:133`).
- 1-3. **값은 글자 하나로만 만들어진다.** `contextValue`는 `측정값 없음`·`창 크기 미확인`·`<used> / <window> (<n>%)` 글자 하나를 돌려준다(`00-templates.js:7-11`). 채움 비율·색은 없다. 색 판정 `quotaTone`은 모듈 안 상수라 대화 화면이 쓸 수 없다(`views.js.d/22-quota.js:39-42`). 채움 값을 CSSOM으로 넣는 `quotaFill(root)`은 이미 export되어 있으나, `root.querySelectorAll('[data-used]')`로 **root의 자손만** 처리하고 root 자신은 처리하지 않는다(`22-quota.js:6-8`). 지금 `design.js.d` 안에는 `data-used`·`quotaFill` 사용이 없다(검색 결과 없음).
- 1-4. **측정이 없으면 창 크기를 보이지 않는다.** 측정 모델이 없으면 `측정값 없음`만 보인다(`12-panels.js:80`). 고른 모델의 창은 이미 화면에 있다. 방 모델의 `context_tokens`는 `setRoomModel`이 보관하고(`design.js.d/24-models.js:21`), `/api/settings`의 모델 항목 `context_tokens`는 서버가 설정→카탈로그→표 순서로 푼 창이다(`cmd/theora/console_settings.go:307-308`). `modelCapability`가 그 항목을 돌려준다(`24-models.js:11-16`). 모델을 바꾸면 방 창은 0이 된다(`24-models.js:41-42`).
- 1-5. **막대 모양은 아직 main에 없다.** 사용현황은 지금 `quota-window` 틀이다(`22-quota.js:4`). 바탕 없는 `.quota-bar`와 라벨 배경·채움 규칙은 G-359 `quota-one-bar/one-bar`가 만든다(`docs/design/quota-one-bar.md:62-66`, `:79-83`). 이 규칙은 `#quota-list` 범위 없이 두 화면이 같이 쓰도록 설계됐다(`quota-one-bar.md:77`).
- 1-6. **테스트가 컨텍스트 표시를 보지 않는다.** 설정 줄 자식 순서 단언(`cmd/theora/console_rows_test.mjs:626`)만 있고 컨텍스트 값·채움·색 단언은 없다. `cmd/theora`의 `.mjs`에서 `design-context`를 찾는 단언이 없다(검색 결과 없음).
- 1-7. **DESIGN이 지금 배치를 적는다.** §20.9는 설정 줄을 "맨 왼쪽 프로젝트 버튼, 응답 중 `끝나면 보내기`·`지금 끼어들기`, 오른쪽 Fast·모델·추론"으로 적는다(`docs/core/design/20-design-chat.md:182`). 대화 머리에 "누적 사용량·최신 컨텍스트"가 있다고 적는다(`20-design-chat.md:203`). 컨텍스트 표시 문구 규칙은 `20-design-chat.md:211`에 있다. TESTS.md ConsoleScreen 계약은 이 표시를 말하지 않는다(`docs/core/TESTS.md:272`).

재사용할 것(관측):

- 측정 선택 규칙은 서버가 이미 정한다. 상세의 `chat.context_used`·`context_window`·`context_model`·`context_turn`은 실제 run 순서로 고른 마지막 완료 요청 하나다(`cmd/theora/console_design.go:261-277`). 이 Goal은 서버를 바꾸지 않는다.
- `paintContext`는 대화 그리기(`design.js.d/16-contents.js:22`)와 모델 표시(`24-models.js:136`)마다 불린다. 그래서 답이 끝난 뒤 다시 그릴 때와 모델을 바꿀 때 막대가 갱신된다.
- 값의 수 표기는 `count`(`00-templates.js:4`)를 쓴다.
- 원칙: 0과 모름을 섞지 않고 값이 없으면 `—`, 알 수 없으면 `미확인`이다([UI/UX 원칙](../core/uiux-principles.md) `uiux-principles.md:58-60`, `:72`).

## 2. 입력창 아래 컨텍스트 막대

### 2.1 표시 구조

`composer()`의 `#design-tools` 안에서 `design-timing` 바로 뒤, 모델 도구 앞에 막대 하나를 둔다. 새 대화에도 같은 자리에 있다.

```
<div id="design-context" class="quota-bar context-bar <tone>" data-used="<0–100>" tabindex="0" data-tip="<툴팁>" aria-label="컨텍스트 <값> · <툴팁>">
  <span class="quota-label">컨텍스트</span>
  <strong class="context-value"><값></strong>
</div>
```

- 대화 머리 `design-chat-stats`의 `<span id="design-context">`는 지운다. 머리에는 `누적 사용량 · …`만 남는다. 좁은 화면의 머리 펼침 라벨(`사용량 · …`)은 바꾸지 않는다.
- 막대는 모델·추론 펼침(`data-fold`) 밖에 있어 좁은 화면에서도 접히지 않는다.
- `#design-tools`의 자식 중 `data-used`를 가진 것은 이 막대 하나다(지금 `design.js.d`에 `data-used`가 없다, 1-3).

### 2.2 값·채움·색

`paintContext`가 아래 표로 `<값>`, `data-used`, `<tone>`, 툴팁을 정하고 노드를 고친다. 채움 값 `--used`는 기존 `V.quotaFill(root)`의 입력 계약(root의 **자손** `[data-used]`만 처리, `22-quota.js:6-8`)대로 막대를 담은 설정 줄 `node.parentElement`(`#design-tools`)를 넘겨 넣는다. 막대 노드 자신을 넘기지 않는다. `quotaFill`의 계약은 바꾸지 않는다. HTML style 속성은 쓰지 않는다(CSP).

| 상태 | `<값>` | `data-used` | `<tone>` |
| --- | --- | --- | --- |
| `context_model` 있음, `context_window>0` | `contextValue` 그대로 (`116.6k / 1000.0k (12%)`) | `round(used/window*100)`를 0–100으로 자름 | `V.quotaTone({used_percent:used/window*100})` |
| `context_model` 있음, 창 0 | `<count(used)> / 창 크기 미확인` | 0 | 없음 |
| `context_model` 없음, 고른 모델 창 앎 | `— / <count(창)>` | 0 | 없음 |
| `context_model` 없음, 고른 모델 창 모름 | `측정값 없음` | 0 | 없음 |

- 고른 모델의 창은 `currentModel().context_tokens`가 양수면 그것, 아니면 `modelCapability().context_tokens`가 양수면 그것이다. 둘 다 아니면 모름이다. 새 조회는 하지 않는다.
- `views.js.d/22-quota.js`의 `quotaTone`을 export한다. 판정 경계(75%·90%·`severity`)는 바꾸지 않는다. 퍼센트 글자는 자르지 않은 반올림이다(120%면 `(120%)`, 채움은 100).
- 툴팁은 측정이 있으면 `마지막 완료 요청 · 턴 <context_turn> · <context_model>`, 없으면 `측정값 없음`이다. 측정 모델이 있고 고른 모델(`provider/model`)과 다르면 앞에 `선택 모델 컨텍스트: 다음 요청에서 확인 · `을 붙인다. 이 판정은 지금 `12-panels.js:76-81`의 것을 그대로 쓴다.
- 같은 값이면 노드를 다시 쓰지 않는다(지금 `12-panels.js:82`처럼). 재그리기마다 포커스·툴팁이 흔들리지 않게 한다. 값·`data-used`·색 중 하나라도 바꿨으면 같은 호출 안에서 `V.quotaFill(node.parentElement)`를 부른다. composer가 새로 그려져 노드가 새로 생긴 경우도 노드의 현재 글자·속성이 비어 있어 바뀐 것으로 판정되므로 채움이 다시 들어간다.

### 2.3 모양(CSS)

막대 바탕·채움·라벨 배경은 G-359의 `.quota-bar`·`.quota-bar::before`·`.quota-bar .quota-label` 규칙을 그대로 쓴다(`docs/design/quota-one-bar.md:79-81`). 이 Goal은 `38-design.css`에 대화 화면 전용 규칙만 더한다. 이 절은 구현과 코드 리뷰의 기준이며 테스트가 CSS 선언 글자를 고정하지 않는다(DESIGN §3.3).

- `.context-bar`: `flex:0 1 240px`, `min-width:140px`, `margin-inline:auto`, 높이는 설정 줄의 작은 라벨 버튼과 맞춘다. 글자 크기는 `11px`(머리 사용량 줄과 같은 크기, `38-design.css:70`).
- `.context-bar .context-value`: `margin-left:auto`, 좌우 안쪽 여백, `text-align:right`, `font-variant-numeric:tabular-nums`, `font-weight:500`, `color:var(--text)`, `min-width:0`과 말줄임, `position:relative`(채움 위에 그림).
- 막대가 있는 설정 줄에서 `.design-model-tools`의 `margin-left:auto`는 0으로 둔다. 막대의 양쪽 auto 여백이 남은 공간을 둘로 나눠 막대가 두 묶음 사이 가운데에 오고, 모델 도구는 오른쪽 끝에 붙는다.
- 좁은 화면(`width < 800px`): 막대는 `flex-basis:100%`로 설정 줄의 마지막 줄 전체 폭을 쓰고, 모델 도구는 다시 `margin-left:auto`로 오른쪽에 붙는다.
- 포커스 링은 기존 `.design-layout button:focus-visible`과 같은 `outline:2px solid var(--accent-ring)`이다.

### 2.4 DESIGN 고칠 곳

- §20.9 설정 줄 문장(`20-design-chat.md:182`): 왼쪽 묶음과 오른쪽 Fast·모델·추론 사이 가운데에 컨텍스트 막대가 있고, 좁은 화면에서는 마지막 줄 전체 폭을 쓴다는 문장을 더한다.
- §20.9 머리 문장(`20-design-chat.md:203`): "누적 사용량·최신 컨텍스트"를 "누적 사용량"으로 고친다.
- §20.9 사용량 문단(`20-design-chat.md:211`): 최신 컨텍스트는 설정 줄 막대에 보이며, §2.2 표의 네 상태 문구·채움·색(§18.10 사용현황과 같은 75%·90% 판정)과 툴팁의 `다음 요청에서 확인`을 적는다. 측정이 없으면 0이 아니라 `—`로 보이는 이유(첫 요청에도 지시문·도구 설명이 들어가 실제 사용량이 0이 아님)를 한 문장으로 적는다.
- TESTS.md ConsoleScreen(`TESTS.md:272`): 대화 설정 줄의 컨텍스트 막대가 마지막 완료 요청 측정의 값·채움·색과 측정 없음·창 모름 상태를 구분해 보인다는 문장을 더하고 DESIGN 참조에 §20.9를 더한다.

## 3. 하지 않는 것

1. 서버의 측정 선택 규칙·상세 필드(`console_design.go`)와 창 해석 규칙은 바꾸지 않는다.
2. 턴별 상세 줄의 `마지막 완료 요청 컨텍스트 …` 글자(`00-templates.js:128`)는 그 턴의 기록이므로 그대로 둔다.
3. 색 판정 경계·색 토큰 값·`.quota-bar` 공용 규칙·`quotaFill`의 입력 계약은 바꾸지 않는다(G-359 소유).
4. 응답 중 실시간 사용량(스트림 중간 값)으로 막대를 움직이지 않는다. 완료된 요청의 측정만 쓴다.
5. 컨텍스트가 찼을 때 압축을 권하거나 자동으로 하는 동작은 더하지 않는다.
6. 막대 위치·폭·색(CSS 선언 글자)이나 지워진 머리 글자의 부재를 고정하는 테스트를 더하지 않는다(DESIGN §3.3). 모양은 코드 리뷰와 착륙 뒤 관찰로 본다.

## 4. Task

1. **`composer-context-bar` — 입력창 아래 줄에 컨텍스트 막대를 둔다** (약 80~120줄) — §2.1~§2.4. 읽을 절: DESIGN §3, §18.10, §20.9, `docs/design/quota-one-bar.md` §2.1·§2.2, [UI 디자인 표준](../core/ui-design-standard.md), [UI/UX 원칙](../core/uiux-principles.md). 부족한 것: 1-1, 1-2, 1-3, 1-4, 1-5, 1-6, 1-7. 완료 조건 테스트:
   - `TestConsoleScreen/rowsBrowser`(`console_rows_test.mjs`). 아래 단언은 모두 실제 대화 그리기 경로(`paintContext`가 불리는 대화 상세 그리기·모델 표시)로 만든 DOM에서 본다. `quotaFill`이나 `style`을 테스트가 직접 부르거나 넣지 않는다.
     - `#design-tools` 자식 순서가 `design-file-input`, `design-timing`, `design-context`, `design-model-tools`, `design-model-menu`이다(`:626` 단언을 이 순서로 바꾼다). 문서 안 `#design-context`는 하나다.
     - `context_model`이 고른 모델과 같고 `context_used=116600`, `context_window=1000000`인 대화: `#design-context`에 `quota-bar`·`context-bar` 클래스가 있고 `warning`·`critical`이 없다. `data-used`가 `12`이고, 막대 노드 자신의 `style.getPropertyValue('--used')`가 `12`다(막대 자신에 채움 값이 들어가야 하며, 막대 노드를 `quotaFill`에 넘기는 구현은 이 단언에서 빈 값으로 실패한다). 자식은 정확히 `quota-label`(`컨텍스트`)·`context-value`(`116.6k / 1000.0k (12%)`) 순서다. `tabindex="0"`이고 `data-tip`에 `마지막 완료 요청 · 턴 <id>`가 있으며 `다음 요청에서 확인`은 없다.
     - 사용량 740000/750000/900000/1200000(창 1000000)에서 색 클래스가 없음/`warning`/`critical`/`critical`이고, 1200000은 `data-used`와 `--used`가 `100`, 값 `1.2k`가 아닌 `1200.0k / 1000.0k (120%)`다.
     - 측정이 12%인 대화를 다시 그려 900000 측정으로 바뀌면 `--used`가 `90`으로 바뀐다(같은 노드든 새 노드든 채움이 새 값을 따른다).
     - 다른 모델을 고르면 값은 그대로이고 `data-tip`이 `선택 모델 컨텍스트: 다음 요청에서 확인`으로 시작한다.
     - `context_model`이 없고 방 모델 `context_tokens`가 양수인 대화: 값 `— / <count(창)>`, `data-used`·`--used` `0`, 색 클래스 없음. 방 창과 설정 모델 창이 모두 0이면 `측정값 없음`.
     - 측정은 있고 `context_window=0`: 값 `116.6k / 창 크기 미확인`, `data-used`·`--used` `0`.
   - 모양(가운데 배치, 폭, 좁은 화면 줄바꿈, 굵기)은 CSS 글자 단언으로 고정하지 않는다. 독립 리뷰가 §2.3과 diff를 대조하고 착륙 뒤 운영 관찰이 화면을 본다.
   - 리뷰 전 필수: `go test ./cmd/theora -run '^(TestConsoleScreen|TestConsoleQuota)$' -count=1` exit 0.
   - 변경 허용 경로: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/design.js.d/12-panels.js`, `cmd/theora/console/views.js.d/22-quota.js`, `cmd/theora/console/console.css.d/38-design.css`, `cmd/theora/console_rows_test.mjs`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`.
   - touches: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/design.js.d/12-panels.js`, `cmd/theora/console/views.js.d/22-quota.js`, `cmd/theora/console/console.css.d/38-design.css`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`.
   - deps: `quota-one-bar/one-bar`.

   brief — 왜: 컨텍스트 사용량이 대화 머리의 긴 글자로만 있어 얼마나 찼는지 한눈에 보이지 않고, 첫 답 전에는 창 크기도 보이지 않는다. 무엇을: 설정 줄 가운데에 사용현황과 같은 모양의 막대를 두고, 마지막 완료 요청의 사용량/창 비율만큼 채우며 75%·90%에서 색을 바꾸고, 측정이 없으면 `— / 창`을 보인다. 머리에서는 컨텍스트 글자를 뺀다. 어떻게: `composer()`에 `#design-context` 막대를 두고 `paintContext`가 기존 `contextValue`·측정 필드·`currentModel`/`modelCapability` 창으로 값을 정한다. 채움과 색은 G-359의 `.quota-bar` 규칙, export한 `quotaTone`, 기존 `quotaFill`에 막대를 담은 `#design-tools`(`node.parentElement`)를 넘겨 쓴다.
