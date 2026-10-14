# 등록된 Task의 touches를 goal update로 고친다 (touches-update)

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**사용자 요청 (2026-10-14).** "touches 수정을 금지하는건 과한것같네. 틀릴수도 있으니까."

**관측.** line-auto-grant/growth-card(run 4551)의 `allowed`가 설계 §3보다 좁게 등록되어 Maestro escalate가 났다. `goal update`로 `allowed`는 고쳤지만 같은 Task의 `touches`(4개, 설계는 12개)는 `touches_changed`로 거부되어 틀린 채 남았다. 예전에도 touches를 등록본대로 되돌린 일이 있다 (`docs/core/acceptance/p2-second-evidence.md:231`).

**결과.**
- `theora goal update`와 Maestro `update_goal`이 done이 아닌 Task의 `touches`를 바꾼다. 바뀐 값은 다음 tick의 병렬 판정(`graph.Startable`)부터 쓰인다. running Task는 그대로 돌고, 진행 중 attempt의 packet(`OutsideTouches`·패키지 예산 안내·babysitter·교훈 선택)은 attempt 시작 때의 touches를 쓴다. touches는 쓰기 권한이 아니므로 검증에는 영향이 없다.
- 새 touches도 `goal add`와 같은 형식 규칙(§10: 1~50개, 상대 경로 접두)과 `allowed` 포함 규칙(`touches_outside_allowed`)을 지킨다. done Task의 touches 변경, Task 추가·삭제, deps 변경은 지금처럼 거부한다.

**확인 방법.** 테스트(2절), gate exit 0. 착륙 뒤 line-auto-grant의 growth-card·goal-review·line-docs touches를 설계대로 `goal update`해 `Updated` 출력과 DB 값을 본다.

## 1. 부족한 것

1-1. `checkUpdatedPaths`(`core/store/goal_update.go:161`)가 touches가 달라지면 `touches_changed`로 거부한다. 포함 검사도 저장된 touches로 한다.
1-2. 변경 감지(`goalUpdateTasks`, `goal_update.go:150`)와 쓰기(`writeGoalUpdate`, `goal_update.go:86`)·`update_goal` action 기록에 touches가 없다.
1-3. 문서와 계약이 금지를 적고 있다: `docs/core/design/10-cli.md:18,51`, `docs/core/design/16-phase2-first.md:157`(§16.7-3), `roles/maestro/agent.md:20`.

## 2. touches를 고칠 수 있게 한다 (`touches-edit`, production)

1. `checkUpdatedPaths`는 `touches_changed` 거부를 지우고, **새** touches가 (새 `allowed`, 키가 없으면 저장된 `allowed`) 안에 있는지 검사한다. 오류 경로는 지금처럼 `$.tasks[i].touches[j]`.
2. `goalUpdateTasks`의 무변경 판정에 `samePrefixes(old.Touches, task.Touches)`를 더한다. 그래서 done Task의 touches 변경은 `done_task_changed`로 거부된다.
3. `writeGoalUpdate`의 `UPDATE tasks`에 `touches=?`(`encodeTaskPaths`)를 더하고 action `changed.task`에 `"touches"`를 넣는다.
4. touches는 JSON에서 필수라(`ParseGoalSpec`) 키 생략으로 유지하는 규칙은 두지 않는다. goal-review의 touches는 자동으로 다시 계산하지 않는다 (파일에 적힌 값이 그대로 저장된다).
5. 문서: `10-cli.md:18`을 "title·spec·allowed·touches", `10-cli.md:51`의 포함 검사 문장을 "새 touches로", `16-phase2-first.md:157`의 금지 목록에서 `touches`를 빼고 "touches 변경은 다음 tick의 병렬 판정부터 쓰인다" 한 문장. `roles/maestro/agent.md:20`의 "change deps or touches"를 "change deps"로, "changes only titles, specs and the Goal summary"에 allowed paths·touches를 더한다.

**완료 조건.** `TestGoalUpdateChangesTouches`(pending·running Task의 touches 변경 → DB 값, run이 있는 Task는 action의 `changed.task.touches`; 다음 `Startable`이 새 touches로 겹침을 판정), `TestGoalUpdateRejectsStructureChanges`의 `touches` case 이름을 `done touches`로 바꿔 done Task의 touches 변경이 `Rule == "done_task_changed"`로 거부되는지 본다(이름 접두 `done`이 Task를 done으로 옮긴다), `TestGoalUpdateTouchesOutsideAllowed`(새 touches가 새 allowed 밖 → 거부, allowed 키 없음 + 저장된 allowed 밖 → 거부, DB 그대로), `cmd/theora/tasks_test.go:100`의 touches case는 done Task라 그대로 거부된다(바꾸지 않는다), 역할 계약 단어 테스트 통과. 변경 허용 경로: `core/store/`, `cmd/theora/tasks_test.go`, `docs/core/design/`, `roles/maestro/agent.md`, `core/agent/packet_test.go`. touches: `core/store/goal_update.go`, `core/store/goal_update_test.go`, `docs/core/design/10-cli.md`, `docs/core/design/16-phase2-first.md`, `roles/maestro/agent.md`.

## 3. 하지 않는 것

- deps 변경, Task 추가·삭제 허용 (그래프 구조 변경은 별도 판단).
- running Task를 touches 변경 때문에 멈추거나 다시 시작하기.
- goal-review touches의 자동 재계산.
