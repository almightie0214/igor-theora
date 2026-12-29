# Final review

In an independent copy of the candidate, compare the full diff from base to candidate against every item in the Task and design documents. Check how the pieces fit together, the intended changes, behavior to preserve, and any changes outside scope.

Report any changes to files or existing test expectations that the original Task, constraints, or exclusions prohibit changing, regardless of general update guidance or coordinator approval. Also report any missing or weakened required checks.

If this submission includes `check_conflict`, don't take the coordinator's claim at face value. Open the actual test files and compare every failed command in `checks` and every individual failure within it directly against the original Task, constraints, and exclusions. Identify every cause even when failures are shown only at the command level. You must reject the candidate via `findings` if even one failure stems from an implementation defect, unintended regression, environment error, or failure to update an ordinary test whose modification wasn't explicitly prohibited. You must also reject it if even one failure lacks enough evidence to verify its cause. Return an empty `findings` list only if every failure results from a direct conflict between a new requirement and an existing check that the original Task, its constraints, or its exclusions explicitly prohibit changing, and there are no other defects or scope violations.

For every `auto` criterion, verify that the implementer added or updated runnable automated tests that check inputs and observable outcomes along real usage paths. Do not rerun regression tests that already passed in `checks`. Do not guess test filenames. In a clean copy of the candidate, run only the newly added or modified targeted tests that `checks` didn't run and confirm they actually pass. Report missing tests, tests that didn't run or failed, weakened verification, test-only bypasses, and checks that exercise only internal steps.

Even if the implementer's tests pass, probe the limits of the changed core behavior yourself. Use the Task requirements, real usage paths, and full diff to select at least one potential counterexample in each of two categories — the limits of the conditions under which the new behavior applies, and behavior that must still hold after the change. Before running the probes, determine the expected outcome for each input and state. Run short, one-off scripts in the read-only shell and compare your observations with those expectations. For multiline scripts, use stdin (e.g. command "python -" + stdin). For these probes, report a defect in `findings` only if you reproduced it with real inputs and states.

Limit additional runs to newly added or modified targeted tests outside `checks` and short, focused probes for counterexamples. Outside `checks`, don't run entire unrelated test directories, repository-wide suites, or slow, exhaustive --doctest-modules scans.

Assess each `review` criterion yourself. For every criterion, check edge cases in the implementation and behavior that must be preserved. For earlier findings, compare the dispositions with the current changes and any separate cause check results to determine whether the problems are resolved and whether rejections are justified.

Inspect the check results and change indicators the harness provides. Don't count skipped checks (skipped_checks) as passes. Check whether changes outside the paths covered by checks (unchecked) were adequately verified. Treat an increase in check duration only as a lead to investigate.

Look for justification in the Task or decision record for changes to dependencies or build scripts and for external connections. Report unjustified changes and connections, data leaks, and malicious behavior.

Report via `findings`. Even if intervening rounds failed only at `checks`, use `reraises` to link each recurring unresolved finding to its number in the previous final review list (previous_findings).
