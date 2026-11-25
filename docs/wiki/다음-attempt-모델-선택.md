---
description: 소진 실패 뒤 다음 attempt의 구현자 모델 고르기(같은 모델 → 다음 모델 → 분할, ModelTurn, 모델 무관 실패 유지, 분할 뒤 첫 모델)와 attempt 안 중단 재개의 이어가기·새 대화 판정(run-turn)
---

# 다음 attempt 모델 선택

소진 실패로 재시도(`ChoiceRetry`)가 정해지면 첫 소진은 실패한 **같은** 모델(`Step=1`, `Keep=true`), 두 번째 소진은 실패한 모델의 **다음** 모델(`Step=2`, `Keep=false`)로 새 대화·새 worktree에서 시작하고, 세 번째 소진(`Step >= 2`)은 분할(`ChoiceSplit`)한다([[Task-생명주기]]). 이 페이지는 그 모델 선택이 어디서 정해지고 무엇이 저장되는지를 설명한다. 규칙 문장은 `docs/core/DESIGN.md` §4.1 소진 실패 줄에도 있다.

## 규칙

- **저장하는 것은 실패 위치와 단계·유지 여부뿐이다.** `store.ModelTurn`(`core/store/model_turn.go`)은 `SourceRun`·`Attempt`·`Generation`, 실패한 모델 `BasisProvider`·`BasisModel`, 단계 `Step`과 모델 유지 여부 `Keep`만 가진다. 사슬 사본·선택 번호·설정 판본·순환 표시·사유는 없다.
- **고르기는 run을 열 때마다 한다.** `turnRole(role, plan)`(`core/engine/model_turn.go`)은 순수 함수다. 그 run의 설정 snapshot에서 만든 `modelChain(role)`에서 실패 위치와 같은 provider·model 항목을 찾아, `Keep`이면 그 항목부터(사슬 마지막이어도 그 모델부터), 아니면 그 다음 항목(끝이면 처음)을 첫 대상으로 하고 나머지를 사슬 순서로 한 바퀴 돈 `Fallback`을 만든다. 실패 모델이 사슬에 없거나(설정에서 지워짐) 위치가 비었거나(실패 모델을 알 수 없음) `Keep`이 아닌데 다음이 처음이면 `role`을 그대로 쓴다. 오류를 돌려주지 않고 대상 검증도 하지 않는다. 대상 검증은 설정 검증(`core/engine/settings.go`)이 맡는다.
- **설정을 고치면 다음 run부터 따른다.** `attemptRole`(`core/engine/compare.go`)은 비교가 아닌 구현자일 때 `attemptState.runTurn`이 모델을 정했으면(`hasModel`) 그 결정(`turnRole(agentModel(s, "implementer"), a.runTurn.turn)`)을, 아니고 `attemptState.modelTurn`이 있으면 `turnRole(agentModel(s, "implementer"), *a.modelTurn)`을 쓴다. `runTurn`은 아래 "같은 attempt 안 중단 재개" 절의 결정이다. `s`는 그 run이 열릴 때의 설정이므로 열린 run은 시작 snapshot으로 끝나고([[설정#저장과 적용]]) 같은 attempt의 다음 run(fix round, 중단·엔진 재시작 뒤 재진입)은 그때의 설정 사슬을 읽는다. 계획의 대상이 거절되어도 설정을 고치면 그 attempt가 같은 대상을 되풀이하지 않는다.
- **`model_start` note와 같은 대상.** `recordModelStart`도 `attemptRole`을 거치므로 note의 첫 대상이 실제 요청의 첫 대상과 같다. 이 note는 다음에 실패 위치를 찾는 단서로도 쓰인다.
- **분할 뒤 실행 구간에는 쓰이지 않는다.** 분할은 attempt 번호를 바꾸지 않는다(`AttemptSplit`은 running→pending, attempt 유지). 그런데 실행 기록·base·질문은 이미 분할 경계로 앞 구간과 갈라지므로 model turn도 같은 경계를 따른다. `Store.ModelTurn`은 현재 실행 생애(마지막 `reopen` 운영 행동 뒤)에서 그 attempt에 적용된 분할(`attempt_advice.applied_verdict='split'`인 최상위 run)이 있으면 계획 없음을 돌려준다. 그래서 선행이 착륙한 뒤 재개한 원 Task는 그때 설정 사슬의 첫 모델로 prepare부터 시작하고(`loadModelTurn`이 `nil`, `returnAttempt`의 `step`도 0), 그 구간이 소진되면 처음처럼 같은 모델 재시도 → 다음 모델 재시도 → 분할을 따른다. 분할마다 재시도가 다시 생기는 것이 비용이다. 설계가 이 비용을 받아들인 이유는 앞 구간의 재시도 모델로 분할만 되풀이한 사례(T-1663: 같은 attempt 5에서 분할 네 번, 내내 같은 모델)다. 분할 때 attempt 번호를 올리는 방식은 worktree·질문·답 대기·reopen 경계를 모두 옮겨야 해서 택하지 않았다.
- **바뀌지 않는 것.** 비교 실험 Task는 `attemptRole`이 고정 메타(`compare.Role`)를 쓰므로 위치가 쓰이지 않고 항상 재시도한다. 소진 판정, 실행 중 선행 추가(`add_deps`)의 다음 attempt 규칙도 그대로다.

## 모델과 무관한 실패는 순서를 넘기지 않는다

다음 attempt가 다른 모델로 넘어가는 것은 이전 모델이 실제로 실패했을 때뿐이다. 사슬의 어느 모델로 시작해도 같은 결과가 나는 실패는 모델 탓이 아니므로 다음 attempt가 같은 시작 모델을 유지한다. 계기는 사슬 최소 창 기준 사전 크기 검사(`context_overflow`, 모델 호출 0회)로 끝난 goal-review가 계획 모델을 기준 삼아 다음 모델부터 시작해 쓸 수 있는 모델을 건너뛴 사례다.

- **판정은 한 함수.** `modelIndependentFailure(source, last, sentRequest)`(`core/engine/model_turn.go`)가 `modelTurnBasis`에서 기준을 정하기 전에 호출된다. 새 실패 종류·설정 키·schema는 없고 이미 기록된 값만 쓴다.
  - source run이 없으면 거짓이다.
  - `graph.ConsumesAttempt(source.Failure)`가 거짓이면(예: 운영자 정지·`interrupted`) 참이다.
  - 실패가 `context_overflow`가 아니면 거짓이다(응답 뒤 gate 실패 등은 정상 단계 규칙을 따른다).
  - `context_overflow`면 source의 결과가 Goal review 사전 검사 오류(`isGoalSpecSizeResult`, `core/engine/goal_review_index.go`: `Goal review request (` 접두와 `) exceeds compaction low-water` 접미)이거나, source가 마지막 prepare·implement run이면서 `readTurnBasis`가 본 요청 없음(`sentRequest` 거짓)을 돌려주면 참이다. `checkGoalSpecSize`는 `specMinContextTokens`로 사슬 최소 창을 기준으로 하므로 어느 모델로 바꿔도 같다.
- **유지는 `keepTurnBasis`.** 참이면 앞 turn(`attemptState.modelTurn`)의 `Basis`·`Keep`을 복사하고 `Step`은 `+1`한다. 이전 attempt가 첫 구간이었다면(`modelTurn == nil`) 빈 위치(`Step=1`, `Keep=true`)라 설정 사슬의 첫 모델을 유지하고, 이미 `Step=1`(`Keep=true`)이나 `Step=2`(`Keep=false`)로 시작한 attempt였다면 그 시작 순서를 유지하면서 단계만 올라가 다음 소진에서 분할이 제때 온다. 마지막 prepare·implement run이 없을 때(`last.ID == 0`)도 같은 판정을 거친다.
- **여전히 단계를 따르는 실패.** 본 요청을 보낸 뒤의 실패, 응답 없이 끝났어도 `internal_error`처럼 모델 고유의 준비·창 문제일 수 있는 실패(`before send` 사례)는 `modelIndependentFailure`가 거짓이라 정상 단계 규칙(`Step=1`은 같은 모델 유지, `Step=2` 이상은 다음 모델 전환)을 따른다. 사슬 안 한도 건너뛰기(account_switch)와 그 기록, 사전 검사 범위, 모델 순서 설정은 이 규칙이 다루지 않는다.
- **추가 조회 없음.** 판정은 이미 읽는 `Runs`·`Events` 결과만 쓴다.

## 호출 경로

1. 재시도 선택: `returnAttempt`(`core/engine/attempt_return.go`)가 `loadModelTurn`으로 저장된 turn의 `Step`(없으면 0)을 읽어 `ChooseFailure(run.Failure, step, compare)`에 넘긴다. `step`이 0·1이면 재시도(`ChoiceRetry`), 2 이상이면 분할(`ChoiceSplit`)이다. 재시도나 분할 실패 fallback이면 `retryAttempt`가 `nextModelTurn`으로 위치를 만들고 `Store.ApplyAttemptContinue`로 적용한다.
2. 실패 위치와 단계 계산: `nextModelTurn`은 `Step`을 앞 turn의 `Step+1`(없으면 1), `Keep`을 `Step == 1`로 둔 뒤 `modelTurnBasis`로 source run 이하에서 **마지막** 최상위 prepare·implement run 하나를 고르고, `readTurnBasis`가 그 run의 이벤트만 읽는다. 갱신·checkpoint 요청이 아닌 그 run의 마지막 본 응답의 provider·model이 있으면 그것, 없으면 그 run의 `model_start` note의 계획 모델, 둘 다 없으면 빈 위치다. 앞 run의 응답은 쓰지 않는다. 실패한 run이 본 응답 전에 `compaction_failed`로 끝났다면 그 run의 `model_start` 모델이 위치다. 구현자 설정이 비어 있으면 "model turn requires implementer setup"으로 실패한다. 단, 위 "모델과 무관한 실패"에 해당하면 앞 turn의 `Basis`·`Keep`을 복사한다.
3. 기록: `RecordModelTurnTx`가 continue 트랜잭션 안에서 source run의 events note(`model_turn`)로 쓴다. `modelTurnOwner`가 source가 실패한 최상위 run이고, 다음 attempt이며, 현재 실행 선택·generation이 맞는지 확인한다. `checkModelTurn`은 source·다음 attempt·generation만 검사하고 빈 위치도 받는다. 같은 source에 다른 내용을 쓰려 하면 거절한다. 받은편지함 알림은 같은 source run의 `model_turn.keep`을 읽어 `Keep`이면 같은 모델 재시도, 아니면 다음 모델 재시도 문구를 고른다(`core/store/design_notices.go`, `cmd/theora/cycle_notice.go`).
4. 읽기: `loadModelTurn`이 attempt마다 한 번 `Store.ModelTurn`을 읽고(위 분할 규칙으로 없을 수 있다), source run이 이전 attempt의 run 목록에 있을 때만 위치를 `attemptState.modelTurn`에 둔다. 닫힘 취소 뒤 옛 계획을 쓰지 않는 계보 확인이다. `Step`이 없는 옛 note는 `Step=2, Keep=false`로 읽어 다음 소진에서 분할되게 한다. `prepare`·`implement`를 여는 `modelTurnSettings`가 이를 부른다.

## 왜 이 경계인가

이전에는 계획이 continue 때의 사슬 전체와 선택 번호를 얼려 두어 attempt 동안 설정 변경이 반영되지 않았다. 설정에 없는 정보는 진행 위치(어디서 실패했는지)와 단계·유지 여부뿐이므로 그것만 저장하고 나머지는 실행 때마다 현재 설정에서 읽는다. 그래야 DESIGN §11의 "설정은 다음 run부터 적용"과 맞고, 사본을 따로 검증할 필요도 없다.

저장 위치는 그대로 events note다. schema·`user_version`은 바뀌지 않았고, `Step`이 없는 옛 note는 `loadModelTurn` 한 줄에서 `Step=2, Keep=false`로 읽으며 알림 질의도 `COALESCE(..., 0)`으로 처리하므로 기존 기록을 따로 변환하지 않는다. 계획을 note에서 별도 표로 옮기는 일, 비교 arm과 열린 run snapshot 규칙의 변경은 이 규칙의 범위 밖이다.

## 같은 attempt 안 중단 재개 (run-turn)

attempt를 소비하지 않는 중단(provider 장애, 사용자 stop, 답 대기, 재빌드 교체, 엔진 재시작, `provider_rejected`)이나 성공한 implement 뒤 재시작에서는 job의 첫 `openStage("implement")`가 한 번(`turnJudged`) `Store.ImplementRunTurns`(`core/store/run_turn.go`)로 그 attempt의 root implement run을 읽고, 마지막 성공 `prepare` 뒤 구간에서 이어가기·새 대화·모델 전환을 판정한다(`prepareRunTurn`, `core/engine/model_turn.go`).

- **진전과 streak.** `implement()`는 move가 끝난 뒤 `e.agent` 직전에 `treeHead` + `SubmitTree`로 `run_tree {start_tree}` note를 남기고, job의 첫 implement에서 HEAD와 다른 파일이 있으면 `ResumeNote` 끝에 `# Files differing from HEAD` 절을 붙인다(`core/engine/stages.go`). provider 장애 뒤 재개는 `runTree`로 현재 tree를 구해 구간의 직전 `start_tree`와 다르면 진전(`workChanged`)으로 본다. 진전이 있으면 같은 모델로 대화를 이어가고(`continue`, streak 0), 진전이 없으면 1회는 같은 모델 새 대화(`fresh`, streak 1), 2회는 설정 사슬의 다음 모델 새 대화(`next`, streak 0, 비교 arm은 모델 고정)로 연다.
- **비성능 중단과 예외.** 사용자 stop·답 대기·재빌드·엔진 재시작·`provider_rejected`는 진전과 무관하게 `continue`(streak 유지), 성공 뒤 재시작은 `continue`(streak 0)다. 맞지 않는 병합을 abort한 `merge_aborted` 뒤에는 `fresh`(직전 모델·streak 유지), 직전 모델이 현재 설정 사슬에 없으면 사슬 첫 모델 `fresh`(streak 0)다.
- **기록·복원·입력 반환.** `attemptRole`(`core/engine/compare.go`) 우선순위는 `compare > runTurn > modelTurn`이며, `recordModelStart`가 `model_start`와 `run_turn {entry, streak}`을 한 note로 남긴다. `continue`면 구간의 요청 있는 마지막 run(요청 없는 `fresh|next`에서 멈춤)의 `Events`에서 `conversationFromEvents`로 대화를 되살리고, 같은 round면 `RoundInPrior=true`로 `RoundMessage` 중복을 막고 `ResumeNote`만 붙인다. 새 대화(`fresh|next`)면 `recordModelStart` 뒤 `ReleaseTaskInputs`로 앞 대화 run들의 Task 입력을 반환한다.
- **기록 없는 끝 run과 job 안 다음 round.** 구간 끝에 `StartRun`과 `run_turn` note 사이에 끊겨 모델·요청·tree·note가 하나도 없는 interrupted run은 판정에서 뺀다(`sectionRunTurns`·`unrecordedRunTurn`). 그래서 다음 run이 그 앞 대화를 잇고 입력을 다시 반환하지 않는다. 판정은 job당 한 번이며(`turnJudged`), 같은 job 안의 다음 round는 판정하지 않고 `a.conversation`이 있으면 `{continue, 0}`, capture 뒤 대화가 비었으면 `{fresh, 0}`으로 열며 `ResumeNote`·입력 반환이 없다. 구간에 implement가 없으면(새 attempt, tree 교체·분할 뒤 재준비) 판정 없이 `fresh`이고 모델은 위 model turn이 정한다.
- **소진 실패와의 관계.** 새 attempt는 소진 실패의 `ModelTurn`으로 시작하고, 그 attempt 안에서 `run-turn`이 바꾼 모델이 소진되면 다음 `ModelTurn`의 basis는 실제로 쓴 그 모델이 된다(모델 무관 실패 예외).

## 확인

`core/engine/model_turn_cause_test.go`의 `caseTurnCause`는 사슬 [a,b,c]에서 사전 검사 `context_overflow`(모델 호출 0회) 뒤 다음 attempt가 a부터인 사례, Step 1에서 사전 검사 `context_overflow`가 나면 모델을 유지하고 다음 소진에서 분할되는 사례, Step 2 응답 뒤 gate 실패면 b부터인 사례, 이미 회전된 attempt의 사전 검사 실패가 그 시작을 유지하는 사례, 검토자 사슬 사전 검사, 중단 실패, 추가 `runs`·`events` 조회가 없는 사례를 다룬다. `core/engine/model_turn_test.go`의 `TestModelTurn`(Step 1 유지·Step 2 전환·사슬 끝 Keep·단일·실패 모델 삭제·옛 note Step 없음 읽기·attempt 중 설정 변경 행, 비교 고정, 중단 뒤 재진입은 `core/engine/model_turn_entry_test.go`)과 `core/store/model_turn_test.go`가 이 규칙을 다룬다. 같은 attempt 안 중단 재개와 질의는 `core/engine/contract_run_turn_test.go`의 `TestRunTurn`과 `core/store/run_turn_test.go`의 `TestRunTurn`이 다룬다. 분할 직전 상태를 만드는 `splitRetryFixture`(`core/engine/attempt_return_split_check_test.go`)는 재시도 두 번(Step 1·2)을 거쳐 Attempt 3의 소진에서 분할로 들어가므로, 분할 뒤 선행 추가·중단·재개를 확인하는 테스트의 prepare Attempt 번호는 그만큼 올라간다(`core/engine/contract_prereq_stop_test.go`의 `prerequisiteFailureChoice`는 4). 이 번호 단언은 소진 단계 수가 바뀔 때 함께 고쳐야 한다. 분할 뒤 재개가 첫 모델로 시작하고 첫 소진이 재시도가 되는 경로는 `core/engine/contract_restart_test.go`가 다룬다. 알림 문구는 `core/store/design_notices_test.go`·`core/store/attempt_choice_test.go`·`cmd/theora/cycle_notice_test.go`가 다룬다.
