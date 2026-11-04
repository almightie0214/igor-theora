---
description: Goal과 Task의 상태 전이, attempt 안의 prepare부터 merge까지의 단계, 실패 분류, 재시작 재개 규칙(resumeEntry), 우선순위를 빈자리 배정에만 쓰는 스케줄러와 교체 대기 중 배정을 설명한다
---

# Task 수명주기와 attempt 절차

정본은 `docs/core/design/04-execution.md`(§4)다. 코드 위치는 `core/graph/transition.go`(순수 전이), `core/store/actions.go`·`tasks.go`(적용), `core/engine/attempt.go`·`stages.go`·`round_stages.go`·`merge.go`(실행)이다.

## 상태와 전이

Task 상태는 `pending`(선행 미완료), `ready`, `running`, `done`(`merged_commit` 있음), `blocked`(`closed:` 사유뿐), `paused`(`user_stop`·`answer_wait`)다. 직접 바꾸지 않고 `graph.Next`가 사건(`DependenciesDone`, `AttemptStarted`, `AttemptContinued`, `AttemptSplit`, `AttemptFailed`, `AttemptMerged`, `Close`, `Reopen`, `UserStopped`, `ExecutionStarted`, `AnswerWaitExpired` 등)을 받아 결과 상태·attempt·reason·merged commit을 함께 돌려준다. `Retry`와 `Reset` 사건은 없다. store에는 별도 전이 계산이 없다. Goal 상태는 저장하지 않고 Task에서 계산한다(`model.go`의 `GoalStatus`).

- 최초 `AttemptStarted`만 attempt를 0에서 1로 만든다. 소진 실패는 `blocked`가 아니다: `AttemptFailed`는 소진 실패를 `exhausted_failure`로 거부하고, 소진 뒤에는 `graph.ChooseFailure`가 고른 재시도(`AttemptContinued`, attempt +1, running→ready)나 분할(`AttemptSplit`, 같은 attempt로 running→pending)만 쓴다 ([[fresh-attempt]]). 소진이 아닌 실패(`interrupted`, provider 장애, `conflict_unresolved`)는 `AttemptFailed`로 running→ready이며 attempt를 쓰지 않는다.
- 엔진이 만드는 `blocked`는 사용자 Close뿐이고 다시 여는 길은 `task reopen`(attempt 0, 미선택) 하나다. `Retry` 사건·`Store.Retry`·과거 blocked를 꺼내는 tick 작업과 공개 `task retry`는 없다. 공개 `Answer` 전이도 없으며 질문 답은 공통 입력으로 접수한다 ([[task-question-chat]]). `AnswerWaitExpired`는 답 기한이 지난 실행을 `paused`로 전이한다.
- 실행 선택(`start`/`stop`/`restart`)은 lifecycle과 별개다. `start`·`stop`은 선택만 저장하고 상태를 바꾸지 않는다(답 대기 정지는 예외). Task 범위 `restart`는 저장소에서 `start`와 같은 선택 쓰기이고 closed 대상은 거부된다 (`core/store/execution.go`, [[console-board-and-detail]]). 실행 의도는 저장된 선택 하나이고 엔진은 `readExecution`만 읽는다 ([[exec-control-selection]]).

## attempt 단계

각 단계 진입은 새 run을 연다. 같은 `(goal, task, attempt, round, stage)`에 여러 run이 있을 수 있어 식별자는 정수 `runs.id`다.

