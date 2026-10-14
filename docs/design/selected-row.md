# 선택한 Task를 실행 범위 띠와 다른 색과 테두리로 보인다 (selected-row)

콘솔에서 선택한 Task 행과 그래프 노드는 실행 범위(`여기까지`) 띠와 다른 배경색과 accent 테두리로 그려져서, 누가 봐도 무엇을 선택했는지 알 수 있다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**요청 (사용자, 2026-10-14, 운영 세션).** "'실행 대기중'인 태스크의 색깔과 '선택'된 태스크의 색이 똑같아. 이거 차이를 좀 둬야 해. 색만 바꾸면 좀 헷갈릴 수 있으니, 선택한 태스크는 색도 바꾸고 테두리도 쳐주자. 누가 봐도 선택중인걸 알기 쉽도록. 이건 별도 골로 놔도 좋을것 같아."

**관측 (2026-10-14, 운영 콘솔 Task 보드, control `until`).** 실행 범위 안의 모든 행이 `in-scope` 띠로 칠해진다. 이 띠와 선택한 행(T-387)의 배경이 같아서 선택한 행을 구별할 수 없다.

**관측할 결과.**
- 선택한 Task 행(Task 보드·Goal 보드)은 실행 범위 띠보다 진한 별도 배경색이고, 행 둘레에 2px accent 테두리가 있다. 범위 안이든 밖이든 같다.
- 그래프에서 선택한 노드도 같은 배경색과 2px accent 테두리(안쪽 그림자)다. 상태 색의 왼쪽 3px 선은 그대로 남는다.
- 실행 범위 띠(`in-scope`)와 hover 미리보기(`scope-preview`)는 지금 색 그대로다.
- light·dark 테마 모두 같다.

**확인 방법.**
1. 테스트: 3절의 완료 조건.
2. 착륙 뒤 운영 확인 (브라우저): control `until`에서 범위 안 행 하나를 선택해 테두리와 색 차이를 본다. 범위 밖 행과 그래프 노드도 선택해 본다. dark 테마에서도 본다.

## 1. 부족한 것

1-1. **선택 색과 실행 범위 색이 같은 토큰이다.** `cmd/theora/console/console.css`에서 `tr.in-scope`·`tr.scope-preview`(2행)와 `tr.selected,tr[data-task].selected`(5행), `.graph-node.selected`(27행)가 모두 `background:var(--select)`이다. `--select`는 light `#eeeefc`(1행), dark `rgba(124,124,240,.16)`(4행)이다. 선택한 행에는 테두리가 없다. 선택 표시는 `console.js:91`이 `tr[data-task]`와 `.graph-node[data-task]`에 `selected` class를 토글해서 한다.

## 2. 설계

- 새 색 토큰 `--selected`를 light `:root`(1행)와 `[data-theme=dark]`(4행)에 둔다.
  - light는 `#d9d9fb`, dark는 `rgba(124,124,240,.34)`이다.
  - 어느 테마에서든 `--select`보다 진해서 범위 띠 위에서도 구별된다.
  - 본문 글자색 대비(운영 세션 계산, WCAG): light `#1c1c1f` on `#d9d9fb` 12.4:1, dark `#ededef` on `#111113` 위 `rgba(124,124,240,.34)`(≈`#35355e`) 9.9:1이다. 색 차이만으로는 약하므로(light 두 배경 대비 1.2:1) 2px 테두리를 함께 둔다.
- `tr.selected,tr[data-task].selected`는 `background:var(--selected)`와 `outline:2px solid var(--accent);outline-offset:-2px`이다. 테두리는 outline이라서 행 높이와 표 배치가 바뀌지 않는다. 같은 행이 `in-scope`이기도 하면 선택 규칙이 이긴다. 선택 규칙을 `tr.in-scope`보다 뒤에 두거나 더 구체적인 selector로 한다.
- `.graph-node.selected`는 `background:var(--selected)`와 `box-shadow:inset 0 0 0 2px var(--accent)`이다. inset 그림자는 border 안쪽에 그려지므로 3px 상태 색 `border-left`(27행)를 덮지 않는다. outline은 쓰지 않는다. 노드가 `foreignObject`(180×52) 크기와 같아 바깥 outline은 잘리고, 안쪽 outline은 상태 선을 덮기 때문이다. 키보드 focus의 `:focus-visible` outline은 그대로 보인다.
- 바꾸지 않는 것: `--select` 값, `in-scope`·`scope-preview`·`until[aria-pressed]`·Goal 탭 체크리스트(`.goal-checklist li.selected`)·사용량 카드(`#quota-list .card.selected`)의 규칙, JS.

## 3. Task

1. **`selected-row` — 선택 표시를 범위 띠와 구별한다** — 2절. 완료 조건:
   - `TestConsoleSelectedDistinct` (`cmd/theora`, 제공된 `console.css` 텍스트 검사. 콘솔 테스트는 JS·CSS를 실행하지 않는다):
     - `--selected:`가 두 번(light `:root`, `[data-theme=dark]`) 있고, 그 값이 같은 블록의 `--select:` 값과 다르다.
     - `tr[data-task].selected` 규칙에 `var(--selected)`와 `outline:2px solid var(--accent)`가 있다.
     - `.graph-node.selected` 규칙에 `var(--selected)`와 `box-shadow:inset 0 0 0 2px var(--accent)`가 있고 `outline`은 없다. `.graph-node{…border-left:3px solid…}`는 그대로 있다.
     - `tr.in-scope{background:var(--select)}`는 그대로 있다.
     - 선택 행 규칙의 위치가 `tr.in-scope` 규칙보다 뒤이거나, selector가 `tr.in-scope`보다 구체적이다(테스트는 문자열 위치로 뒤인지를 본다).
   - 기존 단언 갱신: `console_board_views_test.go`의 `TestConsoleBoardGraph`(140행)가 `.graph-node.selected{background:var(--select)}`를 그대로 요구한다. 이 단언을 `.graph-node.selected` 규칙의 `var(--selected)`와 `box-shadow:inset 0 0 0 2px var(--accent)` 검사로 바꾼다. 옛 선택 규칙을 그대로 단언하는 기존 테스트는 이것 하나다(2026-10-14 `rg -F 'var(--select)' cmd/theora/*_test.go`).
   - 변경 허용 경로: `cmd/theora/console/console.css`, 새 `cmd/theora/console_selected_test.go`, `cmd/theora/console_board_views_test.go`. touches: `cmd/theora/console/console.css`, `cmd/theora/console_selected_test.go`, `cmd/theora/console_board_views_test.go`.

Task가 하나라 goal-review는 붙지 않는다. 열린 Goal G-148 goal-waits-view(그리고 등록 예정인 goal-order)가 `console.css`를 고친다. 기능 의존은 없고, 같은 파일은 touches 직렬화와 충돌 round가 처리한다.
