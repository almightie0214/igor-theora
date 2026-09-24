# Studio 단일 Agent 실행

Studio의 `AgentExecutor.Execute`는 admitted NodeRun 하나를 직접 HTTP와 workspace Tool broker에 연결한다. Graph scheduling, Flow Artifact 수락, retry와 Flow resource lease 갱신은 이 경계의 권한이 아니다. Studio progress lease는 별도 관찰 권한이다. 기준은 [Agent Run](agents-and-runtime.md#agent-run과-실행-출처)이다.

## Public boundary

- `NewAgentExecutor(store, httpExecutor, reservationPort)`에 trusted composition이 기존 HTTP/Flow 예약 port를 제공한다. `LoopCommand{Lane, Run, MaxOutputTokens}`는 저장된 admission을 사용한다.
- `ComposeContext`로 Role/input/budget/effect를 보호하고, 각 invocation에서 `EncodeChat`의 serialized admission 이후 `SelectCall` → `HTTPExecutor.Dispatch`를 실행한다.
- `LoopProtocol`은 text-only adapter 위의 JSON 행동 계약이다. Native Tool/structured-output capability를 지원한다고 선언하지 않는다. Tool authority는 매 호출 `DispatchTool`이 재검사한다.
- `LoopOutput`은 admission의 `Profile.Output`과 일치해야 한다. Review는 summary/verdict/findings, implementation/revised artifact는 summary/reference가 필수다. Reference는 제출값이지 수락되거나 검증된 Artifact가 아니다.
- `LoopResult`는 manifest/output digest, context view와 dispatch/ToolCall identity를 반환한다. ToolResult는 저장된 receipt에서 bounded projection으로 한 번 추가한다.

## Durability와 제한

`studio_loops`의 Run primary key가 HTTP 이전에 실행을 fence한다. 동일 완료 요청은 저장 결과를 반환하며 실행 중 또는 crash로 결과가 없는 Run은 재실행하지 않는다. 다른 Store 인스턴스에서도 fence가 유지된다. DB transaction lock은 HTTP나 workspace I/O 동안 유지하지 않는다. Caller context의 cancel은 해당 Run에만 적용되며 결과 저장은 bounded detached context로 수행한다.

Unknown HTTP/Tool effect는 성공으로 바꾸지 않는다. 재시작 reconciliation은 기존 dispatch/Tool effect journal을 사용한다. 자동 resume, process Tool routing과 명시 예산 집행은 활성화하지 않는다. 명시 예산 admission은 집행 경계가 연결될 때까지 거부한다. 스텝 수는 실행 상한이 아니며 context overflow는 같은 envelope 재전송 없이 종료한다. 실행 중 history 증가는 bounded provider envelope로 검사하되 자동 compaction하지 않는다. 기존 continuation head가 있는 Run은 자동으로 덮어쓰지 않는다.

## 검증 evidence

Base `d9a95851345b3b63fc9f2c5653d4f358b36a9f61`, 작업 M5-T17. 변경 source는 `internal/studio/loop*.go`, schema wiring은 `internal/studio/store.go`다.

- `go test ./internal/studio -run "TestLoopActionContract|TestAgentLoop|TestLoopInterruptedFence" -count=1`: strict output, Model→Tool→Model, reopen replay, interrupted fence, foreign Lane, 병렬 HTTP와 cancel 격리.
- `go test ./...`, `go vet ./...`: 전체 회귀와 정적 검사.
- 구조 report: worker tmp의 `structure.json` / `structure.stderr`, exit 0, hard/blocking 0. 병렬/cancel fixture의 64 logical lines soft warning은 두 Run의 동시 진입·단일 cancel·join 순서를 한 테스트에서 관찰하기 위해 유지한다.
- Windows native local HTTP fixture와 DPAPI credential backend를 사용한다. 실제 provider 외부 호출 및 Unix native 실행 evidence는 아니다.

후속 budget owner는 이 executor의 반복 경계에 예산 정산을 연결하고, Bridge composition owner는 Flow dispatch/result와 stop reconciliation을 연결한다.

## Progress checkpoint와 lease

`LoopCommand.Progress = ProgressPolicy{Revision, WindowSteps}`는 trusted Role/request composition이 명시하며 loop request에 불변 저장된다. 미지정/0 interval은 HTTP 전에 거부한다. Interval은 총 step cap이 아니다. 스텝 수는 실행 상한으로 사용하지 않는다.

`LoopResult.Progress`와 `Store.ProgressCheckpoint(ctx, lane, run, step)`는 Step/Invocation/ToolCall 수, exact invocation/call 및 context view, generation, 관찰 구간, no-progress action과 Agent report를 제공한다. 각 정상 행동 주기의 checkpoint는 `studio_progress`에 append-only로 저장한 뒤 다음 호출을 허용한다. 중단된 주기의 HTTP/Tool evidence는 기존 dispatch journal에 남으며 checkpoint가 없어도 blind replay하지 않는다.

성공한 workspace Tool의 새로운 whitespace-normalized material을 보수적으로 진전으로 인정한다. 이름/receipt identity 변화, 같은 결과, 실패, whitespace-only 변경 및 `source.read`로 기존 원본을 잘라 읽는 행동만으로는 갱신하지 않는다. `Truncated` 결과는 전체 material의 정규화된 새로움을 증명할 수 없어 갱신 근거에서 제외한다. 특히 leading whitespace가 byte prefix의 절단 위치를 바꾸어도 진전으로 세지 않는다. 이는 의미적 작업 완료 증명이 아니며 동일 내용의 새 파일이나 출력 한도를 넘는 유효 변경도 진전으로 인정하지 않을 수 있다. Artifact/review finding 등 아직 연결되지 않은 신호는 추측하지 않는다.

진전 구간은 generation을 자동 증가시킨다. 진전이 감지되지 않은 구간은 `correct` action과 자연어 `Guidance`를 checkpoint에 저장한다. Agent loop는 최신 Tool 결과 뒤에 같은 문구를 user-role 메시지로 추가해 다음 모델 요청에 전달한다. 문구는 관찰의 한계를 밝히고, 최신 결과와 남은 작업을 검토해 불필요한 반복이면 다른 source·검증·가설을 시도하되 유효한 작업은 계속하도록 안내한다. instructions나 Tool 권한은 변경하지 않는다.

실패한 Tool 결과도 최초 signature는 새 근거로 기록한다. 완전한 결과의 Tool 대상과 정규화한 실패 내용을 고정 크기 digest로 비교하고, 최근 16개 signature와 bounded 표시만 checkpoint에 보존한다. Truncated 결과는 같은 실패라고 단정하지 않는다. 같은 signature가 다시 나오면 중간 patch나 step 증가는 그 실패의 해소 근거가 아니며 `failure_correction` event를 공개 로그에 남긴다. 그 교정 뒤에도 같은 signature가 반복되면 횟수 기반 terminal로 끝내지 않고 즉시 `execution_investigation_required`로 기존 Flow Investigation·Maestro Conductor 경로에 연결한다. 원 Run의 checkpoint·누적 budget·effect는 기존 owner 정본에 남는다.

연속 무진전 횟수는 telemetry이며 `no_progress` 자동 종료 조건이 아니다. 매 관찰 구간마다 필요하면 교정 내용을 전달하고 같은 Run을 계속한다. `LeaseThroughStep`은 다음 관찰 경계이며 새 실행 권한이나 충전된 예산을 뜻하지 않는다. 자기 보고와 교정 문구 자체는 generation 갱신 근거가 아니며, 실제 새 material을 관찰하면 누적 횟수를 초기화한다. 별도의 checkpoint 제출 응답을 요구하지 않는다. Tool 결과와 함께 추가된 교정 메시지는 일반 invocation history이며 기존 context admission을 거친다. terminal 응답이나 자원 예산·취소·미정산 effect 때문에 다음 요청이 없으면 checkpoint의 교정 기록만으로 전달됐다고 주장하지 않는다.

현재 회귀는 `TestAgentLoopProgressAndRestart`에서 새로운 자료와 반복 자료 모두 62번째 invocation 완료 및 replay fence를, `TestCodexProgressGuidanceReachesWireAndRecovers`에서 production composition의 다음 wire·Tool 결과 순서·instructions/Tool 보존·reopen checkpoint·진전 회복을 검증한다. `TestAgentProgressGuidancePreservesStopControls`는 반복 중에도 명시적 예산과 사용자 취소가 적용됨을 검증한다. 이전 M5-T18의 자동 suspend 동작과 검증 기록은 commit `cd0b89a`의 역사적 근거이며 현행 완료 조건이 아니다.
