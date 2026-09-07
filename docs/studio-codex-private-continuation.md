# Explicit protected private continuation

This T39 opt-in is a separate Crew/common policy. It does not change historical
empty-policy request bytes or turn existing unknown Runs into resumable work.

```json
{
  "ContextPolicy": "codex-serialized-local-reserve-v1",
  "LocalReserveTokens": 16000,
  "ToolNamePolicy": "codex-function-names-v1",
  "PrivateContinuationPolicy": "codex-protected-private-v1"
}
```

The Run must have an explicit positive wall allowance; the approved probe uses
120000 milliseconds. There is no default wall or step ceiling. The caller's
choice accepts an **unknown decoded private-context contribution**. Strict input,
output, reasoning-token and money guarantees remain unsupported. Known/unknown
usage, effects and settlements remain the existing budget/Flow authorities.

## Source contract and private storage

The pinned [Codex response item](https://github.com/openai/codex/blob/a9896da3febcaf30e1c5d7b452fb6334b1a0bc51/codex-rs/protocol/src/models.rs)
models reasoning summary, optional content and optional encrypted content. The
official [Responses input type](https://github.com/openai/openai-python/blob/be928151372e4b62adb4a1571cda52ad759b38be/src/openai/types/responses/response_reasoning_item_param.py)
describes preserving completed reasoning items for subsequent manual-context
requests, particularly for store:false; added-item encryption may be incomplete.
This implementation captures only output_item.done material and validates the
normal completed stream before publishing it. Sir/Thrago's adapters were used as
comparison evidence, not lifecycle or permission authority.

For this policy, the adapter records the original item bytes as `ExactBody`, with
source invocation and output index, inside the existing DPAPI-protected payload.
JSON persistence carries those bytes as base64 so whitespace/string escaping is
not normalized. Private summaries/content never become public assistant text or
Tool output. Legacy `Body` serialization stays unchanged for valid old material.

## Resolution and order before HTTP

Production dispatch rejects caller-supplied private bodies for this policy.
Studio resolves the request's ordered references from prior settled responses
preceding the current selection in the same admitted Run. It validates:

- exact principal/model/protocol/policy, account and auth generation;
- current prepared-grant authority and immutable Crew options;
- original request/result/event evidence and successful native Tool-turn terminal;
- required public history and actual durable Tool-result receipts in source order;
- exact private reference sequence, source invocation and output index;
- current budget, including every unresolved usage/effect/settlement fence.

Foreign Runs, omitted/reordered references, substituted accounts and modified
source history cannot provide a different private payload. These checks read
Studio's own journals; they do not write Flow lifecycle state or release holds.

An entry claiming a source's output namespace or Call/Result invocation must be
an exact member of that source's stored output/Tool history; invented source-like
IDs are rejected, not skipped as unrelated text. The complete consumed native
mapping set must also equal the owner-held mappings, including NativeCall,
NativeItem and NativeName. Neither a caller label nor a nonempty native ID is
provenance by itself.

The pure encoder remains an encoder, not an authority service. After owner
resolution it validates the supported reasoning-item input fields and places
private items at their original output positions, before the corresponding Tool
results. It splices validated private JSON bytes verbatim into the input array.
The canonical common request still contains references; the wire digest covers
the complete actual body. Source item/Tool schemas and native IDs are preserved.
Every private item is bounded by the existing frame limit, aggregate private
input by the wire bound, and the final encoded request by 4 MiB.

The Run retains its complete prior source/Tool history under this narrow policy.
It is not a new private-history compactor, cross-Run handoff or account switch.

## Honest context and meter meaning

The ordinary empirical formula continues to measure the **final encoded
envelope**, including the opaque representation, against observed window minus
explicit local reserve. It is not a tokenizer or a measurement of decrypted
private context. For a request containing private material, evidence explicitly
records `PrivateContext: unknown` and `EstimateScope: encoded_envelope_only`.
`EstimatedInputTokens` is that local wire-envelope heuristic, not a complete
decoded-context estimate. The opaque contribution is neither zero nor an exact
ciphertext-derived token count. The opt-in explicitly accepts that a remote
context refusal may still occur.

Actual provider usage is retained only when observed in a valid terminal;
missing dimensions remain unknown. Local estimates never become charges or a
remote output/cost cap. A failed/unknown call is not released merely because
private continuation or a stream diagnostic is available.

## Compatibility and validation boundary

Without the new policy, V2 private replay remains refused. Summary-bearing output
can be retained and read privately without treating storage validity as replay
permission; the old-policy actor still parks before the second HTTP and preserves
its private references. Old V1 private-input rules remain unchanged.

The new policy's synthetic production actor and Bridge paths exercise an actual
workspace read, second HTTP, final role Artifact, original private order and two
released Flow calls with no holds. Regressions cover another account/admitted
Run, wrong scope/ref/order, changed Tool result, raw caller bodies, oversize input,
unknown budget and strict caps. This is source/fixture evidence, not a new live
call. Both earlier live unknowns remain untouched; see the T39 acceptance report.
