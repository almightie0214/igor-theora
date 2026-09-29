---
title: Explicit Execution Lifecycle - Plan
type: refactor
date: 2026-09-29
artifact_contract: ce-unified-plan/v1
product_contract_source: ce-plan-bootstrap
execution: code
---

# Explicit Execution Lifecycle - Plan

## Goal Capsule

- **Objective:** 사용자는 Task가 완료됐는지, 지금 실제로 실행 중인지, 다시 실행할 때 이어갈 수 있는지만 일관되게 확인하고 제어한다.
- **Means:** 내부 Graph 상태와 실행 이력은 유지하되, 기존 Start/scope receipt의 standing admission 권한을 현재 명시적 실행으로 한정하고 공개 Task lifecycle과 action을 같은 Flow owner snapshot에서 계산한다. (KTD1, KTD2, KTD3)
- **Authority:** GitHub Issue #444가 제품 계약이며, `AGENTS.md`와 현재 owner 경계가 구현 제약이다. 이 계획이 둘과 충돌하면 Issue와 저장소 계약이 우선한다.
- **Execution profile:** 전체 suite를 실행하지 않는다. 변경 단위별 focused Go/Node/browser 검증과 fresh `structurecheck`만 실행한다.
- **Stop conditions:** 외부 효과를 임의 정산해야 하거나, 과거 실행 기록을 변환·삭제해야 하거나, Flow 외 writer가 Task lifecycle을 수정해야만 진행할 수 있으면 중단하고 설계를 재검토한다.
- **Delivery:** 구현·독립 리뷰·구조 gate·PR 검증을 통과한 뒤 PR을 병합하고 Issue #444를 완료 처리한다.

---

## Product Contract

### Summary

Task의 현재 lifecycle을 `registered`, `running`, `completed`로 제한한다. Start는 한 번의 현재 실행만 승인하고, 오류·정지·process 종료·서버 종료 뒤에는 자동 admission 없이 Task를 `registered`로 돌린다. 재실행은 최신 continuation receipt가 유효하면 이어가고, 그렇지 않으면 과거 기록을 보존한 채 새로 시작한다.

### Problem Frame

현재 구현은 Graph Task 상태, durable scope membership, stop hold, Run 존재, recovery eligibility, effect·usage certainty를 한 Task 상태와 action으로 합성한다. 그 결과 실제 active Run이 없어도 실행 중·대기·정지로 표시되고, startup과 일반 wake가 과거 Start 의도를 새 admission 권한처럼 사용할 수 있다. 사용자는 실행 이력의 원인과 현재 Task lifecycle을 구분할 수 없고, recovery boolean 조합이 continuation과 fresh start를 불필요하게 막는다.

### Requirements

**Task lifecycle과 실행 범위**

- R1. 공개 Task lifecycle은 `registered`, `running`, `completed`만 사용하며 `running`은 현재 유효한 실행에 실제 active Run이 있을 때만 성립한다.
- R2. `registered`는 기본 lifecycle이며 별도 상태 칩 없이 표시할 수 있고, 현재 실행 범위 포함 여부는 lifecycle과 분리된 배경·테두리·접근성 이름으로 표시한다.
- R3. Project·Goal·Task·through-Task Start는 target과 Graph 범위를 고정한 한 번의 실행 authority를 만들며, 그 실행 안에서만 dependency-ready Task를 자동 진행한다.
- R4. Project에는 current execution을 하나만 두며, 범위 완료, 사용자 Stop, 정산된 오류·park 뒤 runnable·scheduled work 소진, process 종료 또는 서버 종료에 끝나고 미완료 Task는 `registered`로 투영된다.

**명시적 실행과 재시작**

- R5. startup scan, 일반 mutation wake, account 변화와 recovery poll은 새 Run·provider·Tool·process·Git 효과 또는 Task continuation을 만들지 않는다.
- R6. startup은 이미 durable한 terminal owner receipt를 effect-free로 정산할 수 있지만 새 claim·lease·dispatch authority를 만들 수 없다.
- R7. 사용자가 다시 Start할 때 최신 미완료 시도의 typed continuation receipt가 current source와 일치하면 기존 workspace·checkpoint·accepted Node·완료 operation을 재사용한다.
- R8. continuation receipt가 없거나 stale하면 fresh start가 항상 가능하며 과거 Run·result·usage·effect 기록을 rewrite하거나 삭제하지 않는다.

