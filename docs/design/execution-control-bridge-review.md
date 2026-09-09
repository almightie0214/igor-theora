# 실행 제어와 Bridge 연결부 독립 검토

이 문서는 M8-T23 독립 Reviewer의 source 검토와 확인된 finding 근거다. 수정 owner는 Flow이며 Bridge는 그 query를 소비한다. 제품 구현, 큐·handoff 갱신, Issue/PR 게시와 통합 승인을 대신하지 않는다. 검토 범위와 stop line의 정본은 [M8-T23](M8-B6-UI-OPERATIONS.md#m8-t23), 수정 명세는 [M11](M11-REVIEW-FOLLOWUPS.md#task-명세)이다.

## 판정과 exact 입력

**확인된 P2 finding 2건. 무지적 PASS가 아니며 T08 진입 승인을 부여하지 않는다.** 독립 검토·재현·M11 명세 인계와 finding 해소는 별개다. 두 후속 수정의 독립 재검토와 통합이 필요하다.

- 이번 세션은 선행 구현 세션과 별개이며 `{solo}`로 직접 source를 검토했다. 외부 review 도구나 하위 에이전트를 사용하지 않았다.
- 구간 base: `fe8ccad9b65e9569e83bd724f7d8973a78a6f181`, tree `307055ab2989bb4fb64391d1f84c632036c9c5d3`.
- 검토 head 및 worker 시작 revision: `a76a24c86515508dacfdaafd9de652ad033bd012`, tree `b71fe0212fb02d80585768440b3eb984d2038d2c`.
- 실제 순서: T01 → T02 → T03 → T19 → T22 → T04 → T05 → T20 → T06 → T07. `git log`의 해당 구간과 `git diff --stat fe8ccad HEAD`를 대조했다. 시작 worktree는 clean이었다.
- 변경 경계: `internal/flow`의 scope/policy/control/claim/Project admission/query, `internal/bridge`의 claim policy/local API/projection, `internal/studio`의 profile approval/dispatch evidence/query, `internal/crew/query_current.go`, `internal/maestro/incident/query.go` 및 관련 test·public 문서.
- 기존 근거는 현재 source의 focused fixture와 public 계약을 재사용했다. 원격 선행 PR의 review 댓글·gate 로그는 이번 세션에서 조회하지 않았으며 그 PASS를 추정하지 않는다.
- 이 산출물은 문서-only delta다. 위 tree는 **제품 검토 대상**이며 이 문서를 포함한 최종 reviewed tree/commit·target-ref를 뜻하지 않는다. 그 identity와 통합 근거는 relay가 기록한다.

## 경계별 대조

| 경계 | source 및 기존 focused 근거 | 이번 확인 |
| --- | --- | --- |
| Closure와 유효 completion | [DecideExecutionScope](../../internal/flow/execution_scope.go), [indexScopeSnapshots](../../internal/flow/execution_scope_selection.go); `TestExecutionScope*` | current Graph/accepted Artifact 검증 재사용, 공통 선행 중복 제거, 실행 중·failed/parked 유지, 미지원 외부 dependency 거부 |
| Preview/digest/승인·교체 | [PreviewExecutionScope](../../internal/flow/scope_preview_query.go), [scopePreviewDigest](../../internal/flow/scope_preview.go), [ApproveExecutionScope](../../internal/flow/scope_approval.go); `TestScopePreview*`, `TestScopeApproval*` | 단일 owner transaction, semantic digest와 capacity 관측 분리, CAS·replay·rollback·reopen·축소 시 기존 Run 보존. Project policy 관측 누락은 F01 |
| Budget와 복수 Goal capacity | [executionPolicyAdmission](../../internal/flow/execution_policy_store.go), [ClaimProject](../../internal/flow/project_admission.go), [claimBudget](../../internal/bridge/claim_policy.go); `TestExecutionPolicy*`, `TestProjectAdmission*`, `TestClaimPolicy*` | active/quarantined slot 공통 계산, 축소 시 새 admission만 제한. 일반/Fix budget 상한과 누적 provenance 유지; concurrency revision을 budget refill로 쓰지 않음 |
| Pause와 scope claim fence | [prepareClaim](../../internal/flow/claim_store.go), [scopeClaimAdmission](../../internal/flow/scope_claim.go), [SetExecutionPaused](../../internal/flow/execution_control.go); `TestExecutionControl*`, `TestScopeClaim*` | Goal/Project claim이 같은 transaction fence와 `persistClaim`을 소비. Pause/claim 경합, F publish 후 G 차단, repair expansion, 과거 receipt와 drain/unknown effect 보존 |
| Scope/Goal 상태 | [scopeProgress](../../internal/flow/project_progress.go), [settleProjections](../../internal/flow/settle_store.go); `TestProjectAdmissionBranchRefillAndScopeComplete`, `TestProjectAdmissionExcludedFailureKeepsGoalNonterminal` | B 완료 후 C를 기다리지 않는 D refill과 제외 lifecycle 보존. Progress의 Goal 재계산 불일치는 F02 |
| Profile 선택·승인 | [ApproveProcess](../../internal/studio/approval.go), [ProcessProfiles](../../internal/studio/process_profile.go), [ProcessApprovalByCommand](../../internal/studio/approval_query.go); `TestProcessApproval*`, `TestProcessProfiles*` | trusted caller와 expected identity 분리, risk digest/profile revision, stale·권한 거부, 회수·reopen 후 불변 manifest. Trusted-local을 sandbox로 표시하지 않음 |
| Local API 보안과 command 연결 | [LocalAPI](../../internal/bridge/local_api.go), [flowRoutes](../../internal/bridge/local_api_flow.go), [studioRoutes](../../internal/bridge/local_api_settings.go), [StartLocalAPI](../../internal/bridge/local_api_server.go); `TestLocalAPI*` | loopback/session/exact Origin·Host/Project/mutation/admin fence, 제한된 JSON, safe error. 최초 입력은 Flow Publish이며 HTTP에 claim·settle·강제 success·직접 table write 없음 |
| Projection과 cursor | [queryExecution](../../internal/bridge/execution_projection.go), [Flow QueryExecution](../../internal/flow/execution_query.go), [Studio QueryExecution](../../internal/studio/execution_query.go); `TestExecutionProjection*`, `TestExecutionQuery*` | owner별 snapshot/high-water, page와 revision 분리, 중복·future cursor reset, 실패 owner cursor 보존과 stale 표시, 과거 Run identity. Cross-owner atomicity를 주장하지 않음 |
| Production invocation/usage evidence | [beginOAuthDispatch](../../internal/studio/oauth_dispatch_store.go), [recordDispatchProjection](../../internal/studio/dispatch_projection.go), [saveOAuthMeter](../../internal/studio/oauth_dispatch_meter.go); `TestExecutionProjectionActualDispatch`, `TestExecutionProjectionResponseAtomicity`, `TestOAuthDispatchDurability` | 실제 local HTTP fixture에서 intent/response/usage와 원본의 atomic 저장·rollback, reopen·중복 dispatch 거부, NoDispatch/unknown 구분. Credential/claim authority 대신 reference·digest 공개 |
| Crew/Maestro 조회 | [QueryCurrent](../../internal/crew/query_current.go), [QueryProject](../../internal/maestro/incident/query.go); `TestExecutionProjectionPartialFailureAndMaestro`, `TestQueryProjectObservationReadOnly` | latest Crew revision과 exact query 의미 구분. Maestro peer 미설치는 unavailable이고 정상 빈 상태가 아님 |

위 표는 지정된 경계의 source·focused 검증 결과이지 모든 가능한 결함의 부재 증명은 아니다. 보존 기준은 [실행 범위](../execution-scopes.md), [Provider 설정](../provider-accounts-and-rotation.md), [UI API](../ui-design.md#9-api-보안과-상태), [Process ADR](../decisions/process-execution-profiles.md)이다.

## F01 — Preview가 승인된 Project execution policy를 누락

- Severity: **P2**, owner: **Flow**; 관련 구간 T02/T19/T04/T05/T06.
- Exact source: 검토 head의 `scope_preview_query.go` `loadScopePreviewSnapshot` (81–121), `scope_preview_candidates.go` `selectScopeCandidates` (49–84). Snapshot은 runtime 전역 capacity, slot과 pause를 읽지만 Project policy를 읽지 않는다. 후보 선택에도 Project concurrency/zero budget 판정이 없다.
- 대조: `execution_policy_store.go` `executionPolicyAdmission` (91–112)는 current policy와 Project의 모든 slot을 읽고 `capacity_wait` 또는 `execution_budget_exhausted`로 차단한다. `scopeClaimAdmission`을 통해 Goal/Project production claim 모두 이 검사를 소비한다.
- 영향: 같은 상태에서 UI preview의 `ClaimCandidates`와 실제 claim이 불일치한다. Claim fence 우회나 실제 과다 실행은 재현되지 않았다. 사용자가 보는 현재 시작 후보와 실행 불가 이유가 잘못되는 문제다.

### 재현

현재 `projectTwoGoals` fixture는 전역 capacity 2, 같은 Project의 두 Goal과 승인 scope/policy를 준비한다. 모든 상태 변경은 기존 owner command를 사용한다.

1. `UpdateExecutionPolicy`로 concurrency 1을 승인한다 (`ExpectedRevision: 1`). 첫 Goal의 A를 `Claim`해 slot 하나를 점유한다.
2. `PreviewExecutionScope`를 `ScopeProject`로 조회한다. **관측: 후보 1개**.
3. 다른 Goal의 `Claim`과 새 identity의 `ClaimProject`를 호출한다. **둘 다 Request nil, `capacity_wait`**.
4. 별도 fixture에서 `MaxSteps: &zero`인 policy를 승인하고 Run 없이 preview한다. **관측: 후보 2개**. Goal/Project claim은 모두 `execution_budget_exhausted`다.
5. Preview 전후 `queryCounts`는 같다. Query가 예약을 생성해서 생긴 차이가 아니다.

검토용 Go overlay의 `TestReviewPreviewPolicyMismatch`가 두 경우를 재현했다. 이는 **현재 결함의 characterization PASS**이며 수정된 기대 동작의 green이 아니다. M11 구현자는 후보가 없고 해당 이유가 있는 기대값으로 먼저 red를 확인한다. [M11-T01](M11-REVIEW-FOLLOWUPS.md#m11-t01)에 인계한다.

## F02 — Scope progress의 Goal 상태가 보존된 owner lifecycle과 불일치

- Severity: **P2**, owner: **Flow**; 관련 구간 T05/T06/T07.
- Exact source: 검토 head의 `project_progress.go` `scopeProgress` (90–104)는 `indexScopeSnapshots`의 dependency-derived Task 상태로 `completeGoal`을 다시 계산한다. 같은 read snapshot에 있는 `RuntimeQuery.Goal`/`Tasks`의 보존 lifecycle을 소비하지 않는다.
- 대조: `settle_store.go` `settleProjections` (79–100)는 범위 밖 미시작 Task의 persisted 상태를 유지하고 그 상태로 Goal과 event를 계산한다. `TestProjectAdmissionExcludedFailureKeepsGoalNonterminal`이 이 계약을 이미 고정한다.
- 영향: `/api/flow/scope/progress`는 Goal을 `failed`로 표시하지만 `/api/flow/runtime/query`와 `/api/execution/query`의 `Runtime.Goal`은 `parked`다. 이 문제는 query 불일치이며 실제 excluded Task가 수정되거나 scope가 성공 처리된 것은 아니다. `Runtime.Frontier`가 별도 파생 관측인 사실 자체를 finding으로 취급하지 않는다.

### 재현

1. 기존 `scopeFixture`를 A → B (`RequiresSuccess`) 두 Task로 좁혀 `Publish`, `Initialize`한다.
2. policy를 승인하고 `approveUntil(..., "a")`로 A만 포함한다.
3. `ClaimProject`로 A를 claim한 뒤 `Settle`의 `Class: "fatal_failure"`, 빈 Outcome/Outputs로 실패 정산한다.
4. 기존 `assertExcludedFailureAggregate`를 통과한다: A `failed`, 제외 B `pending`, 저장 Goal/event `parked`.
5. 같은 owner의 `QueryRuntime`은 Goal `parked`, B `pending`; `QueryExecutionScopeProgress`는 Goal `failed`, `Complete: false`다.

검토 overlay의 `TestReviewProgressExcludedLifecycleMismatch`로 재현했다. DB seed 없이 기존 실제 정산 경로를 사용했다. [M11-T02](M11-REVIEW-FOLLOWUPS.md#m11-t02)에 인계한다.

## 실행한 검증과 보존 evidence

환경: `go version go1.26.5 windows/amd64`. 모두 Windows native 실행이며 Linux native·browser acceptance·live provider·remote Git 작업은 수행하지 않았다. 제품 수정이 없는 리뷰이므로 red→구현→green 대신 기존 회귀와 별도 characterization을 실행했다. 재현 코드는 repo에 주입하지 않고 Go `-overlay`로 연결했다.

로그 기준 경로는 relay가 제공한 `C:/work/igor-theora/.relay/worker-sessions/M8-T23-a76a24c86515/tmp`다. 아래 각 명령은 exit **0**이었다.

| 실행 | 로그 / 결과 |
| --- | --- |
| `go test ./internal/flow -run "TestExecutionScope\|TestScopePreview\|TestScopeApproval\|TestExecutionPolicy\|TestExecutionControl\|TestScopeClaim\|TestProjectAdmission\|TestExecutionQuery" -count=1` | `flow-focused.log`: PASS |
| `go test ./internal/bridge -run "TestLocalAPI\|TestExecutionProjection\|TestClaimPolicy\|TestFlowOwnedCrashMatrix" -count=1` | `bridge-focused.log`: PASS |
| `go test ./internal/studio -run "TestProcessApproval\|TestProcessProfiles\|TestExecutionQuery\|TestExecutionProjection\|TestOAuthDispatchDurability" -count=1` | `studio-focused.log`: PASS |
| `go test ./internal/maestro/incident -run TestQueryProjectObservationReadOnly -count=1` | `maestro-focused.log`: PASS |
| `go test -overlay <tmp>/review-overlay.json ./internal/flow -run "TestReviewPreviewPolicyMismatch\|TestReviewProgressExcludedLifecycleMismatch" -count=1 -v` | `preview-policy-repro.log`: 위 두 불일치 characterization PASS; overlay source `preview_policy_review_test.go` |
| `go build -o <tmp>/structurecheck.exe ./cmd/structurecheck` 후 `<tmp>/structurecheck.exe -root .` | `structure.json`, `structure.stderr`: fresh 구조 gate PASS |

Markdown 표의 `\|`는 렌더링 escape다. shell의 `-run` 정규식에는 일반 `|`를 사용한다. `<tmp>`는 위 주입 경로이며 새 target/tmp directory를 만들라는 뜻이 아니다. 구조 report는 `complete: true`, hard/blocking finding 0, soft warning 22, errors 없음이다. Soft warning을 무지적 결과로 바꾸어 기록하지 않는다. 이 문서와 M11 명세의 local link·anchor 42개, UTF-8/newline과 `git diff --check`도 PASS이며 상세는 `docs-validation.log`에 있다.

## Coordinator에게 남기는 게시·통합 경계

- 원 리뷰 reference는 이 문서의 F01/F02와 위 exact source다. 현재 외부 Issue/PR 번호는 이 attempt에 주입되지 않았다. 새 번호를 만들거나 게시됐다고 주장하지 않는다.
- Coordinator는 T23 Issue에 검토·재현·명세 인계 상태를, T23 PR에 이 문서와 exact tree/검증 근거를 연결한다. M11-T01/T02 Issue·수정 PR에서 원 리뷰를 역참조하고 서로 연결한다. 외부 게시·큐 편성은 미수행 상태로 인계한다.
- M11 수정자는 먼저 기대 동작 red를 고정하고 owner 최소 수정 및 Bridge HTTP 회귀를 수행한다. 별도 독립 Reviewer가 수정 delta와 영향 경계를 재검토한다. Fresh 구조 gate, reviewed tree 일치, non-force 통합 및 target-ref 확인은 coordinator/relay가 기록한다.
- 두 finding이 남아 있는 동안 T08을 시작할 근거로 이 리뷰를 사용하지 않는다. T23 자체를 미완료로 묶어 M11 실행을 막는 순환 의존성도 만들지 않는다.
- UI shell·실행 dispatch composition·Maestro peer transport의 후속 연결, T18 실제 backend UI acceptance 및 최종 독립 마감은 유지한다. 현재 local API가 scheduler를 제공하지 않는다는 [명시 경계](../local-api.md#보존-경계와-검증)는 이번 finding으로 확대하지 않았다.
