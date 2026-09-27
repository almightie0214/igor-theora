---
artifact_contract: ce-unified-plan/v1
product_contract_source: ce-brainstorm
execution: code
title: Worker-centered live run logs - Plan
type: feat
date: 2026-09-27
created_at: 2026-09-27
topic: worker-centered-live-run-logs
---

# Worker-centered live run logs - Plan

## Goal Capsule

- **Objective:** 사용자가 긴 실행 로그에서 실제 워커가 무엇을 조사하고 변경하고 검증하는지 실시간으로 파악한다.
- **Means:** 시간순 워커 레일과 증분 활동 묶음, 검증된 공개 Tool 요약을 사용한다.
- **Product authority:** 이 문서는 표시 동작과 공개 범위의 제품 계약이다. 기존 Studio 공개 경계와 owner 계약은 유지한다.
- **Open blockers:** 없음.

---

## Product Contract

### Summary

기존 Studio public observation → journal → LocalAPI → reader 경로를 확장해 정확한 Agent ID, 안전한 Tool 의미와 시간순 활동 묶음을 제공한다. 새 로그 service, schema, migration과 browser raw fallback은 추가하지 않으며 public projection 실패도 canonical 실행 결과와 분리한다.

### Problem Frame

현재 live log 경로는 검증된 Tool 호출에서 이름만 공개하고 대상과 의미 있는 요약을 버린다. 브라우저는 `파일 읽기`, `명령 실행`과 고정 안내만 반복하므로 사용자가 작업의 방향이나 진전을 판단하기 어렵다.

이전 화면은 파일 경로, 검색 범위와 검사 대상을 간결하게 표시했지만 raw Tool 인자와 결과를 브라우저에서 해석했다. 현재 보안 계약은 raw arguments, output과 error의 공개를 금지한다. 유용한 표시를 복구하되 Studio의 검증된 공개 projection 안에서만 의미를 만들어야 한다.

### Key Decisions

- **시간순 워커 레일을 사용한다.** (session-settled: user-directed — chosen over repeating the publisher on every activity row: the rail keeps exact worker identity visible without repeated actor labels.) Governs R1–R3.
- **연속 조사는 안정된 한 행에서 증분한다.** (session-settled: user-approved — chosen over emitting one row per Tool call: repeated reads and searches otherwise dominate the log.) Governs R4–R8.
- **공개할 수 있는 대상만 자세히 표시한다.** (session-settled: user-approved — chosen over restoring raw Tool details: more diagnostic detail can be added later if the bounded display proves insufficient.) Governs R9–R12.
- **공개 로그는 표시 전용 projection이다.** 로그 표현을 실행이나 Agent 판단의 입력으로 사용하지 않는다. Governs R14–R15.

### Actors

- **A1. 사용자:** Task 진행을 읽고 어떤 워커가 무엇을 수행 중인지 판단한다.
- **A2. 워커:** Crew가 배정한 exact Agent identity로 실행하고 공개 가능한 메시지와 Tool 활동을 남긴다.
- **A3. Studio:** 검증된 provider·Tool 사실에서 공개 관찰을 만들고 내구성 있게 기록한다.
- **A4. 로그 reader:** snapshot, replay와 live 관찰을 같은 시간순 화면으로 합성한다.

### Requirements

**워커와 표시 구조**

- R1. 각 로그 구간은 executor 역할명이 아니라 Run에 고정된 exact Agent ID를 발행 워커로 표시해야 한다.
- R2. 로그는 전체 Task의 시간순 기록을 유지하면서 워커별 레일로 출처를 구분해야 한다.
- R3. 고정된 `구현`, `검증`, `검토`, `수정`, `통합` 단계 탭과 정상 연결 안내를 로그에 표시하지 않아야 한다.

**실시간 활동 묶음**

