---
title: Scoped Execution Control - Plan
type: feat
date: 2026-09-25
artifact_contract: ce-unified-plan/v1
product_contract_source: ce-plan-bootstrap
execution: code
deepened: 2026-09-25
---

# Scoped Execution Control - Plan

## Goal Capsule

- **Objective:** 운영자가 Project, Goal, Task 단위로 실행을 즉시 멈추고 기존 작업 근거를 잃지 않은 채 명시적으로 다시 시작할 수 있다.
- **Means:** Flow의 영속 target hold와 기존 receipt journal을 Bridge의 exact dispatch cancellation 및 #400 recovery에 연결한다. (KTD1–KTD4)
- **Authority:** GitHub issue #380이 제품 동작을 정하고, #400/PR #404가 복구 정본을 제공한다. `AGENTS.md`, `README.md`, `docs/`와 현재 source가 구현 경계를 정한다.
- **Execution profile:** 현재 계약 하나로 전환한다. 전체 suite 없이 변경별 focused test와 fresh structural gate만 실행한다. (KTD5)
- **Stop conditions:** 별도 recovery engine, Node 공개 제어, compatibility branch, 강제 effect 정산, raw Run/PID 권한 또는 전체 Bridge/Maestro 종료가 필요해지면 구현을 멈추고 설계를 재검토한다.
- **Finisher:** 이 계획을 실행하는 주 Agent가 구현, 독립 리뷰, focused 검증, PR, 병합과 issue 마감을 끝낸다.

---

## Product Contract

### Summary

기존 Project pause와 scope approval 위에 Project·Goal·Task별 실행 의도를 추가한다. 시작은 선택한 현재 inventory를 승인 범위에 더하고 자기 hold만 해제한다. 중지는 hold와 영향받는 exact Run 근거를 먼저 영속화한 뒤 새 실행을 차단하고 현재 로컬 실행에 즉시 취소를 전달한다. 재개는 #400의 기존 checkpoint, workspace, receipt, context와 recovery path를 사용한다.

### Problem Frame

현재 scope approval은 Project 전체 membership을 교체하고 Task 선택을 선행 closure로 확장한다. Project pause는 새 admission만 막으며 실행 중인 Run을 취소하지 않는다. UI의 정지와 긴급정지는 비활성 placeholder이고 `/api/development/wake`의 `ResumeStopped`는 Task 중단 source만 별도로 재개한다. 이 조합은 대상별 즉시 중지, 중첩 hold, additive start, 일관된 API/UI 상태를 제공하지 못한다.

### Requirements

**Public target and start semantics**

- R1. 사용자 실행 제어 대상은 Project, Goal, Task뿐이며 Node·NodeRun·Run·PID는 조회 근거로만 남긴다.
- R2. Project와 Goal 시작은 명령 시점의 현재 미완료 Task inventory를 고정해 기존 승인 membership에 더하고 이후 생성된 Task를 자동 승인하지 않는다.
- R3. Task 시작은 해당 Task만 승인하며 미완료 선행 작업은 대기로 표시한다. 기존 선행 closure 동작은 별도 `여기까지 실행` 조작으로 유지한다.
- R4. 시작은 대상의 자기 hold만 해제한다. 상위 hold, 별도 하위 hold와 Project admission pause는 자동 해제하지 않는다.

**Immediate stop and durable intent**

- R5. 중지는 Flow admission transaction에서 target hold generation, 영향받는 current Run authority와 command receipt를 함께 기록한 뒤 모델·Tool·Git·fresh claim·takeover·continuation 진입을 차단한다.
- R6. 중지는 다음 checkpoint, 모델 응답, 작업 완료 또는 usage/effect 정산을 기다리지 않고 현재 HTTP transport와 local process/descendant에 취소를 전달한다.
- R7. 같은 active hold의 반복 stop은 같은 의도에 수렴한다. hold 해제 뒤 새 stop은 새 generation이며 과거 start/stop replay가 현재 의도를 다시 적용하지 않는다.
- R8. Project·Goal·Task hold는 재시작, 일반 wake, scope 교체, 예산 변경과 unpause를 거쳐도 유지된다.

**Observation and recovery**