1. **prepare** — base는 `attemptHead`가 고르는 통합 head(upstream의 remote-tracking head)다. admission은 등록 설계가 main에 발행됐는지 기다리지 않는다. 설계 문서 발행 단계가 없고 Goal 카드의 설계가 packet에 직접 실린다. `prepare`(`inherit.go`)는 `history`→`freshTree`→`taskPacket`→`selectRelevant`뿐이다. `freshTree`는 이 Task의 이전 attempt 소유 tree와 출력을 `removePriorTrees`로 지우고 통합 head로 새 worktree를 만든다. 이전 attempt의 worktree를 물려받지 않으며 그 작업은 salvage patch가 packet의 `Previous attempt` 자료로 전달될 뿐이다 ([[fresh-attempt]]).
2. **implement** — implementer 루프. 성공하려면 `submit`이 필요하다. 구현 명령은 허용 목록·승인 없이 돌고 직접 위험한 Git 호출만 거부되며 출력이 없는 시간이 `tools.run_idle_timeout`을 넘으면 끝난다 ([[implementer-commands]]). 진행 중 Git 의도를 note로 기록하고 재생하는 저널은 없고, worktree 상태 확인은 재시작으로 열린 attempt를 다시 시작할 때 한 번 한다 ([[task-git-state]]). `delegate`로 같은 worktree의 독립 경로를 lane 1~4개에 맡길 수 있다(`lanes.go`). submit 때 직전 리뷰 지적에 `fixed`가 있으면 원인 판정(`cause_check.go`)이 한 번 돈다. 구현자는 `record_decision`으로 판단·경로 확장을 기록하고 계속하며(`.theora/decisions/<goal>/<task>.md`), `save_skill`/`save_tool`로 후보를 저장한다 ([[implementation-decisions]], [[agent-assets]]).
3. **capture** — 엔진이 worktree 변경을 add·commit해 candidate로 기록한다. 같은 capture 전에 후보 도구·스킬의 manifest(파일 경로·digest, 별도 사본 없이 저장된 후보 디렉터리를 가리킴)를 고정하고 그 digest를 capture·review 결과에 함께 남긴다([[agent-assets]]). main head가 움직였으면 `capture_sync`로 병합한다. 충돌은 충돌 round로 보낸다 (`capture_sync.go`, `conflict*.go`).
4. **review** — 새 대화의 reviewer를 부르기 전에 같은 review run 안에서 엔진이 **후보 전용 검사**(Task `checks`와 submit 2a의 base/candidate 회귀 검사)를 후보 worktree에서 먼저 돌린다(`reviewRound`·`runCandidateChecks`, `core/engine/round_stages.go`·`checks_stage.go`). gate 정의가 없어도 돈다. 하나라도 실패하면 reviewer 없이 그 review run이 `gate_failed`로 끝나고 출력(`a.gateOutput`)이 다음 round 메시지로 가므로 gate 실패와 같은 fix round 경로다. 통과하면 reviewer가 읽기 전용 도구로 `base..candidate`를 보고 `submit_review`하며, 검사 결과는 reviewer packet의 `Candidate checks:`로 전달된다. 지적은 같은 implementer 대화의 fix round로 이어지며 implementer는 지적마다 고치거나 근거와 함께 거절한다. 거절된 round에서는 프로젝트 gate가 돌지 않는다 ([[gate-reuse-and-task-checks]]).
5. **gate** — review PASS 뒤에만 base의 `theora.gate.json`으로 후보 tree를 검사한다(`roundGate`). 파일이 없을 때만 gate run 없이 지나가며 capture 결과에 `gate: "absent"`를 남긴다 ([[gate-and-quality-rules]]). 실패하면 `gate_failed`로 같은 fix round 경로를 탄다. 병합에는 review PASS와 gate 성공(또는 정의 부재)이 모두 필요하다.
6. **merge** — 엔진 전역 merge mutex 아래에서 head를 읽고 병합한다. head가 base와 같지 않으면 integration worktree에서 병합 tree gate를 다시 돌린다. 게시 전 `merge_validated{head,commit}` note를 쓰고, 게시 뒤 결과를 저장한 다음에만 Task를 done으로 전이한다. 경합이면 최대 4회 시도한다 ([[git-and-publishing]]). 후보 도구·스킬이 있으면 done 직전 `asset_request` note를 남기고, 홈 공용 게시는 done이 durable해진 뒤 tick/reset이 한다 ([[agent-assets]]).

