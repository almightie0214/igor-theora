# M11 — 리뷰 지적 보완

2026-09-09 사용자 지시에 따라 M11을 M7과 M8 사이의 보완 단계로 둔다. 실행 위치는 [TASKS](../handoff/TASKS.md), 원 검토 범위는 [M8 중간 리뷰 계약](M8-B6-UI-OPERATIONS.md#중간-리뷰와-m11-보완)을 따른다. GitHub milestone 객체를 만들거나 진행률을 중복 집계하지 않는다.

## 등록과 실행

- M9-T01 운영 준비에서 확인한 제품 연결부 누락은 [M9 실행 준비 보완](M9-READINESS-FOLLOWUPS.md)에 따라 M11-T05–T08로 이어서 등록한다. 기존 M8 마감과 M11-T01–T04 완료는 보존한다. 해당 보완은 미완료 M9-T01보다 먼저 실행하며 T08 종료 후 연결부 검증과 실제 운영 입력을 대조한다.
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
  5. Bridge `/api/flow/policy` → `/api/execution/control/preview`·`start`와 실제 owner `Claim`/`ClaimProject`를 대조하는 HTTP regression을 추가한다. UI에 별도 policy 판정 로직을 두지 않는다.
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

## M8-T24 추가 후속 명세

[운영 UI와 owner API 연결부 독립 검토](operating-ui-owner-api-review.md)에서 확인한 P2 finding 2건이다. 기존 T01/T02의 Flow policy/progress 수정과 중복되지 않으며 기존 ID·완료 상태를 변경하지 않는다. 아래는 **수정 명세 인계**이고 구현·지적 해소·큐 편성·통합 완료가 아니다.

공통 exact 입력과 실행 경계:

- 원 리뷰: M8-T24, base `d17d70cbc2f6ee0be2851fd5eae995a4304cf301` / tree `23f5e9581f4654211d134fa20895102a2801d7da`.
- 검토 head `3b7664ee03cdc1259210794b1cccf038678fffa5` / tree `2d55a78ba9f9fe72e97c4c3cddf08866db3575b8`.
- 원 PR·대응 Issue 번호는 이 attempt에 미제공, 외부 게시 미수행이다. Coordinator는 각 Task Issue와 T24 원 리뷰/수정 PR을 상호 연결하고 원 리뷰의 browser·owner integration·구조 gate 로그를 첨부한다.
- 두 Task 모두 M8-T24의 검토·명세 인계 이후, M8-T21 이전에 수정·별도 독립 재검토·통합한다. 동일 controller를 다루므로 실제 solo 실행 순서는 T03 → T04이며 T24 자체의 finding 해소를 직접 선행으로 요구하지 않는다.
- 수정 PR에 기대 동작 red→green, 영향 경계의 focused regression, 별도 독립 재검토, fresh 구조 report와 exact reviewed tree를 기록한다. Non-force 통합·target-ref 확인은 coordinator/AR 소유다. T18의 실제 backend 전체 UI acceptance는 유지한다.

### M11-T03

대응 Issue: [#173](https://github.com/almightie0214/igor-theora/issues/173). 원 리뷰 Issue: [M8-T24 #165](https://github.com/almightie0214/igor-theora/issues/165).

**Lane 메시지의 최초 확정 거부와 미확정 재전송 구분** `{solo}`

- 원 finding: [M8-T24 F01](operating-ui-owner-api-review.md#f01--최초의-확정적-메시지-거부를-미확정으로-잠금), P2. 위 공통 exact 입력을 사용한다.
- 담당 owner: Bridge UI. 직접 선행: M8-T24 검토·명세 인계. Flow·Studio의 authority·durable message 계약은 변경하지 않는다.
- Exact source: `web/lane-messages-model.js`의 `LaneMessageController.submit`, `web/lane-messages.js`의 `createLaneMessages.render`; 대조는 `web/tasks-model.js`의 `createAPI`/`TaskController.send`, `web/scope-model.js`의 `ScopeController.send`, `internal/bridge/local_api.go`의 `LocalAPI.ServeHTTP`다.
- 재현: 최초 제출을 mutation authority 403으로 거부한다. Transport의 definitive 오류임에도 UI `pending`, textarea disabled, 동일 command 재확인만 허용한다. Browser DOM 결과와 실제 authority 선행 거부 source는 원 리뷰에 있다.
- 수정 경계: 기존 transport의 definitive 분류를 소비하여 이전 미확정 시도가 없는 최초 거부를 미접수/요청 거부로 표현하고 입력 수정·명시적 새 제출을 허용한다. HTTP 요청 거부와 journal에 저장된 `State: rejected` 전달 거부 receipt를 혼동하지 않는다. 새 공통 command framework나 owner API는 필요하지 않다.
- 수용 조건:
  1. 최초 403/확정 4xx 응답에서 pending이 아니고 안전한 오류·수정 가능한 입력이 표시되는 최소 model/browser 테스트를 먼저 red로 실행한 뒤 green으로 만든다. 자동 재전송/새 command 발급은 하지 않는다.
  2. 최초 timeout/네트워크/5xx/receipt mismatch 뒤 재시도의 401/403/409는 계속 미확정이다. 동일 Project/Goal/NodeRun/AgentRun/Command/Kind/Body를 보존하고 입력 잠금을 유지한다. 같은 Project 인증 갱신 후 exact receipt로만 해결한다.
  3. accepted 중복 클릭, 진행 중 중복 제출, Task/Run/탭 전환과 목록 새로고침의 pending 보존을 유지한다. 저장된 `waiting`/`invocation_received`/`rejected` receipt와 HTTP 거부 상태를 별도로 검증한다.
  4. 실제 LocalAPI에서 잘못된 bearer·Origin·Project의 401/403과 journal 불변을 확인하고 이 응답을 browser transport 분류와 대조한다. Query projection의 read-only 의미를 UI session 권한으로 승격하지 않는다.
- Focused 검증: `web`에서 `npm run check`, `npm run build`, `npm test`와 새 model/browser 회귀; `go test ./internal/bridge -run "TestLocalAPI" -count=1`. Browser scratch·fresh 구조 gate는 공통 경계를 따른다.

### M11-T04

대응 Issue: [#174](https://github.com/almightie0214/igor-theora/issues/174). 원 리뷰 Issue: [M8-T24 #165](https://github.com/almightie0214/igor-theora/issues/165).

**Lane 메시지 재조회와 현재 command·전달 receipt 정합화** `{solo}`

- 원 finding: [M8-T24 F02](operating-ui-owner-api-review.md#f02--메시지-재조회가-제출-receipt와-전달-상태를-재대조하지-않음), P2. 위 공통 exact 입력을 사용한다.
- 담당 owner: Bridge UI; Studio/Bridge는 기존 receipt 전이·HTTP 회귀를 제공한다. 직접 선행: M8-T24 검토·명세 인계와 동일 controller 수정의 직렬 통합을 위한 M11-T03.
- Exact source: `web/lane-messages-model.js`의 `LaneMessageController.refresh`, `web/lane-messages.js`의 `createLaneMessages.render`; 대조는 `internal/studio/lane_messages.go`의 `QueryLaneMessages`/`bindLaneMessages`, `internal/studio/loop_store.go`의 `saveLoop`, `internal/bridge/local_api_messages.go`의 query route다.
- 재현: waiting 접수 후 같은 command가 query에서 rejected/run_closed로 반환돼도 상단은 전달 대기, 목록은 전달 거부다. 응답 유실 후 query로 exact receipt를 찾아도 pending 잠금이 남는다. 원 리뷰의 별도 browser characterization으로 두 경우를 확인했다.
- 수정 경계: 현재 command와 query receipt의 exact Run/Command/Kind/Body 및 Sequence identity를 대조해 접수 결과와 현재 전달 상태를 일관되게 갱신한다. 최초 접수 evidence를 따로 보존한다면 현재 상태와 명확히 구분한다. Owner 상태를 UI에서 추정하거나 수신/성공으로 승격하지 않는다.
- 수용 조건:
  1. waiting → invocation_received 및 waiting → rejected/run_closed query에서 상단과 목록이 같은 현재 receipt를 표시하는 최소 model/browser 테스트를 먼저 red로 실행하고 green으로 만든다. 로컬 invocation 수신은 원격 전달/실행 성공이 아니다.
  2. Submit 응답 유실 뒤 첫/후속 page에서 exact receipt를 찾으면 새 mutation 없이 pending을 해소한다. Run/command/body/kind 불일치와 query 실패는 잠금을 해제하지 않는다. 첫 page에 없다는 사실만으로 미접수·거부를 확정하지 않는다.
  3. Refresh와 submit/retry 응답 역전, 중복 page, 오래된 waiting 응답, Task/Run 전환을 검증한다. 이미 확인한 invocation/terminal 상태를 되돌리거나 다른 command의 receipt를 덮어쓰지 않는다. 재접속은 첫 page부터 상태를 대조하고 Sequence를 전달 변경 cursor로 사용하지 않는다.
  4. `TestLaneMessagesReachNextInvocationOnly`의 실제 local HTTP invocation·terminal·reopen 결과와 UI 상태를 대조한다. 같은 command replay·빈 inbox 고정·최대 batch·다른 Run 격리와 원본 journal/manifest/unknown effect 보존을 유지한다.
- Focused 검증: `web`에서 `npm run check`, `npm run build`, `npm test`와 새 model/browser 회귀; `go test ./internal/studio ./internal/bridge -run "TestLaneMessage|TestLocalAPILaneMessages" -count=1`. T03의 최초 거부/불확실 retry 회귀도 재실행한다. 별도 독립 재검토·fresh 구조 gate·통합 조건은 공통 계약이다.
