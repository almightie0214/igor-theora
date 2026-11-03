# 엔진 테스트 멈춤을 시간 대신 상태로 끊는다 (engine-test-stall)

엔진 테스트에서 기대 상태가 오지 않을 때 패키지 마감(25~45분)까지 기다리지 않는다. 막히면 막힌 goroutine 스택을, 되풀이하면 반복 이력과 run 상태를 남기고 바로 실패한다. 대기를 끝내는 수단으로 시간 상한을 쓰지 않는다.

## 0. 결과

사용자는 2026-11-02 T-1460(cleanup-engine-restart/failure-chooser)이 17:33에 시작해 22:50에도 implement 중인 이유를 물었다. 진단 결과 5시간 20분 중 약 3시간은 구현 중 바뀐 엔진 코드 때문에 멈춘 테스트를 패키지 timeout까지 기다린 시간이었다(§1-1). 사용자는 "'영원히 도는것을 방지'하기 위해 영원히 반복하게 만들고 있는것 같아"라고 지적했다. 그리고 테스트별 짧은 시간 상한 대신 멈춤 감지로 바꾸기로 결정했다(사용자 원문: "멈춤 감지로 교체"). 이 문서는 미등록 Goal 초안이다. 등록은 독립 설계 검토 PASS와 사람의 등록 요청 뒤에 한다.

완료 후 관찰 가능한 결과:

1. 엔진 fixture를 쓰는 모든 테스트는 `testing/synctest` bubble 안에서 돈다. 엔진·대역·테스트가 모두 durable하게 막히면 시간 마감을 기다리지 않고 deadlock으로 실패하고, 막힌 goroutine 스택이 나온다. 막히는 경우는 할 일 없는 엔진, 테스트 신호를 기다리는 스크립트, 서로 기다림이다. probe에서는 0.05~0.22초 걸렸다(§1-3).
2. 엔진이 되풀이하며 기대 상태를 만들지 못하면 fixture가 센 엔진 활동(wake와 provider 호출)이 상한을 넘는 순간 실패가 기록되고 엔진이 멈춘다. 실패 문장에는 활동 수, 최근 활동 이력, Task별 run 목록(id·stage·status·failure)이 들어간다. 테스트가 `until` 안에서 기다리든 밖에서 기다리든 같다.
3. 엔진 테스트는 실제 소켓을 쓰지 않는다. 엔진의 연결(check serve 포트 확보·준비 확인, URL MCP)은 `Deps`의 listen·dial 주입점을 거치고, 기본값은 지금 동작과 같다. 테스트는 그 주입점에 메모리 네트워크를 넣는다. 메모리 네트워크 주소는 존재할 수 없는 포트(65536 이상)를 쓴다. 그래서 메모리 주소로 향하는 연결이 주입점을 거치지 않으면, 어느 패키지에서 오든 I/O 없이 즉시 실패해 드러난다. 대역 서버는 메모리 네트워크의 생성 함수로만 만든다.
4. 엔진 fixture 대기(`until`·`awaitSignal`·`waitJobs`)에는 `t.Deadline()`에서 온 마감이 없다. 정상 흐름의 결과와 테스트 판정은 지금과 같다. 새 대역 계층이나 테스트마다 늘어나는 자원은 없으므로, `go test ./core/engine -count=1` 시간은 바꾸기 전과 같거나 짧다. 활동 계수는 정수 증가이고, 메모리 네트워크는 loopback 소켓보다 가볍다. 각 Task는 바꾸기 전후 시간을 submit에 적는다.
5. bubble 밖에서 만든 fixture는 그 테스트가 끝날 때 실패한다. 그래서 나중에 더한 테스트도 1~4를 벗어나지 않는다.

검증 담당:

- 리뷰 전: 각 Task checks와 gate(전체 검사는 gate가 한다), 독립 리뷰. 구현자는 일시 probe 테스트로 다음을 재현하고, 각 실패 메시지 원문과 걸린 시간을 submit에 적는다. probe는 커밋하지 않는다.
  - Task 1: 엔진이 할 일 없이 멈춤, 스크립트가 영원히 막힘, `awaitSignal`로 기다리는 동안 엔진이 되풀이함, bubble 밖 fixture.
  - Task 2: 대역 서버가 살아 있는 채로 신호가 오지 않는 경우, 주입점을 거치지 않은 연결(기본 client·`codex.Judge` 기본 client)이 즉시 `invalid port`로 실패하는 경우.
