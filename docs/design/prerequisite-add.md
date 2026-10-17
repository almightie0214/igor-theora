# 막힌 Task 앞에 선행 작업을 끼워 기다리게 한다 (prerequisite-add)

Maestro나 설계자가 "이 Task는 먼저 다른 일이 끝나야 한다"고 판단하면, 그 선행 작업을 같은 Goal의 새 Task나 다른 Goal의 Task로 만들고, 막힌 Task가 그것을 기다리게 한다. 선행이 done이 되면 막힌 Task가 다시 시작된다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**관측 (운영 세션, 2026-10-17, main e3503e32).**
- Maestro는 `add_goal`·`update_goal`을 갖고(`core/engine/maestro_actions.go:76`·`:104`), `update_goal`은 Goal review 전이면 새 Task를 더한다(task-add, `core/store/goal_update.go:155`). consult 설계자도 `update_goal`을 갖는다(`roles/designer/tools.md:15`).
- 그러나 **이미 등록된 Task에 새 선행을 거는 길이 없다**: `goalUpdateEdges`가 새 edge의 `To`가 새 Task가 아니면 `deps_changed: new dependencies must target new tasks`로 거부한다(`goal_update.go:331`). 그래서 막힌 Task 앞에 선행을 둘 수 없고, Maestro 계약도 "change existing Tasks' deps"를 금지한다(`roles/maestro/agent.md:20`). 지금 쓸 수 있는 길은 Task를 좁히고 쪼갠 Task를 **뒤에** 두는 분할(`agent.md:35`)이나 Goal을 닫고 새로 등록하는 것뿐이다.
- 나머지는 이미 있다: `graph.Ready`는 저장된 상태와 상관없이 done이 아닌 선행이 있으면 시작하지 않고(`core/graph/ready.go:24`), `Store.Retry`는 선행이 남았으면 blocked Task를 pending으로 돌린다(`core/store/actions.go:78`, `dependenciesMissing`). 화면·`status`는 pending의 `waits`를 보여 준다(§17.47-3).
- 교차 Goal 사이클은 "등록된 Goal의 deps는 바뀌지 않는다"는 전제로 검사를 생략하고 있다(§17.47-2 사이클, `docs/core/design/17-47-cross-goal-deps.md:14`). task-add는 새 Task의 교차 선행에서 거꾸로 따라가 이 Goal의 goal-review에 닿는지만 본다(`goal_update.go:343` `checkAdditionCycles`).

**결과.** `goal update`와 Maestro·consult 설계자의 `update_goal`이 `pending`·`blocked`인 기존 Task(goal-review 제외)에 선행(같은 Goal의 Task, 또는 등록된 다른 Goal의 `<goal>/<task>`)을 더할 수 있다. 사이클은 Goal 경계를 넘어서도 거부된다. pending Task는 그대로 선행을 기다리고, blocked Task는 `retry`로 pending이 되어 선행이 done이 된 뒤 scheduler의 `DependenciesDone`으로 ready가 되어 새 attempt로 시작한다. 상태 전이는 새로 만들지 않는다 (§4.2 표 그대로).

**범위 밖.** 기존 deps 삭제(그대로 `deps_changed`). `ready`·`running`·`paused`·`done` Task와 goal-review에 선행 걸기: ready→pending 같은 새 전이가 필요하고(§4.2 표에 없음), running·paused는 진행 중이거나 이어 갈 attempt가 있으며, goal-review는 slot 밖에서 ready인 채 리뷰 run이 돌 수 있다(`core/store/goal_review.go:64`). Maestro가 다루는 Task는 blocked이므로 이 범위로 충분하다. 새 attempt의 worktree 이어받기(지금 retry 규칙 그대로). Maestro retry 2회 상한(선행 대기 retry도 센다. 상한에 닿으면 지금처럼 escalate).

**확인 방법.** 완료 조건 테스트(§2), Task gate exit 0. 착륙 뒤 운영 세션은 Maestro가 선행을 더한 첫 사례의 run을 읽고, 막힌 Task가 `waits <선행>`으로 기다렸다가 선행 done 뒤 시작했는지 남긴다.

## 1. 부족한 것

1-1. `goalUpdateEdges`가 기존 Task로 들어가는 새 edge를 모두 거부한다.
1-2. 교차 Goal 사이클 검사가 "기존 deps 불변"에 기대고 있어, 1-1을 풀면 `A/t2 → B/x → A/t2` 같은 사이클을 놓친다.
1-3. Maestro 계약·consult 설계자 계약·DESIGN 문서가 기존 Task의 deps 변경을 금지라고 적고, 선행 추가 절차가 없다.

## 2. Task

### prerequisite-edges — 기존 Task에 선행을 더하고 Goal 경계 사이클을 막는다

