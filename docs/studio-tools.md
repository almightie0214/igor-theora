# Studio Tool broker

Studio의 `Store.DispatchTool`은 인증된 executor가 제공한 Lane/Run을 manifest에 결합하고 Crew snapshot의 `Tools` allowlist를 매 호출 확인한다. Bridge는 Crew가 resolve한 material만 admission에 제공해야 한다. 이 API는 caller 인증이나 OS sandbox를 대신하지 않는다. [실행 권한 경계](agents-and-runtime.md#실행-권한-경계)가 권한 정본이다.

## Public boundary

- `ToolCall`: Lane, Run, Invocation, ID와 typed operation 필드. `(Run, ID)`는 durable dispatch identity다. 다른 입력으로 재사용하면 `ErrConflict`다.
- `ToolResult`: Run/Invocation/Call, status, SHA-256 digest, 원본 크기, bounded Output과 Truncated를 보존한다.
- `workspace.read`: 할당된 workspace의 regular file을 읽는다. 원본 상한 4 MiB, 반환 excerpt 상한 32 KiB다. 상한 초과 원본은 실패하며 성공으로 잘라내지 않는다.
- `workspace.write`: 최대 4 MiB의 새 파일만 `O_EXCL`로 생성하고 sync/close 결과를 확인한다. 부모 directory 생성과 기존 파일 덮어쓰기는 제공하지 않는다. 실패한 write는 보수적으로 `effect_unknown`이다.
- `source.read`: 같은 Run의 성공한 ToolCall ID를 Source로 지정하고 Offset/Limit으로 저장 당시 exact 원본을 연다. 현재 workspace 내용으로 대체하지 않는다. source 조회에도 별도 Tool 허가가 필요하다.

`studio_tool_calls`는 I/O 이전 intent와 이후 receipt/source를 보존한다. 재시작 후 intent만 남으면 `effect_unknown`을 반환하고 재실행하지 않는다. 미정산 effect의 Flow reconciliation은 후속 effect owner의 책임이다. Process와 integration Tool은 allowlist에 있어도 거부하며 production loop wiring은 아직 없다.

## Filesystem 보장과 제한

Windows/Linux/macOS에서 Go `os.Root`의 handle-relative 접근으로 경계 이탈을 차단한다. 정적 symlink, traversal, absolute path, Windows alternate stream, `.git` 구성요소를 거부한다. 경합 중 symlink 변경도 `os.Root`의 root 밖으로 나갈 수 없다. 내부 symlink 경합의 완전 금지나 OS 격리를 주장하지 않는다.

신뢰된 workspace allocator는 root와 하위 tree에 DB, credential, 다른 Run의 파일, 외부 hardlink·mount·special file을 배치하지 않아야 한다. `os.Root`는 mount/hardlink 내용의 출처를 판별하지 않는다. Create-only write는 기존 hardlink target을 변경하지 않지만 trusted-local의 호스트 사용자 격리까지 보장하지 않는다. 부모 directory entry의 power-loss durability와 중단된 write reconciliation은 별도 경계다.

## 검증 evidence

M5-T10 base `419e21dfe74eab4278c36bd125405cec3dcfe8ca`에서 `internal/studio/tools*.go`, `tool_workspace*.go`, `tools_schema.sql`, `store.go`를 추가/연결했다. `TestToolBroker`는 hidden/process 호출 거부, bounded 출력, exact source, replay/reopen/conflict와 다른 Lane 접근 거부를 검증한다. `TestWorkspaceLinksAndCreateOnly`는 hardlink 덮어쓰기 거부 및 native symlink fixture를 검증한다. Windows native 실행이며 다른 플랫폼 native 실행 증거는 없다. Symlink 생성 권한이 없으면 해당 fixture는 명시 skip한다.

검증 명령은 `go test ./...`, `go vet ./...`와 공통 계약의 `structurecheck -root .`다. 구조 report는 relay task tmp의 `structure.json`/`structure.err`에 보존한다. 후속 process executor는 이 broker의 process 거부를 descendant 안전 경계 전에 해제하지 않는다.
