# Current Codex error evidence

HTTP status alone proves neither provider termination nor absence of effects.
Non-200 responses retain a bounded diagnostic: safe allowlisted type/code/param,
read state, prefix length and SHA-256. Raw messages, headers, identity and bodies
are not recorded. Truncation/read failure remains explicit.

HTTP 200 stream failures retain phase/category/reason, allowlisted event/item
kinds, frame index, frame/prefix hashes, observed bytes and EOF. A read returning
bytes plus EOF preserves both observations even if the parser rejects the bytes.
No diagnostic field creates semantic events, usage, Tools or a successful terminal.

The current terminal diagnostic adds fixed mismatch field names and output/part
indices. Expected/actual observations contain only missing/null/present state,
byte count and SHA-256. It distinguishes response ID, terminal status, duplicate
output and usage contradictions without retaining sensitive field values.

The [codec contract](studio-codex-codec.md) describes compact terminals and optional
metadata. [Private continuation](studio-codex-private-continuation.md) always uses
the original completed-item bytes and owner-verified history. Native Tool names
always map canonical authority to provider-valid names; there is no legacy-name
or policy-selection path.

On failed/unknown receipt, Studio records evidence and invokes normal Flow
settlement. Flow retains unknown call/resource holds. No retry, hold release or
budget refund is inferred from diagnostics. Historical failures are linked to
their original source/evidence, rather than replayed as current acceptance results.
