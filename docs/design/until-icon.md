# 여기까지 버튼이 실행 상태에 맞는 이름·아이콘을 보이고, 미리보기 띠는 실행 범위와 다른 색이다 (until-icon)

Task 보드의 `여기까지` 버튼은 지금 실행 상태에 맞는 이름(`여기까지 실행`·`여기까지만 실행`·`여기까지로 변경`)을 보인다. 진행 중인 Task 행의 아이콘은 일시정지 `❚❚`다. 버튼에 마우스를 올렸을 때 생기는 미리보기 띠는 실행 범위 띠·선택 행과 다른 색이다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**요청 (사용자, 2026-10-14, 운영 세션).**
- "'여기까지 실행' 버튼, 실행중이면 '여기까지로 변경'할 수 있게 해야하지 않을까? '여기까지' 안에 포함되는 거면 아이콘도 좀 바꾸는게 좋을것같고."
- (현재 UX 확인 뒤) "실행중인 태스크의 아이콘은 일시정지 (||)로 바꾸자. 범위 안쪽에서 '여기까지만 실행' 과 범위 밖 '여기까지로 변경'은 같은 아이콘을 쓰는게 맞는것같아. 그리고 아이콘에 마우스를 올렸을 때, 범위가 어디까지인지 표시하는 색이랑 구분이 됐으면 좋겠어."

**관측할 결과.**
- 버튼 이름(`aria-label`)은 실행 상태에 따라 바뀐다. 정지·종료 중·엔진 꺼짐이면 `여기까지 실행`, 실행 중이면 `여기까지만 실행`이다. 여기까지 실행 중이면 범위 안 행은 `여기까지만 실행`, 범위 밖 행은 `여기까지로 변경`이다.
- 진행 중인 Task 행(`running`이고 "멈춤 · 시작하면 이어 감"이 아닌 행)의 아이콘은 `❚❚`이고, 나머지 끝나지 않은 행은 지금처럼 `▶|`다. 범위 안 행과 범위 밖 행은 같은 아이콘을 쓴다.
- 버튼에 hover·focus를 하면 그 행까지의 끝나지 않은 행이 청록 배경과 청록 왼쪽 선으로 칠해진다. 이 색은 실행 범위 띠(`in-scope`, 연보라)와도, 선택 행(`--selected` + accent 테두리)과도 다르다. light·dark 테마 모두 같다.
- 누르는 동작은 그대로다. 어느 상태에서 눌러도 `until <행>`을 보내며, 실행 중이면 정지선만 옮긴다.

**확인 방법.**
1. 테스트: 3절의 완료 조건.
2. 착륙 뒤 운영 확인 (브라우저): 정지, 실행 중, 여기까지 실행 중 상태에서 각 행 버튼의 title과 아이콘을 본다. 진행 중인 행이 `❚❚`인지 확인한다. 여기까지 실행 중일 때 범위 밖 행 버튼에 hover해서 미리보기 띠가 범위 띠와 다른 색인지 본다. dark 테마에서도 본다.

## 1. 부족한 것

1-1. **이름이 실행 상태를 말하지 않는다.** `cmd/theora/console/views.js:144` `untilButton`의 `aria-label`은 상태와 상관없이 늘 `여기까지 실행`이다. title만 정지·꺼짐에서 "`<T-n>`까지 실행", 그 밖에는 "`<T-n>`까지만 실행하고 멈춤"으로 바뀐다(147행). 그래서 여기까지 실행 중일 때 범위 밖 행이 "까지만 실행하고 멈춤"으로 보인다. 실제로는 정지선을 옮겨 범위를 넓히는 동작이다. 서버는 `until`에서 `until`로 가는 변경을 그대로 받는다(`cmd/theora/run_control.go:33`, `core/store/run_control.go:46`).

1-2. **아이콘이 하나뿐이다.** 끝나지 않은 모든 행의 아이콘이 `▶|`다(148행). 진행 중인 Task 행도 같다.

