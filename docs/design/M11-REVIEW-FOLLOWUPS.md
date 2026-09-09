# M11 — 리뷰 지적 보완

2026-09-09 사용자 지시에 따라 M11을 M7과 M8 사이의 보완 단계로 둔다. 실행 위치는 [TASKS](../handoff/TASKS.md), 원 검토 범위는 [M8 중간 리뷰 계약](M8-B6-UI-OPERATIONS.md#중간-리뷰와-m11-보완)을 따른다. GitHub milestone 객체를 만들거나 진행률을 중복 집계하지 않는다.

## 등록과 실행

- M8-T23 또는 M8-T24의 독립 리뷰에서 나온 finding을 source에서 검증한 뒤 실제 수정이 필요한 항목만 M11-T01부터 고유 ID로 등록한다. 관련 책임을 함께 고쳐야 하는 finding은 한 Task로 묶을 수 있다. 빈 구현 Task나 이미 해소된 M7 지적을 만들지 않는다.
- T24에서 추가 지적이 나오면 기존 M11 마지막 ID 다음에 후속 Task를 추가한다. 기존 ID·완료 체크·기존 실행 결과를 재사용하거나 되돌리지 않는다.
- 각 Task에 원 리뷰/PR·exact base/head/tree·finding ID, 재현 조건, 담당 owner·수정 경계, 직접 선행, 필요한 focused 검증과 수용 조건을 명시하고 대응 Issue를 연결한다. 모든 수정은 `{solo}`로 진행하며 공용 큐·통합은 coordinator/AR의 기존 경로를 따른다.
- T23/T24 완료는 독립 검토와 finding 검증·후속 명세 인계의 완료다. Finding이 남아 있으면 무지적 PASS나 M8 후속 진입 승인을 뜻하지 않는다. 검토 Task를 미완료로 묶어 M11 수정이 실행될 수 없는 순환 의존성을 만들지 않는다.
- Coordinator는 T23/T24 종료 경계에서 후속 명세를 대조해 M11 설계·Issue·TASKS를 추가하고 다음 M8 구현을 중지한 상태로 통합한다. 각 편성 변경에도 독립 리뷰·fresh 구조 gate·reviewed tree·non-force 통합·target-ref 확인을 적용한다.
- T23의 등록된 후속 수정·재검토가 끝나야 M8-T08을, T24의 추가 후속 수정·재검토가 끝나야 M8-T21을 진행한다. T24 시점의 미완료 M11 Task도 M7/M8 사이 큐 구간에 추가하므로 남은 M8보다 먼저 실행한다. 지적이 없으면 빈 M11 Task 없이 다음 M8 구간을 진행한다.

## 수정 완료와 인계

각 Task는 의미 있는 재현, 해당 owner의 최소 수정, 필요한 focused 회귀, 수정 delta와 영향 경계의 별도 독립 Reviewer, fresh 구조 gate 및 exact reviewed tree의 non-force 통합·target-ref 확인으로 마감한다. 현재 단일 계약과 lifecycle writer를 유지하고 기존 Run·미정산 effect·사용자 작업물을 보존한다. 진행/완료는 Issue, 구현·리뷰·검증·통합 근거는 PR에 기록한다.

실행 stop line은 T23 → 해당 M11 후속 → T24 → 추가 M11 후속 → T18 순으로 제어한다. 이벤트 기반 조율을 유지하며 명시적 사용자 중지/취소는 재개 승인보다 우선한다. M8-T18의 실제 backend UI acceptance와 최종 독립 마감은 유지하고 M11 해소 근거를 재사용한다. T24 이후 등록될 수 있는 지적까지 미리 해소됐다고 선언하지 않는다.

## Task 명세

M8-T23에서 아래 두 finding을 source와 owner command 재현으로 확인했다. 원 리뷰는 [실행 제어와 Bridge 연결부 독립 검토](execution-control-bridge-review.md)다. 이는 후속 **명세 인계**이며 구현·지적 해소·큐 편성·통합 완료가 아니다. Issue/PR 게시와 큐 반영은 coordinator/AR가 수행한다.

공통 exact 입력:

- 원 리뷰: M8-T23, base `fe8ccad9b65e9569e83bd724f7d8973a78a6f181` / tree `307055ab2989bb4fb64391d1f84c632036c9c5d3`.
- 검토 head `a76a24c86515508dacfdaafd9de652ad033bd012` / tree `b71fe0212fb02d80585768440b3eb984d2038d2c`.
- 원 리뷰 PR·대응 Issue: 이 attempt에 번호 미제공, 외부 게시 미수행. Coordinator가 각 Task Issue와 원 리뷰/수정 PR을 상호 연결하고 원 리뷰의 검증 로그를 첨부한다. 미게시 상태를 완료로 간주하지 않는다.
- 각 수정 PR에는 아래 focused 회귀, 수정 delta의 별도 독립 재검토, fresh 구조 gate와 최종 exact reviewed tree를 기록한다. Non-force 통합·target-ref 확인은 coordinator/AR 소유다.

### M11-T01

**Scope preview의 Project execution policy 관측 정합화** `{solo}`

- 원 finding: [M8-T23 F01](execution-control-bridge-review.md#f01--preview가-승인된-project-execution-policy를-누락), P2. 위 공통 exact base/head/tree를 사용한다.
- 담당 owner: Flow. Bridge는 owner preview 결과 소비와 HTTP regression만 담당하며 자체 capacity counter나 scheduler를 추가하지 않는다.
- 직접 선행: M8-T23의 검토·명세 인계. 수정·독립 재검토·통합은 M8-T08보다 앞선다.
- Exact source: `internal/flow/scope_preview_query.go`의 `loadScopePreviewSnapshot`, `internal/flow/scope_preview_candidates.go`의 `selectScopeCandidates`; 대조 정본은 `execution_policy_store.go`의 `executionPolicyAdmission`과 `scope_claim.go`의 `scopeClaimAdmission`.
- 재현 조건: `projectTwoGoals`의 전역 capacity 2에서 policy concurrency 1을 승인하고 한 Goal을 claim하면 다른 Goal을 preview 후보로 표시하지만 실제 Goal/Project claim은 `capacity_wait`다. 별도 fixture의 명시적 zero budget에서는 preview 후보 2개와 `execution_budget_exhausted` claim이 모순된다. 원 리뷰에 command 순서·실제 출력이 있다.
- 수정 경계: 같은 preview read transaction에서 current Project policy와 모든 Goal의 active/quarantined 점유를 관측하고, 현재 시작 후보·대기 이유를 실제 admission과 정합화한다. Dependency-ready와 실행 승인/가용성은 계속 구분한다. 미승인 policy도 별도 이유로 표시하고 이미 승인된 scope가 없어도 draft closure 계산은 허용한다.
- 보존 조건: preview는 Run/slot/receipt를 쓰지 않는다. scope 선택·교체가 budget/pause를 해제하지 않는다. Runtime global capacity, physical resource, 누적 usage/unknown effect owner와 immutable 기존 Run policy를 유지한다. 단순 capacity 변동을 의미 변경으로 취급하지 않는 digest 계약을 약화하지 않는다.
- 수용 조건:
  1. 원 리뷰 두 재현의 **기대 동작 테스트를 먼저 red**로 실행한다. Policy로 막힌 Node가 `ClaimCandidates`에 없고 대응 이유가 표시된 후 green으로 만든다.
  2. 여러 Goal의 후보 합계는 global 여유와 Project 여유 중 작은 값 이하이며 quarantine·상한 이하로 축소·가용성 회복을 포함한다. 선택된 Goal만 점유를 세어서는 안 된다.
  3. 모든 명시적 zero budget 차원과 policy 미승인을 검사한다. Policy 변경 후 재조회 결과는 current receipt와 맞고, pause·dependency·resource 이유를 숨기지 않는다.
  4. Preview read-only, capacity 변동 시 digest 안정성, semantic 변경 시 stale 승인, 과거 command replay와 Run/usage 보존을 유지한다. Budget 정책의 의미 변경에 대한 digest 처리가 필요하면 기존 승인 계약에 맞춰 근거를 명시한다.
  5. Bridge `/api/flow/policy` → `/api/flow/scope/preview`와 실제 owner `Claim`/`ClaimProject`를 대조하는 HTTP regression을 추가한다. UI에 별도 policy 판정 로직을 두지 않는다.
- Focused 검증: 새 policy/preview regression 및 `go test ./internal/flow -run "TestScopePreview|TestScopeApproval|TestScopeClaim|TestExecutionPolicy|TestExecutionControl|TestProjectAdmission" -count=1`, `go test ./internal/bridge -run "TestLocalAPI|TestExecutionProjection" -count=1`. 별도 독립 재검토와 fresh 구조 gate는 공통 완료 조건이다.

### M11-T02

**Scope progress의 Goal 상태를 보존된 owner lifecycle과 정합화** `{solo}`

- 원 finding: [M8-T23 F02](execution-control-bridge-review.md#f02--scope-progress의-goal-상태가-보존된-owner-lifecycle과-불일치), P2. 위 공통 exact base/head/tree를 사용한다.
- 담당 owner: Flow. Bridge의 progress/runtime/execution 조회 응답 일치 regression을 함께 검증한다.
- 직접 선행: M8-T23의 검토·명세 인계. 실제 solo 실행은 M11-T01 다음 M11-T02다. 이는 통합 직렬화 순서이며 두 수정 사이에 제품 동작의 논리적 의존성을 추가하지 않는다. 두 Task의 수정·독립 재검토·통합은 M8-T08보다 앞선다.
- Exact source: `internal/flow/project_progress.go`의 `scopeProgress` (검토 head 90–104). `settle_store.go`의 `settleProjections` (79–100)와 `project_settlement_test.go`의 `TestProjectAdmissionExcludedFailureKeepsGoalNonterminal`을 대조한다.
- 재현 조건: A → B에서 A만 scope에 승인하고 실제 claim/실패 정산한다. Owner는 A `failed`, 제외 B `pending`, Goal/event `parked`를 보존한다. `QueryRuntime.Goal`은 `parked`지만 `QueryExecutionScopeProgress.Goals[0].State`는 `failed`다.
- 수정 경계: progress의 Goal lifecycle 표시를 같은 owner read snapshot의 보존 상태와 정합화한다. Dependency-derived frontier와 persisted lifecycle의 의미를 구분한다. 이 표시를 맞추기 위해 제외 Task/Node를 failed/skipped로 저장하거나 query가 lifecycle을 쓰게 해서는 안 된다.
- 수용 조건:
  1. 실제 `Publish` → scope 승인 → `ClaimProject` → `Settle(fatal_failure)` 재현에서 query 상태 일치 기대값으로 먼저 red를 확인한 뒤 green으로 만든다. DB seed로 정산 경로를 우회하지 않는다.
  2. `QueryRuntime.Goal`, `QueryExecution.Runtime.Goal`, progress의 Goal State가 같은 snapshot 상태에서 일치하고, 제외 B는 계속 `pending`이다. Scope `Complete`는 false이며 Remaining/ExcludedRemainingTasks도 유효하다.
  3. Scope 성공과 Goal 성공은 계속 분리한다. 정상 B/C→D refill, 실패/park·quarantine, scope 축소 후 기존 Run drain과 reopen에서 no-ready를 성공으로 바꾸지 않는다.
  4. 기존 settlement event/receipt와 Run/unknown effect 보존을 확인한다. Query 전후 durable row·event 수는 같다.
  5. Bridge `/api/flow/scope/progress`, `/api/flow/runtime/query`, `/api/execution/query`를 동일 재현 상태에서 대조하고 재접속 때도 모순된 Goal terminal 표시가 없는지 검증한다.
- Focused 검증: 새 progress lifecycle regression 및 `go test ./internal/flow -run "TestProjectAdmission|TestExecutionQuery|TestExecutionControl|TestScopeApproval" -count=1`, `go test ./internal/bridge -run "TestLocalAPI|TestExecutionProjection" -count=1`. 별도 독립 재검토와 fresh 구조 gate는 공통 완료 조건이다.