**효과와 안전성**

- R9. operation은 intent checkpoint 뒤에만 실행하고 receipt가 있으면 재사용하며, intent-only는 같은 effect identity만 보호한다.
- R10. cancellation generation과 exact Run/epoch/claim-token fence는 원 실행을 끝내는 안전 장치로 유지하되 Task의 영속 stop 상태나 이후 Start 금지로 사용하지 않는다.
- R11. 완료 Task는 재실행하지 않고, 완료 Node와 receipt가 있는 operation은 새 실행에서도 반복하지 않는다.

**API와 UI**

- R12. lifecycle, action, 현재 실행 범위, running count는 같은 Flow owner snapshot과 freshness에서 계산하며 Bridge와 UI가 별도 eligibility를 합성하지 않는다. accepted Start가 있지만 첫 active Run 전인 preparation 구간에는 Start와 Stop을 모두 노출하지 않는다.
- R13. 사용자 action은 과거 시도 없음=`시작`, 유효 continuation receipt=`이어하기`, receipt 없음·stale=`새로 시작`, 실제 active Run=`정지`로 표시한다.
- R14. Project 실행 action은 `전체 시작`으로 표시하고, 내부 이유인 `waiting`, `failed`, `parked`, `stopped`, `recovering`, `completion_source_required`, `execution_enabled`, `FreshEligible`를 primary Task 상태로 노출하지 않는다.

**계약 전환과 보존**

- R15. 현재 source·설정·fixture·테스트·문서를 한 계약으로 전환하고 구버전 분기, schema migration, compatibility shim이나 dual read/write를 추가하지 않는다.
- R16. 기존 Graph·NodeRun·workspace·checkpoint·operation journal과 실행 이력은 보존한다.

### Key Flows

- F1. **새 실행**
  - **Trigger:** 사용자가 실행 이력이 없는 Project·Goal·Task에서 Start한다.
  - **Steps:** Flow가 immutable target/Graph range를 preview·accept하고 current execution authority를 만든다. Runner는 그 authority의 ready Node만 claim한다. active Run이 생긴 Task만 `running`이다.
  - **Outcome:** 완료 전에는 범위 안 dependency를 진행하고, execution 종료 뒤 남은 Task는 `registered`다.
  - **Covered by:** R1-R5, R12-R14
- F2. **이어하기 또는 새로 시작**
  - **Trigger:** 사용자가 미완료 이력이 있는 `registered` Task를 Start한다.
  - **Steps:** Flow가 최신 incomplete source와 typed continuation receipt를 대조한다. identity가 모두 일치하면 continuation을 선택하고, 아니면 fresh work를 설치한다.
  - **Outcome:** 둘 중 정확히 한 경로만 실행되며 과거 이력은 보존된다.
  - **Covered by:** R7-R8, R11, R13, R16
- F3. **정지와 재기동**
  - **Trigger:** 사용자가 Stop하거나 Bridge process가 종료·재기동된다.
  - **Steps:** Stop은 exact dispatch fence를 기록하고 현재 실행을 취소한다. startup은 owner history를 읽고 effect-free terminal receipt만 정산하며 새 claim은 만들지 않는다.
  - **Outcome:** 미완료 Task는 `registered`이고 다음 실행은 새 사용자 Start를 기다린다.
  - **Covered by:** R4-R6, R10

### Acceptance Examples

