# 실행 범위와 병렬 실행 admission

> 상태: 승인된 운영 UI의 Flow 계약. B6-UI에서 구현·검증하며 M2/B1·M3/B2의 완료 조건은 바꾸지 않는다.

이 문서는 사용자가 무엇을 어디까지 실행하도록 승인했는지를 정의한다. [Graph 실행 모델](graph-execution.md)의 dependency, claim, retry, integration과 effect safety를 대체하지 않고 그 위에 실행 대상 admission을 추가한다. 화면과 조작은 [UI 설계](ui-design.md)가 정본이다.

## 1. 소유권

Flow가 실행 범위의 정본, preview 계산, 승인 receipt, scope revision과 claim 검증을 소유한다. Bridge는 선택 초안과 owner projection을 표시하고 command를 전달한다. 새로운 scheduler, GoalRun/TaskRun lifecycle 또는 UI 전용 active Task 정본을 추가하지 않는다.

초기에는 Project별 활성 실행 범위를 하나의 versioned record로 표시한다. 이것은 전역 단일 active Task를 뜻하지 않는다. 그 범위 안의 여러 Goal/Task/NodeRun을 기존 Flow capacity와 자원 예약에 따라 병렬 실행한다. 범위 밖에서 이미 실행 중인 Run과 미정산 effect도 숨기지 않는다.

## 2. 시작 대상과 두 가지 Task 의미

| 선택 | 시작 receipt에 고정할 대상 |
| --- | --- |
| 현재 Project 전체 | 현재 Project의 등록·승인된 Goal에 속한 미완료 Task |
| 선택한 Goal | 선택한 Goal의 현재 미완료 Task 전체 |
| 선택한 Task | 그 Task 하나. 미완료 선행은 대기 이유로 표시 |
| 선택한 Task까지 | 하나 이상의 종료점과, 그 완료에 필요한 미완료 선행 Task의 합집합 |

전체는 모든 Project나 이후 생길 작업을 뜻하지 않는다. Draft, canceled/superseded 작업과 승인 후 새로 등록된 Goal/Task를 자동 추가하지 않는다. Park, pause, budget exhaustion과 권한 제한은 범위 선택만으로 해제되지 않는다.

검색·Goal 접기·상태 필터는 화면 표시만 바꾼다. 현재 보이는 항목을 실행 대상으로 암묵적으로 간주하지 않는다. 새 범위 승인 없이 화면 필터가 active scope를 바꾸어서는 안 된다.

Project·Goal·Task의 `시작/재개`는 기존 scope membership을 교체하지 않고 위 대상을 더한다. Project·Goal inventory와 Graph digest는 start preview에 고정하며 이후 publish된 Task를 자동 승인하지 않는다. 시작은 target 자신의 중지 hold만 해제하고 상위·하위의 독립 hold와 Project admission pause를 유지한다.

Project·Goal·Task의 `중지`는 target hold generation과 현재 exact Run authority를 Flow command receipt에 먼저 기록한다. 그 뒤 Bridge가 일치하는 Run/epoch/token context에 취소를 전달한다. 새 claim·takeover·모델·Tool·Git admission은 자기 또는 상위 hold를 통과할 수 없다. stop receipt나 cancel callback만으로 local process 종료, provider 종료, effect/usage 정산 또는 업무 완료를 주장하지 않는다.

## 3. Task 시작과 `여기까지 실행`

일반 Task `시작/재개`는 Task 하나를 승인하고 미완료 선행을 `waiting_dependency`로 표시한다. 사용자가 `여기까지 실행`을 선택한 경우에만 Flow가 필요한 선행 closure를 preview하고 함께 승인한다. 두 조작은 payload와 화면 label을 공유하지 않는다.

```text
A → B → D

A/B 미완료       → A, B, D     → D까지 실행 · 3개 Task
A 완료          → B, D        → D까지 실행 · 2개 Task
B까지 유효 완료  → D           → D만 실행 · 1개 Task
B 실행 중       → B 대기 + D   → D까지 실행
```

`D만 실행`은 다른 정책이 아니라 계산된 범위가 D 하나이고 모든 필요한 선행 조건이 유효하게 완료됐을 때의 표시다. 실행 중인 B를 다시 claim하지 않으며, 새로 시작할 Task가 D 하나라는 이유만으로 선행 완료 전에 `만 실행`으로 표시하지 않는다. D 자체가 이미 완료되었다면 재실행하지 않고 `이미 완료`로 표시한다.

