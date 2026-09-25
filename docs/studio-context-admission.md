# Current context admission

ComposeInvocationContext is the single runtime context path. It projects exact
Flow objectives/inputs, Crew role and Tool authority, checkpoint/remaining work
and durable effect/source evidence into the current common invocation. Protected
external data remains user-role content, never system instruction authority.
`composeProtected` separates the Flow input projection from the admission's
instruction-bearing contracts before `projectProtectedInvocation` builds the
native request. Each input's bounded excerpt, binding, digest, sources, size and
same-Run `source.read` exact-open reference travel together as protected user
content. Goal and Task objectives retain their exact multiline text in the
admitted work contract; input text cannot acquire that authority. Resume rebuilds
this user projection from durable admission rather than retireable history.

Coverage: `TestFlowInputProtectedUserWireOnResume` checks the actual encoded
Codex instructions/input roles on initial composition and a smaller resume after
reopen, including multiline objectives/input and exact input recovery. The
`assertContextSource` helper in `internal/studio/context_test.go` has no current
call sites: it describes Tool-source receipt bounds and foreign-Lane checks, not
Flow-input wire-role coverage. Input exact-open authority and foreign Run/Lane
rejection remain covered by `TestTaskMaterialExactOpenAndImmutableReopen`.

The [Codex production contract](studio-codex-production.md) defines the final-wire
estimate and system-computed local reserve. The old Chat serialized-byte/output-reserve
admission and parallel ComposeContext request path have been removed.

The current context head is immutable. A resume must name that head and retain
scope, protected work and options while reducing encoded bytes. Same-size,
unchanged, stale-ancestor or foreign requests fail. Unknown effects remain parked
and retain their source/receipt identities. Context decisions do not release Flow
holds or change lifecycle owners. After no-send settlement, context capacity
recovery terminates as `context_capacity_exceeded` with its own suspend checkpoint.
Elapsed accounting never changes that decision or appends a replacement reason.
Active recovery and terminal replay preserve the original dispatch, meter and
Tool history; unresolved usage, effects or settlement still fence completion.
Step-zero preparation retains its inherited work checkpoint.

Every new first or follow-up Model Invocation may add a Studio-owned retrieval
region after protected context composition. Its items are canonically quoted
user-role evidence, never instructions, Tool definitions, approvals or verdicts.
Studio selects only currently authorized Project-readable projections, removes
the prior retrieval region before a follow-up, and reauthorizes every exact
source revision, projection digest and range in the same transaction that
creates the durable HTTP intent. A revoke installed before that intent causes
no send; once the intent exists, recovery replays its stored exact request and
does not query the current index again.
Preparation refusal and reservation settlement drain with a detached context;
completion still uses the original caller. Cancellation before the first HTTP,
including during a no-dispatch settlement, leaves the execution fenced instead
of sealing an ordinary capacity/configuration park. An expired local wall with a
live caller remains eligible for a settled budget terminal.

`TestM10T07ContextParkBudgetRecovery` covers settlement failure, reopen, recovery
between checkpoint and terminal persistence, and repeated terminal recovery.
Large exact views use bounded content-addressed
storage; this is a size choice within the same format, not a versioned read path.
