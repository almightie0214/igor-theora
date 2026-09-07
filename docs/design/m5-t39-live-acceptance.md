# M5-T39 live evidence and remaining work

T39 is **incomplete**. Human login, production reopen and authenticated catalog/
quota observation succeeded. The explicit local-reserve correction reached actual
HTTP, which returned 400 without a durable provider terminal. No successful
read-Tool loop, role result Artifact or live meter settlement is claimed.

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