비교 Task(`compare`)는 merge 대신 candidate를 `refs/theora-compare/<goal>/<task>`에 보존한다 ([[compare-ab]]).

## 실패 분류

실패 종류(`core/graph/model.go`): `no_submit`, `empty_candidate`, `gate_failed`, `review_rejected`, `merge_conflict`, `conflict_unresolved`, `merged_gate_failed`, `merge_raced`, `context_overflow`, `compaction_failed`, `no_progress`, `provider_unavailable`, `provider_rejected`, `tool_denied`, `interrupted`, `internal_error`.

- 실제 context 초과 `context_overflow`는 소모 실패다. `budget_exhausted`·`line_budget` 상수는 과거 기록을 위해 남지만 새 `AttemptFailed`에서 거부한다. attempt를 **소모하지 않는** 것은 `interrupted`, provider 장애, `conflict_unresolved`다. 사람 답 기한 만료는 `answer_wait` 사유의 일시정지로 다룬다. 과거 `needs_input`은 저장 이력에서 읽을 수 있지만 현행 실패 종류가 아니다 ([[task-question-chat]]).
- `provider_unavailable`은 새 run admission을 `provider_backoff` 동안 멈추고, `provider_rejected`는 로그인 수정 확인 전까지 멈춘다. 둘 다 메모리 상태이며 엔진 재시작 때 초기화된다. `provider_rejected`는 자격 거절(`ErrProviderRejected`)에만 붙는다. 자격이 아닌 요청 거부와 반복 `incomplete`는 `internal_error`로 끝나고 admission을 멈추지 않는다 ([[providers-and-accounts]]의 "거부의 두 종류").
- 중단(`interrupted`)이 아닌 실패는 `fail`이 worktree 변경을 patch로 `.theora/salvage/`에 남긴다(`salvage`, 파일 이름에 마지막 root run id를 붙여 뒤의 실패가 앞의 patch를 덮지 않는다). 다음 attempt의 prepare가 소유 tree를 지우고 새 worktree를 만들며 patch는 참고 자료다 ([[task-git-state]]).

## 재기동과 재개

별도 checkpoint 표를 두지 않는다. 재시작·사용자 stop 뒤 시작·provider 실패 뒤 시작에서 **열린 attempt는 capture부터 다시** 한다(round 1 capture 전이면 같은 worktree에서 새 대화 implement). 단계 중간 재개와 대화 복원은 없고 review(후보 전용 검사 포함)·gate는 다시 돈다. 정본은 DESIGN §4.2다.

- **엔진 시작.** `resetRunningTasks`(`core/engine/reset.go`)는 `RunningTasks`마다 `interruptOpenRuns`로 열린 run만 `interrupted`로 닫는다. Task는 `running`으로 두고 Reset 전이는 없다. admission은 job 없는 `running` Task를 후보로 받는다(`controlCandidates`).
- **재개 지점 하나.** `startTask`·`startReady`·`startPaused`가 `Engine.resume`을 부르고 `resume`은 `Store.Runs(ref, &attempt)` 한 번과 `Store.PendingAttemptChoice` 한 번을 `resumeEntry(task, runs, pendingChoice)`(`core/engine/restart.go`)에 넘긴다. 이 함수는 DB만 읽고 git·fetch를 하지 않는다. 첫 일치 규칙:

| 조건 | entry |
| --- | --- |
| attempt 0이거나 성공한 prepare run 없음, 또는 마지막 root run이 없음 | `""` → prepare |
| `pendingChoice != 0` | `attempt_choice` → 같은 source로 `returnAttempt` ([[fresh-attempt]]) |
| Task가 `Pending`·`Ready`이고 마지막 root가 소진 실패(분할 뒤) | `""` → prepare |
| 마지막 root run이 merge | `merge_confirm` |
| paused `answer_wait`로 시작(답 있음) | `implement` |
| 마지막 root의 round가 1이고 capture run이 없음 | `implement` |
| 그 밖 | `capture` |