- 착륙 뒤 운영 관찰(운영 세션): 다음 엔진 Goal 몇 개의 implement run 기록에서, `core/engine` 테스트가 `test timed out`으로 끝난 tool_result가 없는지 확인하고 `.theora/evidence/engine-test-stall/`에 남긴다.

## 1. 부족한 것

1-1. 사례(운영 DB 읽기 전용 조회, run 18718). T-1460 구현자의 `go test ./core/engine`이 열 번 시간 초과로 끝났다. 30분 도구 상한에 세 번, 25분·20분·20분·8분×3 timeout에 여섯 번, 2분짜리 집중 실행에 한 번이다. 정상이면 이 패키지는 68~82초에 끝난다. 덤프는 두 종류였다.
- 반복: `runAttempt → fail → failureChoice → returnAttempt → splitDecision → attemptAdvice`가 되풀이됐다. goroutine 번호가 4,300만까지 올라갔다(TestAssetPublication/rejected).
- 서로 기다림: advisor 실행은 가짜 provider 응답을 기다렸다. 스크립트는 버퍼가 찬 테스트 채널에 보내려고 막혔고, 테스트는 `fixture.until`에서 엔진 알림을 기다렸다(TestFreshAttempt).

스택은 있었지만 Task·run 상태와 반복 이력은 정리돼 나오지 않았다. 구현자는 timeout 값만 바꿔 같은 명령을 다시 실행했다.

1-2. 원인. `core/engine/fixture_gate_test.go`의 `testContext`는 fixture 대기 마감을 `t.Deadline()`, 곧 `go test -timeout` 전체 마감으로 정한다. `fixture_test.go`의 `until`·`waitJobs`와 `awaitSignal`은 그 마감까지 기다린다. 대기를 끝내는 수단이 시간뿐이라서, 올 수 없는 상태도 시간이 다 될 때까지 기다리고, 멈춘 테스트 하나가 패키지 시간을 전부 쓴다.

1-3. 막힘 감지 수단. Go 1.26 `testing/synctest`의 `synctest.Test`는 bubble 안 goroutine이 모두 durable하게 막히면 시간 마감 없이 `deadlock: all goroutines in bubble are blocked`로 실패하고 스택을 낸다. 남은 bubble timer는 가짜 시간으로 즉시 진행된다. 저장소는 이미 `cmd/theora`(`ui_lifecycle_contract_test.go` 등)에서 이것을 쓴다.

probe 측정(2026-11-02~03, main 482aec3e4·65670dc16, 커밋하지 않은 일시 테스트, 독립 리뷰어 재확인 포함):
- bubble 안에서 `newFixture`에 `f.done()`을 돌리면 통과한다. 재시작·script 종료·병렬 subtest·채팅·advisor·HTTP timeout 표본도 통과했다. 실제 SQLite와 `database/sql` goroutine도 bubble 안에서 생성·정리된다.
- 조건이 끝내 참이 되지 않는 `until`은 0.06~0.22초에, 스크립트가 영원히 막힌 `done`은 0.10~0.14초에 deadlock으로 실패하고 스택이 나왔다.
- 메모리 listener를 넣은 HTTP 대역 서버가 살아 있는 채로 신호가 오지 않는 경우도 0.05초에 deadlock으로 실패했다.
- 다른 goroutine에서 `t.Errorf`로 기록한 문장은 뒤이은 deadlock 패닉 앞에 그대로 출력된다.

Go 문서의 제약:
- bubble 안의 `T`는 `Run`·`Parallel`·`Deadline`을 부르면 안 된다.
- 네트워크 I/O, 시스템 호출, `sync.Mutex` 대기, bubble 밖에서 만든 채널은 durable 막힘이 아니다. 문서는 네트워크 대신 가짜 네트워크를 쓰라고 한다.
- `synctest.Test`는 bubble 안 goroutine이 모두 끝나야 반환하고, Cleanup은 bubble 안에서 반환 직전에 돈다.

