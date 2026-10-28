# 엔진 교체를 Goal 완료 때 하고 대기 중에도 구현한다 (goal-done-switch)

엔진은 Task 병합마다가 아니라 Goal이 done이 될 때나 즉시 교체로 표시한 Task가 병합될 때 재빌드·교체한다. 교체를 기다리는 동안에도 새 Task의 prepare·implement와 설계 턴은 진행하고, 교체로 끊기면 이어 가지 못하는 일은 새로 시작하지 않는다. 3분 상한은 없다.

## 0. 결과

사용자 요청(2026-10-28, 운영 세션): "엔진 빌드 + 재시작이 엄청 잦거든? 이거 태스크 하나 끝날때마다 하고있는 느낌인데... 이게 전체 처리속도를 엄청 잡아먹고있는건 아닌가 싶어." 이어서 정한 것: "prepare - implement 까지는 구현하고, gate, review 등은 대기시키자. 기본적으로는 goal review가 끝나고 엔진 리빌드 하게 하고." / "goal done 이 기준인게 맞아." / "후속 태스크에 사용해야 해서 즉시 교체해야 된다면 태스크에 직접 표시하게끔 하자." / 3분 상한은 "굳이 없어도 되겠는데".

측정(운영 `~/.theora/runtime/run.log`와 소스 프로젝트 DB, 2026-10-26 ~ 10-28 14시):

| 항목 | 값 |
|---|---|
| Task 병합 / `switch decided` | 133 / 146. 병합 하나에 교체 하나꼴이며 하루 약 50회 |
| 병합 → `switch pending`(빌드) | 중간값 11초, p90 20초 |
| 교체 결정 → 새 자식 첫 기록 | 약 2초 |
| `switch pending` → `switch decided` | 중간값 180초, p90 415초, 최대 1312초 |
| 대기로 보낸 시간 | 10-27: 162분(11%), 10-28: 14시간 중 190분(22%) |
| 상한 적용(`forced`) 교체 | 146 중 98 |
| 재시작 1분 안에 시작한 `prepare` | 124회 교체 중 51회. 새 attempt가 대기에 막혀 있었다 |
| 단계 평균 | prepare 4초, implement run 5.2분, capture 7초, gate 7.7분, review 82초 |
| 병합한 Goal 수 | 56개(병합 1회짜리 32개) |

빌드·재시작은 짧고, 처리량을 깎는 것은 대기 동안 새 attempt가 시작되지 않는 시간이다. 대기가 3분을 넘는 것은 대기 전에 시작한 gate가 끝나기를 기다리기 때문이고, 상한은 그 대기를 줄이지 못한다(상한 뒤에도 모든 attempt가 안전해야 한다).

결과:

1. 소스 프로젝트 엔진은 빌드 대상 변경이 있어도 **교체 시점 병합**이 있을 때만 빌드한다. 교체 시점 병합은 비교 arm이 아닌(`tasks.compare`가 빈) done Task의 `merged_commit` 가운데 판정 head의 조상이고 마지막 빌드 시도 revision의 조상이 아니며 그 revision과의 `BuildChanged`가 참인 것으로서, (a) 그 Task의 Goal이 done이거나 (b) 그 Task의 `switch_on_merge`가 참인 것이다. `merged_commit`에는 통합하지 않은 비교 후보도 적히므로, 통합 head에 들어간 commit인지를 git 조상 판정으로 함께 본다. `BuildChanged`는 그 Task가 기록한 통합 commit(병합 commit, 병합 없는 goal-review pass는 완료 때 `CompleteReviewedTask`가 적은 통합 head)까지의 tree 차이다. 그래서 Goal done 순간 통합 head에 들어와 있던 빌드 대상 변경은 다른 Goal의 중간 병합에서 왔어도 그 Goal done에서 빌드된다. 사용자 결정대로 Goal done이 교체 시점이기 때문이며 Task별 병합 범위를 따로 추적하지 않는다. 반대로 Goal done 순간에 빌드할 변경이 없었다면, 그 뒤 다른 Goal의 병합이 들어와도 그 완료는 교체 시점이 되지 않는다. 판정은 store·git과 마지막 빌드 시도 revision(재시작 뒤에는 자기 revision)만으로 다시 만들 수 있어 따로 기록할 상태가 없다. 빌드 시작·재시작 뒤 판정·교체 판정의 "처리 안 한 교체 시점 병합"은 모두 이 한 판정을 쓴다. goal-review pass처럼 head가 그대로인 Goal done도 판정 계기다. 빌드는 지금처럼 판정 head 전체를 빌드하므로 함께 들어간 다른 Goal의 중간 병합도 그때 반영된다.
2. 교체 시점이 아닌 빌드 대상 변경은 교체 판정의 "처리 안 한 빌드 대상 변경"에 들지 않는다. 진행 중인 Goal의 중간 병합은 교체를 막지 않는다.
3. 교체 대기(엔진 `switching`·호스트 `Pending()`) 중의 일은 한 규칙으로 나눈다.
   - **끊겨도 새 엔진이 이어 가는 일**은 대기 중에도 시작하며 교체를 막지 않는다. 열린 implement(지금의 `canSwitchAttempt` 조건)와 설계 턴(교체로 끊긴 턴은 `restartDesignChat`이 같은 대화로 잇는다)이다. 새 Task attempt는 prepare를 거쳐 implement까지 진행한다.
   - **끊기면 이어 가지 못하는 일**은 대기 중에 새로 시작하지 않고, 이미 시작한 것은 교체가 끝날 때까지 기다린다. Maestro·Goal review(`goal-review` Task 배정 포함)·retro·착륙 확인·심판·위키·사서 run, card sync, 그리고 implement가 아닌 단계로 들어가는 재진입 attempt다.
   - **빌드는 교체 자체의 일이다.** 대기 중에도 처리 안 한 교체 시점 병합이 있으면 지금처럼 새 head를 빌드하고 대기를 유지한다. 외부 후보 offer로 선 대기도 같다. 실패한 head는 지금처럼 마지막 시도로 세어 같은 head를 다시 빌드하지 않는다.
   - attempt 단계는 지금 규칙을 그대로 쓴다. 대기 중 끝난 implement는 capture를 열지 않고 `held`가 된다. 대기 전에 implement를 떠난 attempt는 capture→gate→review를 이어 가고, merge에 닿으면 대기 merge `held`, 실패하면 fix round implement(이어 가는 일)가 된다.
   - 교체가 반드시 일어나는 이유: 대기 중 새로 생길 수 있는 병합은 대기 전에 merge mutex를 얻은 merge뿐이고(대기 중 merge는 `held`), 새로 생길 수 있는 Goal done은 이미 돌던 Goal review의 완료뿐이다(새 Goal review는 시작하지 않는다). 그래서 교체 시점 병합과 그 빌드는 유한하다. 이어 가지 못하는 일도 새로 시작하지 않으니 줄어들기만 한다.
4. 3분 상한이 없다. 교체 결정 조건은 하나다. 모든 attempt가 안전하고(열린 implement 또는 `held`), 3의 이어 가지 못하는 일이 돌고 있지 않으며, 빌드 중이 아니고, 처리 안 한 교체 시점 병합이 없을 때다. 상한 판정·`forced`·deadline 예약과 run.state rebuild의 `deadline` 필드를 없앤다.
5. Task 정의에 선택 필드 `switch_on_merge`(bool, 생략은 false)가 있다. `checks`와 같은 경로로 등록·`goal show`·`goal update`·저장을 거친다. 설계자는 후속 Task가 이 Task가 바꾼 엔진 동작으로 실행되어야 할 때만 참으로 적는다. 기본 계약(`AGENTS.md`·`roles`)도 빌드 폴더에서 읽으므로(§15.4) 계약을 바꾼 Task의 후속이 새 계약으로 돌아야 할 때도 같다.
6. 재빌드가 켜진 소스 프로젝트에서 `switch_on_merge` Task를 선행으로 둔 Task는, 실행 중인 바이너리 revision이 그 선행의 `merged_commit`을 포함할 때까지 시작하지 않는다(dependency ready가 아니다). 빌드 중·빌드 실패·교체 대기·재시작 어느 경우에도 같은 판정이다. 빌드가 실패하면 후속은 그 병합을 포함한 다음 빌드가 성공해 교체될 때까지 기다린다.
7. 명시 `replace` 신호와 외부 후보 offer는 지금 계약 그대로다. 이 Goal은 그것을 빌드 요청으로 바꾸지 않는다.
8. 콘솔의 빌드 완료 알림은 시간을 약속하지 않는다. "빌드 완료. 3분 안에 재시작됩니다."를 "빌드 완료. 안전한 시점에 재시작됩니다."로 바꾸고 번역 표도 같이 바꾼다. 화면 모양은 [UI 디자인 표준](../../docs/core/ui-design-standard.md), 동작은 [UI/UX 원칙](../../docs/core/uiux-principles.md)을 따른다.

