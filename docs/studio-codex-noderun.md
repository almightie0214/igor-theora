# Production WorkExecution composition

Bridge maps Flow's direct WorkflowRun/WorkUnit execution into Studio's
`WorkExecutionRequest`. Studio records `OriginWorkExecution` and the exact native
manifest, Crew bytes, Lane and input provenance before model effects. New executions share Flow ExecutionID; current Start/Workflow authority remains separate from immutable admission history.
A reviewer provider projection excludes private implementation context without
rewriting that original evidence.

AgentExecutor.ExecuteCodex uses the immutable Crew `codex-oauth` route and existing
token supervision. Studio computes context headroom and runs one native invocation
path. Deterministic work uses its original operation/receipt, with no placeholder
Session or AgentRun. Task progress and completion belong to Flow's registered work
and exact accepted results; there is no internal Node scheduler.

Session preparation/selection follows [WorkSession](work-session.md). Preserved
native bytes, source sealing, resource protection, accounting links and current
storage activation follow the [recovery contract](execution-recovery-contract.md).
Old origin bytes are never passed to the current admission parser as an execution
fallback. This document defines the current boundary; it does not certify a
deployment or a live provider result.

## Execution and failure ownership

Studio acquires the existing durable loop and cumulative budget fence **before**
grant preparation, selection or Studio operation creation. The `CodexComposition` phase flag distinguishes automatic preparation from the
current native port with an already prepared context. A pending loop cannot rerun effects. Only a durable account/quota wait boundary
can resume the same Run, after checking canonical effects, meters and Flow claim authority. Pre-existing selections, context or HTTP
intents without a loop row also prevent new composition; absence of that row
does not authorize a new execution.

The live owner prepares candidate grants before selection. It reserves exactly
`<Run>-inv-1` / `<Run>-inv-1-http`, composes the request from immutable Crew
material, projects protected Flow objectives/inputs and unresolved Tool effects,
and publishes the exact ContextView. A compare-and-swap binds that view's common
digest to the fenced loop. It then enters the same Agent turn engine used by
`ExecutePreparedRun`, reusing the first selection/reservation without selecting again.

Later turns resolve current candidates and reserve independently under the policy
captured at Run admission. Fixed roles stay fixed; pools remain constrained;
automatic roles use current global login accounts. Every principal/catalog change
binds a new protected ContextView from canonical dialogue and Tool receipts.
Private continuation from another account is excluded, including a later return
to an earlier account. New attempts have increasing identities and a prior
invocation reference; a replay of the same dispatch never selects another account.

HTTP and Tool execution use the existing executors and effect journals. Live
wall accounting includes preparation and Tools as well as HTTP, without charging
HTTP twice. Count-unbounded and existing unknown token/cost/effect semantics stay
in force. Budget exhaustion or a context park does not fail the whole Goal.

If preparation stops after reservation, Studio verifies the exact loop phase and
absence of HTTP intent in one transaction. It publishes a ContextRejection with
the **original** reservation. If a context was already assembled, its protected
request and measurements are retained; otherwise the refusal links the immutable
manifest without inventing a wire digest or actual credential pin. Any lost owner reservation reply is reconciled using its original command identity;
a new identity is not evidence that the old effect never started.

For an active composed loop, encoding/current-grant admission can also refuse an
unused reservation. Studio verifies the exact selection, protected request and
absence of that dispatch's intent, then stores `invocation_unavailable` with the
attempted common request. Unsupported private continuation is retained in this
view. This is distinct from a measured `context_capacity_exceeded`. An arbitrary
error, pending intent or interrupted stream never proves no-send.

Flow settlement remains separate from the Studio transaction. Until it succeeds,
the budget's pending settlement prevents a controlled handoff. Recovery uses:

```go
view, err := store.ContextHead(ctx, originalLane, originalRun)
// Check err and require view.Rejected. Never construct a receipt yourself.
err = codexExecutor.SettleContextPark(ctx, originalLane, originalRun, view.ID)
result, err := agentExecutor.CompleteContextPark(ctx, originalLane, originalRun, view.ID)
```

Preparation with no reservation does not call `SettleContextPark` and can use
`CompleteContextPark` directly. Completion restores Studio's own checkpoint and
effect history and refuses unresolved effects/settlements. Capacity refusals are
resumable only under the existing budget rules. Other configuration/private
refusals require correction and a new admission. A completed park is idempotent.

