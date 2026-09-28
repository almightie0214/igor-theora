# Flow kernel의 B3/B4 소비 경계

이 문서는 구현된 Flow kernel과 Bridge composition의 연결 위치, 검증 evidence 및 후속 Crew/Studio의 소비 경계를 안내한다. Lifecycle 정본은 [Graph 실행 모델](graph-execution.md), owner는 [소유권](glossary-and-ownership.md), 구체적 kernel 계약은 [B2 설계](design/M3-B2-FLOW-GRAPH-KERNEL.md)다. Queue/handoff 상태나 실제 provider 실행 완료를 선언하는 문서가 아니다.

## 구현 진입점

| 소비 경계 | 실제 구현 |
| --- | --- |
| Immutable Goal bundle, Graph revision, port, retry policy | `internal/flow/graph.go`, `validation*.go` |
| Flow-owned schema와 configured connection/atomic transaction | `internal/flow/schema.sql`, `store.go` |
| Project-scoped publish, revision CAS, historical query, receipt | `internal/flow/publish.go`, `canonical.go` |
| Persisted current ready/runtime query | `Root.QueryRuntime(ctx, project, goal)` — `internal/flow/query.go` |
| Pure AND/branch/skip/Task·Goal completion | `internal/flow/frontier.go`, `decision*.go` |
| Epoch, atomic claim, fixed revision/input binding/policy, lease | `internal/flow/claim.go`, `runtime.go` |
| Result/Artifact settlement, normalized failure, retry/park/resume | `internal/flow/settle.go`, `failure_policy.go`, `resume.go` |
| Interrupted recovery, stale token rejection, quarantine | `internal/flow/recovery.go` |
| Initialize-before-ready, shutdown-before-DB/lock-release | `internal/bridge/runtime.go`, `internal/flow/root.go` |

Bridge는 exclusive data-directory lease 아래 DB를 열고 `flow.Open`과 `Initialize`를 완료한 뒤 ready 경계로 진행한다. Execution claim lease는 30초이며 숫자형 runtime capacity는 없다. 초기화/복구 실패는 ready 없이 오류로 반환되며 partial initialization의 DB/lock은 정리된다. Crew/Studio root는 기존 bootstrap boundary를 유지한다.

`Shutdown`은 mutation admission을 닫고 admitted transaction의 종료를 기다린다. Borrowed DB는 Flow가 닫지 않는다. Running execution을 성공으로 위조하지 않고 다음 initialize의 recovery 대상으로 남긴다. Bridge가 이후 DB와 lease를 순서대로 해제한다. Production에는 fake dispatch loop, Graph seed CLI 또는 crash flag가 없다.

## Persisted read 소비 계약

`QueryBundle`은 immutable 정의 조회다. 실행 관측에는 initialize 이후 `Root.QueryRuntime(ctx, project, goal)`을 사용한다. `RuntimeQuery.Snapshot`은 current revision의 Node/accepted Run/Artifact metadata binding, `Nodes`는 persisted reason·retry count/duration·latest Run state·slot state를 반환한다. `Goal`과 `Tasks`는 persisted lifecycle이며 `Frontier`의 derived lifecycle과 구분한다. `Frontier.Ready`의 순서와 reason은 Claim과 같은 pure evaluator가 결정한다.

모든 값은 하나의 read transaction에서 읽은 owned value다. 다른 project의 identity/evidence는 반환하지 않는다. `SlotState`는 exact claim/resource 상태 projection이며 실행 수 상한이 아니다. Query는 admission/writer 순서로 짧게 직렬화하여 settlement와 in-memory retry 관측도 일치시킨다. RetryNotBefore는 evaluator용 대기 관측이고 원 duration은 `Nodes.RetryDelay`다. Query는 Claim과 같은 monotonic retry anchor를 최초 관측할 수 있지만 기간·소비량을 리셋하지 않는다. Reopen은 기존 정책대로 첫 관측부터 보수적인 full wait를 적용한다.

조회는 Run·slot·event·receipt·lifecycle을 쓰지 않으며 lease recovery나 실행권을 부여하지 않는다. 실제 실행에는 여전히 `Claim`이 필요하다. DB handle, claim token, Artifact payload, HTTP/CLI/UI 및 B4 reconciliation API는 노출하지 않는다.

## 실행 검증 evidence

- `internal/bridge/flow_crash_test.go`: test executable의 owned helper가 실제 Flow command를 호출한다. Test-only SQLite driver가 publish/claim commit 직전·직후, result transaction 첫 write 뒤·commit 직전·직후에 멈춘다. Parent는 boundary acknowledgement와 exclusive lease 보유를 확인하고 exact process를 kill/Wait한 뒤 같은 DB를 연다.
- 같은 fixture의 `decide/after`: A의 생산 Node가 수락한 Artifact binding을 보존하고 다음 Node만 ordinal `2`로 재시도한다. Late result를 거부하고 선택된 leaf 뒤에만 B를 claim한다. 모든 상태 변경은 command로 수행하며 direct SQL completion seed를 사용하지 않는다.
- `internal/bridge/flow_ready_failure_test.go`: incompatible outstanding claim/effect가 recovery를 막으면 ready가 나오지 않고 lock이 해제된다.
- `internal/flow/shutdown_test.go`: transaction drain, borrowed DB 보존, late settlement 차단과 running history 보존을 확인한다.
- 기존 `internal/flow/*_test.go`: persistence, validation, deterministic frontier, concurrent claim, result atomicity, retry budget, recovery 반복과 unknown-effect quarantine을 검증한다.
- 기존 `internal/maestro/real_bridge_test.go`: 실제 binary process smoke를 유지한다.

검증 command는 저장소 루트에서 수행한다. `TMP`/`TEMP`는 relay task tmp로 설정하고 build output도 같은 tmp에 둔다.

```text
go test ./...
go build -o <task-tmp>/ ./cmd/...
<task-tmp>/structurecheck.exe -root .
```

Unix에서는 checker의 `.exe` suffix를 생략한다. 구조 gate의 정식 interface는 [M1 §3](design/M1-B0-REPOSITORY-STRUCTURE-GATE.md#3-stable-command-contract)을 따른다.

## 후속 구현의 안전 경계

B3 Crew는 Role/Agent/Tool authority 명부를 소유하며 Flow SQL을 쓰지 않는다. Flow가 current 명부 snapshot에서 Agent를 선택하고 claim과 함께 배정한다. `executor_key`는 opaque adapter key이며 model 이름이 아니다. B4 Studio는 typed command와 normalized evidence를 소비한다. Execution request의 input은 immutable Artifact **metadata binding**이다. `Root.ReadClaimMaterial(ctx, request)`는 현재 active claim의 전체 receipt와 exact revision을 인증한 뒤 Goal/Task objective, Node 정의 및 해당 input의 payload/digest/provenance를 반환한다. Bridge는 이를 Studio `TaskMaterial`로 admission에 고정하며 Studio의 direct Flow SQL로 우회하지 않는다.

DB claim과 receipt replay는 external exactly-once를 보장하지 않는다. 실제 effect를 도입하기 전 dispatch intent, execution deduplication, descendant process 정리, effect reconciliation, resource fencing/release가 필요하다. Unknown replay/effect를 safe로 올리는 fallback은 없다. Test fake만 side-effect-free evidence를 제공한다.

Agent Run/checkpoint와 승인 budget 집행은 B4가 연결한다. NodeRun retry count를 Agent Step cap으로 해석하지 않는다. 실행 중 Graph 변경, OR join, review branch expansion과 integration admission은 후속 Graph/template 계약 없이 확장하지 않는다.