1-4. 실제 소켓. 소켓이 하나라도 살아 있으면 그 테스트는 1-3의 감지를 받지 못한다.
- 테스트 쪽에서 소켓을 여는 엔진 테스트는 다섯 파일이다: `contract_assistant_test.go`, `contract_check_mcp_test.go`, `contract_judge_usage_test.go`, `contract_landing_check_test.go`, `language_talk_contract_test.go`. `httptest.NewServer`뿐 아니라 `httptest.NewUnstartedServer`도 생성 즉시 TCP listener를 연다. 그 뒤 `Listener`를 바꿔 넣어도 원래 listener는 닫히지 않는다.
- production 쪽에서 소켓을 만드는 곳은 세 곳이다.
  - `core/engine/check.go`의 `startCheckServe`: 대역 프로세스를 띄우기 전에 `net.Listen`으로 빈 포트를 얻는다.
  - 같은 파일의 `waitCheckServe`: 자기 `http.Client`를 기본 transport로 만든다.
  - `core/agent/mcp.go`의 `mcpBearer.RoundTrip`: `http.DefaultTransport`를 쓴다. 엔진이 만드는 URL MCP 서버 목록은 `core/engine/mcp.go`의 `runMCPServers`(check·stage가 사용)와 `designer.go`의 설계자 MCP 연결에서 나온다.
- `codex.Judge`는 이미 `HTTP`를 주입받는다.

이 목록은 네 라운드에 걸쳐 사람이 이름으로 찾은 결과이고, 라운드마다 빠진 곳이 나왔다. 호출 이름 목록, 객체 생성 표현 목록, 금지 심볼 참조로 차례로 넓혔지만, 독립 리뷰는 매번 통과하는 형태를 찾았다. 빈 `http.Transport` client, `codex.Judge`의 기본 client, `codex.NewClient`, reflection이다. 원인은 소켓을 여는 코드 형태를 나열한 데 있다. 형태는 끝없이 늘어날 수 있다.

형태 대신 환경을 바꾼다. probe(2026-11-03, Go 1.26 Windows)에서 `127.0.0.1:70001` 주소는 기본 client, 빈 transport client, `net.Dial` 모두에서 I/O 없이 즉시 `dial tcp: address 70001: invalid port`로 실패했다. 주입한 dial은 같은 주소 문자열을 그대로 받아 메모리 연결로 정상 통신했다. 그래서 테스트가 대역 주소를 이런 포트로만 주면, 주입점을 거치지 않은 client 연결은 어떤 경로든 성공할 수 없다.

포트 규칙이 막는 것은 주어진 메모리 주소로 향하는 연결이다. 테스트가 다른 주소에 실제 listener를 직접 여는 것까지 막지는 않는다. 이것을 기계 검사로 막으려고 금지 import·호출 목록을 두면 같은 문제가 되풀이된다. 독립 리뷰는 `crypto/tls.Listen`이 `net`·`httptest`·`ListenAndServe` 목록을 통과해 실제 listener를 여는 것을 확인했다. 엔진 테스트가 실제 listener를 열던 원인은 메모리 대안이 없었다는 데 있다. 그래서 이 Goal은 메모리 네트워크를 대역 서버의 유일한 생성 함수로 제공하고, 규칙과 이유를 skill 문서에 적는다. 테스트 쪽 listener 금지 목록은 두지 않는다. 새 테스트가 실제 listener를 열면 그 테스트만 막힘 감지를 받지 못하고, 이것은 리뷰가 본다.

1-5. 반복 감지 위치. bubble은 반복을 감지하지 못한다(돌고 있는 goroutine이 있다). scheduler의 `until` tick은 공통 지점이 아니다. `awaitSignal`·`waitJobs`는 tick하지 않고, `waitLandingError`와 `Engine.Run`은 스스로 `Tick`을 부르며, advisor 큐·채팅·설계자 루프·retro·build worker는 시작 뒤 독립적으로 돈다. 독립 리뷰가 이 경로들을 확인했다. advisor·채팅·설계자·retro는 provider 호출이나 완료 wake를, build는 완료 wake를 내고, `Engine.Run`·`waitLandingError`의 반복 대기도 wake를 소비한다. 그래서 엔진 일이 fixture로 나오는 두 지점, `Deps.AfterWake`와 `testProvider.Complete`를 센다.