- **상태 복원.** `a.round`·`a.base`·`a.candidate`는 마지막 root run의 열(`Round`·`BaseCommit`·`CandidateCommit`), `a.packetBase`는 prepare run, capture가 반복할 제출은 성공한 implement run의 결과(`resumeSubmit`)에서 오고 `historyBefore`·`taskPacket`이 packet을 다시 만든다. capture 중 main 동기화로 base가 바뀐 뒤 죽었으면 재개한 capture가 같은 동기화를 다시 해서 base를 맞춘다. 죽은 implement의 대화는 버리므로 그 run이 전달받은 Task 입력은 `Store.ReleaseTaskInputs`로 큐에 돌려놓는다(`attempt_choice` entry는 제외). 소비 표시 `delivered_run`을 되돌리는 이 한 함수만 입력 재전달을 맡고, 요청 경로에서 event를 훑는 판정은 두지 않는다.
- **merge 확인.** `merge_confirm`은 사용자 stop 경로가 쓰는 `stoppedPublication`(`core/engine/task_stop.go`)을 `confirmPublication`으로 부른다. merge mutex 아래 fetch한 head에 기록된 `merge_validated{H,N}`의 N이 포함되면 push된 것으로 보고 job이 `AttemptMerged`를 낸다(다시 push하지 않는다). 포함되지 않았거나 intent가 없으면 `capture`로 계속한다. 확인 fetch가 실패하면 job은 `Interrupted`로 끝나 다음 시작에서 같은 확인을 한다.
- **tree 확인.** git 일은 job 안에서 한다. entry가 있으면 `resumeStages`가 먼저 `resumeTree`로 소유 worktree를 한 번 판정한다 ([[task-git-state]]).
- **교체 대기와 안전 지점.** `switchCandidates`(`restart.go`)는 교체 대기 중 attempt 0 Task만 받는다. 열린 attempt는 교체 뒤 재개하면 되기 때문이다. `canSwitchAttempt`(`rebuild.go`)는 `held`이거나 답 대기이거나 열린 run이 implement일 때만 참이다. capture·review·gate·merge 중에는 교체하지 않는다(교체하면 그 단계를 다시 하므로 낭비). 바이너리 교체도 재개를 쓰므로 안전 경계에서만 일어난다 ([[engine-process]]).
- **사용자 stop.** 선택이 해제된 job 없는 `running` Task는 `stopIdleTasks`(`task_stop.go`)가 `RunningTasks`를 돌며 `stoppedResult`→`applyCompleted`로 paused 처리한다. 예전에는 메모리 `continued` 맵이 이 규칙의 실행 지점이었고 Task 행으로 판정을 옮긴 것이다 ([[review-lessons]]).

## 스케줄러

엔진은 시작 때 한 번, 이후 wake를 받을 때만 tick한다(`core/engine/scheduler.go`, 주기 타이머 없음). `max_parallel_tasks`가 동시 attempt 수를 제한하고, `touches`(동시 실행 배제 선언)의 경로 포함 관계로 겹치는 Task는 함께 돌지 않는다. 보조 역할 worker(retro·check·grade·wiki·curator 등)는 Task 슬롯 밖 background 칸에서 돈다 (`background_jobs.go`). 보고자(brief) worker는 없고 열려 있던 brief run을 reset이 닫을 뿐이다 ([[roles-and-agent-loop]]).

