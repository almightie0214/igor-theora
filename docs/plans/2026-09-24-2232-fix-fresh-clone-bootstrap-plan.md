---
title: Fresh Clone Project Bootstrap - Plan
type: fix
date: 2026-09-24
artifact_contract: ce-unified-plan/v1
product_contract_source: ce-plan-bootstrap
execution: code
---

# Fresh Clone Project Bootstrap - Plan

## Goal Capsule

- **Objective:** A user can clone Theora on Windows, run one tracked command, and reach the role-model settings with a valid fresh Crew without creating JSON, pinning Git paths, or editing SQLite by hand.
- **Means:** Add one host-owned setup command, a tracked supervised launcher, and an explicit Role-contract source separate from the project repository. (KTD1, KTD2)
- **Authority:** Issue #314 and the current repository contracts govern behavior; existing owner boundaries and current single-contract rules remain in force.
- **Execution profile:** Implement only the remaining bootstrap and contract-source gap. Use focused tests and a fresh-clone-equivalent smoke path, not the full Go or browser suites.
- **Stop conditions:** Stop rather than overwrite an existing config, reuse an unpinned target, guess a detached or unborn branch, or mutate an existing Crew revision.
- **Finish:** Open, review, and merge the PR, then record fresh-start evidence on #314 and close it.

---

## Product Contract

### Summary

Complete #314 by making the existing Crew initialization reachable from a fresh clone and by allowing Theora's Role contracts to initialize a project whose target repository has no `roles/` tree.

### Problem Frame

PR #370 added idempotent Crew revision 1 creation and the five role settings, and later work made worktree and scratch roots self-creating. The remaining startup path is not part of a clone: `/start-theora.bat` is ignored, expects `.theora/config/api-config.json`, and cannot create the separate bare integration target or its filesystem pin. Fresh Crew creation also reads Role contracts from `ProjectDevelopmentConfig.GitRepository`, so an ordinary target repository without Theora's `roles/<role>/agent.md` fails before the UI starts.

### Requirements

**Official first run**

- R1. A tracked Windows launcher must build and start the existing Maestro-supervised runtime from a fresh Theora clone with no `.theora/` directory.
- R2. The first run must create only the local directories, separate bare integration target, physical target pin, and secret-free `LocalAPIConfig` needed by the current runtime.
- R3. The default zero-argument path must self-host the Theora checkout; an operator may name a different physical project checkout through explicit trusted launcher arguments for bootstrap and Crew configuration.
- R4. Setup must derive a full direct `refs/heads/...` target from the source checkout and fail clearly for detached or unborn `HEAD`.

**Ownership and preservation**

- R5. Fresh Crew publication must load the five production Role contracts from an explicit trusted contract repository, not from the target project repository.
- R6. Crew remains the only writer of Crew revisions, and Studio remains the owner of integration target pin validation and publication.
- R7. Repeated starts must preserve the generated config, target identity, existing Crew revision, routes, receipts, account state, and unsettled execution state.
- R8. A direct setup invocation with a pre-existing config or target-without-config residue must fail with a concrete recovery message and must never overwrite, re-pin, or silently adopt it; ordinary startup reuses the existing generated config.

**Human choices and security**

- R9. Setup must not choose provider, account, model, effort, or tier. Users continue to make those selections from the authenticated catalog.
- R10. Local authentication bypass remains an explicit loopback-only launcher mode and must not be encoded in the JSON config or weaken the existing Host, Origin, Project, mutation, or administrator fences.

### Key Decisions

- **Finish only the open #314 slice.** Existing Crew initialization, role settings UI, catalog validation, and route persistence remain unchanged. Governs R1-R10.
- **Keep provider choices human-only.** Bootstrap supplies roles and trusted host paths but no model route. Governs R9-R10.

### Acceptance Examples

- AE1. Given a clean Theora clone with no `.theora/`, when the operator runs the tracked launcher, then it creates a separate bare target and config, starts the supervised server, and `/api/crew/current` returns a nonzero revision.
- AE2. Given an ordinary project checkout with no `roles/` directory, when the launcher receives that checkout explicitly, then fresh Crew creation succeeds from Theora's trusted Role-contract repository.
- AE3. Given a previously initialized data directory, when the server restarts, then the Crew revision and digest remain unchanged even if Role files are no longer readable; startup does not republish them.
- AE4. Given an existing config, replaced target, detached source, or target residue without config, when setup runs, then it stops without overwriting or re-pinning anything and reports the exact conflicting path.

### Scope Boundaries

