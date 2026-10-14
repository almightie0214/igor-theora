# 토글 버튼은 눌러도 제자리에 있어 같은 자리에서 다시 누른다 (toggle-in-place)

콘솔에서 누르면 상태가 바뀌는 버튼(한도 요약, 보드 보기, 사이드바 접기, 엔진 종료·전체 시작)은 누른 뒤에도 화면에서 같은 자리에 있다. 마우스를 움직이지 않고 한 번 더 누르면 원래 상태로 돌아간다. 그래프 보기에서도 검색란이 그대로 있고, 검색하면 일치하는 Task가 있는 Goal만 그래프에 남는다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**요청 (사용자, 2026-10-14, 운영 세션).**
- "무언가 버튼을 눌렀을 때 토글이 된다면, 해당 버튼을 다시 누를때 마우스를 움직일 필요가 없었으면 해."
- "내가 지금 기억나는것 중 하나는 좌측 패널의 사용량이고, 또 하나는 그래프 보기때에는 검색란이 없어서 위치가 크게 바뀐다는 거야."
- (초안을 본 뒤) "그래프에서도 검색 할 수 있게 하면 안되나? 일치하는 태스크가 있는 goal을 보여주면 되잖아."

**관측할 결과.** 운영 세션이 1400×900 창에서 잰 지금 값과, CSS를 임시 주입해 잰 바뀐 뒤 값이다.
- 좌측 패널 한도 요약(펼친 사이드바): 지금은 열면 요약이 y 813 → 435로 378px 올라간다. 바뀐 뒤에는 목록이 요약 위에 떠서 열려 있어도 요약이 y 813 그대로다. 접은 사이드바에서는 지금도 제자리이며 그대로다.
- 보드 보기 버튼(`상태별`·`Goal별`·`그래프`): 지금은 그래프를 누르면 검색란이 사라져 세 버튼이 136px 왼쪽으로 간다(그래프 버튼 x 712 → 576). 바뀐 뒤에는 그래프 보기에서도 검색란이 있어 버튼이 x 712 그대로다.
- 그래프 검색: 검색어가 있으면 상태별·Goal별 보드와 같은 기준(`T-n | 제목`·Task id·spec, 대소문자 무시)으로 검색어가 들어간 Task가 하나라도 있는 Goal의 lane만 남는다. lane 안에는 그 Goal의 Task가 모두 보이고, 일치한 Task 카드에는 카드 안쪽에 accent 점선 테두리가 둘린다(카드 상자 `foreignObject`가 180×52로 카드와 같아 바깥 테두리는 잘린다). 그 Goal Task가 가리키는 다른 Goal의 선행·파일 대기 Task는 지금 Goal 선택 때처럼 함께 남는다. Goal 선택과 검색을 같이 쓰면 선택한 Goal 안에 일치하는 Task가 있을 때만 보인다. 일치하는 Task가 없으면 `일치하는 Task가 없습니다.`를 보인다. 운영 세션이 지금 snapshot에 같은 필터를 돌려 확인했다: `watch` → babysitter-remove의 세 Task, `jev` → jev-cleanup 한 Task, `zzz` → 없음, 빈 검색 → 전부.
- 사이드바 접기 버튼: 지금은 접으면 (199,15) → (13,48)로 간다. 바뀐 뒤에는 펼침 (10,15), 접힘 (13,12)로 30px 버튼 안에서 겹친다.
- 엔진 버튼(머리줄 오른쪽 끝): `종료`와 `전체 시작`, 누른 직후의 `종료 중…`·`시작 중…`이 늘 맨 오른쪽 같은 칸에 같은 너비로 있다. 그래서 `종료`를 누르고 그 자리를 다시 누르면 `전체 시작`(종료 취소)이다. 지금은 `종료` 오른쪽에 `긴급종료`가 붙어 있어 상태가 바뀌면 칸이 밀린다.

