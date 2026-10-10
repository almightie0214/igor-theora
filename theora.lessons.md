<!-- theora-lessons through=1951.0 -->
# Lessons

Recurring mistakes found by past reviews of this repository, grouped by failure mode. Use them as a checklist while planning and testing. They are not facts about the current code; the repository is the source of truth.

## non_discriminating_tests (17)
- When: The Task requires a regression test for a specific behavior or invariant.
- Don't: Do not count a test as coverage when it checks only a helper, freshly rebuilt inputs instead of inputs actually consumed, a response, nearby string, reconciled view, or scenario that bypasses the required failure or persistence path.
- Fix: Exercise the actual required path with fixtures that force the relevant boundary, and assert every specified downstream result, including both memory and durable storage when propagation is required; for configuration changes, capture the inputs used by the actual operation rather than rebuilding expected inputs during its callback. Confirm that removing the protected behavior or reusing stale inputs would fail the test; static checks must connect the full required condition to its effect.

## unsupported_verification_claims (15)
- When: The Task explicitly requires measured results or raw execution evidence for named verification commands.
- Don't: Do not replace required command records with prose claims, package timings, ordinary gate passes, historical incidents, or an unapproved substitute baseline.
- Fix: Provide the required commands, tested revisions and platform, exit codes, raw output, and whole-process elapsed times in the review-visible submission. Attribute reused evidence accurately and distinguish constructed reproductions from unexplained historical failures.

## unverified_resource_ownership (16)
- When: The Task manipulates filesystem resources within an explicitly owned or confined boundary.
- Don't: Do not authorize access or deletion from a pathname resemblance, newly created marker, guessed administrative name, unchecked link target, unvalidated path component, or root ownership alone while parent directories or the final file can redirect access.
- Fix: Validate allowed resource selectors and existing ownership evidence against the actual resource and registration before any read or mutation, retaining that evidence until cleanup is complete. Inspect every parent component and final target without following escaping links and use safe access that preserves confinement through the operation; test both parent and final-file links with unchanged external targets, since later validation or staging failure cannot undo an unauthorized read or write.

## recovery_provenance_loss (14)
- When: The Task specifies restart or continuation behavior for previously recorded execution state.
- Don't: Do not reconstruct progress from a single status field, treat a recorded artifact as completed finalization, or let an intervening round erase evidence needed by its successor.
- Fix: Persist or reconstruct the state needed to distinguish legitimate cutpoints, completed effects, unfinished finalization, and continuation predecessors, preserving prior review evidence across intervening rounds. Exercise repeated interruptions before and after each relevant recording or mutation boundary, including interrupted records that already contain a result.

## broken_progress_waits (14)
- When: The Task requires bounded asynchronous processing or waits based on observable progress.
- Don't: Do not treat polling or no-op completion as progress, leave skipped work immediately eligible for a self-waking retry, omit event-only progress, or serialize batches whose cumulative latency consumes the overall deadline.
- Fix: Track real state changes, give skipped or unqueryable work a cooldown or terminal disposition, and wake only for actionable progress; use permitted bounded concurrency to fit the total time budget. Observe premature completion and preserve reads after cancellation; test actual waiters with controlled signals and timers, including no-op retries, batch latency, failure identity, and fixture diagnostics rather than short real-time scheduling windows.

## incomplete_outcome_transitions (16)
- When: The Task specifies follow-up behavior for distinct operation outcomes or setup that acquires resources.
- Don't: Do not cover only common returns, abandon acquired resources when partial setup fails before ownership handoff, equate an acknowledgement with completion, treat an unverified endpoint response as a new startup's outcome, retain lifecycle-scoped errors into a new lifecycle, repeat unchanged-failure warnings, or promote a request-local failure into a batch-wide stop.
- Fix: Cover every exit and lifecycle boundary: establish cleanup on acquisition until successful handoff, clear scoped status on restart, deduplicate warnings by failure identity or change, and distinguish temporary, permanent, request-local, and shared fatal failures so independent work can proceed or retry. For contested startup resources, verify that probe responses belong to the current attempt and base failure and retry decisions on that attempt's authoritative error chain; test a responsive competing service as well as a silent resource holder, preserving required readiness assertions.

