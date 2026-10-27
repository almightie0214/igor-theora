# RoundCache/paused 테스트가 Task 정지를 기다리게 한다 (round-cache-pause-wait)

TestTaskAttempt/RoundCache/paused가 캐시 worker 종료가 아니라 Task가 paused가 되는 것을 tick 완료 신호로 기다린 뒤 엔진을 꺼서, gate 부하와 관계없이 같은 결과를 낸다.

## 0. 결과

**요청.** retro 카드 R13965.1. 캐시 갱신과 관계없는 Goal 셋(shared-pairs, window-host 등)의 gate가 `TestTaskAttempt/RoundCache/paused` 실패로 떨어졌습니다. 그 원인을 찾아 고칩니다.

**사람의 결정.**
- 이 Goal은 테스트 수정만 합니다. production 코드와 DESIGN은 바꾸지 않습니다.
- 엔진 tick이 선택 여부를 여러 곳에서 따로 읽는 구조의 개편은 사용자가 별도로 진행합니다(§3 제외).
- 수정 방향: 재시작 뒤로 단언을 미루지 않습니다. 엔진을 끄기 전에 사용자 정지 경로가 paused를 기록하는 것을 기다립니다.

**결과(관찰 가능한 상태).**
- `checkTaskCacheState`의 paused 분기는 Task가 `paused`로 저장된 것을 확인한 뒤에만 엔진을 끕니다.
- 그러므로 재시작 직후 단언(`contract_cache_refresh_test.go:336-338`)이 실행 순서와 관계없이 성립합니다.
- 사용자 정지가 paused를 기록하지 못하는 구현에서는 이 테스트가 여전히 실패합니다.

**검사.**
- 리뷰 전 필수(`checks`): 없습니다. 반복 실행 명령(`-count=200 -race -cpu 1,4,16`)은 등록 전 현재 main에서 exit 0을 확인하지 못했습니다. main에서 실행을 시작했지만 엔진 재시작으로 취소되어 결과가 없습니다. 게다가 이 테스트는 바로 지금 불안정한 대상이라 main에서 exit 0을 기대할 근거도 없습니다. 그래서 DESIGN §12.6에 따라 필수 검사로 두지 않습니다.
- 후보 검사는 기존 gate가 맡습니다. gate는 `core/engine` 전체 테스트로 `TestTaskAttempt/RoundCache/paused`를 포함해 실행하고, 그 결과를 후보 revision에 묶인 `Gate results:`로 리뷰어에게 전달합니다. gate 정의는 바꾸지 않습니다.
- 리뷰어(소스 확인): 새 대기의 종료 조건이 `f.task("t1").Status == graph.Paused` 자체인지 확인합니다. 그러면 사용자 정지가 paused를 기록하지 못하는 구현(예: `task_stop.go:33`의 `j.userStop = true` 삭제)은 대기를 통과할 수 없고 `f.waitCtx` deadline에서 실패합니다. 또 대기가 sleep·시간 간격 polling이 아니라 `ticks` 신호 수신만으로 진행되는지 확인합니다(DESIGN §3.3).
- 착륙 뒤(운영자, main checkout): `go test ./core/engine -run '^TestTaskAttempt$/^RoundCache$/^paused$' -count=200 -race -cpu 1,4,16`을 한 번 실행해 exit 0을 봅니다. 출력 원문을 이 Goal의 확인 기록으로 남깁니다. `-race`를 쓸 수 없는 환경이면 `-race` 없이 실행하고 그 사실을 함께 적습니다.
- 착륙 뒤(운영자, 다음 retro): `test_failed_goals@TestTaskAttempt/RoundCache/paused`가 나타나지 않거나 0이어야 합니다. 기간 하나만 보는 비교라 확정은 아닙니다.

## 1. 빈틈

1. 테스트가 캐시 worker 종료를 Task 정지 완료로 간주합니다. paused 분기는 정지를 기록하고 `Wake()`한 뒤 캐시 worker의 wait context 종료(`contract_cache_refresh_test.go:315-319`)만 기다리고 엔진을 끕니다(`:320`). 그리고 새 엔진의 첫 tick 전에 paused를 단언합니다(`:336-338`). 그런데 두 사건은 다른 단계가 각자 저장소를 읽어 결정합니다.
   - 사용자 정지 표시와 작업 취소는 tick 맨 앞에서 결정됩니다(`scheduler.go:41` → `task_stop.go:26-37`).
   - 캐시 worker 취소는 같은 tick 뒤쪽의 `syncTaskCaches`가 선택 여부를 다시 읽어 결정합니다(`scheduler.go:58` → `cache_refresh.go:249-253`, `:278-281` → `execution.go:112`).
   - 정지 기록이 두 읽기 사이에 끼면 캐시 worker만 끝나고 작업에는 사용자 정지 표시가 없습니다. 이때 엔진을 끄면 종료 수거(`scheduler.go:639`)가 그 중단을 프로세스 교체로 보고 running으로 남깁니다(`scheduler.go:414-415`).
   - 관찰: gate run 12834·12839·13101의 실패는 모두 `contract_cache_refresh_test.go:337: user stop did not pause Task {… running …}`입니다(`theora log --raw`로 확인). 358·362행 실패는 없습니다.
   - 재사용할 것: tick 완료 신호 채널 `ticks`(`contract_cache_refresh_test.go:273-274`, Tick의 defer `scheduler.go:16` → `wake.go:8-12`), `awaitSignal`(`fixture_test.go:412`), 공유 deadline `f.waitCtx`. 작업 종료는 `Wake()`(`scheduler.go:381`)로 다음 tick을 부르므로 paused 기록 뒤에는 tick 완료 신호가 반드시 옵니다.