- R4. 같은 워커의 연속 읽기·검색은 첫 호출부터 하나의 안정된 활동 묶음으로 만들고 후속 호출을 그 행에 증분해야 한다.
- R5. 열린 활동 묶음은 호출 수, 공개 대상과 `실행 중`·완료 수를 새 관찰이 올 때마다 갱신해야 한다.
- R6. 워커 변경, Agent 메시지, 파일 수정, 검사 또는 다른 비조사 행동이 도착하면 열린 조사 묶음을 확정하고 새 기록을 시작해야 한다.
- R7. 늦은 receipt는 기존 기록의 상태만 갱신해야 하며 행을 이동하거나 다시 합치지 않아야 한다.
- R8. 묶인 호출의 실패가 늦게 확인되면 묶음을 `일부 실패`로 표시하고 실패 관찰 뒤 도착하는 조사 호출부터 새 묶음을 시작해야 한다.

**공개 Tool 의미와 상태**

- R9. Studio는 strict native Tool 검증을 통과한 사실에서만 공개 action, bounded target과 summary를 만들어야 한다.
- R10. 접힌 기록은 action, 안전한 대상 또는 범위, aggregate 상태를 표시해야 한다.
- R11. 펼친 조사 묶음은 각 호출의 상대 파일 경로, 검색 범위, 검사 패키지·스크립트와 개별 상태를 표시할 수 있어야 한다.
- R12. 검색어, 전체 명령과 인자, 파일·patch 내용, stdout, stderr, 원시 오류, provider 진단과 raw Tool JSON은 public observation과 DOM에 포함하지 않아야 한다.
- R13. `pending`은 `실행 중` 또는 `결과 대기`로 중립 표시하고 `failed`와 `effect_unknown`만 텍스트·아이콘 등 비색상 단서로 구분해야 한다.

**격리와 복구**

- R14. public log journal, 활동 제목, 묶음과 표시 상태는 다음 모델 요청이나 Agent context에 자동 포함되지 않아야 한다.
- R15. 공개 로그는 Tool authority, retry·resume 판단, Flow acceptance와 완료 판정의 입력이 되지 않아야 한다.
- R16. snapshot, replay와 reconnect는 같은 observation 순서에서 동일한 워커 레일과 활동 묶음을 재구성해야 한다.
- R17. live 갱신과 늦은 receipt 중에도 열린 묶음, 첫 visible record, scroll, follow·unread와 focus를 유지해야 한다.

### Key Flows

- F1. 조사 활동의 증분 표시
  - **Trigger:** 워커의 첫 읽기 또는 검색 call이 commit된다.
  - **Actors:** A2, A3, A4
  - **Steps:** reader가 워커 레일에 활동 묶음을 만들고, 같은 워커의 후속 조사 call과 receipt를 같은 행에 반영한다.
  - **Outcome:** 사용자는 invocation 종료 전부터 조사 대상과 진행 상태를 본다.
  - **Covers:** R1, R2, R4, R5, R9, R10
- F2. 활동 경계와 늦은 결과
  - **Trigger:** 다른 워커, 메시지, 수정·검사 또는 늦은 실패 receipt가 도착한다.
  - **Actors:** A3, A4
  - **Steps:** reader는 열린 묶음을 확정하고 새 기록을 만들며, 늦은 결과는 원래 기록의 상태만 갱신한다.
  - **Outcome:** chronology와 읽기 위치를 보존하면서 실패를 숨기지 않는다.
  - **Covers:** R6–R8, R13, R17
- F3. 이력 복원
  - **Trigger:** 사용자가 Task를 다시 열거나 stream이 reconnect된다.
  - **Actors:** A1, A3, A4
  - **Steps:** snapshot과 replay를 live와 같은 reducer에 적용하고 exact Agent identity와 공개 관찰 순서로 화면을 재구성한다.
  - **Outcome:** 이전 화면과 같은 워커 레일·묶음·상태가 중복 없이 복원된다.
  - **Covers:** R1, R16, R17

### Acceptance Examples

