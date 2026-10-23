# 완료 카드에 DONE 도장을 찍는다 (done-stamp)

보드 그래프의 완료 Task 카드 가운데에 연한 초록 **DONE** 도장이 대각선으로 찍혀, 끝난 카드를 한눈에 가려낼 수 있다.

## 0. 결과

사용자 요청(2026-10-23, G-347 그래프 화면 캡처 첨부): "완료에는 DONE 이라고 도장찍어놓자. 투명하게, 대각선으로."

사용자 결정(결정 카드):

- 자리: 그래프 카드에만 찍는다. 상태별·Goal별 표의 행에는 찍지 않는다.
- 색: 완료 초록 `var(--done)`.
- 진하기: 연하게, 불투명도 약 20%.

결과(관찰 가능한 상태):

- 보드 그래프에서 화면 상태가 `done`인 카드(같은 Goal의 카드와 외부 Goal 선행 카드 모두)에는 가운데에 `DONE` 도장이 하나 있다. 도장은 왼쪽 아래에서 오른쪽 위로 기울어져 있고, `--done` 색 글자와 테두리를 불투명도 0.2로 그린다.
- 카드의 상태 점·`완료` 라벨·번호·제목은 그대로이며 도장 아래에서도 읽힌다.
- 도장은 클릭·hover·포커스를 막지 않는다. 카드를 누르면 지금처럼 상세가 열린다.
- 도장은 보조기기에 읽히지 않는다(`aria-hidden="true"`). 카드의 상태는 지금처럼 `완료` 라벨로 읽힌다.
- 대기·실행 중·일시정지·막힘 카드와 상태별·Goal별 표의 행에는 도장이 없다. 상태가 바뀌어 다시 그리면 도장도 따라 생기거나 사라진다.
- 도장의 글자 크기와 굵기는 UI 표준의 글자 규칙(크기표 안, 굵기 600 이하) 안에 있다.

확인:

1. **리뷰 전 필수** — 구현자, Task worktree. 새 시나리오 `cmd/theora/console_route_done_stamp_test.mjs`를 포함한 `go test ./cmd/theora -run '^TestConsoleNavigation$' -count=1`이 exit 0이다. 근거는 엔진이 기록하는 후보 gate 결과다. (설계자가 2026-10-23 현재 main에서 같은 명령을 실행해 `ok ... 42.373s`, exit 0을 확인했다.)
2. **착륙 뒤 운영 관찰** — 운영자, 실제 콘솔 보드 그래프, REVIEW-PROTOCOL §8. 라이트·다크 테마에서 완료 카드의 도장 기울기·투명도와 제목이 읽히는지, hover·선택 카드에서도 도장이 카드 안에 머무는지, 그래프를 가로로 스크롤해도 도장이 카드와 함께 움직이는지 본다. UI 표준 §9 점검표의 금지 목록(§10) 위반이 없는지도 본다. 결과는 화면 캡처로 남긴다.

## 1. 부족한 것

- 1-1. 그래프 카드 HTML에는 상태 점·라벨·번호·제목만 있고 도장 요소가 없다. 카드는 `data-status`에 화면 상태를 갖는다(`cmd/theora/console/views.js.d/18-graph.js:41`, `:46`). 이 `status` 값(`taskStatus`)을 그대로 재사용한다.
- 1-2. 카드 스타일에 완료 전용 규칙이 없다. 상태별 규칙은 점 색(`cmd/theora/console/console.css.d/36-graph.css:22-25`)과 실행 중 배경(`:20`)뿐이다. 카드는 `overflow:hidden`이지만 `position`이 없어 안쪽 요소를 카드 기준으로 겹칠 수 없다(`:19`).
- 1-3. 문서에 도장 규칙이 없다. DESIGN §18.5는 완료 Task의 배경을 바꾸지 않는다고만 적고(`docs/core/design/18-console.md:120`), 그래프 노드 표현은 같은 절 `#### 그래프` 단락에 있다(`:122-124`). UI 표준 §5.16은 노드 면·상태 점·선택만 정한다(`docs/core/ui-design-standard.md:348-352`). TESTS.md의 ConsoleNavigation 계약은 그래프 카드의 `data-status`만 말한다(`docs/core/TESTS.md:275`).
- 1-4. 검사 경계(재사용): `TestConsoleNavigation`(`cmd/theora/contracts_test.go:410-411`)이 준비 디렉터리의 `console_route_*_test.mjs`를 이름순으로 모두 돌린다(`cmd/theora/browser_contract_test.go:16-43`). 그래서 새 시나리오 파일만 더하면 Go 목록을 고치지 않는다. 그래프 카드 상태 검사의 본보기는 `cmd/theora/console_route_running_test.mjs:4-27`이다.
- 1-5. 도장 글자가 지켜야 할 기존 규칙(관찰): UI 표준 §3.3 크기표의 가장 큰 크기는 `--fs-num` 20/28/600이고 "큰 수치. 화면당 한 곳"이다(`docs/core/ui-design-standard.md:118`). 굵기는 400·500·600만 쓴다(`:120`). §10 금지 목록은 700 이상의 굵기와 4px 그리드 밖 간격을 금지한다(`:465`). 도장은 이 안에서 정하고, `--fs-num`의 "화면당 한 곳"과 겹치지 않음을 §5.16에 명시한다.

