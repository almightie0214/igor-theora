기준: origin/main `29903c190`. 줄 번호는 모두 이 커밋 기준이다(인벤토리 번호는 낡았다).
정본 결정: [decisions.md](decisions.md) B1·B2·B5·C2·A2·D7과 호환 금지 규칙, 그리고 2026-11-02 사용자 결정(실패 선택은 소진 횟수로 기계적: 재시도 → 분할, 판정·질문 없음, 단계마다 받은편지함 알림). 목표 문서: DESIGN §0, §4.1·§4.2, §9, §15, §16.
DESIGN §4.2는 이미 목표를 적었다("capture부터 다시", "대조 실패 → salvage + 새 worktree"). §4.1의 소진 실패 줄은 등록 전에 조율 세션이 다음으로 고친다: "소진 실패는 blocked가 아니다. 처음이면 다음 모델·새 대화·새 worktree로 다음 attempt, 그 재시도도 소진되면 작은 선행 Task로 분할(원 Task는 pending). 분할된 Task도 같은 규칙. 단계마다 받은편지함 알림을 남긴다."

## §0 결과

1. 소진 실패(`graph.ConsumesAttempt`, graph/transition.go:251-258)는 Task를 blocked로 만들지 않는다. `graph.ChooseFailure` 한 함수가 소진 횟수로 정한다: 이 attempt가 재시도가 아니면 다음 attempt(다음 모델·새 대화·새 worktree, salvage patch는 참고 자료), 재시도였으면 선행 Task로 분할(원 Task는 pending). 분할된 Task도 같은 규칙이다. 깊이·횟수 상한은 없다.
2. advisor 판정·사람 질문·답 대기로 실패를 처리하는 길이 없다. 분할 내용(자식 Task 사양)만 모델 하나(split 작성 run)가 쓴다.
3. 재시도·분할마다 받은편지함에 알림(질문 아님, 답 대기 없음)이 하나씩 생긴다. 기존 모델 순환 알림 경로를 그대로 쓴다.
4. 엔진이 만드는 blocked는 사용자 Close 하나다. Retry 이벤트·`Store.Retry`·과거 blocked를 다시 꺼내는 tick 작업이 없어지고, 다시 여는 길은 Reopen 하나다.
5. 재시작·사용자 stop 뒤 시작·provider 실패 뒤 시작에서 열린 attempt는 capture부터 다시 한다(round 1 capture 전이면 같은 worktree에서 새 대화 implement). 기록된 `merge_validated`는 확인 뒤 done이고 다시 push하지 않는다. worktree 대조 실패는 salvage patch + 새 worktree. Git 의도 저널은 남지 않는다.
6. 규모: engine·graph·store·cmd prod 약 −4,600줄, test 약 −5,100줄. tick마다 하던 전체 그래프 읽기 1회(returnBlockedAttempts)와 ready 후보마다의 run·events 읽기가 없어진다.

## §1 실패 선택 함수 (c6 `failure-chooser`)

### 1.1 함수

graph에 둔다. graph는 이미 실패 분류(`ConsumesAttempt`)와 전이 정책을 가진 순수 패키지다(graph/transition.go:53 "this package has no external effects").

```go
// core/graph/transition.go
type FailureChoice string

const (
	ChoiceNone  FailureChoice = ""         // 소진 실패가 아니다: AttemptFailed가 running→ready
	ChoiceRetry FailureChoice = "continue" // 다음 attempt: nextModelTurn의 다음 모델, 새 대화, 새 worktree
	ChoiceSplit FailureChoice = "split"    // 작은 선행 Task로 분할, 원 Task는 pending
)

// ChooseFailure is the only rule after an exhausted failure: retry first, split after a failed retry.
func ChooseFailure(failure Failure, retried, compare bool) FailureChoice
```