- AE1. **Covers R1, R4, R12.** Given 과거 Run이 failed 또는 parked이지만 현재 active Run이 없을 때, query하면 Task는 `registered`이고 running count와 Stop action에 포함되지 않는다.
- AE2. **Covers R3-R5.** Given Project Start로 선행 Task가 완료됐을 때, 같은 current execution 안에서는 다음 ready Task가 진행되지만 실행 종료나 server restart 뒤에는 남은 Task가 자동 admission되지 않는다.
- AE3. **Covers R7-R8, R11.** Given 최신 incomplete attempt에 current workspace/checkpoint identity와 일치하는 receipt가 있을 때는 accepted work를 반복하지 않고 이어가며, receipt가 missing/stale이면 fresh start를 만들고 과거 attempt는 그대로 둔다.
- AE4. **Covers R9.** Given operation에 intent만 남아 있을 때, 같은 effect identity만 정산 전까지 차단되고 다른 Graph work와 fresh Task Start는 진행할 수 있다.
- AE5. **Covers R2, R13-R14.** Given desktop과 narrow viewport의 Task 목록·Graph에서, `registered` chip은 없고 실행 범위는 색 없이도 접근성 이름으로 식별되며 Project=`전체 시작`, history에 따라 `시작`/`이어하기`/`새로 시작`, live Run에서만 `정지`가 보인다.

### Scope Boundaries

**In scope**

- Flow current execution authority와 claim admission lifetime
- explicit Start에서 continuation/fresh 선택
- Task lifecycle/action/range/running-count owner projection
- Task 목록·Graph·control UI와 current authority 문서

**Outside this work**

- #394의 Task Run/NodeRun 내부 모델 전면 교체
- Graph·Node·NodeRun·workspace·checkpoint·operation journal 제거
- 과거 기록의 migration, 삭제, 완료 조작 또는 R6의 이미 durable한 terminal owner receipt 수락을 제외한 자동 정산
- 새 scheduler, recovery manager, compatibility layer, MCP wrapper
- 완료 Task 강제 재실행과 작업 화면 전면 재설계

---

## Planning Contract

### Key Technical Decisions

- KTD1. **내부 Graph state와 공개 Task lifecycle을 분리한다.** `pending`, `active`, `parked`, `failed`, `skipped`, `succeeded`는 dependency와 history 계산에 남기고, 공개 lifecycle은 accepted completion과 current active Run에서만 계산한다. 이는 기존 DB row를 변환하지 않고 R1, R12, R15를 만족한다.
- KTD2. **기존 Start/scope receipt를 Project의 단일 current execution authority로 재사용한다.** 새 session manager를 만들지 않고, persistent membership이 다음 claim을 계속 허가하는 성질을 제거한다. 새 command의 Start는 current scope의 members, target, command identity를 새 immutable range로 교체하고 과거 receipt는 history로 보존한다. execution authority는 accepted Start의 command/target/Graph range에 묶이고 R4의 종료 경계나 process epoch 종료에서 비활성화된다. Project·Goal·Task Stop은 그 target을 포함한 current execution 전체를 취소해 후속 dependency admission을 막는다. 이는 R3-R6, R10을 구현한다.
- KTD3. **continuation을 boolean eligibility가 아닌 typed owner receipt로 판정한다.** Flow의 source Run/result/Graph/checkpoint identity와 Studio의 AgentRun/workspace/checkpoint/completed-operation identity를 묶고, Start가 이를 검증해 continuation 또는 fresh 중 하나를 선택한다. Bridge는 운반만 하고 eligibility를 만들지 않는다. 이는 R7-R9, R11-R13을 구현한다.
- KTD4. **startup reconciliation과 dispatch를 분리한다.** startup은 이미 durable한 terminal receipt를 Flow에 effect-free로 수락할 수 있지만 runner의 Wake/replay는 claim, lease renewal, continuation, Graph replacement 또는 외부 effect를 만들 수 없다. 이는 R5-R6을 구현한다.
- KTD5. **exact cancellation fence와 operation journal은 유지한다.** `flow_execution_stopped_dispatches`와 operation intent/receipt identity를 삭제하지 않고, persistent Task status와 project-wide blocker 역할만 제거한다. 이는 R9-R10, R16을 구현한다.
- KTD6. **하나의 owner projection이 UI 사실을 공급한다.** Flow snapshot은 lifecycle, current execution membership, action, running count를 함께 제공하고 Bridge는 owner freshness를 보존한다. Web list와 Graph는 공통 `TaskExecutionShape` 경로만 사용한다. 이는 R2, R12-R14를 구현한다.

### High-Level Technical Design

```mermaid
stateDiagram-v2
  [*] --> registered
  registered --> running: explicit Start + active Run
  running --> completed: accepted completion
  running --> registered: error / Stop / process end / server end
  registered --> running: explicit Continue or Fresh Start
  completed --> completed: no forced rerun
```