선행 관계는 목록 위치가 아니라 current Task Graph로 계산한다. 공통 선행 Task는 stable identity로 중복 제거한다. 완료된 Task는 현재 revision/input에 유효한 완료 evidence와 Artifact를 재사용하고, 단순히 과거에 succeeded였다는 이유로 재사용하지 않는다.

```text
        ┌─ B ─ D ─┐
A ──────┤         ├─ F ─ G
        └─ C ─ E ─┘

D까지: A/B/D 중 아직 필요한 업무
F까지: A/B/C/D/E/F 중 아직 필요한 업무
D와 E까지: 두 선행 집합을 합치되 A는 한 번만 실행
```

관계없는 분기와 종료점의 후속 Task는 포함하지 않는다. Failed/parked 선행 작업은 제거하거나 완료로 가정하지 않고 필요한 복구·승인을 preview에 표시한다. 첫 버전이 지원하지 않는 cross-Goal/cross-Project dependency는 명시적으로 거부하며 숨은 외부 범위 확장을 하지 않는다.

### Flow 순수 계산 boundary

`internal/flow/execution_scope.go`의 `DecideExecutionScope(project, snapshots, selection)`은
`ExecutionScopeDecision`을 반환한다. `ExecutionScopeSelection.Mode`는 `ScopeProject`,
`ScopeGoals`, `ScopeThroughTasks`이며, 종료점은 Project 내부의 `ScopeTaskRef{Goal, Task}`로 지정한다.
예를 들어 D까지는 `ExecutionScopeSelection{Mode: ScopeThroughTasks, Endpoints:
[]ScopeTaskRef{{Goal: goalID, Task: taskD}}}`를 전달한다.

- 입력 `[]DecisionSnapshot`은 같은 owner read snapshot에서 읽은 Project의 등록·승인된 current
  inventory다. Draft/canceled/superseded 정의와 과거 Run을 current projection으로 섞지 않는다.
  개별 `QueryRuntime` 호출들을 시간차로 합친 결과는 이 일관성 계약을 충족하지 않는다.
- 기존 `DecideFrontier`의 Graph·accepted Run·Artifact 검증과 template completion 판정을 재사용한다.
  Revision/input에 대한 accepted projection 유효성은 기존 storage owner가 보장한다. 유효하지 않은
  과거 성공은 current projection으로 공급하지 않는다. 선행이 미완료인데 후속이 완료된 모순된
  snapshot, 완료 Task의 active Run, 누락 projection/evidence는 오류로 닫는다.
- `Targets`는 중복 제거한 선택 대상, `Required`는 실행 중·failed/parked를 포함한 미완료 closure,
  `Reused`는 current Graph revision과 accepted Node/Artifact evidence다. `Required.Automatic`은
  자동 선행을 구분한다. 결과 목록은 Goal/Task stable identity 순이며 scheduler 순서가 아니다.
- `Required.State`는 파생 Task 상태다. `TaskActive`만으로 실행 중이라고 판단하지 않고
  `ActiveRuns`의 Node/Run identity로 기존 실행을 표시한다. 이 결과 자체는 claim 후보가 아니다.
- `Endpoints.Mode`의 `until`/`only`/`already_complete`는 각 종료점의 전체 선행 완료 여부로
  계산한다. 공통 선행은 한 번 포함하며 독립 분기와 후속 Task는 포함하지 않는다.

Focused 검증은 `go test ./internal/flow -run TestExecutionScope -count=1`이다.
이 boundary는 Run/예약·receipt·revision을 쓰지 않는다. 일관된 Project 조회와 digest,
durable 승인은 아래 owner boundary가 제공하며 production claim은 §5의 transaction fence를 소비한다.

## 4. Start preview와 receipt

Flow preview는 하나의 일관된 snapshot에서 다음을 반환한다.

- Project, 선택 방식, Goal/종료점, Graph와 scope revision.
- 실제 미완료 대상, 자동 포함된 선행 Task, 재사용할 완료 evidence.
- 이미 실행 중인 포함 대상과 범위 밖 실행, 대기/실패/park 이유.
- dependency상 병렬 가능한 관계와 현재 capacity/resource 조건의 claim 후보.
- target hold generation, candidate digest와 기존 membership에 더할 대상.