- R9. query는 실행 의도, local 종료 상태, recovery 상태, 과거 effect/usage certainty를 분리해서 반환한다.
- R10. `중지됨`은 새 실행 금지와 관리 중인 local 실행 종료를 뜻하며 provider 종료, 모든 외부 effect 정산 또는 업무 완료를 뜻하지 않는다.
- R11. 명시적 시작/재개는 #400의 같은 Run 우선 recovery, 원 workspace/checkpoint/context/Tool receipt와 기존 owner reconciliation을 사용한다.
- R12. 충돌하지 않는 후보는 다른 자식의 hold, unknown effect 또는 recovery wait 때문에 함께 막히지 않는다. 살아 있거나 종료 미확인인 writer와 충돌하는 자원만 보호한다.
- R13. stop 전에 확정된 결과와 stop 뒤 도착한 원 evidence는 보존한다. 같은 Task의 결정적 결과/Graph 반영은 한 번만 수락하며 새 외부 실행 권한과 구분한다.

**API and UI**

- R14. 인증된 LocalAPI와 UI는 같은 target/action/receipt 계약을 사용하고 권한, 대상 ownership, Origin/Host와 mutation 검사를 유지한다.
- R15. Project·Goal·Task 화면은 owner가 반환한 현재 action과 이유를 표시한다. 선택, 필터, 접기, 조회와 상세 열기는 mutation을 만들지 않는다.
- R16. stop은 한 종류다. 기존 Project pause는 admission pause로 별도 표시하고 정지 또는 emergency-stop으로 재사용하지 않는다.
- R17. 응답 유실 시 exact command와 payload를 보존해 같은 identity로 조회·재전송한다. UI는 미확정 응답을 성공 처리하거나 반대 action을 자동 전송하지 않는다.
- R18. start preview는 선택 target의 현재 inventory, 기존 membership 대비 변화, target generation과 Graph digest를 고정한다. start transaction은 이 preview를 검증한 뒤 intent와 blocker disposition을 함께 반환한다.

### Key Decisions

- **현재 계약 하나로 start/stop/resume을 통합한다.** 기존 `ResumeStopped` public branch와 비활성 emergency-stop 표면을 유지하는 대안은 이중 lifecycle 계약을 만든다. Governs R3–R8, R11, R14–R17.
- **중지와 Project pause를 분리한다.** pause는 새 Project admission만 막고 stop은 target intent와 live cancellation을 소유한다. Governs R5, R6, R8, R16.
- **외부 effect 정산을 start/stop barrier로 사용하지 않는다.** local 종료와 과거 effect/usage certainty를 독립적으로 관측한다. Governs R9–R13.
- **운영자 mutation만 제공한다.** 일반 managed worker는 상태/context를 읽지만 자신이나 형제를 start/stop할 권한을 받지 않는다. Governs R1, R14, R15.

### Acceptance Examples

- AE1. 독립 Task A와 B가 실행 중일 때 A stop은 A의 내부 Run/process와 후속 admission만 멈추며 B는 계속한다.
- AE2. Goal stop은 그 Goal만 멈추고 Project stop은 현재 scope 밖의 보존 실행까지 포함한다. 다른 Goal/Project는 계속한다.
- AE3. 모델 응답 또는 긴 local process 중 stop은 capacity와 무관하게 즉시 취소를 전달하고 요청과 실제 종료 상태를 구분한다.
- AE4. stop commit 직후 crash, cancel 전달 뒤 ack 유실, reload와 동일 command replay에서도 hold와 원본 receipt가 보존된다.
- AE5. 명시적 재개는 기존 checkpoint·context·Tool receipt·workspace를 사용하고 완료한 effect를 반복하지 않는다.
- AE6. Project→Goal→Task 중첩 hold에서 부모 start가 별도 자식 hold를 풀지 않으며 독립 후보는 진행한다.
- AE7. Task start는 그 Task만 승인하고 선행 미완료를 표시한다. `여기까지 실행`은 선행을 preview하며 Goal start는 모든 현재 미완료 branch를 포함한다.
- AE8. Git publish, 파일 변경 또는 usage/effect unknown과 stop이 경합해도 원 evidence를 보존하고 새 실행권과 분리한다.
- AE9. UI는 `중지됨 · 이전 효과/usage 미확정`, 종료 미확인 process와 구체적 recovery blocker를 owner evidence대로 표시한다.
- AE10. 정식 `StartDevelopmentSession`과 LocalAPI에서 선택→시작→부분 중지→재시작→명시적 재개→후속 결과를 desktop, 320px, keyboard와 응답 유실 조건에서 관측한다.

