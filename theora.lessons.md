<!-- theora-lessons through_run=1534 -->
# Lessons

Recurring mistakes found by past reviews of this repository, grouped by failure mode. Use them as a checklist while planning and testing. They are not facts about the current code; the repository is the source of truth.

## non_discriminating_tests (15)
- When: The Task requires a regression test for a specific behavior or invariant.
- Don't: Do not count a test as coverage when it checks a helper, nearby string, reconciled view, or scenario that bypasses the required failure path.
- Fix: Exercise the actual required path with fixtures that force the relevant boundary, and assert the specified persisted or observable result. Confirm that removing the protected behavior would fail the test; static checks must connect the full required condition to its effect.

## unsupported_verification_claims (15)
- When: The Task explicitly requires measured results or raw execution evidence for named verification commands.
- Don't: Do not replace required command records with prose claims, package timings, ordinary gate passes, historical incidents, or an unapproved substitute baseline.
- Fix: Provide the required commands, tested revisions and platform, exit codes, raw output, and whole-process elapsed times in the review-visible submission. Attribute reused evidence accurately and distinguish constructed reproductions from unexplained historical failures.

## unverified_resource_ownership (14)
- When: The Task manipulates filesystem resources within an explicitly owned or confined boundary.
- Don't: Do not authorize access or deletion from a pathname resemblance, newly created marker, guessed administrative name, or unchecked link target.
- Fix: Validate existing ownership evidence against the actual resource and registration before mutation, and retain it until cleanup is complete. Resolve filesystem identity conservatively, constrain cleanup to verified targets, and inspect candidate objects without following external links.

## recovery_provenance_loss (12)
- When: The Task specifies restart or continuation behavior for previously recorded execution state.
- Don't: Do not reconstruct progress from a single status field or assume interruption happens only after all related records have been written.
- Fix: Persist or reconstruct the state needed to distinguish legitimate cutpoints, completed effects, and continuation predecessors. Exercise repeated interruptions before and after each relevant recording or mutation boundary.

## broken_progress_waits (12)
- When: The Task requires bounded asynchronous waits based on observable progress and diagnostic failure.
- Don't: Do not treat polling as progress, omit event-only progress, wait for an impossible signal, or rely on short real-time scheduling windows.
- Fix: Track the specified state changes, observe premature completion, and use bounded reads that remain available after cancellation. Test the actual waiter with controlled signals and timers, bounded synchronization, and assertions covering failure identity and fixture diagnostics.

## incomplete_outcome_transitions (11)
- When: The Task specifies follow-up behavior for distinct operation outcomes.
- Don't: Do not implement follow-up behavior only on the common return path or equate an intermediate acknowledgement with completion.
- Fix: Cover each specified outcome and ensure its required effects occur across every relevant exit path. Keep duplicate notifications distinct from new failures, and temporary conditions distinct from permanent failures.

## representation_misinterpretation (11)
- When: The Task specifies how existing data must be interpreted or represented.
- Don't: Do not substitute convenient strings, numeric maxima, normalized views, or synthetic schemas for the actual producer and consumer contract.
- Fix: Use the actual schema and semantic source, preserving distinctions such as absent versus explicit values, null versus arrays, and main versus auxiliary requests. Verify real serialized records and prescribed ordering or fallback rules.

## non_atomic_async_state (10)
- When: The Task requires coordinating concurrent operations that read or update shared state.
- Don't: Do not assume that serialized writes, individually locked reads, or request completion order make a multi-step decision consistent.
- Fix: Make the snapshot, decision, and resulting update consistent through atomic boundaries, ownership tokens, generations, or explicit result precedence. Verify the interleaving where state changes between observation and action.

## invalid_domain_assumptions (4)
- When: The Task defines valid values for an input or generated identifier.
- Don't: Do not invent an undocumented limit, accept partially matching syntax, or perform unchecked arithmetic at the representation boundary.
- Fix: Validate the complete specified syntax and distinguish omitted configuration from explicitly invalid configuration. Support the specified domain while checking representability before arithmetic and preserving existing state on exhaustion.

## explicit_constraint_violation (3)
- When: The Task states explicit restrictions on editable paths or implementation and testing mechanisms.
- Don't: Do not treat passing checks or functional necessity as permission to override an explicit restriction.
- Fix: Use permitted mechanisms while preserving the required behavior and assertions. If an essential change falls outside the authorized scope, obtain an explicit scope amendment.

## external_boundary_leakage (3)
- When: The Task introduces or refactors a boundary between test or public-facing code and host-environment operations.
- Don't: Do not let tests inherit production endpoints or user hooks, or expose host filesystem details through public error responses.
- Fix: Inject isolated endpoints and override ambient subprocess configuration across all affected call paths. Convert public errors to useful sanitized reasons and verify isolation under hostile host configuration.

## responsive_function_loss (3)
- When: The Task changes responsive layout while requiring existing controls and interactions to remain usable.
- Don't: Do not achieve visual fit by hiding required inputs or placing action controls outside the user's reachable viewport.
- Fix: Budget shrinking and overflow explicitly, preserving access to controls and constraining the appropriate scroll regions. Verify narrow layouts and interactions originating from lower rows in long content.