Preview는 자원 예약이나 실행권이 아니다. start command는 Project-scoped command identity, preview digest와 expected hold/scope/Graph revision을 받는다. 같은 command 재전송은 같은 receipt를 반환한다. 현재 상태에서 대상이나 의미가 바뀌면 갱신된 preview를 요구한다. 단순 capacity 변동은 대기 이유를 갱신하고 실제 claim/호출 예약에서 다시 검사한다.

카드 클릭과 UI의 선택은 표시 변경일 뿐이다. 사용자가 시작 버튼을 누르기 전에 Run을 만들지 않는다. 시작 버튼은 최신 target preview와 exact digest를 사용하는 additive start command를 순서대로 호출한다. 이미 승인된 Task를 제거하는 replacement 경로는 없다.

### Flow preview query boundary

`Root.PreviewExecutionScope(ctx, ScopePreviewRequest)`는 `ExecutionScopePreview`를 반환한다.
예를 들어 `ScopePreviewRequest{Project: project, Selection: ExecutionScopeSelection{Mode:
ScopeThroughTasks, Endpoints: []ScopeTaskRef{{Goal: goalID, Task: taskD}}}}`로 D까지를 조회한다.
`Initialize`로 runtime capacity와 epoch가 준비되어 있어야 한다.

- `scope_preview_query.go`는 admission→writer 순서로 잠근 뒤 단일 read transaction에서 모든
  current Goal의 Graph·Node/accepted Artifact, Run/slot, recovery 이유와 공통 capacity를 읽는다.
  `Policy`는 같은 transaction의 current Project execution policy receipt이며 revision 0은 미승인이다.
  서로 다른 `QueryRuntime` 호출을 합치지 않으며 retry clock도 한 번만 관측한다.
- `Decision`은 순수 closure 결과다. `Selection`은 중복 제거된 선택, `Graphs`는 Project의
  current Goal별 Task Graph revision/digest다. 각 Task의 execution Graph는 `Decision`에 있다.
- `ExistingRuns`는 포함 여부와 과거 Graph identity를 함께 반환한다. 범위 밖 실행 및 current
  projection에서 벗어난 active/quarantined Run도 보존한다. `Nodes`는 포함 Task의 파생 상태,
  dependency/resource/capacity 이유와 durable `NodeRuntimeEvidence`를 구분한다.
- `Parallel`은 Task dependency상 병렬 관계이며 실행권이 아니다. `DependencyReady`와
  `ClaimCandidates`는 다르다. 후자는 기존 integration/conflict admission query와 physical
  resource 충돌을 검사하고 priority·stable identity 순으로 global 여유와 Project concurrency 여유의
  작은 값까지 가상 선택한다. Project 점유는 선택 밖 Goal과 quarantine까지 기존 slot ledger에서 센다.
  실제 admission과 같은 policy 판정으로 미승인은 `execution_policy_required`, 여섯 budget 차원의
  명시적 zero는 `execution_budget_exhausted`, Project 여유 소진은 `capacity_wait`를 표시한다.
  Policy·pause 이유는 dependency/resource 이유를 덮어쓰지 않는다. Scope가 미승인이어도 draft closure는
  계산하며 scope 선택·승인이 budget/pause를 해제하지 않는다.
  같은 Task의 Node는 `DecideFrontier`/`Claim`과 동일하게 `Node.Key` 순으로 선택한다.
  provider/account 가용성은 확정하지 않으며 production scheduler나 claim을 호출하지 않는다.
- `Resources`는 Claim과 같은 trusted adapter 자료를 Goal/Node별로 받는다. nil은 resource-free
  executor를 뜻한다. 명시한 map은 포함된 dependency-ready Node를 모두 커버해야 한다.
  이 query에 UI가 임의 physical authority를 주입하도록 연결해서는 안 된다.
- `CandidateDigest`는 `Domain: "scope-preview"`로 해시 용도를 구분하는 SHA-256이다.
  정규화된 선택·Graph 정의·scope
  revision/change·durable Node recovery/완료 evidence·Run identity·resource 선언을 고정한다.
  policy 승인 유무와 승인 budget limits도 의미 변경으로 고정한다. Global/Project concurrency,
  policy receipt revision·attribution, lease 점유와 retry 시간 경과는 제외한다. 따라서 budget 변경은
  새 preview를 요구하지만 concurrency-only 변경은 승인을 stale로 만들지 않는다. 이는 scope 승인의
  의미 확인이며 budget refill이나 기존 Run policy/usage 변경이 아니다. 과거 승인 command replay는
  계속 원래 receipt를 반환한다. 단순 가용성 변화는 대기 이유/후보만 갱신하며 Project inventory
  전체를 보수적으로 fence한다. Policy 의미와 가용성의 경계는
  [Scope preview policy digest ADR](decisions/scope-preview-policy-digest.md)을 따른다.