### Scope Boundaries

**In scope**

- Flow의 Project·Goal·Task target hold/start/stop/query와 additive scope membership.
- 정식 Bridge dispatch의 exact cancellation registration 및 Studio HTTP/native process 취소 재사용.
- #400 recovery 및 result acceptance 연결, LocalAPI/UI/docs 전환.

**Outside this product change**

- 사용자용 Node/Run/PID control, 모든 Project 일괄 stop, Bridge/Maestro 전체 종료, 완료 Task 강제 재실행.
- 새 recovery store/scheduler/worker fleet, 원격 provider cancel API 가정, 자료 삭제·rollback·forced settlement·budget 증가.
- #394 Task Run 모델, #327/#312 reservation·병렬 정책, #382 usage 집계 전체.

### Sources

- GitHub issue #380.
- `docs/plans/2026-09-25-issue-400-execution-recovery-plan.md` and merged PR #404.
- `internal/flow/execution_control.go`, `internal/flow/execution_scope.go`, `internal/flow/execution_wake.go`, `internal/flow/project_admission.go`, `internal/flow/run_resume.go`.
- `internal/flow/dispatch.go`, `internal/bridge/session_dispatch.go`, `internal/bridge/agent_dispatch.go`, `internal/studio/process_windows.go`.
- `web/scope-model.js`, `web/scope.js`, `web/task-list.js`.

---

## Planning Contract

### Key Technical Decisions

- KTD1. **Flow owns scoped control state.** Add a current-schema target control store keyed by canonical Project/Goal/Task identity with active hold generation and shared command/event receipts. Do not overload the Project pause row or add a compatibility reader.
- KTD2. **Start changes membership additively from a fenced preview.** Preview Project/Goal inventory and exact Task selection with target generation and Graph digest, then union that frozen set and clear only the exact target hold in one transaction. Exact Task and through-task remain distinct selection modes.
- KTD3. **One effective-hold predicate fences new authority.** Consume self/ancestor holds in candidate projection, final claim, same-Run takeover and model/Tool/Git/process entry. Settlement and evidence readers remain able to record valid pre-stop outcomes.
- KTD4. **Bridge cancels exact dispatch authority.** Register official dispatch callbacks by Project/Goal/Task/Run/epoch/token before first work, recheck durable hold on late registration, and reuse context cancellation plus Studio Job Object/process cleanup. An old signal cannot cancel a new takeover token.
- KTD5. **Use only diff-scoped verification.** (session-settled: user-directed — chosen over the whole repository suite: the user explicitly prohibited the full suite for this run) Run focused Flow, Bridge, Studio and web cases selected from changed behavior, then the mandatory structural gate.

### High-Level Technical Design

**Owner topology**

```mermaid
flowchart TB
  UI[Workspace Project / Goal / Task controls] --> API[Authenticated LocalAPI]
  API --> Flow[Flow target control + receipt journal]
  Flow --> Claim[Claim / takeover / effect authority fences]
  Flow --> Registry[Exact affected Run authorities]
  Registry --> Bridge[Bridge dispatch cancellation registry]
  Bridge --> Studio[Studio HTTP + native process cancellation]
  Studio --> Recovery[#400 receipt / workspace / checkpoint recovery]
  Recovery --> Flow
```

**Stop sequence**

```mermaid
sequenceDiagram
  participant O as Operator
  participant F as Flow
  participant B as Bridge
  participant S as Studio
  O->>F: stop(target, command, expected generation)
  F->>F: persist hold + affected authority + receipt
  F-->>B: committed stop receipt
  B->>B: cancel matching Run/epoch/token handles
  B->>S: cancel transport/process context
  S-->>F: preserve result/effect/usage and local-exit evidence
  O->>F: query(target)
  F-->>O: intent + local execution + recovery + certainty
```

**Target lifecycle**

```mermaid
stateDiagram-v2
  [*] --> Startable
  Startable --> Running: explicit start admits eligible work
  Running --> StopRequested: stop receipt commits
  StopRequested --> Stopped: managed local execution exit confirmed
  StopRequested --> StopExitUncertain: local exit unavailable or unconfirmed
  StopExitUncertain --> Stopped: local exit evidence arrives
  Stopped --> Running: explicit start clears own hold and admits eligible work
  Stopped --> WaitingParent: explicit start clears own hold but ancestor hold remains
  WaitingParent --> Running: ancestor start clears ancestor hold and work becomes eligible
```