- No compatibility reader, config migration, legacy fallback, schema revision, or automatic repair of prior local config is added.
- No UI, OAuth, catalog, model-route, budget, or development workflow behavior changes in this PR.
- The existing untracked personal `start-theora.bat` is left untouched; the official path is a new tracked script under `scripts/`.

---

## Planning Contract

### Key Technical Decisions

- KTD1. **Separate Role-contract provenance from the target repository.** Add `RoleContractRepository` to `ProjectDevelopmentConfig` and pass it to `ensureProjectCrew`. It is required only while no Crew revision exists; an existing revision reopens without re-reading Role files. Fresh initialization with an empty or unreadable source fails instead of falling back to `GitRepository`. This preserves exact contract bytes, digest, and absolute-source provenance under R5-R7.
- KTD2. **Use a small Go setup command and the existing Studio pin function.** The command creates the target with a local-copy-disabled bare clone, verifies its direct branch equals the source `HEAD`, calls `studio.PinIntegrationGitTarget`, and writes strict `LocalAPIConfig` JSON atomically. PowerShell does not reproduce the Windows volume/file-index identity and must not implement a second pin algorithm. This governs R2, R4, and R8.
- KTD3. **Keep the launcher thin and supervised.** A tracked Windows PowerShell 5.1-compatible launcher checks `go` and `git`, invokes setup only when config is absent, builds `cmd/maestro` and `cmd/bridge`, and runs the existing Maestro command with explicit loopback bypass. The documented entry is `powershell.exe -NoProfile -File`; it does not introduce a second runtime path. This governs R1, R3, and R10.
- KTD4. **Fail closed on ambiguous local state.** Setup accepts only a direct source `HEAD`, refuses existing config or target residue, and never offers a force flag. Recovery is manual inspection or archival of the named local path, not destructive cleanup. This governs R4, R7, and R8.

### High-Level Technical Design

```mermaid
flowchart TB
  L[Tracked PowerShell launcher] --> S[theora-setup]
  S --> G[Validate source and direct HEAD]
  G --> T[Create separate bare target]
  T --> P[Studio pins physical target identity]
  P --> C[Write secret-free API config once]
  C --> M[Build and start Maestro]
  M --> B[Maestro supervises Bridge]
  B --> E{Crew revision exists?}
  E -->|no| R[Load contracts from RoleContractRepository]
  R --> U[Crew publishes revision 1]
  E -->|yes| Q[Reuse current Crew]
  U --> O[UI and owner APIs ready]
  Q --> O
```

### Assumptions

- Go and Git remain explicit external prerequisites; the launcher reports either missing executable before creating runtime state.
- The generated self-host config uses Project `igor-theora`, principal `local-operator`, authority revision `fresh-clone-bootstrap`, mutation and administrator access, empty temporary Tool grants, and concurrency 3 for both authority ceilings and Maestro capacity. Token and cost ceilings remain unset. A different checkout requires an explicit Project, and its repository-ref key is derived from that Project plus the direct branch.
- PR #370's live OAuth, catalog, five-role save, and restart evidence remains valid because this change does not touch those paths. This PR adds bootstrap, role-less target, and restart evidence only.
- A generic target without `cmd/structurecheck` can complete bootstrap and Crew configuration but cannot execute the current development pipeline. This PR does not redesign the mandatory gate or claim generic execution compatibility.

### Sequencing

U1 establishes the config contract and Crew source boundary. U2 builds setup and launch behavior on that contract. U3 updates the user contract and proves the full fresh-start slice.

---

## Implementation Units

### U1. Decouple project source from Role-contract source

- **Goal:** A fresh Project can use Theora's production Role contracts while developing a repository that contains no `roles/` tree.
- **Requirements:** R5-R7; AE2-AE3.
- **Dependencies:** None.
- **Files:** `internal/bridge/project_development.go`, `internal/bridge/project_crew.go`, `internal/bridge/session_dispatch.go`, `internal/bridge/supervised_api_test.go`, `internal/bridge/project_development_windows_test.go`.
- **Approach:** Add the single trusted path from KTD1, keep `ensureProjectCrew`'s query-before-read order, and replace the current test that treats missing target Role files as the required failure.
- **Patterns to follow:** `crew.LoadRoleContracts` for bounded exact-byte loading and `ensureProjectCrew` for Crew-owned idempotent publication.
- **Test scenarios:**
  - Start fresh data against a Git target with no `roles/` tree and a valid separate Role-contract repository; assert revision 1 contains every default role and no routes.
  - Restart the same data after the Role-contract repository becomes unavailable; assert the existing revision and digest are reused without reading or republishing contracts.
  - Start fresh data with an empty, relative, missing, or invalid Role-contract repository; assert invalid configuration and no Crew revision.
