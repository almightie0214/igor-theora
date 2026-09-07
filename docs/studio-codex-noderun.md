# T38 production NodeRun composition

Bridge's fresh-claim executor now calls `AgentExecutor.ExecuteCodex`. Production
NodeRuns require an immutable Crew `codex-oauth-profile-v2` route and the explicit
`codex-serialized-estimate-v1` context policy, or the separately explicit
[`codex-serialized-local-reserve-v1`](studio-codex-production.md#t39-explicit-local-reserve-policy)
with a positive Crew `LocalReserveTokens`. No route falls back to the legacy
API-key executor, native auth files, another provider, or an old protocol.

## Execution and failure ownership

Studio acquires the existing durable loop and cumulative budget fence **before**
grant preparation, selection or Flow reservation. An additive `CodexComposition`
field distinguishes this lifecycle from old loop requests. A pending loop is
never rerun, including after restart. Pre-existing selections, context or HTTP
intents without a loop row also prevent new composition; absence of that row
does not authorize an upgrade. Old admission bytes and receipts remain readable.

The live owner prepares candidate grants before selection. It reserves exactly
`<Run>-inv-1` / `<Run>-inv-1-http`, composes the request from immutable Crew
material, projects protected Flow objectives/inputs and unresolved Tool effects,
and publishes the exact ContextView. A compare-and-swap binds that view's common
digest to the fenced loop. It then enters the same native turn engine used by
`ExecuteNative`, reusing the first selection/reservation without selecting again.

Later turns select and reserve separately, but retain the first account/principal
and catalog. A different account/catalog requires a newly authorized Run.
Sequential rotation counts actual account choices across Runs, excluding pinned
continuations; the immutable selection journal cursor remains unique per call.
No dispatch port rewrites the request or silently removes private references.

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

An independently exhausted step or wall allowance remains `budget_exhausted`
through this cleanup, with its `step_limit`/`time_limit` checkpoint and budget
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
exact project/revision/digest; `Profile` and requested Tools remain explicit.
The command consumes one fresh Flow claim and drains before returning. It is a
foreground bootstrap entry point, not a scheduler, account UI or model Tool.

The example explicitly publishes a `text`/`tool_call` role. Default Crew roles
require `structured_output`, which this endpoint subset does not implement.
Those requirements must not be silently removed from an existing role. The
example's two minute wall allowance is explicit operator configuration; there is
no step cap or token/monetary guarantee. Tool authority is only `workspace.read`.

For a new live admission with dotted canonical Tool names, explicitly set
`Crew.Routes[0].ToolNamePolicy` to `codex-function-names-v1`. This codec policy
keeps canonical authority and native names separate; historical empty-policy
requests remain unchanged. See [name and error evidence](studio-codex-error-evidence.md).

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

A missing provider percent may be corrected only by explicitly publishing a new
Crew command/revision with the local-reserve policy and chosen headroom (the T39
probe uses 16000). Keep the old observation unchanged. After a fully settled
no-send park, the command's optional `Resume` calls Flow's existing
`ResumeParked` before consuming `Claim`. Supply the original Project/ExpectedRun
and a new explicit resume CommandID; use a new claim CommandID for the successor.
Setup commands replay normally. This preserves the original suspended Run and
cumulative budget. An unresolved effect/hold is not eligible for this correction;
`Resume` cannot establish provider termination or replace reconciliation.

The [T39 live evidence report](design/m5-t39-live-acceptance.md) distinguishes
actual observation, no-send correction and the later unresolved HTTP result.

For an explicitly approved private-capable admission, set the separate
[`PrivateContinuationPolicy`](studio-codex-private-continuation.md) together with
local reserve and an explicit wall allowance. The runtime restores exact private
bytes from settled same-Run provenance; operators do not supply private payloads.
This policy is not permission to replay either of the existing unknown live Runs.

## As-built validation boundary

| Boundary | T38 evidence | Remaining live evidence |
| --- | --- | --- |
| Two account acquisition | Operator commands, callback, discovery/JWKS, signed synthetic token exchange, protected persistence and reopen | Human consent and actual provider acceptance |
| Catalog/selection | Authenticated synthetic observations, isolated catalogs/principals, per-Run pin and cross-Run rotation | Actual account entitlement and current catalog |
| Bridge/Flow | Fresh claim, protected task, native HTTP/read Tool/result, original reservation and durable Flow settlement | Actual provider stream and live meters |
| Capacity/stop | Shared group denies an account with free local slots; Stop drains and unknown HTTP hold survives reopen | No live termination claim from cancellation |
| Preparation/restart | Concurrent starts denied; cancellation and oversized protected context settle only Store-issued no-send proof; interrupted settlement recovers | No blind restart execution |
| Unsupported/private | Private continuation retained; unused next reservation refused without HTTP; strict output/cost requirements remain unavailable | Determine whether chosen live model fits this subset |

The Bridge integration fixtures run with `go test -tags theora_fixture
./internal/bridge`. That build tag exposes only an HTTP substitution seam on a
temporary Store; it is absent from production binaries. All account/Flow/Crew/
Studio lifecycle commands still execute, and no production DB seed is used.
The JSON example is exercised through the same `runNodeRun` command in these
fixtures. Ordinary Studio tests additionally cover old V1 receipts, refresh
winner/unknown races, context growth, authority and original-identity recovery.

Reference behavior was checked at Sir `eddc11b8c2c35313f586042d3503e9a58b71e42b`
(`src/providers/oauth-refresh.ts`) and Thrago
`78d8d064ebd34e62e99d9e6adbe1a50cb385ca11`
(`internal/provider/codex/chat_http.go`). Single-flight refresh and an explicit
synthetic transport seam inform the implementation; neither project's manager,
lifecycle or schema is adopted as Theora authority. No live login or inference
was performed for this T38 candidate.