### Sequencing

U1 establishes target identity, receipts, membership and shared hold checks. U2 consumes U1 authority for live cancellation. U3 replaces the old public resume branch after U1/U2 exist. U4 exposes the completed contract and performs the joint acceptance.

### Assumptions

- Operator-agent mutation is out of scope. Managed agents receive owner evidence through existing briefing/context paths only.
- Project/Goal start freezes the current registered incomplete Task inventory in its receipt. Later publication requires another explicit start.
- Exact helper names and file splits may change during implementation to satisfy the structural gate without generic managers or forwarding wrappers.

### Alternatives Considered

- **Reuse Project pause for stop:** rejected because it neither cancels live Runs nor represents Goal/Task holds.
- **Keep scope replacement as start:** rejected because it silently removes other approved work and Task selection always expands predecessors.
- **Store cancellation only in memory:** rejected because restart, late registration and response-loss replay require durable intent.
- **Add a stop-specific recovery worker:** rejected because #400 already owns reconciliation, checkpoint replay and resource protection.

### System-Wide Impact

- Flow remains the only writer of execution intent and lifecycle state.
- Bridge gains transient exact cancellation handles but no durable lifecycle truth.
- Studio keeps transport/process ownership and reports evidence without fabricating provider termination.
- UI mutation eligibility moves from aggregate Task-state inference to owner-provided action/reason data.
- Ordinary managed agents see stop/recovery context but gain no lifecycle mutation authority.

### Risks & Dependencies

- Stop/claim/registration races can leak a fresh invocation unless the durable hold check is repeated at every authority boundary.
- Cancelling by Run alone can kill a recovered owner; epoch/token/generation identity is mandatory.
- Blocking settlement under a hold can lose valid pre-stop results; new-authority fences must stay separate from evidence acceptance.
- The #400 recovery contract and native Job Object cleanup are hard dependencies and must not be copied into a second path.
- High-cardinality target projections can bloat query responses; return current target controls and exact affected runs only, using existing bounded query conventions.

---

## Implementation Units

### U1. Flow scoped intent, membership, and admission fences

- **Goal:** Implement the authoritative Project/Goal/Task start-stop-query contract and consume it at every Flow authority boundary.
- **Requirements:** R1–R5, R7, R8, R12, R14, R18; AE1, AE2, AE4, AE6, AE7.
- **Dependencies:** None.
- **Files:** New narrowly named scoped-control source/store/schema files under `internal/flow/`; `internal/flow/store.go`; `internal/flow/execution_scope.go`; `internal/flow/scope_approval_store.go`; `internal/flow/claim_store.go`; `internal/flow/project_admission.go`; `internal/flow/run_resume.go`; model/Tool/effect entry guards; focused new tests plus relevant `internal/flow/execution_control_test.go`, `internal/flow/execution_control_safety_test.go`, `internal/flow/scope_claim_*_test.go`, and `internal/flow/run_resume*_test.go`.
- **Approach:** Apply KTD1–KTD3. Reuse the shared receipt journal and admission transaction. Add a project-wide control projection plus fenced target-start preview. The start transaction unions the preview membership, clears only its own hold, binds stopped sources, and returns bounded dispositions such as accepted-but-blocked, already running, completed or empty. Keep Project pause separate. Filter held candidates instead of failing an unrelated Project wave.
- **Execution note:** Start with Flow transaction/race tests before changing claim and effect entry paths.
- **Patterns to follow:** `SetExecutionPaused`, `ApproveExecutionScope`, `persistCommand`, `loadCommandReceipt`, `scopeClaimAdmission`, and `validateCallOrigin`.
- **Test scenarios:**
  1. Project, Goal and Task start add the correct frozen memberships without removing unrelated approval.
  2. Exact Task start admits no predecessor while through-task preview includes unfinished predecessors.
  3. Project→Goal→Task nested holds block by ancestor/self and exact starts clear only their own generation.
  4. Stop racing claim or same-Run takeover commits one durable result and prevents post-stop authority.
  5. Same command/payload replays the original receipt; changed payload and stale generation fail without mutation.
  6. Empty, terminal and newly published targets produce intent without fake Runs or implicit future approval.
  7. Held Task A is skipped while nonconflicting Task B remains claimable.
  8. A stale start preview cannot change membership or clear a hold; accepted start under an ancestor hold records intent and the blocker without admitting work.