- `ScopeRevision`과 기존 membership은 **같은 transaction의 durable active scope record**에서
  읽는다. 미승인 Project만 revision 0과 `Change.Kind: "add"`이며 이후는 `replace`다.
  `scopeChange`가 Added/Removed/Retained를 계산한다. 이 query 자체는 승인 receipt가 아니며
  다른 선택을 preview해도 active scope는 변경하지 않는다.

Focused 검증: `go test ./internal/flow -run "TestScopePreview|TestExecutionScope" -count=1`.
동시 publish 중 snapshot 일관성, 무쓰기, scope 교체 delta, digest semantic fence,
failed/parked·범위 밖 quarantine, 복수 Goal의 공통 capacity/resource와 retry 경과를 검증한다.

### Flow durable 승인 command/query boundary

`Root.ApproveExecutionScope(ctx, ApproveExecutionScopeCommand)`는 최초 승인과 교체에 동일하게
`ExecutionScopeReceipt`를 반환한다. 호출자는 trusted operator adapter이며 agent가 작성한
권한 선언을 승인으로 취급하지 않는다. Bridge operator API 인증은 후속 구현 범위이며 production claim은 §5의 fence를 소비한다.

```go
receipt, err := root.ApproveExecutionScope(ctx, flow.ApproveExecutionScopeCommand{
    Project: request.Project, CommandID: commandID,
    Selection: request.Selection, Resources: request.Resources,
    ExpectedScopeRevision: preview.ScopeRevision,
    ExpectedGraphs: preview.Graphs, PreviewDigest: preview.CandidateDigest,
})
```

- `scope_approval.go`는 admission→writer 순서와 `store.write`를 재사용한다. 동일 transaction의
  Graph inventory·durable scope revision·semantic preview digest를 검증하고 shared
  `flow_receipts`/`flow_events`와 `flow_execution_scopes`를 원자적으로 저장한다.
  SQLite 저장 실패에는 부분 scope/receipt가 남지 않는다.
- Command identity는 Project-scoped이며 다른 owner command와도 기존 receipt namespace를 공유한다.
  동일 재전송은 이후 scope 교체·reopen 뒤에도 원래 receipt를 반환하고 revision을 증가시키지 않는다.
  같은 identity에 다른 payload는 `ErrIdempotencyConflict`다. Selection과 Graph 목록 순서는 정규화한다.
  Resources는 원래 선언을 command digest에 보존한다. Filesystem 정규화 전에 read-only receipt
  조회로 replay를 반환한다. 신규 command만 owner lock 밖에서 정규화하고 최종 write transaction에서
  receipt를 다시 조회하므로, 정규화 중 다른 전달이 완료되어도 중복 승인하지 않는다.
- Expected Graph/scope revision 또는 preview digest 불일치는 `ErrScopePreviewStale`이며 새 preview가
  필요하다. 단순 capacity 변동은 허용하지만 실제 예약·claim은 수행하지 않는다.
- Receipt의 `Revision`은 새 active revision, `Graphs`와 `PreviewDigest`는 승인한 preview evidence,
  `Members`는 승인 시 미완료 Task identity의 고정 집합이다. `Selection`을 나중에 재계산해 새 업무를
  자동 추가하지 않는다. `Change`는 승인 전후의 Added/Removed/Retained다.
- `Root.QueryExecutionScope(ctx, project)`는 현재 승인 receipt를 반환하며 미승인은 revision 0이다.
  Runtime `Initialize` 전에도 query/기존 receipt replay가 가능하지만 신규 승인은 불가능하다.
  Shutdown한 owner는 query와 replay도 거부한다. Preview는 계속 Initialize를 요구한다.
- Scope 승인·축소는 기존 Run/Node lifecycle, slot, physical resource, retry·park·unknown effect를
  변경하지 않는다. Reopen의 기존 recovery는 별도로 수행되며 approval을 rewrite하지 않는다.
  Production claim의 scope membership fence는 이 durable record를 같은 transaction에서 읽는다.