읽을 것: 본 설계 §0·§1, DESIGN §4.2(`docs/core/design/04-execution.md`), §16.7-3(`docs/core/design/16-phase2-first.md:161`), §17.47(`docs/core/design/17-47-cross-goal-deps.md`), `docs/design/task-add.md`, `core/store/goal_update.go`, `core/store/actions.go`(`Retry`, `dependenciesMissing`), `core/graph/ready.go`, `core/store/goal_update_test.go`, `core/store/cross_goal_test.go`, `roles/maestro/agent.md`, `roles/designer/tools.md`.

구현:
- `goalUpdateEdges`: 새 edge의 `To`가 기존 Task면, 그 Task가 goal-review가 아니고 상태가 `pending`·`blocked`일 때 허용한다. 그 밖(`ready`·`running`·`paused`·`done`, goal-review로 들어가는 자동이 아닌 edge)은 `deps_changed`(detail에 Task id와 상태)로 거부한다. 기존 edge 삭제는 지금처럼 `deps_changed`. goal-review로 들어가는 자동 edge 규칙은 그대로다.
- 사이클: `checkAdditionCycles`를 일반화한다. 같은 트랜잭션에서 최종 edge를 쓴 뒤, 이번 update로 생긴 **모든 새 edge** `From → To`(자동 goal-review edge 포함)마다 `From`에서 저장된 `task_edges`를 deps 쪽으로(교차 Goal 포함) 거꾸로 따라가 `To`에 닿으면 `cycle`로 거부한다 (트랜잭션 롤백, DB 그대로). task-add의 "goal-review에 닿으면 cycle"은 새 Task → goal-review 자동 edge에 대한 같은 검사이므로 따로 두지 않는다. Goal 안 사이클은 지금처럼 `graph.Validate`도 본다.
- 상태는 바꾸지 않는다. `pending`은 `graph.Ready`가 done 아닌 선행을 보고 시작하지 않으며(`ready.go:24`), `blocked`는 사유를 유지한 채 남고 `retry`가 pending으로 보낸다(`Store.Retry`·`graph.Next` 변경 없음). update 기록(`recordGoalUpdate`)의 Task 변경에 더한 deps가 남는다.
- 문서·계약:
  - `docs/core/design/16-phase2-first.md:161`·`10-cli.md:68`·`docs/core/OPERATOR-BRIEF.md:41`: "기존 Task의 deps 변경 금지"를 "기존 deps 삭제 금지. pending·blocked Task(goal-review 제외)에는 선행을 더할 수 있고, Goal 경계를 넘는 사이클은 거부한다"로.
  - `17-47-cross-goal-deps.md:14` 사이클 단락: 등록 순서 논증을 지우고 "`goal update`가 새 edge마다 선행 쪽으로 거꾸로 따라가 사이클을 거부한다(prerequisite-add)"로.
  - `roles/maestro/agent.md:20`: "cannot remove Tasks, change existing Tasks' deps, or change a done Task"를 "cannot remove Tasks or deps or change a done Task; it can add deps to a pending or blocked Task other than goal-review"으로. `agent.md:35` Decline 끝(분할 문장 뒤)에 한 문장: "If the Task needs prior work that is outside its spec and must land first, add that work as a new Task with update_goal (before the Goal review starts and within the Goal design) or as a new Goal with add_goal, add it to this Task's deps with update_goal, then `retry`; the Task waits until the prerequisite is done."
  - `roles/designer/tools.md:15` consult 단락에 한 문장: "If the Task needs prior work, update_goal can add it as a new Task and add it to the blocked Task's deps; work outside this Goal's design goes in your reply as a new Goal for Maestro to add_goal and link."
- production 약 30줄. 전체 검사는 gate가 한다. implementer는 `go test ./core/store -count=1`과 계약 문구를 고정하는 `go test ./core/agent -run 'TestRoleContractsLengthAndContent|Packet|Maestro|Designer' -count=1`만 돌린다.

