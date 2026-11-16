---
description: 소진 실패 뒤 다음 attempt의 구현자 모델을 저장된 계획이 아니라 run을 열 때의 설정 사슬에서 고르는 규칙과 저장하는 실패 위치(ModelTurn)의 범위
---

# 다음 attempt 모델 선택

소진 실패로 재시도(`ChoiceRetry`)가 정해지면 다음 attempt의 구현자는 실패한 모델의 **다음** 모델로 시작한다([[Task-생명주기]]). 이 페이지는 그 "다음"이 어디서 정해지고 무엇이 저장되는지를 설명한다. 규칙 문장은 `docs/core/DESIGN.md` §4.1 소진 실패 줄에도 있다.

## 규칙

- **저장하는 것은 실패 위치뿐이다.** `store.ModelTurn`(`core/store/model_turn.go`)은 `SourceRun`·`Attempt`·`Generation`과 실패한 모델 `BasisProvider`·`BasisModel`만 가진다. 사슬 사본·선택 번호·설정 판본·순환 표시·사유는 없다.
- **고르기는 run을 열 때마다 한다.** `turnRole(role, plan)`(`core/engine/model_turn.go`)은 순수 함수다. 그 run의 설정 snapshot에서 만든 `modelChain(role)`에서 실패 위치와 같은 provider·model 항목을 찾아, 그 다음 항목(끝이면 처음)을 첫 대상으로 하고 나머지를 사슬 순서로 한 바퀴 돈 `Fallback`을 만든다. 실패 모델이 사슬에 없거나(설정에서 지워짐) 위치가 비었거나(실패 모델을 알 수 없음) 사슬이 한 항목뿐이라 다음이 처음이면 `role`을 그대로 쓴다. 오류를 돌려주지 않고 대상 검증도 하지 않는다. 대상 검증은 설정 검증(`core/engine/settings.go`)이 맡는다.
- **설정을 고치면 다음 run부터 따른다.** `attemptRole`(`core/engine/compare.go`)은 비교가 아닌 구현자이고 `attemptState.modelTurn`이 있으면 `turnRole(agentModel(s, "implementer"), *a.modelTurn)`을 쓴다. `s`는 그 run이 열릴 때의 설정이므로 열린 run은 시작 snapshot으로 끝나고([[설정#저장과 적용]]) 같은 attempt의 다음 run(fix round, 중단·엔진 재시작 뒤 재진입)은 그때의 설정 사슬을 읽는다. 계획의 대상이 거절되어도 설정을 고치면 그 attempt가 같은 대상을 되풀이하지 않는다.
- **`model_start` note와 같은 대상.** `recordModelStart`도 `attemptRole`을 거치므로 note의 첫 대상이 실제 요청의 첫 대상과 같다. 이 note는 다음에 실패 위치를 찾는 단서로도 쓰인다.
- **바뀌지 않는 것.** 비교 실험 Task는 `attemptRole`이 고정 메타(`compare.Role`)를 쓰므로 위치가 쓰이지 않는다. 재시도 뒤 분할 규칙(`graph.ChooseFailure`)도 그대로다.

## 호출 경로

1. 재시도 선택: `returnAttempt`(`core/engine/attempt_return.go`)가 `loadModelTurn`으로 저장된 위치가 있는지(이미 재시도된 attempt인지) 확인해 `ChooseFailure`의 `retried` 인자로 쓴다. 재시도면 `retryAttempt`가 `nextModelTurn`으로 위치를 만들고 `Store.ApplyAttemptContinue`로 적용한다.
2. 실패 위치 찾기: `nextModelTurn`은 `modelTurnBasis`·`readTurnBasis`로 source run 이하의 최상위 prepare·implement run을 읽는다. 갱신·checkpoint 요청이 아닌 본 응답의 provider·model이 있으면 그것, 없으면 `model_start` note의 계획 모델, 둘 다 없으면 빈 위치다. 구현자 설정이 비어 있으면 "model turn requires implementer setup"으로 실패한다.
3. 기록: `RecordModelTurnTx`가 continue 트랜잭션 안에서 source run의 events note(`model_turn`)로 쓴다. `modelTurnOwner`가 source가 실패한 최상위 run이고, 다음 attempt이며, 현재 실행 선택·generation이 맞는지 확인한다. `checkModelTurn`은 source·다음 attempt·generation만 검사하고 빈 위치도 받는다. 같은 source에 다른 내용을 쓰려 하면 거절한다.
4. 읽기: `loadModelTurn`이 attempt마다 한 번 `Store.ModelTurn`을 읽고, source run이 이전 attempt의 run 목록에 있을 때만 위치를 `attemptState.modelTurn`에 둔다. 닫힘 취소 뒤 옛 계획을 쓰지 않는 계보 확인이다. `prepare`·`implement`를 여는 `modelTurnSettings`가 이를 부른다.

## 왜 이 경계인가

이전에는 계획이 continue 때의 사슬 전체와 선택 번호를 얼려 두어 attempt 동안 설정 변경이 반영되지 않았다. 설정에 없는 정보는 진행 위치(어디서 실패했는지)뿐이므로 그것만 저장하고 나머지는 실행 때마다 현재 설정에서 읽는다. 그래야 DESIGN §11의 "설정은 다음 run부터 적용"과 맞고, 사본을 따로 검증할 필요도 없다.

저장 위치는 그대로 events note다. schema·`user_version`은 바뀌지 않았고, 예전 note의 다른 키는 JSON 해석에서 무시되므로 기존 기록을 따로 변환하지 않는다. 계획을 note에서 별도 표로 옮기는 일, 비교 arm과 열린 run snapshot 규칙의 변경은 이 규칙의 범위 밖이다.

## 확인

`core/engine/model_turn_test.go`의 `TestModelTurn`(사슬 끝·단일·실패 모델 삭제·attempt 중 설정 변경 행, 비교 고정, 중단 뒤 재진입은 `core/engine/model_turn_entry_test.go`)과 `core/store/model_turn_test.go`가 이 규칙을 다룬다. 실제 소진 실패 재시도에서 `model_start` note가 그때 설정의 다음 항목인지는 이 페이지를 쓴 시점에 관찰한 기록이 없다.
