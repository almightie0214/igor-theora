# worker 안의 단언 실패를 즉시 실패로 바꾼다 (worker-exit-report)

테스트 대역이 엔진 worker 안에서 확인에 실패해도 worker를 끊지 않는다. 대역은 실패를 기록하고 오류를 돌려주며, worker는 완료를 알리고, 테스트는 이어지는 자기 확인에서 기록된 메시지와 함께 실패한다. 지금처럼 패키지 timeout(45분)까지 멈추거나 실패 메시지를 잃지 않는다.

## 0. 결과

사용자 요청(2026-10-28, 운영 세션): "T-1277 이 아까부터 계속 병합을 못하고있어. 확인해줘." 진단 뒤 "testProvider 스크립트 단언이 worker를 멈추는 결함을 후속 Goal 초안으로 써줘." 이어서 "1194랑 1215도 그렇네. 같은 원인인가보지?" 방향 결정: production goroutine을 고치는 안(초안 1·2판)과 테스트 대역을 고치는 안 가운데 "원인을 고치는게 맞지"(테스트 대역 쪽).

관찰(소스 프로젝트 DB, run 15516, T-1277 `switch-wait-implement` round 2의 병합 tree gate):

- `go run ./cmd/gatetest -timeout=45m …`가 `core/engine`에서 `panic: test timed out after 45m0s`로 끝났다. 멈춘 테스트는 `TestAssetReview/goal_fix/false`이고 멈춘 자리는 `goalAssetFixture` → `fixture.waitJobs` → `waitBackground`의 `select`다.
- timeout 덤프에 엔진 worker goroutine이 하나도 없었다. 기다리는 job의 worker는 이미 끝났는데 `done`에는 아무것도 오지 않았다.
- 그 job은 Goal review worker다. reviewer 스크립트(`goalAssetFixture`의 `goal-review/reviewer`)는 `goalAssetPath`로 manifest를 찾다가 없으면 `t.Fatalf`를 부른다. `testProvider.Complete`는 스크립트를 호출한 goroutine, 곧 엔진 worker에서 그대로 실행한다. `t.Fatalf`의 `runtime.Goexit`가 worker를 끝냈고, `startBackground`의 `j.done <- work(workCtx)`는 실행되지 않았다.
- 테스트는 끝나지 않았으므로 `t.Fatalf` 메시지도 출력되지 않았다.
- 같은 코드가 Task 쪽 gate(run 15497·15528)는 통과했고, `go test ./core/engine -run '^TestAssetReview$/^goal_fix$' -count=30`(운영 세션)도 30회 모두 통과했다. 부하가 걸린 병합 tree gate에서만 난 간헐 실패다.
- 비용: 병합 tree gate 45분, 그 뒤 fix round 15분과 재리뷰. 병합 tree gate는 한 번에 하나라서 뒤에 선 T-1194(run 15525, 08:46:45 시작)·T-1215(run 15529, 08:56:44 시작)도 그만큼 늦게 병합했다.

원인: 테스트 대역이 테스트 goroutine이 아닌 곳에서 `FailNow` 계열(`Fatal`·`Fatalf`·`FailNow`·`Skip`·`Skipf`·`SkipNow`)을 부른다. Go `testing` 문서는 이 호출을 테스트 goroutine에서만 허용한다. 다른 goroutine에서 부르면 그 goroutine만 `runtime.Goexit`로 끝나고, 그 goroutine이 보내야 할 완료·신호가 사라져 테스트는 test deadline까지 기다린다. production 코드는 `runtime.Goexit`를 부르지 않으므로, 끊기는 일은 대역에서만 생긴다. 초안 1·2판은 production goroutine마다 끊김을 견디게 했는데, 리뷰마다 견디지 못하는 자리가 더 나왔다(r1 3곳, r2 4곳). 끊김을 만드는 쪽이 아니라 받는 쪽을 고쳤기 때문이다.

결과:

1. 테스트 goroutine 밖에서 실행될 수 있는 대역(provider 스크립트, production이 부르는 interface 구현·callback·hook·transport)은 `FailNow` 계열을 직접이든 helper를 거쳐서든 부르지 않는다. 확인에 실패하면 `t.Errorf`로 기록하고, 그 호출의 오류(오류 반환이 없으면 그 경계의 실패 값)를 돌려준다. 테스트가 기다리는 신호를 보내는 대역은 확인 실패에도 그 신호를 보낸다.
2. `core/engine` provider 스크립트는 모두 `testProvider.Complete`를 거친다. 이 진입점은 스크립트를 따로 실행해, 스크립트가 반환하지 않고 끝나면(`runtime.Goexit`) 고정 오류(`script ended without result`)를 provider 오류로 돌려준다. 그래서 스크립트 352개(그중 44개가 `Fatal` 계열을 직접 또는 helper로 부른다)는 테스트가 기다리는 신호를 보내지 않는 한 고치지 않아도 worker를 끊지 않는다. 운영 세션 r3 리뷰가 확인한 대로, 이 오류는 agent에서 `internal_error`로 run을 끝내고 지금의 완료·wake 경로를 탄다.
3. 관찰된 경우는 이렇게 끝난다. reviewer 스크립트의 `t.Fatalf`는 실패를 기록한 뒤 진입점에서 오류가 되고, Goal review run이 실패로 끝나 job이 완료를 알린다. `fixture.waitJobs`가 반환하고, `goalAssetFixture`의 다음 확인(`initial Goal review`)이 테스트 goroutine에서 실패해 테스트가 끝난다. 기록된 메시지는 모두 출력된다.
4. DESIGN §3.3이 이 규칙을 적는다.

