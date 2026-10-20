# Goal 갱신 기록에서 무엇이 바뀌었는지 diff로 보인다 (goal-update-diff)

## 0. 결과

사용자 요청(2026-10-20): escalate에 답하며 `goal update`를 하면 Task 로그에 `동작 update_goal` 행이 뜨는데, 어떻게 바뀌었는지 볼 수 있어야 한다.

- `goal update`가 남기는 `operator_action` note(`action: update_goal`)는 지금의 `changed`(새 값)와 함께 `before`를 남긴다. `before`는 실제로 값이 달라진 필드만 `{"goal": {필드: 이전 값}, "task": {필드: 이전 값}}`으로 담는다. 대상 필드는 Goal title·spec·summary·design, Task title·spec·brief·allowed·touches다. 선행 추가(`changed.task.deps`)는 이전 값이 없으므로 `before`에 넣지 않는다.
- 콘솔 로그 행 요약은 `Goal 갱신`, 글은 `<by>: <바뀐 필드 목록>`이다. 목록은 `Goal design`, `Task spec`, `선행 +a`처럼 Goal 필드 → Task 필드 → 선행 순이다. `before`가 없는 옛 note는 필드 목록을 `changed` 키로 만든다.
- 그 행은 요약 길이와 상관없이 펼칠 수 있고, 펼치면 바뀐 필드마다 `## Goal design` 같은 머리 아래 줄 단위 diff를 보인다. 바뀐 줄 앞뒤 2줄 문맥만 두고 떨어진 묶음 사이는 `…` 한 줄이다. 줄 앞머리는 문맥 `  `, 삭제 `- `, 추가 `+ `다. 콘솔은 `- `·`+ ` 줄에 기존 diff 줄 색을 쓰고, 바로 붙은 삭제·추가 한 쌍은 공통 앞·뒤를 뺀 가운데 글자를 한 번 더 강조한다(한 단락이 한 줄인 spec에서 바뀐 곳을 찾게 하려는 것이다). allowed·touches는 경로 한 줄씩으로 비교한다. 선행 추가는 `+ <dep>` 줄이다.
- 두 값의 줄 수 곱이 1,000,000을 넘으면 diff를 계산하지 않고 이전 값 전체 `- `와 새 값 전체 `+ `로 보인다. 펼침의 200,000자 자르기는 지금 규칙 그대로다.
- `before`가 없는 옛 note의 펼침은 지금처럼 원문 JSON이다.
- 확인: (1) design 한 줄과 Task spec을 바꾼 `goal update`의 note에 `before.goal.design`·`before.task.spec`만 있고 바뀌지 않은 필드는 없다, (2) 그 note의 요약이 `Goal 갱신`·`human: Goal design · Task spec`이다, (3) 펼침이 `## Goal design` 아래 바뀐 줄의 `- `/`+ `와 앞뒤 2줄 문맥, 떨어진 두 변경 사이 `…`을 보인다, (4) 옛 note는 지금과 같다.

### 관측 (2026-10-20, main 9ee6fb59)

- chat-unify/chat-run 질문에 답하며 `goal update`를 실행하자 event 359422·359423(note)이 `{"operator_action":{"action":"update_goal","by":"human","changed":{"goal":{"design":"<전문>", ...},"task":{"spec":"<전문>", ...}}}}`로 남았다. 새 값 전문만 있고 이전 값이 없어 무엇이 바뀌었는지 알 수 없다.
- 행 요약은 `briefNote`가 `operator_action` · `update_goal`로 만들고, 펼침은 `consolePretty`로 수십 KB JSON이다.
- `recordGoalUpdate`(`core/store/goal_update.go`)는 `goalUpdateFields`·`taskChanges`의 새 값만 받는다. 이전 값은 같은 transaction의 `old`(Goal)와 `readGoalUpdateTasks`의 `stored`(Task)에 이미 있다.

## 1. 부족한 것

1. Goal 갱신 note에 이전 값이 없다.
2. 로그 행이 무엇이 바뀌었는지 말하지 않는다.
3. 펼침이 diff가 아니라 새 값 전문 JSON이다.

## 2. Task

### goal-update-diff — Goal 갱신 note에 이전 값을 남기고 로그에서 바뀐 줄을 diff로 보인다

