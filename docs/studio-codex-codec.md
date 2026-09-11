# Current Codex codec

Studio accepts provider `openai`, protocol `codex-oauth` and common format
`studio-invocation`. There is one encoder/decoder contract. Retired protocol IDs
are rejected even by a local transport fixture; no old encoder, decoder or
request-byte compatibility path exists. Model/catalog IDs remain external facts.

`EncodeCodexInvocation` is pure encoding. Crew fixes the observed model, effort,
tier and Tool authority. Studio computes context headroom from the observed window. Studio authorizes those values,
catalog/grant freshness, protected context and budget before durable intent.
Native function names always map canonical names such as `workspace.read` to
`workspace_read`. Collisions, missing/foreign mappings and changed public history
fail before Tool execution or subsequent HTTP.

The SSE parser accepts arbitrary fragments and bounded metadata. Its limits are
4 MiB per stream, 256 KiB per frame and 8192 events. It validates response identity,
sequential item add/delta/done order, text/argument mirrors and native identities.
Named metadata and reasoning-summary events are auxiliary; they do not authorize
Tools, extend a finished stream or supply terminal evidence. Unknown semantic
events, malformed/duplicate JSON and truncated frames remain errors. Consumed
JSON field names are case-sensitive: case-folded aliases (including collisions
with the canonical spelling) are rejected before event application. Unknown
provider metadata remains opaque. Raw terminal arrays must parse and match their
typed lengths before indexing, so malformed mirrors cannot panic or bypass checks.
Message roles at item add, item done and duplicate completed output may be omitted
or null (unreported), or explicitly `assistant`. Any other explicit role, including
an empty string, is rejected rather than normalized into common assistant content.
Role presence need not match across boundaries; each reported role must be valid.

## Terminal presence and duplicate output

The current official Codex consumer's [ResponseCompleted](https://github.com/openai/codex/blob/a9896da3febcaf30e1c5d7b452fb6334b1a0bc51/codex-rs/codex-api/src/sse/responses.rs)
requires the response ID and consumes usage separately from output_item.done.
Its [ResponseItem](https://github.com/openai/codex/blob/a9896da3febcaf30e1c5d7b452fb6334b1a0bc51/codex-rs/protocol/src/models.rs)
does not consume duplicate message/function status as authority. Theora uses
this consumer contract for terminal metadata, rather than requiring every field
of the general Responses SDK output model in the duplicate aggregate.

For response.completed, missing/null status is unreported; a supplied status must
be completed. Missing/null/empty aggregate output is accepted only after every
streamed item is done. If aggregate items are provided, their count, type, IDs,
public text and native call/name/arguments must match the validated done stream.
Repeated message/function status may be absent/null; a supplied contradictory
status fails. Private duplicate reasoning summaries/ciphertext never replace the
original done bytes. Open items and explicit public contradictions cannot become
successful terminals. Failed/incomplete events retain their own strict status
and failure meaning. EOF, [DONE], HTTP 200 and text deltas prove no completion.

Terminal diagnostics distinguish ID, status, output and usage failures. They keep
fixed field labels, indices, missing/null/present state, byte sizes and hashes;
they never retain field values, messages, arguments, private payloads or headers.
Missing meter dimensions remain unknown. The [private continuation contract](studio-codex-private-continuation.md)
defines source ownership and replay; [error evidence](studio-codex-error-evidence.md)
defines bounded transport diagnostics.

Current regressions cover fragmentation/corruption, compact terminals, the full
status-presence matrix, public contradictions, exact private bytes, native names,
context growth and successful two-turn actor/Bridge execution. Synthetic tests
are not a live provider result. No raw failed live frame was available to prove
which terminal predicate failed under the superseded implementation.
