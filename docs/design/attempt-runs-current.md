# attempt의 run 조회가 현재 실행만 돌려준다 (attempt-runs-current)

운영자는 `task retry` 뒤의 attempt가 이전 retry의 같은 번호 attempt에 쌓인 충돌·수정 round 수를 물려받지 않고, 충돌 round를 정상적으로 여는 것을 본다.

## 0. 결과

사용자 보고(2026-10-19): G-215 T-624 contract-list가 G-216 수정 뒤 retry에서 또 멈췄다. 이번엔 implement 성공 → capture `merge_conflict` → 충돌 round 없이 attempt 실패 → 다음 attempt가 같은 순서로 반복(run 7206~7215, attempt 1·2·3 모두 동일). Maestro는 "`continue`가 없다"고 escalate했다.

- `Store.Runs(ctx, ref, &attempt)`가 그 attempt 번호의 **현재 실행**만 돌려준다. 실행 경계는 attempt-ledger와 같다: 새 `prepare` run은 그 앞 구간에 `interrupted`가 아닌 run이 하나라도 있을 때만 새 실행을 연다 (중단된 prepare가 연달아 있으면 같은 실행이다). `task retry`·§4.6 reset으로 번호가 1부터 다시 시작해도 이전 실행의 run은 섞이지 않는다.
- 그 결과 §17.32의 충돌 round 한도(attempt당 2회)와 `max_fix_rounds`의 보통 round 수가 현재 실행만으로 세어져, retry한 attempt의 첫 충돌이 round를 연다.
- T-624는 이 Goal이 착륙하고 엔진이 재빌드된 뒤 `task retry`로 재개된다 (운영자).

리뷰 전 필수: implementer가 아래 검사를 실행하고 명령·대상 commit·exit·출력 원문을 `submit.summary`에 적는다. 전체 검사는 gate가 한다. gate exit 0과 독립 리뷰 PASS 뒤 엔진이 병합한다.

## 1. 부족한 것

1-1. attempt 번호는 retry마다 다시 1부터다. §17.22-4(c)가 "`task retry`로 카운터가 0으로 돌아간 뒤의 attempt 1"을 명시하고, 운영 DB에서 `prepare` run이 같은 (Goal, Task, attempt)에 둘 이상인 Task가 40개다. T-624는 attempt 1·2·3 각각에 `prepare`가 세 번씩 있다.

1-2. `core/store/runs.go:178` `Runs(ctx, ref, attempt)`는 `goal_id=? AND task_id=? AND attempt=?`로 번호가 같은 run을 모두 돌려준다. `core/engine/conflict.go:62` `attemptRoundCounts`가 이것을 `roundCounts`에 넘겨 `continue.kind`가 `conflict`·`conflict_unresolved`인 run을 세므로, T-624의 attempt 1·2·3은 시작부터 충돌 round가 2회(G-216 전 실패에서 남은 것)라 `openConflict`(`conflict.go:76`)가 `continue` 없이 `merge_conflict`로 attempt를 끝낸다. 같은 함수의 보통 round 수(`max_fix_rounds` 비교)도 같은 방식으로 부풀어, retry한 attempt는 수정 round 여유도 잃는다.

1-3. 같은 조회를 쓰는 production 호출이 13곳이다 (`conflict.go:63`, `goal_issue.go:144`, `head_sync.go:168`(성공한 gate 증거 조회), `lessons.go:203`, `lessons_pairs.go:62`, `main_merge.go:174`, `merge_continue.go:67`, `provider_entry.go:14`, `relevant_used.go:41`·`115`, `sync_notes.go:28`, `submit_scope.go:65`, `task_stop.go:81`). 모두 "이 attempt의 현재 실행에서 무슨 일이 있었나"를 묻는 자리이고 이전 retry의 실행을 섞을 이유가 없다. 단 `lessons.go:203`의 `lessonSnapshot`은 **같은 실행 안에서 중단된 prepare**가 남긴 lessons note(`lessons.go:77`)를 재시작한 prepare(`restart.go:85`)가 다시 써야 하므로, 경계를 "마지막 prepare"로 무조건 자르면 안 되고 1-4의 규칙을 그대로 따라야 한다. 재시작 복원은 이 조회를 쓰지 않는다: `restart.go:71`의 `runsAfterRetry`가 `Runs(…, nil)`(`budget.go:40`)을 읽어 마지막 retry note 이후로 자른 뒤 attempt·마지막 prepare 경계를 스스로 적용하고, `inherit.go:70`의 `after_abort` 읽기도 nil 조회다. 그래서 이 변경은 복원 경로를 건드리지 않는다.

1-4. 실행 경계는 이미 정의돼 있다. attempt-ledger(`core/store/attempt_ledger.go:159`·`198`)는 같은 (Goal, Task, attempt)의 run을 id 순으로 보며 `prepare` run에서 새 실행 행을 열되, 앞 구간의 run이 전부 `interrupted`이면(`onlyInterrupted`) 새 행을 열지 않고 잇는다. 조회도 같은 경계를 쓰면 된다.