Focused 검증: `go test ./internal/flow -run "TestScopeApproval|TestScopePreview|TestExecutionScope" -count=1`.
재전송·교체·Project 격리·stale Graph/scope/digest·capacity 변동·동시 승인·rollback 및 실행 중 Run과
실제 recovery quarantine의 축소/reopen 보존을 검증한다.

## 5. 실행 범위는 claim 경계다

Flow는 claim transaction에서 current scope revision과 Task membership을 dependency, input, pause, execution capacity와 함께 검증한다. 다른 caller나 UI 재연결이 scope를 우회하지 못한다. 선택 범위가 F까지라면 G는 처음부터 그 범위로 claim할 수 없어야 한다. F 완료 event를 받은 뒤 scheduler 전체를 멈추는 방식으로 경계를 구현하지 않는다.

선택한 Task 안의 정상 Implement/Prepare/Gate/Review/Fix/Publish와 허용된 template repair expansion은 동일한 업무 범위에 포함된다. 새 review round마다 사용자 승인을 요구하지 않는다. 다른 Task/Goal을 추가하거나 종료점을 바꾸는 patch는 범위 재계산·승인을 요구한다. Review expansion이 unrelated in-flight sibling을 stale로 만들지 않는 기존 계약은 유지한다.

범위 변경과 claim 경쟁은 Flow transaction으로 순서가 정해진다. 교체 전 이미 claim된 Run은 `이미 실행 중`으로 공개하며 자동 취소하지 않는다. 교체 후에는 제외된 Task의 새 claim을 허용하지 않는다. 선택 취소, 상세 패널 닫기, 전체화면 종료가 Run cancel을 뜻해서는 안 된다.

범위 축소 때 실행 중 업무를 안전하게 이어갈지 별도 pause/cancel할지 표시한다. 기존 claim의 회수, descendant 정리와 unknown effect quarantine은 기존 Flow/Studio 규칙을 따른다. 승인 범위를 복구해도 restart 때 성공한 작업을 다시 실행하지 않는다.

### Flow claim admission boundary

`Root.Claim`과 이를 호출하는 `DispatchReady`/Bridge dispatch는 모두 `prepareClaim`의 동일한
write transaction을 통과한다. 신규 Run 생성은 `persistClaim` 한 곳에서만 수행한다.

- `executionPauseAdmission` → current Graph/Node snapshot → `scopeClaimAdmission` →
  `DecideFrontier` → `scopeClaimCandidates` → integration/physical resource 예약 순이다.
  미승인은 `execution_scope_required`/`execution_policy_required`, ready 후보가 모두 범위 밖이면
  `execution_scope_excluded` receipt를 반환하고 Run/slot/Node 상태를 쓰지 않는다.
- `scope_claim.go`는 승인한 `Members`의 `(Goal, Task)`만 사용한다. Selection을 재계산하지 않으며,
  새 Goal/Task를 자동 포함하지 않는다. Task 내부 repair expansion의 Graph revision 증가는
  membership을 무효화하지 않는다. Dependency와 exact integration evidence 검증은 유지한다.
- `ExecutionRequest.ScopeRevision`과 `ExecutionRequest.ExecutionPolicy`는 claim transaction에서
  읽은 승인 evidence다. Shared command receipt/event에 원자적으로 고정하고 `ReadClaimMaterial`은
  이 필드까지 exact request로 인증한다. 교체 후 재전송은 이전 receipt이며 새 실행권이 아니다.
- `executionPolicyAdmission`은 모든 Goal의 active/quarantined slot을 Project concurrency에 합산한다.
  명시적 zero budget은 `execution_budget_exhausted`다. Runtime global capacity 및 physical resource
  fence는 별도로 유지하며 capacity 축소가 기존 예약을 제거하지 않는다.
- Bridge `claimBudget`은 인증된 claim 정책을 일반/Fix/ConflictFix의 Studio budget 상한에 적용한다.
  더 엄격한 adapter 상한·pricing·PreviousRun은 보존한다. Studio origin에도 scope revision과 policy
  bytes를 고정한다. 정책 변경만으로 `BudgetReference`를 만들거나 누적 usage를 충전하지 않으며,
  기존 Studio predecessor/unknown-effect/budget-reference 검증을 계속 거친다.
  Flow가 적용한 limit의 accounting provenance는 Project의 Flow budget authority로 안정화한다.
  전체 policy revision/digest·operator attribution은 origin evidence에 두므로 concurrency만 변경해도
  동일 budget의 retry/Fix가 새 승인을 요구하지 않는다. 실제 limit 변경은 계속 exact 비교 대상이다.
