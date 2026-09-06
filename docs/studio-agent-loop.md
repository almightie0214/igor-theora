# Studio 단일 Agent 실행

Studio의 `AgentExecutor.Execute`는 admitted NodeRun 하나를 직접 HTTP와 workspace Tool broker에 연결한다. Graph scheduling, Flow Artifact 수락, retry와 lease 갱신은 이 경계의 권한이 아니다. 기준은 [Agent Run](agents-and-runtime.md#agent-run과-실행-출처)이다.

## Public boundary

- `NewAgentExecutor(store, httpExecutor, reservationPort)`에 trusted composition이 기존 HTTP/Flow 예약 port를 제공한다. `LoopCommand{Lane, Run, MaxOutputTokens}`는 저장된 admission을 사용한다.
- `ComposeContext`로 Role/input/budget/effect를 보호하고, 각 invocation에서 `EncodeChat`의 serialized admission 이후 `SelectCall` → `HTTPExecutor.Dispatch`를 실행한다.
- `LoopProtocol`은 text-only adapter 위의 JSON 행동 계약이다. Native Tool/structured-output capability를 지원한다고 선언하지 않는다. Tool authority는 매 호출 `DispatchTool`이 재검사한다.
- `LoopOutput`은 admission의 `Profile.Output`과 일치해야 한다. Review는 summary/verdict/findings, implementation/revised artifact는 summary/reference가 필수다. Reference는 제출값이지 수락되거나 검증된 Artifact가 아니다.
- `LoopResult`는 manifest/output digest, context view와 dispatch/ToolCall identity를 반환한다. ToolResult는 저장된 receipt에서 bounded projection으로 한 번 추가한다.

## Durability와 제한

`studio_loops`의 Run primary key가 HTTP 이전에 실행을 fence한다. 동일 완료 요청은 저장 결과를 반환하며 실행 중 또는 crash로 결과가 없는 Run은 재실행하지 않는다. 다른 Store 인스턴스에서도 fence가 유지된다. DB transaction lock은 HTTP나 workspace I/O 동안 유지하지 않는다. Caller context의 cancel은 해당 Run에만 적용되며 결과 저장은 bounded detached context로 수행한다.

Unknown HTTP/Tool effect는 성공으로 바꾸지 않는다. 재시작 reconciliation은 기존 dispatch/Tool effect journal을 사용한다. 자동 resume, process Tool routing, 명시 예산 집행과 progress lease는 활성화하지 않는다. 명시 예산 admission은 집행 경계가 연결될 때까지 거부한다. 미지정 step cap에 숨은 기본값을 두지 않으며 context overflow는 같은 envelope 재전송 없이 종료한다. 실행 중 history 증가는 bounded provider envelope로 검사하되 자동 compaction하지 않는다. 기존 continuation head가 있는 Run은 자동으로 덮어쓰지 않는다.

## 검증 evidence

Base `d9a95851345b3b63fc9f2c5653d4f358b36a9f61`, 작업 M5-T17. 변경 source는 `internal/studio/loop*.go`, schema wiring은 `internal/studio/store.go`다.

- `go test ./internal/studio -run "TestLoopActionContract|TestAgentLoop|TestLoopInterruptedFence" -count=1`: strict output, Model→Tool→Model, reopen replay, interrupted fence, foreign Lane, 병렬 HTTP와 cancel 격리.
- `go test ./...`, `go vet ./...`: 전체 회귀와 정적 검사.
- 구조 report: worker tmp의 `structure.json` / `structure.stderr`, exit 0, hard/blocking 0. 병렬/cancel fixture의 64 logical lines soft warning은 두 Run의 동시 진입·단일 cancel·join 순서를 한 테스트에서 관찰하기 위해 유지한다.
- Windows native local HTTP fixture와 DPAPI credential backend를 사용한다. 실제 provider 외부 호출 및 Unix native 실행 evidence는 아니다.

후속 progress/budget owner는 이 executor의 반복 경계에 checkpoint/lease/예산 정산을 연결하고, Bridge composition owner는 Flow dispatch/result와 stop reconciliation을 연결한다.
