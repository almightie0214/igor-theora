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

The current context head is immutable. `context.update` names an explicit
`expected_state_revision` and applies bounded ID-keyed decision/question deltas;
omitted entries remain unchanged. Accepted decisions, observed candidate state,
target-specific verification, unverified limits, remaining work and pending input
stay distinct. Each accepted delta issues a new revision independently of the
state digest and Context View head. A malformed or stale delta changes neither
state nor head and executes no Tool effect.

Studio rebuilds a non-authoritative Work Trail from current owner state, durable
receipts and the sealed #371 handoff. Claims retain same-submission unverified,
partial and omitted metadata. Trail and #409 retrieval are replaced for each new
invocation rather than accumulated into history; authorized `source.read` reopens
the exact public source range.

A new send measures the final portable envelope. Automatic Paging is enabled only
when admitted catalog high-water evidence is token/final-envelope comparable;
low-water reuses the existing one-eighth-capped-at-16k headroom. Paging removes
only an oldest completed causal prefix, preserves current state/pins/pending input,
the newest completed group and unresolved effects, and atomically publishes the
archive, successor View, generation and head after CAS rechecks. No shrink,
high-water still exceeded, hard-admission failure or an identical no-progress
attempt parks without a send or generation increment.

Initial, follow-up, restart/resume and new-invocation sends use this same path.
After a settled no-send refusal a fresh selection gets a fresh Studio operation identity
identity while the logical invocation evidence remains linked. An already
committed dispatch replays the exact stored request without recomposition. Response
consumption and final submission sealing reject a stale accepted-state revision,
Paging generation or Context head; the received bytes remain evidence and no Tool
effect is replayed. Unknown effects remain parked and retain their source/receipt
identities. Context decisions do not release Flow resource/effect fences or change lifecycle owners.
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

The product-path fixture covers repeated Implementer Paging, exact semantic
handoff finalization and a separate Reviewer that reads the candidate and task
source without inheriting Implementer H. It is a scripted NodeRun/provider fixture;
live provider behavior and user-facing Room dispatch remain unverified, and the
latter belongs to #10/C3.
