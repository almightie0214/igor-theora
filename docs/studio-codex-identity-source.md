# Codex OIDC identity source — 2026-09-07

Evidence revision: `codex-identity-source-2026-09-07-v1`, implemented by
[`codex_jwks.go`](../internal/studio/codex_jwks.go). This is a new identity-source
evidence revision, not a replacement invocation protocol. Persisted
`codex-oauth-profile-v1` manifests, requests and receipts keep their original
meaning and digest. Production route activation requires a separately reviewed
profile and composition change; this evidence alone does not admit a Run.

## Observed provider evidence

On 2026-09-06 at 17:12 UTC (2026-09-07 KST), unauthenticated HTTPS GETs with proxy
inheritance and redirects disabled returned HTTP 200 from both fixed URLs:

| Source | Body bytes | SHA-256 |
| --- | ---: | --- |
| [OpenID configuration](https://auth.openai.com/.well-known/openid-configuration) | 1471 | `bc865039c089c73158b6f9eb6ccb7c8f7b8dc3c143b8a61121fc27def34a5973` |
| [JWKS](https://auth.openai.com/.well-known/jwks.json) | 914 | `fd5508ca854eeb73b2f5eddb499d27ffeddda6916ebe3586ed03c42d84d3edb1` |

The discovery document identifies `https://auth.openai.com` as issuer, the fixed
JWKS URL above, RS256, S256, authorization-code/refresh grants and public-client
token authentication (`none`). These facts establish an available identity key
source. They do not establish a Theora-specific client registration or an
inference/context/output contract. The observed JWKS contains two RSA signing
keys. Keys are fetched afresh; their observed values are not embedded as timeless
production trust anchors.

The user selected the Thrago verification approach. Its pinned
[`token_verifier.go`](https://github.com/almightie0214/igor-thrago/blob/78d8d064ebd34e62e99d9e6adbe1a50cb385ca11/internal/provider/codex/token_verifier.go)
performs discovery, key lookup, RS256 and claim validation. Theora retains its
existing stricter duplicate-claim, audience/azp and account-isolation validation.
It narrows the reference's arbitrary HTTPS `jwks_uri` behavior to one exact
allowlisted destination. Reference lifecycle, store and native auth import are
not dependencies.

Official `openai/codex` was also inspected at
`a9896da3febcaf30e1c5d7b452fb6334b1a0bc51`:

- [`login/src/auth/manager.rs`](https://github.com/openai/codex/blob/a9896da3febcaf30e1c5d7b452fb6334b1a0bc51/codex-rs/login/src/auth/manager.rs): the public client ID agrees with the historical Theora profile.
- [`login/src/server.rs`](https://github.com/openai/codex/blob/a9896da3febcaf30e1c5d7b452fb6334b1a0bc51/codex-rs/login/src/server.rs): code/PKCE, scopes, localhost callback and token paths are implemented. This is technical client evidence, not a new Theora registration receipt.
- [`protocol/src/openai_models.rs`](https://github.com/openai/codex/blob/a9896da3febcaf30e1c5d7b452fb6334b1a0bc51/codex-rs/protocol/src/openai_models.rs): account catalog metadata has context-window and effective-context percentage fields; metadata defaults are not account observations.
- [`codex-api/src/common.rs`](https://github.com/openai/codex/blob/a9896da3febcaf30e1c5d7b452fb6334b1a0bc51/codex-rs/codex-api/src/common.rs): `ResponsesApiRequest` has reasoning/service-tier fields and no `max_output_tokens`. Tool-output truncation fields elsewhere do not bound remote model generation.

Official [authentication documentation](https://learn.chatgpt.com/docs/auth)
distinguishes subscription login from API-key access. The
[app-server documentation](https://learn.chatgpt.com/docs/app-server) describes
native integrations; it does not prove direct Theora HTTP context or billing
bounds. No native credentials, OAuth tokens or inference requests were used in
this investigation.

## As-built behavior

Code exchange and refresh resolve discovery and signing keys before sending the
token-consuming POST. The discovery issuer, JWKS URL and RS256 capability must
match. Both reads use fixed URLs, a shared 15-second context deadline, 5-second
TLS/header limits, 8-KiB response headers, 64-KiB bodies, no ambient proxy,
redirects, keep-alive or automatic retry. Failure closes the body and returns
`ErrUnavailable`, without raw provider content in the error.

JWKS decoding rejects duplicate JSON members, duplicate/missing key IDs,
unsupported key type/use/algorithm and malformed integers. The accepted profile
is RSA/RS256/signature keys, 2048–8192-bit odd modulus and canonical positive odd
public exponent from 3 through 2^31−1. There are at most 32 keys. No JWT-provided
URL, discovery token endpoint or alternate key destination is followed.

Each exchange gets a detached key map. Unknown `kid` or signature failure does
not trigger token replay or a second key fetch. A new attempt can fetch rotated
keys. Refresh claims retain their existing conservative unknown behavior;
failure to get metadata does not release a durable refresh claim by guessing
that token consumption was impossible across a crash.

Package-private fixtures can supply keys and local token endpoints. They do not
cause public metadata requests. Production construction remains unavailable
pending the client-use contract and runtime composition, rather than because
the public JWKS source is unobtainable.

## Validation and remaining boundary

Focused tests cover the existing acquisition/refresh/claim checks and the new
discovery allowlist, key ambiguity, key-integer bounds, valid signed identity,
unknown key, transport status/size/redirect/cancel and response close paths.
`THEORA_TEST_PUBLIC_OIDC=1 go test ./internal/studio -run
^TestCodexPublicSigningKeys$ -count=1 -v` passed against the two public metadata
endpoints. On PowerShell, set `$env:THEORA_TEST_PUBLIC_OIDC='1'` for that command.
It verifies only public discovery/key retrieval. Without the explicit flag this
probe skips; neither outcome is live OAuth login or model acceptance.

M5-T38 remains pending. See the
[bounded follow-up plan](design/M5-OAUTH-PRODUCTION-PREREQUISITES.md) for the
remaining client, catalog, wire/context and composition work. No queue row is
completed by this document.