- `retried`: 지금 attempt가 이전 소진 실패의 재시도로 만들어졌는가. 새 자료를 만들지 않고 기존 model turn을 쓴다: 재시도는 `ApplyAttemptContinue`가 다음 attempt의 plan을 기록하고(store/attempt_choice.go:50-69), `loadModelTurn`(engine/model_turn.go:41-62)이 현재 실행(reopen 경계 안)의 plan만 `a.modelTurn`에 싣는다. 즉 `retried = a.modelTurn != nil`(chooser가 `loadModelTurn`을 먼저 부른다). 분할된 원 Task는 같은 attempt로 pending이 되므로(transition.go:191-192 `AttemptSplit` Running→Pending, attempt 유지) 자식이 끝난 뒤 다시 소진되면 또 분할한다. 자식 Task는 attempt 1부터라 재시도 → 분할을 다시 탄다.
- `compare`: compare arm은 분할할 수 없다(store/attempt_split.go:58-59 `split_compare`). 그래서 항상 재시도한다(지금 advisor 계약도 compare에 split을 금한다, roles/advisor/agent.md:35).
- `publication_unknown`은 항상 `Interrupted`와 함께 쓰인다(engine/attempt.go:150-155, merge.go:112-113, task_stop.go:154-160) → 소진 실패가 아니므로 입력이 아니다.

### 1.2 규칙 표

| 실패 | retried | compare | 선택 | 실행 |
| --- | --- | --- | --- | --- |
| `ConsumesAttempt` false(interrupted, provider_*, conflict_unresolved) | — | — | None | `AttemptFailed` → running→ready(transition.go:266-268) |
| 소진 | false | — | Retry | `nextModelTurn`(model_turn.go:65-102) + `ApplyAttemptContinue`. 알림 "`<task>: <failure> — 다음 모델로 다시 시도한다`" |
| 소진 | true | true | Retry | 같음 |
| 소진 | true | false | Split | split 작성 run 1회(§1.3) → `applyAttemptSplit`(engine/attempt_split.go:9-16). 알림 "`<task>: 재시도도 실패 — <n>개 Task로 나눴다`" |
| 소진, Split인데 split 작성 run이 실패 | true | false | Retry | 알림 "`<task>: 나누기 실패 — 다음 모델로 다시 시도한다`". 다음 소진 실패는 다시 Split을 고른다 |

마지막 행은 사용자 결정의 "엔진은 Task를 멈추지 않는다"에서 나온다. 작성 run이 실패했을 때 기다리거나 같은 run을 다시 돌리면 판정 대기와 같아지므로, 이미 있는 다음 단계(재시도)로 넘긴다. 이 행은 `ChooseFailure`가 아니라 실행 쪽 대체 경로다(입력이 아니라 작성 run의 결과이므로).

### 1.3 흐름

`fail`(attempt.go:473-505) → `failureChoice`(attempt_mode.go:8-33): `ctx` 취소면 Interrupted, `!ConsumesAttempt`면 그대로 반환. 아니면 `RecordAttemptAdvice`(source 고정) → `StartAttemptAdvice`(generation 갱신, 사람 질문 검사 :399-405 삭제) → `loadModelTurn` → `graph.ChooseFailure` →
- Retry: `nextModelTurn` → `ApplyAttemptContinue(ref, source, plan, at)`. 결정 기록이 없으므로 `decisionSeq` 인자와 `ModelTurn.DecisionSeq`(store/model_turn.go:17, engine/model_turn.go:75)를 지우고, `attempt_advice.applied_decision`은 split에서만 채운다(schema.sql:138-141 CHECK를 `(applied_verdict IS NULL) = (applied_at IS NULL) AND (applied_decision IS NULL) = (applied_verdict IS NOT 'split')`로). 적용 판정은 `applied_verdict IS NOT NULL`로 읽는다(attempt_advice.go:488-502). `attemptChoiceExecution`(attempt_choice.go:90)의 definition 대조는 advice 본문(`attemptAdviceBody`, attempt_advice.go:81-88)으로 한다.
- Split: 지금의 advisor 자식 run(`attemptAdviceRequest`, attempt_advice.go:30-68)을 split 전용으로 쓴다. 요청 종류 `failure`는 그대로 두고 제출 검사 `checkAttemptChoice`(attempt_advice.go:204-232)는 `split`만 받는다(continue·human 갈래 삭제). `CheckAttemptSplit`(attempt_choice_check.go:15)의 사전 검사와 결정 기록·`applyAttemptSplit`은 그대로다. advisor 계약 roles/advisor/agent.md:33-35·:43과 roles/advisor/tools.md:3의 failure 문단을 "split 작성만, 판정 없음"으로 줄인다.
- `fail`의 사전 검사 `graph.Next`(attempt.go:479-481)는 소진 실패가 아닐 때만 한다(소진 실패의 전이는 apply 작성기가 writer 잠금 아래 검증한다).