- Scope 교체와 pause는 기존 claim의 settle/drain을 막거나 취소하지 않는다. 승인 없는 기존 DB도
  신규 claim에는 실패 폐쇄하며 자동 migration 승인을 만들지 않는다.

Focused 검증: `go test ./internal/flow -run "TestScopeClaim|TestExecutionControl|TestExecutionPolicy" -count=1`
및 `go test ./internal/bridge -run "TestClaimPolicy|TestFlowOwnedCrashMatrix" -count=1`.
Exact Publish Integration confirmation과 다음 claim의 경합, 종료점 후속 차단, 신규 업무 제외,
정상 Fix expansion, scope 교체/reopen/replay, 정책 snapshot·zero budget·Studio 상한을 검증한다.
복수 Goal 후보는 아래 §7의 Project admission도 같은 transaction fence로 선택한다.

## 6. 완료와 중단

Task 완료는 코드 작성 종료가 아니라 해당 template의 completion이다. 개발 Task는 B6의 exact ref 확인을 마친 Publish Integration이 완료 경계다. `D까지`는 D의 review/fix와 통합 확인까지 포함한다.

범위 밖 미완료 Task를 skipped/canceled/succeeded로 바꾸지 않는다. `선택 범위 완료`와 Goal 전체 완료를 구분하고, 남아 있는 Task 수를 표시한다. No-ready 상태만으로 성공을 선언하지 않으며 dependency/capacity/retry wait와 park를 구분한다.

일시정지는 새 admission 중지와 이미 실행 중인 작업의 정산을 구분한다. 취소·권한 회수·예산 변경은 각각 typed owner command다. UI가 lifecycle 상태를 직접 덮어쓰는 성공 처리/재개 버튼은 두지 않는다.

### Flow durable pause/resume command와 drain query

`Root.SetExecutionPaused(ctx, ExecutionPolicyCaller, SetExecutionPausedCommand)`는 Project의
새 admission을 제어한다. Caller는 실행 설정과 같은 trusted operator composition 자료이며
agent payload에서 생성하지 않는다. `Paused: true`는 pause, `false`는 resume다.

```go
state, err := root.QueryExecutionControl(ctx, caller, project)
// err를 처리한 뒤 현재 조회 revision으로 제출한다.
receipt, err := root.SetExecutionPaused(ctx, caller, flow.SetExecutionPausedCommand{
    Project: project, CommandID: commandID,
    ExpectedRevision: state.Control.Revision,
    ExpectedScopeRevision: state.ScopeRevision,
    Paused: true, Reason: "operator requested drain",
})
```

- `execution_control.go`는 claim과 같은 admission→writer→`store.write` 순서를 사용한다.
  `flow_execution_controls`와 shared receipt/event를 원자적으로 저장한다. Project-scoped
  command 재전송은 과거 receipt를 반환하며 다른 payload/principal은 `ErrIdempotencyConflict`다.
- Pause revision은 scope revision과 독립이다. `ExpectedScopeRevision`은 조작 대상의 CAS fence이며
  scope 교체가 pause를 해제하지 않는다. Stale pause/scope revision은 `ErrExecutionControlStale`다.
  최초 record가 없는 Project는 revision 0이며, 이 기본값은 scope/실행 정책 승인 자체가 아니다.
- Resume는 current scope·execution policy 승인과 현재 Crew/Project 권한 상한·명시적 zero budget을
  검사한다. 승인 부족/zero budget은 `ErrExecutionResumeBlocked`다. Receipt의 `ScopeRevision`과
  `PolicyRevision`은 이 검사 evidence다. Resume는 실행권·budget 충전·Node별 park 해제·effect
  정산이 아니다. 개별 Node의 dependency/park/retry, physical resource와 capacity는 다음 claim에서,
  누적 usage와 invocation effect는 기존 호출 budget owner에서 계속 검사한다.