**wake 한 번의 그래프 읽기는 Goal·Task 수에 비례하지 않는다.** DESIGN §16이 wake의 쿼리 수가 Task·run 수에 비례하지 않을 것을 요구해서, 엔진의 `e.graph`(`scheduler.go`)는 `Store.Graph`(`core/store/tasks.go`) 한 호출이다. 예약 Goal(`reservedGoals`)을 뺀 모든 Task와 edge를 두 문장으로 읽고, 순서는 이전의 Goal별 읽기를 이어 붙인 것과 같다(Task는 `goal_id,id`, edge는 `goal_id,from_goal,from_task,to_task`). 실행 선택은 `readExecution`(`execution.go`)이 `Store.TaskSelections`(`core/store/execution_schema.go`) 한 문장으로 모든 Task의 선택·generation·`first_request_order`를 읽고, Goal review run id가 필요한 `Store.TaskExecution`은 시작 직전 재검사(`executionSelected`)처럼 Task 하나를 볼 때만 쓴다. `core/store/contract_execution_commands_test.go`의 `WakeReadsConstant`가 Goal 1개·Task 10개와 Goal 10개·Task 100개에서 `Graph`가 2문장, `TaskSelections`가 1문장을 쓰고 결과가 Goal별 읽기의 이어 붙임과 같음을 단언한다. 문장 수는 테스트 전용 연결 감싸개(`wrapWriterWait`가 돌려주는 `statements` 계수, `contract_writer_wait_test.go`)로 센다. 이 위키는 테스트를 실행하지 않았다.

### 우선순위는 빈자리 배정에만 쓴다

Goal 우선순위나 더 높은 순위 후보의 등장은 실행 중인 Task를 멈추지 않는다. 우선순위를 기존 점유를 회수할 권한으로 쓰면 시작·보류·재시작 규칙이 사용자 정지 경로 위에 한 벌 더 생기기 때문에 선점(자리 양보)을 없앴다. 정본은 DESIGN §4.5·§4.10·§15.5(`docs/core/design/04-execution.md`, `15-engine.md`)이고 설계는 `docs/design/no-preempt.md`다.

`core/engine/scheduler.go`의 `admit`는 한 번의 tick에서 다음 순서로 시작 대상을 정한다.

1. `dependencyReady`가 ready 후보를 구하고 `controlCandidates`(`run_control.go`)가 실제 점유와 정렬된 후보를 낸다. active 없는 process continued는 점유가 아니라 후보다. 정렬은 `control.orderExecution`(`execution.go`)이 맡아 Goal 순위·미완료 선행 순위, 같은 순위의 continued, 뒤쪽 사슬 길이, 최초 요청·등록 순서를 쓴다. 비교 Task는 프로젝트 Task 뒤에 둔다.
2. 빈자리 수는 `max(0, limit − len(occupied))`다. limit은 `Deps.Slots.Available()`가 있으면 그 값(프로젝트 합친 한도에서 남이 쥔 자리를 뺀 값), 없으면 프로젝트 `max_parallel_tasks`다. 종료 신호를 받은 worker도 합류·수거 전에는 점유다.
3. `admit`이 `graph.Startable(candidates, occupied, shared)`(실제 점유와 앞서 고른 후보의 touches만 기준)로 시작 목록을 고른다. 예전에 있던 "Goal 설계가 통합 head에 발행됐는지" 확인(`designOnMain`·`designSelection`)은 코드에 없다.
4. `startCandidates`(`compare.go`)가 그룹 단위로 시작한다. 비교 쌍은 `executionGroup`의 선택 generation 재검사를 거쳐 한꺼번에 시작하고, 공유 슬롯 `Take`/`Give`는 기존 소유자가 맡는다.

결과로 높은 순위 후보가 점유의 touches에 막혀도 아직 없는 자리를 예약하지 않아 실행 가능한 독립 후보가 빈자리를 쓴다. 병렬 수를 낮추면 도는 Task는 계속하고 점유가 자연 종료로 새 한도 아래로 줄 때까지 새 시작만 기다린다. gate 실패 뒤 fix implement도 우선 후보 때문에 끊기지 않는다. 선점 계산(`PriorityAdmission` 등)과 `control.groups`·`generation`, `job.started`, 선점 pause hook은 코드에서 사라졌다(`core/graph/priority.go`에는 `ChainLengths`와 `PriorityGroups`만 있다).

