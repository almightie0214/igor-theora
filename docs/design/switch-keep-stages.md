# 바이너리 교체가 진행 중인 gate·병합을 끊지 않는다 (switch-keep-stages)

엔진이 새 바이너리로 갈아탈 때 이미 돌고 있는 capture·gate·리뷰·병합 작업을 끊지 않고 끝날 때까지 기다린다. 그 사이 새 gate는 시작하지 않는다. 구현을 마친 attempt는 구현 run을 연 채로 멈추고, 다음 엔진이 그 대화를 잇는다. 그래서 교체가 이미 한 검사를 버리지 않는다.

## 0. 결과

**요청.**
- 사용자는 2026-10-27 G-439 `lang-touches`의 병합이 늦는 것을 보고 "병합이 왜이렇게 오래걸리지? 다른거 대기중인가?"라고 물었다.
- 원인 설명(§1)을 들은 뒤 사용자가 요청했다: "바이너리 교체가 진행 중인 gate·병합을 끊지 않도록 고치는 draft를 만들어줘". 이어서 "초안 문제 없으면 골 등록하고"라고 했다.

**사람이 정한 것.**
- 바이너리 교체는 진행 중인 gate·병합을 끊지 않는다.

**설계자가 정한 기본값.** 사용자가 바꾸라고 하면 고친다.
- 끊지 않는 것은 Task attempt가 로컬 작업을 하고 있는 capture·gate·review·merge run이다(이하 "작업 중 단계"). 리뷰는 gate와 병합 사이에 끼어 있고 1~2분이라, 리뷰만 끊으면 이미 끝난 gate를 다시 돌리게 된다.
- 로컬 작업을 하지 않는 merge run은 지금처럼 끊어도 된다(이하 "대기 merge"). 병합 잠금(`mergeMu`)을 기다리는 동안과, PR 착륙에서 원격 검사·병합을 기다리는 동안(`waitPull`)이다. 둘 다 재시작한 엔진이 같은 candidate로 merge를 다시 연다.
- 교체 대기 중 구현을 마친 attempt는 구현 run을 닫지 않고 멈춘다. 다음 엔진은 기존 재진입으로 그 구현을 다시 연다. 모델과 대화한 구현은 대화를 이어 다시 제출받고(비용은 attempt마다 모델 한 턴), 모델 요청 없이 끝난 구현(충돌 round의 병합 commit 채택)은 같은 채택을 다시 한다.
- 멈춘 구현과 대기 merge는 하나의 표시(`held`)로 안전하다. 멈출지 정하는 조건과 교체 안전 판정이 같은 표시를 본다.
- 3분 상한은 그대로 둔다. 상한이 넘기는 것은 빌드 중 상태와 읽기 작업(설계 턴·Maestro·Goal review 등)뿐이다. 작업 중 단계는 넘기지 않는다.
- 교체 대기 중 새 attempt admission 보류는 그대로 둔다. 대기가 길어지는 비용은 착륙 뒤 측정한다(확인 방법). 문제가 보이면 그때 따로 정한다.

**결과(관찰할 수 있는 상태).**
1. 교체 결정(안전 판정이든 3분 상한 뒤든)이 작업 중 단계 run을 interrupted로 만들지 않는다. 그 run들은 끝까지 가고, 교체는 그 뒤에 일어난다.
2. 교체 대기 중 구현을 마친 attempt는 capture를 열지 않는다. 모델 요청이 없었던 구현도 같다. 그 구현 run은 교체 때 interrupted로 닫히고, 다음 엔진이 같은 attempt·round의 구현을 다시 연다.
3. 대기 merge는 교체를 막지 않는다. 교체가 그 run을 끊으면 결과에 `held: true`를 남긴다. 다음 엔진은 같은 candidate로 merge를 다시 연다.
4. 대기 중 작업 중 단계가 모두 끝나고 나머지 attempt가 지금 조건의 열린 구현이거나 `held`(멈춘 구현·대기 merge)이면 교체한다. 3분이 지났으면 빌드 중·읽기 작업과 무관하게 그때 교체한다. 상한 뒤에 기다리는 동안 호스트는 판정을 계속 되풀이하지 않고, 엔진 tick 신호가 올 때만 다시 판정한다.