**확인 방법.**
1. 테스트: 3절의 완료 조건.
2. 착륙 뒤 운영 확인 (브라우저, UI 재시작 뒤): 펼친·접은 사이드바에서 한도 요약을 두 번 누른다. 보드 보기를 상태별 → 그래프 → 상태별로 같은 자리에서 누른다. 그래프 보기에서 검색어를 넣고 남는 Goal lane과 일치 카드의 점선 테두리를 본다. 사이드바 접기 버튼을 같은 자리에서 두 번 누른다. 엔진 버튼은 상태를 바꾸지 않고 DOM 순서와 너비만 본다(`run-toggle`이 마지막 자식이고 너비 78px 이상). dark 테마에서도 본다.

## 1. 부족한 것

1-1. **한도 목록이 요약을 밀어 올린다.** `cmd/theora/console/console.css` 6행 `#quota-list{max-height:42vh;overflow:auto}`는 펼친 사이드바에서 목록을 문서 흐름에 둔다. `#quota-card{margin-top:auto;position:relative}`가 사이드바 바닥에 붙어 있으므로 `<details>`를 열면 목록 높이만큼 `<summary>`가 위로 올라간다. 접은 사이드바·좁은 창(12행 `body.collapsed #quota-list{position:absolute;left:48px;bottom:8px;…}`, 13행 `@media (width < 1100px)` 안의 같은 규칙)은 목록이 오른쪽에 떠서 문제가 없다.

1-2. **그래프 보기에는 검색이 없고, 검색란이 자리째 사라진다.** `cmd/theora/console/console.js` `boardTools`의 `$('search').hidden=state.boardView==='graph';`와 `applyRoute`(24행)의 `$('search').hidden=!['tasks','done'].includes(screen) || (screen==='tasks' && state.boardView==='graph');`가 `hidden`(display:none)을 쓴다. `#filters` 뒤의 `#page-tools`(보드 보기 버튼)가 검색란 너비만큼 왼쪽으로 간다. `graphBoard`는 `V.graphNodes(all,goal)`로 Goal 선택만 거르고 검색어를 읽지 않는다(`views.js` `graphNodes`). 검색란은 이미 `oninput`에서 tasks 화면이면 `board()`를 부르므로 그래프도 입력마다 다시 그려진다.

1-3. **사이드바 접기 버튼이 사이드바 오른쪽 끝에 있다.** 6행 `.side-head{display:flex;align-items:center;justify-content:space-between;gap:8px}`라 펼침에서는 240px 사이드바의 오른쪽 끝, 접힘(12·13행 `flex-direction:column`)에서는 로고 아래다.

1-4. **엔진 버튼의 칸이 상태마다 바뀐다.** `console.js` `runButtons`는 `전체 시작` → `종료` → `긴급종료` 순으로 붙이고, 그 뒤에 `UI 재시작`이 붙는다. `#engine-actions`는 머리줄 오른쪽 끝에 붙으므로 오른쪽 버튼이 생기고 사라질 때마다 `종료`·`전체 시작`의 자리가 바뀐다. 너비도 `종료` 48px, `전체 시작` 77px, `종료 중…` 74px로 다르다.

## 2. 설계

**console.css.**
- 6행 `#quota-list{max-height:42vh;overflow:auto}`를 다음으로 바꾼다.
  ```css
  #quota-list{position:absolute;left:0;right:0;bottom:calc(100% + 6px);max-height:42vh;overflow:auto;background:var(--bg);border:1px solid var(--line);border-radius:10px;box-shadow:0 8px 24px #0000001f;z-index:7;padding:8px}
  ```
  접은 사이드바·좁은 창 규칙(12·13행)은 그대로다. 그 규칙이 더 뒤·더 구체적이라 `left:48px;bottom:8px;width:320px`가 이기고, `left`와 `width`가 정해지면 `right:0`은 무시된다.
