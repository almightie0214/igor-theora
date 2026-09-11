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
holds or change lifecycle owners. After no-send settlement, context park recovery
preserves an independently exhausted lifetime budget (`budget_exhausted` with
`time_limit` or `step_limit`) and the same suspend checkpoint signal. Only a
non-exhausted budget terminates as `context_capacity_exceeded`. Active recovery
and terminal replay preserve the original dispatch, meter and Tool history;
unresolved usage, effects or settlement still fence completion. The regression
Final elapsed-wall accounting may select a new budget reason after an active park
has already saved its checkpoint. Before terminal persistence, Studio appends an
aligned park checkpoint through the same no-send proof and settlement fences.
The previous observation remains immutable; a crash after the aligned checkpoint
replays it without adding another observation. Step-zero preparation retains its
existing completion path and inherited work checkpoint.
Preparation refusal and reservation settlement drain with a detached context;
completion still uses the original caller. Cancellation before the first HTTP,
including during a no-dispatch settlement, leaves the execution fenced instead
of sealing an ordinary capacity/configuration park. An expired local wall with a
live caller remains eligible for a settled budget terminal.

`TestM10T07ContextParkBudgetRecovery` covers settlement failure, reopen, recovery
between checkpoint and terminal persistence, and repeated terminal recovery.
Large exact views use bounded content-addressed
storage; this is a size choice within the same format, not a versioned read path.
