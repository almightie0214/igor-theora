---
title: LocalAPI Trusted Operator Contract - Plan
type: refactor
date: 2026-09-29
deepened: 2026-09-29
artifact_contract: ce-unified-plan/v1
artifact_readiness: implementation-ready
product_contract_source: ce-plan-bootstrap
execution: code
---

# LocalAPI Trusted Operator Contract - Plan

## Goal Capsule

- **Objective:** Remove the unused LocalAPI session `Mutations` and `Administrator` axes so every authenticated local operator connection uses one current contract without read-only or non-administrator UI states.
- **Means:** Delete the two configuration and DTO fields, remove their HTTP gates, bind trusted owner callers explicitly, simplify UI state, and replace permission-combination tests with focused transport and owner-boundary regressions.
- **Authority:** Issue #432 defines the product change. Bridge remains the adapter, while Flow, Crew, and Studio retain their authoritative writers and owner-level authority checks.
- **Execution profile:** Use only focused Go/Node checks, `npm run build`, and a freshly built `structurecheck`; do not run the full test suite.
- **Stop conditions:** Do not weaken bearer, Origin/Host, loopback, Project, close/revocation, secret handling, owner CAS, or Reviewer/Conductor read-only Tool contracts.
- **Tail ownership:** The implementation run owns focused verification and structural evidence. The shipping run owns independent review, PR CI, non-force merge, and issue cleanup.

---

## Product Contract

### Summary

LocalAPI will expose one trusted-local operator session. Session configuration and query responses will no longer describe hypothetical mutation or administrator modes, and UI controls will depend only on current owner evidence, freshness, pending work, and domain validation.

### Problem Frame

Fresh setup and actual host composition only create `Mutations: true` and `Administrator: true`, but config, route gates, DTOs, UI controllers, tests, and docs maintain false-state branches. Those branches add unsupported product states while obscuring the real boundaries: authenticated local transport at Bridge and explicit authority at each lifecycle owner.

### Requirements

**Single LocalAPI contract**

- R1. Remove `LocalAPIConfig.Mutations` and `LocalAPIConfig.Administrator` from production Go, setup JSON, fixtures, and current product documentation without compatibility fields, migrations, fallback reads, or replacement permission flags.
- R2. Remove LocalAPI mutation/admin authorization gates so an authenticated, origin-valid, project-matching trusted-local session can call every composed operator route.
- R3. Keep route mutation classification only where it drives non-permission behavior such as change notification and query-versus-command error mapping; it must not gate authority.

**Owner and transport boundaries**

- R4. Bridge must continue to call Flow, Crew, and Studio through their existing command/query contracts and must not directly write another subsystem's state.
- R5. Studio `PolicyCaller.Administrator` and `ProcessCaller.Operator` remain Studio-owned authority contracts; the trusted-local adapter supplies their positive authority explicitly instead of deriving it from removed LocalAPI booleans.
- R6. Normal sessions must require bearer authentication. The explicit host-selected `--local-no-auth` development mode remains the only exception and must retain exact Origin/Host, loopback peer, and Project fences. Session close/revocation, strict JSON, and secret non-exposure remain enforced in both modes.
- R7. Read-only projections, Reviewer/Conductor Tool restrictions, and Git reconciliation queries remain unchanged.

**UI and evidence**

- R8. Settings and account DTOs must omit mutation authority fields.
- R9. Project, role, account, and rotation UI must remove read-only/non-administrator state, copy, and button conditions while retaining freshness, busy/pending, owner evidence, CAS, login-state, and validation guards.
- R10. Focused regressions must prove normal settings/account operations and the preserved transport/owner boundaries without retaining impossible 403 permission combinations.
- R11. The resulting tree must have no structural hard-limit violations.

### Key Decisions

- **Replace the unused session permission model, not the owner contracts.** The LocalAPI booleans and their UI/HTTP branches are removed together; Studio caller authority remains explicit at the adapter boundary. Governs R1-R5.
- **Keep semantic read-only concepts outside this feature.** Projection APIs, Reviewer/Conductor restrictions, and reconciliation queries are different contracts and remain intact. Governs R7.
- **Let strict current-schema decoding reject stale configs.** Removed JSON fields become unknown input; no compatibility or migration path is added. Governs R1, R6.

### Acceptance Examples