- 6행 `.side-head{display:flex;align-items:center;justify-content:space-between;gap:8px}`를 `.side-head{display:flex;align-items:center;justify-content:flex-start;gap:8px}#collapse{order:-1}`로 바꾼다. 펼침에서는 `[접기][T Theora]`, 접힘에서는 접기 버튼이 로고 위다.
- 새 규칙 `.run-toggle{min-width:78px}`을 14행 `#page-tools{flex:none}` 앞에 넣는다.
- 28행 `.graph-node.selected{…}` 바로 앞에 `.graph-node.match{outline:2px dashed var(--accent);outline-offset:-2px}`를 넣는다. 카드 안쪽에 그려지므로 `foreignObject`(기본 overflow:hidden)에 잘리지 않는다. 선택 카드는 `--selected` 배경 + 안쪽 실선 테두리(box-shadow)이고, 선택된 일치 카드는 그 위에 점선이 겹친다. 키보드 focus의 실선 outline(`.graph-node:focus-visible`, 더 뒤)이 focus 동안 점선을 대신한다. 운영 세션이 지금 그래프에 이 규칙을 임시로 넣어 카드 테두리가 잘리지 않고 선택 카드와 구분됨을 화면으로 확인했다.

**views.js.**
- `graphNodes` 앞에 검색 일치 함수를 두고 `graphNodes`를 다음으로 바꾼다. 빈 검색어는 모든 Task에 일치하므로 Goal 선택만 있을 때는 지금과 같다.
  ```js
  export function taskMatches(t,q) {
   return `${taskLabel(t)} ${t.id} ${t.spec||''}`.toLowerCase().includes(q);
  }
  export function graphNodes(all,goal,q='') {
   if(!goal && !q)return all;
   const goals=new Set(all.filter(t=>(!goal||t.goal===goal) && taskMatches(t,q)).map(t=>t.goal));
   const own=all.filter(t=>goals.has(t.goal));
   const refs=new Set(own.flatMap(t=>[...(t.links||[]),...(t.waits||[])].map(id=>id.includes('/')?id:t.goal+'/'+id)));
   return all.filter(t=>goals.has(t.goal) || refs.has(taskKey(t)));
  }
  ```
- `boardGraph(nodes,goals)`를 `boardGraph(nodes,goals,q='')`로 바꾸고, 카드 class 줄 `const nodeClass=p.outside?'class="graph-node outside"':'class="graph-node"';`를 `` const nodeClass=`class="graph-node${p.outside?' outside':''}${q && taskMatches(t,q)?' match':''}"`; ``로 바꾼다. 나머지(lane·edge·좌표)는 그대로다.
- 바꾸지 않는 것: 상태별·Goal별 보드의 검색(각자 같은 문자열을 거른다).

**console.js.**
- `boardTools`의 `$('search').hidden=state.boardView==='graph';` 줄을 지운다.
- `applyRoute`(24행)의 검색란 줄을 `$('search').hidden=!['tasks','done'].includes(screen);`로 바꾼다.
- `graphBoard`의 두 줄을 다음으로 바꾼다.
  ```js
  const d=state.snapshot, all=[...d.tasks,...(d.graph_tasks||[])], goal=$('goal-filter').value, q=$('search').value.toLowerCase();
  const nodes=V.graphNodes(all,goal,q), html=q && !nodes.length?V.empty('일치하는 Task가 없습니다.'):V.boardGraph(nodes,d.goals,q), root=$('board-graph');
  ```