- AE1. **Covers R1–R5.** `agent/haru`의 첫 파일 읽기 뒤 같은 워커의 검색과 추가 읽기가 오면 새 행 세 개가 아니라 `코드 조사 3건`인 한 행이 제자리에서 갱신된다.
- AE2. **Covers R6, R7.** 조사 중 파일 수정 call이 오면 조사 묶음은 확정되고 수정은 새 행이 된다. 조사 receipt가 늦게 와도 두 행의 위치는 바뀌지 않는다.
- AE3. **Covers R8, R13.** 확정된 조사 묶음의 한 호출이 나중에 실패하면 행은 이동하지 않고 `일부 실패`가 되며 다음 조사는 새 묶음에서 시작한다.
- AE4. **Covers R9–R12.** 파일 읽기는 workspace-relative path, 검색은 scope, 검사는 package 또는 script를 표시하지만 sentinel 검색어·argv·본문·stdout·stderr·오류는 observation, transport와 DOM 어디에도 나타나지 않는다.
- AE5. **Covers R14, R15.** 공개 activity title과 worker rail을 바꾸어도 다음 model request bytes, effective Tool authority, retry decision과 Flow result가 바뀌지 않는다.
- AE6. **Covers R16, R17.** live에서 만든 묶음을 snapshot과 replay로 다시 읽으면 같은 행과 상태가 나오며 펼침·focus·첫 visible record offset이 유지된다.
- AE7. **Covers R3, R13.** 정상 연결 상태와 pending call은 경고로 보이지 않고, 실패와 effect unknown만 문구와 비색상 단서로 식별된다.

### Success Criteria

- 사용자는 각 활동 묶음에서 발행 워커, 관찰 가능한 행동, 안전한 대상과 현재 결과를 확인할 수 있다.
- 반복 읽기·검색은 호출 수에 비례해 최상위 행을 늘리지 않는다.
- snapshot, replay와 live가 동일한 표시 결과를 만들고 수동 읽기 상태를 보존한다.
- 기존 public/private 경계와 Agent context 격리가 회귀하지 않는다.

### Scope Boundaries

**In scope**

- Task 진척의 public Tool projection, live reducer, worker attribution, activity grouping과 상태 표시.
- 현재 desktop 및 좁은 viewport의 chronology, expansion, anchor, follow·unread 동작.

**Deferred until observed need**

- 추가적인 공개 실패 진단, stdout·stderr의 선별 공개와 성능 수치 UI.
- 워커 필터, 검색, 별도 worker navigation과 활동 통계.

**Out of scope**

- Agent context, Tool authority, Flow lifecycle와 retry·resume 정책의 변경.
- raw provider frame, Tool arguments·output·error 또는 private continuation의 브라우저 fallback.
- 새 로그 service, broker, compatibility path, migration 또는 과거 row backfill.

### Sources

- `docs/ui-design.md` — Task 전체 chronology, public Tool 상태, stable target과 reader 상태 계약.
- `web/README.md` — action·target·result 표시와 raw Tool fallback 금지.
- `docs/plans/2026-09-25-0845-feat-live-run-log-streaming-plan.md` — Studio public projection, durable snapshot·replay·live와 context 격리 계약.
- `internal/studio/run_log_public.go` — 현재 public observation allowlist와 Tool call projection.
- `web/run-overview.js`, `web/run-progress.js`, `web/log-presentation.js` — 현재 reducer, grouping과 표시 동작.
- Git history `7b337911`, `aecb8166`, `24c2984c`, `390c3bce`, `a310b5db` — 이전 의미 있는 Tool 요약과 live-stream 전환에서의 손실 지점.

**Product Contract preservation:** restructured, no scope change: Summary reflects the confirmed implementation shape; R1–R17, F1–F3, and AE1–AE7 are unchanged.

---

## Planning Contract

### Key Technical Decisions