확인(착륙 뒤, 운영 세션 담당): 운영 부모 재시작 뒤 24시간 동안 `run.log`에서 `switch decided` 수가 그 사이 done이 된 소스 프로젝트 Goal 수와 `switch_on_merge` Task 병합 수의 합 이하이고, `rebuild wait cap reached` 줄이 없으며, `switch pending`과 `switch decided` 사이에 `prepare`·`implement` `stage started`가 있는지 본다. 위 표와 같은 방식으로 다시 재서 `.theora/evidence/goal-done-switch/`에 남긴다. 빌드 완료 알림은 [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)의 콘솔 화면 검수로 다음 교체 대기 때 실제 화면을 찍어 같은 폴더에 남긴다.

## 1. 부족한 것

1. `checkBuildHead`·`startBuild`(`core/engine/rebuild.go`)는 판정 head가 바뀌면 `BuildChanged`만 보고 빌드한다. 어느 병합이 Goal을 끝냈는지 보지 않고, head가 그대로인 Goal done에서는 다시 판정하지 않는다. Task `merged_commit`은 통합 병합만 뜻하지 않는다. 비교 arm은 병합 없이 `ReviewPassed`의 후보를 적는다(`taskEventTransition`).
2. `CanSwitch`·`checkRebuild`의 "처리 안 한 빌드 대상 변경 없음"은 `checkBuildHead`가 current인지로 본다. 결과 1만 넣으면 중간 병합이 늘 남아 교체가 되지 않는다.
3. `schedule`(`core/engine/scheduler.go`)은 대기 중 `startCardSync` 뒤 `startDesigner`만 하고 `admit`을 건너뛴다. 새 attempt가 없고 card sync는 대기 중에도 시작한다.
4. `readWorkersActive`가 설계 턴을 교체 차단으로 센다. 설계 턴은 대기 중에도 시작하므로 상한이 없으면 이어지는 턴이 교체를 끝없이 미룰 수 있다. 같은 원인(대기 중 시작하면서 교체를 막는 일)이 card sync에도 있다. 끊긴 설계 턴은 이미 `restartDesignChat`으로 이어지므로 막을 이유가 없다.
5. 재진입 attempt의 진입 단계는 `restart_stages.go`가 정한다. 대기 중 배정은 그 단계를 보지 않는다.
6. 상한이 엔진과 호스트에 흩어져 있다. 엔진 `rebuildWaitCap`·`rebuildCapReached`·`switchAttempts(forced)`·`CanSwitch(forced)`·`wakeInRun(rebuildWaitCap)`·`stateRebuild`의 deadline(`run_state.go`), 호스트 `hostReplace`의 3분 판정·`forcedChecked`·`deadline`·`deadlineState`(`engine_host_replace.go`), `engine_host.go`의 run.state rebuild deadline과 상한 판정 대기, `host_shutdown.go` `logCheck`의 `forced`.
7. Task 정의에 즉시 교체 표시가 없다. 같은 필드 목록을 가진 곳이 `graph.ParseGoalSpec`(`spec.go`)·`graph.Task`(`model.go`)·`parsePatchTasks`(`goal_patch.go`)·`schema.sql`·`Open` 열 보충 목록(`seq.go`)·`tasks.go`·`goal_update.go`·`goal show` 카드(`cmd/theora/goal_show.go`)·설계자 `draft` skill이다.
8. `dependencyReady`(`scheduler.go`)는 선행 Task가 done이면 후속을 ready로 본다. 실행 중 바이너리가 그 병합을 포함하는지 보지 않는다.
9. 같은 규칙을 적은 문서·화면이 코드 밖에도 있다. 대기 규칙·상한: DESIGN §4.5(Tick 순서의 card sync와 대기 중 designer만 시작), §15.2(`switch check` 로그의 `forced` 필드)·§15.3(wake 목록의 3분 상한)·§15.4·§15.5(활성 설계 job 집계와 교체 대기 유지)·§15.6(run.state rebuild 필드), §18.4(빌드 완료 안내의 3분 안 재시작 문구), §20.3(활성 설계 job이 교체를 막고 대기 상한 3분), TESTS.md `HostReplace`·`Rebuild` 줄, 콘솔 `restartToasts`(`18-toast.js`)의 "3분 안에 재시작" 문구와 그 `console_restart_test.mjs` 단언·`core/lang/*/detail.json` 번역. Goal done 교체·Task 필드: §4(dependency ready), §5·§5.1·§10.3(Task 필드·열), OPERATOR-BRIEF "엔진 Goal의 중간 상태", TESTS.md `GoalSpec` 줄.

