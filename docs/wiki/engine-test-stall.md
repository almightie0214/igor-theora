---
description: 엔진 fixture 테스트가 synctest bubble 안에서 돌며 막힘은 deadlock으로, 반복은 엔진 활동 수 상한으로 끊기고, 연결은 Deps 주입점과 메모리 네트워크를 거치는 현재 구조
---

# 엔진 테스트 멈춤을 상태로 끊는 구조 (`engine-test-stall`)

설계 문서 `docs/design/engine-test-stall.md`는 저장소에서 지워졌다(`cleanup-leftovers`). 구현자 규칙은 `roles/implementer/skills/engine-tests.md`의 "Wait for events" 절이다. 시계 쪽 규칙은 [[gate-and-quality-rules]]의 "엔진 테스트의 가짜 시계"에, 대역 안의 확인 실패 규칙은 같은 페이지의 "대역 안의 확인 실패"에 있다. 이 페이지는 그 위에서 **대기를 끝내는 수단이 시간이 아니라 상태**가 된 현재 모양을 설명한다.

## 왜 바꿨나

설계가 기록한 사례(운영 DB 조회, T-1460)에서는 구현자의 `go test ./core/engine`이 패키지 timeout까지 기다리다 열 번 시간 초과로 끝났다. 덤프는 두 종류였다. 하나는 `runAttempt → fail → failureChoice → returnAttempt → splitDecision → attemptAdvice`가 되풀이되는 **반복**이고, 다른 하나는 advisor가 가짜 provider 응답을, 스크립트가 버퍼 찬 채널을, 테스트가 `fixture.until`의 엔진 알림을 서로 기다리는 **서로 기다림**이다. 예전 `testContext`는 fixture 대기 마감을 `t.Deadline()`(`go test -timeout` 전체 마감)으로 잡았기 때문에 올 수 없는 상태도 시간이 다 될 때까지 기다렸다. 사용자는 짧은 테스트별 시간 상한 대신 멈춤 감지로 바꾸기로 결정했고(설계 §0), 시간 상한을 대기의 종료 수단으로 쓰지 않는 것이 이 구조의 전제다.

## 현재 구조

### 1. 마감 없는 fixture 대기

- `core/engine/fixture_gate_test.go`의 `testContext(t)`는 `context.WithoutCancel(t.Context())`다. `t.Deadline()`에서 온 마감이 없다.
- `newIssueFixture`(`fixture_test.go`)는 두 context를 따로 둔다. `f.waitCtx`는 합류용(`waitJobs`·`awaitSignal`), `f.ctx`는 거기서 파생한 취소 가능한 엔진용이다. `f.cancel()` 뒤 worker 종료를 `awaitSignal`로 확인하는 테스트가 있어 이 구분은 유지된다.
- `f.until`은 `tick → check → f.woken 또는 f.ctx.Done()` 순서로 기다린다. 취소로 끝나면 `engine event wait: …; <run 목록>; log tail=…`로 `Fatalf`한다. 로그 전체 대신 `runSummary()`와 `logTail()`(마지막 5줄)을 싣는다(`fixture_stall_test.go`).
- 막힘의 감지는 코드가 아니라 bubble이 한다. 엔진·대역·테스트가 모두 durable하게 막히면 `synctest.Test`가 시간 마감 없이 deadlock으로 실패하고 goroutine 스택을 낸다.

### 2. 진입점은 bubble 안

- fixture를 만드는 테스트 진입점은 `testing/synctest`의 `synctest.Test`로 감싼다. 본문을 다시 들여쓰지 않으려고 `func checkX(t *testing.T) { synctest.Test(t, bubblecheckX) }`처럼 이름만 바꾼 본문 함수로 나눈 곳이 많다(예: `advisor_flow_test.go`의 `checkAdvisorProducerBit`/`bubblecheckAdvisorProducerBit`).
- 표 subtest는 `fixture_stall_test.go`의 `fixtureBubble(body)`와 `parallelFixtureBubble(body)`로 `t.Run`에 넘긴다. 병렬판은 `t.Parallel()`을 bubble 진입 전, 감싸는 쪽에서 부른다(bubble 안의 `T`는 `Run`·`Parallel`·`Deadline`을 부르면 안 된다).
- fixture를 여러 subtest가 나눠 쓰지 않고 leaf마다 만든다. 채널·context·fixture는 bubble 안에서 만든다.
- 빠뜨림은 `fixture.requireBubble()`가 잡는다. fixture Cleanup에서 엔진 취소와 job 합류가 끝난 뒤 `synctest.Wait()`를 부르는데, 공개 API에 bubble 소속을 묻는 함수가 없고 `Wait`가 bubble 밖에서만 panic하는 점을 이용한다. panic하면 recover해서 `engine fixture must run inside synctest.Test` 실패를 기록한다. 이 방식이 안전한 것은 합류가 끝난 뒤라 기다릴 일이 남지 않아서다.