- KTD1. **Studio owns public Tool semantics.** `decodeNativeTool`이 strict native schema와 canonical Tool name을 확인한 뒤 같은 decoded `ToolCall`에서 category, action, bounded subject와 summary를 만든다. `workspace.read`처럼 독립적으로 안전성을 증명한 workspace-relative path만 subject로 공개하고, 검색어·source handle·명령 인자·본문·결과·오류는 사용하지 않는다. `process.run`은 알려진 검색·검사 형태와 안전한 상대 경로를 모두 증명한 경우에만 범위를 표시하고 나머지는 대상 없는 일반 action으로 낮춘다. Governs R9–R13.
- KTD2. **Public projection failures are operationally non-authoritative.** Provider stream의 public projection 또는 journal sink가 실패하면 그 invocation의 후속 public emission을 비활성화하되 canonical decode와 provider response는 계속한다. Tool·dispatch·submission writer의 public companion append는 rollback 가능한 projection 경계 안에서 실패한 companion만 버리고, 이후 독립된 update는 다시 시도하며 authoritative receipt, retry disposition과 Flow settlement를 바꾸지 않는다. Governs R14–R15.
- KTD3. **Worker identity reuses immutable admission identity.** Browser는 executor key나 역할 label 대신 snapshot page의 `Manifest.Lane.Agent`를 exact worker ID로 사용하고 누락되거나 잘못된 identity는 generic worker로 대체하지 않는다. 새 Crew lookup이나 public identity field는 만들지 않는다. Governs R1–R3.
- KTD4. **The reader owns a sequence-based activity timeline.** `RunOverview`는 target의 최초 global evidence sequence와 stable key를 보존하고 item, call, record를 하나의 Task timeline으로 환원한다. Investigation bundle은 첫 call key를 ID로 사용하며 worker change, Agent message, modification, check, 다른 action과 failure observation이 이후 grouping을 닫는다. Receipt는 기존 call과 bundle만 갱신하고 first sequence, member order와 row key를 바꾸지 않는다. Governs R2, R4–R8, R16.
- KTD5. **Worker rails and bundles reuse stable DOM nodes.** `run-progress.js`는 sequence timeline의 연속 worker segment를 exact Agent ID로 이름 붙인 접근 가능한 group/region rail로 렌더하고 publisher를 시각적 rail header에 한 번만 표시한다. Bundle, message와 system record는 stable key별 node를 갱신하며 기존 anchor, expansion, focus, follow와 unread 복구 경로를 유지한다. Fixed stage/round navigation과 정상 연결 문구는 log surface에서 제거한다. Governs R2–R7, R13, R17.
- KTD6. **Historical rows keep a deterministic fallback, not reconstructed history.** Sequence와 time이 없는 pre-feature synthetic rows는 기존 snapshot order와 `시각 미기록`을 유지하고 새 의미를 private evidence에서 backfill하지 않는다. Current journal rows만 global evidence sequence에 따른 exact chronology를 보장한다. Governs R12, R16.
- KTD7. **Verification stays diff-local.** 변경된 Studio, LocalAPI wire, reducer와 browser seam의 named tests만 실행하고, 실패가 다른 seam을 구체적으로 지목할 때만 그 focused 범위를 넓힌다. `go test ./...`와 전체 browser suite는 실행하지 않는다.

### High-Level Technical Design

```mermaid
flowchart TB
  Native[Validated native Tool call] --> Public[Studio public semantic projector]
  Public --> Journal[Append-only public observation journal]
  Journal --> Delivery[Snapshot, replay and live LocalAPI]
  Delivery --> Reducer[Sequence-based Task reducer]
  Reducer --> View[Worker rails and activity bundles]
  Public -. projection or sink failure .-> Disabled[Disable remaining emission for that invocation]
  Disabled -. no control edge .-> Canonical[Provider, Tool and Flow canonical paths]
```

```mermaid
stateDiagram-v2
  [*] --> Closed
  Closed --> Open: investigation call
  Open --> Open: same-worker investigation call
  Open --> Closed: worker, message, edit, check or other action
  Open --> Closed: failed or effect-unknown receipt
  Closed --> Open: later investigation call
```

The failure transition fences only later investigation calls. Calls already visible in the bundle stay in place and only their aggregate status changes.

### System-Wide Impact

- Studio keeps the only public Tool allowlist and sanitization boundary. Bridge transports the observation unchanged and the browser validates and renders it without interpreting raw Tool arguments.
- Public log persistence remains a display projection. Its content and failures cannot grant authority, alter model input, choose retries or determine Flow completion.
- The reader changes from dispatch/type buckets to a Task-wide chronology, but Flow stage state, Agent execution and LocalAPI authentication remain unchanged.
- Durable observation payloads gain bounded semantic fields without a table change. Existing rows remain valid and render a generic action when those fields are absent.

### Risks and Mitigations

