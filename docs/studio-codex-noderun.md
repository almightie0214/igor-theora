# T38 production NodeRun composition

Bridge calls AgentExecutor.ExecuteCodex with an immutable Crew `codex-oauth`
route and an explicit positive wall budget. Context headroom is computed by Studio.
The current runtime has one native invocation path. The old text Tool loop and
API-key HTTP executor have been removed.

## Execution and failure ownership

Studio acquires the existing durable loop and cumulative budget fence **before**
grant preparation, selection or Flow reservation. The `CodexComposition` phase flag distinguishes automatic preparation from the
current native port with an already prepared context. A pending loop cannot rerun effects. Only a durable account/quota wait boundary
can resume the same Run, after checking canonical effects, meters and Flow claim authority. Pre-existing selections, context or HTTP
intents without a loop row also prevent new composition; absence of that row
does not authorize a new execution.

The live owner prepares candidate grants before selection. It reserves exactly
`<Run>-inv-1` / `<Run>-inv-1-http`, composes the request from immutable Crew
material, projects protected Flow objectives/inputs and unresolved Tool effects,
and publishes the exact ContextView. A compare-and-swap binds that view's common
digest to the fenced loop. It then enters the same native turn engine used by
`ExecuteNative`, reusing the first selection/reservation without selecting again.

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
manifest without inventing a wire digest or actual credential pin. A lost Flow
reservation reply is reconciled using only its original command identity.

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

An independently exhausted wall allowance remains `budget_exhausted`
through this cleanup, with its `time_limit` checkpoint and budget
resumability. The context refusal still records why no wire was dispatched; it
does not replace the budget outcome. Recovery returns the same saved budget
result. Failure to persist any terminal or recovered park instead returns
`interrupted`, with no completed output, so Flow retains the execution fence.
If the preparation checkpoint committed before terminal persistence failed,
recovery reuses only identical stored step-zero bytes. Different checkpoint
contents remain a conflict; the original row is never overwritten or deleted.

`CodexExecutor.SettleDispatch` replays old durable responses under their original
Lane/Run/selection identity and never resends HTTP. Flow's `ReconcileCall` remains
the authority for a proven later resolution of a quarantined call. No automatic
reconciliation invents remote termination. Bridge Stop first fences admission,
cancels active work and joins settlement before shutting down Store/Flow/DB.

## Foreground command and T39 procedure

The existing operator console handles account commands. `list` now also exposes
the safe opaque `QuotaGroup` needed by Flow route configuration. It does not
expose raw workspace identity, tokens or credentials.

1. Run the operator console using the intended Windows user and private data
   directory, as described in [the acquisition procedure](studio-codex-production.md#operator-session-t44).
2. Use `create` and `begin` for each account. The **human** opens each one-time URL
   and completes provider login/consent. Keep the console alive for its callback.
   Never log those URLs, read native auth, or seed ready state in the DB.
3. Set each account's concurrency with `configure` **before** `observe`. For the
   example below use concurrency 1. Collect account IDs, `QuotaGroup` from `list`,
   catalog revisions, a model available to both accounts and an explicitly
   supported effort. Close the operator console before the NodeRun command.
4. Copy [the exact configuration example](examples/codex-noderun.json) to a private
   local file. Replace every uppercase placeholder using those observations,
   and replace `C:\TheoraProbe` with an authorized workspace containing file `x`.
   Use the same group string for accounts sharing the verified workspace. Catalogs
   expire after fifteen minutes; repeat observation and publish a **new** Crew
   command/revision if they expired or account configuration/credentials changed.
5. Run the normal production binary (without the fixture build tag):

```powershell
go build -o .\bridge.exe ./cmd/bridge
.\bridge.exe --data-dir C:\TheoraData --spawn-id 0123456789abcdef0123456789abcdef --node-run-config C:\TheoraProbe\noderun.json
```

`RunNodeRun` / `RunNodeRunFile` are the corresponding in-process Bridge APIs.
The optional `Rotation`, `CallRoutes`, `Crew`, and `Graph` fields invoke their
owners' normal commands. A supplied Crew publish result fills the binding's
exact project/revision/digest; `Agent` and requested Tools remain explicit.
The command consumes one fresh Flow claim and drains before returning. It is a
foreground bootstrap entry point, not a scheduler, account UI or model Tool.

Canonical Crew roles require `text`/`tool_call` (the tool-free budget conductor requires
`text`). Role.Output is a strict application JSON submission contract; it does not
request provider-native `structured_output`. Explicit native requirements in stored
configuration or immutable admission still fail closed and are not downgraded. The
example's two minute wall allowance is explicit operator configuration; there is
no step cap or token/monetary guarantee. Tool authority is only `workspace.read`.

Canonical dotted Tool names always map to valid native names under the current
contract. See [name and error evidence](studio-codex-error-evidence.md).

The example publishes two independent probe tasks. After the first succeeds,
change only `Claim.CommandID` to `probe-claim-2` and run the same configuration
again. Setup commands replay their immutable receipts and Flow chooses the next
fresh NodeRun. Reusing the first claim ID cannot send another request. A parked or
unknown Run is not permission to issue a replacement claim or change identities
to bypass its lifetime budget/holds.

An exit code of zero means a Flow receipt was returned, not necessarily success.
T39 must inspect its result Artifact and Studio's durable common/wire digests,
native terminal, Tool receipt, known/unknown meters and Flow call settlement.
Private output or unavailable live context/model metadata may produce a truthful
park. Record that incompatibility rather than reporting live PASS.

The local reserve is computed by Studio from the pinned model window. Missing provider percent
stays missing and does not select another execution policy. After a fully settled
no-send park, the optional Resume command uses Flow.ResumeParked and a new claim
identity; it cannot authorize replay of an unknown effect or replace reconciliation.

The current runtime restores exact private bytes from same-Run owner provenance
without a policy flag. The [current acceptance record](design/m5-t39-live-acceptance.md)
separates current-source validation from original-source experiment archives and
the operating record of unsettled external calls.

The Bridge fixtures run with `go test -tags theora_fixture ./internal/bridge`.
The fixture-only HTTP seam still runs normal account, Crew, Studio, Tool, Flow,
Artifact and settlement owners. Current tests cover compact private terminals,
two-turn read/final submission, shared capacity, grant refresh, cancellation,
unknown holds, preparation/restart and exact no-send recovery. Fixtures do not
establish a live provider result.

## Waiting-owner transfer and settled failure history

Each executor carries its own Flow claim through every new selection. A current
owner lookup validates that fixed claim and never replaces it. Wait acquisition
records the owner with the snapshot; an executing snapshot may be recovered after
an authenticated new runtime epoch under the host's exclusive data-directory
lease. Committed responses are read without HTTP retransmission, existing Tool
receipts are consumed idempotently, and pending effects block further sends.
A terminal loop is only replayed as its original immutable result.

Verified provider facts append to `studio_http_responses` with a stable record identity,
sequence, kind and digest. The original response remains immutable. Usage dimensions
merge only when previously unknown; conflicting known facts are rejected. Flow
settlement uses ordered immutable actions in the existing budget projection. Each
ack matches its exact action and cannot clear a successor. Usage-only confirmation
creates no Flow action. See [common execution resume](execution-resume.md).
