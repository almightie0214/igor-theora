# Studio HTTP dispatch

Studio의 실제 HTTP 경계는 `HTTPExecutor.Dispatch`다. 상위 계약은
[실제 route와 호출 admission](agents-and-runtime.md#실제-route와-호출-admission),
wire 계약은 [provider protocol](studio-provider-protocol.md)이다.

## 저장과 실행

`DispatchCommand`는 Lane/Run, 저장된 selection ID, `ChatInput`을 받는다.
`NewHTTPExecutor`의 `DispatchPort`는 trusted Bridge composition 전용이다.
`Validate`는 현재 Flow reservation의 전체 binding과 epoch/token을 검사해야 하고,
`Settle`은 reservation identity에 대한 idempotent Flow command를 실행해야 한다.
Callback 미설정은 실패 폐쇄한다. Studio는 Flow DB나 capacity counter를 쓰지 않는다.

`studio_http_intents`는 reservation binding과 정확한 envelope의 SHA-256을 먼저
append한다. 같은 dispatch/selection은 재실행하지 않는다. 이후 현재 account revision,
활성/auth 상태, quota group/model과 credential revision을 재검사하고 Windows DPAPI로
credential을 회수한다. Unix secret backend는 미지원이므로 실제 호출을 거부한다.
고정 HTTPS endpoint, proxy 환경 비상속, redirect 금지와 transport replay 금지를 적용한다.

T04의 `stream:false`를 유지한다. 여기서 canonical stream은 append-only intent와
response event 순서이며 provider SSE token stream 지원을 뜻하지 않는다.
응답은 4 MiB, 전체 호출은 2분으로 제한한다. `DispatchEvidence`는 response identity,
text, terminal outcome, usage, HTTP status를 보존한다. Secret과 raw error body는 저장하지 않는다.
조회는 `Store.DispatchEvidence`에서 Lane/Run visibility를 검사한다.

정상 remote 종료를 증명한 `completed`, `output_limit`, `refused`만 정산 요청을 만든다.
이는 Agent Run의 성공 판정이 아니다. Truncation, malformed JSON, timeout, redirect,
HTTP error는 hold를 유지한다. Intent만 남은 restart도 unknown이며 blind replay하지 않는다.
`SettleDispatch`는 저장된 terminal evidence로 정산만 재시도한다.

## 검증과 소비 경계

M5-T09 base: `96d87287d8886aa7a5f1c96c3374a829e633b918`.
구현은 `internal/studio/dispatch.go`, `dispatch_store.go`, `dispatch_schema.sql`과
credential backend에 있다. `TestHTTPDispatchDurability`는 로컬 실제 HTTP와 DPAPI,
reopen/중복 차단을 검증한다. `TestHTTPDispatchFailureFences`는 불완전 응답,
redirect, stale reservation, credential 변경 및 허용되지 않은 요청을 검증한다.

Windows native `go test ./...`, `go vet ./...`와 structurecheck를 실행한다.
구조 report는 attempt tmp의 `structure.json`, `structure.stderr`다.
실제 유료 provider 호출과 Unix native 실행은 미수행이다.
Bridge production wiring, serialized context admission, Tool loop는 후속 owner가 연결한다.
현재 HTTP executor는 production dispatch surface에 노출하지 않는다.