```mermaid
sequenceDiagram
  participant User
  participant API as Bridge API
  participant Flow
  participant Studio
  User->>API: Start target
  API->>Flow: preview + exact command
  Flow->>Studio: observe latest incomplete receipt
  Studio-->>Flow: typed workspace/checkpoint/operation receipt
  Flow->>Flow: validate current source identity
  alt receipt current
    Flow->>Flow: authorize continuation
  else missing or stale
    Flow->>Flow: authorize fresh work
  end
  Flow-->>API: accepted Start receipt + one action path
```

```mermaid
flowchart TB
  A[Startup or general mutation] --> B[Read durable owner evidence]
  B --> C{Already terminal receipt?}
  C -->|yes| D[Effect-free settlement only]
  C -->|no| E[Expose registered and history]
  D --> E
  E --> F[No claim, dispatch, continuation, or external effect]
  G[Explicit Start] --> H[Current execution authority]
  H --> I[Claim and dependency progression]
```

### Sequencing

U1 establishes the Flow authority boundary before any projection or UI changes. U2 moves continuation/fresh selection under that authority. U3 then exposes the simplified owner snapshot. U4 consumes it in the web UI. U5 updates current authority docs after the exact code contract is known.

### Risks & Dependencies

- Historical `running` rows from an older epoch must never project as current `running`; current execution identity and epoch validation are required.
- Removing runner wake dispatch must not prevent same-execution dependency progression after a successful predecessor; the accepted current execution authority must drive that progression directly.
- Effect-free startup settlement must be mechanically unable to call provider, Tool, process, Git, claim or continuation ports.
- `internal/flow/scoped_execution_control.go`, `internal/flow/execution_runner.go`, and `internal/bridge/execution_projection.go` are near or over the recommended file budget. Extract only real authority/projection responsibilities and do not add forwarding wrappers.

### Sources & Research

- `internal/flow/scoped_execution_control.go`, `internal/flow/scope_claim.go`, `internal/flow/execution_runner.go`: persistent scope membership and wake-driven admission.
- `internal/flow/execution_wake.go`, `internal/flow/task_completion_restart.go`, `internal/studio/work_recovery.go`: current recovery identity and boolean eligibility paths.
- `internal/bridge/execution_shape.go`, `internal/bridge/execution_projection.go`, `web/task-graph-model.js`: existing common lifecycle/action projection seam.
- `internal/flow/execution_operation.go`: existing operation intent/receipt and conflict-local safety pattern.
- `docs/execution-recovery-contract.md`, `docs/graph-execution.md`, `docs/decisions/task-status-presentation.md`: current authority text that Issue #444 replaces.

---

## Implementation Units

### U1. Make Start authority execution-scoped

- **Goal:** Persistent scope membership and generic wake no longer authorize work after the current execution ends or the process restarts.
- **Requirements:** R3-R6, R10, R15-R16
- **Dependencies:** None
- **Files:** `internal/flow/scoped_execution_control.go`, `internal/flow/scope_approval.go`, `internal/flow/scope_approval_store.go`, `internal/flow/scope_claim.go`, `internal/flow/admission_work.go`, `internal/flow/project_admission.go`, `internal/flow/execution_runner.go`, `internal/flow/runtime.go`, focused `internal/flow/*_test.go`, `internal/bridge/local_api_server.go`, focused `internal/bridge/*_test.go`
- **Approach:** Reuse the accepted Start receipt and current scope row as one execution authority per KTD2. A new command replaces current members, target and identity instead of unioning them; command history remains append-only. Gate claim/admission on the live identity, clear or deactivate it at R4 boundaries, and remove runner startup/general-wake paths that recover or dispatch without that identity. Preserve same-execution successor scheduling and exact stopped-dispatch fencing.
- **Patterns to follow:** command digest/replay and immutable preview identity in `scoped_execution_control.go`; epoch and claim fencing in `runtime.go`; observation-only wake tests in Bridge.
- **Test scenarios:**
  - Start a Project, complete a predecessor, and prove the next ready Task is claimed under the same execution identity.
  - Settle an error until no runnable/scheduled work remains, or Stop any target in the current execution, and prove remaining membership cannot produce a new claim until another Start.
  - Reinitialize the runtime with prior incomplete scope/history and prove startup plus unrelated mutations create no Run or external operation.
  - Reinitialize with an already-durable terminal owner receipt and prove Flow accepts it effect-free without creating a Run, claim, dispatch, continuation or external operation.
  - Hold an execution between accepted Start and its first claim, then prove the same command replays, a different Start is rejected as already running, and failed preparation ends the authority.
  - Replay the same Start command and prove it returns the receipt without creating a second execution authority.
  - End one execution, then Start the same and a narrower range with new commands and prove no member from the previous range can be claimed.