확인:

- 착륙 전(implementer·gate): §4 Task의 완료 조건 테스트와 checks.
- 착륙 뒤(운영 세션): 다음 1주일 gate 기록에서 45분 timeout으로 끝난 `core/engine` 묶음이 없는지 본다. 단언 실패가 나오면 그 메시지가 gate 원문에 남는지 본다. 결과는 `.theora/evidence/worker-exit-report/`에 남긴다.

## 1. 부족한 것

1. `testProvider.Complete`(`core/engine/fixture_test.go`)는 스크립트 `f(ctx, req, n)`를 호출한 goroutine에서 그대로 실행한다. 스크립트 안의 `FailNow` 계열이 엔진 worker를 끝낸다.
2. 스크립트 진입점을 거치지 않거나, 진입점을 거쳐도 테스트가 기다리는 신호를 보내는 대역 가운데 `FailNow` 계열을 부르는 것이 있다.
   - 진입점을 거치지 않는 예: `core/engine`의 `adjacentGate.Run`·`affectedGate.Run`(gate는 attempt worker에서 돈다), `core/agent`의 `cancellationProvider.Complete`, `cmd/theora`의 `compactLockWriter.Write`(여러 goroutine의 로그 기록).
   - 신호를 보내는 예: `crossRoleCurator`(`contract_lessons_shared_test.go`)는 `close(entered)` 전에 `sharedPairFile`을 부르고, 이 helper는 파일 읽기 실패에 `t.Fatal`을 부른다. 진입점이 끊김을 오류로 바꿔도 `entered`는 닫히지 않아 `checkCrossRoleHandoff`의 `awaitSignal(entered)`가 deadline까지 기다린다.
   - 운영 세션이 `core/**`·`cmd/**`의 `_test.go`를 AST로 훑은 결과, 메서드 안이나 `t.Run`·`t.Cleanup` 인자가 아닌 함수 리터럴 안의 `FailNow` 계열 직접 호출이 366곳이다(helper를 거친 호출은 따로 따라가야 한다). 대부분은 테스트 goroutine에서 도는 fixture helper다. production 필드·인자로 넘겨지는 함수 리터럴(`opts.launch` 49곳, `Spec`의 `Sink`·`Delegate`·`Look`·`RecordDecision`·`Assistant.Ask` 등, `signals.query`, `c.projectAdd` 등)은 production 호출자를 따라가야 실행 goroutine이 정해진다.
3. DESIGN §3.3 세 층 항목은 동기화 수단만 정하고, 대역이 어디서 `FailNow`를 불러도 되는지는 정하지 않는다.

## 2. 변경

1. **규칙(DESIGN §3.3 세 층 항목).** `FailNow` 계열은 테스트 goroutine에서만 부른다. production에 넘기는 대역(interface 구현·callback·hook·transport·provider 스크립트)은 직접이든 helper를 거쳐서든 `FailNow` 계열을 부르지 않는다. 확인 실패는 `t.Errorf`로 기록하고 오류를 돌려주며, 테스트가 기다리는 신호는 확인 실패에도 보낸다. 이유: 다른 goroutine의 `FailNow`는 그 goroutine만 끝내서, 그 goroutine이 보낼 완료·신호를 기다리는 쪽이 test deadline까지 멈추고 메시지를 잃는다. 공용 진입점이 끊김을 오류로 바꾸는 경우(§2-2)는 신호를 보내지 않는 대역에 한해 이 규칙을 대신한다.
2. **스크립트 진입점.** `testProvider.Complete`는 잠금 밖에서 스크립트를 새 goroutine으로 실행하고 반환까지 기다린다. 스크립트 goroutine은 첫머리 `defer`로 결과를 보낸다. 정상 반환이면 스크립트의 응답·오류를, 반환 없이 끝나면 고정 오류를 보낸다. 스크립트에 넘기는 `ctx`·요청·횟수와 호출 기록(`requests`·`counts`), 스크립트끼리의 동시 실행은 지금과 같다.
3. **나머지 대역.** 다음 방법으로 후보를 모두 뽑아 §2-1 규칙으로 바꾼다.
   - 후보: 메서드와, `t.Run`·`t.Cleanup` 인자가 아닌 함수 리터럴 안의 `FailNow` 계열 호출. 같은 패키지 helper를 거쳐 `FailNow` 계열에 이르는 호출도 포함한다(`goalAssetPath`·`sharedPairFile` 등).
   - 각 후보는 production 호출자를 따라가, production이 만든 goroutine에서 실행될 수 있으면 바꾼다. 진입점(§2-2)을 거치는 스크립트는 테스트가 기다리는 신호(channel 송신·`close`)를 보낼 때만 바꾼다.
   - helper는 대역 안에서 쓰는 경우에 한해 오류를 돌려주는 형태(또는 `t.Errorf` 뒤 빈 값)를 쓴다. 테스트 goroutine에서 쓰는 자리는 그대로 둔다.
   - 분류 결과(바꾼 것과 테스트 goroutine에서만 도는 것)를 `record_decision`에 남긴다.
