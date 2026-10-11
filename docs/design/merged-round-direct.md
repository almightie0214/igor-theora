# 병합 gate 실패 뒤 변경 없는 round는 바로 병합으로 간다 (merged-round-direct)

이 파일이 이 Goal의 설계 정본이다.

## 0. 관측 (2026-10-12)

- 병합 tree gate(§17.22)가 실패하면 엔진은 `continueMergedRound`로 같은 attempt의 다음 round를 연다 (`core/engine/merge_continue.go`). round 메시지는 "후보가 건드리지 않은 곳의 실패(flake 등)면 고치지 말고 근거를 적어 그대로 submit하라"고 한다.
- implementer가 그대로 submit하면 capture는 `unchanged: true`로 같은 후보를 쓰고(`stages.go` `captureCandidate`, round ≥ 2), `roundStages`는 **후보 gate → 리뷰**를 다시 돈 뒤 merge로 간다 (`core/engine/round_stages.go`). 후보는 이미 그 gate와 리뷰를 통과한 것이라 둘 다 중복이다.
- G-111 engine-sequential-cases가 그랬다: 병합 gate 3049 실패(flake) → round 2 implement(변경 없음) → 후보 gate 3058(18분) → 리뷰 3067 → merge 3068 → 병합 gate 3069. flake 한 번에 full gate 두 번과 리뷰 한 번이 더 들었다.
- §16.7-2(변경 없는 fix round)는 "gate 실패로 시작된 round면 같은 후보로 gate를 다시 실행, review로 시작된 round면 review로"만 정하고, 병합 tree gate로 시작된 round는 정하지 않았다.

**결정 (사용자, 2026-10-12).** 병합 tree gate 실패로 시작된 round에서 implementer가 아무것도 바꾸지 않았으면 후보 gate와 리뷰를 건너뛰고 바로 merge로 간다. merge는 지금처럼 현재 Goal head로 통합 후보를 다시 만들고 병합 tree gate를 돈다. 이것이 §16.7-2의 세 번째 경우다.

## 1. 설계

1. **표시.** `attemptState`에 `fromMergedGate bool`을 둔다 (`core/engine/attempt.go`). `continueMergedRound`가 `true`로 놓는다. `rounds()`가 다음 round를 열 때(`a.round++` 자리)와 `continueConflictRound`는 `false`로 놓는다. restart 뒤 재진입(`applyMergedNext`로 `mergedTree`를 복원하는 경로)도 같은 자리에서 `true`가 되게 한다 — 즉 "이 round의 원인이 병합 tree gate 실패"인 동안만 참이다.
2. **분기.** `roundStages`의 capture 뒤: `a.fromMergedGate && !adopted && a.candidate == previous`이면 `e.candidatePassed(ctx, a)`가 참일 때 gate·review를 건너뛰고 `nil`을 돌려준다 (`runAttempt`가 이어서 `merge`를 돈다). 거짓이면(이 후보의 gate 통과 기록이 없으면) 지금처럼 gate부터 돈다. `candidatePassed`는 §16.7-2가 이미 쓰는 함수이며 후보 commit의 gate 통과 run을 찾는다. 리뷰는 merge 전에 반드시 통과했으므로 따로 확인하지 않는다 (merge 단계는 리뷰 통과 뒤에만 열린다).
3. **후보가 바뀐 경우.** implementer가 파일을 고쳐 새 commit이 생기면 지금과 같다: 후보 gate → 리뷰 → merge. `adopted`(충돌 commit 채택)도 지금과 같다.
4. **기록.** 건너뛸 때 capture run의 result에 `"skipped":"gate_review_unchanged_after_merged_gate"`를 더해 콘솔 로그와 분류가 왜 gate·review run이 없는지 알 수 있게 한다. 다른 run은 만들지 않는다.
5. **문서.** `docs/core/design/16-phase2-first.md` §16.7-2에 한 문장을 더한다: "병합 tree gate 실패로 시작된 round의 무변경 submit은 후보 gate·review를 건너뛰고 merge(병합 tree gate)로 간다 (후보는 이미 둘을 통과했다)."
6. **바꾸지 않는 것.** 병합 tree gate 자체의 재실행 규칙(실패 패키지가 diff 밖이면 같은 merge run 안에서 한 번 더), round 수 계산(이 round도 fix round 하나다), MaxFixRounds, 리뷰 기록.

## 2. 완료 조건

- `TestMergedGateUnchangedRoundGoesToMerge` (`core/engine`): 병합 tree gate가 한 번 실패하도록 scripted gate(기존 `mergedCheck` 방식)를 두고 implementer가 round 2에서 변경 없이 submit하면, round 2의 run은 implement·capture(`unchanged`, `skipped` 기록)·merge뿐이고 gate·review run이 없으며 Task는 done이다.
- `TestMergedGateChangedRoundRunsGateAndReview`: 같은 구성에서 implementer가 round 2에 파일을 고치면 gate와 review run이 있다 (지금 동작 유지).
- `TestMergedGateUnchangedRoundAfterHeadMove`: round 2 사이에 Goal head가 또 움직였을 때 merge가 새 head로 통합 후보를 다시 만들고 병합 tree gate를 돈 뒤 done이 된다.
- `TestMergedGateUnchangedRoundWithoutPassedGateRunsGate`: 후보의 gate 통과 run이 없으면(restart로 run이 지워진 경우를 fixture로 만든다) 건너뛰지 않고 gate부터 돈다.
- 기존 `merge_continue*_test.go`·`merge_gate*_test.go`·`unchanged_round_test.go`는 고치지 않고 통과. gate exit 0.
- 변경 허용 경로: `core/engine/attempt.go`(필드 하나), `core/engine/merge_continue.go`, `core/engine/round_stages.go`, `core/engine/stages.go`(capture result의 `skipped` 한 줄), 새 `core/engine/merged_round_direct_test.go`, `docs/core/design/16-phase2-first.md`(§16.7-2 한 문장). touches: `core/engine/attempt.go`, `core/engine/merge_continue.go`, `core/engine/round_stages.go`, `core/engine/merged_round_direct_test.go`.

## 3. 기대

병합 tree gate flake 한 번의 비용이 full gate 두 번 + 리뷰에서 full gate 한 번으로 준다. G-111 사례로는 약 25분이 약 13분이 된다.