## 2. 변경

### 2.1 `switch-wait-implement`

- 대기 중 `schedule`은 card sync와 보조 run(`startAncillary`)을 시작하지 않고, 설계 턴과 `admit`의 Task attempt 배정은 한다. `admit`은 대기 중 `goal-review` Task와 implement가 아닌 단계로 재진입하는 attempt를 배정하지 않는다.
- 교체 차단 판정에서 설계 턴을 뺀다. 교체는 설계 턴을 implement처럼 끊고, 새 엔진이 기존 재시작 경로로 잇는다.
- 상한 경로를 엔진·호스트에서 모두 지우고 교체 판정을 결과 4의 한 조건으로 둔다. 판정은 지금처럼 완료·첫 요청 사건과 tick·wake에서 한다.
- §15.4에 결과 3의 규칙과 교체가 반드시 일어나는 이유를 적고, §4.5·§15.2·§15.3·§15.5·§15.6·§18.4·§20.3의 같은 규칙을 함께 고친다.
- 콘솔 빌드 완료 알림 문구와 번역·단언을 결과 8대로 바꾼다.

### 2.2 `switch-at-goal-done`

- Task 필드 `switch_on_merge`를 §1-7의 모든 자리에 `checks`와 같은 방식으로 더한다.
- 교체 시점 병합 판정 함수 하나를 두고 빌드 시작·재시작 뒤 판정·`checkRebuild`·`CanSwitch`가 함께 쓴다. 판정은 결과 1대로 store의 done Task `merged_commit`·`compare`·Goal 상태·`switch_on_merge`를 읽고 판정 head와 마지막 빌드 시도 revision에 대한 git 조상 판정, 그 병합 commit까지의 `BuildChanged`를 본다. 재시작한 엔진은 자기 revision을 기준으로 같은 판정을 하므로 따로 기록할 상태가 없다. Goal이 done이 되는 순간에도 판정한다.
- `dependencyReady`는 결과 6을 적용한다. 바이너리 revision 포함 여부는 기존 git 조상 판정을 쓴다.
- 설계자 `draft` skill에 표시 기준 한 줄을 넣는다. OPERATOR-BRIEF의 중간 상태 규칙은 남긴다. 교체 head에는 다른 Goal의 중간 병합이 섞이고, 빠른 실패 복귀 대상인 직전 바이너리도 동작해야 하기 때문이다.

## 3. 하지 않는 것

- gate→review 같은 단계 사이에 새 held 지점을 만들지 않는다. 그 자리에는 재진입 지점이 없어 새 코드가 필요하고, 대기 전에 시작한 사슬은 merge의 held나 fix implement에서 끝난다.
- 교체를 건너 gate·review를 이어 달리게 하지 않는다. gate는 엔진 자식 프로세스라 교체가 끊는다.
- blocked로 멈춘 Goal의 중간 병합과 운영자의 main 직접 commit은 다음 교체 시점 병합 때 함께 빌드된다. 따로 빌드 요청 경로를 만들지 않는다.
- 교체 직후 `automatic rebuild failed: binary installation in progress`(10-25 이후 156회)는 이 Goal에서 다루지 않는다.
- 콘솔에 `switch_on_merge`와 그로 인한 후속 대기를 따로 표시하지 않는다.

## 4. Task