- **Path and argv disclosure:** schema-valid arguments are not automatically public-safe. KTD1 uses a deny-by-default mapper and tests forbidden sentinels at observation, wire and DOM boundaries.
- **Late receipt reordering:** sorting by the latest target sequence would move old calls. KTD4 separates immutable first sequence from mutable receipt status and uses the latter only as a future grouping fence.
- **Projection failure coupling:** current provider and Tool paths can fail because a public companion write fails. KTD2 adds focused failure injection at both boundaries before UI work depends on the isolation.
- **Reader state regression:** bundle growth can move content above the viewport. KTD5 keeps stable nodes and restores the first visible record plus its pixel offset after each update.
- **Historical ambiguity:** synthetic rows cannot recover true cross-worker chronology. KTD6 reports the missing time instead of inventing order or adding forbidden backfill.

---

## Implementation Units

### U1. Publish safe Tool meaning without execution coupling

- **Goal:** Studio emits useful bounded Tool semantics while public projection failures remain inert to provider, Tool and Flow outcomes.
- **Requirements:** R9–R15; AE4, AE5, AE7; KTD1, KTD2.
- **Dependencies:** None.
- **Files:** `internal/studio/run_log_public.go`, `internal/studio/run_log_legacy.go`, `internal/studio/run_log_journal.go`, `internal/studio/run_log_batcher.go`, `internal/studio/codex_sse.go`, `internal/studio/codex_http.go`, `internal/studio/run_log_public_test.go`, `internal/studio/run_log_journal_test.go`, and the focused Tool persistence test file selected by the existing writer path.
- **Approach:**
  1. Extend the current public observation with comparable bounded semantic fields and validate each field by observation kind.
  2. Decode a native call once, classify it with one deny-by-default Studio mapper, and reuse that mapper for live and legacy projection.
  3. Keep receipt observations status-only so a late receipt cannot replace the original safe meaning.
  4. Disable the failing provider invocation's remaining public emission after projection or sink failure without poisoning canonical stream decode.
  5. Isolate a writer's failed public companion append inside its authoritative transaction without changing the receipt or settlement result; later independent updates remain eligible to publish.
- **Execution note:** Add failure-injection and privacy characterization first because current tests encode the opposite fail-closed behavior at the public sink.
- **Patterns to follow:** strict native decoding in `internal/studio/native_loop_protocol.go`, append-only validation in `internal/studio/run_log_journal.go`, and public/private sentinel coverage in `internal/studio/run_log_public_test.go`.
- **Test scenarios:**
  - Covers AE4. Safe workspace reads expose only a normalized relative path; search terms, source handles, patch content, process argv, stdout, stderr and raw errors remain absent from marshalled observations and replay.
  - Known search and check commands expose only an independently validated scope or package/script; ambiguous and unsafe process commands degrade to a target-free generic action.
  - Oversized, newline-bearing or invalid semantic fields are rejected by the journal fence and never reach LocalAPI.
  - A projection mapper or sink failure after a valid provider frame leaves canonical decoded events and final result unchanged and suppresses only that invocation's later public emissions.
  - A public companion insert failure leaves the authoritative Tool receipt, retry disposition and settlement result unchanged, publishes no malformed batch and does not disable a later independent update.
  - Existing observations without semantic fields remain readable without consulting private canonical arguments.
- **Verification:** The named Studio projection, privacy, journal and Tool persistence tests pass with no whole-package wildcard outside `internal/studio`.

### U2. Build deterministic worker activity state

- **Goal:** The browser reconstructs one stable Task chronology and investigation bundles from snapshot, replay and live batches.
- **Requirements:** R1–R8, R13, R16; F1–F3; AE1–AE3, AE6, AE7; KTD3, KTD4, KTD6.
- **Dependencies:** U1.
- **Files:** `web/run-log-stream.js`, `web/run-overview.js`, `web/test-run-log-stream.mjs`, `web/test-run-detail.mjs`.
- **Approach:**
  1. Extend strict stream validation only with the new public semantic fields and continue rejecting every unlisted field.
  2. Read exact worker identity from `Manifest.Lane.Agent` before applying that Run's batches.
  3. Preserve first sequence and fallback insertion order separately from each target's latest update sequence.
  4. Feed first-seen target events and later boundary receipts through one reducer that owns stable activity IDs, member order, aggregate state and open-bundle fences.
  5. Reuse the same reducer for snapshot pages, catch-up replay, reconnect and live events.