완료 조건 테스트:
- `TestGoalUpdateAddsPrerequisiteToOpenTask` (`core/store`): `updateOriginal` 기반. (a) 새 Task `p`를 더하고 pending Task `b`의 deps에 `p` → 성공, `b`는 pending 그대로, `a`가 done이 된 뒤에도 `graph.Ready`가 `b`를 내지 않고 `p`가 done이 된 뒤에야 낸다(`DependenciesDone(b)`도 그 전 거짓·뒤 참). (b) 별도 fixture: `b`를 blocked로 만든 뒤 같은 Goal의 새 Task `p`를 선행으로 더함 → 성공, 상태·사유 blocked 그대로, `Retry(b)` 한 번 → pending, `p` done 전 `DependenciesDone(b)` 거짓·뒤 참.
- `TestGoalUpdateRejectsPrerequisiteChange` (`core/store`): ready Task `a`에 새 Task 선행 → `deps_changed`; running·paused·done Task에 선행 → `deps_changed`; goal-review에 자동이 아닌 선행(다른 Goal의 Task) → `deps_changed`; 기존 edge 삭제 → `deps_changed`. 각각 DB 그대로.
- `TestCrossGoalPrerequisiteWaits` (`core/store`): Goal A의 blocked Task `t2`가 등록된 Goal B의 `p`에 의존하도록 update → 성공, `Retry(A/t2)` 한 번 → pending, B/p done 전 `DependenciesDone(A/t2)` 거짓·`graph.Ready`에 없음, 뒤 참·있음. 사이클 거부(각각 `cycle`, DB 그대로): (i) 저장된 A/t2 → B/x(B/x가 `a/t2`에 의존)에서 A/t2에 `b/x` 선행; (ii) 저장된 경로 A/a → B/x → A/b(교차 edge 둘)에서 **같은 Goal edge** A/b → A/a를 추가(a가 pending·blocked인 fixture); (iii) 저장된 A/b → B/y(B/y가 `a/b`에 의존)에서 한 update로 새 Task `n`(deps `b/y`)을 더하고 A/b의 deps에 `n` — 새 edge 둘 B/y → n, n → A/b가 함께 닫는 사이클(둘 다 쓴 뒤 검사해야 잡힌다). 허용: B/x가 A/t1(done)에만 의존하면 A/t2에 `b/x`.
- 기존 테스트 변경: `TestGoalUpdateRejectsTaskAddition`의 `old_target`(pending `b`에 새 Task `c` 선행, `goal_update_test.go:547`)은 이제 성공이므로 지우고 (a)가 대신한다. `TestGoalUpdateRejectsStructureChanges`의 `"deps addition"`(edge를 모두 지운 뒤 다시 넣음, `:182`·`:196`)은 goal-review로 들어가는 비자동 새 edge를 포함하므로 그대로 `deps_changed`이고 바꾸지 않는다. task-add의 cycle case(`review_cycle`, `cross_cycle`, `cross_transitive_cycle`)는 그대로 `cycle`.
- `TestRoleContractsLengthAndContent`(`core/agent/packet_test.go:115`)의 maestro 고정 문구에서 "change existing Tasks' deps, or change a done Task"를 새 문구 "it can add deps to a pending or blocked Task other than goal-review"로 바꾸고, Decline의 새 문장 핵심 "add it to this Task's deps with update_goal, then `retry`"와 designer consult 새 문장 핵심 "add it to the blocked Task's deps"를 고정 문구에 더한다.

변경 허용 경로: `core/store/goal_update.go`, `core/store/goal_update_test.go`, `core/store/cross_goal_test.go`, `core/agent/packet_test.go`, `roles/maestro/agent.md`, `roles/designer/tools.md`, `docs/core/design/10-cli.md`, `docs/core/design/16-phase2-first.md`, `docs/core/design/17-47-cross-goal-deps.md`, `docs/core/OPERATOR-BRIEF.md`.
touches: `core/store/goal_update.go`, `roles/maestro/agent.md`, `roles/designer/tools.md`. deps: 없음.

brief — 왜: 막힌 Task가 먼저 필요한 일을 만나도 그 일을 앞에 둘 수 없어 Goal을 닫고 다시 등록하거나 Task를 억지로 넓힌다. 무엇을: pending·blocked Task에 선행을 더하고, Goal 경계를 넘는 사이클을 거부하고, Maestro·설계자에게 그 절차를 적는다. 어떻게: `goalUpdateEdges`의 기존-Task 거부를 상태 조건(pending·blocked, goal-review 제외)으로 바꾸고, `checkAdditionCycles`를 모든 새 edge의 역추적으로 일반화한다. 상태 전이는 새로 만들지 않는다.

## 3. 설계 리뷰 네 질문

1. 엔진 밖 행위자: 사람이 `goal update`로 선행을 더해도 같은 규칙이다. running Task는 거부되므로 진행 중 attempt가 끊기지 않는다.
2. 엔진 자기 수정: `core/store`·역할 계약 변경이라 착륙 뒤 재빌드된다. DB schema 변경 없음.
3. 전환: 기존 edge·상태는 그대로다. 착륙 전 등록된 Goal도 착륙 뒤 같은 규칙으로 선행을 얻는다.
4. 다른 Goal: 열린 Goal 중 `core/store/goal_update.go`를 touches로 가진 running Task는 없다(2026-10-17 조회, `task-execution-control/registration-start`는 blocked). `roles/maestro/agent.md`·`roles/designer/tools.md`를 고치는 열린 Goal도 없다.