1. **`switch-wait-implement` — 교체 대기 중에도 새 구현을 시작한다** (~300) — 읽을 것: DESIGN §3, §4.3, §4.5, §15.2, §15.3, §15.4, §15.5, §15.6, §18.4, §20.3, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`와 이 설계 §0~3. Gaps: 2(교체 판정 쪽), 3, 4, 5, 6, 9(대기 규칙·상한 쪽). Completion-condition tests: `TestRebuild`에 대기 중 빈 slot에 새 attempt가 prepare→implement를 시작하고 끝나면 capture를 열지 않고 `held`가 되는 경우, 대기 중 `goal-review` 배정·Maestro·card sync·gate 단계 재진입을 시작하지 않는 경우, 대기 전에 시작한 capture가 gate·review를 이어 merge에서 `held`가 되는 경우, 설계 턴이 연달아 와도 attempt가 안전해지면 턴을 끊고 교체하며 새 엔진이 그 턴을 같은 대화로 잇는 경우, 3분이 지나도 Maestro가 돌면 교체하지 않고 끝나면 교체하는 경우, 빌드 H1 중에 다른 Task가 병합 H2를 넣으면 H1 성공 뒤 대기 중에 H2를 빌드하고 그 빌드가 끝난 뒤에만 교체하는 경우, 대기 중 H2 빌드가 실패하면 H1 바이너리로 교체하는 경우를 더한다. `TestHostReplace`에는 여러 프로젝트에서 상한 없이 마지막 차단 일이 끝나는 사건으로 교체가 결정되는 경우, 외부 후보 offer로 대기가 섰을 때 처리 안 한 소스 변경을 빌드한 뒤 교체하는 경우, run.state rebuild에 `deadline`이 없는 경우를 더한다. `TestUILifecycle/restartBrowser`의 ready 알림 단언을 새 문구로 바꾼다. Allowed paths: `core/engine/rebuild.go`, `core/engine/run_state.go`, `core/engine/scheduler.go`, `core/engine/compare.go`, `core/engine/retro_cards.go`, `core/engine/goal_review.go`, `core/engine/attempt.go`, `core/engine/restart`, `core/engine/designer`, `core/engine/types.go`, `core/engine/contract_rebuild`, `core/engine/contracts_test.go`, `cmd/theora/engine_host.go`, `cmd/theora/engine_host_replace`, `cmd/theora/host_shutdown.go`, `cmd/theora/console/console.js.d/18-toast.js`, `cmd/theora/console_restart_test.mjs`, `core/lang/`, `docs/core/design/04-execution.md`, `docs/core/design/15-engine.md`, `docs/core/design/18-console.md`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`, `core/policy/tests_test.go`. touches: `core/engine/rebuild.go`, `core/engine/run_state.go`, `core/engine/scheduler.go`, `cmd/theora/engine_host.go`, `cmd/theora/engine_host_replace.go`, `cmd/theora/host_shutdown.go`, `cmd/theora/console/console.js.d/18-toast.js`, `core/lang/en/detail.json`, `core/lang/ja/detail.json`, `core/lang/zh-Hans/detail.json`, `core/lang/zh-Hant/detail.json`, `docs/core/design/04-execution.md`, `docs/core/design/15-engine.md`, `docs/core/design/18-console.md`, `docs/core/design/20-design-chat.md`. checks: `go test ./core/engine -run ^TestRebuild$ -count=1`; `go test ./cmd/theora -run ^(TestHostReplace|TestUILifecycle)$ -count=1`. deps: none.

   brief — why: 교체 대기 중 새 attempt를 들이지 않고 3분 상한까지 기다려 하루 11~22%의 시간을 쉰다. what: 끊겨도 이어 가는 일(implement·설계 턴)은 대기 중에도 진행하고 이어 가지 못하는 일은 새로 시작하지 않으며, 상한 없이 안전해지는 순간 교체한다. how: 기존 held·canSwitchAttempt·restartDesignChat을 쓰고 schedule의 대기 분기와 상한 경로를 고친다.