## 2. 도장 표시

### 2.1 마크업

- `graphGoal`이 카드를 그릴 때(`18-graph.js:46`) `status==='done'`이면 카드 `div` 안 마지막 자식으로 `<span class="graph-stamp" aria-hidden="true">DONE</span>`를 더한다. 다른 상태에는 아무것도 더하지 않는다.
- 판정은 이미 계산한 `status`(`taskStatus(t)`)만 쓴다. 원래 lifecycle status나 새 필드를 보지 않는다.
- 외부 Goal 선행 카드(`p.outside`)도 같은 규칙을 따른다.
- 카드 `title`·`role`·`aria-pressed`·`data-status`는 바꾸지 않는다. 그래프는 직전 생성 HTML과 비교해 다시 그리므로(DESIGN §18.5, `18-console.md:116`) 상태가 바뀌면 도장도 함께 바뀌고, 배치 캐시는 topology 키라 다시 계산하지 않는다.

### 2.2 모양

`36-graph.css`에 둔다.

- `.graph-node`에 `position:relative`를 더한다. 기존 `overflow:hidden`이 도장을 카드 안으로 자른다.
- `.graph-stamp`:
  - 자리: 카드 가운데(`position:absolute; left:50%; top:50%; transform:translate(-50%,-50%) rotate(-18deg)`).
  - 색: 글자와 테두리 모두 `var(--done)`, 배경 없음.
  - 글자: `font-size:20px; line-height:28px; font-weight:600`, `letter-spacing:4px`, 줄바꿈 없음. 크기·굵기는 §3.3 크기표의 가장 큰 단계(20/28/600) 안이고, 700 이상 굵기(§10)를 쓰지 않는다.
  - 테두리·여백: 2px 실선, 둥근 모서리 4px, 좌우 안쪽 여백 8px(4px 그리드).
  - `opacity:.2`, `pointer-events:none`, `user-select:none`.
- 색은 테마 토큰 `--done`을 그대로 써서 라이트·다크와 테마 편집을 따른다. 새 토큰을 만들지 않는다.
- hover·선택·검색 일치 배경은 지금처럼 카드 면에 칠해지고, 도장은 그 위에 그대로 남는다.

### 2.3 문서

- DESIGN §18.5 `#### 그래프` 단락(`18-console.md:124` 부근)에 현재 동작으로 적는다: 화면 상태가 done인 그래프 카드에는 장식용 `DONE` 도장(`aria-hidden`, 클릭 통과)을 겹치고, 상태는 점과 라벨이 계속 나타낸다. 표 행에는 도장이 없다.
- UI 표준 §5.16에 한 항목을 더한다: 화면 상태가 done인 노드에만 가운데에 `DONE` 도장을 둔다. `--done` 글자와 2px 테두리, 둥근 모서리 4, 좌우 여백 8, 글자 20/28/600·글자 간격 4, 불투명도 0.2, -18° 기울기, 노드 밖으로 넘치지 않음, 클릭 통과·보조기기 숨김. 도장은 수치가 아닌 장식 표시이므로 `--fs-num`의 '화면당 한 곳'에 세지 않는다. §3.3·§10 문장 자체는 바꾸지 않는다.
- TESTS.md ConsoleNavigation 계약에 §3의 검사 문장을 더한다.

