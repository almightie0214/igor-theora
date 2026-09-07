# M5-T39 live evidence and remaining work

T39 is **incomplete**. Human login, production reopen and authenticated catalog/
quota observation succeeded. The explicit local-reserve correction reached actual
HTTP, which returned 400 without a durable provider terminal. No successful
read-Tool loop, role result Artifact or live meter settlement is claimed. A later
explicitly approved independent revalidation received HTTP200 but still had no
validated stream terminal/events; that separate unknown is preserved below.

## Current attempt versus historical evidence

The candidate starts at `9246084ad13a8ca1017756ce5f258d801bbc0e82` and follows the
already integrated T38/T44–T46 implementations. The original AR failures,
salvage patches and full-suite logs remain unchanged. Lease timing correction
278b439 is prior reviewed work; this candidate does not repeat or reclassify it.
Whole-M5 review remains coordinator-owned, from
`68eba409833dc587671c4eca721552acefba0741` to the eventual final head. The user has
authorized M6 after whole-M5 review/fixes and admission; this partial T39 report
does not close M5 or start M6.

Selection replay's pooled failure-history reader raced the serialized SQLite
selection/reservation writer. The original eight-caller test failed nine times
in a 30-run reproduction. The reader now drains inside Store's short transaction;
Flow authorization/reservation callbacks remain outside. Concurrent callers keep
the same selection/cursor/reservation binding and one durable reservation row.
Related selection/failure tests passed 30 runs after this fix.

## Actual live sequence

Only the approved private data directory and read-only probe workspace were used.
No fixture tag/transport, DB seed/readiness mutation, native credential import,
API key or alternative provider was used for any live call. Login URLs, headers,
tokens and raw provider identity are excluded from this report and review packet.

| Boundary | Actual result |
| --- | --- |
| User login and new-process account list | Two Ready accounts and distinct opaque quota groups persisted, as supplied by the login/reopen handoff |
| Fresh normal operator observe | Both account-backed catalog/quota GET pairs returned 200; exact revisions stayed account-local |
| Catalog compatibility | Common text/tool_call models include gpt-5.4-mini; low effort and 272000 window were observed on both. Every observed model lacked effective input percent |
| Original percent-policy command | Exit 0, no result Artifact; durable context_evidence_unavailable preparation park, no dispatch row, zero Tool effects/invocations, original reservation settled, both capacities unused |
| Explicit local policy correction | Fresh catalog pair, new Crew revision, local reserve 16000 and normal Flow ResumeParked of the original suspended Run; no provider field filled |
| Final admission before actual HTTP | Context ready; policy codex-serialized-local-reserve-v1, observed window 272000, local headroom 16000, estimated input 3371, encoded body 5973 bytes |
| Actual inference | HTTP 400; no decoded events/provider terminal, NoDispatch=false, unknown usage/effect, one call hold retained. No Tool effect/result Artifact |
| New-process evidence readback | Existing owner queries and exact command/admission replays recovered original state. No inference was replayed; no second independent claim was issued |

The original no-send attempt and corrected attempt have separate immutable
Run/claim/selection/common/wire identities. The first record was not overwritten.
The corrected common digest is
`02597383966187fe2fa3329a38738bff74d1196cb1d7fa4f7f0a7a2c76fda48b`;
wire digest is
`6314a81866bdac8878cc79e6ed91b58b2ba96b4c64918b95ab6ee38dde214b19`.
They identify a sent request, not a successful execution.

The transport used for this actual call dropped non-200 response bodies. The HTTP status therefore
does not establish its precise cause or prove no effect under the existing
contract. Changing account/claim, blindly retrying, fabricating a terminal or
clearing the hold would not supply that missing evidence. This attempt stops at
that boundary. Private replay and remote hard budget combinations remain
unsupported; no evidence says they were exercised successfully here.

Subsequent authorized source work adds prospective sanitized non-200 diagnostics
and an explicit canonical/native Tool-name policy. The
[source comparison and tests](../studio-codex-error-evidence.md) establish a
dotted-name wire defect, but do not establish that it caused this particular 400.
No new live call was made, no old evidence was backfilled and the original
effect_unknown/quarantined slot and call hold remain intact.

## Evidence and validation

