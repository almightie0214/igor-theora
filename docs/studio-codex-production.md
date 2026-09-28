# T44–T46 production subset and composition contract

This implementation includes OAuth preparation, authenticated observation, exact
wire/context admission and the [T38 Bridge NodeRun composition](studio-codex-noderun.md).
Current acceptance is recorded separately from historical experiments. Existing
Flow/Crew/Studio/Maestro writers and budget/effect receipts remain authoritative.

## Single current contract

Requests use `codex-oauth` and `studio-invocation`. No version-specific internal execution,
request-byte compatibility, old schema conversion or migration is supported.
Current implementation, configuration, fixtures and documents change together;
Git records history. New schema initialization and current CAS/digest authority
remain. Existing data and unsettled effects are not reset or reclassified.
Account commands use `operator-account` (create/rename) and `account-lifecycle`
(disable/disconnect). These Kind values are persisted request bytes: reusing a
CommandID stored with the historical `-v1` Kind returns `ErrConflict`, including
after reopen. No fallback, dual read/write or conversion repairs that conflict.
Studio verifies current storage DDL without a fixed schema marker. See
[account command fixtures](../internal/studio/m10_t12_account_discriminator_test.go).

The [client contract](studio-codex-client-contract.md) records current Sir,
Thrago and official revisions. Catalog/usage reuse Thrago's
`internal/provider/codex/{chat_models,chat_http,usage,usage_parse}.go` and
`internal/providerusage/catalog.go` (managed credential access). Exact effort and
service-tier IDs additionally follow official [ModelInfo](https://github.com/openai/codex/blob/a9896da3febcaf30e1c5d7b452fb6334b1a0bc51/codex-rs/protocol/src/openai_models.rs)
and `service_tier_for_request`. SHA-256 of that source is
`2e9923d405a497441a0b264efc07de6ce21cdb108442e660a8b9fb63ca415aed`;
`protocol/src/config_types.rs` is
`96b4050a2498275ba5a11da0021bc75d5fb2fd2c50802f0930629aa7716a282a`.
Official `core/src/client_common.rs` was also read (SHA-256
`e2764adfedd90b34e6c863e2ca0d83f238cc80310a7bf0d4d2bdd9ae62abb3ed`).

Sir's current `src/compaction.ts:estimateSerializedEnvelope` and
`estimateFullEnvelopeTokens` supplied the empirical full-envelope estimator.
Its working-file SHA-256 was
`8180a6fe20e26ca02c78c71060be4f112dab87c6fd666acab0d4db3546fd8e08`.
The only local code delta versus `eddc11b8...` was `checkpointMax` 16000→32000;
the estimator is unchanged. README/design files were also dirty and were not
modified or adopted as Theora authority. Thrago's prototype
`actor_plan_policy.go:planPreparedWithinBudget` uses a 256 KiB body limit; neither
that nor Sir's estimate proves a remote output/token limit.

## Operator session (T44)

On the Windows account that will own the DPAPI-protected Studio database, run a
foreground session using an exclusive, private data directory. The command does
not open an inference route. Do not run it concurrently with Bridge/Maestro on
the same data directory; the existing exclusive lease enforces this.

```powershell
go run ./cmd/bridge --operator-console --data-dir C:\TheoraData --spawn-id 0123456789abcdef0123456789abcdef
```

Enter one JSON command per line. IDs and revisions below are placeholders to
replace with the previous response. Responses are `{Status, Result}`. The in-memory
console adapter uses the existing authenticated same-origin command handler. It
does not expose an HTTP server, print its internal bearer, or read native auth.
Keep the session open while the human completes login; EOF or Ctrl-C closes and
joins all attempts before shutting down Store/DB.

```json
{"RequestID":"create-1","Action":"create","Name":"account one"}
{"RequestID":"login-1","Action":"begin","Account":"ACCOUNT_ID","Revision":1}
{"RequestID":"status-1","Action":"status","Attempt":"ATTEMPT_ID"}
{"RequestID":"list-1","Action":"list"}
{"RequestID":"priority-1","Action":"configure","Account":"ACCOUNT_ID","Revision":2,"Priority":0}
{"RequestID":"observe-1","Action":"observe","Account":"ACCOUNT_ID"}
```

Only the first successful `begin` response contains the one-time provider URL.
The human opens it and performs provider login/consent; agents must not read or
enter credentials. Do not capture the session in a transcript or redirect the
login response to a log. Callback state/code are scrubbed from the URL by the
static callback page; status/cancel never return them. There is no remote/headless
login flow. Additional actions are `cancel`, `rename`, `disable`, `disconnect`,
and explicit `refresh` (Account plus current Revision). Reconnect uses `begin`.
A failed reconnect leaves the old grant intact; a successful explicit reconnect
enables the account with a new generation. Configuration does not authenticate.

Create the second account with another `create` and `begin`; select the intended
provider account in the human login UI. Stable local ID and opaque verified
workspace/principal are returned by `list`. Different subjects sharing a verified
workspace retain one quota group. No secret, token, or raw provider identity is
returned by account listing. Observation outputs include safe opaque binding IDs.

## Observation and exact route (T45)

`Store.ObserveCodex(ctx, account)` prepares the grant, then GETs only
`https://chatgpt.com/backend-api/codex/models?client_version=0.153.4` and
`https://chatgpt.com/backend-api/wham/usage`. Each response is bounded at 1 MiB;
the pair is bounded in time and stored atomically. Source, time, profile, provider,
auth, endpoint, principal, account, generation, credential and configuration
revision are retained. A rotation/configuration/disable race rejects the entire
pair. Quota is an observation only: it cannot settle an operation or mint execution authority.

Model aliases have empty Snapshot. Explicit context window, max window, effective
input percentage, auto-compaction threshold, default effort/tier, tool mode and
input modalities are preserved. Missing metadata stays missing; no reference
default effort, 95% input percentage or context window is copied. Standard/default
wire omission is selected with empty `Tier`; `default` is rejected as an explicit
wire value, and UI `fast` is never silently mapped to `priority`.

New Crew `RoleRoutePreference` fields are `Protocol`, `Effort`, `Tier`,
and `CatalogRevisions` keyed by every approved/fixed AccountID.
Set Protocol to `codex-oauth`. Studio derives context headroom from the pinned model observation. Account pool/fixed-account and rotation policy
remain existing Crew authority. Role, Profile and route requirements are merged;
none is dropped. A new Crew revision is required after catalog expiry/refresh or
changing route requirements. Current observations expire after fifteen minutes.

Selection pins catalog revision and options in its immutable receipt; account
model aliases are admitted from the authenticated catalog, not static API-key
`ResolveModel`. Supported capabilities are text and native function Tool calls,
intersected with Theora's implemented schemas and Crew authority. Source-observed
ordinary text/function support is narrowed by explicit input-modality metadata.
`tool_mode` is retained as Codex client exposure metadata and does not restrict
Theora's existing native function path. Non-text-only models are excluded.
Images, audio, parallel calls, server-enforced
structured output and other unsupported requirements are rejected.

`ComposeCodexRequest` constructs common request scope/options from the immutable
Crew/selection material and accepts only portable content, instructions, additional
requirements and budget. It does not override an already formed request. Encoding
retains `reasoning.effort`, exact nonempty `service_tier`, and
`parallel_tool_calls:false`; common and body digests remain distinct. Final intent
rechecks selected options, catalog, current binding and context before HTTP.

## Explicit estimated admission (T46 design change)

There is no alternate strict or opt-in policy path. Remote hard output/reasoning/token caps and actual
monetary caps remain unavailable. Stream close never proves remote termination,
and unknown meters/effects/settlement holds survive. Step counts are telemetry;
there is no step ceiling in configuration, admission or execution.

The current contract uses one empirical full-envelope estimator. It measures
final escaped JSON, including Tool schemas and results, using the larger of
ceil(bytes/3) and ceil(Unicode runes/2), plus 256 + 32*(content items + tools + 1).
For OpenAI's Codex protocol, admission selects the observed `max_context_window`
when present, otherwise `context_window`. The former is the catalog's permitted
configuration-override ceiling; this adapter always chooses that ceiling rather
than the default window. The original observation retains both fields. Missing,
invalid or inconsistent metadata (default above maximum) is rejected. This is a
Codex-specific policy, not a shared rule for other providers' model catalogs.
Admission compares this estimate against the selected model window minus system
headroom: min(ceil(window/8), 16000). Equality fits. This scales down for small
models and retains the established 16000 allowance for windows of 128000 and
above. The one-eighth share is a local uncertainty/headroom policy, not a
provider guarantee or a remote output limit. See [context policy](context-and-compaction.md#system-context-headroom).
Effective input percent remains observed metadata and is never fabricated or required.

Private continuation is part of the [current contract](studio-codex-private-continuation.md).
Its decoded context contribution remains unknown. A wall allowance is optional;
any explicitly configured allowance is still enforced. Strict input/output/reasoning-token and money guarantees
are still unavailable; no option is dropped to make a request admissible.

### Invocation recovery capability

The production Codex adapter explicitly reports no response lookup, remote
cancellation, or remote termination-check operation. Studio therefore does not
poll an unsupported API or infer remote exactly-once behavior. It supports
append-only late original responses, trusted late provider usage receipts, and
local abandonment of an unfinished model-only attempt. Local abandonment releases
only Studio's local operation intent; it does not prove remote termination, no dispatch,
or zero usage.

Worker retries require the original invocation to lack both an `ended` result and
its durable progress checkpoint. Token-supervision retries instead require the
frozen assessment to lack an accepted assessment. Both keep their original meter
and use the same invocation journal and settlement command path. A strict token or
cost cap, unsupported recovery capability, or provider-managed mutation possibility
records a durable wait reason and next action rather than sending a replacement.
Late response or usage evidence remains attached to the original invocation and
cannot consume Tools, replace a continuation head, or mint execution authority.

An HTTP 401 is not a response-format error. After such a token-supervision attempt,
Studio does not create a correction invocation while the selected account remains
active and auth-ready with the same credential revision; it waits with
`account_authentication_required`. Disabling or disconnecting that account, or changing
its credential revision, permits the frozen assessment to resume in a new
invocation and select an eligible account.

`ComposeInvocationContext` projects protected task objectives/input/authority and
unresolved Tool effects before the loop. Overflow parks without dropping them;
resume requires a smaller changed view with fixed scope and output policy. The current contract
dispatch requires the current ready `ContextView`. It compares the protected
initial instructions/options/content prefix and permits only appended loop
history, then measures that exact new wire again. The dispatch port must pass
the loop request unchanged; `ExecutePreparedRun` still compares durable request identity.

### Rejection during an already running Agent loop

If appended, settled Tool history exceeds either the model estimate or the 4 MiB
encoded-wire bound, Studio atomically stores a new parked ContextView containing the exact attempted common request, encoded
digest/measurement, previous view and a ContextRejection no-send receipt. It does
not create another HTTP intent or increment invocation consumption. The pending
Studio operation is recorded in the lifetime budget before releasing the Store
transaction. CodexExecutor then settles only that recorded no-send evidence.

On encoder-size rejection the pure encoder returns the computed body and digests
alongside its capacity error for rejection evidence only. The executor never sends
those oversized bytes: it still performs Store route/grant/operation/context
checks and records the no-send receipt. The 4 MiB wire bound remains unchanged.
A bare capacity error without this actual encoding result is not sufficient.

A large rejected common request can itself exceed the 4 MiB view-metadata bound.
For such capacity-parked views, Studio stores the exact JSON in immutable 1 MiB
chunks scoped by Run and content digest, with an InvocationRef in the view.
ContextView/ContextHead transparently restore it and verify chunk ordering, byte
length, payload hash, and canonical common-request digest. Missing, corrupt or
foreign payload references fail closed. This is lossless evidence storage, not
context trimming, token estimation, or a Tool/Agent-step cap. Ordinary ready and
small current views remain inline under the same metadata bound.

Only this Store-issued rejection proof can produce the Agent loop's durable
context_capacity_exceeded outcome. An arbitrary dispatch-port error is not a
no-send proof. All prior HTTP/Tool effects, pending intents, required meters and
settlements must be resolved before publishing a resumable budget handoff. The
suspension checkpoint refers to the rejected view. Context resume compares the
smaller candidate to that rejected growth, retains protected material, and rejects
unchanged history. A terminal Run cannot issue new HTTP intents; execution resumes
in a newly authorized Run while retaining the cumulative lifetime budget.

If settlement or process completion is interrupted, ContextHead exposes the
immutable rejection through the existing Lane/Run fence. Replay
CodexExecutor.SettleContextPark using the original receipt, then invoke
AgentExecutor.CompleteContextPark. The latter restores actual dispatch/Tool
history and checkpoint from Studio, requires the original native request binding,
and refuses unresolved effects/settlements. It never accepts a caller-written
loop result or retries HTTP. A previously completed controlled park is idempotent.

An account-local refresh_unknown during initial approved-pool enumeration now
excludes that member while retaining its durable claim. Other healthy approved
members may be selected in either pool order. A fixed unavailable account remains
unavailable; storage and genuine route/authority errors are not swallowed. Shared
Current Studio auth/catalog/quota evidence and the Flow claim guard remain the final selection gates.

## T38 consumption and remaining human evidence

Prepare candidate grants before `SelectCall`. Observe current provider quota and
catalog before selection; do not create a matching Flow call-capacity command.
Publish the explicit Crew route with the collected account catalogs. Then use
`SelectCall` → `ComposeCodexRequest` → `ComposeInvocationContext` (require ready)
before `ExecutePreparedRun`. The bootstrap selection must use the loop's deterministic
first invocation ID `<AgentRunID>-inv-1`. `ComposeCodexRequest` rejects a different
initial ID. The first dispatch reuses that exact selection and its dispatch ID;
calling `SelectCall` again must use the identical command so Flow replays the
original reservation rather than reserving a second slot. Subsequent invocations
select/reserve normally. If pre-loop context composition parks, T38 must settle
that unused bootstrap reservation as a proven pre-dispatch refusal.
Its dispatch port selects/reserves each invocation,
passes the same request to `CodexExecutor.Dispatch`, sets `ContextView` to the
admitted view ID, and supplies only durable native mappings/private material.
No port may add protected content or private references after receiving the loop
request. If a new catalog/account/policy is needed, admit a new authorized Run.

T38 now connects actual Bridge NodeRun composition, stop/drain and original-identity
receipt handling through the existing Flow lifecycle. T39 owns the human login, restart, live catalog,
direct-HTTP/Tool/settlement evidence and any live incompatibility assessment.
No OAuth, quota, catalog or inference call in this candidate's tests used real
credentials. All login/token/observation/inference fixtures are synthetic/local.

## Structure review notes

The fresh gate reports no hard violations. Context projection/encoding and its
atomic Store publication are separate responsibilities; capacity policy remains
a separate decision boundary.
`activateVerifiedGrant` (61 logical lines) retains one atomic activation/CAS and
credential persistence operation. These two touched functions exceed the soft
60-line target; neither introduces a second lifecycle writer or crosses a hard
budget. No new production exception is requested.

The added pool regression (66 logical lines; nested scenario 62) keeps one
continuous two-order selection/reopen/fixed-account/shared-quota scenario.
It crosses only the test soft target; the hard function budgets remain satisfied.
