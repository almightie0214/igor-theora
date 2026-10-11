# 테스트 대기를 총 시간이 아니라 무진전으로 판정한다 (until-progress)

이 파일이 이 Goal의 설계 정본이다.

## 0. 관측 (2026-10-12)

- `core/engine/fixture_test.go`의 `until`·`waitJobs`는 60 s 타이머 하나로 조건을 기다리고, `awaitSignal`도 60 s다. 이 값은 "엔진이 멈췄는가"를 잡으려는 것인데 실제로는 "조건까지 총 60 s 안에 끝나는가"로 동작한다.
- gate 셋이 동시에 돌던 2026-10-12 00시대에 `TestE2ELandFixLimit`이 gate 3032·3041·3049에서 연속으로 이 타이머에 걸렸다. 실패 로그는 Task가 done이고 MergedCommit도 있는 상태, 즉 진행 중인데 느린 상태였다. 같은 후보가 혼자 돌면 통과한다 (G-107·G-110의 implementer 보고도 같다: 단독 26~71 s 통과, 부하에서 80~90 s 실패).
- 병합 tree gate에서 이 flake가 나면 round가 후보 gate·리뷰·병합·병합 gate를 전부 다시 돈다 (별도 Goal `merged-round-direct`). 이 Goal은 flake 자체를 없앤다.

**결정 (사용자, 2026-10-12).** 대기 조건을 "총 60 s"에서 "60 s 동안 아무 진전이 없을 때만 실패"로 바꾼다. 부하로 느린 것은 통과하고, 진짜 멈춤은 지금처럼 60 s 뒤에 실패한다. 테스트 코드만 바뀐다. 전체 상한은 `go test -timeout=25m`이 지키며, 그 아래에 harness 자체의 상한 10분을 둔다 (진전이 끝없이 이어지는 루프를 패키지 timeout 전에 잡는다).

## 1. 설계

1. **순수 함수.** `fixture_test.go`에 `waitProgress(check func() bool, progress func() int, step func(), window, limit time.Duration) error`를 둔다. `step`(fixture의 `tick`)을 부르고 `check`가 참이면 nil. `progress()` 값이 마지막으로 바뀐 때부터 `window`가 지나면 `errNoProgress`(문구 "no progress for <window>"), 시작부터 `limit`이 지나면 `errWaitLimit`(문구 "wait limit <limit> exceeded"). 폴링 간격은 지금과 같은 5 ms. 시간은 실제 시계다 (fixture의 `testClock`이 아니다 — 엔진 goroutine의 실제 진행을 기다리는 것이므로).
2. **진전 신호.** `progress`는 `len(f.log.String()) + f.provider.requestCount()`다. 엔진은 stage 시작·종료·경고를 모두 `f.log`에 쓰므로 길이가 자라면 진전이다. provider 요청 수는 scripted provider가 호출될 때 는다. 두 값의 합이 바뀌면 진전이다. (`store` 조회는 넣지 않는다 — 5 ms마다 sqlite를 읽는 것은 부하다.)
3. **적용.** `until`은 `waitProgress(check, f.progress, f.tick, 60*time.Second, 10*time.Minute)`를 부르고, 오류면 지금과 같은 `f.t.Fatalf("engine condition timed out (%v); tasks=%+v logs=%s", err, …)`. `waitJobs`도 같은 함수를 쓴다 (check = pending 없음, step = 아무것도 안 함). `awaitSignal(t, ch)`은 채널 하나를 기다리는 것이라 그대로 두되 60 s → `window`와 같은 값으로 두고 함수 하나의 상수 `waitWindow = 60 * time.Second`를 셋이 공유한다. 자식 프로세스 쪽(`waitMergedGate`·`writeChildHeartbeats`)의 60 s는 gate 자식의 수명이라 건드리지 않는다.
4. **메시지.** 실패 메시지에 어느 쪽인지(no progress / wait limit)와 마지막 진전 뒤 경과 시간을 넣는다. flake 조사 때 "느렸다"와 "멈췄다"를 로그만으로 구분하기 위해서다.
5. **바꾸지 않는 것.** 테스트의 단언·케이스·`t.Parallel`·타이머 값 60 s. `cmd/theora`·`core/release`의 대기 함수는 이 Goal 밖이다 (같은 증상이 나면 같은 함수를 옮겨 쓴다).

## 2. 완료 조건

- `TestWaitProgressFailsOnlyWithoutProgress` (`core/engine`, 순수 함수에 짧은 값으로): (a) `window=50ms, limit=2s`에서 `progress`가 20 ms마다 증가하고 `check`가 300 ms 뒤 참이 되면 nil을 돌려주고 300 ms 이상 걸린다. (b) `progress`가 고정이면 약 50 ms 뒤 `errNoProgress`. (c) `progress`가 계속 증가해도 `check`가 영영 거짓이면 `limit`(200 ms로)에 `errWaitLimit`.
- `TestUntilReportsProgressKind`: fixture의 `until`이 실패할 때 메시지에 "no progress for" 또는 "wait limit"이 들어간다 (`f.t`를 기록용 `testing.TB` 대체물로 바꾸지 않는다 — `until`의 메시지 조립을 `untilMessage(err, …) string`으로 떼어 그 함수를 검사한다).
- 기존 `core/engine` 테스트는 고치지 않고 통과. gate exit 0.
- 변경 허용 경로: `core/engine/fixture_test.go`, 새 `core/engine/wait_progress_test.go`. touches: `core/engine/fixture_test.go`, `core/engine/wait_progress_test.go`.

## 3. 측정

착륙 뒤 운영 세션이 gate 30회에서 `fixture_test.go`의 "engine condition timed out" 실패 수를 센다. 기대는 "no progress" 사유만 남고 부하성 실패는 0이다. 수치는 이 절에 적는다.
