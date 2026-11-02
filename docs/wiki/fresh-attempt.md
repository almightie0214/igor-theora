---
description: 소모 실패의 source 검증과 검토자 판단, 한 번 적용·새 모델과 대화·분할·사람 답·재진입·닫힘 취소 경계를 설명한다
---

# 실패한 Task를 새 관점으로 이어가기

`docs/design/fresh-attempt.md`는 실패 횟수에 막힌 Task를 실제 실패 근거에 묶인 판단으로 이어 가도록 정했다. 현재 엔진은 소모 실패를 기록하고 읽기 전용 검토자 자식에게 `continue`·`split`·`human`을 판단하게 한다. 새 역할·worker·질문 큐를 만들지 않고 기존 결정·Task 입력·graph/store writer를 사용한다. 일반 attempt의 횟수 상한은 없지만 fix/conflict round·무진전·provider 대기·캐시 비용 등의 경계는 남는다. 전체 상태 흐름은 [[task-lifecycle]], 사람 질문은 [[task-question-chat]]을 본다.

## 실패 source와 판단

`core/engine/attempt.go`의 `fail`은 실패 stage의 실제 run을 기억하고 정상 tree에 대한 salvage와 run 종료를 마친 뒤 `failureChoice`(`core/engine/attempt_mode.go`)에 넘긴다. 기록 오류는 판단 성공으로 바꾸지 않는다. `graph.ConsumesAttempt`(`core/graph/transition.go`)의 공통 분류와 `attemptAdviceSource`(`core/engine/attempt_advice.go`)는 현재 Task·attempt에 속한 종료된 주 실행 실패, 게시 여부, 유효한 같은-attempt continuation을 함께 확인한다. source를 stage 이름의 닫힌 허용 목록으로 고르지 않는다. 예컨대 무변경 `empty_candidate`는 성공한 직전 implement가 아니라 실패한 capture run이 source다. 자식·보조 run, 다른 Task/attempt, 성공·미종료 run은 자격이 없다 (`core/store/attempt_advice.go`의 `AttemptExecutionRoot`).

`interrupted`, provider 장애, `conflict_unresolved`, 게시 여부 불명확과 사람 답 대기는 새 소모 판단이 아니다. gate/review의 남은 fix round와 유효한 충돌·병합 tree continuation도 같은 attempt를 잇는다. `rounds`는 gate/review 종료 결과에 당시 보통 round 수·한도·소모 여부인 `attempt_end`를 고정한다. `attemptAdviceRound`(`core/engine/attempt_advice_end.go`)는 오늘의 설정으로 재분류하지 않고 명시된 값의 정합성을 검사한다. 필드가 실제로 없을 때만 기존 source-bound 요청이나, 같은 blocked 사유·attempt와 마지막 주 실행 source가 일치하는 과거 소진 상태를 근거로 쓴다. 명시값이 모순되면 요청이 이미 있어도 오류다.

`RecordAttemptAdvice`는 source run을 기본키로 한 `attempt_advice` 행에 정의 hash·명령 세대를 고정하고 같은 요청을 재사용한다 (`core/store/attempt_advice.go`, 표 구조는 [[domain-tables]]). source·Task·attempt·round는 이 행이 가리키는 루트 run에서 나온다. 기존 attempt job이 자식의 취소와 합류를 소유하며 실패 기록의 30초 문맥으로 모델을 기다리지 않는다. `advisorSpec`/`advisorPacket`은 원래 Task와 실패 이력·결정 등을 읽기 전용으로 제공한다 (`core/engine/advisor_packet.go`). 실패 판단에 한해 `advisorOutput`은 source와 현재 실행·주 gate 소유를 확인한 뒤 gate 원문을 읽게 한다. 일반 결정·질문과 다른 Task/자식 출력의 격리는 유지한다 (`core/engine/advisor_output.go`). 자식 결과 저장이 거부될 때는 `finishAdvisor`와 `closeAdvisorError`가 오류와 사용량을 기록하며 열린 행의 종료를 시도한다 (`core/engine/advisor.go`, `core/engine/advisor_end.go`, `core/store/advisor_requests.go`).

## 선택의 확정과 적용