알림: 기존 모델 순환 알림(첫 순환 때 source run에 `model_cycle` note, store/model_turn.go:80-97 → `ModelCycleNotices` store/design_notices.go:11-48 → 받은편지함 cmd/theora/cycle_notice.go:15-28·push :31-41)을 실패 선택 알림으로 바꾼다. apply 트랜잭션(`writeAttemptContinue` attempt_choice.go:50-69, `writeAttemptSplit` attempt_split.go:132)이 source run에 `{"failure_choice":{"choice":"continue|split","failure":…,"tasks":n,"fallback":bool}}` note 하나를 쓰고, 같은 SQL·같은 inbox 행 종류가 그 note를 읽어 표의 문구(core/lang 카탈로그)를 낸다. 첫 순환 알림은 재시도 알림에 흡수되어 없어진다(`plan.Cycle` model_turn.go:94는 compare 검사 store/model_turn.go:128에만 남는다). 새 알림 경로는 만들지 않는다.

### 1.4 지우는 것 (현재 위치)

- **판정·질문**: engine `returnAttempt`의 verdict 읽기·`waitHumanAnswer`·`ContinueAttemptAdvice` 루프(attempt_return.go:90-119), `applyAttemptChoice`의 continue 결정 찾기(:151-185 → split 결정 찾기만), `choiceAuthority`(attempt_choice.go:52-98)의 human 결정 대조. store `ContinueAttemptAdvice`·`checkAttemptAnswer`·`attemptHumanAnswer`(attempt_advice.go:255-365), `attempt_advice.answer_input`(schema.sql:136, `AttemptAdvice.AnswerInput` attempt_advice.go:24), 실패 질문 대기 `failureHumanQuestionSQL`과 그 사용(store/answer_wait.go:19-29, human_question.go:119), `checkAttemptChoice`의 human·continue 갈래(attempt_advice.go:208-221). 구현자의 `wait_answer`·answer_wait(C1)는 남는다.
- **E04** `returnBlockedAttempts` attempt_choice.go:137-167 과 호출 scheduler.go:54-56. store `QueueAttemptAdvice` attempt_choice_entry.go:36-79(`attemptAdviceAdmission` :12-34는 Start가 쓰므로 남긴다).
- **E05** graph `AttemptAdviceRequested` transition.go:17, :62-63, `requestAttemptAdvice` :169-181.
- **E06** `attemptAdviceRecorded`·`attemptAdviceRound`·`pastBlockedRound` attempt_advice_end.go:35-88(`attemptEnd`·`attemptEndResult` :14-33은 남긴다), `attemptAdviceContinuation` attempt_advice.go:98-123. 판단 대상은 job 안에서만 정해진다(rounds는 소진일 때만 `fail`로 나온다, attempt.go:175-208).
- **E35** `failedAttempt`의 `ConsumesAttempt → Blocked`(transition.go:260-265): 소진 실패의 `AttemptFailed`는 `&EventError{"exhausted_failure"}`로 거부한다. store의 같은 판단 `checkAttemptTransition`의 `consuming` 갈래(store/tasks.go:352, :376-378).
- **재입장 제어(D7)** engine attempt_choice.go 전체(`attemptChoiceReadError`·`choiceEntryError` :16-27, `choiceCandidates` :29-50 + scheduler.go:112, `choiceAuthority`, `choiceReturned` :100-119 + scheduler.go:331-333, `choiceStart` :121-135 + scheduler.go:254-256). 선택 오류는 일반 worker 오류로 돌아가고(scheduler.go:334-341) Task는 running으로 남아 다음 시작에서 `PendingAttemptChoice`로 다시 고른다(§2.1 규칙 2). attemptState `choiceAdmission`·`choiceBlocked`(attempt.go:73), outcome `choice` 처리(scheduler.go:356-358). store `AttemptChoiceCurrent` attempt_choice.go:71-89, `LatestAttemptAdvice` attempt_advice.go:234-253, `AttemptChoiceApplied` :419-431. engine `attemptFailureSource` attempt_return.go:46-71. `attemptAdviceSource`(attempt_advice.go:70-96)는 "현재 attempt의 끝난 실패 root"만 확인한다.
- `attempt_ledger.go`는 손대지 않는다. 실패 판단이 아니라 retro·compare 보고용 attempt 묶기다(store/attempt_ledger.go:145-181, 사용처 cmd/theora/retro.go:107, console_compare_*.go).