- **Verification:** Focused Flow tests prove target semantics, replay, races, holds and shared admission/effect fences.

### U2. Exact live dispatch cancellation and local termination evidence

- **Goal:** Deliver committed target stops immediately to matching current executions without cancelling siblings or recovered owners.
- **Requirements:** R5, R6, R9, R10, R12; AE1–AE4, AE8.
- **Dependencies:** U1.
- **Files:** `internal/flow/dispatch.go`; `internal/bridge/agent_dispatch.go`; `internal/bridge/agent_parallel.go`; `internal/bridge/session_dispatch.go`; `internal/bridge/session_loop.go`; focused Bridge fixtures around session cancellation and native cleanup; Studio files only if current context/process propagation needs correction.
- **Approach:** Apply KTD4. Register an exact handle in every official dispatch route before executor work. After Flow commits stop, cancel matching Run/epoch/token handles. A late registration queries the active hold and self-cancels. Preserve Studio's current HTTP cancellation, Job Object and descendant evidence path.
- **Execution note:** Prove sibling isolation and late registration with small deterministic fixtures before the real process case.
- **Patterns to follow:** `DispatchedRun`, `withAgentClaimLease`, `agentRuntime.executeClaim`, `process_wait.go`, and `process_windows.go`.
- **Test scenarios:**
  1. Task A stop cancels A while sibling B completes and settles normally.
  2. Stop before, during and after handle registration cannot miss A or cancel a new epoch/token.
  3. Full admission capacity does not delay cancellation delivery.
  4. HTTP model exchange exits on context cancellation without waiting for the response body.
  5. Native process plus descendants terminate through existing containment and partial files remain.
  6. Missing handle, cancel callback success and lease expiry do not fabricate local-exit confirmation.
  7. Local termination failure remains visible and protects only conflicting resources.
- **Verification:** Focused Bridge/Studio fixtures prove immediate selective cancellation and truthful local termination evidence.

### U3. Unified explicit resume on #400 recovery

- **Goal:** Replace the public `ResumeStopped` branch with scoped start-source binding while preserving the existing recovery substrate.
- **Requirements:** R4, R7–R13, R17; AE4–AE8.
- **Dependencies:** U1, U2, merged #400/PR #404.
- **Files:** `internal/flow/execution_wake.go` and its callers; `internal/flow/run_resume.go`; `internal/flow/execution_operation_source.go`; `internal/flow/workspace_recovery.go`; `internal/bridge/session_api.go`; relevant wake/recovery tests and `internal/bridge/workspace_cancel_recovery_windows_test.go`.
- **Approach:** Move stopped-source binding and specialized provider/Crew readiness into the new start transaction or a private helper it owns. Remove the public `ResumeStopped` shape and convert every caller/fixture. Keep ordinary wake as re-observation only. Reuse same-Run takeover, original manifest/workspace, Tool journal and effect-resource rules from #400.
- **Execution note:** Characterize current wake replay and stopped-source cases, then replace the public branch in one contract transition.
- **Patterns to follow:** `prepareResumedClaim`, `resumableClaims`, `requireExecutionResumeIntent`, `ReleaseExecutionOperationResources`, and existing Bridge reconciliation.
- **Test scenarios:**
  1. Explicit start resumes the same recoverable Run with a new authority token and preserved workspace/checkpoint/context.
  2. Completed Tool/Git effects replay from original receipts and never execute twice.
  3. Parent start proceeds for safe siblings while an independently held child or unknown effect stays waiting.
  4. Ordinary wake, scope change, budget change, Project unpause and old start replay do not clear a current hold.
  5. Valid late result and same-Task deterministic Graph transition are accepted once without granting new effects.
  6. All old `ResumeStopped` clients/tests use the new start contract and no compatibility branch remains.
- **Verification:** Focused Flow/Bridge recovery tests demonstrate one current resume contract and unchanged #400 effect safety.

### U4. LocalAPI, owner projection, UI, docs, and formal acceptance