1-3. **미리보기 띠와 범위 띠가 같은 색이다.** `cmd/theora/console/console.css` 2행이 `tr.in-scope{background:var(--select)}`, `tr.scope-preview{box-shadow:inset 4px 0 var(--accent);background:var(--select)}`다. 여기까지 실행 중에 hover를 하면 범위 띠와 미리보기 띠가 왼쪽 선 말고는 같은 배경이다. 미리보기 class는 `console.js:119` `paintScope`가 hover·focus한 버튼의 `seq`까지의 끝나지 않은 행에 토글한다. 게다가 마우스가 올라간 행 자체는 5행의 `tr[data-task]:hover{background:var(--bg-sub);…}`가 2행 규칙보다 구체적이어서 미리보기 배경이 아니라 `--bg-sub`로 칠해진다.

## 2. 설계

**views.js.** 상태 분기를 아래 문자열 그대로 쓴다(콘솔 테스트가 텍스트로 검사하므로 모양을 고정한다).
- `taskHint`(158행, 조건은 161행)의 "멈춤 · 시작하면 이어 감" 조건을 함수로 뽑는다. 조건은 지금과 같다.
  ```js
  function heldRun(t,control,engine) {
   return t.status==='running' && (engine==='stopped' || !t.stage && (control.mode==='stopped' || control.mode==='until' && !(control.scope||[]).includes(taskKey(t))));
  }
  ```
  `taskHint`에서는 161행의 held 조건 줄(`if(t.status==='running' && (engine==='stopped' || …))return '멈춤 · 시작하면 이어 감';`) 하나만 `if(heldRun(t,control,engine))return '멈춤 · 시작하면 이어 감';`로 바꾼다. 160행의 Goal 종료 안내(`if(t.goal_stopped && …)return 'Goal 종료됨 · Goal을 시작하면 진행';`)를 포함한 다른 줄과 순서는 그대로다.
- `untilButton(t,control,engine)`의 본문은 다음과 같다.
  ```js
  function untilButton(t,control,engine) {
   if(taskEnded(t))return '';
   const key=taskKey(t), pressed=control.target===key, name=taskLabel(t,false);
   const label=engine==='stopped' || ['stopped','draining'].includes(control.mode)?'여기까지 실행':control.mode==='until' && !(control.scope||[]).includes(key)?'여기까지로 변경':'여기까지만 실행';
   const title=pressed?'여기까지 실행 중':label==='여기까지 실행'?`${name}까지 실행`:label==='여기까지로 변경'?`실행 범위를 ${name}까지로 변경`:`${name}까지만 실행하고 멈춤`;
   const icon=t.status==='running' && !heldRun(t,control,engine)?'❚❚':'▶|';
   return `<button class="icon-btn until" data-action="run-until" data-target="${esc(key)}" data-seq="${t.seq}" aria-label="${label}" aria-pressed="${pressed}" title="${esc(title)}">${icon}</button>`;
  }
  ```
  - 결과: 엔진 꺼짐·`stopped`·`draining`은 `여기까지 실행`이다. `until`에서 `scope` 안(Task 대상이든 Goal 대상이든 서버가 계산한 `scope`)은 `여기까지만 실행`, 밖은 `여기까지로 변경`이다. `running`은 `여기까지만 실행`이다.
  - 아이콘: 실제로 진행 중인 행(`running`이고 `heldRun`이 거짓)만 `❚❚`(U+275A 두 개)이다. held 행과 나머지는 `▶|`이며 범위 안·밖이 같다. 줄 행도 같은 규칙이며 `aria-pressed`는 지금 그대로다.
- 바꾸지 않는 것: Goal 탭의 `이 Goal까지 실행` 버튼, 누를 때 보내는 요청, `console.js`.

**console.css.**
- 새 색 토큰 `--preview`·`--preview-line`을 light `:root`(1행)와 `:root[data-theme=dark]`(4행)에 둔다.
  - light: `--preview:#e2f5f7`, `--preview-line:#0e9bb0`
  - dark: `--preview:rgba(14,155,176,.22)`, `--preview-line:#2bb8cc`
  - 본문 글자 대비(운영 세션 계산, WCAG): light `#1c1c1f` on `#e2f5f7` 약 15:1, dark `#ededef` on `#111113` 위 `rgba(14,155,176,.22)`(≈`#102f35`) 약 12:1이다.