### 1.5 blocked에서 나오는 길과 drop-task-retry

c6 뒤 소진 실패는 graph가 거부하므로 비-closed blocked를 만드는 코드가 없다. blocked는 `closeTask`(transition.go:142-152)뿐이고 `Reopen`으로 연다. 그래서 `Retry`(transition.go:21, :60, :154-167)는 대상이 없다 → drop-task-retry를 이 Goal의 두 번째 Task로 넣는다. 초안 [register/restart-pending-drop-task-retry.json](register/restart-pending-drop-task-retry.json)을 쓰되 다음을 고친다.
- deps: `drop-maestro-briefer`·`drop-budget-answer-reentry`(둘 다 착륙) → `failure-chooser`.
- 추가: store/tasks.go:329의 `{Kind: graph.Retry, …}` 행, :351 `retry` 갈래. cmd/theora/compare_contract_test.go:203의 `"action":"retry"` seed → `"reopen"`.
- 빠짐: attempt_return.go:47-51(c6이 지움). attempt_choice_human_test.go·attempt_choice_wait_test.go·restart.go:117-121은 앞 Task가 지웠으면 없다(공통 규칙대로 summary에 적고 넘어간다).

## §2 재시작 (c7 `restart-from-capture`)

### 2.1 재개 지점 하나

열린 attempt(`task.Attempt>0`, running·ready·paused)가 job 없이 시작될 때 쓰는 함수 하나로 바꾼다. 지금은 여기서 다섯 입구가 갈라진다: `readyEntry`(restart.go:19-27: attemptReturnEntry·pendingMerge·providerEntry), `restartAttempt`/`restartStages`(restart.go:109-160), `resetRunningTasks`의 choice·restart·Reset 갈래(reset.go:61-96), `startPaused`(execution.go:134-145).

```go
// core/engine/restart.go — DB만 읽는다(admission 경로에서 git·fetch 없음).
func resumeEntry(task graph.Task, runs []store.Run, pendingChoice int64) string
```

`runs`는 `Store.Runs(ctx, ref(task), &task.Attempt)` 한 번, `pendingChoice`는 `Store.PendingAttemptChoice`(store/attempt_advice.go:435). 규칙(위에서부터 첫 일치):

| # | 조건 | entry |
| --- | --- | --- |
| 1 | attempt 0 또는 성공한 prepare run 없음 | `""` → prepare |
| 2 | `pendingChoice != 0` | `attempt_choice` → 같은 source로 `failureChoice`(§1.3) |
| 3 | 마지막 root run이 merge | `merge_confirm` |
| 4 | paused `answer_wait`로 시작(답 있음, execution.go:146-151) | `implement` |
| 5 | 마지막 root run의 round가 1이고 capture run이 없음 | `implement` |
| 6 | 그 밖 | `capture` |