## representation_misinterpretation (24)
- When: The Task specifies interpretation or representation of data in validation, diagnostics, views, or documentation, or changes a contract recorded there.
- Don't: Do not substitute normalized data for raw-input limits, unfinished enrichment for confirmed absence, generic errors for known causes, zeroed failure records for collected usage, current configuration for an earlier operation's identity, or stale descriptions, pre-rename references, and unamended stored specifications for the current contract.
- Fix: Use the actual producer and consumer schema and semantic source, enforcing raw limits before normalization and distinguishing not-yet-loaded, absent, explicit, null, array, and main versus auxiliary values; capture operation identity at start and use it in later diagnostics even after configuration changes. Preserve usage and safe failure causes, distinguish cancellation from an expired deadline, and verify records, views, ordering, fallbacks, documentation, and reusable specifications against the authoritative contract; trace references after interface changes and approved amendments, update those in scope, and report out-of-scope corrections for authorized follow-up.

## non_atomic_async_state (12)
- When: The Task requires coordinating concurrent operations that read or update shared state.
- Don't: Do not assume serialized writes, individually locked reads, or request completion order make a multi-step decision consistent, publish usable state before required initialization finishes, or replace shared state with a query result without checking updates received in flight.
- Fix: Make the snapshot, decision, and resulting update consistent through atomic boundaries, ownership tokens, generations, or explicit result precedence, merging or rejecting stale query results in both memory and durable storage. Complete required initialization before publishing a usable reference, or make all readers and restart paths recognize and finish incomplete state; test interruption and failure between initialization steps, concurrent readers during publication, and incremental updates arriving before query results are applied.

## invalid_domain_assumptions (5)
- When: The Task defines valid values for an input or generated identifier.
- Don't: Do not invent an undocumented limit, restrict an explicit disabling value to singleton collections, accept partially matching syntax, or perform unchecked arithmetic at the representation boundary.
- Fix: Validate the complete specified syntax and distinguish omitted configuration, incomplete input, explicit disablement, and explicitly invalid configuration. Support the full specified domain regardless of collection size while checking representability before arithmetic and preserving existing state on exhaustion.

## explicit_constraint_violation (12)
- When: The Task states explicit restrictions on editable paths or content, quantitative acceptance limits, implementation and testing mechanisms, or prerequisites for mutation.
- Don't: Do not treat passing checks or implementation convenience as permission to exceed authorized edits, reorder unchanged content, rewrite acceptance rules, use forbidden test skips or platform branches, or bypass phase-specific prerequisites with related-resource checks or an unapproved fallback when required lookup fails or returns no result.
- Fix: Audit every final diff hunk against authorized purposes, paths, limits, and mechanisms even when checks pass: preserve required assertions and ordering, remove unrequested diagnostics, use permitted platform-neutral evidence, and keep synchronization state on its owning instance, shared across derived instances as needed; required tests must execute, with fixture setup failure reported as failure rather than a forbidden skip. Verify mutation prerequisites on the actual target, fail before publication if a required authoritative source is absent or unresolvable, and test lookup failure separately at startup and after success, allowing warning-and-continue only in the authorized phase; keep measurements and documentation consistent with normative rules and obtain authorization before relaxing them.

## external_boundary_leakage (3)
- When: The Task introduces or refactors a boundary between test or public-facing code and host-environment operations.
- Don't: Do not let tests inherit production endpoints or user hooks, or expose host filesystem details through public error responses.
- Fix: Inject isolated endpoints and override ambient subprocess configuration across all affected call paths. Convert public errors to useful sanitized reasons and verify isolation under hostile host configuration.

## responsive_function_loss (4)
- When: The Task changes layout or input interactions while requiring existing controls to remain usable.
- Don't: Do not achieve visual fit by hiding required inputs, placing controls outside the reachable viewport, or disabling touch scrolling through a drag container's gesture restrictions.
- Fix: Budget shrinking and overflow explicitly, preserving access to controls and constraining the appropriate scroll regions; separate drag gestures from scrollable descendants with compatible touch policies throughout the ancestor chain. Verify narrow layouts, long-content interactions from lower rows, and touch panning as well as mouse and keyboard use.

## work_before_capacity_admission (1)
- When: The Task constructs size-bounded batches whose entries require external work and generated metadata.
- Don't: Do not perform costly external work after checking only the base entry size and then discard its result when added metadata exceeds the batch limit.
- Fix: Reserve space for an upper bound on the complete entry, including generated metadata, before issuing the request. If deferral is still possible, retain and reuse the computed result rather than paying for the same work in the next batch.
