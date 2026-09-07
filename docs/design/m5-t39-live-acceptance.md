# Current T39 live evidence

The approved current-contract boundary **passed** on 2026-09-07: one account,
one Task, two actual model invocations, one workspace read, exact marker result,
Flow settlement and a fresh-process reopen. This is evidence for that bounded
live sequence, not whole-M5 closure or additional live account rotation.

## Source and authorization

- Production source: `4b548dc338a87cdc669ac9f2513c8653530977d7`; tree `4a5f59c408969f867a940aaf5bb672a339059c8e`.
- Approved binary SHA-256: `ca1e20dea3d5f00eae29a9afc104a5ac7b5d5c7f0a1caecf8ddf8a2bbe43be73`.
- Main/document baseline: `c22db9d67e7265b54bade9c6c947a62d9b68be01`; its changes after the production
  source are reviewed operating documentation.
- The user approved one current-contract Task with one account, workspace.read
  only and an explicit120000ms wall allowance. Login was managed separately by
  the coordinator in regular Brave. No duplicate account connection was opened by
  the execution worker.
- The existing m5-current environment was used. No second Task, resend after
  failure, additional environment, API key/native credential import, credential
  copying, historical DB conversion or manual/historical hold release was performed.

## Observed sequence

| Stage | Actual evidence |
| --- | --- |
| Current OAuth readiness | User login completed at `2026-09-07T08:40:33.0277537Z`; one Ready account; operator exited |
| Restart and fresh observation | Approved production operator reopened the same data and returned catalog/quota200; catalog time `2026-09-07T08:47:27.2375438Z` |
| Admitted route | Actual available gpt-5.4-mini, low effort, text/tool_call, observed window272000, explicit local reserve16000; current codex-oauth/studio-invocation |
| First model invocation | HTTP200, validated response.completed with terminal tool_calls, one canonical workspace.read call with path x |
| Actual Tool | One succeeded receipt; original file bytes match the marker SHA-256 below |
| Following invocation | HTTP200, one protected private input reference, validated completed terminal and final role result |
| Artifact and Flow | findings_and_verdict/pass Artifact; summary exactly equals the previously undisclosed marker; Flow success/settled |
| Fresh-process readback | Goal/Task/NodeRun succeeded; both original call reservations released with zero holds; no unsettled usage/effect/settlement list entries |

NodeRun: `ab4a47b5deed34b414672e80c469b586`. AgentRun: `run-1f9f1303a625bc63c27f69a2a0fc3814`.
Artifact: `ebb0ea1a375fbbe38fa9dcf75a861712a8d0c6c35d05b568edd66c416edae1fc`.
Artifact payload SHA-256: `e30c3d9611944143d49a45c621a0694dfce4887050d940993f2155358e7adf91`.
Marker SHA-256: `5d85294ff3b158ae2fb23c219f1446e75c37dbd538baa500cd83e564e66f0f6d`.
The random marker was absent from the initial common request and configuration;
its exact bytes appeared in the actual Tool receipt and final Artifact. The reader
also checked artifact payload/digest identity and canonical Tool-call provenance.

## Usage and resource meaning

| Invocation | Input tokens | Output tokens | Reasoning tokens (included in output) | Cache read | Cache write | Recorded invocation wall |
| --- | ---: | ---: | ---: | ---: | --- | ---: |
| 1 | 1577 | 54 | 34 | 0 | unknown | 2033ms |
| 2 | 1857 | 87 | 30 | 0 | unknown | 2619ms |

Total observed input3434 and output141. Reasoning64 is a subset of output and is
not added again. Currency cost remains unknown. Recorded Run wall4717ms is below
the explicit120000ms allowance. MaxSteps is unset and the observed step count is2;
16000 is local context headroom, not checkpoint size or an output guarantee.

The [sanitized evidence summary](m5-current-live-evidence.json) records exact
common/wire digests, call identities and known/unknown measures. CLI exit0 and
HTTP200 alone were not treated as success.

## Evidence and limits

Execution artifacts are retained in the task worktree at
`.relay/t39-current-probe/`: approval/readiness snapshots, actual observations,
exact config, marker, stdout/stderr/exits, the current-data-only reader source and
build, reopen result, verification, acceptance and hashes. The reader uses normal
Bridge lease/reopen and owner queries, plus narrowly scoped SELECT projections.
It performs no inference or local Tool execution and omits protected private
payloads, credentials, headers and raw provider identity.

A local preflight attempt stopped before Bridge/model invocation because a
PowerShell DateTime was parsed again and lost its UTC kind. The actual observation
was about4.55minutes old, not expired. The helper was corrected to compare UTC
values directly and the same account's observation was refreshed before the sole
Task invocation. No source change, production test/Pro repetition, extra login or
additional Task was introduced by that preparation error.

[Separate unsettled operating records](../handoff/UNSETTLED-OPERATIONS.md) remain
under their original owners. They were not opened during this live execution and
are not accumulated as failures of the current contract. Whole-M5 review,
completion checks and subsequent milestone progression remain coordinator-owned.