### 3. 반복은 엔진 활동 수로

bubble은 돌고 있는 goroutine이 있는 반복을 감지하지 못한다. 그래서 fixture는 엔진 일이 테스트 쪽으로 나오는 두 지점을 센다.

- `Deps.AfterWake`(fixture가 심은 함수가 `recordActivity("wake")`를 부르고 `f.woken`에 신호를 보낸다)
- `testProvider.Complete`(`activity` 콜백으로 `recordActivity("provider " + key)`를 부른다)

`recordActivity`(`fixture_stall_test.go`)는 횟수를 올리고 최근 이름 8개만 기억한다. 합이 `fixtureActivityLimit`(1000)을 **넘는 순간 한 번만** `t.Errorf("engine activity limit exceeded: …활동 수; recent: …; runs: …")`로 기록하고 `f.cancel()`로 엔진 context를 취소한다. 엔진 goroutine에서 불리므로 `FailNow` 계열을 쓰지 않는다. 취소 뒤 `until`은 취소로 끝나고, `awaitSignal`로 신호를 기다리던 테스트는 엔진이 멈춘 뒤 deadlock으로 끝나며, 어느 쪽이든 먼저 기록된 문장이 출력된다. 문장에는 Task별 run 목록(`id stage status failure`)이 들어간다(`runSummary`).

상한의 근거는 설계가 측정한 정상 최대 87(fixture 하나의 wake+provider 합)이다. fake Git 호출 수(정상에서도 1,271)와 같은 Task·attempt·round·stage의 run 재생성(재시작 테스트에서 259번)은 정상 범위가 넓어 기준으로 쓰지 않았다. 설계는 등록 직전 후보 main에서 이 측정을 다시 하라고 했지만 그 재측정 결과는 읽지 못했다.

### 4. 연결은 `Deps` 주입점과 메모리 네트워크

실제 소켓이 하나라도 살아 있으면 그 테스트는 bubble의 막힘 감지를 받지 못한다(네트워크 I/O는 durable 막힘이 아니다). 그래서 엔진이 소켓을 만드는 곳을 주입점 둘로 모았다.

- production(`core/engine/deps.go`): `Deps.Listen func(network, address string) (net.Listener, error)`와 `Deps.DialContext func(ctx, network, address string) (net.Conn, error)`. 비어 있으면 `net.Listen`과 기본 transport로, 곧 이전 동작 그대로다.
- `startCheckServe`(`core/engine/check.go`)는 서버 프로세스를 띄우기 전 `listen("tcp", "127.0.0.1:0")`으로 빈 포트를 얻고 listener를 닫은 뒤 `{port}`를 argv와 URL에 치환한다.
- `waitCheckServe`는 `http.Client{Transport: e.httpTransport()}`를 쓴다. `Engine.httpTransport()`(`core/engine/mcp.go`)는 `DialContext`가 없으면 `nil`(기본 transport), 있으면 그 dial을 쓰는 `*http.Transport`를 돌려준다. redirect를 따르지 않는 규칙은 그대로다.
- URL MCP 서버 목록은 `Engine.loadMCP()`가 한 곳에서 만들며 각 `agent.MCPServer`에 `Transport: e.httpTransport()`를 넣는다. check·stage의 `runMCPServers()`(`check.go`, `stages.go`)와 설계자의 `openDesignMCP`(`designer.go`)가 모두 이 함수를 지난다.
- `core/agent/mcp.go`: `MCPServer.Transport http.RoundTripper` 필드가 생겼고, `mcpBearer.RoundTrip`은 그것이 있으면 쓰고 없으면 `http.DefaultTransport`를 쓴다. `codex.Judge`는 이미 `HTTP`를 주입받는다.

테스트 쪽 구현은 `core/engine/memory_network_test.go` 한 파일이다.