## 2. 변경

`Store.Runs(ctx, ref, attempt)`에서 `attempt != nil`이면 그 번호의 run을 id 순으로 읽은 뒤 Go에서 자른다: run을 차례로 보며 `prepare`를 만났을 때 **현재 구간에 `status != "interrupted"`인 run이 하나라도 있으면** 그 prepare부터 새 구간을 시작하고(앞 구간은 버린다), 전부 interrupted면 구간을 잇는다. 마지막 구간을 돌려준다. `running`·`failed`·`succeeded`는 모두 비-interrupted다. `prepare`가 없으면(attempt 0의 goal_review·design·retro run 등) 전부 돌려준다. 호출자 13곳은 바꾸지 않는다. `Runs(ctx, ref, nil)`(전체)·`LatestTaskRuns`·attempt-ledger·retro는 바꾸지 않는다.

DESIGN §5(`05-storage.md`)의 runs 설명에 한 문장: "attempt 번호로 run을 조회하면 그 번호의 현재 실행만 돌려준다. 실행 경계는 attempt-ledger와 같다: `prepare` run은 앞 구간에 interrupted가 아닌 run이 있을 때만 새 실행을 연다 (`task retry`·reset 뒤 번호가 반복된다)". §17.32의 "attempt당 2회"에 "(현재 실행 기준)"을 덧붙인다.

## 3. 하지 않는 것

- attempt 번호 체계(retry 뒤 1부터)를 바꾸지 않는다. runs 스키마·새 열·백필은 없다.
- 충돌 round 한도(2회)·`max_fix_rounds` 의미·복원 로직·attempt-ledger의 분할 규칙은 바꾸지 않는다.
- 호출자별 보정·새 조회 함수·캐시는 넣지 않는다.

## 4. Task

1. **`runs-current-execution` — attempt run 조회가 마지막 prepare부터의 실행만 돌려준다** (production 약 5~15줄). 읽기: 이 설계 §0~3, DESIGN §5·§17.22-4·§17.32 한도, `core/store/runs.go` `Runs`/`runs`, `core/store/attempt_ledger.go:150~170`, `core/engine/conflict.go:36~78`. 부족한 것: 1-1~1-4. 완료 조건 테스트: `TestAttemptRunsCurrentExecution`(`core/store`, 기존 `newStore`·`addTasks`·`StartRun`/`FinishRun` fixture: 같은 (Goal, Task, attempt=1)에 `prepare→implement→capture(continue.kind:conflict)→prepare→implement→capture(conflict)→prepare→implement` 순으로 run을 넣으면 `Runs(ref, &1)`이 마지막 `prepare`부터 두 run만 id 순으로 돌려준다; `prepare(interrupted)→prepare(interrupted)→prepare→implement`이면 첫 prepare부터 넷 모두(중단 연속은 같은 실행); `prepare→implement(succeeded)→prepare(interrupted)→prepare→implement`이면 둘째 prepare부터 셋; attempt 0처럼 `prepare`가 없으면 전부; `Runs(ref, nil)`은 전부 그대로). `core/engine/conflict_test.go:280`의 기존 `TestConflictRoundsDoNotCountAsFixRounds`(`third_conflict_abort` 사례가 세 번째 충돌의 attempt 실패를 검사)에 "retry로 같은 번호 attempt가 반복되고 이전 실행에 충돌 round가 둘 있어도 새 실행의 첫 충돌은 round를 연다" 사례를 더한다. `docs/core/TESTS.md`의 core/store 절에 `AttemptRunsCurrentExecution`, core/engine 절에 `ConflictRoundsDoNotCountAsFixRounds`를 새로 적고(둘 다 지금 목록에 없다) `core/policy/tests_test.go`의 상한을 새 줄만큼 올린다 (test-contract §2의 계약 추가 조건). 변경 허용 경로: `core/store/runs.go`, `core/store/runs_test.go`, `core/engine/conflict_test.go`, `core/engine/`(해당 계약 테스트가 다른 파일에 있으면 그 파일만), `docs/core/design/05-storage.md`, `docs/core/design/17-32-conflict-round.md`, `docs/core/TESTS.md`, `core/policy/tests_test.go`. touches: `core/store/runs.go`, `core/store/runs_test.go`, `docs/core/design/05-storage.md`, `docs/core/TESTS.md`, `core/policy/tests_test.go`. deps: 없음.

   brief — 왜: retry 뒤 attempt 번호가 반복되는데 번호로 run을 조회해 이전 실행의 충돌·수정 round까지 세므로 retry한 attempt가 시작부터 한도에 걸린다. 무엇을: attempt 번호 조회가 마지막 prepare부터의 현재 실행만 돌려준다. 어떻게: `Store.Runs` 한 곳. 리뷰 전 필수 검사는 `go test ./core/store -run AttemptRuns -count=1`, `go test ./core/engine -run ConflictRoundsDoNotCountAsFixRounds -count=1`, `go test ./core/policy -count=1`이다.