### 교체 대기 중의 배정

바이너리 교체 대기(`pendingSwitch()`)에서도 `schedule`은 끊겨도 새 엔진이 이어 가는 일만 시작한다. 판단 기준은 "교체로 끊기면 이어 가지 못하는가"이고, 이유는 대기 때문에 빈 슬롯이 놀아 처리량이 깎이는 것을 막으면서 교체가 영원히 미뤄지지 않게 하려는 것이다 (`docs/design/goal-done-switch.md`, 규칙 정본은 DESIGN §15.4 "교체 대기"). 교체 차단 조건과 상한 없는 결정은 [[engine-process]]에 있다.

- `schedule`은 대기 중 card sync(`startCardSync`)를 시작하지 않고 `admit`을 부른다. `admit`의 `startAncillary`는 retro·check·grade·wiki를 대기 중이면 시작하지 않는다. 설계 턴(`startDesigner`)은 더 이상 `schedule`이 아니라 `chatMu` 아래 채팅 루프(`tickChats`)가 시작하며 교체 대기 여부와 Task admission(`canStart`)에 묶이지 않는다 ([[chat-standby]]).
- `switchCandidates`(`core/engine/restart.go`)가 대기 중 후보에서 `goal-review` Task와 attempt가 이미 열린 Task를 뺀다(attempt 0만 통과). 이어 가는 `startTask`·`startReady`·`startPaused`는 `resume`의 entry가 implement가 아니면(`implementEntry`가 거짓) 대기 중 시작하지 않는다. 새 attempt는 빈 슬롯에서 prepare를 거쳐 implement까지 진행한다.
- 설계 턴은 교체를 막는 활성 job에 세지 않는다(교체 활성 조회에서 제외한다. designer는 `backgroundSlots`가 아니라 `chatMu` 아래 `e.designers`에 있다). 끊긴 턴은 새 엔진이 같은 대화로 잇는다.
- 대기 전에 시작한 attempt는 지금 규칙대로 capture→review→gate를 이어 가다 merge에서 `held`가 되거나 fix round implement로 간다. 단계 사이에 새 held 지점을 만들지 않았다 (설계의 "하지 않는 것").
- 의존 쪽 규칙: `dependencyReady`는 실행 선택과 선행 완료로 고른 후보에 `DependenciesDone`을 일으킨다. 실행 중 바이너리가 선행 병합을 포함하는지는 묻지 않는다. 예전의 `switch_on_merge` 선행 게이트(`switchDependencies`)는 지워졌다 ([[engine-process]]).

남아 있는 중단은 다른 이유의 것이다. 사용자 정지는 선택 해제 → 취소 → 합류·정리 → paused를 거치고(`core/engine/task_stop.go`), 시작하면 같은 attempt를 위 규칙으로 다시 시작한다(`execution.go`의 `startPaused`). provider 오류, 후보 검사·gate·검토 실패의 round 및 소진 실패 선택, 엔진 종료와 안전한 바이너리 교체도 별도 경계다. `openStage`(`attempt.go`)의 implement 진입 `Wake`는 교체 안전 판정을 위해 남았고 `stageMu`도 사용자 정지·교체와 함께 쓴다. 사람 답 대기 해제 뒤 우선권은 이 Goal의 범위 밖이다. 이 위키는 새 테스트(`TestTaskAdmission` 등)를 실행하지 않았다.

## Goal 사이

Goal review는 Task가 둘 이상인 Goal의 마지막 Task다(`goal_review.go`). 선행(edge)이 만드는 직렬도와 pending 선행 삭제는 [[deps-graph-width]]에 있다. Goal이 done이 되는 두 자리(마지막 Task 병합, Goal review pass)에서 엔진이 `wiki_request`와 조건부 `landing_check_request` note를 Goal당 한 번 남긴다 ([[project-wiki]], [[mcp-and-landing-check]]).