## 3. 검사

새 시나리오 `cmd/theora/console_route_done_stamp_test.mjs`(fixture `console_dom_fixture.mjs`의 `boot`·`flush`·`push`·`rows` 사용, `console_route_running_test.mjs`와 같은 방식):

- 그래프 보기(`/tasks?view=graph`)에서 열린 Goal 안에 done 카드와 done이 아닌 카드(대기·막힘 등)가 함께 보이게 rows를 준비한다.
- done 카드에는 `.graph-stamp`가 정확히 하나 있고, 글자는 `DONE`, `aria-hidden`은 `"true"`다. 같은 카드의 `.graph-node-status` 라벨은 `완료`다.
- done이 아닌 카드에는 `.graph-stamp`가 없다.
- 같은 Task를 실행 중(`execution.active=true`)으로 바꿔 `push()`하면 도장이 사라지고, 다시 done으로 바꿔 `push()`하면 하나만 다시 생긴다.
- 상태별(`view=status`)·Goal별(`view=goals`) 보기에는 done 행이 있어도 `.graph-stamp`가 없다.
- 끝에 `PASS` 줄을 하나 찍는다.

투명도·기울기·글자 굵기·클릭 통과는 fake DOM이 계산하지 않으므로 §0 확인 2의 착륙 뒤 화면 검수로 본다. CSS 문자열을 고정하는 테스트는 두지 않는다(`docs/core/TESTS.md:363`).

## 4. 하지 않는 것

1. 상태별·Goal별 표 행, Task 상세, 작업 이력에는 도장을 찍지 않는다(사용자 결정).
2. 완료 카드의 배경·테두리·선 색과 다른 상태의 카드 표현은 바꾸지 않는다.
3. 도장 색·진하기를 설정으로 고르게 하지 않고, 새 테마 토큰을 만들지 않는다.
4. 닫힌(closed) Task나 끝난 Goal 전체에 별도 표시를 더하지 않는다.
5. UI 표준 §3.3 크기표·굵기 규칙과 §10 금지 목록은 바꾸지 않는다. 도장은 그 안에서 그린다.

## 5. Task

1. **`done-stamp` — 완료 그래프 카드에 DONE 도장을 찍는다** (약 40줄) — §2, §3. 부족한 것: 1-1, 1-2, 1-3, 1-4, 1-5. 완료 조건 테스트: `TestConsoleNavigation`이 돌리는 새 시나리오 `cmd/theora/console_route_done_stamp_test.mjs` — 그래프의 done 카드에만 `aria-hidden="true"`인 `DONE` 도장이 정확히 하나 있고 `완료` 라벨이 남으며, done이 아닌 카드와 상태별·Goal별 표에는 없고, 실행 중으로 바꿔 `push()`하면 사라졌다가 done으로 돌아오면 하나만 다시 생긴다. 변경 허용 경로: `cmd/theora/console/views.js.d/18-graph.js`, `cmd/theora/console/console.css.d/36-graph.css`, `cmd/theora/console_route_done_stamp_test.mjs`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console/views.js.d/18-graph.js`, `cmd/theora/console/console.css.d/36-graph.css`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`. deps: 없음.

   brief — 왜: 그래프에서 완료 카드는 점 색 하나로만 구분되어 끝난 카드를 한눈에 가려내기 어렵다. 무엇을: 화면 상태가 done인 그래프 카드 가운데에 연한 초록 `DONE` 도장을 대각선으로 겹치고, 클릭과 보조기기 읽기는 그대로 둔다. 어떻게: `graphGoal`이 이미 계산한 `taskStatus`로 장식 span을 더하고, 카드를 `position:relative`로 두어 `36-graph.css`에서 `--done`·글자 20/28/600·2px 테두리·불투명도 0.2·-18° 회전·`pointer-events:none`으로 그린다. 검사는 `console_route_` 이름 규칙으로 자동 실행되는 시나리오 파일 하나로 한다.