- **Verification:** Focused Bridge tests demonstrate the fresh, reopen, and invalid-source branches without running the full Bridge suite.

### U2. Produce config and launch from a fresh clone

- **Goal:** One tracked command creates the current host contract and starts the Maestro-supervised local runtime.
- **Requirements:** R1-R4, R7-R8, R10; AE1, AE4.
- **Dependencies:** U1.
- **Files:** `cmd/theora-setup/main.go`, `cmd/theora-setup/main_test.go`, `scripts/start-theora.ps1`.
- **Approach:** Implement KTD2-KTD4 with standard library file handling, Git subprocesses, `studio.PinIntegrationGitTarget`, and strict JSON encoding. Default source and Role-contract repository are the Theora clone; explicit parameters select an ordinary project checkout and Project identity. Create the target with `git clone --bare --no-hardlinks`, verify the direct target ref resolves to the exact source `HEAD`, then pin and write config.
- **Execution note:** Prove fail-closed branches with focused tests before exercising the successful fresh-clone smoke path.
- **Test scenarios:**
  - From a physical checkout with direct `HEAD`, create a bare target and config; decode it strictly and verify absolute source, role, root, scratch, Go, full branch ref, exact source/target head equality, Studio pin, and fixed host-authority values.
  - Run setup again with an existing config; assert no file, target ref, or authority value changes.
  - Leave a target without config, replace the target directory, or use detached/unborn `HEAD`; assert a precise error and no config rewrite.
  - Invoke the launcher through inbox `powershell.exe` without `go` or `git`; assert it names the missing prerequisite before starting Maestro.
- **Verification:** Focused command tests plus one PowerShell launch smoke show the tracked entry calls setup once and keeps the existing supervised runtime path.

### U3. Publish and verify the current first-run contract

- **Goal:** Documentation and execution evidence match the one supported bootstrap path.
- **Requirements:** R1-R10; AE1-AE4.
- **Dependencies:** U1, U2.
- **Files:** `README.md`, `docs/local-ui-server.md`, `docs/crew-registry.md`, `docs/supervised-development-runtime.md`.
- **Approach:** Replace references to the personal ignored batch/config prerequisite with the tracked Windows PowerShell 5.1 launcher, document default self-hosting and explicit generic-target bootstrap arguments, and state both fail-closed recovery and the existing `cmd/structurecheck` requirement without adding automatic migration or generic gate support.
- **Test scenarios:**
  - In a separate clone with no `.theora/`, run setup/start, query the current Crew, stop, restart, and verify stable Crew revision/digest and target pin.
  - Repeat against a role-less project checkout while the Role-contract repository remains the Theora clone.
- **Verification:** Record the clone path shape, commands, Crew revision/digest comparison, and structure gate result in the PR and #314 without copying credentials or an operating database.

---

## Verification Contract

- Run focused setup-command tests in `cmd/theora-setup`.
- Run only the named Crew and Bridge tests covering production Role supply, fresh Crew creation, role-less target startup, root creation, and restart idempotence.
- Perform one fresh-clone-equivalent PowerShell smoke in `.theora/scratch` with new config, target, and data directories; never copy credentials or an existing database.
- Build a fresh `cmd/structurecheck` binary under `.theora/scratch` and run it with `-root .`; preserve its JSON result and diagnostics.
- Do not run `go test ./...`, `npm test`, the full browser harness, or any other whole-repository suite.

---

## Definition of Done

- A tracked Windows command starts a fresh Theora clone without a prewritten `.theora/config/api-config.json`.
- The generated target is separate, bare, direct-ref, physically pinned, and never auto-replaced or re-pinned.
- A role-less project target initializes from the explicit Theora Role-contract repository, while an existing Crew reopens without re-reading contracts.
- Repeated startup preserves config, Crew revision/digest, routes, receipts, account state, and unsettled work.
- Focused Go, fresh-clone smoke, and fresh structure checks pass; no full suite is claimed.
- Independent review covers the exact final tree and finds no blocking ownership, compatibility, structure, data-loss, or security issue.
- The PR is merged non-force into `main`, the target ref is confirmed, and #314 contains the final fresh-start evidence before closure.
- Abandoned setup variants, temporary binaries, cloned smoke repositories, and unused code are removed or retained only under the repository's `.theora/` local-material contract.
