# Codex HTTP diagnostics and native Tool names

T39 source inspection on 2026-09-07 found two distinct boundaries. The actual
HTTP400 body was not retained, so its specific cause is still unknown. Separately,
the existing codec sent canonical dotted Tool names directly, which violates the
official Codex client's documented Responses name pattern. Correcting that
source defect does not prove the cause or resolution of the original request.

## Source-backed conclusions

- [Official error guide](https://developers.openai.com/api/docs/guides/error-codes)
  describes BadRequestError as malformed or incomplete input and recommends
  reading the error details. It supplies no terminal or token-usage receipt for
  this particular Codex OAuth request.
- Official Codex revision `a9896da3febcaf30e1c5d7b452fb6334b1a0bc51`,
  [HTTP transport](https://github.com/openai/codex/blob/a9896da3febcaf30e1c5d7b452fb6334b1a0bc51/codex-rs/http-client/src/transport.rs),
  retains non-success status/body as TransportError::Http. The
  [API error type](https://github.com/openai/codex/blob/a9896da3febcaf30e1c5d7b452fb6334b1a0bc51/codex-rs/codex-api/src/error.rs)
  distinguishes transport/API errors from stream/context errors. These are
  client error classifications, not Theora settlement evidence.
- Sir `eddc11b8c2c35313f586042d3503e9a58b71e42b`,
  `src/providers/codex.ts:invokeResponses`, passes status and response.text to its
  providerError boundary. Thrago `78d8d064ebd34e62e99d9e6adbe1a50cb385ca11`,
  `internal/provider/codex/chat_response.go` and `chat.go:responseStatusFailure`,
  classify a returned HTTP response separately from transport delivery uncertainty.
  Neither record reconstructs this attempt's discarded body or meters.
- Official Codex
  [sanitize_responses_api_tool_name](https://github.com/openai/codex/blob/a9896da3febcaf30e1c5d7b452fb6334b1a0bc51/codex-rs/codex-mcp/src/mcp/mod.rs#L543)
  explicitly documents `^[a-zA-Z0-9_-]+$`. Thrago's
  `chat_mission_create.go` uses Definition.PresentationName separately from its
  canonical Tool identity. Theora's old workspace.read definition and function
  history did not meet that pattern.

## Prospective diagnostics, unchanged effect classification

Non-200 responses now retain optional `OAuth.HTTPError` diagnostic evidence:
revision/source, SHA-256 and length of the bounded body prefix, completion/read
state, and only allowlisted error type/code and constrained parameter paths.
The reader allows at most 64 KiB plus one overflow sentinel and two seconds,
closes on cancellation and joins its watchdog. Partial/truncated bodies are
identified as such; their hashes are not represented as complete-body hashes.
Raw messages, arbitrary provider echoes, headers, URLs and identities are not
persisted. Unrecognized fields remain absent while the safe digest survives.

This does not fabricate InvocationEvents, provider terminal, usage or no-send.
`NoDispatch` remains false for a sent HTTP400. A diagnostic can identify a rejected
parameter but is not itself a Flow reconciliation grant. Old evidence stays
readable with an absent field. The original T39 HTTP400 is still missing its body
and does not acquire retrospective diagnostics.

| Evidence | Meaning in this candidate |
| --- | --- |
| Store-issued pre-dispatch refusal | Proven no-send under original reservation |
| Non-200 HTTP response/diagnostic | Response received; remote effect and meters remain unknown under the current contract |
| Validated provider stream terminal | Existing terminal semantics apply; unknown usage dimensions remain unknown |
| Unknown hold | Retained until the normal owner accepts independently sufficient reconciliation evidence |

No inspected source supplies the missing per-request proof needed to clear the
original hold. There is no new status-only reconciliation or blind retry.

## Explicit native name policy

New Crew routes may explicitly pin `ToolNamePolicy: codex-function-names-v1`;
the common request carries `tool_name_policy`. It replaces disallowed native-name
characters with underscores and refuses empty names, collisions and names beyond
the codec's local 64-byte bound. All definitions are mapped before encoding;
function-call history uses the same map. Schemas and canonical Tool names do not
change. For example, workspace.read is exposed as workspace_read.

The decoder accepts only a unique native name derived from the request's exact
Tool definitions, restores the canonical name for authority/broker execution,
and preserves the actual `NativeName` beside native item/call and Studio call IDs.
Continuation checks that native name against its source mapping. Unknown names
and canonical/native collisions fail closed. The new policy is part of common
and Crew digests and cannot be injected into an existing admitted route.

Current-result validation also compares each NativeName against the uniquely
derived name for its canonical result call. Both decode completion and durable
turn consumption use this guard before any Tool effect. A missing or contradictory
stored native name is rejected there, even if all call/item IDs still match and
the canonical event digest remains valid; waiting until next-turn encoding would
be too late to validate that provenance.

Empty policy retains historical bytes and mapping fields; no old intent, response
or in-flight request is rewritten. Such historical raw-name encoding does not
become evidence of live compatibility. Select the explicit new policy for a new
authorized admission using dotted canonical Tools. Private replay remains denied
unless the separate [protected-private policy](studio-codex-private-continuation.md)
is explicitly admitted; strict token/cost guarantees remain unsupported.

Tests cover missing diagnostics (red), sanitized bounded/cancelled error reads,
durable unknown response/reopen with no resend, name-rule mismatch (red),
canonical/native decode/history/collision checks, and a synthetic production
read-Tool/result loop. No further live request was sent for these corrections.

## HTTP200 stream failure and prospective recovery

The separately approved independent revalidation at source7df0b5a received HTTP200
but failed without retained events/terminal, after2502ms. Its stderr was empty and
exit0 represented only Flow settlement. With no raw trace, neither timeout,
summary/private output nor a specific decoder error is established as its cause.
The original and independent unknown Runs are both preserved.

Source inspection establishes where evidence was lost: parser/decoder error
returns replaced partial state with an empty decoded invocation; transport and
dispatch then returned generic errors. Prospective `OAuth.StreamFailure` now
preserves a fixed phase/category/reason, allowlisted event/item kinds, ordinal
frame index, bounded observed-prefix byte count/SHA-256 and EOF observation.
Frame hashes identify their `sse_frame` or `event_json` domain. No frame payload,
private summary, unknown event-name echo, header or identity is stored there.
The prefix hash is bounded by the existing stream limit plus one sentinel.
EOF and diagnostics do not establish a valid provider terminal or usage.
Capture failures derive their category from the actual capture error and reuse
only byte/hash/EOF observations. Old records are not backfilled.
If the same read returns bytes and EOF, a framing failure preserves that observed
EOF while retaining the parsing failure category; it does not become a terminal.

Focused red tests additionally demonstrated rejection of standard SSE id/retry
metadata and recognized reasoning-summary events. The pinned
[Codex SSE implementation](https://github.com/openai/codex/blob/a9896da3febcaf30e1c5d7b452fb6334b1a0bc51/codex-rs/codex-api/src/sse/responses.rs)
handles summary deltas/done and separately treats known metadata as telemetry.
Sir `src/protocol-lab/stream-decoder.ts` at eddc11b8c2c35313f586042d3503e9a58b71e42b
uses a thinking channel; Thrago `chat_stream_events.go`/`chat_stream.go` at
78d8d064ebd34e62e99d9e6adbe1a50cb385ca11 separates reasoning progress and id/retry.
Their broader permissive handling is not adopted.

The parser now accepts id/retry and empty/metadata-only frames without reconnecting
or resending. Unknown fields and event/data mismatches remain errors. V2 accepts
only the four named reasoning-summary progress events attached to an active
reasoning item; supplied indices/identity are checked. Its completed raw item,
including summary-only output, stays protected private evidence. Summary progress
never becomes public assistant content. Three source-listed telemetry kinds may
precede response.created but do not establish identity/usage/terminal. Unknown
events, missing terminals and events after terminal remain rejected.

The combined private policy's synthetic actor/Bridge tests demonstrate Tool→HTTP→
final, while the unchanged default policy's private-returning actor still stops
with its original unused-reservation no-send proof. No additional live invocation
was issued for these source corrections.