측정(엔진 패키지 전체): fixture 하나의 wake+provider 합은 최대 87이었다(1,244개 fixture, 리뷰어 재측정 1,159개도 87; TestGoalReview/GoalReviewFixNarrowsTouches). 리뷰어 probe에서 `until` 밖 provider 반복은 활동 1001에서 실패·취소됐고, job 합류와 store 정리도 끝났다.

기준으로 쓸 수 없는 것도 측정했다.
- fake Git 호출 수: 정상에서도 1,271까지 간다.
- 같은 Task·attempt·round·stage의 run이 다시 생기는 것: 재시작·재개 테스트에서 정상적으로 259번 생겼다.

1-6. 대기 context. fixture는 이미 목적별로 context 둘을 가진다.
- `f.ctx`(엔진 context): 엔진이 쓰고 `until`이 기다린다.
- `f.waitCtx`(합류 context): `waitJobs`와 `awaitSignal`이 쓴다.

`checkChatStandby("shutdown")`·`checkLaneCancelAll`처럼 테스트가 `f.cancel()` 뒤 worker 종료를 `awaitSignal`로 확인하는 경우가 있으므로 이 구분은 그대로 둔다. 반복 판정은 실패를 기록하고 엔진 context만 취소하면 된다. 그러면 `until`은 취소로 끝나고, 기대 신호를 `awaitSignal`로 기다리던 테스트는 엔진이 멈춘 뒤 deadlock으로 끝난다. 두 경우 모두 기록된 판정 문장이 출력된다(§1-3 측정).

1-7. bubble 판별. 공개 `synctest` API에는 bubble 소속을 묻는 함수가 없다.
- `synctest.Wait`는 bubble 밖에서 panic하지만, 안에서는 다른 goroutine이 막힐 때까지 기다린다.
- bubble 시계 시작점(2000-01-01)을 `time.Now()`로 보는 방법은 `core/policy`의 `checkClock`(engine·agent 테스트 파일 포함 직접 시간 호출 금지)에 걸린다.

fixture Cleanup에서 엔진 취소와 job 합류가 끝난 뒤에는 기다릴 일이 남아 있지 않다. 그때 `synctest.Wait`를 부르면 동기화 부작용이 없다. probe에서 bubble 밖은 `goroutine is not in a bubble`로 실패했고, 안은 통과했다.

## 2. Task

### 1. `fixture-bubble` — 엔진 fixture 테스트를 synctest bubble에서 돌리고 반복을 엔진 활동 수로 끊는다

규모: production 0줄. 테스트 진입부 기계 변환(스크립트)과 fixture 수십 줄. 읽기: 이 설계 §0~§1, `roles/implementer/skills/engine-tests.md`, `go doc testing/synctest`, `docs/wiki/gate-and-quality-rules.md`의 worker-exit-report 절.

- **마감 제거:** `testContext`에서 `t.Deadline()` 마감을 지운다. `f.ctx`(엔진)와 `f.waitCtx`(합류)의 쓰임은 지금과 같다(§1-6).
- **반복 판정:** fixture는 `Deps.AfterWake` 호출과 `testProvider.Complete` 호출을 엔진 활동으로 센다. 활동마다 짧은 이름(wake, provider 요청 key)을 최근 몇 개까지 기억한다. 합이 상한 1000을 넘으면 한 번만 다음을 한다.
  - 실패 문장을 `t.Errorf`로 기록한다. 문장에는 활동 수, 최근 활동 이름, fixture Goal의 Task별 run 목록이 들어간다.
  - `f.cancel()`로 엔진 context를 취소한다.

  상한의 근거는 §1-5의 정상 최대 87이다. 이 판정은 엔진 goroutine에서 일어나므로 `FailNow` 계열을 부르지 않는다(worker-exit-report 규칙). `until`의 취소 실패 문장도 로그 전체 대신 run 목록과 로그 끝부분을 싣는다.