- `runButtons`를 다음으로 바꾼다. 맨 오른쪽 칸은 늘 토글 버튼이다: 실행 중(`running`·`until`)이면 `종료`, 아니면 `전체 시작`. until에서 함께 보이는 `전체 시작`(줄을 지우고 전부 실행)은 토글 칸이 아니므로 맨 왼쪽에 둔다.
  ```js
  function runButtons(mode,ctrl,covered) {
   const start=mode!=='running' && !covered?V.actionButton('전체 시작','run-start',`class="btn btn-accent run-toggle" ${ctrl.slice(0,-1)} · ${mode==='until'?'줄을 지우고 전부 실행':mode==='draining'?'종료를 취소하고 계속 실행':'전체 시작'}"`):'';
   let html=mode==='until'?start:'';
   if(['running','until','draining'].includes(mode))html+=V.actionButton('긴급종료','run-halt','class="btn btn-danger halt" aria-label="긴급종료 (길게 누르기)" title="0.6초 길게 누르면 진행 중인 run을 바로 끊습니다. worktree는 남고 다음 시작 때 이어 갑니다."');
   html+=['running','until'].includes(mode)?V.actionButton('종료','run-stop','class="btn run-toggle" '+ctrl):start;
   return html;
  }
  ```
- 엔진 칸을 그리는 곳에서 pending 버튼에도 `run-toggle`을 붙이고 `UI 재시작`을 앞으로 옮긴다.
  - `const attrs='class="btn" '+ctrl+' disabled aria-busy="true"';` → `const attrs='class="btn run-toggle" '+ctrl+' disabled aria-busy="true"';`
  - `let html=pending?…:runButtons(mode,ctrl,covered);`와 다음 줄 `html+=(e.next_ready?V.actionButton('UI 재시작',…):'');`를 `let html=e.next_ready?V.actionButton('UI 재시작','ui-restart','class="btn" title="새 버전 있음"'):'';` 다음 `html+=pending?V.actionButton(label,action,attrs):runButtons(mode,ctrl,covered);`로 바꾼다.
- 결과 순서(`UI 재시작`이 있으면 맨 앞): running `[긴급종료][종료]`, until `[전체 시작][긴급종료][종료]`(범위 밖에 남은 Task가 없어 `covered`이면 `[긴급종료][종료]`), draining `[긴급종료][전체 시작]`, 꺼짐·정지 `[전체 시작]`, 누른 직후 `[종료 중…]`·`[시작 중…]` 하나. 어느 상태에서 `종료`를 눌러도 맨 오른쪽 칸이 `종료 중…` → `전체 시작`(종료 취소)이 되고, `전체 시작`을 누르면 같은 칸이 `시작 중…` → `종료`가 된다. until에서 맨 왼쪽 `전체 시작`을 누르면 running이 되어 맨 오른쪽 `종료`는 그대로다.
- 바꾸지 않는 것: 각 버튼이 보내는 요청, `bindHalt`(순서와 무관하게 `[data-action="run-halt"]`를 찾는다), `#run-mode` 칩(엔진 칸 왼쪽이라 너비가 바뀌어도 오른쪽 끝 칸은 그대로다).

## 3. Task