**확인 방법.**
- 리뷰 전(구현자, attempt worktree, 후보 gate의 `checks`): `TestRebuild`·`TestHostReplace`에 §5의 사례가 있다.
- 착륙 뒤(설계자, 착륙 commit을 담은 엔진이 돈 뒤 첫 24시간, 증거 `.theora/evidence/switch-keep-stages/`). 착륙 commit을 담은 엔진으로 바뀌는 첫 교체에는 이전 정책이 적용되므로 그 교체는 세지 않는다.
  1. `~/.theora/runtime/run.log`의 `switch decided` 시각마다, 그 시각 ±5초에 interrupted로 끝난 capture·gate·review run과 결과에 `held: true`가 없는 merge run을 DB `runs`에서 센다 → 0이면 결과 1·3.
  2. 같은 시각에 interrupted로 끝난 implement run의 attempt가 다음 엔진에서 같은 round의 implement로 이어졌는지 본다 → 결과 2.
  3. `switch pending`부터 `switch decided`까지의 시간 분포, 상한 뒤 `switch check` 줄 수, 그동안 보류된 admission을 적는다. 비교 기준은 §1-1의 착륙 전 측정이다. 이 항목은 판정이 아니라 다음 결정의 근거다.

## 1. 빈틈

1-1. 측정(2026-10-27 00:00~04:45 KST, 시작·종료가 모두 이 구간 안인 run, `~/.theora/runtime/run.log`와 프로젝트 DB `runs`).
- 바이너리 교체 결정 21번 중 20번이 3분 상한에 걸린 강제 교체였다(`switch check`의 `forced:true`).
- 같은 구간에 merge run은 22번 성공(평균 6.4분)하고 30번 interrupted였다. gate run은 31번 interrupted였다. 이 interrupted merge·gate 61개는 모두 교체 결정 ±5초 안에 끝났다. interrupted run의 경과 시간 합은 merge 약 181분, gate 약 89분이다(병렬 run의 합이며 벽시계 손실과 다르다).
- G-439 `lang-touch-rule`: 04:24에 리뷰 PASS 뒤 merge를 열었다. merge run 13733·13748·13762가 04:34:10(head `39fa31cae` 교체)·04:39:28(head `f5c79e661` 교체)·04:52:17에 interrupted로 끝나고, 네 번째 13778이 04:59:26에 성공했다. 네 run 모두 candidate `31dfb9863`이다. 같은 시각 G-431 `project-wiki`의 goal-review merge도 같이 끊겼다.

1-2. 원인: 기다리는 동안 안전한 순간이 오지 않고, 상한이 작업 중 단계를 끊는다.
- 안전 판정(`core/engine/rebuild.go`의 `canSwitchAttempt`)은 모든 attempt가 열린 implement 안에 있어야 참이다. DESIGN §15.4의 교체 대기 규칙은 이미 시작한 attempt의 capture→gate→review→merge를 계속하게 한다. 그래서 대기 중에도 구현을 마친 attempt가 새 capture·gate를 연다. Task 10개가 병렬이면 어느 순간이든 gate나 merge가 하나는 열려 있어 안전한 순간이 오지 않는다.
- 3분 상한은 그 대기를 끝내려는 장치인데, 강제 결정(`checkRebuild`의 `rebuildWaitCap`, `cmd/theora/engine_host_replace.go`의 `hostReplace.decide`)이 작업 상태를 보지 않고 모든 job을 `CancelSwitch`로 끊는다.
- merge는 병합 tree gate 때문에 평균 6.4분이 걸린다. 3분 안에 끝날 수 없다.
- 결과적으로 한 Task가 착륙하면 새 빌드 → 교체 대기 → 3분 뒤 강제 교체가 다른 Task의 merge를 끊는다. 끊긴 merge가 다시 시작하면 다음 착륙이 또 끊는다.
- DESIGN §15.4는 "implement는 대화를 이어 갈 수 있지만 그 밖의 stage를 끊으면 같은 검사를 다시 해야 하므로 이 경계에서 교체한다"고 적는다. 상한이 그 경계를 무시한다.

