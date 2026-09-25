---
title: Live Run Log Streaming - Plan
type: feat
date: 2026-09-25
deepened: 2026-09-25
artifact_contract: ce-unified-plan/v1
product_contract_source: ce-plan-bootstrap
execution: code
---

# Live Run Log Streaming - Plan

## Goal Capsule

- **Objective:** 사용자가 모델 호출이 끝나기 전부터 공개 출력을 읽고, 재접속 뒤에도 기록을 잃지 않으며, 완료 Task의 같은 본문을 반복 조회하지 않는다.
- **Means:** 기존 Codex decoder를 frame apply와 EOF finalize로 나누고, Studio 공개 관찰 journal을 Task snapshot·cursor replay·POST response stream·브라우저 item reducer에 연결한다. (KTD1–KTD8)
- **Authority:** Studio는 invocation·Tool·공개 관찰의 유일한 writer다. Flow는 Task/Graph/NodeRun lifecycle을 소유하고 Bridge는 두 owner를 대조해 인증된 read stream만 제공한다.
- **Execution profile:** Issue #401 전체를 한 현재 계약으로 구현한다. 구계약 fallback, migration, dual read/write, 범용 event bus, 새 Agent Tool은 추가하지 않는다.
- **Stop conditions:** 현재 source가 persist-before-publish, exact Task scope, private-data 차단 중 하나를 불가능하게 만들거나 focused 검증이 데이터 손실·권한 누출·실행 lifecycle 변조를 재현하면 원인을 해결하기 전 배송하지 않는다.
- **Shipping owner:** 이 Codex 실행이 구현, focused 검증, 독립 review, PR, merge, Issue #401 정리까지 맡는다.

---

## Product Contract

### Summary

Provider frame을 검증한 즉시 공개 가능한 관찰을 Studio에 저장하고 commit 뒤 전달한다.
Task reader는 한 번의 scoped snapshot 뒤 durable replay와 live stream을 같은 reducer에 적용한다.

### Problem Frame

현재 `CodexSSEParser`는 완성 frame도 EOF까지 배열에 보관하고 `dispatchIntent`는 transport가 끝난 뒤에야 canonical response를 저장한다.
브라우저는 실행 중 로그 본문을 1초마다 다시 읽고 변경된 dispatch 전체를 재렌더하므로, polling을 빠르게 해도 EOF 전 출력은 보이지 않으며 완료 이력 비용도 반복된다.

### Requirements

**Incremental observation and evidence**

- R1. 공개 가능한 narration과 Tool 활동은 provider invocation 종료 전에 표시하며, 공개 출력이 없는 대기 시간은 전송 지연으로 계산하지 않는다.
- R2. 화면에 전달한 관찰은 Studio commit 뒤에만 publish하고, partial output은 canonical response·Tool 허가·Flow acceptance·effect 정산을 대신하지 않는다.
- R3. malformed frame, mirror mismatch, 비정상 EOF, cancel, 저장 실패 뒤에도 commit된 공개 prefix는 보존하되 성공이나 Tool 실행으로 승격하지 않는다.

**Scope, replay, and history**

- R4. Project/Goal/Task/current Graph revision/NodeRun/AgentRun identity를 검증하고, 선택 Task의 현재 Graph revision에 속한 모든 round와 retry를 snapshot·catch-up·live에서 누락이나 중복 없이 합성한다.
- R5. 완료 Task 본문은 선택 시 한 번 로딩해 같은 model/DOM에서 재사용하고, 늦은 Tool receipt·usage·recovery는 stable target의 변경분만 반영한다.
- R6. raw provider frame 배열, 최근 로그 전체 재전송, 주기적인 로그 본문 query, delta마다 전체 dispatch 재렌더를 제거한다.

**Resource, security, and experience**

- R7. subscriber queue와 staging은 byte-bounded이며 느린 UI나 끊긴 socket은 다른 구독자, provider, Tool, Flow 실행을 막거나 취소하지 않는다.
- R8. bearer·Origin·Host·session shutdown 경계를 유지하고 raw wire, credentials, request/history instructions, private continuation, reasoning, token-assessment body, raw Tool arguments/output/error, provider·DB diagnostics, 미검증 구조화 JSON을 live와 history에서 공개하지 않는다. Tool 표시는 observation-kind별 server DTO가 명시적으로 허용한 이름·대상·요약·receipt field만 사용한다.
- R9. 기존 stage/round 이동, speaker grouping, Tool expansion, follow/unread, 1px reading anchor, safe Markdown, desktop와 320px reader 동작을 유지한다.
- R10. 공개 journal은 다음 model context, Crew Tool Authority, retry/resume 판단, execution briefing invalidation의 입력이 되지 않는다.

### Key Flows