- **Execution note:** Prove equivalent outputs for different snapshot/replay/live partitions before changing DOM presentation.
- **Patterns to follow:** constituent idempotence, decimal-string sequence handling and generation fences already present in `web/run-overview.js` and `web/run-log-stream.js`.
- **Test scenarios:**
  - Covers AE1. Three consecutive same-worker read/search calls create one activity whose ID is the first call and whose count, safe targets and status update in place.
  - Covers AE2. A modification, message, check, other action or worker change closes the open investigation bundle and starts a separate record.
  - Covers AE3. A late failed receipt updates the original bundle to `일부 실패`; investigation calls already observed stay there and only later calls start a new bundle.
  - Covers AE6. The same ordered observations split across snapshot, replay and live yield identical worker, activity IDs, member order and aggregate status.
  - Duplicate constituents and stale target sequences do not create rows, duplicate calls or changed status.
  - A missing or malformed `Manifest.Lane.Agent` fails the projection instead of displaying an executor role or generic worker.
  - Identity validation failure preserves previously verified rails, adds one sanitized non-worker Studio state, and recovers in place when a valid snapshot or replay arrives.
  - Sequence-zero historical rows retain deterministic insertion order and missing-time state without raw-argument fallback.
- **Verification:** The strict stream and reducer tests pass and demonstrate stable output keys for every delivery partition.

### U3. Render worker rails and stable bundles

- **Goal:** The Task reader displays exact worker rails, expandable safe investigation bundles and non-color status cues without disturbing the user's reading state.
- **Requirements:** R1–R13, R16–R17; F1–F3; AE1–AE4, AE6–AE7; KTD3–KTD5.
- **Dependencies:** U2.
- **Files:** `web/run-progress.js`, `web/log-presentation.js`, `web/shell.css`, `web/test-log-presentation-browser.mjs`, `web/test-run-reader-browser.mjs`, `web/test-log-layout-browser.mjs`, `internal/bridge/run_reader_browser_test.go`.
- **Approach:**
  1. Replace stage/round navigation and dispatch grouping with contiguous worker rail segments over the reducer timeline.
  2. Render each rail as an accessible group or region named by the exact Agent ID, while keeping visual row headers limited to time, safe action/summary and status.
  3. Add keyed bundle create/update rendering whose expanded body lists safe per-call subjects and individual states.
  4. Keep message and Studio records as independent chronological rows within the associated worker rail.
  5. Reuse anchor restoration, recovery-store, follow/unread, expansion and focus handling with stable outer nodes.
  6. Suppress normal connection guidance and warning styling for pending; retain sanitized reconnect/auth errors and distinct failed/effect-unknown text and icons.
  7. Preserve verified rails on worker identity validation failure, show one sanitized Studio state outside any worker rail, and recover without replacing reader state when valid data arrives.
- **Execution note:** Update the existing focused browser fixtures rather than introducing a second reader harness.
- **Patterns to follow:** keyed node updates and anchor recovery in `web/run-progress.js`, safe text construction in `web/log-presentation.js`, and responsive log rules in `web/shell.css`.
- **Test scenarios:**
  - Covers AE1. An open bundle stays the same DOM node while its call count, target list and aggregate state change.
  - Covers AE2 / AE3. Late success and failure receipts retain row order, expansion state and focused summary node; only the aggregate status changes.
  - Covers AE4. Expanded rows contain allowed relative paths/scopes/scripts but none of the query, argv, content, output, error or provider sentinels.
  - Covers AE6. Reconnect and scope replay preserve worker rail order, bundle IDs and expansion while ignoring duplicate observations.
  - Covers AE7. Pending appears as neutral `실행 중` or `결과 대기`; failed and effect unknown use distinct wording and icons in addition to color.
  - With 840+ records, a bundle update preserves the first visible record within 1px, manual follow/unread state and unchanged nodes.
  - Desktop and 320px fixtures keep worker IDs, summaries, statuses and expanded call details readable without horizontal overflow.
  - Each worker rail exposes the exact Agent ID as its accessible name without repeating that label visually on each row.
  - Malformed worker identity keeps existing rails and reading state, exposes one sanitized non-worker error, and recovers in place after valid data.