1-3. 멈춤과 대기 merge는 이미 재시작 경로가 있다.
- 열린 implement: 끊기면 `selectRestartEntry`→`selectImplementEntry`가 `continuedFrom`과 재시작 안내로 같은 대화를 잇는다. 이미 매 교체마다 쓰는 경로다. 충돌 round의 채택 구현은 `conflictStartsRound`·`adoptConflictCommit` 재진입으로 같은 채택을 다시 한다.
- 대기 merge: 마지막 run stage가 merge이면 `selectLaterEntry`가 `entry = merge`, `restartedMerge = true`로 둔다. G-439의 두 번째·세 번째 merge가 같은 candidate로 이 경로를 탔다. PR 기다림은 DESIGN §4.3-6-6이 이미 "3분 상한에서 취소·끄기를 거친 뒤 새 엔진이 재진입한다"고 정한 경로다.

## 2. 교체 판정

2-1. 교체 대기 표시.
- worker가 엔진 `e.mu` 없이 읽을 수 있는 대기 표시 하나를 둔다. DESIGN §3.2의 동시성 원시(mutex·context·채널) 안에서 정한다.
- 호스트가 있으면 지금의 `Deps.Switch.Pending()`(호스트 자체 mutex)을 쓴다. worker는 `stageMu` 아래서 부를 수 있다. 호스트의 `decide`는 프로젝트 잠금을 잡은 뒤에도 호스트 mutex를 잡으므로(`head` 읽기) `stageMu` → 호스트 mutex 순서는 이미 있다.
- 호스트가 없는 엔진은 엔진을 만들 때 채널 하나를 두고, `collectBuild`가 `e.switching`을 처음 세우는 자리(`e.mu` 아래)에서 그 채널을 한 번 닫는다. worker는 `select`의 기본 분기로 닫혔는지만 본다. `e.switching`은 계속 `e.mu`가 보호하며 worker는 읽지 않는다.
- 대기 표시는 교체나 종료로만 풀린다.

2-2. 구현을 마친 attempt의 멈춤.
- `stage(ctx, a, "implement", …)`에서 구현이 성공으로 돌아온 뒤, 구현 run을 닫기 전에 `stageMu`·`job.mu` 아래서 대기 표시를 읽는다. 대기 중이면 `held = true`로 두고(§2-3과 같은 표시) 두 잠금을 놓은 뒤 엔진을 깨우고 attempt context가 끝날 때까지 기다린다. 기다리는 동안 엔진 잠금을 쥐지 않는다.
- 멈춘 구현은 지금의 열린 implement 조건이 아니라 `held`로 안전 판정을 받는다. 그래서 모델 요청 없이 성공한 구현(`implement`가 `moveConflictTree`·`adoptConflictCommit`으로 채택한 `capturedHead`가 있으면 요청 없이 돌아오는 경로, round ≥ 2)도 멈추면 안전하다. 그 run을 끊으면 다음 엔진은 기존 충돌 round 재진입으로 같은 채택을 다시 한다.
- 대기가 아니면 지금처럼 구현 run을 닫고 capture로 간다. 읽은 뒤 대기가 시작되면 그 attempt의 capture·gate는 작업 중 단계로 열리고, 교체는 그것들이 끝나기를 기다린다.
- 기다림이 끝나는 경우는 교체 취소(`CancelSwitch`), 사용자 정지, 엔진 종료 셋이며 모두 context 취소다. 구현 run은 기존 `closeStage`의 취소 경로로 interrupted가 되고, 지금의 running 유지·재진입을 그대로 쓴다.
- 이 멈춤은 모든 새 gate의 입구를 막는다. 대기 중 새로 열 수 있는 gate는 구현을 마친 attempt의 것뿐이다. 새 attempt·재기동 재진입 attempt는 대기 중 admission 보류로 시작하지 않고(§15.4), merge 안의 병합 tree gate는 잠금을 잡은 작업 중 merge의 일부다.