- AE1. **Covers R1-R5, R8-R9.** Given a fresh trusted-local configuration, when the UI loads and saves project, role, rotation, and account changes, then no mutation/admin field or read-only branch participates and each owner receives its explicit trusted caller.
- AE2. **Covers R6.** Given a missing bearer, incorrect Origin/Host, non-loopback bypass request, wrong Project, or closed session, when a route is called, then the existing transport boundary still rejects it.
- AE3. **Covers R1, R6.** Given a config or request that carries removed authority fields, when strict decoding runs, then it is rejected as unknown current-contract input rather than accepted through a compatibility path.
- AE4. **Covers R4-R7.** Given a rotation or delegated-process operation, when Bridge composes the owner call, then Studio receives its own explicit authority while Reviewer/Conductor and projection read-only rules remain unchanged.

### Scope Boundaries

- Do not remove Studio `PolicyCaller.Administrator`, Studio `ProcessCaller.Operator`, or their focused owner tests.
- Do not remove query-only projections, Reviewer/Conductor Tool restrictions, or Git reconciliation reads.
- Do not change lifecycle ownership or let Bridge directly update Flow, Crew, or Studio stores.
- Do not add a replacement boolean, enum, compatibility branch, schema version, migration, or forwarding wrapper.
- Do not expose LocalAPI outside loopback or relax its transport authentication.

---

## Planning Contract

### Key Technical Decisions