## 2. 테스트 흐름

- paused 분기에서 `awaitSignal(t, f.waitCtx, worker.Done())`(318행)를 유지합니다. 이 대기는 캐시 worker가 끝났다는 이 분기의 다른 약속을 확인합니다.
- 그 직후, `stop()` 전에 `f.task("t1").Status`가 `graph.Paused`가 될 때까지 다음을 반복합니다.
  - 상태가 아직 paused가 아니면 `awaitSignal(t, f.waitCtx, ticks)`로 tick 하나가 끝나기를 받습니다.
  - 받은 뒤 상태를 다시 읽습니다.
- 이 반복은 tick 완료 신호를 받을 때만 상태를 다시 읽습니다. 시간 간격을 둔 polling이나 sleep이 아니며, 신호가 오지 않으면 `f.waitCtx`의 deadline이 테스트를 끊습니다(DESIGN §3.3).
- `ticks` 버퍼(64)가 차서 엔진이 막히지 않도록, 반복은 받은 신호를 그대로 소비합니다.
- 336행의 재시작 직후 단언과 358·362행의 재시작 뒤 단언은 그대로 둡니다. 336행 단언은 이제 정지 기록이 엔진 종료와 재시작을 거쳐 유지된다는 확인이 됩니다.
- 실패 경로: 사용자 정지가 paused를 기록하지 못하면 반복은 deadline까지 기다리다 실패합니다. 리뷰어가 소스로 이 경로를 확인합니다(§0).

## 3. 제외

1. tick이 선택 여부를 한 번만 읽게 하는 개편, 사용자 정지 판정(`task_stop.go`의 정지 처리·재시작 정지, 종료 수거, 캐시 갱신) 일원화 같은 Task 진행 workflow 개편은 하지 않습니다. 사용자가 별도로 진행합니다.
2. production 코드, DESIGN, TESTS.md, gate 정의는 바꾸지 않습니다. 같은 계약 안에서 표 한 줄의 동기화만 고칩니다.
3. 같은 worker 종료 신호를 쓰는 다른 테스트(`contract_cache_refresh_test.go:165·255·728`, `contract_answer_cache_test.go:273·290`)는 고치지 않습니다. worker 종료 뒤 Task 상태를 단언하지 않으므로 같은 어긋남이 없습니다.
4. run 13101 gate의 다른 실패 원인 `TestRoleFiles`(설계자 계약 길이)와, 어느 Task의 것인지 찾지 못한 run 13609는 이 Goal에서 다루지 않습니다.

## 4. Task

1. **`pause-wait` — paused 분기가 Task 정지를 기다린 뒤 엔진을 끄게 한다** (~15) — 읽을 절: DESIGN §3(특히 §3.3), §4.10 계약 1의 사용자 종료 문단, §4.3-2의 Task worker 유지 조건. 빈틈: 1. 완료 조건 테스트: `TestTaskAttempt/RoundCache/paused`. paused 분기는 `stop()` 전에 `ticks` 신호를 받을 때마다 `f.task("t1").Status`를 다시 읽어 `graph.Paused`를 확인한 뒤에만 엔진을 끕니다. 사용자 정지가 paused를 기록하지 못하는 구현에서는 `f.waitCtx` deadline에서 실패합니다. checks: 없음. 후보 검사는 기존 gate의 `core/engine` 테스트가 맡고, 반복 실행은 착륙 뒤 운영자 관찰입니다(§0). 허용 경로: core/engine/contract_cache_refresh_test.go. touches: core/engine/contract_cache_refresh_test.go. deps: 없음.

   brief — why: paused 분기가 캐시 worker 종료를 Task 정지 완료로 간주해, tick 안의 두 선택 읽기 사이에 정지가 끼면 337행에서 실패하고 무관한 gate를 떨어뜨립니다. what: 엔진을 끄기 전에 Task가 paused로 저장된 것을 확인해, 부하와 관계없이 같은 결과를 냅니다. how: 이미 있는 `ticks`(AfterTick) 신호를 받을 때마다 `f.task("t1")`을 다시 읽고, 공유 deadline `f.waitCtx` 안에서만 기다립니다.