- **Goal:** Expose the scoped contract consistently across authenticated API, workspace controls, status projection and documentation.
- **Requirements:** R1–R18; AE1–AE10.
- **Dependencies:** U1–U3.
- **Files:** `internal/bridge/local_api_flow.go`; `internal/bridge/local_api_errors.go`; `internal/bridge/execution_projection.go`; focused LocalAPI tests; `web/scope.js`; `web/scope-model.js`; `web/task-list.js`; `web/tasks-model.js`; focused web model/browser tests; `docs/execution-scopes.md`; `docs/development-session.md`; `docs/execution-resume.md`; `docs/execution-recovery-contract.md`; `docs/local-api.md`; `docs/ui-design.md`; `web/README.md`.
- **Approach:** Add typed start/stop and project-wide control query routes backed by Flow while keeping Goal-scoped execution detail separate. Extend owner projections with exact action/reason, bounded receipt disposition and the four observation dimensions from R9. Replace scope-approval-as-start and disabled stop/emergency placeholders. Keep explicit through-task selection and Project pause separately labeled.
- **Execution note:** Validate the smallest formal `StartDevelopmentSession` path first, then browser presentation at desktop and 320px.
- **Patterns to follow:** `localCommand`, LocalAPI authority/error mapping, `ScopeController` exact-command recovery, owner snapshot revision checks, existing focus and viewport fixtures.
- **Test scenarios:**
  1. API rejects foreign target, stale generation, invalid authority, forged Run/PID/Node and lost-response payload drift.
  2. Project, Goal and Task controls expose the same owner action/reason and exact receipt semantics.
  3. Goal start targets all current incomplete branches instead of inferring the last Task.
  4. UI shows one stop action, separate Project pause, explicit through-task action and no Node/Run controls.
  5. `중지됨 · 이전 효과/usage 미확정`, local exit pending/failed and recovery blockers render without false completion.
  6. Selection, filtering, opening detail and refreshing never mutate execution intent.
  7. Double action and response loss preserve the original command; stale/unauthorized state suppresses mutation.
  8. AE10 formal path passes on desktop, 320px and keyboard navigation without overflow or focus loss.
  9. Accepted-but-blocked, already-running, completed-no-replay, empty-no-run and cancellation-delivery-unknown states render without claiming a new Run or completion.
  10. Stale start preview is rejected in LocalAPI/UI without changing membership or clearing a hold, and the owner prompts for a fresh preview.
- **Verification:** Focused LocalAPI, session, web model and browser cases pass; docs match the shipped contract.

---

## Verification Contract

| Scope | Focused evidence | Done signal |
| --- | --- | --- |
| Flow target/store/admission | Exact new control tests and named claim/takeover/effect-entry regressions under `internal/flow` | Start/stop replay, nested holds, exact Task semantics and unrelated-candidate progress pass |
| Bridge cancellation/recovery | Exact new session/API fixtures and named cancellation/recovery cases under `internal/bridge` | Sibling isolation, late registration, real process exit evidence and #400 resume pass |
| Studio transport/process | Only exact tests for Studio files changed by U2 | HTTP/process cancellation uses existing cleanup with no fabricated termination |
| Web | `web/test-scope.mjs` and the focused scope browser test plus any new named file | Action parity, lost response, desktop/320px/keyboard and non-mutating navigation pass |
| Structure | Fresh `cmd/structurecheck` build into `.theora/scratch` and direct execution | Exit 0 with current JSON stdout and diagnostic stderr retained |
| Review | Independent diff review against this plan and issue #380 on the exact tested tree | No blocking finding; reviewed tree identity matches the integrated head |

Do not run `go test ./...`, an aggregate web suite, real paid-provider calls or any whole-repository suite. A failure may widen only to the smallest adjacent case needed to explain the changed path.

---

## Definition of Done

- U1–U4 satisfy R1–R18 and AE1–AE10 on the current contract with no legacy start/resume branch.
- Focused verification and fresh structural gate pass on the reviewed commit.
- Flow remains the sole authoritative writer; Bridge and Studio retain only their existing transient execution/effect responsibilities.
- No Node public control, second stop mode, new scheduler, recovery ledger, compatibility shim or automatic historical-data conversion remains.
- Abandoned experiments and dead paths are removed from the diff.
- PR records implementation, review, verification and non-force merge evidence; issue #380 links the merged PR and is closed.