- F1. **Initial snapshot to live:** Studio high-water `S` 획득 → Flow Task lineage 조회 → `<=S` snapshot 합성 → stream 등록과 `H` 획득 → `(S,H]` replay → `>H` live.
- F2. **Provider observation:** complete frame 검증 → public projection → bounded batch commit → commit-order enqueue → UI item append/finalize → EOF canonical 저장.
- F3. **Reconnect:** 마지막 완전 적용 cursor 보존 → LocalAPI session/scope identity 재검증 → replay → `ready Through=H` → live.
- F4. **Task switch:** 이전 generation과 stream 폐기 → 새 Task snapshot → stale page·fragment·event 거부. UI disconnect는 실행 context를 취소하지 않는다.
- F5. **Late settlement:** 완료 Task의 idle stream이 dispatch/item/call/record target 변경만 적용한다.

### Acceptance Examples

- AE1. **Covers R1–R3.** 공개 text A 뒤 provider가 5초간 다음 frame을 보내지 않아도 A가 EOF 전에 보인다. 저장 실패나 이후 malformed frame은 A를 성공 근거로 바꾸지 않는다.
- AE2. **Covers R2, R4.** commit 직후 publish 전 종료해도 재접속 snapshot/replay가 A를 정확히 한 번 복원하고 model을 다시 호출하지 않는다.
- AE3. **Covers R4–R6.** snapshot 중 새 Run, delta, final response가 생겨도 snapshot+tail 결과가 최신 owner view와 일치하고 조용한 완료 Task는 body query를 반복하지 않는다.
- AE4. **Covers R5.** Task terminal 뒤 Tool receipt나 usage가 추가되면 해당 target만 갱신되고 이전 live state보다 오래된 snapshot replace는 거부된다.
- AE5. **Covers R7.** 한 구독자가 멈추거나 queue를 넘겨도 정상 구독자와 model 실행은 진행하고 느린 구독자는 마지막 완전 cursor에서 복구한다.
- AE6. **Covers R8, R10.** sentinel secret가 malformed Role JSON, complete Tool arguments, stdout/stderr/error, structured output, diagnostics, private material 어디에 있어도 observation row, snapshot, replay/stream, DOM, model context에 나타나지 않는다.
- AE7. **Covers R4, R9.** Task A의 늦은 event는 Task B에 적용되지 않고, Markdown 확정·late insertion·재접속 중 수동 scroll과 열린 Tool이 유지된다.

### Performance Evidence

- Provider frame, Studio commit, Bridge delivery, reducer/DOM 구간의 p50/p95를 exact candidate baseline으로 기록한다. 관측 수치는 merge threshold가 아니며 첫 공개 표시가 EOF 전이라는 R1만 fail-closed다.
- 고밀도 delta fixture는 raw-frame retention, staging bytes, subscriber retained bytes, allocations를 관측하고 설정 상한 위반이나 입력 크기에 따라 끝없이 증가하는 메모리만 실패로 판정한다.
- 조용한 완료 Task의 반복 metadata tick에서 최초 snapshot 뒤 로그 본문 query가 다시 발생하지 않는 R5/R6 동작을 검증하고, 특정 경과시간을 acceptance gate로 사용하지 않는다.
- Queue보다 큰 단일 공개 event fixture는 live queue를 막지 않고 direct durable replay로 완료되는 R7 동작을 검증한다. Fixture 크기와 timing은 baseline이며 안전 hard cap의 근거와 별도로 기록한다.

### Scope Boundaries

**In scope**

- Codex provider frame별 decode와 Studio public projection.
- Studio durable observation journal, commit-order publication, Task-scoped snapshot/replay.
- 인증된 POST response stream과 selected Task UI reducer.
- Issue #401이 지정한 codec, owner, reader, performance, contract 문서 검증.

**Outside this change**

- Provider protocol 확대, Tool 조기 실행, `process.run` stdout의 새 실시간 수집.
- Graph/Task Run 모델 재설계, #255 전체 execution-query 개편, 범용 broker나 DB pool 전면 변경.
- 새 Agent Tool·권한·prompt retrieval, 로그 기반 자동 복구 판단, 같은 page의 bearer 교체 계약.
- 과거 row backfill, 자동 보정, TTL/prune, 구계약 fallback이나 migration.

---

## Planning Contract

### Key Technical Decisions