- **bubble 판별:** fixture Cleanup에서 엔진 취소와 job 합류가 끝난 뒤 `synctest.Wait`를 부른다. panic하면(bubble 밖) recover해서 "engine fixture must run inside synctest.Test" 실패를 기록한다. 이유는 주석 한 줄로 적는다.
- **진입점 변환:** fixture를 만드는 모든 엔진 테스트 진입점(`Test*` 함수 또는 `t.Run`에 넘기는 함수)을 `synctest.Test`로 감싼다. 변환은 go/ast 스크립트로 하고 본문을 다시 들여쓰지 않는다. 예를 들어 `func TestX(t *testing.T) { synctest.Test(t, testX) }`와 이름만 바꾼 본문 함수로 나누거나, `t.Run` 인자를 감싼다. 스크립트가 자동으로 바꿀 수 없는 진입점은 사람이 고치고, 그 목록과 이유를 submit에 적는다.
  - `t.Parallel()`은 bubble 진입 전, 감싸는 쪽에서 부른다.
  - fixture 하나를 여러 subtest가 나눠 쓰는 테스트는 subtest마다 fixture를 만든다.
  - fixture를 만들고 `t.Run`도 부르는 부모 본문은 검증까지 leaf로 옮긴다.
  - closure가 잡는 채널·context·fixture는 bubble 안에서 만들어지게 옮긴다.
- **skill 문서:** `roles/implementer/skills/engine-tests.md`의 "Wait for events" 절을 새 동작으로 고친다. 담을 내용:
  - fixture 테스트는 bubble 안에서 만들고, `t.Parallel`은 bubble 밖에서 부른다.
  - 막힘은 deadlock 실패와 스택으로, 반복은 활동 수 실패와 이력·run 목록으로 나온다.
  - timeout을 늘려 다시 실행하지 않는다.
  - "Fixture waits share the context derived from `t.Deadline()`" 문장은 지운다.

§1-4의 소켓 테스트 다섯 파일도 이 Task에서 bubble로 감싼다. 그 테스트들은 Task 2 전까지 막힘 감지는 받지 못하지만, 반복 판정과 정상 통과는 받는다.

bubble 안에서 처음 드러나는 실패가 있으면 그 원인을 고친다. 예: 끝나지 않는 goroutine, `Goexit`로 신호를 잃는 대역, bubble 밖 채널 공유. 단언을 약하게 하거나 테스트를 bubble 밖으로 빼서 피하지 않는다. production 코드에서 원인이 나오면 고치지 말고 그 테스트와 원인을 보고한다. 전체 검사는 gate가 한다.

checks: `go vet ./core/engine`, `go test ./core/engine -count=1`.

allowed: `core/engine/`(`_test.go` 파일만), `roles/implementer/skills/engine-tests.md`.

touches: `core/engine/`, `roles/implementer/skills/engine-tests.md`.

deps: 없음.

### 2. `network-seam` — 엔진 연결을 주입점으로 모으고 테스트는 메모리 네트워크를 쓴다

규모: production 약 30줄, 테스트 수십 줄. 읽기: 이 설계 §1-3·§1-4, Task 1의 결과.

- **주입점:** 엔진 `Deps`에 네트워크 함수 두 개를 둔다: listen(`network, address`)과 dial(`ctx, network, address`). 비어 있으면 `net.Listen`과 `net.Dialer.DialContext`, 곧 지금 동작을 쓴다.
  - `startCheckServe`의 빈 포트 확보는 listen을 쓴다.
  - `waitCheckServe`의 HTTP client는 dial이 주입됐으면 그 dial을 쓰는 transport를, 아니면 지금처럼 기본 transport를 쓴다. redirect 규칙은 같다.
  - `core/agent`의 `MCPServer`에 `http.RoundTripper` 필드를 둔다. `mcpBearer.RoundTrip`은 그것이 있으면 그것을, 없으면 `http.DefaultTransport`를 쓴다.
  - 엔진이 URL MCP 서버 목록을 만드는 모든 곳(`runMCPServers`를 쓰는 check·stage, `designer.go`의 MCP 연결)은 dial이 주입됐을 때 그 dial로 만든 transport를 각 `MCPServer`에 넣는다. 한 함수로 모은다.
- **메모리 네트워크(테스트):** `core/engine/memory_network_test.go` 한 파일에 둔다.
  - 주소: `127.0.0.1:<65536 이상의 포트>`. fixture마다 차례로 나눠 준다.
  - listener: `Accept`가 bubble 안 채널에서 연결을 받는다. dial: `net.Pipe`로 연결 쌍을 만들어 한쪽을 그 주소의 listener에 넘긴다. 모르는 주소는 즉시 오류다.
  - 엔진 fixture는 이 listen·dial을 `Deps`에 넣는다.
  - 대역 서버는 이 파일의 생성 함수가 메모리 listener와 `http.Server`로 만든다. 다섯 테스트 파일은 핸들러만 넘긴다. 핸들러 코드는 바꾸지 않는다.
  - judge 대역용 `http.Client`(메모리 dial transport)도 이 파일이 만든다.