상태 복원은 run 행 열만 쓴다: `a.round`·`a.base`·`a.candidate` = 마지막 root run의 `Round`·`BaseCommit`·`CandidateCommit`, `a.packetBase` = prepare run의 `BaseCommit`, 그리고 `e.history`·`e.taskPacket`(지금 restartStages가 restart.go:135-147에서 하는 것과 같음). capture 중 main 동기화로 base가 바뀐 뒤 죽었으면 재개 capture가 같은 동기화를 다시 해서 base를 맞춘다(capture_sync.go:57-66). implement entry는 새 대화이고, 사람 답은 task_inputs로 packet에 전달된다(B12 task_inputs 전달 경로). round 2 이상 implement 중 죽으면 capture부터 하므로 gate·review가 다음 round의 피드백을 다시 만든다(지금처럼 과거 run에서 피드백을 재조립하지 않는다, restart.go:173-189 삭제).

git 일은 job 안에서 한다(`runAttempt`, attempt.go:134): `merge_confirm`은 §2.3, `capture`·`implement`는 §3의 tree 확인 뒤 `roundStages`. 그래서 admission(`switchCandidates`, scheduler 후보)은 git·fetch를 하지 않는다(§16).

### 2.2 시작 순서와 안전 지점(§15)

- 시작: `resetRunningTasks`(reset.go:61-96)는 `interruptOpenRuns`(restart.go:76-99, continued_from 보존 :83-93 삭제)만 하고 Task는 running으로 둔다. admission은 job이 없는 running Task를 받고(scheduler.go:239-240의 `e.continued[key] != nil` 조건 삭제), `startTask`(scheduler.go:244-266)·`startReady`(:268-289)·`startPaused`가 `e.continued`가 없으면 `resumeEntry`를 쓴다. Reset 이벤트는 생산자가 reset.go:91 하나였으므로 graph `Reset`(transition.go:20, :96-97, :189)과 store/tasks.go:329의 Reset 행을 함께 지운다.
- 교체 대기 중 admission(`switchCandidates`, restart.go:30-62)은 attempt 0인 Task만 받는다. 열린 attempt는 교체 뒤 재개하면 되고, 지금처럼 후보마다 readyEntry·restartAttempt를 매 tick 돌리지 않는다.
- 안전 지점 `canSwitchAttempt`(rebuild.go:198-222): `held || answerWaiting || (열린 run이 implement)`. round·`continuedFrom`·run events의 `model_request` 검사(:208-221)는 지운다 — 중간 재개가 없으니 implement가 대화를 재구성할 수 있는지 볼 이유가 없고, tick마다 run events 전체를 읽던 비용도 사라진다. capture·gate·review·merge 중에는 교체하지 않는다(교체하면 그 단계를 다시 하므로 낭비).

### 2.3 기록된 publication intent

`merge_confirm` entry는 사용자 stop 경로가 이미 쓰는 확인을 그대로 쓴다: `stoppedPublication`(task_stop.go:111-151) → `checkStoppedPublication`(:162-189)이 merge mutex 아래 fetch한 head에 `merge_validated{H,N}`의 N이 포함됐는지 보고, 포함이면 `recordStoppedPublication`(:191-207)으로 merge run에 결과를 남긴 뒤 job이 `AttemptMerged{N}`을 돌려준다(applyCompleted, scheduler.go:355-389가 check·asset 요청·done·정리). 포함되지 않았거나 intent가 없으면 entry `capture`로 계속한다(새 merge가 새 intent를 쓴 뒤 push). `publication_unknown`인데 intent가 없는 경우의 오류(task_stop.go:145-147)는 그대로 둔다 — `a.merged`는 push 성공 또는 이미 포함 확인 뒤에만 서므로(main_merge.go:20-58) 그 조합은 기록 손상이다. 확인 fetch가 실패하면 job은 Interrupted로 끝나 running→ready가 되고 다음 시작에서 같은 확인을 한다. 그래서 `pendingMerge`(main_merge.go:134-149)와 merge 중간 재개는 필요 없다.