Local ignored `.relay/t39` evidence retains exact commands, source/build hashes,
observations, both Run receipts, reopened context/Flow/capacity records and test
stdout/stderr/exit. The inspection helper uses the existing owner APIs and exact
receipt replay only; it is separate from the unmodified production command path
used for both live attempts. Private observation files are not public fixtures.

- `selection-red.*`: original reproduction failed; retained unchanged.
- `selection-green.*`: selection/failure count30 passed (56.268s).
- `full-tests.*`: full source suite after the selection fix passed once (Studio
  71.199s). This predates the subsequently requested local-policy design delta.
- `local-reserve-unit.*`, `local-reserve-focused.*`: explicit boundary, unchanged
  percent policy, unsupported combinations and Crew identity tests passed.
- `local-reserve-composition.*`: synthetic production-owner no-percent park →
  explicit correction → native read Tool/result/durable policy evidence passed.

Final exact candidate hashes, fresh structure gate, final integration suite and
independent Pro review/adjudication are recorded in the external HANDOFF. Tests
and synthetic streams are not evidence of live provider acceptance.

Remaining work is legitimate reconciliation of the retained unknown call, a
diagnosable supported live request, actual read-marker and role Artifact evidence,
known/unknown meter and Flow settlement, and only then the documented second
independent claim. Human login is already complete and is not the current blocker.

## Separately approved independent revalidation

The user approved an independent environment, preserving the original unknown,
with at most two probe Tasks, each having a 120000ms wall allowance and only
workspace.read. A new normal operator login completed for two accounts at
2026-09-07T02:37:09.9887087Z. The helper exited before another process opened the
new data. No credential or database state was copied from the original environment.

The already reviewed7df0b5a production binary was hash-verified and used without
repeating its suite or review. New authenticated catalog/quota observations both
succeeded. A common available gpt-5.4-mini/low route used observed window272000,
explicit local reserve16000 and codex-function-names-v1. The first Task alone ran.

| Observation | Actual result |
| --- | --- |
| HTTP status / recorded invocation wall | 200 / 2502ms |
| Context admission | ready; encoded5647 bytes, local estimate3208, reserve16000, observed window272000 |
| Provider terminal/events/usage | no validated terminal/events retained; input/output usage unknown |
| Tool / role Artifact | zero Tool receipts; no result Artifact |
| Flow and call state after reopen | effect_unknown, suspended/quarantined slot; one quarantined call with four resource holds |
| Second Task / extra live calls | not run |
| Original environment | untouched, original HTTP400 unknown retained |

Common request digest:
`35512e4918fd7cd74ac0a62cb8bc42e983a038f1e32b9c6d7304b4d1ea52f2f7`.
Wire digest:
`8321f6358d880cb6d05e076c5e9e8d0f84c66bf2c8b133e465844608fd57306b`.
Exit0 meant a Flow receipt, not success. No raw stream or exact failure stage was
retained by that binary. Timeout, private output or a specific decoder mismatch
must not be asserted as the actual cause.

Evidence is preserved under the approved independent environment's evidence
directory and the external candidate handoff: APPROVAL.json, login-ready.json,
observe.jsonl, binary-check.json, both stdout/stderr/exit and probe-1-reopen.json,
with status/hashes. The local reader uses normal exclusive Bridge reopen and
public queries plus narrowly scoped read-only terminal/Tool/Artifact projections;
it does not query credential/header/private-identity storage. It never invokes
HTTP or a Tool. It omits protected private payloads from its output.

Subsequent source work, based on root main94bbc624, adds
[sanitized stream diagnostics](../studio-codex-error-evidence.md) and the explicit
[protected-private policy](../studio-codex-private-continuation.md). Source-backed
SSE/summary mismatches and diagnostic loss have red/green regressions; private
restoration is separated from replay admission. Existing-policy private output
still stops with no-send, while the new policy's synthetic actor/Bridge executes
read Tool→second HTTP→final Artifact and releases both calls. Opaque decoded
context remains unknown and strict caps remain unavailable. These results do
not reconstruct either lost live stream or authorize clearing either hold.

The original and independent live attempts therefore both remain unresolved.
Source verification/review and the root's concrete remaining live authorization
boundary must be completed before another actual call. No additional account
connection, data directory, capacity expansion or third Task was created here.