- KTD1. **Delete the LocalAPI session authority fields at the source.** Remove them from `LocalAPIConfig`, setup serialization, strict config fixtures, settings/account query DTOs, and UI models. Existing configs containing the old fields are intentionally invalid under the current single contract.
- KTD2. **Remove permission gates while retaining non-permission route semantics.** Delete the `admin` route field and the `ServeHTTP` mutation/admin authority check. Preserve the existing `mutation` marker only for wake notification and query/command error behavior; it is not a replacement permission axis. (session-settled: user-directed — chosen over renaming both route flags: a renamed permission flag would preserve the unsupported contract, while deleting mutation metadata would require unrelated notification/error plumbing.)
- KTD3. **Bind Studio authority explicitly at each trusted composition boundary.** LocalAPI routes construct `studio.PolicyCaller{Administrator: true}` only after transport admission. Development delegation constructs `studio.ProcessCaller{Operator: true}` from validated host/session composition rather than an HTTP payload. Both remain non-client-decodable and retain Studio validation; no other caller is broadened. (session-settled: user-directed — chosen over deleting Studio authority checks: issue #432 distinguishes LocalAPI session permissions from subsystem owner permissions.)
- KTD4. **Simplify UI guards in place.** Reuse each controller's existing freshness, busy, pending, CAS, and login-state checks; remove only permission state and copy, without adding a shared permission abstraction.

### High-Level Technical Design

```mermaid
flowchart TB
  Setup[Fresh setup config without permission booleans] --> Bridge[Authenticated LocalAPI session]
  Bridge --> Fence[Bearer Origin Host loopback Project and close fences]
  Fence --> Routes[All composed trusted operator routes]
  Routes --> Flow[Flow owner commands and queries]
  Routes --> Crew[Crew owner commands and queries]
  Routes --> Studio[Studio calls with explicit owner authority]
  Studio --> UI[DTOs without permission fields]
  UI --> Controls[Controls gated by freshness pending CAS and domain state]
```

### Risks and Mitigations

- **Over-broad deletion:** Search results contain unrelated administrator and read-only contracts. Limit edits to LocalAPI/session/UI permission usage and retain focused Studio/Reviewer/Conductor tests.
- **Lost route behavior:** `localRoute.mutation` also drives wake and error mapping. Remove only its permission check and document its remaining non-authority purpose.
- **Stale local config:** Strict decoders will reject old JSON. This is intentional under the repository's current-contract rule; fresh setup produces the new shape.
- **UI over-enablement:** Removing permission conditions must not remove freshness, pending, CAS, account-login, or validation guards. Cover those guards in existing focused model tests.
- **Local authentication bypass ambiguity:** `--local-no-auth` already loads the same fresh trusted configuration that grants operator access, but its zero-value test fixtures previously looked read-only. Keep the explicit development mode, document it as full trusted-local authority, and prove its loopback peer, Host/Origin, and Project fences separately from normal bearer rejection.

### System-Wide Impact

- Setup and UI startup consume one strict config shape; old permission-bearing JSON is rejected as unknown current-contract input.
- Bridge transport admission remains the only LocalAPI session boundary. Route mutation metadata continues to classify side effects, not authorization.
- Studio keeps its independent policy/process caller validation, supplied from authenticated HTTP composition or validated development-session composition as appropriate.
- UI controllers lose only impossible permission state; owner freshness, CAS, replay, validation, and login-state behavior remain local to each controller.
- Explicit local authentication bypass remains a host CLI choice with full trusted-local authority and no bearer; its loopback, Host/Origin, Project, and non-client-configurable fences remain mandatory.

---

## Implementation Units

### U1. Collapse the Bridge contract and owner adapters

- **Goal:** Remove LocalAPI permission configuration, DTO fields, and HTTP gates while keeping transport and owner authority boundaries explicit.
- **Requirements:** R1-R8.
- **Dependencies:** None.
- **Files:** `internal/bridge/local_api.go`, `internal/bridge/local_api_settings.go`, `internal/bridge/local_api_accounts.go`, `internal/bridge/local_api_resources.go`, `internal/bridge/process_delegation.go`, `internal/bridge/maestro_api.go`, route composition files under `internal/bridge` that use `admin`, and directly affected Bridge tests.
- **Approach:** Delete config fields and `localRoute.admin`; remove the authority check from `ServeHTTP`; keep `localRoute.mutation` solely for existing change/error semantics; pass positive Studio authority explicitly at trusted-local adapter sites; remove authority-only fixtures and retain strict transport, Project, owner, and payload tests.
- **Patterns to follow:** Existing `flowCaller()` and `studioRoutes()` trusted caller composition, strict `localCommand` decoding, and owner command/query boundaries.
- **Test scenarios:**
  - An authenticated trusted-local session can execute a mutation, account query/command, rotation query/update, and delegated-process access without session permission fields.
  - A normal session rejects a missing bearer; both modes reject wrong Origin/Host, wrong Project, and a closed session, while bypass additionally rejects non-loopback peers.
  - Query/command error mapping and mutation-triggered development wake retain their prior behavior.
  - Studio rotation and process authority validation still reject unauthorized non-LocalAPI callers in Studio-focused tests.
  - Explicit bypass preserves its established full operator behavior without allowing remote peers or client input to enable the mode.
- **Verification:** Focused Bridge tests pass with no LocalAPI permission-combination fixtures.

### U2. Remove stale setup and configuration shape

- **Goal:** Make fresh setup and UI startup read and write only the current trusted-local configuration.
- **Requirements:** R1, R6.
- **Dependencies:** U1.
- **Files:** `cmd/theora-setup/main.go`, `cmd/theora-setup/main_test.go`, `cmd/theora-ui/main_test.go`, setup/session fixtures that construct `LocalAPIConfig`.
- **Approach:** Stop writing the removed booleans, update exact config assertions, and keep strict unknown-field rejection as the only old-shape behavior.
- **Patterns to follow:** Existing one-time setup, 0600 atomic config write, and `DisallowUnknownFields` decode.
- **Test scenarios:**
  - Fresh setup writes Project, principal, authority revision, development roots, and ceilings without permission fields.
  - UI startup accepts the new config and still rejects trailing data, unknown fields, unsafe channels, and invalid session inputs.
- **Verification:** Focused setup and UI command tests pass.

### U3. Simplify settings and account UI state

- **Goal:** Remove impossible read-only/non-admin presentation while preserving operational safety guards.
- **Requirements:** R8-R10.
- **Dependencies:** U1.
- **Files:** `web/project-settings-model.js`, `web/project-settings.js`, `web/role-settings-model.js`, `web/role-settings.js`, `web/account-settings-model.js`, `web/account-settings.js`, `web/rotation-settings-model.js`, `web/rotation-settings.js`, their focused model/browser tests, and other web fixtures returned by a scoped `Mutations`/administrator-state search.
- **Approach:** Remove permission fields from response validation and controller state; define mutability from current evidence plus busy/pending/domain state; delete read-only/admin copy and authority-only expectations; retain CAS, replay, validation, stale, recovery, login, and cancellation checks.
- **Patterns to follow:** Existing controller-local `canMutate`, recovery-store, receipt verification, and stale-state handling.
- **Test scenarios:**
  - Current project, role, rotation, and account data enables normal save/observe/login behavior without permission fields.
  - Stale, loading, busy, pending, CAS-conflict, invalid-owner evidence, and invalid login-state paths remain disabled or rejected as before.
  - Account cancel remains conditioned on an active login attempt rather than a removed permission value.
- **Verification:** The four focused Node model tests pass, followed by `npm run build` from `web`.

### U4. Align current documentation and final evidence

- **Goal:** Describe the single trusted-local operator contract and prove no obsolete session-permission references or structural violations remain.
- **Requirements:** R1-R11.
- **Dependencies:** U1-U3.
- **Files:** `docs/local-api.md`, `docs/local-ui-server.md`, `docs/development-session.md`, `web/README.md`, `docs/design/M11-REVIEW-FOLLOWUPS.md`, and only other current product docs found by scoped search.
- **Approach:** Remove permission configuration, route-gate, and read-only UI language; preserve and link existing transport, owner, projection, Tool, and reconciliation contracts. Search production Go/JavaScript/current docs for LocalAPI-context uses of the removed names and inspect every remaining match rather than deleting unrelated owner concepts.
- **Test scenarios:**
  - Scoped search finds no LocalAPI session permission references in production Go, JavaScript, tests/fixtures, setup, or current docs.
  - Remaining `Administrator`, mutation, and read-only matches belong to Studio owner authority, projections, Tool restrictions, reconciliation, or ordinary mutation terminology.
  - A freshly built structural checker reports complete with zero hard/blocking findings.
- **Verification:** Focused checks, web build, and fresh `structurecheck` all exit 0.

---

## Verification Contract

Run only affected package/model checks, the requested web build, and the fresh structural gate. Do not run `go test ./...` or another full-suite equivalent.

```powershell
go test ./cmd/theora-setup ./cmd/theora-ui -count=1

go test ./internal/bridge -run 'Test(LocalAPI|RotationSettings|ResourceSettings|DevelopmentTaskAccess|Account|Role|ProjectSettings)' -count=1

go test ./internal/studio -run 'Test(Rotation|Process|DevelopmentAccess)' -count=1

node web/test-project-settings.mjs
node web/test-role-settings.mjs
node web/test-account-settings.mjs
node web/test-rotation-settings.mjs

Push-Location web
$env:EXECUTION_UX_ONLY = '1'; node test-shell.mjs; Remove-Item Env:EXECUTION_UX_ONLY
$env:ROLE_SETTINGS_ONLY = '1'; node test-shell.mjs; Remove-Item Env:ROLE_SETTINGS_ONLY
$env:ACCOUNT_LOGIN_ONLY = '1'; node test-shell.mjs; Remove-Item Env:ACCOUNT_LOGIN_ONLY
$env:ROTATION_SETTINGS_ONLY = '1'; node test-shell.mjs; Remove-Item Env:ROTATION_SETTINGS_ONLY
Pop-Location

rg -ni 'Mutations|Administrator|read.?only|읽기 전용' internal/bridge cmd web docs

Push-Location web
npm run build
Pop-Location

New-Item -ItemType Directory -Force .theora/scratch/issue-432 | Out-Null
go build -o .theora/scratch/issue-432/structurecheck.exe ./cmd/structurecheck
.theora/scratch/issue-432/structurecheck.exe -root .
```

The implementation may narrow the Bridge regular expression to exact affected tests discovered after edits. It must not broaden verification into the full suite.

---

## Definition of Done

- `LocalAPIConfig`, LocalAPI query DTOs, setup JSON, production UI state, current docs, and route authorization contain no `Mutations` or LocalAPI `Administrator` permission axis.
- Trusted-local project, role, account, rotation, and delegated-process operations work through existing owner APIs without a read-only/admin UI state.
- Studio owner authority, Reviewer/Conductor Tool restrictions, query projections, and Git reconciliation read contracts remain intact.
- Bearer, Origin/Host, loopback, Project, strict JSON, close/revocation, and secret boundaries pass focused regressions.
- No replacement permission flag, compatibility path, schema revision, migration, or forwarding wrapper appears in the diff.
- Focused Go/Node checks and `npm run build` pass, and the fresh structural gate exits 0 with no hard/blocking findings.
