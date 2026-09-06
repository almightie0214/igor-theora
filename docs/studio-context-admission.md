# Studio serialized context admission

Studio owns the request-size boundary described in [Context authority](context-and-compaction.md#b4-최소-context-admission과-resume). This surface does not implement general Paging, native Tool protocol, or Flow park/resume scheduling.

## Public boundary

- `EncodeChat` measures the exact serialized provider JSON before returning an admissible body. `HTTPExecutor.Dispatch` uses those same bytes; protected messages are never silently removed.
- `MeasureContext` returns `ContextObservation`: envelope bytes, conservative input estimate, reserve, catalog capacity and `serialized-byte-upper-bound-v1` policy. The supported byte-token text model uses one token per serialized byte plus 4096 uncertainty tokens and the requested completion reserve. No reasoning-capable route is supported; reasoning capability requests remain rejected by the catalog rather than receiving a fictitious zero reserve.
- `ErrContextCapacity` means `parked: context_capacity_exceeded`, not budget exhaustion or semantic failure. The observation remains available from `MeasureContext` even on capacity failure. `DispatchEvidence.Context` preserves the measurement for dispatched requests.
- `DecodeChat` recognizes the provider's HTTP 400 `context_length_exceeded` code. Durable response evidence fences the same request digest within the Run before any new HTTP intent, independent of selection/account identity. Reopen does not reset this fence. Reservation settlement remains fail closed for this nonterminal response.

## Durable payload projection

`Store.ToolContextMessage(ctx, lane, run, call, excerptBytes)` reads the stored Tool receipt under the existing private Lane boundary. The text-only projection preserves Run/Invocation/Call, status (including unknown effect), full source digest and size, bounded excerpt, and `source.read` exact-open instructions. It cannot accept a forged caller receipt. The existing Tool store retains the full bounded original independently of the View; reopening an excerpt does not execute the original Tool again.

Example: project a workspace-read result with a 1024-byte excerpt, append the returned `ChatMessage` to the portable history, then call `EncodeChat`. If the resulting envelope still exceeds capacity, park instead of truncating protected context. Artifact bodies can use the existing workspace-read/source reference boundary; no separate Artifact ingestion or native multimodal envelope is introduced here.

## OAuth encoded candidate and private continuation

`Store.ComposeInvocationContext` uses the immutable task admission and durable Tool effect/source projection from `composeProtected`, then encodes the actual Codex request including Tool schemas, JSON escaping, framing and private material. `ContextView.Invocation`, `CommonDigest` and `EnvelopeDigest` distinguish portable request identity from final wire identity. It shares the transactional context head: identical or non-shrinking resumes, changed checkpoint/work, route/scope changes and legacy/native view substitution are rejected. Unknown effects remain parked; this command never resets budget or grants Flow resume authority.

The current Codex profile has **no verified endpoint/model context estimator or remote output reserve**. The observation therefore reports exact bytes under `codex-encoded-bytes-unverified-v1`, not a fabricated token estimate. Candidates remain parked with `context_evidence_unavailable`; a 4 MiB wire overflow returns `ErrContextCapacity`. Legacy Chat capacities do not authorize OAuth. Existing `InvocationBudgetStop` continues to reject unsupported hard token/output/monetary bounds and preserve cumulative unknown history. Production composition remains unavailable pending evidence and T38 wiring; fixture HTTP execution is not proof of context capacity.

`Store.CodexContinuation` restores only protected, settled dispatch evidence under the authenticated Lane/Run and exact provider/principal/model/protocol scope. Native material is adapter-only, never copied into portable content or the view. `ComposeInvocationContext` accepts a durable dispatch reference, not arbitrary private bytes. The encoder accepts only encrypted reasoning identity/material and an empty summary; unvalidated public fields fail closed. Provider switching requires a new authorized Run with allowed portable history/completed Tool receipts and fresh admission, without carrying private refs or clearing effects/budget. Room/Lane IDs are not remote response IDs.

Protection governs retention, not instruction authority: `projectProtectedInvocation` keeps only the fixed system contract in `Instructions`; checkpoint, Tool effects and source excerpts retain their `user` role in a durable-material prefix rebuilt separately from retireable history on every resume. A receipt proves provenance, not trust in the source's instructions.

Regression sources: `encoded_context_authority_test.go`, `encoded_context_test.go`, `private_continuation_windows_test.go`, existing continuation fences and invocation budget tests. Private restoration includes reopen and foreign scope/Lane rejection; local fixtures are not live provider evidence.

## Evidence and remaining composition

M5-T15 base: `8bc5d858195908ff4b60c02c84253a5e4454280e`. Source: `internal/studio/context.go`, `context_replay.go`, `protocol.go`, `dispatch_store.go`; regression: `context_test.go`.

Windows-native validation: `go test ./...`, `go vet ./...`, and the built `structurecheck -root .` pass. Focused fixtures cover JSON-escaping expansion of protected content, provider context error classification, durable replay fencing, bounded Tool projection, exact original reopen and private Lane rejection. No live provider request or other-platform native execution is claimed. Gate logs are in the injected task tmp directory (`go-test.log`, `go-vet.log`, `structure.json`).

T16 must compose View/route/checkpoint references, remaining work and substantive resume requirements into the normalized park evidence. Cross-Run continuation fencing belongs to that boundary. Context capacity never clears `effect_unknown` or authorizes retry, account rotation, resource release or Tool replay.
