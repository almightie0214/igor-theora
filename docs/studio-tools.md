# Studio Tool broker

Studio의 `Store.DispatchTool`은 인증된 executor가 제공한 Lane/Run을 manifest에 결합하고 Crew snapshot의 `Tools` allowlist를 매 호출 확인한다. Bridge는 Crew가 resolve한 material만 admission에 제공해야 한다. 이 API는 caller 인증이나 OS sandbox를 대신하지 않는다. [실행 권한 경계](agents-and-runtime.md#실행-권한-경계)가 권한 정본이다.

## Public boundary

- `ToolCall`: Lane, Run, Invocation, ID와 typed operation 필드. `(Run, ID)`는 durable dispatch identity다. 다른 입력으로 재사용하면 `ErrConflict`다.
- `ToolResult`: Run/Invocation/Call, status, SHA-256 digest, 원본 크기, bounded Output과 Truncated를 보존한다.
- `workspace.read`: 할당된 workspace의 regular file을 읽는다. 원본 상한 4 MiB, 반환 excerpt 상한 32 KiB다. 상한 초과 원본은 실패하며 성공으로 잘라내지 않는다.
- `workspace.write`: 최대 4 MiB의 새 파일만 `O_EXCL`로 생성하고 sync/close 결과를 확인한다. 부모 directory 생성과 기존 파일 덮어쓰기는 제공하지 않는다. 실패한 write는 보수적으로 `effect_unknown`이다.
- `source.read`: 같은 Run의 성공한 ToolCall ID를 Source로 지정하고 Offset/Limit으로 저장 당시 exact 원본을 연다. 현재 workspace 내용으로 대체하지 않는다. source 조회에도 별도 Tool 허가가 필요하다.

`studio_tool_calls`는 I/O 이전 intent와 이후 receipt/source를 보존한다. 재시작 후 intent만 남으면 `effect_unknown`을 반환하고 재실행하지 않는다. 미정산 effect는 `Store.ToolEffects`로 bounded 조회하고 `Store.ReconcileToolEffects`가 trusted Flow quarantine port로 반환한다. Process와 integration Tool은 allowlist에 있어도 거부하며 production loop wiring은 아직 없다.

## Effect reconciliation

`ToolEffects(ctx, lane, run, after, limit)`는 두 executor journal을 한 snapshot에서 조회한다. `limit`은 1–100이고 다음 page는 마지막 `Dispatch`를 cursor로 사용한다. `(Run, Dispatch)`는 exact receipt 위치이며 `RequestDigest`, `ReceiptDigest`, Invocation/Call, Status를 제공한다. Process의 `ExecutorDispatch`는 기존 child/stdio receipt identity에 연결된다. 내용·argv·stdout·credential은 projection에 노출하지 않는다. `file` kind는 source/read를 포함한 workspace broker journal을 뜻한다.

`ReconcileToolEffects`는 executor admission을 중지하고 drain한 뒤 호출한다. 재시작해 intent만 남았거나 result/effect 확인이 없으면 `ToolQuarantine`을 반환한다. 이 계약은 immutable manifest의 Project/NodeRun/epoch/token과 AgentRun 기반 안정된 command/result ID를 보존한다. Bridge의 `toolQuarantinePort`는 이를 `flow.Root.Settle`로 번역해 NodeRun slot을 quarantine한다. Flow table이나 capacity를 Studio가 직접 수정하지 않는다. Callback 오류·ack 유실은 같은 identity로 재시도하며 receipt를 성공으로 바꾸거나 Tool을 재실행하지 않는다. 이미 회수된 claim의 late result는 Flow가 거부하며 기존 Flow restart quarantine을 해제하지 않는다.

File/process 사이에서도 같은 Run/Call을 재사용할 수 없다. Existing file 내용, process PID 소멸, exit code만으로 unknown을 settled로 승격하지 않는다. Process는 trusted-local의 외부 effect를 확인할 수 없어 cleanup 성공 후에도 unknown일 수 있다. Git commit/ref mutation은 Crew allowlist에 있어도 broker가 거부한다. Task worktree/검증된 Git executor는 M6 범위이므로 Git receipt 성공이나 sandbox 보장을 만들어내지 않는다. Production Tool loop 및 startup reconciliation 호출 orchestration은 후속 runtime composition 범위다.

## Filesystem 보장과 제한

Windows/Linux/macOS에서 Go `os.Root`의 handle-relative 접근으로 경계 이탈을 차단한다. 정적 symlink, traversal, absolute path, Windows alternate stream, `.git` 구성요소를 거부한다. 경합 중 symlink 변경도 `os.Root`의 root 밖으로 나갈 수 없다. 내부 symlink 경합의 완전 금지나 OS 격리를 주장하지 않는다.

신뢰된 workspace allocator는 root와 하위 tree에 DB, credential, 다른 Run의 파일, 외부 hardlink·mount·special file을 배치하지 않아야 한다. `os.Root`는 mount/hardlink 내용의 출처를 판별하지 않는다. Create-only write는 기존 hardlink target을 변경하지 않지만 trusted-local의 호스트 사용자 격리까지 보장하지 않는다. 부모 directory entry의 power-loss durability와 중단된 write reconciliation은 별도 경계다.

## 검증 evidence

M5-T10 base `419e21dfe74eab4278c36bd125405cec3dcfe8ca`에서 `internal/studio/tools*.go`, `tool_workspace*.go`, `tools_schema.sql`, `store.go`를 추가/연결했다. `TestToolBroker`는 hidden/process 호출 거부, bounded 출력, exact source, replay/reopen/conflict와 다른 Lane 접근 거부를 검증한다. `TestWorkspaceLinksAndCreateOnly`는 hardlink 덮어쓰기 거부 및 native symlink fixture를 검증한다. Windows native 실행이며 다른 플랫폼 native 실행 증거는 없다. Symlink 생성 권한이 없으면 해당 fixture는 명시 skip한다.

M5-T14 base `9ad2d15b9f9634242a6e1db97710f6351abd2f49`의 `tool_effects.go`와 Bridge `tool_effects.go`가 위 reconciliation boundary를 제공한다. `TestToolEffectLostResult`는 dispatch 직전/직후 intent snapshot의 reopen과 no-replay를, `TestProcessEffectReconciliation`은 process intent reopen·pagination·quarantine ack 유실을 검증한다. `TestToolExecutorIdentityFence`는 executor 간 identity 충돌을, `TestToolQuarantinePort`는 실제 Flow의 stale claim 거부·중복 정산·slot quarantine을 검증한다. Windows native deterministic fixture이며 다른 플랫폼 native/compile-only 실행은 이번 변경에서 수행하지 않았다. 구조 gate는 blocking 0, 기존 soft warning 9다. `DispatchTool`의 soft line 초과는 기존 단일 intent→I/O→receipt 순서를 유지하기 위한 것으로 새 wrapper로 분할하지 않았다.

검증 명령은 `go test ./...`, `go vet ./...`와 공통 계약의 `structurecheck -root .`다. 구조 report는 relay task tmp의 `structure.json`/`structure.err`에 보존한다. 후속 process executor는 이 broker의 process 거부를 descendant 안전 경계 전에 해제하지 않는다.