- **continue**: 검토자의 실제 `submit_advice` run과 call ID로 결정이 저장되고 Task 결정 Markdown을 완결한 뒤에만 적용한다. `ApplyAttemptContinue`는 source·결정·현재 정의/선택/attempt/세대를 검증하고 다음 attempt 전이, 모델 계획, 필요할 때 첫 순환과 `attempt_advice`의 `applied_decision`·`applied_verdict`·`applied_at`을 한 transaction에 쓴다 (`core/engine/attempt_return.go`, `core/store/attempt_choice.go`, `core/store/model_turn.go`). 같은 source의 적용 결과를 재사용하고 다른 결정과의 충돌은 거부한다. 결정 정본과 표시 관계는 [[implementation-decisions]], [[decision-view]]에 있다.
- **split**: `ApplyAttemptSplit`은 같은 실패와 확정 결정을 확인하고 원 Task의 기존 사양에 통합 의무를 덧붙인다. 작은 선행 Task와 edge, 원 Task의 pending 전이, 새 자식의 실행 선택, `attempt_advice`의 적용 열(`applied_verdict='split'`)이 한 transaction이다 (`core/engine/attempt_split.go`, `core/store/attempt_split.go`). `CheckAttemptSplit`(`core/store/attempt_choice_check.go`)은 제출 확정 전에 같은 writer를 rollback transaction으로 검사해 수정 가능한 사양 거부를 검토자에게 돌려주고 실제 저장·권한 오류는 숨기지 않는다. 적용할 때도 현재성을 다시 검사한다. 일반 Goal 갱신의 제약을 전역 완화하지 않으며 중복·순환·최종 검토 제한 및 비교 arm의 분할은 거부한다. 원 Task를 완료로 위장하지 않는다.
- **human**: 기존 질문 범주와 Task 대화를 사용한다. `returnAttempt`는 같은 질문의 답을 기다리고 기한 만료에는 `answer_wait`로 슬롯을 반환한다. 답이 오면 같은 실패의 후속 판단으로 연결하며 실제 다음 구현에도 입력을 전달한다. 질문 게시만으로 실행 선택을 켜지 않는다 ([[human-question-scope]], [[task-question-chat]]).

## 새 모델과 대화

`nextModelTurn`(`core/engine/model_turn.go`)은 continue 시점의 유효 구현 사슬에서 source attempt의 마지막 본 응답에 기록된 송신 provider/model 다음 항목을 고른다. fallback의 실제 송신 대상이 기준이며 `served` 표시·refresh·압축 응답은 기준이 아니다. 송신 전 실패는 `model_start`에 고정된 예정 대상을 쓰고, 기준이 없거나 사슬에서 사라졌으면 첫 항목부터 시작하되 순환으로 세지 않는다. 마지막에서 처음으로, 또는 단일 모델에서 자기 자신으로 가는 것은 순환이다. 선택 인덱스부터 회전한 사슬과 설정 판본은 저장해 같은 attempt에서 다시 계산하지 않는다. 사슬이 없으면 임의 모델로 대체하지 않는다 ([[providers-and-accounts]]).

확정 continue의 새 attempt는 round 1과 새 캐시 식별자로 시작하고 이전 Conversation/Prior·PriorTarget·continued_from·캐시 연속 원본을 전달하지 않는다. 실패 요약·findings·미전달 지시와 정상 tree의 이어받기 또는 salvage는 별개다. `bindTalk`(`core/engine/inherit_talk.go`)는 모델 계획이 있으면 옛 대화를 잇지 않고, `adoptTree`(`core/engine/inherit.go`)는 tree 이력을 따로 판정한다. 이상 tree는 자동 채택·삭제하지 않는다 ([[task-git-state]]). 같은 attempt의 fix round나 중단 재진입은 새 attempt와 구별한다. 비교 arm은 고정 base·모델 사슬·계약을 유지하면서 새 대화로 이어지고 일반 모델 회전·분할·순환 알림을 하지 않는다 ([[compare-ab]]).

첫 일반 모델 순환만 source run의 `model_cycle` note로 남는다. `RecordModelTurnTx`는 Task 전체의 기존 사건을 확인하므로 reopen이나 attempt 번호 초기화가 첫 사건을 지우지 않는다. `ModelCycleNotices`의 사건 seq 키를 `cmd/theora/cycle_notice.go`가 받은편지함 행(`consoleCycleInbox`)과 푸시 사건 키(`pushCycleNotices`)에 연결한다. 안내는 질문이나 승인이 아니며 숨김과 상태 전이는 별개다. 푸시는 본문 없는 신호라 서비스 수용이 기기 정확히 한 번 수신을 보장하지 않는다 ([[push-notifications]]).