- 모든 production Run 생성은 `Root.Claim`의 `prepareClaim`에서 `executionPauseAdmission`을
  transaction 안에서 소비한다. Pause 이후 신규 claim은 `Reason: "execution_paused"` receipt만
  쓰고 Run/slot을 만들지 않는다. 먼저 claim된 Run은 계속 drain할 수 있으며 lease/settle은 막지 않는다.
  Claim receipt replay는 기존 실행 evidence만 반환한다. Pause 때 거부된 claim은 resume 뒤에도 같은
  receipt를 반환하므로 새 admission 시도에는 새 command identity를 쓴다.
- 재시작 뒤 만료된 owner를 같은 Run으로 이어받는 claim은 기존 slot을 재사용하므로 Project
  동시성 한도가 이미 차 있어도 허용한다. pause·현재 scope membership·정책 승인·명시적 zero
  budget 검사는 유지한다. 원 Run의 policy·resource·사용량과 미정산 effect는 변경하지 않으며,
  새 Run을 만드는 claim은 계속 현재 동시성 한도를 적용한다.
  Dispatch의 lease 갱신 command identity도 새 owner마다 분리한다. 같은 Run ID를 이어받아도
  이전 epoch/token의 갱신 receipt와 충돌하거나 과거 receipt를 새 갱신으로 재사용하지 않는다.
- `QueryExecutionControl`은 Initialize 전에도 pause receipt, 현재 scope revision과 Project의 모든
  running/quarantined `ExistingRuns`를 단일 read transaction에서 반환한다. 범위 밖 Run도 남고
  `Included`는 현재 승인 membership 기준이다. Run 목록이 비었다는 사실은 scope/Goal 성공이 아니다.
  Shutdown한 owner는 command replay와 query도 거부한다.
- Preview의 `Control`은 같은 snapshot의 receipt다. Pause 중에는 `ClaimCandidates`가 비고 후보의
  이유가 `execution_paused`이며, pause/resume revision 변경은 preview digest를 stale로 만든다.
  Scope 승인·pause/resume·reopen은 기존 Run snapshot/unknown effect/예약을 덮어쓰지 않는다.

Focused 검증은 `go test ./internal/flow -run TestExecutionControl -count=1`이다. Claim 경합,
replay/CAS·권한·rollback, scope 교체, drain·park·quarantine, Project 격리와 reopen을 검증한다.
이 pause fence와 §5의 scope membership/revision·`executionPolicyAdmission`은 모든 production
claim에서 함께 적용된다. Resume receipt는 개별 Node의 새 claim 검사를 대신하지 않는다.

## 7. 병렬 관계와 여러 Goal