2. **`switch-at-goal-done` — 엔진을 Goal 완료나 표시한 Task 병합 때 교체한다** (~300) — 읽을 것: DESIGN §3, §4, §5, §5.1, §10.3, §15.4와 이 설계 §0~3, `docs/core/OPERATOR-BRIEF.md`의 "엔진 Goal의 중간 상태". Gaps: 1, 2(빌드 판정 쪽), 7, 8, 9(§4·§5·§5.1·§10.3·§15.4·OPERATOR-BRIEF·TESTS.md). Completion-condition tests: `TestGoalSpec`에 `switch_on_merge`의 bool 수용·다른 형식 거부·생략값 false를 더한다. `TestGoalRegistration`·`TestGoalUpdate`에 저장·`GoalCard` 왕복·patch 변경과 열 없는 옛 DB의 보충을 더한다. `TestRebuild`에는 Goal이 아직 done이 아닌 중간 병합은 빌드하지 않고 교체를 막지도 않는 경우, 그 Goal이 done이 되면(head 그대로인 goal-review pass 포함) 판정 head를 빌드하는 경우, `switch_on_merge` Task 병합은 바로 빌드하는 경우, 재시작한 엔진이 자기 revision에 없는 done Goal의 병합을 찾아 빌드하는 경우, 문서만 바꾼 Goal D가 끝난 뒤 다른 Goal의 중간 병합 C가 들어오고 재시작해도 빌드하지 않고 교체를 막지도 않다가 C의 Goal이 done이 되면 빌드하는 경우, C가 먼저 들어온 뒤 D가 끝나거나 D의 병합 없는 goal-review pass가 C 뒤에 나면 D의 완료에서 C를 포함한 head를 빌드하는 경우, 끝난 비교 Goal의 arm 후보가 있어도 다른 Goal의 중간 병합은 빌드하지 않고 교체를 막지도 않으며 그 Goal이 done이 될 때 빌드하는 경우, `switch_on_merge` 선행의 후속이 빌드 중·빌드 실패·교체 대기 동안 시작하지 않고 그 병합을 포함한 바이너리로 교체된 뒤 시작하는 경우를 더한다. Allowed paths: `core/graph/spec.go`, `core/graph/model.go`, `core/graph/goal_patch.go`, `core/graph/contracts_test.go`, `core/graph/task_`, `core/store/schema.sql`, `core/store/seq.go`, `core/store/tasks.go`, `core/store/goal_update.go`, `core/store/contract_goal_registration_test.go`, `core/store/contract_goal_update_test.go`, `core/engine/rebuild.go`, `core/engine/scheduler.go`, `core/engine/types.go`, `core/engine/contract_rebuild`, `core/engine/contract_scheduling_test.go`, `core/engine/contracts_test.go`, `core/gitops/build.go`, `cmd/theora/command_git.go`, `cmd/theora/goal_show.go`, `cmd/theora/goal_show_contract_test.go`, `roles/designer/skills/draft.md`, `docs/core/design/04-execution.md`, `docs/core/design/05-storage.md`, `docs/core/design/10-cli.md`, `docs/core/design/15-engine.md`, `docs/core/OPERATOR-BRIEF.md`, `docs/core/TESTS.md`, `core/policy/tests_test.go`. touches: `core/graph/spec.go`, `core/graph/model.go`, `core/graph/goal_patch.go`, `core/store/schema.sql`, `core/store/seq.go`, `core/store/tasks.go`, `core/store/goal_update.go`, `core/engine/rebuild.go`, `core/engine/scheduler.go`, `cmd/theora/goal_show.go`, `roles/designer/skills/draft.md`, `docs/core/design/04-execution.md`, `docs/core/design/05-storage.md`, `docs/core/design/10-cli.md`, `docs/core/design/15-engine.md`, `docs/core/OPERATOR-BRIEF.md`. checks: `go test ./core/graph -run ^(TestGoalSpec|TestTaskChecks)$ -count=1`; `go test ./core/store -run ^(TestGoalRegistration|TestGoalUpdate)$ -count=1`; `go test ./core/engine -run ^TestRebuild$ -count=1`. deps: `switch-wait-implement`.

   brief — why: Theora Task 대부분이 빌드 경로를 건드려 병합마다 교체가 일어난다. what: Goal done이나 표시한 Task 병합 때만 빌드·교체하고, 표시한 Task의 후속은 그 병합을 포함한 엔진에서 시작한다. how: checks와 같은 Task 필드 경로, 기존 빌드 판정과 git 조상 판정, store의 Task merged_commit·Goal 상태로 교체 시점을 가린다.
