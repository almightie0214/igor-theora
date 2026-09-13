# Maestro conflict incident 소비

이 문서는 Maestro의 durable conflict incident와 Flow 진단 command/query 연결을 설명한다.
설계 권한은 [Maestro bootstrap conflict 복구](maestro.md#bootstrap-integration-conflict-복구)에 있다.
제한된 repair 결정과 영속 전달은 같은 incident owner가 담당한다. 실제 Graph 적용은 Flow,
provider/Fix 실행은 Studio가 담당하며 semantic 오류를 supervisor health 실패로 해석하지 않는다.

## Public boundary와 저장

[incident.ConflictIncidents](../internal/maestro/incident/store.go)는 Maestro가 소유하는 SQLite DB를
빌린다. Composition은 DB lifetime과 exclusive directory ownership을 보장하고, 살아 있는 DB당
store 하나를 공유한다. Bridge DB를 열거나 Flow table을 직접 쓰지 않는다.

```go
incidents, err := incident.OpenConflictIncidents(ctx, maestroDB)
// err를 처리한 뒤, 신뢰한 Flow command/query peer를 주입한다.
err = incidents.Reconcile(ctx, peer, project)
item, err := incidents.Query(ctx, project, notificationIdentity)
observation, err := incidents.ObserveAnalysis(ctx, peer, project, notificationIdentity)
```

[ConflictFlow](../internal/maestro/incident/conflict.go)는 기존 `flow.Root`가 만족하는 typed port다.
`QueryIntegrationConflicts`, `QueryBundle`, `RequestConflictAnalysis`, `QueryConflictAnalysis`만
노출하며 dispatch, Git, graph write 또는 supervisor restart 권한은 없다.

- Incident identity는 JSON `["maestro_conflict", project, notificationIdentity]`의 SHA-256 hex에
  `conflict/`를 붙인다. DB primary key는 `(project, source)`이며 identity도 unique다.
- 원 notification을 먼저 저장한다. 재전송에서 mutable acknowledgment를 제외한 source evidence가
  바뀌거나 다른 incident acknowledgment가 오면 실패 폐쇄한다.
- 최초 command는 현재 `QueryBundle`의 Task revision과 고정된 policy budget reference를 읽어
  저장한 뒤 전송한다. CommandID는 `<incident>/analysis`이다. 외부 호출 중 DB lock/transaction은 없다.
- `open`은 아직 admission receipt가 없는 의미적 incident이고, `investigating`은 receipt가 저장된
  incident다. Flow admission 거부/일시적 연결 실패는 오류로 반환하며 원 command를 보존한다.
  자동으로 revision·budget을 바꾸거나 supervisor restart를 요청하지 않는다.

## Crash와 재전송

`Reconcile`은 acknowledged source도 조회한다. Flow가 analysis와 notification ack를 commit한 뒤
응답이 유실되어도 source를 놓치지 않는다. 로컬에 저장된 모든 source도 재조회해 미정산 요청을
재전송한다. Flow admission receipt는 [Flow conflict 분석 계약](flow-conflict-analysis.md)에 따라
재사용되므로 incident·Node·Run 권한을 새로 만들지 않는다.

| 중단 경계 | 재시작 동작 |
| --- | --- |
| incident 저장 전 | durable Flow notification을 다시 소비 |
| incident 저장 후 command 저장 전 | 현재 Task를 조회하고 최초 command 저장 |
| command 저장 후 Flow commit 전/후 | 저장한 exact command만 재전송 |
| Flow receipt 수신 후 로컬 receipt 저장 전 | 같은 Flow receipt를 재조회가 아닌 command replay로 회수 |
| 로컬 receipt 저장 후 | 새 요청 없이 Flow result/query로 상태 확인 |

`ObserveAnalysis`는 저장한 admission receipt와 Flow query receipt를 대조한다. Proposal은 현재
accepted Run의 Artifact이며 분석 성공 자체는 incident 해결·Task 완료·repair 승인으로 해석하지 않는다.
Source의 H는 conflict 당시 관측일 뿐 현재 Git head 확인이 아니다.

## Process 경계와 후속 소비

기존 `internal/maestro` watchdog의 database-free 의존성 경계는 유지한다.
의미적 기능은 `internal/maestro/incident`에 분리하며 import gate는 이 owner의 Flow typed dependency만
허용한다. 기존 `bridgewire` lifecycle frame에 의미적 payload를 섞지 않는다.

`cmd/maestro`는 API 기동 시 별도 `data-dir/maestro`의 OS exclusive lease와 Maestro DB를 열고
`RunProcessPeer`를 실행한다. Bridge는 별도 상속 pipe에 process peer의 origin/project/bearer를
전달한다. UI bearer와 peer bearer는 서로 다른 route에 적용되며 local-no-auth도 private peer
인증을 해제하지 않는다. Bridge DB를 다른 process에서 열지 않고 기존 Flow typed command/query를
loopback HTTP로 연결한다. Watchdog는 semantic DB·Flow·Crew에 의존하지 않는다.

실제 process peer는 Bridge 세대가 바뀌면 새 endpoint로 재연결하며 주기적으로 `Reconcile`을
호출한다. 저장된 notification을 수집하고, graph에 기존 ConflictAnalysis policy가 있으면 exact
분석 command를 봉인·전송한다. 오류는 semantic 관측이며 Bridge health 실패로 올리지 않는다.
Maestro의 읽기 관측은 private peer로 Bridge의 UI projection에 전달하며 5초간 갱신되지 않으면
stale/query failure로 표시한다. 원본 incident와 command는 Maestro에만 저장된다.
accepted 분석 뒤에는 현재 owner assessment를 읽고 제한된 repair 결정을 봉인·전달한다.
봉인된 명령은 새 head/Crew/assessment 조회보다 replay가 우선이며 조회 실패를 영구 park로 바꾸지 않는다.
`DecisionState=pending_delivery/applied`와 action/reason은 결정 전달의 관측이며 Task 성공이 아니다.

`TestMaestroProcessPeerConsumesConflictAndReplaysAfterCrash`는 격리된 기존 owner conflict fixture를
실제 Maestro/Bridge CLI가 소비해 단일 analysis를 만들고 child crash 뒤 재사용하는 것을 확인한다.
fixture의 사전 conflict 상태는 실제 모델/merge 성공 근거가 아니다. integration target이 설정된
새 일반 Task는 분석 policy를 포함하고 owner가 만든 분석 Node를 canonical Conductor의 기존
dispatch에 연결한다. 기존 Graph의 policy를 자동 변환하지 않는다. 실제 분석 실행 검증과 owner
현재 owner 관측을 모으는 자동 assessment/delivery는 아래의 제한된 결정·영속 전달 경계를 소비한다.
기존 Flow claim이 분석 Node를 실행하는 유일한 경계이며 별도 runner는 없다.
[`DecideRepair`의 제한된 repair 결정](maestro-repair-decisions.md)은 `Query`의 source/command/receipt와
`ObserveAnalysis`의 accepted proposal을 소비한다. 새로운 revision으로 재결정하는 정책은 이
소비자의 자동 replay에 넣지 않는다.

## 검증 evidence

M7-T08 base는 `dc6c18f8cd27fdbf7645c7ac9127cc5cbb33ac49`이며 worker는 commit/head를 만들지 않는다.
최종 tree와 integration identity는 relay가 기록한다. 변경 경로는 `internal/maestro/incident/*`,
`internal/flow/maestro_conflict*_test.go`, `internal/bridge/boundary_test.go`와 이 문서다.

- `TestConflictIncidentLostResponseReopen`: SQLite close/reopen과 exact command 보존.
- `TestConflictIncidentConcurrentDelivery`: 동시 알림의 단일 incident와 Project query 격리.
- `TestConflictIncidentPersistenceFailureBoundaries`: incident/command/receipt write 실패 rollback과 재개.
- `TestConflictIncidentAdmissionRejectionPreservesRequest`: stale revision, admission 거부, runtime unavailable 보존.
- `TestConflictIncidentBindingAndObservation`: source/ack/result receipt 변조 거부와 의미적 상태 보존.
- `TestMaestroConflictBridgeAndMaestroRestart`: 기존 실제 Flow fixture를 재사용해 양 owner reopen,
  Flow commit 후 응답 유실, 중복 알림, analysis Node 하나·active Run 최대 하나, accepted Artifact query,
  원 Publish completion과 Task park 보존을 확인한다. 실제 provider/IPC 실행을 의미하지 않는다.
- `go test ./internal/maestro/... ./internal/flow ./internal/bridge ./cmd/maestro ./cmd/bridge ./internal/bridgewire -count=1`
- `go vet ./...`, `structurecheck -root .` 및 변경 Go 파일의 `gofmt` 검사.

Windows native 검증 로그는 relay session `M7-T08-dc6c18f8cd27/tmp`의 `incident-red.log`,
`incident-focused.log`, `owner-tests.log`, `vet.log`, `structure.json`, `structure.stderr`에 보존한다.
다른 플랫폼 native 실행이나 전체 Studio suite 실행을 주장하지 않는다.
