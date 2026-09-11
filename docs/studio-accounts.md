# Current account and credential authority

Studio owns global account metadata, protected credentials, verified principals
and authentication generations. Crew stores explicit account/catalog references;
Flow owns provider/group/account/model capacity holds. Metadata and configured
model names do not grant provider entitlement or execution permission.

The current execution path requires OAuth acquisition, a current protected grant,
an authenticated catalog, immutable Crew route, system context headroom and positive wall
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

## Product login and project connection

The AI accounts screen uses login, log in again and logout. A new login passes
an empty account and zero revision to Studio acquisition. No registration row is
written until the verified grant and protected payload commit together. Failed,
cancelled, timed-out and interrupted attempts therefore create no orphan accounts.
A verified email or name becomes the display label; internal account, principal,
quota-group and credential references are not presented in the account screen or
role account selector. OAuth URLs remain one-shot in-memory handoffs.

Duplicate principal/workspace login fails without replacing the existing account:
the UI directs the user to select that connection and log in again. Re-login pins
its current revision and authentication generation; logout or another successful
login fences a late callback. Closing a waiting popup requests cancellation;
activation that already committed is reported as activation, never cancelled.

After activation the client explicitly connects that one account to the current
Project through the administrator-only `/api/studio/accounts/connect` command.
Bridge checks the current Studio account and calls Crew `ConnectAccount`; Crew
owns the durable `crew_account_connections` set. Repeating this additive command
is idempotent. It does not change role routes, authorize other accounts or alter
prior Run snapshots. `/connections` reads the current Project's explicit set.
A login whose response or Project connection is interrupted remains recoverable
through refresh and “이 프로젝트에서 사용”. Role validation and publish accept this
set in addition to host RoleAccounts and the immutable base's approved routes.
Other Projects receive no authorization implicitly.

New connections use operational concurrency 1 and priority 0. Explicit verified
login also enables an unconfigured zero-capacity target with concurrency 1 and
advances its configuration revision; existing positive limits are preserved. Studio initializes
an absent selection policy to continuity when a ready account is connected; an
existing policy is preserved. The ordinary UI has no priority, rotation or call
limit editor. Role selection uses a named account and authenticated catalog; it
never substitutes a global account pool.

Logout is a global Studio disconnect: it discards the protected connection and
fences new calls across Projects. The UI requires acknowledgement of this shared
impact and explains that it neither logs out of OpenAI's website nor cancels
in-flight remote calls. Account/credential metadata, invocation history and
unsettled effects remain intact. Re-login is available from the same screen.

Usage displays the reported window duration, used and remaining percentages,
reset time and last observation time. Missing windows or null percentages mean
unavailable, never zero use or full remaining quota. Operational invocation counts
are not subscription quota. Catalog or usage failure offers an explicit refresh.

The current Crew schema includes account connections at initialization. Existing
incompatible storage fails closed without migration, reset or effect settlement.
This is the current internal contract; no schema revision or compatibility path
is introduced.

Project role editors read `/api/studio/role/accounts`, a read-only redacted
projection bounded by the union of host RoleAccounts, current Crew routes and
Crew's explicit connections. It exposes human labels, current stored catalog
models and the selection policy reference, not global account metadata. Missing
or stale catalog evidence requires an administrator to refresh from AI accounts;
the project reader never performs provider I/O or refreshes credentials. Global
account list/login/logout/connect/observe commands remain administrator-only.