### 2.4 지우는 것 (E31·E22)

- restart_order.go 전체(257줄). `continuedNote`(:11-27)만 designer_continue.go:181이 쓰므로 그 파일로 옮긴다.
- restart_runs.go 전체(303줄). `lastResponseTarget`(:293-303)은 attempt_advice.go:144가 쓰므로 attempt_advice.go로 옮긴다.
- restart_stages.go(180줄): `assetReviewPassed`(:156-177, round_stages.go:44)와 `integrationGate`(:178-180)만 round_stages.go로 옮기고 나머지 삭제.
- restart.go: `readyEntry` :19-27, `stageContinuation` :64-74, `restartAttempt`·`restartStages`·`restartLast`·`selectImplementEntry`·`restartText` :109-200. `checkRestartTree` :202-227은 §3의 확인으로 줄인다. conversation_events.go:13-14 `restartMessage`·`reviewRestartMessage`는 사용처가 없어지면 삭제.
- provider_entry.go 전체(29줄). conflict_entry.go의 재구성 `conflictStartsRound`·`mergedStartsRound`·`applyCaptureResult` :12-46(진행 중 경로 `captureConflictHead`·`adoptConflictCommit` :47-95는 conflict.go로 옮긴다).
- merge_continue.go: **E22** `mergedCandidatePassed` :63-69, `applyMergedNext` :91-116. `mergeContinue`(:31-42)는 roundCounts(conflict.go:54)가 쓰므로 남긴다.
- round_stages.go: `roundEntry`의 review entry :12-14와 `reviewEntry` :104-129. main_merge.go `pendingMerge` :134-149. budget.go `restartReady` :47-55. lanes.go `laneRestart` :286-332와 restart.go:159 호출.

## §3 salvage (c8 `git-journal-salvage`)

### 3.1 재개 때 tree 확인

`capture`·`implement` entry의 job 첫 동작으로 `checkRestartTree`(restart.go:202-227)를 다음으로 줄인다. git 호출은 열린 attempt 시작당 1회(`TaskState`, gitops/task_state.go:20)뿐이고 tick마다 하지 않는다.

| 상태 | 처리 |
| --- | --- |
| worktree 디렉터리·`.owner` branch·task branch가 맞고 진행 중 git 작업 없음 | 그대로 entry 실행 |
| 진행 중 작업이 merge뿐(capture 동기화·충돌 round 중 죽음) | salvage patch → `AbortMerge` → 마지막 root run의 base·candidate로 `capture`. 충돌 round 수는 run 행에서 센다(conflict.go:35-59) |
| 그 밖(디렉터리 없음, owner·branch 불일치, 다른 진행 중 작업) | 디렉터리가 있으면 salvage patch → `removeTaskTree`(reset.go:150, 소유 경로만) → 같은 attempt를 prepare부터(새 worktree) |

salvage는 기존 `salvage`(reset.go:456-469, `Git.Salvage`)를 쓴다. 파일 이름이 `<worktree>.patch` 하나라서 같은 attempt의 대조 실패 salvage를 뒤의 실패 salvage가 덮어쓴다 → 이름에 마지막 root run id를 붙인다(`<worktree>-r<run>.patch`). 경로는 그 run의 note(`writeNote`)와 경고 로그로 남긴다. 사용자 변경을 reset·clean하지 않는다는 §9는 그대로다(소유 worktree만 지우고, 지우기 전에 patch로 남긴다).

### 3.2 다음 attempt는 새 worktree

