# Bridge local API

이 문서는 `bridge.StartLocalAPI`의 현재 transport·권한·owner 연결 계약이다. UI projection/cursor, credential 화면, 실행 dispatch와 scheduler는 이 API의 역할이 아니다. 보안 정본은 [UI API 경계](ui-design.md#9-api-보안과-상태)다.

## 시작과 종료

`internal/bridge/local_api_server.go`의 `StartLocalAPI(ctx, runtimeConfig, apiConfig)`는 기존 Bridge runtime/data lease를 열고 `127.0.0.1:0`에만 bind한다. 반환값은 `*LocalAPIServer`, session bearer, error다. 실제 origin은 `server.Origin`이다. 외부 interface 설정이나 무인 bootstrap endpoint는 제공하지 않는다.

호스트는 `LocalAPIConfig`에 현재 Project, principal, authority revision과 Crew/Project budget ceiling을 명시한다. 인증된 연결은 하나의 trusted-local 운영자 계약을 사용하며 session별 읽기 전용 또는 비관리자 모드는 없다. 이 설정은 HTTP에서 수정할 수 없으며 변경하려면 새 session을 연다. 기존 data lease를 가진 별도 Bridge와 동시에 열지 않는다.

Bearer는 trusted host channel로만 운영자에게 전달한다. URL, log, browser storage, 일반 설정 파일에 넣지 않는다. 브라우저 연결은 bearer를 메모리에만 보유해야 한다. UI shell과 그 전달 경로는 후속 composition에서 연결하며, 현재 CLI에 bearer를 stdout으로 출력하는 모드는 추가하지 않았다.

`Close()` 또는 context cancellation은 listener를 닫고 in-flight request를 join한 뒤 owner store와 data lease를 닫는다. 재시작마다 새 bearer가 필요하다. 서버 종료는 기존 Run의 success/cancel이나 effect 정산 evidence가 아니다.

## HTTP 계약

모든 경로는 query를 포함해 `POST`, `Content-Type: application/json`을 사용한다. 다음 값이 필요하다.

- `Authorization: Bearer <session bearer>`
- `Origin: <server.Origin>`와 exact `Host`
- 본문의 `Project`: 설정된 Project와 동일

외부/누락 origin, cross-site Fetch Metadata, 다른 Host, 없는 session을 거부한다. CORS 허용이나 cookie 기반 자동 인증은 없다. 본문은 4 MiB 이하의 UTF-8 JSON 한 개이며 unknown field를 거부한다. 모든 응답은 `no-store`, `no-referrer`, `nosniff`다.

성공 `200`은 owner가 반환한 receipt/query다. UI는 응답 전에는 pending이며 transport 오류를 성공으로 표시하지 않는다. 동일 command identity와 payload를 재전송하면 owner의 durable idempotency를 사용한다. Bridge는 별도 receipt DB나 session별 command prefix를 만들지 않는다.

주요 오류는 `401` session, `403` origin/Project/authority, `404` 경로/owner identity, `409` stale/owner validation, `410` 닫힌 session, `413` 본문 크기, `415` media type, `503` owner query/unavailable다. Owner 오류 JSON의 `Error`는 safe code, `Retryable`은 재조회 가능 여부다. `scope_preview_stale`은 새 preview가 필요하다. Raw SQL/provider/filesystem 오류나 credential은 응답하지 않는다.

## Owner 경로

아래 payload의 Go field 이름을 JSON key로 사용한다. Query는 `Project`와 표에 적힌 선택자를 받는다. Flow bundle/policy와 Studio rotation query에서 Revision `0`은 현재 revision 조회 의미다. `/api/crew/query`는 publish receipt의 정확한 nonzero `Revision`이 필요하며, `0`을 보내면 최신 설정으로 대체하지 않고 `404`를 반환한다.

| 경로 | payload / 결과 owner |
| --- | --- |
| `/api/flow/publish` | `flow.PublishCommand` → `Root.Publish`; 최초 Goal/Task 입력과 교체 모두 동일 command |
| `/api/flow/bundle/query` | `Goal`, `Revision` → `QueryBundle` |
| `/api/flow/runtime/query` | `Goal` → `QueryRuntime` |
| `/api/flow/scope/query` | `QueryExecutionScope` |
| `/api/flow/scope/progress` | `QueryExecutionScopeProgress` |
| `/api/flow/policy` | `flow.UpdateExecutionPolicyCommand` → `UpdateExecutionPolicy` |
| `/api/flow/policy/query` | `Revision` → `QueryExecutionPolicy` |
| `/api/flow/control` | `flow.SetExecutionPausedCommand` → `SetExecutionPaused` |
| `/api/flow/control/query` | `QueryExecutionControl`, pause와 drain 상태 분리 |
| `/api/execution/control/preview` | `Project`, target `Kind`/`Goal`/`Task`, `Mode` → frozen start preview |
| `/api/execution/control/start` | preview의 hold/scope/Graph/digest와 stable `CommandID` → current execution 교체와 start/continue/fresh receipt |
| `/api/execution/control/stop` | target, stable `CommandID`, expected generation → current execution 취소와 affected Run receipt |
| `/api/execution/control/query` | Project의 3-state lifecycle, current range, start/continue/fresh/stop action과 detail evidence projection |
| `/api/studio/profiles/query` | `studio.ProcessProfiles`, exact notice/digest/제약 |
| `/api/studio/profile/query` | `Command` → `ProcessApprovalByCommand` |
| `/api/studio/profile/revoke` | `Command`, `ApprovalID`, 원본 `ApprovalCommand` → `RevokeProcess` 후 원본 approval+revocation 조회 |
| `/api/studio/rotation` | `Command`, `Provider`, `ExpectedRevision`, `Mode` → `PublishRotation` |
| `/api/studio/rotation/query` | `Provider`, `Revision` → `Rotation` |
| `/api/crew/publish` | `crew.PublishCommand` → `Root.Publish` |
| `/api/crew/query` | 정확한 nonzero `Revision` → `Root.Query`; `0`은 `404` |

예를 들어 pause 요청은 다음과 같다. `ExpectedRevision`과 `ExpectedScopeRevision`은 직전 owner query에서 가져온다.

```json
{"Project":"project","CommandID":"pause-1","ExpectedRevision":0,"ExpectedScopeRevision":1,"Paused":true,"Reason":"operator drain"}
```

Studio approval의 `Approver`와 `PolicyRevision`은 서버 발급 preview의 expected identity다. 서버가 trusted host/session 구성에서 만든 `ProcessCaller`와 다르면 owner가 거부한다. Payload가 operator/admin이라고 선언해도 권한은 생기지 않는다. Rotation과 account 경로도 Bridge가 인증·Project fence 뒤에 구성한 Studio caller를 사용하며 Studio의 자체 authority validation은 유지한다.

## 보존 경계와 검증

- Flow가 Graph/lifecycle, scope/policy/pause/scoped hold와 claim fence를 소유한다. API에는 Node/Run/PID control, claim, settle, 강제 success, unknown effect 해제나 Git 명령이 없다.
- Start는 현재 한 execution authority를 commit하고 Flow runner를 깨운다. 그 execution 안의 dependency 진행만 자동이며 server restart와 일반 wake는 새 admission 권한이 아니다.
- Scope HTTP payload에 `Resources`를 받지 않는다. Preview/approval은 resource-free owner boundary를 사용한다. Production executor resource binding/dispatch를 이 API가 제공한다고 해석하지 않는다.
- Profile 승인은 exact owner receipt이며 기존 Run manifest를 rewrite하지 않는다. Pause/resume도 owner 승인·budget·park·effect gate를 우회하지 않는다.
- Credential/account 운영 transport는 기존 `OperatorCommands`와 후속 account UI 작업의 경계이며 이 route 표에 노출하지 않는다.

Focused regression: `go test ./internal/bridge -run TestLocalAPI -count=1`. 실제 loopback HTTP, session 종료/재시작, 권한 거부, publish 중복, scope stale, budget ceiling, pause/resume/reopen, Crew receipt, profile 승인/회수, rotation CAS를 확인한다. UI/browser acceptance와 event cursor는 후속 작업이다.