- **Verification:** Focused Flow and Bridge tests show claims require the current Start identity, restart/general wake are admission-inert, and startup accepts only already-durable terminal owner receipts without new execution authority or effects.

### U2. Bind continuation or fresh start to explicit Start

- **Goal:** Every restart request selects exactly one identity-checked continuation or the always-available fresh fallback.
- **Requirements:** R7-R11, R13, R16
- **Dependencies:** U1
- **Files:** `internal/flow/execution_wake.go`, `internal/flow/continuation.go`, `internal/flow/task_completion*.go`, `internal/flow/execution_operation*.go`, `internal/bridge/session_provider_wake.go`, `internal/bridge/task_completion_owners.go`, `internal/studio/work_recovery.go`, focused adjacent test files
- **Approach:** Replace `ContinuationReadyRuns`, `FreshEligible`, `ContinuationReady`, and runner-driven `recoverTaskCompletions` with KTD3 typed owner evidence consumed only by Start. Reuse exact source/result/workspace/checkpoint/operation identities. A stale or absent receipt installs fresh workflow work without modifying prior rows. Keep intent-only conflicts at the exact operation identity per KTD5.
- **Patterns to follow:** `ExecutionStartSource` digest binding; Studio work recovery manifest/workspace checks; accepted Node and operation receipt reuse.
- **Test scenarios:**
  - Valid source Run/result/workspace/checkpoint receipt continues from the same workspace and does not rerun accepted Nodes or completed operations.
  - Missing, stale, mismatched Graph, workspace or checkpoint receipt chooses fresh work and preserves all old attempts.
  - An intent-only operation blocks only its colliding effect while a non-conflicting Node and fresh Task Start remain eligible.
  - No-intent is treated as not executed and intent+receipt is reused without replay.
- **Verification:** Focused continuation and operation tests prove one-path selection, historical preservation and effect-local fencing.

### U3. Publish one three-state owner projection

- **Goal:** API consumers receive mutually consistent lifecycle, current action, selected range and running count.
- **Requirements:** R1-R2, R12-R14
- **Dependencies:** U1, U2
- **Files:** `internal/flow/task_list.go`, `internal/flow/scoped_execution_query.go`, `internal/bridge/execution_shape.go`, `internal/bridge/execution_projection.go`, `internal/bridge/local_api_execution_control_test.go`, `internal/bridge/execution_shape_test.go`, focused Flow query tests
- **Approach:** Keep internal TaskState untouched per KTD1. Compute `completed` from accepted completion, `running` from current execution plus active Run, and `registered` otherwise. KTD6 makes the same snapshot choose `start`, `continue`, `fresh_start`, or `stop`; a pre-claim current authority exposes no action until it either claims or ends. Effect/usage and failure reasons remain detail evidence, not lifecycle.
- **Patterns to follow:** common `TaskExecutionShape` and projection freshness handling.
- **Test scenarios:**
  - Pending, failed, parked, cancelled, stopped and recovery-required histories with no active Run all project `registered` and never Stop.
  - Current active Run projects `running`, increments live count once and exposes Stop.
  - Accepted Start before the first active Run keeps the Task `registered`, exposes neither Start nor Stop, and never increments the live count.
  - Accepted Task completion projects `completed` and no Start action.
  - Past attempt absence, valid continuation receipt and stale receipt produce `start`, `continue` and `fresh_start` respectively from the same snapshot.
- **Verification:** Focused API tests cannot construct a lifecycle/action/count combination forbidden by R1, R12 or R13.

### U4. Simplify Task controls and selected-range presentation

