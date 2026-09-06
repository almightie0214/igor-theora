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

## Evidence and remaining composition

M5-T15 base: `8bc5d858195908ff4b60c02c84253a5e4454280e`. Source: `internal/studio/context.go`, `context_replay.go`, `protocol.go`, `dispatch_store.go`; regression: `context_test.go`.

Windows-native validation: `go test ./...`, `go vet ./...`, and the built `structurecheck -root .` pass. Focused fixtures cover JSON-escaping expansion of protected content, provider context error classification, durable replay fencing, bounded Tool projection, exact original reopen and private Lane rejection. No live provider request or other-platform native execution is claimed. Gate logs are in the injected task tmp directory (`go-test.log`, `go-vet.log`, `structure.json`).

T16 must compose View/route/checkpoint references, remaining work and substantive resume requirements into the normalized park evidence. Cross-Run continuation fencing belongs to that boundary. Context capacity never clears `effect_unknown` or authorizes retry, account rotation, resource release or Tool replay.