- **테스트 전환:** §1-4의 다섯 파일을 메모리 네트워크로 바꾼다.
  - 테스트가 `agent.OpenMCP`를 직접 부르는 곳은 `MCPServer`의 transport를 넣는다.
  - `contract_landing_check_test.go`의 대역 check 프로세스는 엔진이 listen으로 정한 주소의 메모리 listener를 쓴다.
- **skill 문서:** Task 1이 고친 `roles/implementer/skills/engine-tests.md`에 한 줄을 더한다. 엔진 테스트의 대역 서버와 연결은 `memory_network_test.go`의 함수로만 만들고, 실제 listener는 열지 않는다. 이유는 실제 I/O 대기는 durable 막힘이 아니라서 그 테스트의 막힘 감지가 사라지기 때문이다.
- `core/agent`의 기존 MCP 테스트가 transport 없는 기본 경로를 계속 검사하는지 확인한다. 빠졌으면 기본 경로 사례를 그 테스트 표에 더한다.

checks: `go vet ./core/engine ./core/agent`, `go test ./core/engine -count=1`, `go test ./core/agent -run MCP -count=1`.

allowed: `core/engine/`, `core/agent/mcp.go`, `core/agent/`(`_test.go` 파일), `roles/implementer/skills/engine-tests.md`.

touches: `core/engine/deps.go`, `core/engine/check.go`, `core/engine/mcp.go`, `core/engine/designer.go`, `core/engine/stages.go`, `core/engine/memory_network_test.go`, `core/agent/mcp.go`, `roles/implementer/skills/engine-tests.md`, `core/engine/contract_assistant_test.go`, `core/engine/contract_check_mcp_test.go`, `core/engine/contract_judge_usage_test.go`, `core/engine/contract_landing_check_test.go`, `core/engine/language_talk_contract_test.go`.

deps: `fixture-bubble`(같은 테스트 파일을 바꾸고, bubble 안의 durable 막힘을 전제로 한다).

## 3. 순서와 선행 조건

- 사용자 결정(2026-11-03): G-516(test-clock-owner) 다음, G-515(cleanup-engine-restart)의 남은 Task(`drop-git-journal`, goal-review)보다 먼저 한다. 실행 우선순위를 G-516 → 이 Goal → G-515로 두어 touches 대기 순서를 정한다. G-515의 남은 Task는 이 Goal이 바꾼 테스트 진입부 위에서 시작한다.
- §1-5의 측정값(정상 최대 87)은 G-515 착륙 전 main에서 쟀다. 등록 직전 후보 main에서 같은 측정을 다시 하고, 상한 1000과의 거리를 설계에 적는다.
- `TestHumanAnswerWait/restored_duration_budget/answer`는 타이밍 경합으로 간헐 실패한다(`read run 44 status: context canceled`). 별도 진단 세션이 위치와 무관함을 확인했고(main 체크아웃 8/8 실패), 독립 리뷰어 실행에서는 통과한 회차도 있다. 이 결함의 수정 Goal이 먼저 착륙해야 이 Goal의 gate가 그 실패로 막히지 않는다. 등록 직전 후보 main에서 두 Task의 checks를 다시 확인한다.

## 4. 제외

- `cmd/theora`·`core/agent`·`core/codex`·`core/store` 테스트의 `t.Deadline()` 대기 변환과, `core/agent` 테스트의 실제 소켓. 이 Goal의 결과를 본 뒤 후속 후보로 남긴다.
- 구현자 `run` 도구의 30분 상한과 gate `-timeout=45m` 변경.
- `sync.Mutex` 교착 감지. bubble이 감지하지 못하며 이번 사례에도 없었다.
- wake도 provider 호출도 없이 store와 메모리만 쓰며 도는 엔진 루프. fixture가 관측할 대역 지점이 없다. 독립 리뷰가 확인한 엔진 반복 경로는 모두 wake 또는 provider를 지난다.
- production 엔진에 반복 방지 장치 추가.