2-3. 대기 merge.
- `job`에 `held bool`을 둔다(멈춘 구현과 같은 표시). `switching`·`userStop`과 같이 engine `stageMu`와 `job.mu` 아래서 쓰고 읽는다. `canSwitchAttempt`는 `held`인 job을 안전으로 본다.
- `mergeLocked`와 PR 착륙(`core/engine/pull_landing.go`의 `mergePull`, 처음과 기다림 뒤 다시 잡는 두 자리)은 `mergeMu`를 기다리기 전에 `stageMu`·`job.mu` 아래 `held = true`로 두고 두 잠금을 놓은 뒤 `mergeMu.Lock()`을 기다린다.
- `mergeMu`를 잡으면 `stageMu`·`job.mu` 아래 대기 표시를 읽는다. 대기 중이면 `held`를 유지하고 두 잠금을 놓은 뒤 `mergeMu`를 놓고 attempt context가 끝날 때까지 기다린다. 대기가 아니면 `held = false`로 두고 병합을 진행한다. 잠금 순서는 `mergeMu` → `stageMu` → `job.mu`이며, 이미 merge 안 gate 종료가 쓰는 순서와 같다. `stageMu`를 쥔 채 `mergeMu`를 기다리는 곳은 만들지 않는다.
- PR 착륙의 `waitPull`(mutex를 놓고 30초마다 확인)에 들어갈 때 같은 방식으로 `held = true`, 다시 잠금을 잡으러 갈 때까지 유지한다.
- 대기 판정과 교체 결정은 둘 다 `stageMu` 아래라서, 판정이 본 `held`와 실제 상태가 어긋나지 않는다. 대기 표시는 한 번 서면 풀리지 않으므로 "대기가 아님"을 읽고 진행한 merge는 판정 snapshot에서 작업 중 단계로 보인다.
- 교체가 대기 merge를 끊으면 `closeStage`의 결과에 `held: true`를 더한다. PR 기다림은 지금처럼 auto-merge 끄기·게시 확인을 거친다(§4.3-6-6).

2-4. 안전 판정과 상한.
- `canSwitchJobs`를 둘로 나눈다. attempt 판정(모든 active job이 지금의 열린 implement 조건이거나 `held`)과 그 밖의 판정(빌드 중 아님, `readWorkersActive` 없음, 처리 안 한 빌드 변경 없음).
- 상한 전: 지금처럼 둘 다 참이어야 교체한다.
- 상한 뒤: attempt 판정만 참이면 교체한다.
- 호스트 경로: `hostSwitchEngine.CanSwitch`에 `forced bool`을 넘긴다. `hostReplace.decide`는 상한 뒤에도 모든 프로젝트의 `CanSwitch(ctx, true)`를 부르고, 하나라도 거짓이면 교체하지 않는다. `switch check`는 상한 뒤에도 `forced: true`와 프로젝트별 verdict를 남긴다.
- 호스트 루프(`cmd/theora/engine_host.go`의 `engineHost.Run`): deadline이 미래일 때만 타이머를 건다. deadline이 지났으면 타이머 없이 wake·notice만 기다린다. 엔진은 tick마다 `AfterTick`으로 호스트에 신호를 보내므로 작업 중 단계가 끝난 다음 tick에 다시 판정한다.
- 호스트 없는 엔진 경로: `checkRebuild`의 상한 분기는 `ErrRestartInto`를 바로 돌려주지 않고, attempt 판정이 참일 때만 `switchAttempts`로 간다.
- 다시 판정하는 시점: `closeStage`는 지금 implement를 닫을 때만 엔진을 깨운다. 모든 stage를 닫을 때 깨우도록 바꾼다. 대기 표시를 읽지 않으므로 잠금 문제가 없다. 대기 merge로 들어갈 때(`held = true`)도 깨운다.

2-5. 끝나는 시간.
- 대기 시작 뒤 새로 열리는 작업 중 단계는 그때 이미 capture·gate·review에 있던 attempt의 다음 단계와, 잠금을 잡은 merge 하나뿐이다. 그 다음 merge는 대기 merge가 된다. 각 단계는 자기 한도가 있다(gate 파일 `timeout`, 이 저장소는 60분, DESIGN §6.1). 보통은 gate 약 7분, merge 약 6분이다.
- gate·review가 실패하면 수정 round의 implement로 가고, 그 구현을 마치면 §2-2대로 멈춘다. merge 실패 뒤의 이어 가기 round도 implement로 간다.