- KTD1. **Reuse the current decoder state.** `codexDecodeState`를 validated initialization, complete-frame apply, EOF finalize로 나누고 기존 mirror·terminal·private·assembly 검증을 유지한다. 별도 decoder나 두 번째 body reader는 만들지 않는다. Governs R1–R3, R6.
- KTD2. **Project public data in Studio.** frame 전체 apply가 성공한 뒤 observation-kind별 public DTO allowlist가 공개 관찰을 만들고 history도 같은 projection을 사용한다. Role output contract의 text는 validated native call이 나타날 때까지 byte bound 안에서 보류하고, no-call turn은 raw text를 journal하지 않은 채 Role processing의 sanitized observation만 공개한다. 열거하지 않은 canonical field와 raw Tool body는 기본 거부한다. Governs R2, R3, R8, R10.
- KTD3. **Persist bounded batches on new evidence only.** invocation-local joined batcher는 첫 공개 관찰과 item/terminal/error를 즉시 flush하고 연속 delta는 bounded delay·byte defaults 또는 EOF 경계에서 묶는다. 현재 50ms와 32KiB는 benchmark 가능한 defaults이며 merge threshold가 아니다. Observation row의 1MiB cap과 subscriber byte limit은 unbounded memory를 막는 safety limits다. 한 row는 deterministic constituent identities를 가지며 existing evidence에 companion이 없으면 과거 sequence를 backfill하지 않는다. Governs R2, R6, R7.
- KTD4. **Use one commit/subscription ordering seam.** Store transaction primitive는 commit 성공 직후 `Store.writer`를 풀기 전에 nonblocking `afterCommit` enqueue를 실행한다. 같은 seam이 subscriber 등록과 `H` capture를 원자적으로 직렬화하며 socket I/O·JSON encode·wait·join은 모든 Store/registry lock 밖에서 수행한다. Governs R2, R3, R7.
- KTD5. **Materialize one Studio snapshot cut.** Studio-owned read transaction이 `S`, immutable Task candidate keyset, `<=S` target version을 함께 고정한다. Bridge가 이후 Flow receipt로 candidate를 거르며 page query는 cut+keyset만 사용하고 current-state `QueryRunLog`를 다시 읽지 않는다. Governs R4, R5.
- KTD6. **Fence one current Graph scope with Flow receipts.** snapshot은 선택 Task의 current Graph revision에 속한 모든 round/retry를 포함한다. Bridge는 Studio register+`H` 뒤와 live data 전마다 Flow `TaskLineageReceipt`를 검증하고, 기존 execution-metadata refresh도 scope fingerprint 변경만 fresh log snapshot으로 연결한다. Mismatch는 `scope_reset`이며 Flow fact를 Studio journal에 복사하지 않는다. Governs R4, R9.
- KTD7. **Use sealed JSON stream envelopes.** pre-header auth 실패는 HTTP status를 사용하고 post-header 상태는 `ready`, `scope_reset`, `catch_up_required`, `server_closing` allowlist로 구분한다. Server-issued cursor는 decimal position과 scope fingerprint를 LocalAPI session identity로 봉인하며 모든 data/control payload는 complete JSON event로 검증된 뒤에만 cursor·DOM·control state를 바꾼다. 새 session은 항상 fresh snapshot을 시작한다. Governs R4, R7, R8.
- KTD8. **Reduce stable targets, not dispatch blobs.** payload는 `dispatch`, `item`, `call`, `record` target을 구분하고 reducer는 target별 sequence보다 오래된 replace를 거부한다. text append는 fragment identity로 멱등 적용하고 item completion 때 한 번 Markdown으로 확정한다. Governs R5, R6, R9.
- KTD9. **Use only focused verification.** 전체 suite는 실행하지 않는다. 변경된 owner seam별 named Go tests, targeted Node/browser tests, focused benchmark, fresh structure gate만 실행하고 PR의 자동 검사는 별도 관찰 근거로 기록한다.
- KTD11. **Keep proposed performance numbers fail-open.** (session-settled: user-directed — chosen over treating unmeasured Issue #401 numbers as merge gates: those values were proposals, not accepted product thresholds.) Exact-candidate baselines are recorded with workload and environment. Correctness, security, durability, bounded memory, and nonblocking subscribers remain fail-closed; latency or workload numbers alone do not fail the change.

### High-Level Technical Design

#### Component topology

```mermaid
flowchart TB
  P[Provider bytes] --> D[Studio incremental decoder]
  D --> V[Studio public projection]
  V --> J[Evidence and observation commit]
  J --> Q[Bounded subscriber registry]
  J --> S[Task snapshot and replay]
  Q --> B[Bridge POST stream]
  S --> B
  B --> U[UI stable-target reducer]
  D --> C[EOF canonical validation]
  C --> J
```

#### Provider commit and publication sequence

```mermaid
sequenceDiagram
  participant P as Provider
  participant D as Decoder
  participant W as Joined batcher
  participant T as Studio transaction
  participant Q as Subscribers
  participant U as UI
  P->>D: complete frame
  D->>D: validate and apply frame
  D->>W: deterministic public constituents
  W->>T: immediate first/terminal, bounded delta flush
  T->>T: evidence and observation commit
  T-->>Q: ordered enqueue before writer unlock
  Q-->>U: fragment and flush
  P->>D: EOF
  D->>T: canonical final evidence
```

#### Snapshot, catch-up, and live boundary

```mermaid
sequenceDiagram
  participant U as UI
  participant B as Bridge
  participant F as Flow
  participant S as Studio
  U->>B: Task snapshot
  B->>S: create cut S plus immutable keyset
  B->>F: current Graph TaskLineageReceipt
  B->>S: page cut filtered by receipt
  S-->>U: pages and CoveredThrough S
  U->>B: stream After S
  B->>S: register and capture H
  B->>F: revalidate TaskLineageReceipt
  S-->>U: replay S to H
  S-->>U: ready Through H
  B->>F: fence scope before live data
  S-->>U: live after H
```

#### Connection state lifecycle

```mermaid
stateDiagram-v2
  [*] --> connecting
  connecting --> catching_up: headers accepted
  catching_up --> live: ready
  live --> reconnecting: EOF or catch_up_required
  reconnecting --> catching_up: verified scope and cursor
  connecting --> auth_required: 401 or 403
  live --> connecting: scope_reset and new snapshot
  live --> [*]: Task deselection, reader disposal, or server_closing
```

#### LocalAPI shutdown order

```mermaid
sequenceDiagram
  participant A as LocalAPI admission
  participant S as Active streams
  participant H as HTTP server
  participant O as Session and owners
  A->>A: mark closed and detach cancels
  A-->>S: stop delivery and signal server_closing
  S->>S: cancel and join without locks
  S-->>H: streams released
  H->>H: shutdown ordinary requests
  H-->>O: close session and runtime owners
```

### Assumptions and Constraints

- Flow Run commit precedes every corresponding Studio admission across initial, retry, continuation, and recovery callers. U3 must prove this rather than merely rely on it.
- The selected Task's current Graph revision is the reader scope; older revisions remain preserved owner history but are not mixed into the current reader.
- Auth recovery uses a new trusted LocalAPI session/page. This change does not add in-page bearer replacement.
- Fetch response streaming uses `Response.body` and `TextDecoderStream`; experimental `Response.textStream()` is not used.
- Go `ResponseController` write deadlines are cleared between writes because an expired deadline cannot be extended.

### System-Wide Impact

- Studio gains high-frequency durable writes but remains the only observation writer.
- Bridge stops using Project-wide execution snapshots for log authorization and gains long-lived authenticated responses with explicit shutdown ownership.
- Browser execution metadata refresh may continue, but it cannot trigger log body loading.
- Public observations stay out of Agent context, Tool authority, Flow state, retry decisions, and general execution revision invalidation.

### Risks and Mitigations

- **Cross-owner source gap:** `S` ordering and Flow-before-Studio admission tests prevent a source from falling outside snapshot and tail.
- **Commit/publish reordering:** the ordering seam holds only immutable enqueue work and never socket I/O.
- **Snapshot time skew:** every public target comes from the Studio cut's immutable sequence version or the same SQLite read snapshot. A target without as-of evidence aborts the cut instead of emitting mixed-time data.
- **Slow subscriber memory:** per-subscriber serialized-byte accounting, direct replay, fragmentation, and connection-local cancellation bound retention.
- **Privacy drift:** one deny-by-default Studio DTO projection serves live and history; independent forbidden-field assertions cover journal, transport, DOM, and context.
- **Cursor substitution or transport injection:** sealed scope/session cursors, fixed server event names, strict JSON schema, bounded complete-event reassembly, and security headers prevent foreign skips and narration-controlled frames.
- **UI regression:** existing reader DOM ownership and browser fixtures remain, while only dispatch-wide replacement becomes target-local.

### Sources and Research

- Issue #401 is the product and acceptance source.
- Current seams: `internal/studio/codex_sse.go`, `codex_decode.go`, `codex_http.go`, `oauth_dispatch.go`, `run_log_page.go`, `evidence_storage.go`, `store.go`.
- Current Bridge/UI seams: `internal/bridge/local_api_run_logs.go`, `local_api.go`, `local_api_server.go`, `web/run-log-batch.js`, `run-progress.js`, `run-detail-model.js`, `log-presentation.js`.
- Go `net/http.ResponseController`: <https://pkg.go.dev/net/http#ResponseController>.
- WHATWG SSE parsing: <https://html.spec.whatwg.org/multipage/server-sent-events.html#parsing-an-event-stream>.
- MDN Fetch streaming: <https://developer.mozilla.org/en-US/docs/Web/API/Fetch_API/Using_Fetch#streaming_the_response_body>.

---

## Implementation Units

### U1. Incremental codec and public projection

- **Goal:** EOF 전 complete frame을 기존 decoder state에 적용하고 공개 가능한 관찰만 배출한다.
- **Requirements:** R1–R3, R6, R8, R10; KTD1, KTD2.
- **Dependencies:** None.
- **Files:** `internal/studio/codex_sse.go`, `internal/studio/codex_decode.go`, `internal/studio/codex_http.go`, `internal/studio/oauth_dispatch.go`, `internal/studio/codex_mirror.go`, a focused `internal/studio/run_log_public.go` if separation is needed, `internal/studio/codex_codec_test.go`, `internal/studio/codex_http_test.go`, `internal/studio/codex_stream_diagnostic_test.go`, `internal/studio/codex_terminal_regression_test.go`, `internal/studio/codex_terminal_private_windows_test.go`.
- **Approach:**
  1. Remove the completed-frame array while retaining pending bytes, cumulative limits, poison state, digest, and diagnostics.
  2. Split decoder lifecycle without duplicating `apply`, mirror, terminal, assembly, or native mapping checks.
  3. Classify the turn from its OutputContract and validated item sequence; keep Role-report text staged until a native call proves it is public narration and never publish raw no-call output.
  4. Feed a joined invocation-local batcher after full-frame validation; storage failure or staging overflow closes the provider body, joins batcher/watchdog, and returns the existing interrupted/unknown path.
- **Execution note:** Add characterization coverage for current codec/private/terminal behavior before changing the parser lifecycle.
- **Patterns to follow:** Joined single reader/watchdog in `codex_http.go`; canonical checks in `codex_decode.go` and `codex_mirror.go`.
- **Test scenarios:**
  - Covers AE1. Arbitrary byte and UTF-8 splits plus multiple frames per read expose a public narration delta before EOF.
  - A frame apply error exposes none of that frame and retains only earlier committed observations.
  - Terminal followed by invalid input, wrong mirror, unfinished frame, and abnormal EOF remain failures.
  - Role JSON candidate, wrong contract, truncated JSON, token assessment, private reasoning, complete/partial Tool arguments, Tool output/error, and provider/DB diagnostics never expose sentinel secrets.
  - A no-call Role turn journals no raw text and emits only the later sanitized submission result; a turn with a validated native call releases its staged public narration before EOF.
  - Storage callback failure closes the provider reader and preserves unsettled semantics.
- **Verification:** Existing canonical output for valid complete streams remains byte-equivalent while early public observations appear only on the new callback path.

### U7. Admission ordering and Task lineage receipt

- **Goal:** journal schema를 고정하기 전에 Flow Run commit이 모든 Studio admission보다 앞선다는 invariant와 exact Task/current Graph receipt를 source에서 증명한다.
- **Requirements:** R4, R5, R10; KTD5, KTD6.
- **Dependencies:** None.
- **Files:** `internal/bridge/agent_dispatch.go`, `internal/studio/manifest.go`, `internal/studio/fix_replacement.go`, `internal/studio/implementation_continuation.go`, `internal/studio/reviewer_continuation.go`, `internal/flow/execution_query.go`, `internal/flow/run_detail.go`, focused Flow/Bridge/Studio ordering tests.
- **Approach:**
  1. Audit initial, retry, continuation, recovery admission callers and correct any path that can admit before the Flow Run commit.
  2. Add the smallest Flow-owned `TaskLineageReceipt` containing Project/Goal/Task/current Graph identity, allowed NodeRuns, and Flow revision/high-water.
  3. Keep receipt composition in Bridge and do not copy Flow state into Studio tables.
- **Patterns to follow:** Existing exact `QueryRunDetail` owner read and Flow execution revision/cursor contracts.
- **Test scenarios:**
  - Every admission caller fails or waits when the corresponding Flow Run is not committed.
  - Initial, retry, continuation, and recovery paths return the same current-Graph Task lineage after commit.
  - A Graph revision change with no Studio event changes the receipt and invalidates the old scope.
- **Verification:** The invariant and receipt tests pass before U2 chooses observation sequence and snapshot key semantics.

### U2. Durable observation journal and bounded publication

- **Goal:** 공개 batch를 evidence와 원자적으로 저장하고 commit 순서로 bounded subscribers에 전달한다.
- **Requirements:** R2, R3, R5–R8, R10; KTD3, KTD4.
- **Dependencies:** U1, U7.
- **Files:** `internal/studio/store.go`, `internal/studio/manifest_schema.sql`, `internal/studio/evidence_storage.go`, `internal/studio/dispatch_store.go`, `internal/studio/oauth_dispatch_store.go`, `internal/studio/oauth_dispatch_meter.go`, Tool/confirmation/submission/retry/recovery writer files found by caller audit, new focused observation schema/store and subscription files, focused Studio tests.
- **Approach:**
  1. Add an append-only observation companion keyed by newly inserted evidence sequence with bounded batch payload, target identity, and deterministic constituent identities.
  2. In the existing-DB initialization transaction create the observation objects, then verify the whole schema without changing existing rows.
  3. Add the shared commit/subscription ordering seam, serialized-byte queue accounting, connection-local overflow, direct replay, cancellation, and join.
  4. Record public changes in the same transaction as each display-changing writer.
- **Patterns to follow:** Evidence idempotency in `evidence_storage.go`; immutable one-to-one companion schema in `log_time_schema.go`; Store writer serialization in `store.go`.
- **Test scenarios:**
  - Covers AE2. Reopen after commit-before-enqueue restores one copy of the batch.
  - Equal constituent identities replay idempotently and divergent payload returns conflict.
  - Concurrent writers publish in commit order without holding the writer lock during encode or subscriber I/O.
  - A successful commit followed by enqueue trouble never reports rollback; the affected subscriber keeps its cursor and recovers through durable replay.
  - Subscriber absence, disconnect, overflow, and Store close do not block producer or other subscribers.
  - Existing DB creates empty tables and keeps all old rows unchanged.
  - A pre-feature evidence replay does not attach a companion to its old sequence; only a later real display change receives a larger sequence.
  - A malformed observation schema rolls back initialization without touching existing rows.
  - Partial observation commit followed by process reopen remains interrupted/effect-unknown and a recovery retry keeps a separate dispatch target.
  - Subscriber state does not change canonical result, Tool receipts, Role verdict, Flow state, context digest, or Effective Tool Set.
- **Verification:** Every public event has a committed evidence sequence, every display-changing writer has a focused atomicity test, and a post-U2 sparse/burst benchmark proves batch commit latency, writer contention, enqueue latency, and retained queue bytes before U3–U5 proceed.

### U3. Task-scoped snapshot and cursor replay

- **Goal:** browser-supplied sources와 Project-wide execution reads를 Task/current Graph-scoped owner reconciliation으로 교체한다.
- **Requirements:** R4–R6, R8, R10; KTD5–KTD7.
- **Dependencies:** U2, U7, including U2's focused performance gate.
- **Files:** `internal/flow/run_detail.go` and focused query/schema tests, `internal/studio/run_manifest_query.go`, `internal/studio/run_log_page.go`, new focused Studio snapshot/replay query files and tests, `internal/bridge/local_api_run_logs.go`, `internal/bridge/local_api_run_logs_test.go`.
- **Approach:**
  1. Consume U7's exact `TaskLineageReceipt` without recomputing Flow ownership in Studio.
  2. Build the Studio cut in one read transaction, reconcile its immutable keyset with the receipt, and page only as-of-`S` target versions before replay.
  3. Bind the decimal position and scope fingerprint to the LocalAPI session seal; reject foreign/future/tampered cursors and advance empty replay only with verified `ready Through`.
  4. Revalidate the Flow receipt after register+`H`, before live data, and for tail-discovered sources.
- **Patterns to follow:** `flow.Root.QueryRunDetail`, Studio manifest queries, byte-budget paging and identity checks in the existing run-log path.
- **Test scenarios:**
  - Covers AE3. New source, delta, final response, and Tool change across `S`/`H` produce the same latest view without gaps.
  - A race between Flow Run commit, Studio admission, snapshot, and stream registration includes the source exactly once.
  - Final response, Tool receipt, or admission committed after `S` but before page 2 appears only in replay and never twice.
  - Current Graph includes every round/retry and rejects foreign Task, Goal, Graph revision, NodeRun, AgentRun, Project, and LocalAPI session identity.
  - Empty filtered replay advances only after verified scan completion.
  - Old canonical data plus new observations produce one public item model without backfill.
  - Increasing unrelated Task history does not increase selected Task body decode count.
- **Verification:** Snapshot plus replay/live matches a direct current-owner projection for each deterministic fixture.

### U4. Authenticated POST stream and shutdown lifecycle

- **Goal:** 기존 LocalAPI fences를 재사용하는 long-lived response stream을 추가하고 UI 연결 lifecycle을 실행 lifecycle과 격리한다.
- **Requirements:** R4, R7, R8, R10; KTD7.
- **Dependencies:** U2, U3.
- **Files:** `internal/bridge/local_api.go`, `internal/bridge/local_api_server.go`, `internal/bridge/local_api_run.go`, new `internal/bridge/local_api_run_stream.go`, focused Bridge tests, `web/tasks-model.js`, new `web/run-log-stream.js`, `web/assets.go`, `internal/bridge/ui_shell.go`.
- **Approach:**
  1. Run the common local-request fence before method, query, content type, body size, strict JSON, Project, scope, cursor, and locked closed-state registration checks.
  2. Hold `LocalAPI` locks only for a short admission lease; release them before headers, write, flush, cancel, or join.
  3. Emit fixed-name JSON events with `no-store`, `no-referrer`, `nosniff`, exact `text/event-stream`, bounded reassembly, and opaque sanitized errors.
  4. Begin close by stopping subscription delivery, detaching cancels, best-effort `server_closing`, cancelling and joining streams, then shut down HTTP and owner/session resources.
- **Patterns to follow:** Current `LocalAPI.ServeHTTP` fences, `executeLocalCommand` deadline handling, `tasks-model.js` request authority.
- **Test scenarios:**
  - Header auth, Origin, Host, method, query, unknown body field, Project, and session cap failures return the expected pre-header status.
  - A healthy stream lasts beyond 30 seconds; each write/flush deadline clears before the heartbeat interval.
  - BOM, CRLF/LF/CR, comments, split/multiple events, UTF-8 fragments, and incomplete final event follow the SSE contract.
  - Narration containing CR/LF, blank lines, `event:`, `data:`, BOM, and every control name cannot create a control frame; truncated, oversized, duplicate, and out-of-order JSON leaves cursor and DOM unchanged.
  - Cursor copied or tampered across Task, Graph, Project, DB, or LocalAPI session forces an authenticated fresh snapshot without leaking paths or raw identifiers.
  - Missing or foreign Origin, wrong Host, cross-site fetch metadata, non-loopback bypass peer, closed session, and foreign scope perform no owner lookup or data emission.
  - Sentinel SQL/provider/path errors remain bounded codes or fixed controls and never enter headers, SSE, browser notices, or logs.
  - Scope reset, overflow, and shutdown emit the right post-header control frame when writable and fall back to verified reconnect after EOF; reconnect-time 401/403 enters `auth_required` without adding a server-side revocation mechanism.
  - Slow socket, tab abort, and stream Close never cancel provider, Tool, or Flow contexts.
  - Shutdown cancels and joins streams before the server timeout while ordinary commands keep their join guarantee.
- **Verification:** Bridge focused tests prove security fences and lifetime ordering; the client state table distinguishes retry, auth stop, snapshot reset, and clean close.

### U5. Incremental reader and completed-history reuse

- **Goal:** snapshot과 stream을 stable-target reducer에 합치고 body polling과 dispatch-wide rerender를 제거한다.
- **Requirements:** R1, R4–R10; KTD8.
- **Dependencies:** U3, U4.
- **Files:** `web/run-detail-model.js`, `web/run-overview.js`, `web/run-log-batch.js`, `web/run-progress.js`, `web/run-detail.js`, `web/run-evidence.js`, `web/log-presentation.js`, `web/test-run-detail.mjs`, new `web/test-run-log-stream.mjs`, `web/test-run-reader-browser.mjs`, `web/test-log-presentation-browser.mjs`.
- **Approach:**
  1. Let the overview own one snapshot, cursor, scope generation, AbortController, and reconnect loop.
  2. Apply dispatch/item/call/record updates monotonically and append active text on animation frames.
  3. Keep initial loading distinct from verified empty, render interrupted items without final Markdown, and announce only item completion/interruption or connection-state changes once.
  4. Preserve reader DOM, anchors, expansion, follow/unread, stage/round controls, keyboard focus, and selected completed Task idle stream.
  5. Dispose on Task deselection or reader teardown and reuse only the same selected Task model/DOM; do not add cross-Task body storage.
  6. Let the existing metadata refresh compare scope fingerprints and request a fresh snapshot only when the current Graph revision changes without a Studio event.
- **Patterns to follow:** Generation rejection in `run-detail-model.js`; reader state and anchor logic in `run-progress.js`; safe text/Markdown rendering in current presentation modules.
- **Test scenarios:**
  - Covers AE1 and AE7. Text appears before EOF, finalizes once to Markdown, and preserves open Tool and 1px anchor.
  - Snapshot, catch-up, duplicate fragment, reconnect, and live updates produce one item with a monotonic cursor.
  - Task A late data cannot update Task B after generation change.
  - Covers AE4. Completed Task tab reuse makes no body query and late usage/receipt changes one target.
  - First snapshot hides the empty notice and marks the reader busy; only verified `ready Through` with no items shows empty, while snapshot failure clears busy and exposes one retry state without discarding prior body.
  - Reconnect-time 401/403 stops automatic retry, preserves the body read-only, keeps focus, and gives one polite instruction to open a new trusted LocalAPI session/page.
  - Malformed frame, abnormal EOF, cancel, and storage failure retain the committed prefix as an interrupted item, never finalize it to Markdown, and emit one non-color-only status.
  - Fragment mutation is not announced; item completion/interruption and connection state are announced once while stage, round, and Tool focus survive target updates, reconnect, and scope reset.
  - A quiet current-Graph revision change observed only by execution metadata disposes the old generation and starts exactly one authenticated fresh log snapshot.
  - 840+ records, late insertion, keyboard Tool expansion, follow/unread, desktop, and 320px fixtures remain valid.
  - Malformed structured output no longer falls back to raw text in live or history.
  - Complete Tool arguments/output/error and sentinel diagnostics remain absent from journal-backed DOM even when canonical evidence retains them privately.
- **Verification:** Focused model/browser fixtures show no periodic log body request and no unchanged-item DOM replacement.

### U6. Contract, performance, and shipping evidence

- **Goal:** current-contract docs, focused performance evidence, structure gate, independent review, and merge records agree with the exact candidate.
- **Requirements:** R1–R10 and AE1–AE7; KTD9, KTD11.
- **Dependencies:** U1–U5.
- **Files:** `docs/studio-invocation-protocol.md`, `docs/studio-codex-codec.md`, `docs/execution-projections.md`, `docs/local-ui-server.md`, `docs/ui-design.md`, `web/README.md`, focused benchmark/browser harness files, `.theora/scratch/` evidence only.
- **Approach:**
  1. Update the listed authorities to the single new contract and delete obsolete polling/private fallback paths.
  2. Measure the stated latency, query, allocation, queue, and large-event scenarios on the exact candidate.
  3. Run the focused verification matrix, fresh structure checker, independent review, reviewed-tree identity check, and non-force integration.
  4. Merge the PR, link the merged evidence on Issue #401 once, and close the issue when every DoD item is proven.
- **Test scenarios:**
  - A regular local UI Task proves public frame commit and display before EOF, then canonical final result without duplicate text.
  - Disconnect/reconnect, slow reader, provider corruption, completed-history reuse, and late settlement cover AE1–AE7.
  - Performance fixtures record p50/p95, allocations, retained queue bytes, query count, and deserialized bytes as baselines without converting proposed values into acceptance assertions.
  - Structure checker reports no unexcepted hard violation on the exact reviewed tree.
- **Verification:** The PR contains commands and observed results for focused checks only; unmeasured targets and unrun paths are reported as incomplete rather than passed.

---

## Verification Contract

전체 suite와 `go test ./...`는 실행하지 않는다.
각 검증은 해당 diff가 건드린 seam의 named tests만 실행하고, 실패가 다른 seam을 구체적으로 지목할 때만 그 focused 범위를 넓힌다.

| Area | Focused verification | Proves |
| --- | --- | --- |
| Studio codec/privacy | `go test ./internal/studio -run` with the named codec, HTTP, terminal, private, journal, replay, and subscriber tests added or changed by U1–U3 | frame apply/finalize, privacy, atomic journal, ordering, replay |
| Bridge stream/lifecycle | `go test ./internal/bridge -run` with the named local run-log, auth, deadline, stream, and shutdown tests added or changed by U3–U4 | exact scope, security fences, long-lived response, cancel/join |
| Browser model | `node web/test-run-detail.mjs` and `node web/test-run-log-stream.mjs` | snapshot/tail merge, decimal cursor, Task generation, no body poll |
| Browser reader | `node web/test-log-presentation-browser.mjs` plus the existing focused run-reader browser harness for the changed scenarios | privacy, item updates, Markdown, anchor, Tool, responsive reader |
| Performance | focused Go benchmarks and browser counters for the Performance Evidence fixtures | baseline latency, query count, allocations, queue high-water; only unbounded/blocking behavior fails |
| Structure | freshly build `cmd/structurecheck` into `.theora/scratch`, then run that exact binary with `-root .` and retain JSON stdout/stderr | file/function lines, complexity, nesting |

The first end-to-end check uses the current official Local UI → minimal Task → existing model/Tool path.
It does not create a replacement runner or temporary Role contract.
PR CI results are recorded separately from the locally selected focused checks.

---

## Definition of Done

- R1–R10 and AE1–AE7 pass on the exact candidate with focused evidence.
- EOF raw-frame accumulation, periodic log body polling, unchanged dispatch stringify/rerender, and browser raw structured fallback are absent from the changed paths.
- Every emitted public observation is committed, replayable, scope-bound, private-safe, and inert with respect to Agent/Tool/Flow authority.
- Snapshot→replay→live, reconnect fragments, current Graph rounds/retries, late settlement, and shutdown have no reproducible gap, duplicate, foreign-scope display, or leaked goroutine.
- Performance baselines name workload, environment, p50/p95, query/decode counts, allocations, and retained bytes. Numeric values alone are fail-open; data loss, private exposure, unbounded retention, producer blocking, or failure to display before EOF remains blocking.
- No abandoned experiment, compatibility shim, dual contract, unused timer, or dead callback remains.
- Focused tests, fresh structure gate, independent review, reviewed-tree identity, non-force merge, and target-ref confirmation pass without running the full suite.
- The PR is merged into `main`; Issue #401 contains the merged PR and verification summary once and is closed.