- **Verification:** The three existing browser slices pass on the changed scenarios; the opt-in native run-reader acceptance also passes when its browser prerequisites are available. Screenshots are retained under `.theora/scratch`.

### U4. Align current contracts and exact-candidate evidence

- **Goal:** Documentation, focused verification, structural evidence and review describe the same current contract and candidate tree.
- **Requirements:** R1–R17; AE1–AE7; KTD1–KTD7.
- **Dependencies:** U1–U3.
- **Files:** `docs/ui-design.md`, `docs/execution-projections.md`, `web/README.md`, and only the focused test files changed by U1–U3.
- **Approach:**
  1. Document the Studio-owned safe Tool semantics, exact Agent rail, grouping boundaries, failure isolation and historical sequence-zero limitation.
  2. Remove obsolete stage-tab, repeated publisher and normal connection guidance from current UI documentation.
  3. Run only diff-selected named tests, then build and run a fresh structural checker against the exact candidate.
  4. Obtain an independent repository Reviewer pass, verify reviewed-tree identity, and use non-force integration.
- **Patterns to follow:** current authority documents and the repository's bootstrap merge admission contract.
- **Test scenarios:**
  - Documentation examples use only public semantic fields and never imply browser argument parsing or Agent-context reuse.
  - Every changed production seam has at least one named focused test from U1–U3; no full suite or whole-repository browser run is invoked.
  - The fresh structure checker reports no unexcepted hard violation for the reviewed tree.
- **Verification:** Docs match the implemented DTO and reducer behavior, focused evidence is recorded once on the PR, and review covers the exact tree that is integrated.

---

## Verification Contract

The full Go suite, `go test ./...`, the full browser suite and unrelated package tests are forbidden for this work. Start with the named tests added or changed by the active unit and widen only when a failure identifies another affected seam.

| Area | Focused verification | Proves |
| --- | --- | --- |
| Studio semantics and isolation | Named `internal/studio` tests changed by U1 for public projection, journal, provider sink and Tool persistence | safe descriptor allowlist, private sentinel exclusion, projection failure isolation |
| LocalAPI wire | Named `internal/bridge` run-log snapshot/stream tests only when the public wire fixture changes | snapshot/replay/live schema and exact public identity transport |
| Browser reducer | `node web/test-run-log-stream.mjs`; `node web/test-run-detail.mjs` | strict observation shape, global chronology, grouping and late receipts |
| Browser reader | `RUN_READER_ONLY`, `LOG_PRESENTATION_ONLY` and `LOG_LAYOUT_ONLY` slices through `web/test-shell.mjs` with the documented browser and task scratch variables | stable DOM, anchor/focus/follow/unread, privacy and desktop/320px layout |
| Official UI path | Opt-in `TestUIRunReaderAcceptance` only when its browser prerequisites are available | current Local UI → Task reader integration without a replacement runner |
| Structure | Freshly build `cmd/structurecheck` into `.theora/scratch` and run that exact binary with `-root .` | file/function lines, complexity and nesting on the candidate tree |

No verification result is reported as passing unless that exact command or slice ran successfully on the candidate.

---

## Definition of Done

- Exact `Manifest.Lane.Agent` rails, safe Tool semantics, deterministic investigation bundles and neutral/distinct statuses satisfy R1–R13 and AE1–AE4, AE7.
- Public projection values and failures do not change model request bytes, effective Tool authority, canonical provider/Tool results, retry decisions or Flow settlement, satisfying R14–R15 and AE5.
- Snapshot, replay, reconnect and live produce the same stable rows while preserving expansion, focus, first-visible offset, follow and unread, satisfying R16–R17 and AE6.
- Raw queries, argv, file or patch content, stdout, stderr, raw errors, provider diagnostics and private continuation data are absent from stored observations, LocalAPI wire and DOM.
- Existing observations remain readable without migration, compatibility branches, raw private fallback or historical backfill.
- Abandoned experiments, fixed stage tabs and obsolete normal-connection copy are absent from the final diff.
- Diff-selected tests, focused browser slices, fresh structure gate and independent Reviewer pass succeed on the exact reviewed tree; the full suite remains unrun.
- The PR is merged non-force into `main`, target ref is confirmed, Issue #419 receives the merged PR and concise verification evidence once, and the issue is closed.