## 3. 문서

- DESIGN §15.4(`docs/core/design/15-engine.md`):
  - "교체 대기" 단락: "이미 시작한 attempt의 capture→gate→review→merge와 fix round는 계속한다"에 구현을 마친 attempt의 멈춤(§2-2)과 대기 merge(§2-3)를 더한다.
  - "안전 교체" 단락: 안전한 attempt를 "지금 조건(continued_from 없는 round 1이거나 model_request가 있는)의 열린 implement, 또는 `held`인 attempt(대기 중 구현을 마치고 멈춘 구현 — 모델 요청이 없던 충돌 채택 포함 — 와 대기 merge)"로 고친다.
  - "최초 대기 시각부터 3분이면 작업 상태·빌드 중 여부와 무관하게 WARN 후 교체를 결정한다"를 "3분이면 빌드 중·읽기 작업과 무관하게, attempt가 모두 안전할 때 교체를 결정한다. 작업 중 단계는 끝날 때까지 기다리고, 상한 뒤에는 엔진 tick 신호마다 다시 판정한다"로 바꾼다. "호스트 교체 경계" 단락의 "모두 안전하거나 상한에 닿았을 때만"도 같은 뜻으로 맞춘다.
- DESIGN §15.2(같은 파일): "3분 상한으로 판정을 건너뛰면 `forced`는 true이고 `verdicts`는 빈 목록이다"를 "3분 상한 뒤에도 attempt 판정을 하며 `forced`는 true, `verdicts`는 프로젝트별 판정이다"로 바꾼다.
- DESIGN §4.3-6-6(`docs/core/design/04-execution.md`): "기다리는 merge는 교체 안전 경계가 아니며 §15.4의 3분 상한에서 취소·끄기를 거친 뒤 새 엔진이 재진입한다"를 "기다리는 merge는 교체에 안전한 대기 merge이며(§15.4), 교체가 끊으면 취소·끄기를 거친 뒤 새 엔진이 재진입한다"로 바꾼다.
- TESTS.md: `Rebuild`·`HostReplace` 줄의 "3분 상한"과 "진행 중 작업을 정해진 경계에서 기다리거나 취소" 문구를 새 동작으로 고친다.

## 4. 경계와 실패

- gate가 hang이면 교체는 gate 파일 `timeout`까지 기다린다. 그동안 새 attempt admission은 보류다. 이것이 이 설계의 비용이며 착륙 뒤 3번 측정으로 본다.
- 멈춘 구현은 Task 슬롯을 쥔 채 기다린다. 교체 대기 중에는 새 admission이 없으므로 슬롯을 다른 Task에 줄 일이 없다.
- 교체 대기 중 사용자가 Task를 멈추면 멈춘 attempt는 `userStop` 취소로 끝나며 지금의 정지 경로를 쓴다.
- 대기 중 head가 더 움직이면 지금처럼 새 head를 빌드하고 대기는 이어진다(§15.4). 상한 기준 시각은 늘지 않는다.
- 비교 attempt(`a.compare`)는 merge가 없다. §2-2만 해당한다.
- 착륙 commit을 담은 엔진으로 바뀌는 첫 교체는 이전 바이너리가 결정하므로 이전 정책대로 끊는다.

## 5. 테스트

