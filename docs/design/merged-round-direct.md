# 병합 gate 실패 뒤 변경 없는 round는 바로 병합으로 간다 (merged-round-direct)

이 파일이 이 Goal의 설계 정본이다.

## 0. 관측 (2026-10-12)

- 병합 tree gate(§17.22)가 실패하면 엔진은 `continueMergedRound`로 같은 attempt의 다음 round를 연다 (`core/engine/merge_continue.go`). round 메시지는 "후보가 건드리지 않은 곳의 실패(flake 등)면 고치지 말고 근거를 적어 그대로 submit하라"고 한다.
- implementer가 그대로 submit하면 capture는 `unchanged: true`로 같은 후보를 쓰고(`stages.go` `captureCandidate`, round ≥ 2), `roundStages`는 **후보 gate → 리뷰**를 다시 돈 뒤 merge로 간다 (`core/engine/round_stages.go`). 후보는 이미 그 gate와 리뷰를 통과한 것이라 둘 다 중복이다.
- G-111 engine-sequential-cases가 그랬다: 병합 gate 3049 실패(flake) → round 2 implement(변경 없음) → 후보 gate 3058(18분) → 리뷰 3067 → merge 3068 → 병합 gate 3069. flake 한 번에 full gate 두 번과 리뷰 한 번이 더 들었다.
- §16.7-2(변경 없는 fix round)는 "gate 실패로 시작된 round면 같은 후보로 gate를 다시 실행, review로 시작된 round면 review로"만 정하고, 병합 tree gate로 시작된 round는 정하지 않았다.

**결정 (사용자, 2026-10-12).** 병합 tree gate 실패로 시작된 round에서 implementer가 아무것도 바꾸지 않았으면 후보 gate와 리뷰를 건너뛰고 바로 merge로 간다. merge는 지금처럼 현재 Goal head로 통합 후보를 다시 만들고 병합 tree gate를 돈다. 이것이 §16.7-2의 세 번째 경우다.

## 1. 설계 (2026-10-12 implementer 지적으로 정정)

정정 전 설계는 `candidatePassed(ctx, a)`로 skip을 판정하고 merge가 알아서 병합 gate를 돈다고 봤다. 둘 다 틀렸다: `continueMergedRound`는 후보를 실패한 병합 commit M으로 바꾸므로(`merge_continue.go:47`) M에는 통과 기록이 없어 skip이 일어나지 않고, `integrationCandidate`는 head==base면 gate 없이 후보를 돌려주므로(`merge.go:134-137`) skip이 되면 실패한 tree가 검증 없이 병합된다. 또 round 도중 head가 움직이면 capture sync가 후보를 바꿔(`capture_sync.go:38-54`) 무변경 판정이 깨진다. 정정한 계약은 다음과 같다. 요지는 **"무변경 merged round = 병합 tree gate를 현재 head로 다시 돈다"**이다.

1. **표시.** `attemptState`에 `mergedGateDue bool`을 둔다 (`core/engine/attempt.go`). `continueMergedRound`(`merge_continue.go`)가 `true`로 놓고, restart 뒤 `applyMergedNext`로 merged round를 복원하는 경로도 `true`로 놓는다. `rounds()`가 gate·review 실패로 다음 round를 열 때와 `continueConflictRound`(`conflict.go`)는 `false`로 놓는다. 병합 tree gate가 성공하면 `false`다.
2. **무변경 판정.** capture에서 `captureCandidate`가 `unchanged: true`를 돌려준(= `ErrNothingToCommit`, 후보가 그대로 M인) 경우다. `mergedGateDue`이고 무변경이면 **capture sync를 하지 않는다** (`capture()`에서 `finishCaptureSync`로 가지 않고 돌아온다). head 이동은 merge가 처리한다(4항). 무변경이 아니면(implementer가 고쳤거나 충돌 commit을 채택했으면) 지금과 같다: capture sync → 후보 gate → review → merge.
3. **통과 기록 확인.** skip 조건에 원래 후보 C의 통과 기록을 더한다: `succeededCandidate(runs, a.mergedTree.PreviousCandidate)`가 참이어야 한다 (`head_sync.go`의 기존 함수, 인자만 C). C의 review 통과는 merge 단계가 review 통과 뒤에만 열리므로 따로 확인하지 않는다. 기록이 없으면(restart로 run이 지워진 경우) skip하지 않고 기존 경로로 간다.
4. **분기.** `roundStages`의 capture 뒤: `a.mergedGateDue && 무변경 && 3항 참`이면 gate·review를 건너뛰고 `nil`을 돌려준다 → `runAttempt`가 merge를 돈다. merge의 `integrationCandidate`는 `a.mergedGateDue`이면 **head==a.base라도 돌려보내지 않고** `PrepareIntegration` → `Merge(path, head, M)`(head가 그대로면 fast-forward로 M) → `mergedGate`를 돈다. head가 움직였으면 지금처럼 새 통합 commit을 만들고 그 tree로 병합 gate를 돈다. 즉 어느 경우에도 병합 tree gate가 반드시 한 번 돈다.
5. **기록.** 건너뛸 때 capture run result에 `"skipped":"gate_review_unchanged_after_merged_gate"`를 더한다. 다른 run은 만들지 않는다.
6. **문서.** `docs/core/design/16-phase2-first.md` §16.7-2에 한 문장: "병합 tree gate 실패로 시작된 round의 무변경 submit은 후보 gate·review와 capture sync를 건너뛰고 merge로 가며, merge는 head가 그대로여도 병합 tree gate를 다시 돈다 (후보 C는 이미 gate·review를 통과했다)."
7. **바꾸지 않는 것.** 병합 tree gate의 재실행 규칙(실패 패키지가 diff 밖이면 같은 merge run 안에서 한 번 더), round 수 계산, MaxFixRounds, 리뷰 기록, 변경이 있는 round의 흐름.