- `memoryNetwork`는 주소를 `127.0.0.1:<65536 이상>`으로만 나눠 준다(`listen`이 포트 0을 요청받으면 65536부터 차례로 부여, 0이 아니면서 65536 미만이면 거부). 이 포트는 TCP에 존재할 수 없어서, 주입점을 거치지 않은 연결은 어느 경로든 I/O 없이 `invalid port`로 즉시 실패해 드러난다. 소켓을 여는 코드 형태를 나열해 막는 방식은 독립 리뷰가 매번 우회 형태를 찾아서 포기했고, 환경을 바꾸는 이 방식을 택했다(설계 §1-4).
- `memoryListener.Accept`는 bubble 안 채널에서 연결을 받고, `dial`은 `net.Pipe`로 쌍을 만들어 한쪽을 그 주소의 listener에 넘긴다. 모르는 주소는 즉시 오류다.
- 대역 서버는 `network.server(t, handler)`(Cleanup으로 닫음)나 `network.serve(address, handler)`로만 만들고, judge 대역용 client는 `network.client(t)`다.
- fixture는 `f.network = newMemoryNetwork()`를 만들어 `f.deps.Listen`, `f.deps.DialContext`에 넣는다.

사용처: `contract_landing_check_test.go`(대역 check 프로세스가 엔진이 listen으로 정한 포트의 메모리 서버를 띄움), `contract_judge_usage_test.go`(`codex.Judge{HTTP: f.network.client(t)}`), `contract_assistant_test.go`·`language_talk_contract_test.go`(`agent.OpenMCP`에 `Transport: …client(t).Transport`). 이 페이지는 `core/engine/*_test.go`에서 `httptest.NewServer`·`net.Listen` 호출이 남았는지 검색했고 `contract_check_mcp_test.go`의 `httptest.NewRequest`·`NewRecorder`(소켓을 열지 않음)만 찾았다.

## 하지 않은 것과 남은 경계

- 테스트 쪽에서 실제 listener를 여는 것을 막는 금지 import·호출 목록은 두지 않는다. 형태가 끝없이 늘어 우회된다는 이유다. 대신 메모리 네트워크를 대역 서버의 유일한 생성 함수로 제공하고 skill 문서에 이유(실제 I/O 대기는 durable 막힘이 아니라 그 테스트의 감지가 사라진다)를 적었다. 새 테스트의 실제 listener는 리뷰가 본다.
- production 엔진에 반복 방지 장치를 더하지 않았다. 반복 감지는 fixture에만 있다.
- `sync.Mutex` 교착, wake도 provider 호출도 없이 store·메모리만 쓰며 도는 엔진 루프는 감지하지 못한다. 구현자 `run` 도구의 30분 상한과 gate `-timeout=45m`은 바꾸지 않았다.
- `cmd/theora` 테스트에는 별도의 기한 기반 대기와 정리가 있다 ([[gate-and-quality-rules]]의 "명령 테스트의 기한과 정리"]). `core/agent`·`core/codex`·`core/store` 테스트 전체의 대기 변환과 `core/agent` 테스트의 실제 소켓은 이 구조의 범위 밖이다. 이 페이지가 읽은 범위에서 `core/agent`의 기존 MCP 테스트(`contract_mcp_session_test.go` 등)는 `openMCP`에 인메모리 transport를 넘겨 쓰며, `Transport`가 비어 있는 `mcpBearer` 기본 경로를 직접 검사하는 사례는 검색으로 찾지 못했다. 설계가 요구한 그 사례가 있는지는 확인하지 못했다.

## 구현자가 알아야 할 것

- 막히면 timeout을 늘려 다시 실행하지 않는다. deadlock 실패의 goroutine 스택, 활동 수 상한 실패의 최근 활동·run 목록, `engine event wait` 실패의 run 목록과 로그 끝부분에서 어떤 Task·스크립트·시계 전진·막힌 연산이 원인인지 조사한다(`engine-tests.md`).
- 새 fixture 테스트는 `fixtureBubble` 계열이나 `synctest.Test`로 감싸지 않으면 Cleanup에서 실패한다.
- 대역 스크립트가 `FailNow`로 끊기면 신호를 잃어 bubble 안에서 deadlock으로 드러난다. 규칙은 [[gate-and-quality-rules]]의 "대역 안의 확인 실패"가 맡는다.

## 확인하지 못한 것

이 위키는 테스트를 실행하지 않았다. 설계가 요구한 probe 재현 원문과 걸린 시간, Task별 `go test ./core/engine -count=1`의 변경 전후 시간, 착륙 뒤 `test timed out` 부재 관찰(`.theora/evidence/engine-test-stall/`)은 읽지 못했다. 변경 경로의 `contract_*_test.go` 약 100개가 모두 bubble 진입점으로 바뀌었는지는 전수 대조하지 않았고, 샘플(위에 든 파일)과 `fixture.requireBubble`의 Cleanup 검사가 누락을 막는다는 구조만 확인했다. 첫 후보가 변경 없이 제출돼 반려된 사정은 [[review-lessons]]에 있다.
