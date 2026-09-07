# Current account and credential authority

Studio owns global account metadata, protected credentials, verified principals
and authentication generations. Crew stores explicit account/catalog references;
Flow owns provider/group/account/model capacity holds. Metadata and configured
model names do not grant provider entitlement or execution permission.

The current execution path requires OAuth acquisition, a current protected grant,
an authenticated catalog, immutable Crew route, positive local reserve and wall
allowance. Operator create/login/status/observe/configure/refresh/disconnect
commands are described in the [production contract](studio-codex-production.md).
There is no API-key executor or static-model execution fallback.

Account commands retain current revision CAS and immutable command/digest
identity. The persisted request `Kind` is `operator-account` for create/rename
(with `Create` distinguishing them) and `account-lifecycle` for disable/disconnect.
These are unversioned internal discriminators, not schema versions.

Replay compares exact request bytes for the same CommandID (`Command` in Go).
A stored `operator-account-v1` or `account-lifecycle-v1` request therefore conflicts
with the current request under that same CommandID and returns `ErrConflict`, even
when all command fields otherwise match. Reopen does not rewrite those receipts.
There is no fallback, dual read/write, automatic conversion, data reset or hold
release; a conflict is not permission to retry an uncertain effect under a new ID.
`JournalSchemaVersion = 2` remains unchanged and is a separate storage marker.

Grants can become ready only through verified provider evidence.
Metadata publication cannot authenticate, revive revoked credentials or substitute
another principal. Capacity zero disables new admission. A shared provider quota
group is one Flow resource across all its aliases.

Windows stores DPAPI ciphertext under the owning OS identity. Plaintext inputs
are consumed and cleared; logs, manifests, Tool environments and public queries
never expose credentials. Unsupported OS protection fails closed. Protected
credential persistence and principal/auth-generation/configuration CAS are
atomic; late refresh cannot resurrect a disabled, reconnected or revoked account.

Missing/unknown effects retain their original resource holds. This code change
performs no data reset, credential deletion or historical status reclassification.
Current schema initialization does not migrate older development data. Historical
implementation details are preserved in Git rather than executable compatibility.

Initialization runs only for an empty Studio namespace. Reopen performs no DDL:
it validates the current credential metadata layout and immutable guards, rejects
installed credential fallback/delete-compatibility triggers, and requires explicit
OAuth provenance for each live ciphertext row. Incompatible storage is left
unchanged, even when its schema marker equals the current marker. The untyped
ReplaceCredential writer has been removed; verified activation and refresh write
metadata before ciphertext. Normal authenticated revocation/reconnect may dispose
payloads while retaining immutable metadata history.