`prepare`(inherit.go:33-52)는 `history` → `freshTree` → `taskPacket` → `selectRelevant`만 한다(DESIGN §4.2 prepare: remote-tracking head를 base로 worktree를 만든다). 이전 attempt의 worktree를 이동·rename·merge로 물려받는 `adoptTree`(inherit.go:85-152)와 그 저널이 없어진다. 이전 attempt의 작업은 `fail`이 남긴 salvage patch(attempt.go:490-492, 결과의 `salvage_patch` :449)가 Previous attempt 자료로 packet에 들어간다(reset.go:494-556, implementer 계약 roles/implementer/agent.md:13 "A salvage patch is a hint"). `PreviousAttempt.InheritedWorktree`(core/agent/packet.go:47, :75-77)를 지운다.

### 3.3 지우는 것 (E30)

Task A `fresh-prepare`(물려받기와 source 저널):
- inherit.go: `inheritSkip`·`moveNote` :17-31, `adoptTree`~`treeHead`의 물려받기 함수 :85-587(`prepare`·`freshTree`·`attemptNotice`는 사용처를 보고 남김). inherit_move.go 전체(615줄; `writeNote` :596-603은 attempt.go로 옮긴다). inherit_talk.go 전체(44줄, E10). budget_conflict.go 전체(69줄).
- reset.go: `removePriorTrees`의 `changedTaskAttempts` 거름(:127-149 → 현재 attempt 밖의 소유 tree를 지우기만), `cleanAdoptSource`~`checkPrepareTree` :159-455.
- task_git.go source 판정 `markSourceChanged`~`matchesSourceAbort` :206-304. capture_sync.go source abort `cleanCaptureAbort`~`matchCapturedCommit` :312-541 중 `mergeCaptureHead`·`applySyncedCapture`(:401-414, capture 동기화 본체)는 남긴다. conflict.go:209-214 `recordSourceAbort` 호출.

Task B `drop-git-journal`(진행 중 git 의도 저널):
- task_git.go 나머지 저널(`taskGitState`·`captureIntent`·`recordCaptureIntent`·`validateCaptureEntry`·`readCaptureIntent`·`parseCaptureIntent`·`matchCaptureIntent`·`taskGitNotes`·`markTaskGit`·`verifyTaskGit`·`restartTaskGit`·`checkPriorTaskGit`·`beginTaskGit`·`initialTaskGit`·`conflictTaskOperations`·`pendingConflictMove`·`checkConflictMove`·`openTaskGit`·`recordTaskGit`, :13-24, :51-205, :305-603). `unchangedCapture`(:25-49)·`readSubmitTree`(:69-99)는 저널 밖 호출자가 있으면 남긴다.
- capture_sync.go: `captureSyncNote` 재생 `readCaptureSync` :17-43, `capture`의 `interruptedCaptureAbort`·`a.captureSync` 갈래(:46-51), `finishCaptureSync`의 `checkStoredTaskGit`·note 쓰기·`checkCaptureSyncState`(:70-79, 대신 `repo.WorktreeHead`), `checkStoredTaskGit`~`prepareTreeRecorded` :130-383.
- head_sync.go 의도·재생 `taskHeadIntent`~`openingHeadState` :18-249, `readHeadSync`·`applyHeadSync`·`checkHeadSync` :369-426, `syncOpeningImplement`의 `recordHeadIntent`·`gitExpected` 줄(:317-319, :328-332, :338). `inspectHead`·`headSyncText`·`candidatePassed` 계열(:263-299, :354-368, :427-512)은 진행 중 경로라 남긴다.
- sync_notes.go `captureSyncEntry`·`syncedImplementEntry` :24-65(남는 `conflictResult`·`continuedCaptureConflict` :11-23은 conflict.go로). `freshTree`의 `task_git_prepare` note·`verifyTaskGit`·`recordTaskGit`(inherit.go:73-83). attemptState `captureSync`·`headChecks`·`gitExpected`·`gitSubmitTree`·`gitChanged`(attempt.go:60-69)와 `fail`의 `gitChanged` 조건(attempt.go:484, :490).

## §4 c10 처리

이 Goal 안에서 삭제로 자연히 줄어드는 것만 넣는다.

