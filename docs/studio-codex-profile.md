# Current Codex source profile

CodexProtocol is the single `codex-oauth` wire contract identifier. CodexProfile
returns detached source-inspection metadata and fixed OAuth/Responses endpoints;
it is not a grant, route, catalog or dispatch permission. ReferenceRevision is a
pinned external source commit, not an internal compatibility version.

The [client/refresh contract](studio-codex-client-contract.md),
[identity source](studio-codex-identity-source.md), [production admission](studio-codex-production.md)
and [current codec](studio-codex-codec.md) define executable behavior. The old V1
profile does not have an encoder, decoder, transport fixture or migration path.
Historical source observations remain in Git; inspection metadata alone cannot
admit an invocation, release a hold or establish live provider acceptance.