`TestRebuild`(`core/engine/contracts_test.go`의 사례 목록)에 사례를 더한다. 사례 이름은 `core/policy`의 `forbiddenName`에 걸리지 않는다.
- `RebuildCapKeepsStages`: 교체 대기에서 상한 시각이 지난 상태로, attempt A는 열린 gate, attempt B는 `mergeMu`를 쥐고 병합 tree gate 중인 merge, attempt C는 열린 implement다. 판정은 교체하지 않고 A의 gate·B의 merge run은 interrupted로 닫히지 않는다. A의 gate가 끝나 review를 거쳐 merge에 들어가면 B가 잠금을 쥐고 있으므로 A는 대기 merge(`held`)가 되지만, B가 작업 중이라 판정은 여전히 교체하지 않는다. B의 merge가 성공해 잠금을 놓으면 A가 잠금을 잡고 대기 표시를 보고 병합하지 않은 채 `held`로 남는다. 그때 모든 attempt가 안전하므로 다음 판정이 교체를 결정하고, A의 merge run 결과에 `held: true`가 있다. 상한 뒤에는 빌드 중이어도 교체한다(기존 `RebuildPendingCap`의 빌드·읽기 부분 유지).
- `RebuildHoldsFinishedImplement`: 교체 대기 중 구현이 제출로 끝난 attempt는 capture run을 열지 않고 안전으로 판정된다. 교체 뒤 새 엔진(같은 store·가짜 Git)으로 재시작하면 같은 attempt·round의 implement가 `continued_from`으로 이어 열리고 capture는 그 뒤에 열린다. 같은 목록에 round ≥ 2이고 model_request 없이 충돌 병합 commit 채택으로 성공한 구현을 더한다: 대기 중이면 멈춰 안전으로 판정되고, 재시작하면 같은 채택으로 다시 성공한다.
- `RebuildMergeAfterLock`: 대기 중 `mergeMu`를 잡은 merge는 병합을 진행하지 않고 대기 merge로 남는다. 재시작하면 같은 candidate로 merge가 다시 열린다.
- PR 착륙 fixture로 `waitPull` 기다림 중인 merge가 안전으로 판정되는 사례를 같은 목록에 더한다.

`TestHostReplace`(`cmd/theora/engine_host_replace_test.go`): 표 사례 `deadline`을 둘로 나눈다. 상한 뒤 `CanSwitch(ctx, true)`가 참이면 교체, 거짓이면 교체하지 않고 `switch check`에 `forced:true`와 verdict를 남긴다. 상한 뒤 거짓 판정이 다음 신호 전까지 다시 판정되지 않는 사례(호스트 루프의 타이머)를 더한다.

## 6. 제외

- 대기 표시에 `sync/atomic` 쓰기: DESIGN §3.2의 동시성 원시에 없다. 한 번 닫는 채널로 같은 일을 한다.
- 3분 상한을 늘리기: merge 줄이 길면 어떤 값이든 다시 끊는다. 원인은 상한 값이 아니라 상한이 작업 중 단계를 끊는 것이다.
- capture 뒤 gate 전에 멈추기: 무변경 capture는 재시작 때 capture를 다시 열고(`selectCaptureEntry`), main이 움직였으면 candidate가 바뀔 수 있다. 열린 구현에서 멈추면 기존 재진입을 그대로 쓰고 안전 판정은 `held` 하나를 더할 뿐이다.
- 교체 대기 중 새 attempt admission 허용: 대기가 길어지는 비용을 줄이지만 지금의 보류 규칙을 바꾼다. 착륙 뒤 3번 측정을 보고 정한다.
- PR 기다림에 시간 상한 두기: 기다림은 이제 교체를 막지 않으므로 필요 없다.

## 7. Task

`keep-stages` — 바이너리 교체가 작업 중인 capture·gate·review·merge를 끊지 않는다
- 선행: 없음.
- 읽을 것: 이 설계 §0~6, DESIGN §15.4 전체, §15.2 호스트 교체·`switch check` 부분, §4.3-6-6 PR 착륙 기다림, §4.7 재진입, §3.3.
- 완료 조건: §2의 대기 표시·멈춤·대기 merge·판정·호스트 루프, §3의 문서, §5의 테스트.
- 리뷰 전 필수 검사: `go test ./core/engine -run '^TestRebuild$' -count=1`, `go test ./cmd/theora -run '^TestHostReplace$' -count=1`.
- 변경 허용 경로: `core/engine/rebuild.go`, `core/engine/attempt.go`, `core/engine/merge.go`, `core/engine/pull_landing.go`, `core/engine/types.go`, `core/engine/contracts_test.go`, `core/engine/contract_rebuild_pending_test.go`, `cmd/theora/engine_host.go`, `cmd/theora/engine_host_replace.go`, `cmd/theora/engine_host_replace_test.go`, `docs/core/design/15-engine.md`, `docs/core/design/04-execution.md`, `docs/core/TESTS.md`.