## 2. 완료 조건 (정정)

- `TestMergedGateUnchangedRoundGoesToMerge` (`core/engine`): 병합 tree gate가 한 번 실패하도록 scripted gate(기존 `mergedCheck`)를 두고 implementer가 round 2에서 변경 없이 submit하면, round 2의 run은 implement·capture(`unchanged`, `skipped` 기록)·merge와 그 merge의 병합 tree gate(run.Stage `gate`, integration gate)뿐이고 **후보 gate·review run이 없으며** 병합 tree gate가 **반드시 한 번 돈 뒤** Task가 done이다. head가 그대로인 경우다.
- `TestMergedGateUnchangedRoundAfterHeadMove`: round 2 사이에 Goal head가 또 움직였을 때 capture sync 없이 merge가 새 head로 통합 후보를 만들고 병합 tree gate를 돈 뒤 done이 된다 (병합 commit의 parent가 새 head와 M).
- `TestMergedGateChangedRoundRunsGateAndReview`: implementer가 round 2에 파일을 고치면 지금처럼 capture sync·gate·review run이 있다.
- `TestMergedGateUnchangedRoundWithoutPassedGateRunsGate`: C의 gate 통과 run이 없으면(fixture가 run 행을 지운다) 건너뛰지 않고 기존 경로로 간다.
- 기존 `merge_continue_test.go`의 `checkMergedFixRows`는 새 계약에 맞춰 기대값을 바꾼다 (무변경 round 2: 후보 gate 0, review 0, 병합 tree gate 1 추가). 이 파일 외 기존 테스트는 고치지 않고 통과. gate exit 0.
- 변경 허용 경로: `core/engine/attempt.go`(필드), `core/engine/merge_continue.go`, `core/engine/round_stages.go`, `core/engine/merge.go`(`integrationCandidate`의 due 분기), `core/engine/capture_sync.go`·`core/engine/stages.go`(무변경 merged round의 capture sync 생략·`skipped` 기록), `core/engine/conflict.go`(flag reset 한 줄), `core/engine/head_sync.go`(필요하면 `succeededCandidate` 호출 노출만), `core/engine/merge_continue_test.go`·`core/engine/merge_dispositions_test.go`(무변경 merged round의 gate·review 기대값), 새 `core/engine/merged_round_direct_test.go`, `docs/core/design/16-phase2-first.md`(§16.7-2 한 문장). touches: `core/engine/attempt.go`, `core/engine/merge_continue.go`, `core/engine/round_stages.go`, `core/engine/merged_round_direct_test.go` (등록 때와 같다; `merge.go` 등은 허용 경로).

## 3. 기대 (정정)

head가 그대로인 flake에서는 지금도 후보 gate 한 번이 사실상 병합 gate 재실행이라, 줄어드는 것은 review 한 번(약 2분, reviewer 토큰)이다. head가 움직인 flake에서는 낡은 M에 대한 후보 gate 한 번(약 15분)과 review가 줄고 병합 gate 한 번만 남는다. G-111 engine-sequential-cases의 사례(3058 후보 gate 18분 + 3067 review + 3069 병합 gate)는 후자다.