`의존성상 병렬 가능`은 서로의 완료를 요구하지 않는 관계다. `현재 시작 후보`는 선택 범위와 선행 완료, execution capacity, workspace/effect lease 등을 통과한 현재의 claim 후보 집합이다. 실제 provider/account 호출 자원은 Studio가 route를 정한 뒤 [호출 자원 계약](graph-execution.md#호출-route와-자원-예약)으로 예약한다. 미래 계정 가용성을 UI가 확정된 것으로 표시하지 않는다.

각 쌍이 병렬 가능해도 셋을 동시에 실행할 capacity가 있다는 뜻은 아니다. `병렬 후보 3개 / 현재 시작 후보 2개`처럼 집합의 한도를 설명한다. Graph의 같은 열을 배리어로 사용하지 않는다. B가 통합 완료되고 C가 실행 중이어도 자원이 허용하면 D는 C를 기다리지 않고 시작한다.

Task별 worktree의 동일 소스 경로 변경 예정은 공유 workspace의 실제 write 충돌과 다르다. Source overlap은 integration conflict 위험으로 표시하고, 실제 공유 자원 대기는 별도 이유로 표시한다. 자원 대기를 영구 Task dependency Edge로 저장하지 않는다.

B6-UI는 현재 Project의 복수 Goal에서 후보를 수집하는 최소 Flow admission을 연결한다. UI가 Goal마다 독립적인 무제한 실행 loop를 돌리지 않는다. Goal 간 동률은 명시한 priority와 stable key/identity로 결정하고 공통 execution capacity와 전역 provider 자원을 사용한다. 고급 fairness와 multi-project scheduler는 후속 범위다. M3/B2의 Goal-scoped claim API와 완료 조건은 변경하지 않는다.

### Flow Project admission과 완료 조회 boundary

`Root.ClaimProject(ctx, ProjectClaimCommand)`는 승인된 고정 membership의 복수 Goal을 단일
claim transaction에서 관측하고 Task priority 내림차순, Goal identity, Task key/identity,
Node key 순으로 한 후보를 선택한다. Preview의 `observeScopeCandidates`를 재사용하며 실제
예약 전 `prepareClaim`으로 같은 snapshot에서 재검증한다. Goal-scoped `Root.Claim`은 유지한다.

- `ProjectClaimCommand.Resources`는 trusted adapter의 Goal→Node resource map이다. 명시한 map의
  누락은 실패 폐쇄하고 nil만 resource-free다. Scope/policy/pause, dependency/retry,
  integration 및 physical resource fence와 Project/global capacity를 모두 적용한다.
- `claimPrepared`가 두 admission 경로의 receipt/Run/slot/lease를 원자적으로 기록한다.
  `project_claim` digest는 Goal claim과 구분하며 replay/reopen은 이전 request만 반환한다.
- `Root.DispatchProjectReady(ctx, command, concurrency, execute)`는 기존 `DispatchBatch`의
  bounded wave, lease handoff, 개별 Cancel/Done 및 partial-error drain을 재사용한다. 예:
  `root.DispatchProjectReady(ctx, flow.ProjectClaimCommand{Project: project, CommandID: waveID},
  2, execute)`. 새로운 wave는 새 command identity를 사용한다. 개별 Run 정산 후 새 wave를
  호출할 수 있으며 `batch.Wait()`나 형제 Run 전체 완료를 refill의 전제 조건으로 삼지 않는다.
- `Root.QueryExecutionScopeProgress(ctx, project)`는 단일 read snapshot에서 `ScopeRevision`,
  `Complete`, 미완료 membership `Remaining`, Goal별 전체/제외 잔여 Task 수와 파생 `State`,
  범위 밖까지 포함하는 `ExistingRuns`를 반환한다. Initialize가 필요하며 쓰기는 없다.
  새 업무를 selection으로 재계산하지 않는다. 누락 current member, failed/parked, 실행 중 또는
  포함 Task의 quarantine이 있으면 완료가 아니다. 성공 evidence가 있어도 미정산 effect는 남는다.
- 후보가 없고 검증된 scope 완료이면 `scope_complete`, 아니면 resource/integration/park/failure/
  retry/dependency 또는 capacity/pause 이유를 반환한다. No-ready 자체는 성공이 아니다.
  Scope 밖 미시작 Task/Node는 settle projection에서도 lifecycle을 보존하며, 범위 축소 전에
  시작된 작업은 계속 정산한다. Scope 완료를 Goal 성공으로 기록하지 않는다.

Focused 검증: `go test ./internal/flow -run TestProjectAdmission -count=1`.
Priority/tie·공통 capacity 경합, resource omission/conflict, pause/policy/replay/reopen,
새 Goal 제외, B/C 중 B만 완료된 뒤 D refill, exact integration confirmation 전후의 후속 admission,
완료·제외 lifecycle 및 quarantine 보존을 검증한다. 고급 fairness, 자동 polling/refill loop와
multi-project scheduler는 제공하지 않으며 UI adapter 연결은 후속 Bridge 작업 범위다.

## 8. 최소 acceptance

1. A/B/D 상태별로 위 네 가지 범위와 `까지/만` 표시를 확인한다. 실행 중 선행 Task의 Run을 중복 생성하지 않는다.
2. 복수 종료점의 공통 선행 작업은 한 번만 포함되고, 완료된 선행 evidence는 재사용된다.
3. F까지 승인한 상태에서 F의 publish 결과와 다음 claim이 경쟁해도 G를 claim하지 않는다.
4. 승인 뒤 생긴 Goal/Task, 검색 필터와 접힌 Goal이 active scope를 암묵적으로 바꾸지 않는다.
5. Preview 승인과 scope 교체의 stale revision, 동일 command 재전송, claim race와 restart를 검증한다.
6. Scope 축소가 기존 Run이나 unknown effect를 숨기거나 강제 완료시키지 않는다.
7. B와 C가 병렬 실행 중 B만 완료되면 C를 기다리지 않고 D가 진행할 수 있다.
8. 여러 Goal이 공통 execution/account/quota-group capacity를 경쟁해도 한도를 중복 배분하지 않는다.
9. 정상 Fix/Review expansion은 범위 안에서 이어지고, 새 업무 추가는 재승인 없이 실행되지 않는다.
10. 범위 완료와 Goal 완료를 구분하고 excluded Task의 lifecycle을 변경하지 않는다.