4. fixture의 대기 함수(`fixture.until`·`fixture.waitJobs`·`awaitSignal`)와 Cleanup은 바꾸지 않는다.

## 3. 제외

1. 처음 실패한 `TestAssetReview/goal_fix/false` 단언(`goalAssetPath`의 manifest 누락)의 원인. 이 Goal이 착륙하면 다시 날 때 메시지가 gate 원문에 남는다. 원인 수정은 그 메시지를 근거로 따로 한다.
2. production goroutine을 `runtime.Goexit`에 견디게 하는 변경(초안 1·2판). production에는 끊김을 만드는 코드가 없다.
3. fixture 대기가 기록된 실패를 보고 멈추게 하는 변경(초안 3판 §2-3). 대기 함수는 테스트가 만든 goroutine(`checkCacheJoin`)과 Cleanup에서도 돌아, 거기서 `FailNow`하면 새 신호 누락과 정리 생략이 생긴다(r3 지적 1~3). 또한 엔진 회귀로 조건이 성립하지 않을 때 deadline까지 기다리는 것은 대역의 끊김과 별개로 모든 회귀에 해당하는 대기 방식의 성질이다. 이 Goal의 원인(대역의 끊김)은 §2-1·2-2로 없어진다.
4. `core/policy` 기계 검사. 대역이 어느 goroutine에서 실행되는지는 production 호출자를 따라가야 정해져 문장 모양으로 판정할 수 없다. 규칙은 §2-1과 리뷰로 지킨다.
5. `t.Failed()`를 시간 간격으로 보는 감시 goroutine(DESIGN §3.3 폴링 금지)과 gate 패키지 timeout(45분) 조정.

## 4. Task

1. **`double-fail-report` — 대역 실패를 worker 끊김 대신 오류로 돌려준다** (~250) — 읽을 것: DESIGN §3.3·§4.5·§15.3, 이 설계 §0~3. Gaps: 1, 2, 3. Completion-condition tests: `TestRestart`에 표 한 줄을 더한다. Goal review reviewer 스크립트가 `runtime.Goexit()`로 끝나면 Goal review run이 고정 오류를 담아 실패로 끝나고, job이 완료를 알려 `fixture.waitJobs`가 반환한다. §2-2 진입점이 없으면 이 줄은 `waitJobs`에서 test deadline까지 멈춰 실패한다. §2-3의 대역 변환은 테스트 코드 자체의 수정이라 별도 테스트를 두지 않고, 바꾼 대역을 쓰는 기존 테스트가 그대로 통과하는지로 본다. Allowed paths: `core/engine/`, `core/agent/`, `cmd/theora/`, `docs/core/design/03-budgets.md`, `docs/core/TESTS.md`. 넓은 접두는 §2-3에서 바꿀 대역 파일이 `_test.go` 여러 곳에 흩어져 있기 때문이며, production 파일은 바꾸지 않는다. touches: `docs/core/design/03-budgets.md`. checks: `go test ./core/engine -run ^TestRestart$ -count=1`. deps: none.

   brief — why: 대역이 worker 안에서 `FailNow`를 부르면 worker가 끊겨 테스트가 45분 동안 멈추고 메시지를 잃으며, 뒤의 병합도 그만큼 밀린다. what: 대역의 확인 실패는 오류로 돌아오고, worker는 완료를 알리며, 테스트는 자기 확인에서 기록된 메시지와 함께 실패한다. how: 스크립트 진입점 `testProvider.Complete`가 끊김을 오류로 바꾸고, 나머지 대역은 같은 규칙으로 바꾸며, production 코드와 fixture 대기는 바꾸지 않는다.