| 항목 | 처리 | 근거 |
| --- | --- | --- |
| P04, P01 일부: tick마다 `returnBlockedAttempts`의 `e.graph()`와 blocked Task별 `TaskExecution`·`runsAfterRetry` | failure-chooser에서 삭제 | E04 삭제와 같은 줄 |
| P03: ready 후보마다 `choiceCandidates`→`attemptReturnEntry`(scheduler.go:112), 시작 때 `readyEntry` 3입구 | failure-chooser·restart-from-capture에서 삭제 | 재개는 `Runs(&attempt)` 1회 + `PendingAttemptChoice` 1회 |
| P02: `runsAfterRetry`의 run별 `Events()` N+1(budget.go:26-45) | drop-task-retry | 초안 그대로 |
| 안전 지점의 run events 전체 읽기(rebuild.go:211-220) | restart-from-capture | §2.2 |
| P01 나머지: `readExecution`의 Task별 `TaskExecution`(execution.go:38-41) | **Goal f** | 일괄 조회 store 함수가 새로 필요하다(삭제가 아님) |
| P06: head 미변경 tick의 `judgmentHead`·RemoteHead(rebuild.go:252-284) | **Goal f** | 건너뛰기 조건을 더하는 변경이고 이 Goal의 파일 밖 |
| P07: 위키 tick의 RemoteHead·`WikiHistory`·run별 `Events()`(wiki_publish.go, wiki.go) | **Goal f** | 이 Goal과 무관한 파일 |
| P08: Tick 안의 `mergedIssue`(scheduler.go:381, goal_issue.go:32) | **Goal f** | worker로 옮기는 구조 변경이라 순감소 Task가 아니다 |


## §5 Task 분할

공통 규칙은 [goals.md](goals.md) "공통 규칙"을 spec에 그대로 넣는다(줄 번호는 `29903c190` 기준). 같은 파일을 만지는 Task는 touches로 직렬이 되므로, 계약을 쓰지 않는 순서는 dep으로 두지 않는다. 추정은 ±30%. allowed에는 지운 경로로 상태를 심는 테스트 fixture를 처음부터 넣는다.

| id | 제목(≤40자) | deps(소비 계약) | 추정 prod / test |
| --- | --- | --- | --- |
| `failure-chooser` | 소진 실패를 재시도 뒤 분할로 고정한다 | 없음(b6b 착륙) | −750 / −1,500 |
| `drop-task-retry` | task retry를 지우고 attempt run 조회를 합친다 | failure-chooser: "graph가 blocked를 만드는 사건은 Close뿐"(§1.5) | −110 / −150 |
| `restart-from-capture` | 재시작한 attempt를 capture부터 다시 한다 | failure-chooser: 재개 규칙 2가 쓰는 `PendingAttemptChoice` → `failureChoice` 입구와 choice 재입장 제어 삭제(§1.4) | −1,000 / −1,100 |
| `fresh-prepare` | 다음 attempt를 새 worktree로 시작한다 | restart-from-capture: "재개는 run 행과 §3.1 tree 확인만 읽고 `restartTaskGit`·`pendingPrepareTree`·`captureSyncEntry`를 부르지 않는다" | −1,700 / −1,300 |
| `drop-git-journal` | Git 의도 저널과 그 재생을 지운다 | restart-from-capture: 위와 같은 계약 | −1,050 / −1,250 |

allowed·checks·spec 목록은 [register/goal-restart.json](register/goal-restart.json)에 있다. 테스트 처리 원칙: 지운 동작(판정·사람 질문·blocked·중간 재개·물려받기·저널)만 지키는 테스트는 지우고, 남는 동작(재시도의 다음 모델, 분할 적용, answer wait, 충돌·병합 round, capture 동기화)의 기대값은 바꾸지 않는다. 새 테스트는 순수 함수 표 두 개(`graph.ChooseFailure` 5행을 graph 계약 표에, `resumeEntry` 6행을 contract_restart_test.go를 대신하는 표로)뿐이다.
