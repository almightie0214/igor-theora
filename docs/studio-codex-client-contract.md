# Codex client and refresh contract — T44

2026-09-07 source inspection and deterministic implementation evidence. This
supersedes the failed T44 worker's unresolved-contract note, while preserving its
original salvage and error receipt. It is not a live login or provider approval.

## Evidence actually followed

Theora base: `bd4866b7a51e842e1a90fd1eb7ab1c33fdffecad`, tree
`89e96548d4aecd83c3ed9ccb5da6b949dad67e1e`. The reference repositories were read
without editing them or reading any credential files.

| Source | Revision and paths | Observed behavior |
| --- | --- | --- |
| Thrago current clean checkout | `78d8d064ebd34e62e99d9e6adbe1a50cb385ca11`, `internal/provider/codex/{oauth,exchange,refresh,credential,credential_test}.go`; `internal/account/{managed_refresh,refresh,refresh_claim}.go` | PKCE code form; refresh JSON; new access required; omitted optional tokens retained; returned ID verified; account generation/principal/revision CAS and protected persistence |
| Sir current checkout | `eddc11b8c2c35313f586042d3503e9a58b71e42b`, `src/bootstrap/provider-auth.ts` (`mergeCodexRefresh`, `refreshCodex`, `readCodexToken`), `src/providers/oauth-refresh.ts`, `src/selftest.ts` | New access required; nullish ID/refresh retained; persisted update then future reads; identity-scoped single-flight and credential lock. Sir's unverified JWT decode/native import are not adopted |
| Official Codex | `a9896da3febcaf30e1c5d7b452fb6334b1a0bc51`, [server.rs](https://github.com/openai/codex/blob/a9896da3febcaf30e1c5d7b452fb6334b1a0bc51/codex-rs/login/src/server.rs), [auth/manager.rs](https://github.com/openai/codex/blob/a9896da3febcaf30e1c5d7b452fb6334b1a0bc51/codex-rs/login/src/auth/manager.rs) | `exchange_code_for_tokens`; `refresh_and_persist_chatgpt_token` → `request_chatgpt_token_refresh` → `persist_tokens` → storage save → `reload`. Optional tokens overwrite only when Some; otherwise the stored token/identity remains |

Downloaded official files matched the failed worker's hashes independently:
`server.rs` SHA-256 `59ea616627e40ba9682eab03b4c3d57ecbdc66557f188d354fbf6dee0ec1d6ea`,
`manager.rs` `4d87ff71ed3c85f3247304fa836ab8680f2b42911d90ba37e3b060bd9b192c44`.
The missing official `login/src/auth.rs` URL returned 404; the actual manager
module above supplied the caller, persistence and reload evidence.

## Supported client and response subset

Use the public client `app_EMoamEEZ73f0CkXaXp7hrann`, fixed issuer/token URLs,
`http://localhost:1455/auth/callback`, S256, state and the existing six pinned
scopes. No client secret is sent. Public official source and both implemented
clients establish the technical use pattern; no evidence requires a separate
registration merely because the executable is named Theora. This is not a promise
of permanent endpoint compatibility or proof of the user's entitlement/consent.

| Field | Code response | Refresh response |
| --- | --- | --- |
| `access_token` | Nonempty bounded string required | A new nonempty string required. Missing/null/empty are rejected; official optional old-access reuse is deliberately outside this subset |
| `refresh_token` | Nonempty required | Missing/null retain the current claimed grant's token; empty/non-string rejected; returned nonempty token replaces atomically |
| `id_token` | Required RS256 signature/issuer/aud/azp/expiry/subject/workspace verification | Missing/null retain the already verified subject/workspace in the protected grant; returned token is fully verified and DB principal CAS rejects changes; empty/non-string rejected |
| `token_type` | Omission accepted: these clients send access as Bearer and their response decoder does not require the field | Same; explicit null/empty/non-Bearer is rejected |
| `expires_in` | Missing/null remains unknown; positive integer up to one year is stored as access expiry | Same; neither old access expiry nor ID expiry is substituted for a new access token |

Code exchange is form encoded; refresh is JSON. Both resolve fixed discovery and
JWKS before token POST. All production transports ignore proxies, refuse redirects,
disable connection reuse/replay, and bound time, headers and response bytes. The
private HTTP fixture seam exercises this entire chain without injected signing
keys; it is not a setting or public constructor argument.

Refresh retention is a documented client behavior adopted within one claimed
grant, not a proof that a server can never invalidate a retained token. Theora
does not retry a failed exchange. Its durable claim remains `refresh_unknown`
even if metadata failed before POST. No claim TTL cleanup or old-token blind
retry exists. A newly verified login/reconnect is the recovery path. Late refresh
cannot resurrect a disabled, disconnected or reconnected account.

`PrepareCodexGrant` checks the current verified grant before observation or a new
Studio operation. Known expiry schedules refresh five minutes early. Unknown lifetime
uses an eight-day refresh schedule, following Thrago's local last-refresh policy;
this is not an eight-day token-validity claim. Legacy payloads lacking a refresh
timestamp require refresh. Explicit operator refresh is available. Concurrent
preparations share a single owner or a proven direct winner. After rotation a
new catalog observation/re-admission is required for current execution; old observations do not
quietly acquire a new credential binding.

Successful explicit login/reconnect enables the account, but it synthesizes neither
a numeric work limit nor model entitlement. Configuration, observed
catalog, Crew route, Studio operation, context and actual credential admission
remain separate. See [production subset and operator commands](studio-codex-production.md).
