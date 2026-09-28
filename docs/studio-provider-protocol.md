# Current provider protocol

Studio uses the [common invocation contract](studio-invocation-protocol.md) and
the [Codex codec](studio-codex-codec.md). The old Chat Completions encoder/decoder,
text Tool-action loop, API-key executor and its static execution protocol choices
have been removed. Historical implementation details are available in Git at
578f89498821c4eccbc811f5470283cc5706ef24.

Configured model names or credential metadata do not grant execution authority.
The current path requires an authenticated Codex catalog, immutable Crew route,
protected context, native Tool authority, cumulative budget and Studio operation evidence.
