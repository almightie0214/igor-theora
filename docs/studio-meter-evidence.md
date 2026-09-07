# Current meter evidence

Studio records actual usage in InvocationMeterReceipt, keyed by invocation and
exact provider/principal/model/protocol scope. Input, output, cache and reasoning
measures retain units, source and inclusion semantics. Missing dimensions remain
unknown. Local context estimates and opaque ciphertext are not measured usage.

Codex has no verified remote hard token/cost contract in this subset. Such limits
fail admission instead of being removed, clamped or reinterpreted. The explicit
wall allowance bounds execution; count-unbounded remains the default.

External pricing observations are separate pinned source facts. A standard-tier
API tariff does not establish OAuth subscription cost or a Codex spending bound.
The removed ChatUsage adapter, Chat budget meter and API-key transport do not
provide an alternate execution or accounting path.

A successor requires complete current invocation-meter lineage and original
checkpoint identity, plus settled effects/usage/Flow receipts. No missing field
is repaired from an old format, and new approval never erases consumption or
uncertainty. See [budget authority](agent-run-budget.md) and the
[current runtime contract](studio-codex-production.md). Historical observations
remain in Git at 578f89498821c4eccbc811f5470283cc5706ef24.