- **Goal:** Desktop and narrow UI show the new lifecycle and action vocabulary without relying on color alone.
- **Requirements:** R2, R12-R14
- **Dependencies:** U3
- **Files:** `web/task-graph-model.js`, `web/task-graph.js`, `web/task-list.js`, `web/scope-model.js`, `web/scope.js`, `web/ui-controls.css`, `web/shell.css`, `web/test-task-status.mjs`, `web/test-scope.mjs`, focused browser tests
- **Approach:** Consume only KTD6 owner shape in List and Graph. Hide the default registered chip, label Project Start `전체 시작`, map owner actions to `시작`/`이어하기`/`새로 시작`/`정지`, and keep background plus border with `현재 실행 범위에 포함` in accessible names.
- **Patterns to follow:** shared `taskExecutionShape`, `paintTask`, and existing lost-response command replay.
- **Test scenarios:**
  - Registered rows/cards have no status chip while running/completed remain distinguishable.
  - Project, Goal and Task actions render the correct Korean label for each owner action.
  - Stop is absent without a live Run even when prior scope, hold or failed history exists.
  - Desktop and 320px viewport preserve selected-range border/background and screen-reader text without clipping controls.
- **Verification:** Focused Node model tests and directly affected browser scripts pass at desktop and narrow viewport.

### U5. Replace current execution and recovery authority docs

- **Goal:** Current documentation describes only the implemented explicit-execution contract.
- **Requirements:** R3-R16
- **Dependencies:** U1-U4
- **Files:** `README.md`, `docs/execution-recovery-contract.md`, `docs/graph-execution.md`, `docs/execution-scopes.md`, `docs/decisions/task-status-presentation.md`, `docs/local-api.md`, `docs/ui-design.md`, `web/README.md`
- **Approach:** Replace persistent completion intent, startup auto-recovery, waiting/failure Task-state and dual eligibility text with the exact code contract. Link detailed operation/checkpoint ownership instead of duplicating it. Leave historical plans and Git history unchanged.
- **Test scenarios:** Test expectation: none -- documentation mirrors verified behavior and has no executable branch.
- **Verification:** Search current authority docs for obsolete primary-state and persistent-intent terms, inspect each remaining match in context, and confirm links resolve.

---

## Verification Contract

| Scope | Focused verification | Done signal |
| --- | --- | --- |
| U1 | Targeted `go test` regexes in `./internal/flow` and `./internal/bridge` for Start authority, dependency progression, Stop, restart and wake | No claim or effect occurs without the current Start authority; an already-durable terminal receipt may settle effect-free |
| U2 | Targeted continuation, task-completion and operation tests in `./internal/flow`, `./internal/bridge`, `./internal/studio` | Valid receipt continues; missing/stale receipt starts fresh; operation fence remains effect-local |
| U3 | Targeted execution shape/control/query tests in `./internal/flow` and `./internal/bridge` | Lifecycle, action, selected range and live count agree from one snapshot |
| U4 | `node web/test-task-status.mjs`, `node web/test-scope.mjs`, and only directly affected browser scripts | Desktop and 320px UI satisfy labels, live-only Stop and accessible selection |
| Structure | Fresh build of `./cmd/structurecheck`, then run that exact binary with `-root .` | Exit 0 with no hard/blocking finding |
| Excluded | `go test ./...`, broad package-wide unfiltered tests, aggregate browser/npm suite | Must not run |

Each implementation unit runs its focused checks before the next unit. A failing pre-existing expectation that encodes the replaced contract is updated to the current contract; tests are not deleted or weakened merely to pass.

---

## Definition of Done

- R1-R16 and AE1-AE5 are implemented in one current contract with no compatibility path or migration.
- Every feature-bearing unit's focused tests pass, and no full suite was run.
- The fresh `structurecheck` binary reports no hard violation for the exact reviewed tree.
- Independent review finds no blocking correctness, ownership, data-loss or structure issue on that tree.
- Abandoned experiments and obsolete persistent-intent branches, fixtures and current-authority prose are removed.
- The branch is pushed, PR checks and review feedback are resolved, the PR is non-force merged, and Issue #444 contains the final PR/verification link and is closed.