Elapsed time is telemetry and never replaces a context refusal with a budget
outcome. Failure to persist any terminal or recovered park returns `interrupted`,
with no completed output, so Flow retains the execution fence.
If the preparation checkpoint committed before terminal persistence failed,
recovery reuses only identical stored step-zero bytes. Different checkpoint
contents remain a conflict; the original row is never overwritten or deleted.

`CodexExecutor.SettleDispatch` replays old durable responses under their original
Lane/Run/selection identity and never resends HTTP. Studio's original operation
identity remains authoritative for response and usage disposition. A model attempt that did not
advance the durable progress checkpoint can be abandoned through the separate
retry disposition in [execution resume](execution-resume.md);
this abandons only the allowed local model attempt without claiming remote termination or known usage. Bridge Stop first fences admission,
cancels active work and joins settlement before shutting down Store/Flow/DB.

## Official operator path and evidence

Use the existing operator console with the intended Windows user and private data
directory, following [the acquisition procedure](studio-codex-production.md#operator-session-t44).
The human completes provider login/consent. Keep the callback console alive and
never log one-time URLs, read native credentials or seed ready state in the DB.
Account listing exposes safe opaque QuotaGroup references rather than credentials
or raw workspace identity. Configure account priority before observation and use
the currently admitted Crew route/model/effort and authenticated catalog evidence.
Changes in accounts, credentials or required capabilities need current owner
validation; they do not rewrite the original Crew snapshot.

Start the ordinary local runtime and submit work through official Flow execution control:

```powershell
powershell.exe -NoProfile -File .\scripts\start-theora.ps1
```

Bridge commits Start intent and wakes Flow. Flow selects registered ready work,
records its exact Crew assignment and current claim, and Studio executes that
assignment. Startup/query/Session preparation, account observation and late
settlement cannot authorize new effects after Stop. A parked or unknown execution
is not permission to invent a replacement claim to bypass original holds or usage.

Canonical Crew roles require text/tool_call; the tool-free Budget Conductor requires
text. Role.Output is an application JSON submission contract, not a request for
provider-native structured_output. Explicit native requirements in stored
configuration or immutable admission fail closed. Canonical dotted Tool names map
to valid native names under [the current name contract](studio-codex-error-evidence.md).

A returned Flow receipt does not by itself prove success. Verification must inspect
the accepted work result, exact Artifact/candidate binding, native terminal, durable
common/wire digests, Tool/process/Git receipt and known/unknown usage.
Missing provider percent stays missing. A settled no-send park can be resumed only
through the current Flow command and renewed admission; unknown effects require
native reconciliation first.

The current runtime restores exact private bytes from same-execution owner
provenance. Previous experiments and original unsettled-call records are
[archived T39 provenance](design/m5-t39-live-acceptance.md), not evidence for the
current candidate. Product-path validation uses the ordinary Bridge/Flow/Crew/Studio
pipeline and production adapter wire fixture. The fixture seam does not establish
live model judgment or provider confirmation.

## Execution identity and original settlement

A new Flow execution and its optional Studio admission share one globally unique
ExecutionID. One executor owns that ID; restart never transfers it to another
executor. Historical Project/Flow IDs and separate Studio IDs remain exact immutable
history. Flow admits a new attempt under the active Start, retry policy and cumulative
budget. Native work may have no Studio admission.

Capacity waiting belongs to the original live executor. Admission after waiting is
serialized with Stop before a new dispatch. The loop cursor orders records; it is
not a takeover token. Original responses and usage settle only their original
reservation and shared cumulative account, never the successor's reservation or
current WorkUnit acceptance. Committed responses and Tool receipts are consumed
without resending their effects. Unknown history is not a durable resource lock;
actual live writers retain physical ownership until child join and drain complete.

Verified provider facts append to `studio_http_responses` with a stable record identity,
sequence, kind and digest. The original response remains immutable. Usage dimensions
merge only when previously unknown; conflicting known facts are rejected. Flow
settlement uses ordered immutable actions in the existing budget projection. Each
ack matches its exact action and cannot clear a successor. Usage-only confirmation
creates no Flow action. See [common execution resume](execution-resume.md).

Late native responses/usage settle the original operation/account contribution.
An authentic result for the same current obligation may be accepted without
dispatch after Flow verifies exact source/candidate/required conditions. This
accept-only reconciliation does not lift Stop. A superseded submission remains
original evidence until a separate current owner acceptance authorizes its use.
Neither case may change the selected Session/head/prepared invocation or duplicate
an accepted checkpoint, Artifact or cumulative charge.