## 재진입과 실행 권한

실패 판단 상태는 `attempt_advice` 표에 있고 예전의 전환 표식 `run_control.attempt_choices_active`와 `ActivateAttemptChoices` 호출은 `cleanup-store`에서 사라졌다. 저장된 요청은 일반 단계 복원보다 먼저 읽는다(`Store.PendingAttemptChoice`: 현재 실행의 루트 중 `attempt_advice` 행이 있고 아직 적용되지 않은 것). 미해결 요청이 둘 이상이면 오류다.

`attemptReturnEntry`(`core/engine/attempt_return.go`)는 reset·restart·admission에서 미해결 요청을 먼저 찾고, 활성 상태에서 source 종료와 요청 저장 사이에 끊긴 경우 실제 source를 다시 검증한다. 미확정은 같은 요청을 잇고, 확정 미적용은 같은 결정과 파일을 완결해 적용하며, 적용 완료는 저장된 결과를 쓴다. human 대기는 기존 질문과 기한을 재사용한다. 판독 오류를 자료 없음으로 취급하거나 일반 reset/구현으로 우회하지 않는다. 선택된 과거 소진 blocked는 `returnBlockedAttempts`와 `QueueAttemptAdvice`가 실제 source 확인 뒤 요청과 ready/pending 전이를 원자 저장한다 (`core/engine/attempt_choice.go`, `core/store/attempt_choice_entry.go`). 미선택·closed·질문·예산 막힘은 자동으로 풀지 않는다.

선택 해제·닫힘·정의 또는 명령 세대 변경 뒤 오래된 판단은 적용하지 않는다. 정지된 판단 job이 종료한 뒤 수거 전에 새 start가 들어오면 `choiceReturned`는 정상 interrupted를 일반 실패 전이로 처리하지 않고 source와 옛 세대를 보존한다. `choiceStart`는 새 세대에서 현재 권한을 다시 확인한다 (`core/engine/attempt_choice.go`, `core/engine/scheduler.go`). 실제 저장 오류는 정상 정지로 숨기지 않는다. 다른 독립 Task는 진행할 수 있다.

## 닫힘 취소와 실행 계보

공개 `theora task reopen <goal>/<task>`는 closed 사유의 blocked만 의존 상태에 따라 ready/pending, attempt 0으로 연다. `Store.Reopen`과 공통 전이 writer는 대상 선택 해제, 프로젝트와 대상 명령 세대 증가, 최근 run의 reopen note를 lifecycle과 한 transaction에 저장한다. run이 없으면 note만 생략한다 (`core/store/actions.go`, `core/store/tasks.go`, `core/store/execution.go`). 자동 시작·다른 Task 선택은 바꾸지 않으며 새 명시적 start가 필요하다. 공개 `task retry`는 없고 내부 `Retry`/`restart`도 closed나 미해결 소모 판단을 우회할 수 없다.

번호가 재사용되더라도 이전 실행의 질문·계획·대화·캐시가 현재 실행이 되지 않도록 `Store.Runs`의 명시 attempt 조회는 Task 전체의 최신 retry/reopen note와 prepare 경계를 적용한다 (`core/store/runs.go`). 전체 이력 조회는 보존해 정상 tree 판단에 쓴다. `humanExecutionSQL`도 같은 실행 계보를 경계로 삼는다 ([[human-question-scope]]).

## 확인 범위

`core/engine/contract_fresh_attempt_test.go`는 무변경 capture 실패의 실제 source, 세 선택, 새 요청의 모델·대화·캐시 및 분할 통합을 검사하도록 작성됐다. `core/engine/contract_reopen_task_test.go`는 선택·세대·이전 실행 격리를 다룬다. 이 위키 작업은 테스트를 실행하지 않았고 과거 바이너리나 실제 운영 기기에서의 동작도 직접 확인하지 않았다. 리뷰에서 드러난 경계는 [[review-lessons]]를 본다.
