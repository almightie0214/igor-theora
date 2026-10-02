# Current Codex codec

Studio accepts provider `openai`, protocol `codex-oauth` and common format
`studio-invocation`. There is one encoder/decoder contract. Model/catalog IDs
remain external facts.

`EncodeCodexInvocation` is pure encoding. Crew fixes the observed model, effort,
tier and Tool authority. Studio computes context headroom from the observed window. Studio authorizes those values,
catalog/grant freshness, protected context and budget before durable intent.
Native function names always map canonical names such as `workspace.read` to
`workspace_read`. Collisions, missing/foreign mappings and changed public history
fail before Tool execution or subsequent HTTP.

The SSE parser accepts arbitrary byte and UTF-8 splits, emits each complete frame
to one `codexDecodeState`, and does not retain a raw frame array. Its limits are
4 MiB per stream, 256 KiB per frame and 8192 events. Initialization validates the
request once; complete-frame apply validates response identity,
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

Each successfully applied complete frame is then passed through Studio's
deny-by-default public projection. Its DTO contains only constituent/invocation
identity, sequence, stable target (`dispatch`, `item`, `call`, `record`), kind and
the kind-specific `text`, `name` or `status` field. Raw wire, request/history
instructions, credentials, private continuation, reasoning, token-assessment body,
Tool arguments/output/error, diagnostics and unrecognized structured fields are
never copied. Only an assistant message explicitly marked `phase: commentary` is public.
The provider [message phase](https://developers.openai.com/api/reference/resources/beta/subresources/responses/methods/compact) distinguishes commentary from final_answer; phase is preserved in canonical history and replay. Unclassified text, final_answer and reasoning remain private regardless of later tools. Completed commentary publishes once even without a tool. Full-item validation and server credential removal precede publication, so partial deltas cannot expose split credentials. Snapshot fallback uses the same explicit phase and never invents historical purpose. Public commentary carries `text_source: assistant_commentary`; the server suppresses text from historical unclassified observation rows at the shared public projection boundary, without rewriting the stored row, digest or replay identity.

Interactive tool details use `QueryRunToolPublic` and `/api/run/tool/query`, with exact Project/Goal/Task/WorkExecution/AgentRun/dispatch/call checks. The DTO contains identities, tool/status and bounded server-projected display fields. Arbitrary argv, permission request bodies, private context and raw diagnostic objects are excluded. Tool output is display-only, with protected/credential-bearing lines removed before truncation. The browser never falls back to raw `/api/run/log/query` diagnostics.

The first public observation and every item/terminal/error boundary flush
immediately. Consecutive text deltas use the current benchmarkable batching defaults
of 50 ms and 32 KiB; measured timing or throughput is a baseline, not a merge
threshold. The 1 MiB observation-row cap and configured subscriber byte limit are
safety caps against unbounded retention. Studio stores the ordered batch and its
evidence atomically, then enqueues it to bounded subscribers after commit and before
releasing the Store writer. A subscriber overflow affects only that subscriber and
requires durable catch-up. Apply, mirror,
EOF, cancel or persistence failure preserves an already committed public prefix but
does not create canonical response evidence, authorize a Tool, or prove completion.
Only EOF finalization assembles the canonical invocation and validates native call
mappings.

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

Focused regressions cover fragmentation/corruption, compact terminals, the full
status-presence matrix, public contradictions, exact private bytes, native names,
context growth, public projection and pre-EOF publication. Synthetic tests are not
a live provider result.