읽을 것: 본 설계 §0~2, DESIGN §10.4 `goal update` 문단(`docs/core/design/10-cli.md`), §18.6 "로그 전달과 표현"(`docs/core/design/18-console.md`).

- `core/store/goal_update.go`: `goalTaskUpdate`에 `stored`(갱신 전 Task)를 남기고, `recordGoalUpdate`가 Goal `old`와 Task `stored`를 받아 실제로 달라진 필드만 `before`에 넣는다. `changed`의 모양과 기존 소비자(retro·Maestro retry 집계·`checkPrerequisiteAction`)는 바꾸지 않는다.
- `cmd/theora/console_log_summary.go` `consoleEventSummary`: `operator_action.action == "update_goal"`이면 `Goal 갱신`과 `<by>: <필드 목록>`을 돌려준다(§0 순서). 그 행은 요약이 짧아도 펼칠 수 있게 `more=true`다(지금은 짧은 note가 `more=false`라 펼침이 연결되지 않는다).
- `cmd/theora/console_log_detail.go` `consoleEventDetail` note 경우: 같은 note에 `before`가 있으면 §0의 diff 글을 돌려주고 응답 행에 `"diff_lines": true`를 더한다. 줄 diff는 LCS 표 하나로 계산하는 작은 함수 하나다(새 의존성 없음).
- `cmd/theora/console/console.js` `paintEventBody`·`eventWrap`: `body.diff_lines`면 코드 상자로 두고 `- `·`+ ` 줄에 `diff-del-line`·`diff-add-line`을 쓰며, 붙은 삭제·추가 한 쌍의 공통 앞·뒤를 뺀 가운데를 `diff-word` span으로 감싼다. `cmd/theora/console/console.css`에 `.diff-word{font-weight:600;text-decoration:underline}` 한 줄을 더한다.
- 생산 변경 예상: Go 약 70~90줄, JS 약 10줄, CSS 1줄. 새 API·설정·표는 없다.

테스트:
- `core/store/contract_goal_update_test.go` `TestGoalUpdate`: §0 확인 (1)을 사례로 더한다(설계 한 줄·Task spec 변경 → `before.goal.design`·`before.task.spec`만 있고 title·allowed·touches 등은 없다).
- `cmd/theora/console_contract_test.go` 요약 표: §0 확인 (2) 사례(`more=true` 포함)와 `before` 없는 옛 note가 `changed` 키로 목록을 만드는 사례.
- `cmd/theora/console_log_join_contract_test.go` `testConsoleDetailText`: §0 확인 (3)·(4)와 줄 수 곱 상한 초과 시 전체 `- `/`+ ` 사례. 상세 HTTP 응답(`?event=<seq>`)에 `diff_lines: true`가 있는지도 본다.
- 새 테스트 함수와 TESTS.md 항목은 만들지 않는다(기존 GoalUpdate·ConsoleLog 계약 안). 화면 색·강조는 landing 뒤 운영자가 본다.
- 전체 검사는 gate가 한다.

DESIGN:
- `docs/core/design/10-cli.md` §10.4 `goal update` 첫 문단 끝에 "기록되는 Goal 갱신 `operator_action` note(`update_goal`)에는 새 값 `changed`와 실제로 달라진 필드의 이전 값 `before`가 있다."를 더한다.
- `docs/core/design/18-console.md` §18.6 펼침 문단에 "Goal 갱신 note는 `Goal 갱신 · <by>: <바뀐 필드>`로 요약하고, 펼치면 바뀐 필드별 줄 diff(앞뒤 2줄 문맥, 묶음 사이 `…`, 삭제·추가 쌍의 바뀐 가운데 강조)를 보인다. 이전 값이 없는 옛 note는 원문이다."를 더한다.

변경 허용 경로:
- `core/store/goal_update.go`
- `core/store/contract_goal_update_test.go`
- `cmd/theora/console_log_summary.go`
- `cmd/theora/console_log_detail.go`
- `cmd/theora/console_contract_test.go`
- `cmd/theora/console_log_join_contract_test.go`
- `cmd/theora/console/console.js`
- `cmd/theora/console/console.css`
- `docs/core/design/10-cli.md`
- `docs/core/design/18-console.md`

touches: 위 변경 허용 경로 전부. deps: `log-args-format/log-args-format`(같은 파일을 고치므로 그 뒤에 한다).
