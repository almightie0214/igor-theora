---
description: Use when writing or fixing tests in core/engine.
---
# Write engine tests at the Git boundary

This guidance adds no tools, permissions, or editable paths. Follow the Task and role contract. Read DESIGN §3.3 (`docs/core/design/03-budgets.md`), `docs/design/fake-git-tests.md`, and the current fixture and fake implementation before changing a test. Historical conversion lists are not evidence that a particular test still needs real Git.

## Choose the fixture from the assertion

- Use `newFixture(t, tasks, edges)` by default; `newIssueFixture` also uses fake Git. They inject the recording `fakeGit` through `Deps.Git`, keep a real temporary store and gate execution, and use a scripted provider and `testClock`. This still exercises the engine lifecycle; do not replace a lifecycle test with store-only assertions just to make it faster.
- Use `newGitFixture(t, tasks, edges)` for the representative real-Git E2E at each flow boundary and tests whose assertions depend on Git results themselves: merge parents/content, conflict markers, worktree movement, stash, or patch contents. Git result semantics belong primarily in `core/gitops`; engine reaction tests belong on the fake. Real fixtures copy the repository template and use a local bare remote, not a network endpoint.
- If Git is only setup or lookup for assertions about task state, store rows, packets, run results, or call records, keep the fake. Use the accessors in `core/engine/fixture_git_test.go`: `f.commit(map[string]string{...})`, `f.head()`, `f.branchHead(branch)`, and `f.fileAt(commit, path)`. `f.calls(method)` inspects recorded calls; `f.failNext(method, err)` injects a one-shot failure and is fake-only. `f.moveMain(next)` moves and fetches the fixture's remote main; a local commit alone is not a remote advance.
- Do not call `f.gitCmd` on a fake fixture: it fails with `real git fixture required`. Nor is `fakeGit.Local` a general Git interpreter: it accepts only `checkout --detach <commit>` and `rev-parse --verify MERGE_HEAD`. Read the actual implementation before relying on another operation.

`TestRealGitFixtureCount` in `core/engine/real_git_count_test.go` counts tests reaching real fixtures indirectly as well as directly, including callback and method paths. The current measured ceiling is **97**, not the original design estimate of 80. Reasons for the real-Git cases are catalogued in `core/engine/real_git_cases_test.go`. Before adding a real fixture, inspect that catalog and run the count test. When a genuinely required case exceeds the ceiling, follow fake-git-tests §5: record the remaining cases and reasons and raise the bound to the measured count, only if the Task permits that edit. Do not evade the count, weaken assertions, or switch fixtures solely to satisfy the ceiling.

## Keep the fake tied to real Git

`core/engine/fake_git_test.go` shares one locked state across bound branch handles. Calls are recorded even when the one-shot failure is returned. Branch-specific `Head` follows the bound branch, but `Capture`, `WorktreeHead`, and `Dirty` select by worktree path; a main handle capturing a task path must not move main. Use existing accessors instead of editing state maps without their lock.

When adding a result kind to the fake, add the same scenario to `TestFakeGitContract` in `core/engine/fake_git_contract_test.go`. It runs each scenario on fake Git and real `RepoGit`, compares both observations, and checks explicit expected results. Cover the error kind and observable state, not just a fabricated success response. Existing scenarios include commit/parent counts, ff and non-ff merges, conflicts, CAS failure, push rejection, missing files, empty candidates, dirty worktrees, pending merges, binding, and movement. Keep both variants; do not add a fake-only contract assertion. No mock framework or code generation is needed.

## Script the operation that matters

`core/engine/fixture_test.go` defines `testProvider` and `script`. Install a script with `f.provider.set("t1/implementer", ...)` (or the required task ID/model). Dispatch uses the packet's `ID:` and `req.Model`; the callback receives the context, actual `codex.Request`, and a zero-based call count. Use that request to inspect the consumed packet or tool output instead of reconstructing an expected request elsewhere. Distinguish first execution, fix rounds, and retries in the script.

The defaults implement by writing and submitting a file, pass reviewer packets, and escalate Maestro questions. Override the relevant script to force the failure or interruption the test claims to cover. Existing response builders include `response`, `toolCall`, `writeSubmit`, `passReview`, and `rejectReview`. Assert the downstream task/run/store outcomes and call records needed by the contract, not merely that the provider returned a response. Cancellation scripts must honor their context; fixture cleanup cancels and waits for jobs before closing the store.

## Wait for conditions, not elapsed guesses

- Use `f.until(func() bool { ... })` for the required state, or `f.done()` for goal completion. `until` drives `f.tick()` while testing the condition. Do not synchronize with `time.Sleep`; direct `time.Now` and `time.Sleep` calls are forbidden in core/engine, including tests.
- Engine time is injected through `testClock`. Advance `f.clock` with `f.clock.advance(duration)` when the scenario requires a backoff, tick interval, or injected deadline to expire. `until` does not advance the fake clock for you. Use explicit signals and conditions for concurrency, not arbitrary sleeps or polling counts.
- In this base, `until` delegates to `waitProgress`: a 5 ms real ticker paces checks, the no-progress window is 60 seconds, and the total wait limit is 10 minutes. Progress is a change in log byte length plus provider request count, not the number of polls. A progress change restarts the idle window but never extends the total limit. `f.waitJobs()` uses the same bounds during cleanup without ticking the engine.
- Read `engine condition timed out (...)` before changing anything. `no progress for ...; last progress ... ago` means the progress signal stalled; `wait limit ... exceeded; last progress ... ago` means the total bound expired even if work continued. The `tasks=` field is the current `t1` task snapshot, not a dump of all tasks; inspect its status/attempt/round alongside the `logs=` stage/run evidence. Then inspect the awaited condition, scripts, clock advances, and blocked operation. Do not mask a deadlock by increasing a timeout. Cleanup failures instead start with `attempts did not stop` and include logs.

Use `t.Parallel()` for independent tests and independent table subtests, each with its own fixture and captured inputs. Keep shared state instance-owned and locked; do not introduce package-global mutable state, platform-specific test files, `t.Helper()` calls, or skips. All tests must work on Linux and Windows, offline, using temporary directories rather than the operational .theora directory.

## Verify only the work you changed

Run the changed tests narrowly with `go test ./core/engine -run '<anchored-test-pattern>' -count=1`; preserve relevant failing subtests and fixture inputs. If a Task changes the fake's semantics, also run `go test ./core/engine -run '^TestFakeGitContract$' -count=1`. For real-fixture changes, run `go test ./core/engine -run '^TestRealGitFixtureCount$' -count=1`. Format changed Go files and run `go run ./cmd/structurecheck -root core/engine` (or the root explicitly required by the Task). The engine runs whole-repository build, vet, and merge-gate tests. Report only commands actually executed and their outcomes.