- 2행의 규칙을 `tr.scope-preview{box-shadow:inset 4px 0 var(--preview-line);background:var(--preview)}`로 바꾼다. `tr.in-scope` 뒤에 있으므로 범위 안 행을 미리보기할 때는 미리보기 색이 이긴다.
- 5행의 `tr[data-task]:hover{…}` 바로 뒤, `tr.selected,tr[data-task].selected{…}` 바로 앞에 `tr[data-task].scope-preview{background:var(--preview)}`를 넣는다. 구체성이 hover 규칙과 같고 더 뒤라서 마우스가 올라간 행도 청록이다. 선택 행 규칙이 더 뒤라서 선택 행은 `--selected` 배경과 accent outline을 유지하고, 미리보기 왼쪽 선(inset box-shadow)은 그대로 보인다.
- 바꾸지 않는 것: `--select`·`--selected` 값, `tr.in-scope`, 선택 행·그래프 노드 규칙, `.until[aria-pressed=true]`.

**docs/design/run-control.md.** 239–243행 "여기까지 (Task 보드)" 단락을 위 이름·title·아이콘 규칙과 미리보기 색으로 바꾼다. 다른 절은 건드리지 않는다.

## 3. Task

1. **`until-icon` — 여기까지 버튼 이름·아이콘과 미리보기 색을 상태별로 나눈다** — 2절. 완료 조건:
   - `TestConsoleUntilIcon` (`cmd/theora`, 새 `console_until_icon_test.go`. 제공된 `views.js`·`console.css` 텍스트 검사. 콘솔 테스트는 JS·CSS를 실행하지 않으므로 2절의 코드 문자열을 그대로 요구한다):
     - `heldRun` 본문(`function heldRun(`부터 다음 `function ` 전까지)에 2절의 return 줄이 그대로 있다.
     - `untilButton` 본문(`function untilButton(`부터 `export function taskRow(` 전까지)에 2절의 `const label=…`, `const title=…`, `const icon=…` 줄이 각각 그대로 있고, `aria-label="${label}"`와 `">${icon}</button>`가 있다. `aria-label="여기까지 실행"` 고정 문자열과 `>▶|</button>`는 없다. 범위 안·밖 label이나 `!heldRun`을 뒤집으면 문자열이 달라져 실패한다.
     - `console.css`에 `--preview:`와 `--preview-line:`이 각각 두 번(light `:root`, `[data-theme=dark]`) 있다. 각 블록의 `--preview:` 값은 같은 블록의 `--select:`·`--selected:` 값과 다르다.
     - `tr.scope-preview{box-shadow:inset 4px 0 var(--preview-line);background:var(--preview)}`가 있고 그 위치가 `tr.in-scope{background:var(--select)}`(그대로 있음)보다 뒤다.
     - `tr[data-task].scope-preview{background:var(--preview)}`가 있고, 그 위치가 `tr[data-task]:hover{`보다 뒤이며 `tr.selected,tr[data-task].selected{`보다 앞이다.
   - 기존 단언 갱신 (모두 `console_run_control_test.go`):
     - `TestConsoleRunControlOutsideScopeStage`(275–276행)는 held 조건 문자열이 `taskHint` 본문에 있기를 요구한다. 조건 문자열 단언은 `heldRun` 본문 검사로 옮기고, `taskHint` 본문에는 `if(heldRun(t,control,engine))return '멈춤 · 시작하면 이어 감'`이 `if (t.status==='running') hint =` 줄보다 앞에 있는지를 sequence로 검사한다. 278행의 공유 hint 단언은 그대로 통과해야 한다.
     - `console_board_views_test.go`의 `TestConsoleGoalStopViews`(20행)는 바꾸지 않고 그대로 통과해야 한다.
     - `TestConsoleRunControlScript`(295행)는 `untilButton` 안의 `aria-label="여기까지 실행"` 고정 문자열을 요구한다. 이 단언을 `aria-label="${label}"`로 바꾼다. 296행의 `멈춤 · 시작하면 이어 감`, 297–298행의 `scope-preview` 단언은 그대로 통과해야 한다.
   - 변경 허용 경로: `cmd/theora/console/views.js`, `cmd/theora/console/console.css`, 새 `cmd/theora/console_until_icon_test.go`, `cmd/theora/console_run_control_test.go`, `docs/design/run-control.md`. touches: 같은 다섯 경로.

Task가 하나라 goal-review는 붙지 않는다. 다른 열린 Goal이 `views.js`·`console.css`를 고쳐도 기능 의존은 없고, 같은 파일은 touches 직렬화와 충돌 round가 처리한다.
