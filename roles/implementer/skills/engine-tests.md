---
description: Use when writing or fixing tests in core/engine.
---
# Write engine tests at the Git boundary

Read DESIGN §3.3 (`docs/core/design/03-budgets.md`) and §14.1 (`docs/core/design/14-checks.md`), and the current fixture and fake implementation before changing a test.

## Choose the fixture from the assertion

- Use `newFixture(t, tasks, edges)` by default; `newIssueFixture` also injects the recording fake through `Deps.Git`, with a real temporary store, in-process `scriptGate`, scripted provider, and `testClock`. Keep lifecycle assertions on this boundary rather than replacing them with store-only assertions.
- Git result semantics belong in `core/gitops` and the fake/real comparison `TestFakeGitContract` in `core/engine/fake_git_contract_test.go`. General engine tests use the fake even when asserting merge parents, conflict markers, worktree movement, or patch contents. There is no general real-Git engine fixture or fixture-count ceiling.
- Use the accessors in `core/engine/fixture_git_test.go`: `f.commit(map[string]string{...})`, `f.head()`, `f.branchHead(branch)`, and `f.fileAt(commit, path)`. `f.calls(method)` inspects recorded calls. `f.moveMain(next)` moves and fetches the fixture's remote main; a local commit alone is not a remote advance.
- `fakeGit.Local` is not a general Git interpreter. It accepts `checkout --detach <commit>`, `rev-parse --verify MERGE_HEAD`, and the budget-file diff used by capture. Read the actual implementation before relying on another operation; unsupported calls fail.

## Keep the fake tied to real Git

`core/engine/fake_git_test.go` shares one locked state across bound branch handles. Calls are recorded before checking cancellation. Branch-specific `Head` follows the bound branch, but `Capture`, `WorktreeHead`, and `Dirty` select by worktree path; a main handle capturing a task path must not move main. Use existing accessors instead of editing state maps without their lock.

When adding a result kind to the fake, add the same scenario to `TestFakeGitContract`. It runs each scenario on fake Git and real `RepoGit`, compares both observations, and checks explicit expected results. Cover the error kind and observable state, not just a fabricated success response. Keep both variants; do not add a fake-only contract assertion.

## Script the operation that matters

`core/engine/fixture_test.go` defines `testProvider` and `script`. Install a script with `f.provider.set("t1/implementer", ...)` (or the required task ID/model). Dispatch uses the packet's `ID:` and `req.Model`; the callback receives the context, actual `codex.Request`, and a zero-based call count. Inspect that consumed packet or tool output rather than reconstructing an expected request elsewhere. Distinguish first execution, fix rounds, and retries in the script.

The defaults implement by writing and submitting a file, pass reviewer packets, and escalate Maestro questions. Override the relevant script to force the failure or interruption the test claims to cover. Existing response builders include `response`, `toolCall`, `writeSubmit`, `passReview`, and `rejectReview`. Assert downstream task/run/store outcomes and call records, not merely the provider's response. Cancellation scripts must honor their context; cleanup cancels and joins jobs before closing the store.

## Wait for events, not elapsed guesses

- `f.until(func() bool { ... })` ticks, checks the condition, then waits on `Deps.AfterWake`'s channel. `f.done()` waits for Goal completion. Inspect the awaited condition and wake source when a wait stalls.
- Advance `f.clock.advance(duration)` for an injected time boundary such as backoff expiry; `until` does not advance it for you.
- Fixture waits share the context derived from `t.Deadline()`. `f.waitJobs()` joins active and background jobs. Do not add sleeps, polling tickers, or wall-clock negative windows to synchronize a test.
- Read `engine event wait` and `attempt join` failures with their logs before changing anything. Inspect the task, script, clock advance, and blocked operation rather than increasing a timeout to hide a deadlock.

Use `t.Parallel()` for independent tests and independent table subtests, each with its own fixture and captured inputs. Keep shared state instance-owned and locked.

## Verify only the work you changed

Run the changed tests narrowly with `go test ./core/engine -run '<anchored-test-pattern>' -count=1`. If a Task changes the fake's semantics, also run `go test ./core/engine -run '^TestFakeGitContract$' -count=1`.
