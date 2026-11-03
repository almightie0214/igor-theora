---
description: 소진 실패 뒤 graph.ChooseFailure가 재시도(다음 모델·새 대화·새 worktree)와 분할을 소진 횟수로 고르는 구조, 적용·알림, 재시작 때의 재개, 분할 뒤 새 prepare, Reopen 경계를 설명한다
---

# 소진 실패의 재시도와 분할

설계는 `docs/design/fresh-attempt.md`가 검토자 판단(continue·split·human)으로 시작했고, `docs/design/cleanup-engine-restart.md`(Goal `cleanup-engine-restart`)가 이를 기계적 선택으로 줄였다. 지금 소진 실패는 Task를 `blocked`로 만들지 않고, 판정도 사람 질문도 없이 **횟수만으로** 다음 단계가 정해진다: 처음이면 재시도, 그 재시도도 소진되면 작은 선행 Task로 분할한다. 분할된 Task도 같은 규칙이고 깊이·횟수 상한은 없다. 엔진이 만드는 `blocked`는 사용자 Close 하나뿐이다 (정본 `docs/core/DESIGN.md` §4.1). 전체 상태 흐름은 [[task-lifecycle]], 재시작 재개는 [[task-lifecycle#재기동과 재개]]에 있다.

**이유.** 판정자(advisor)가 continue·split·human을 고르게 하면 실패마다 판정 대기·질문·재입장 제어(`returnBlockedAttempts`, `choiceCandidates` 등)가 따라붙고, tick마다 전체 그래프와 run을 다시 읽어야 했다. 사용자 결정(설계 §0)은 "엔진은 Task를 멈추지 않는다"이므로 대기 없이 이미 있는 다음 단계로 넘어가게 했다. 지운 것은 판정·사람 질문·답 대기로 실패를 처리하는 길(`ContinueAttemptAdvice`, 실패 질문 대기), 소진 실패의 `blocked` 전이, graph의 `AttemptAdviceRequested`·`Retry`·`Reset` 사건이다. 구현자 쪽 `wait_answer`·답 대기와 `ask_reviewer`는 남는다 ([[task-question-chat]]).

## 선택 규칙: `graph.ChooseFailure`

`core/graph/transition.go`의 `ChooseFailure(failure, retried, compare)`가 유일한 규칙이다. `graph`는 외부 효과가 없는 순수 패키지라 분류(`ConsumesAttempt`)와 선택을 함께 둔다.

| 실패 | retried | compare | 선택 |
| --- | --- | --- | --- |
| 소진 아님(`interrupted`, provider 장애, `conflict_unresolved`) | — | — | `ChoiceNone` → 일반 `AttemptFailed`로 running→ready |
| 소진 | false | — | `ChoiceRetry`(`"continue"`) |
| 소진 | true | true | `ChoiceRetry` (비교 arm은 분할할 수 없다) |
| 소진 | true | false | `ChoiceSplit`(`"split"`) |

- `retried`는 현재 attempt가 이전 소진 실패의 재시도로 만들어졌는가이고, 새 자료 없이 `a.modelTurn != nil`로 읽는다. 재시도가 다음 attempt의 모델 계획을 기록하고(`ApplyAttemptContinue`), `loadModelTurn`(`core/engine/model_turn.go`)이 현재 실행의 계획만 싣는다.
- `failedAttempt`는 소진 실패의 `AttemptFailed`를 `exhausted_failure`로 거부한다. 소진 실패는 오직 선택 writer(`ApplyAttemptContinue`·`ApplyAttemptSplit`)가 쓰는 전이로만 나간다. store의 `checkAttemptTransition`(`core/store/tasks.go`)은 반대편을 막는다: 아직 적용되지 않은 `attempt_advice` 요청이 있거나 마지막 root run이 선택 전의 소진 실패이면 `Running→Ready` 일반 전이를 거부해, 선택 없이 소진 source가 reset으로 지워지지 않게 한다.
- 소진 실패 판정은 `core/store/attempt_advice.go`의 `ExhaustedFailure(run)` 하나가 소유한다: 실패한 run이 소모 분류이고 `publication_unknown`이 아닐 때. store의 `attemptResetOwned`와 엔진의 재개 규칙(`exhaustedRoot`)이 이 정의를 쓴다. 게시 여부를 모르는 merge는 `Interrupted`로 나가 재시작 때 기록으로 확인하는 대상이지 소진이 아니다. `attemptAdviceSource`(store)는 같은 조건을 source 자격 검사에서 따로 확인한다.

## 흐름

`fail`(`core/engine/attempt.go`)이 salvage patch와 run 종료를 마치면 `failureChoice`(`attempt_mode.go`)에 넘긴다. 취소된 컨텍스트면 `Interrupted`, 소진이 아니면 그대로 반환하고, 소진이면 `a.choiceSource`에 실패 run을 고정하고 `returnAttempt`(`attempt_return.go`)를 부른다. `returnAttempt`는 다음을 순서대로 한다.

1. `answerExecution`으로 실행 선택이 켜져 있는지 확인한다(해제됐으면 `ErrTaskInputStopped`로 interrupted 처리).
2. `attemptAdviceSource`로 source가 현재 Task·attempt의 끝난 주 실행 실패인지 확인한다. 자식·보조 run, 다른 Task/attempt, 성공·미종료 run은 자격이 없다(`AttemptExecutionRoot`).
3. `RecordAttemptAdvice`가 source run을 기본키로 `attempt_advice` 행에 정의 hash·명령 세대를 고정하고, `StartAttemptAdvice`가 새 job의 세대로 갱신한다.
4. `loadModelTurn` 뒤 `graph.ChooseFailure`로 고른다.
   - **재시도**: `retryAttempt`가 `nextModelTurn`으로 계획을 세우고 `Store.ApplyAttemptContinue`를 부른다.
   - **분할**: `splitDecision`이 split 작성 자식 run(`attemptAdvice`→`attemptAdviceRequest`, 요청 종류 `failure`) 하나를 돌려 그 run이 기록한 결정을 찾고 `applyAttemptSplit`이 결정 파일을 완결한 뒤 `Store.ApplyAttemptSplit`을 부른다.
5. 분할 작성 run이 실패하면(취소·중지 제외) 같은 run을 다시 돌리거나 기다리지 않고 `retryAttempt(…, fallback=true)`로 이미 있는 다음 단계를 쓴다. 다음 소진 실패는 다시 분할을 고른다. 이 대체 경로는 `ChooseFailure`의 입력이 아니라 작성 run의 결과에 대한 실행 쪽 규칙이다.

적용 결과는 `choiceOutcome`으로 돌아온다. 이미 store transaction이 전이를 썼으므로 수거 쪽이 두 번째 전이를 적용하지 않는다.

### 분할 작성자

검토자(advisor) 계약은 `failure` 종류에서 **split 작성만** 맡는다(`roles/advisor/agent.md`). 제출은 verdict `split`, reason·instruction, `tasks`·`integration_spec`이다. 제출 검사(`checkAttemptChoice`)는 `split`만 받고 continue·human 갈래는 없다. 비교 arm의 분할은 `split_compare`로 거부된다(`core/store/attempt_split.go`). `CheckAttemptSplit`(`core/store/attempt_choice_check.go`)이 제출 전에 사양 거부를 같은 writer로 rollback 검사해 검토자에게 돌려준다. 분할 writer는 원 Task의 사양에 통합 의무를 덧붙이고 선행 Task와 edge, 원 Task의 `Running→Pending`(attempt 유지, `AttemptSplit`), 새 자식의 실행 선택, `attempt_advice`의 적용 열을 한 transaction에 쓴다.

## 적용과 알림

`attempt_advice`(`core/store/schema.sql`)는 `applied_verdict`(`continue`/`split`)와 `applied_at`이 함께 채워지고, `applied_decision`은 split일 때만 채워진다(CHECK). 재시도에는 결정 기록이 없고 `ModelTurn`에 결정 번호도 없다. 적용 판정은 `applied_verdict`가 있는지로 읽는다 (`attemptChoiceApplied`).

두 적용 transaction(`writeAttemptContinue`, `writeAttemptSplit`)은 source run에 `{"failure_choice":{choice, failure, tasks, fallback}}` note 하나를 같이 쓴다(`writeFailureChoice`, `core/store/attempt_choice.go`). `FailureChoiceNotices`(`core/store/design_notices.go`)가 이 note를 seq 순으로 읽고, 키 `failure-choice:<seq>`를 `cmd/theora/cycle_notice.go`의 `consoleCycleInbox`(받은편지함 행 종류 `failure_choice`)와 `pushCycleNotices`(푸시 사건 키)가 소비한다. 문구는 `choiceNoticeText`가 정하는 세 가지다.

- 재시도: "`<task>: <failure> — 다음 모델로 다시 시도한다`"
- 분할: "`<task>: 재시도도 실패 — <n>개 Task로 나눴다`"
- 분할 작성 실패 대체: "`<task>: 나누기 실패 — 다음 모델로 다시 시도한다`"

알림은 질문이 아니고 답 대기도 없다. 이전의 첫 모델 순환 전용 알림과 `model_cycle` note는 없어졌고, 모델 순환 여부(`plan.Cycle`)는 비교 검사(`core/store/model_turn.go`)에만 남는다. 푸시는 본문 없는 신호라 정확히 한 번 수신을 보장하지 않는다 ([[push-notifications]]). 인덱스는 `events_failure_choices`다 ([[task-batch-execution]]).

## 새 모델과 대화

`nextModelTurn`은 지금의 implementer 설정 사슬에서 source attempt의 마지막 본 응답(없으면 실행 전에 고정된 예정 대상) 다음 항목을 고른다. 기준이 없거나 사슬에서 사라졌으면 첫 항목부터이며 순환으로 세지 않는다. 마지막에서 처음으로, 또는 단일 모델에서 자기 자신으로 가는 것이 순환이다. 선택 인덱스부터 회전한 사슬과 설정 판본을 저장해 같은 attempt에서 다시 계산하지 않는다. 사슬이 없으면 임의 모델로 대체하지 않고 오류다 ([[providers-and-accounts]]). 비교 arm은 고정 base·모델 사슬·계약을 유지하며 `Reason`이 `compare`인 계획을 쓴다 ([[compare-ab]]).

새 attempt는 round 1과 새 캐시 식별자로 시작하고 이전 Conversation을 잇지 않는다. 이전 attempt의 작업은 `fail`이 남긴 salvage patch(결과 필드 `salvage_patch`)가 `history`→`readHistoryRun`을 거쳐 packet의 `Previous attempt` 자료로 들어갈 뿐이며(`core/engine/reset.go`) 구현자 계약상 힌트다. 이전 worktree를 물려받는 경로(`adoptTree`, 이동·merge 저널)는 없다: `prepare`(`core/engine/inherit.go`)는 `history`→`freshTree`→`taskPacket`→`selectRelevant`이고 `freshTree`가 `removePriorTrees`로 소유 tree를 지운 뒤 통합 head로 새 worktree를 만든다.

## 재시작과 선택의 이어가기

실패 선택이 끝나기 전에 엔진이 죽으면 Task는 `running`으로 남고 다음 시작에서 `resume`이 `Store.PendingAttemptChoice`(현재 실행의 루트 중 `attempt_advice` 행이 있고 `applied_verdict`가 없는 것, 둘 이상이면 오류)를 읽어 재개 단계 `attempt_choice`를 고른다. job은 같은 source로 `returnAttempt`를 다시 탄다(`runAttempt`의 `a.choiceSource != 0` 분기). 판독 오류는 호출자(`startTask`·`startReady`·`startPaused`)에 그대로 돌아가고 Reset 전이를 시도하지 않는다. 한 Task의 판독 오류가 엔진 초기화 전체를 막던 문제는 `resetRunningTasks`가 열린 run만 닫고 Task는 `running`으로 두게 되면서 구조상 사라졌다 ([[review-lessons]]).

**분할 뒤에는 새 prepare.** 분할은 원 Task를 같은 attempt로 `pending`에 둔다. 선행 Task가 끝나 `ready`가 되면 마지막 root run은 여전히 죽은 소진 실패다. `resumeEntry`는 Task가 `Pending`·`Ready`이고 마지막 root가 `exhaustedRoot`이면 `""`(prepare)를 돌려주어 새 worktree에서 round 1 implement로 통합 의무를 구현한다. 죽은 worktree에서 capture부터 재개하면 통합 의무가 구현되지 않은 채 다음 소진에서 분할만 되풀이하기 때문이다. `Running`·`Paused`는 기록된 단계를 유지해 아직 적용되지 않은 재시도·분할 선택을 job이 판정한다 (정본 DESIGN §4.2, `core/engine/restart.go`의 `resumeEntry`).

## 닫힘 취소와 실행 계보

공개 `theora task reopen <goal>/<task>`는 closed 사유의 blocked만 의존 상태에 따라 ready/pending, attempt 0으로 연다. `Store.Reopen`과 공통 전이 writer는 대상 선택 해제, 프로젝트와 대상 명령 세대 증가, 최근 run의 reopen note를 lifecycle과 한 transaction에 저장한다(`core/store/actions.go`, `tasks.go`, `execution.go`). 자동 시작·다른 Task 선택은 바꾸지 않으므로 새 명시적 start가 필요하다. 다시 여는 길은 Reopen 하나다: `Retry` 사건, `Store.Retry`, 과거 blocked를 꺼내는 tick 작업은 없다. 콘솔의 `restart` 요청은 저장소에서 `start`와 같은 선택 쓰기이고 closed 대상은 `ErrExecutionTargetEnded`로 거부된다 ([[console-board-and-detail]]).

번호가 재사용되더라도 이전 실행의 질문·계획·대화·캐시가 현재 실행이 되지 않도록 `Store.Runs`의 명시 attempt 조회는 Task 전체의 최신 reopen note와 prepare 경계를 적용한다(`core/store/runs.go`). `humanExecutionSQL`도 같은 실행 계보를 경계로 삼는다 ([[human-question-scope]]).

## 확인 범위

위 내용은 `core/graph/transition.go`, `core/engine/{attempt,attempt_mode,attempt_return,attempt_split,model_turn,restart}.go`, `core/store/{attempt_advice,attempt_choice,attempt_split,design_notices}.go`, `cmd/theora/cycle_notice.go`를 읽어 확인했다. 회귀는 `core/graph/contracts_test.go`의 `ChooseFailure` 표, `core/engine/contract_restart_test.go`의 `resumeEntry` 표와 `TestRestart`, `core/store/attempt_choice_test.go`, `cmd/theora/cycle_notice_test.go`에 있다. 이 위키 작업은 테스트를 실행하지 않았고 실제 운영 기기의 알림 수신은 확인하지 못했다. 리뷰에서 드러난 경계는 [[review-lessons]]를 본다.
