# Studio Agent Run manifest 저장 경계

Studio는 Agent Run identity, immutable admission과 append-only execution evidence를 소유한다. 이 문서는 현재 public storage 계약을 설명한다. 의미 정본은 [Run Manifest](agents-and-runtime.md#run-manifest)와 [process profile ADR](decisions/process-execution-profiles.md)이다.

## 입력과 소유권

`internal/studio`는 Flow/Crew package를 import하지 않는다. 인증된 composition이 Flow의 exact claim·Agent 배정과 Crew profile snapshot을 Studio-owned 계약으로 변환한다. Model argument로 이 API를 호출하거나 Project 운영자 identity를 신뢰해서는 안 된다.

- `NodeRunRequest`는 Flow `ExecutionRequest` 중 Studio가 실제 소비하는 claim identity, graph revision, fixed inputs, retry policy, workflow/session continuation과 budget reference를 보존한다. Composition은 전체 구조체 JSON 왕복 대신 이 필드를 명시적으로 매핑하고 Graph/input/retry policy와 Node/input binding을 `json.RawMessage`로 한 번 인코딩한다. payload와 checkpoint는 문자열 projection으로 바꾸지 않는다. Flow가 소유하는 mutable resource와 integration authority는 이 DTO에 포함하지 않는다.
- `CaptureNodeRunRequest`는 이 Flow→Studio 경계에서 identity, JSON 자료, Node/input binding, payload digest를 검증하고 모든 raw bytes를 분리 복사한다. 잘못된 자료는 `ErrConflict`, Go JSON 인코딩 실패는 Bridge가 field 문맥을 붙인 원 오류로 반환한다. 실행 authority가 없는 `PlanWorkSession` projection도 같은 자료 검증을 통과하지만 Studio admission 권한을 만들지는 않는다.
- `CaptureCrewMaterial(json.Marshal(snapshot.Material()), snapshot.Digest())`는 전체 Crew material의 SHA-256과 binding 필드를 확인하고 private bytes로 보존한다. 실제 호출에서는 Go의 다중 반환값을 먼저 처리한다. 이 함수는 transport 무결성을 확인할 뿐 Crew publish authority를 발급하지 않는다.
- `ExecutionOrigin`은 `OriginNodeRun` 또는 향후 `OriginRoom`의 tagged union이다. 현재 `Admit`는 정확히 하나의 NodeRun 출처만 허용한다.
- `LaneRef.RoleRevision`에는 Crew Role Contract digest의 lowercase hex를 전달한다. Project, Agent와 contract가 Crew material 및 저장된 Lane과 일치해야 한다.

## Admission과 evidence

`Store.Admit(ctx, AdmissionCommand)`는 Studio-generated `AgentRunID`, SHA-256 `Digest`, `AdmissionSnapshot`을 반환한다. Snapshot은 Lane, claim/input, 전체 Crew material과 digest, execution scope/profile, 승인 원본, 초기 Context View reference 및 budget을 고정한다. Crew material에는 Agent/Role 설정 revision, Role Contract와 동일 Skill catalog/초기 선택, Agent Tool authority 및 routing 제약가 포함된다.

신규 Flow 실행은 공유 ExecutionID가 AgentRun identity이고 Project/WorkExecution identity가 admission idempotency key다. Native 업무 또는 admission 전 중단에는 AgentRun이 없을 수 있다. 과거 Project별 Flow ID와 별도 Studio ID의 연결은 원문 이력으로 보존한다. 같은 payload는 같은 manifest이며 execution origin, Lane, budget 또는 설정이 달라지면 `ErrConflict`다. Retry/resume로 새 실행을 승인하려면 Flow가 새 NodeRun identity를 제공해야 한다. 현재 실행권의 유효성, Context View의 수용 가능성과 resource availability는 저장 성공으로 증명되지 않는다.

`BudgetSnapshot`의 각 pointer는 `nil`이면 unset이다. 명시적인 0도 보존하며 cap에는 값/출처/주체/이유를 요구한다. 숨은 step 기본값을 생성하지 않는다. Execution scope digest는 인증된 composition이 origin, workspace/scratch와 허용 capability를 포함해 계산해야 한다.

`Store.Manifest(ctx, lane, run)`은 detached snapshot을 반환한다. 설정 변경이나 반환값 수정은 저장된 admission에 영향을 주지 않는다. 최대 manifest 크기는 4 MiB다.

`Store.AppendEvidence(ctx, EvidenceCommand)`는 invocation 또는 usage의 durable reference/digest와 invocation identity를 별도 append-only table에 기록한다. 같은 Run/command는 동일 receipt를 반환하며 payload 충돌은 거부한다. 이 API는 실제 route/usage operation journal을 대체하거나 Flow 업무 수락을 승인하지 않는다. `QueryEvidence(ctx, lane, run, after, limit)`은 해당 Lane의 Run만 1–100개씩 반환한다. Shared journal에 manifest나 private execution evidence를 자동 노출하지 않는다.

## Process 승인과 비활성 경계

`ProcessProfiles()`는 ADR의 Windows/amd64·Linux/amd64 trusted-local exact profile/platform과 위험 고지·제공 제한·활성화 조건을 조회한다. `RiskDigest`는 `RiskDigest` 필드가 zero인 `ProcessProfile`의 Go JSON bytes에 대한 SHA-256이다. UI는 조회한 고지를 표시하고 digest를 그대로 제출한다. Catalog 조회나 선택은 native 검증 또는 Tool 활성화 evidence가 아니다.

`Store.ApproveProcess(ctx, ProcessCaller, ApprovalCommand)`는 프로필 선택과 명시 승인을 하나의 원자적 durable command로 저장한다. 별도의 mutable 기본 프로필이나 자동 fallback은 없다. Caller는 인증된 server composition이 현재 Project 운영자 권한에서 만들며 client JSON이나 Agent 출력에서 역직렬화하지 않는다. Project·operator·principal·현재 policy revision을 검사하고 payload의 `Approver`/`PolicyRevision`과 대조한다. ADR의 exact profile/platform과 `RiskDigest`, scope와 유한한 유효 기간을 요구한다. 권한 불일치는 `ErrProcessAuthority`, 미지원·미선택·stale profile/notice는 `ErrProcessProfileStale`다.

Project/command의 동일 payload는 같은 `ProcessApproval` ID/digest를 반환하며 만료를 연장하지 않는다. 다른 payload 재전송은 `ErrConflict`다. `Store.RevokeProcess(ctx, caller, project, approvalID, command)`는 caller 권한을 다시 검사하고 별도 append-only 취소 기록을 저장한다. 동일 회수 재전송은 중복 기록을 만들지 않으며 회수가 실행 종료나 effect 정산을 의미하지 않는다.

`Store.ProcessApprovalByCommand(ctx, caller, project, command)`는 재접속 시 원래 승인 receipt와 `ProcessRevocation` 목록, `Expired`·`PolicyStale`·`ProfileStale` 상태를 반환한다. Query는 만료·취소·stale 기록도 그대로 보존하며 승인 갱신이 아니다. 존재하지 않는 command는 `sql.ErrNoRows`다. 이전 형식의 위험 digest 없는 receipt도 조회할 수 있으나 새 admission/dispatch는 실패 폐쇄한다; 기존 manifest와 DB를 backfill/rewrite하지 않는다.

Profile이 선택된 admission은 현재 승인 receipt의 Project/profile/platform/scope/만료/취소를 검사하고 receipt 원본과 digest를 snapshot에 고정한다. 취소 또는 만료 뒤 `Admit` 재전송도 거부하지만 기존 manifest는 `Manifest`로 조회할 수 있다. Profile이 없는 admission은 process 권한이 없으며 부분적인 profile selection은 거부한다.

승인 저장은 실제 운영자 인증 구현이 아니다. Composition은 운영자 권한을 확인해야 한다. Executor는 dispatch 직전에 현재 권한·취소·만료와 exact scope를 다시 검사해야 하며 native containment 검증 전에는 process를 활성화하지 않는다. Trusted-local은 sandbox가 아니다. Bridge local API와 승인 화면은 이 owner command/query를 소비하며 caller 인증은 별도 transport 경계에서 구현한다.

승인 command 회귀는 `TestProcessApprovalRequiresRiskDigest`, `TestProcessProfilesExactNotices`, `TestProcessApprovalRejectsCallerAndStaleSelection`, `TestProcessApprovalReconnectAndImmutableManifest`, `TestProcessApprovalConcurrentReceipt`, `TestProcessApprovalLegacyHistoryFailsClosed`가 고정한다. `TestProcessApprovalAdmission`과 `TestProcessApprovalFence`는 기존 manifest·spawn 승인 fence를 함께 검증한다.

## 저장과 검증

Studio는 현재 schema만 초기화하며 다른 schema는 변환 없이 거부한다. Admission, evidence, 승인과 취소의 UPDATE/DELETE는 SQL trigger로도 거부한다. Flow table은 수정하지 않는다.

M5-T03 base: `396380def42358b076e425cdf3371212d292b938`. 변경 경로는 `internal/studio/{admission_material.go,manifest.go,approval.go,evidence.go,manifest_schema.sql,store.go,manifest_test.go,manifest_safety_test.go}` 및 이 문서와 `studio-journal.md`다. 최종 head/tree와 review/integration receipt는 relay가 소유한다.

- `TestManifestImmutableReopen`, `TestAdmissionRejectsInvalidAndPinsConfig`: durable reopen, claim 충돌, detached snapshot, 설정 revision 변경, 명시 cap/unset, scope 거부.
- `TestManifestEvidenceSeparate`, `TestManifestConcurrentReplay`: admission/evidence 분리, 동일 명령 재전송, 동시 admission 단일 identity, SQL mutation 거부.
- `TestProcessApprovalAdmission`, `TestManifestRejectsIncompatibleSchemaWithoutMutation`: 승인 binding/취소/reopen, 만료 연장 충돌 및 호환되지 않는 schema의 무변경 거부.
- Windows native: `go test ./...`, `go vet ./...`, `gofmt`와 freshly built `structurecheck -root .` 검증. Process 실행 및 다른 OS native/compile-only 검증은 미수행이다.
- Gate artifact 위치: relay session `M5-T03-396380def423/tmp/`의 `red.log`, `go-test.log`, `go-vet.log`, `structure-report.json`, `structure-stderr.log`. 기존 Flow soft warning은 이번 Studio 변경의 finding이 아니다.

현재 adapter는 고정 Crew route와 context reference를 소비하고 catalog 검증·실제 invocation operation 원본을 Studio에 보존한다. Flow lifecycle 변경은 exact observation/acceptance command를 통해서만 수행한다.
