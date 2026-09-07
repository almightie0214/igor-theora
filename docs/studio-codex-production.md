# T44–T46 production subset and composition contract

This implementation includes OAuth preparation, authenticated observation, exact
wire/context admission and the [T38 Bridge NodeRun composition](studio-codex-noderun.md).
It does not claim T39 live acceptance. The original AR errors/salvage/queue are unchanged. Existing
Flow/Crew/Studio/Maestro writers and budget/effect receipts remain authoritative.

## Version and source evidence

New requests explicitly use `codex-oauth-profile-v2`. The V1 profile constants,
fixture and old canonical receipt fields remain unchanged; additive common/Crew
fields use `omitempty`. V1 encoding/readback/settlement remains supported, but the
production executor refuses new V1 sends. An old pending/running request cannot
become V2 by changing its fields or reusing its invocation identity.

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
{"RequestID":"login-1","Action":"begin","Account":"ACCOUNT_ID"}
{"RequestID":"status-1","Action":"status","Attempt":"ATTEMPT_ID"}
{"RequestID":"list-1","Action":"list"}
{"RequestID":"capacity-1","Action":"configure","Account":"ACCOUNT_ID","Revision":2,"Concurrency":2}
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
`https://chatgpt.com/backend-api/codex/models?client_version=0.146.0` and
`https://chatgpt.com/backend-api/wham/usage`. Each response is bounded at 1 MiB;
the pair is bounded in time and stored atomically. Source, time, profile, provider,
auth, endpoint, principal, account, generation, credential and configuration
revision are retained. A rotation/configuration/disable race rejects the entire
pair. Quota is an observation only: it cannot release Flow holds or mint capacity.

Model aliases have empty Snapshot. Explicit context window, max window, effective
input percentage, auto-compaction threshold, default effort/tier, tool mode and
input modalities are preserved. Missing metadata stays missing; no reference
default effort, 95% input percentage or context window is copied. Standard/default
wire omission is selected with empty `Tier`; `default` is rejected as an explicit
wire value, and UI `fast` is never silently mapped to `priority`.

New Crew `RoleRoutePreference` fields are `Protocol`, `Effort`, `Tier`,
`ContextPolicy`, and `CatalogRevisions` keyed by every approved/fixed AccountID.
For this subset set Protocol to `codex-oauth-profile-v2` and ContextPolicy to
`codex-serialized-estimate-v1`. Account pool/fixed-account and rotation policy
remain existing Crew authority. Role, Profile and route requirements are merged;
none is dropped. A new Crew revision is required after catalog expiry/refresh or
changing the selected policy. Current observations expire after fifteen minutes.

Selection pins catalog revision and options in its immutable receipt; account
model aliases are admitted from the authenticated catalog, not static API-key
`ResolveModel`. Supported capabilities are text and native function Tool calls,
intersected with Theora's implemented schemas and Crew authority. Source-observed
ordinary text/function support is narrowed by explicit input-modality/tool-mode
metadata. `code_mode_only`, unknown tool modes and non-text-only models cannot
gain unsupported native capability. Images, audio, parallel calls, server-enforced
structured output and other unsupported requirements are rejected.

`ComposeCodexRequest` constructs common request scope/options from the immutable
Crew/selection material and accepts only portable content, instructions, additional
requirements and budget. It does not override an already formed request. Encoding
retains `reasoning.effort`, exact nonempty `service_tier`, and
`parallel_tool_calls:false`; common and body digests remain distinct. Final intent
rechecks selected options, catalog, current binding and context before HTTP.

## Explicit estimated admission (T46 design change)

Strict requests are unchanged. Remote hard output/reasoning/token caps and actual
monetary caps remain unavailable. Stream close never proves remote termination,
and unknown meters/effects/settlement holds survive. Unset max_steps remains
count-unbounded; none of the local capacity values below is a step ceiling.

The new opt-in policy accepts an **empirical local input estimate**, not a promise
that every accepted request fits remotely. It is appropriate only when no hard
token/cost guarantee is requested. The endpoint may reject an estimated fit;
normal failure/unknown settlement applies. Old routes with no policy do not
automatically opt in. This explicit policy choice is pinned in Crew and the
common request and is part of the independent review scope.

The deterministic algorithm measures the final encoded UTF-8 JSON, including
escaping, Tool schemas, full Tool result framing, instructions and portable
history: `max(ceil(UTF8 bytes/3), ceil(Unicode code points/2))`, plus a local
framing allowance of `256 + 32*(content items + Tool definitions + 1)` estimated
tokens. These are policy constants, not a provider tokenizer. It does not equate
`len(body)` with tokens. The observed model's `context_window`, or its explicitly
reported `max_context_window` fallback, and explicitly reported effective input
percentage give the usable input threshold and remaining headroom. A percentage
of 100, missing values, invalid/overflowing metadata or excess input is rejected.
Headroom is reported separately from estimated input and is **not an enforced
remote output cap**. Official local auto-compaction limits are retained as
metadata only; they do not supply a missing remote cap.