1. **`toggle-in-place` — 한도 요약·보드 보기·사이드바 접기·엔진 버튼을 눌러도 제자리에 두고 그래프에서도 검색한다** — 2절. 완료 조건:
   - `TestConsoleToggleInPlace` (`cmd/theora`, 새 `console_toggle_place_test.go`. 제공된 `console.css`·`console.js` 텍스트 검사):
     - `console.css`에 2절의 `#quota-list{position:absolute;left:0;right:0;bottom:calc(100% + 6px);…}` 규칙이 그대로 있고 `#quota-list{max-height:42vh;overflow:auto}`는 없다. `body.collapsed #quota-list{position:absolute;left:48px;bottom:8px;width:320px;` 규칙이 그 뒤에 그대로 있다.
     - `.side-head{display:flex;align-items:center;justify-content:flex-start;gap:8px}`와 `#collapse{order:-1}`이 있고 `justify-content:space-between;gap:8px}` 형태의 `.side-head` 규칙은 없다.
     - `.run-toggle{min-width:78px}`과 `.graph-node.match{outline:2px dashed var(--accent);outline-offset:-2px}`이 있고, 후자가 `.graph-node.selected{`보다 앞이다. `.graph-node.match{box-shadow:`는 없다.
     - `boardTools` 본문(`function boardTools()`부터 `function goalFold(` 전까지)에 `$('search')`가 없다. `applyRoute` 본문에 `$('search').hidden=!['tasks','done'].includes(screen);`가 있고 `state.boardView==='graph'`가 없다.
     - `graphBoard` 본문에 `q=$('search').value.toLowerCase()`, `V.graphNodes(all,goal,q)`, `V.empty('일치하는 Task가 없습니다.')`, `V.boardGraph(nodes,d.goals,q)`가 있다.
   - `TestConsoleGraphSearch` (같은 파일. 콘솔 테스트는 JS를 실행하지 않으므로 텍스트 검사): `taskMatches` 본문에 2절의 return 줄이 그대로 있다. `graphNodes` 본문에 `if(!goal && !q)return all`, `(!goal||t.goal===goal) && taskMatches(t,q)`, `goals.has(t.goal) || refs.has(taskKey(t))`가 있다. `boardGraph` 본문에 `export function boardGraph(nodes,goals,q='')`와 `q && taskMatches(t,q)?' match':''`가 있다.
     - `runButtons` 본문(`function runButtons(`부터 `const HOLD_MS` 전까지)에서 `const start=mode!=='running' && !covered?V.actionButton('전체 시작','run-start',`, `let html=mode==='until'?start:'';`, `'run-halt'`, `html+=['running','until'].includes(mode)?V.actionButton('종료','run-stop','class="btn run-toggle" '+ctrl):start;`, `return html;`가 이 순서로 나오고 `class="btn btn-accent run-toggle"`이 있다.
     - 엔진 칸 코드에 `const attrs='class="btn run-toggle" '`가 있고, `let html=e.next_ready?V.actionButton('UI 재시작'`이 `html+=pending?V.actionButton(label,action,attrs):runButtons(mode,ctrl,covered)`보다 앞에 있다.
   - 기존 단언 갱신 (`console_board_views_test.go`):
     - `TestConsoleBoardViews` 61행의 `"$('search').hidden=state.boardView==='graph'"` 단언을 지우고, 66행의 `"screen==='tasks' && state.boardView==='graph'"`를 `"$('search').hidden=!['tasks','done'].includes(screen);"`로 바꾼다.
     - `TestConsoleBoardGraph` 167행의 `` `class="graph-node"` ``·`` `class="graph-node outside"` `` 두 단언을 `` `class="graph-node${p.outside?' outside':''}` `` 하나로, 184행의 `"if(!goal)return all"`을 `"if(!goal && !q)return all"`로, 191행의 `"V.boardGraph(V.graphNodes(all,goal),d.goals)"`를 `"V.boardGraph(nodes,d.goals,q)"`로 바꾼다. 같은 테스트의 다른 단언(CSP 금지 문자열 포함)은 그대로 통과해야 한다. 다른 단언과 `console_polish_test.go`의 한도 단언(84–85행), `console_shell_test.go`의 `#collapse`·`#engine-actions` 단언은 그대로 통과해야 한다.
   - 변경 허용 경로: `cmd/theora/console/console.css`, `cmd/theora/console/console.js`, `cmd/theora/console/views.js`, 새 `cmd/theora/console_toggle_place_test.go`, `cmd/theora/console_board_views_test.go`. touches: 같은 다섯 경로.

Task가 하나라 goal-review는 붙지 않는다. 등록 시점(2026-10-14) 운영 DB에서 콘솔 파일을 touches에 둔 열린 Task는 babysitter-remove의 `remove-watch`(running)·`goal-review`(pending)다(console-speed 두 Task는 closed 사유로 끝난 이력). babysitter-remove는 babysitter 역할 UI를 지우는 일이라 이 Goal의 한도·보드 보기·접기·엔진 칸·그래프와 기능 의존이 없고, 같은 파일은 touches 직렬화와 충돌 round가 처리한다.
