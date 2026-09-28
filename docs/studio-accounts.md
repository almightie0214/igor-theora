# Current account and credential authority

Studio owns global account metadata, protected credentials, verified principals,
authentication generations and provider-call operation evidence. Crew stores
explicit account/catalog preferences. Metadata and configured model names do not
grant provider entitlement or execution permission.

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
Studio verifies the current physical schema against its owner-declared DDL without a fixed storage marker.

Grants can become ready only through verified provider evidence.
Metadata publication cannot authenticate, revive revoked credentials or substitute
another principal. Disable excludes an account from new selection. A provider-reported
shared quota group is one Studio observation scope across all its aliases.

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

## Product login and global account selection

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

After activation the account is available globally. There is no Project connection
command, Crew connection table or host RoleAccounts allowlist. Login creates no
selection and does not publish a role. Role editors read redacted global catalog
observations. Credential management uses the same trusted-local operator session
and remains a Studio-owned command/query contract.

Roles contain model, protocol, effort, tier and capability preferences only.
Studio selects from eligible global login accounts using the current rotation
policy for each new call. Crew routes do not contain account IDs or account-scoped
catalog references. Each actual call records its selected account, credential and
catalog in an immutable binding. A principal change rebuilds the portable transcript
and drops the prior private continuation. Replaying a call retains its original binding.

Logout is a global Studio disconnect: it discards the protected connection and
fences new calls across Projects. The UI requires acknowledgement of this shared
impact and explains that it neither logs out of OpenAI's website nor cancels
in-flight remote calls. Account/credential metadata, invocation history and
unsettled effects remain intact. Re-login is available from the same screen.

Usage displays the reported window duration, used and remaining percentages,
reset time and last observation time. Missing windows or null percentages mean
unavailable, never zero use or full remaining quota. Operational invocation counts
are not subscription quota. Catalog or usage failure offers an explicit refresh.

Project role editors use `/api/studio/role/accounts`, a read-only projection of
labels and observed models. Missing observations require an explicit refresh from
the AI account settings screen.
An old observation remains selectable when its authenticated account binding,
model options and required capabilities still match; the projection marks its age
and recommends refresh. Dispatch checks current grant authority, exact options,
encoded context capacity and budget again before sending. A newer authenticated
catalog that withdraws the selected model or option blocks the old selection and
requires a fresh route choice. Dispatch measures the encoded request against the
latest authenticated context window. Missing context-window evidence still blocks dispatch.
After a proven no-send refusal, a Task execution request may resume on a supported
catalog or a new Role model route while retaining the original workspace, completed
Tool receipts and cumulative budget. A route change keeps the Agent, Role contract
and Tool authority fixed.
No provider I/O or credential material is exposed
by the role-account read.

Quota waiting is a nonterminal same-Run continuation. Durable Studio wait snapshots
retain transcript, completed Tools, attempt ordinal and cumulative budget. Flow
retains the NodeRun and transfers an expired waiting claim during Project admission.
An unknown HTTP effect or incomplete usage settlement still prevents another send.
Account selection or a settings change cannot settle a prior invocation.

The single current schema removes SQL enumeration of diagnostic kinds. Internal
producers append bounded identifiers and immutable references inside canonical
owner transactions. Diagnostics never authorize execution or settlement.

Existing data is never converted, reset, reapproved or marked successful by startup.
The physical schema and serialized admissions must be checked separately before
an operator-approved deployment; see the implementation evidence on Issue #229.

A dispatched quota failure remains immutable failed-attempt evidence. Only an
independently verified provider receipt containing confirmed termination and
measured input/output usage may enter `CodexExecutor.ReconcileQuota`. This trusted
server boundary is not exposed as a model Tool or a client-supplied Local API
command. It records a separate immutable settlement, preserves the original unknown
meter, and projects the resolved usage without resetting limits. Studio settles the
original operation identity and Flow re-observes that exact evidence; an unconfirmed
Flow observation keeps Studio's pending-settlement fence. No HTTP status, quota reset, or diagnostic kind
can manufacture this receipt. Without that proof, the same Run continues waiting.