### T39 explicit local reserve policy

The separate opt-in `codex-serialized-local-reserve-v1` policy uses the same
final escaped-envelope estimator and the actual observed model window, with
`LocalReserveTokens` explicitly supplied in the immutable Crew route. The common
request pins this as `local_reserve_tokens`; context evidence records
`ReserveSource: local_crew_policy`. It is an operator choice, not an observation.
There is no default value. Zero, a reserve at least as large as the window,
missing window metadata and overflow are rejected. Admission compares estimated
input against `observed window - local reserve`; equality fits. This is empirical
headroom, not an enforced output, token or monetary cap.

The old `codex-serialized-estimate-v1` keeps its observed-percent requirement and
rejects a nonzero local reserve. Missing provider percent remains missing under
both policies. Existing immutable routes/requests never switch automatically.
Role requirements, protected context, Tool authority, exact common/wire digests,
private-replay rejection, hard-budget rejection and unknown holds are unchanged.

T39's explicit probe setting is 16000 tokens of local headroom. It is not the
checkpoint size or a step ceiling. Source comparison used Sir
`eddc11b8c2c35313f586042d3503e9a58b71e42b`, `src/compaction.ts`:
`COMPACTION_DEFAULTS.reserve`, `compactionThresholds`,
`estimateSerializedEnvelope` and final `candidate.estimate_after + reserve`
validation. The working-file SHA-256 remains
`8180a6fe20e26ca02c78c71060be4f112dab87c6fd666acab0d4db3546fd8e08`;
its only source delta is the independent checkpointMax 16000-to-32000 change.
Theora does not import Sir's high/low-water defaults or checkpoint machinery.
The local value must be deliberately configured for each admitted route.

Encrypted/private replay has no proven decoded-context cost bound under this
estimator and remains unsupported by the existing policies. The separate
[protected-private opt-in](studio-codex-private-continuation.md) explicitly accepts
unknown private context under a local reserve and wall allowance, without a
remote hard-cap guarantee. Provider-private outputs remain protected in evidence;
the native loop propagates their scoped references, so the next unsupported
request is rejected instead of silently discarding/rewriting them. This subset
supports text/function turns without encrypted continuation unless that new
Crew/common policy is explicitly admitted. The
fixture success is not evidence that every live Codex model omits private output.

`ComposeInvocationContext` projects protected task objectives/input/authority and
unresolved Tool effects before the loop. Overflow parks without dropping them;
resume requires a smaller changed view with fixed scope and output policy. V2
dispatch requires the current ready `ContextView`. It compares the protected
initial instructions/options/content prefix and permits only appended loop
history, then measures that exact new wire again. The dispatch port must pass
the loop request unchanged; `ExecuteNative` still compares durable request identity.

### Rejection during an already running native loop

If appended, settled Tool history exceeds either the model estimate or the 4 MiB
encoded-wire bound, Studio atomically stores a new parked ContextView containing the exact attempted common request, encoded
digest/measurement, previous view and a ContextRejection no-send receipt. It does
not create another HTTP intent or increment invocation consumption. The pending
Flow settlement is recorded in the lifetime budget before releasing the Store
transaction. CodexExecutor then settles only that recorded reservation.

On encoder-size rejection the pure encoder returns the computed body and digests
alongside its capacity error for rejection evidence only. The executor never sends
those oversized bytes: it still performs Store route/grant/reservation/context
checks and records the no-send receipt. The 4 MiB wire bound remains unchanged.
A bare capacity error without this actual encoding result is not sufficient.

A large rejected common request can itself exceed the 4 MiB view-metadata bound.
For such capacity-parked views, Studio stores the exact JSON in immutable 1 MiB
chunks scoped by Run and content digest, with an InvocationRef in the view.
ContextView/ContextHead transparently restore it and verify chunk ordering, byte
length, payload hash, and canonical common-request digest. Missing, corrupt or
foreign payload references fail closed. This is lossless evidence storage, not
context trimming, token estimation, or a Tool/Agent-step cap. Ordinary ready and
historical inline views retain their representation and metadata bound.

Only this Store-issued rejection proof can produce the native loop's durable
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
Flow group capacity remains the final selection gate.

## T38 consumption and remaining human evidence

Prepare candidate grants before `SelectCall`/Flow reservation. Configure capacity
before observing; configure the same group capacity in Flow via its own commands.
Publish the explicit Crew route with the collected account catalogs. Then use
`SelectCall` → `ComposeCodexRequest` → `ComposeInvocationContext` (require ready)
before `ExecuteNative`. The bootstrap selection must use the loop's deterministic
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
continuous two-order selection/reopen/fixed-account/shared-capacity scenario.
It crosses only the test soft target; the hard function budgets remain satisfied.
