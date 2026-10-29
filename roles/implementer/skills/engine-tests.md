---
description: Use when writing or fixing tests in core/engine.
---
# Write engine tests at the Git boundary

Read DESIGN §3.3 (`docs/core/design/03-budgets.md`) and §14.1 (`docs/core/design/14-checks.md`), and the current fixture and fake implementation before changing a test.

## Choose the fixture from the assertion

- Use `newFixture(t, tasks, edges)` by default; `newIssueFixture` also injects the recording fake through `Deps.Git`, with a real temporary store, in-process `scriptGate`, scripted provider, and `testClock`. Keep lifecycle assertions on this boundary rather than replacing them with store-only assertions.
- 엔진의 성공·충돌·거부·오류 전달과 상태 조율은 주입 Git으로만 검사한다. 실제 객체·checkout 변환·symlink·GC·프로세스 의미는 `core/gitops/smoke_test.go`의 기존 소유 계약이 한 번 검사한다. 엔진 테스트에 실제 Git 어댑터·저장소 생성·프로세스 실행을 넣거나 가짜/실제 이중 실행을 하지 않는다.
- Use the accessors in `core/engine/fixture_git_test.go`: `f.commit(map[string]string{...})`, `f.head()`, `f.branchHead(branch)`, and `f.fileAt(commit, path)`. `f.calls(method)` inspects recorded calls. `f.moveMain(next)` moves and fetches the fixture's remote main; a local commit alone is not a remote advance.
- `fakeGit.Local` is not a general Git interpreter. It accepts `checkout --detach <commit>`, `rev-parse --verify MERGE_HEAD`, and the budget-file diff used by capture. Read the actual implementation before relying on another operation; unsupported calls fail.

## 가짜는 엔진 소비 계약에 필요한 만큼만

`core/engine/fake_git_test.go` shares one locked state across bound branch handles. Calls are recorded before checking cancellation. Branch-specific `Head` follows the bound branch, but `Capture`, `WorktreeHead`, and `Dirty` select by worktree path; a main handle capturing a task path must not move main. Use existing accessors instead of editing state maps without their lock.

가짜에 결과 종류를 더하기 전에 현재 엔진 소비 계약에서 필요한 동작인지 확인한다. 새 엔진 동작은 그 소비 계약의 표에 다른 결과·실패 경계만 더해 실제 소비 경로의 오류 종류·관찰 상태·영속 결과를 검사한다. 가짜 자체를 위한 별도 대조 계약을 만들지 않는다. 실제 Git 의미는 `core/gitops`의 기존 스모크와 TESTS.md를 대조하고 빠진 고유 항목만 해당 소유 계약에 더한다. 이미 있는 검증이나 엔진 전체 시나리오를 복제하지 않는다.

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

변경한 소비 계약만 `go test ./core/engine -run '<anchored-test-pattern>' -count=1`로 집중 검사한다. 패턴의 실제 테스트 이름은 소스와 TESTS.md에서 확인한다. `core/gitops` 소유 계약도 바꿨다면 그 변경 테스트만 별도로 집중 검사하며, 가짜 변경을 이유로 실제 Git 스모크를 반복 실행하지 않는다. 전체 기계 검사는 엔진 gate에 맡긴다.
