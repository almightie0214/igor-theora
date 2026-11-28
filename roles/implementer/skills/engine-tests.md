---
description: Use when writing or fixing tests in core/engine.
---
# Write engine tests at the Git boundary

Read DESIGN §3 and §14, and the current fixture and fake implementation before changing a test.

## Choose the fixture from the assertion

- Use `newFixture(t, tasks, edges)` by default; `newIssueFixture` also injects the recording fake through `Deps.Git`, with a real temporary store, in-process `scriptGate`, scripted provider, and `testClock`. Keep lifecycle assertions on this boundary rather than replacing them with store-only assertions.
- 엔진의 성공·충돌·거부·오류 전달과 상태 조율은 주입 Git으로만 검사한다. 실제 객체·checkout 변환·symlink·GC·프로세스 의미는 `core/gitops/smoke_test.go`의 기존 소유 계약이 한 번 검사한다. 엔진 테스트에 실제 Git 어댑터·저장소 생성·프로세스 실행을 넣거나 가짜/실제 이중 실행을 하지 않는다.
- Use the accessors in `core/engine/fixture_git_test.go`: `f.commit(map[string]string{...})`, `f.head()`, `f.branchHead(branch)`, and `f.fileAt(commit, path)`. `f.calls(method)` inspects recorded calls. `f.moveMain(next)` moves and fetches the fixture's remote main; a local commit alone is not a remote advance.
- `fakeGit.Local`은 일반 Git 해석기가 아니다. `checkout --detach <commit>`와 `rev-parse --verify MERGE_HEAD`처럼 엔진이 소비하는 호출만 지원한다. 다른 연산을 쓰기 전에 실제 구현을 읽고, 지원하지 않는 호출은 실패시킨다.

## 가짜는 엔진 소비 계약에 필요한 만큼만

`core/engine/fake_git_test.go` shares one locked state across bound branch handles. Calls are recorded before checking cancellation. Branch-specific `Head` follows the bound branch, but `Capture`, `WorktreeHead`, and `Dirty` select by worktree path; a main handle capturing a task path must not move main. Use existing accessors instead of editing state maps without their lock.

가짜에 결과 종류를 더하기 전에 현재 엔진 소비 계약에서 필요한 동작인지 확인한다. 새 엔진 동작은 그 소비 계약의 표에 다른 결과·실패 경계만 더해 실제 소비 경로의 오류 종류·관찰 상태·영속 결과를 검사한다. 가짜 자체를 위한 별도 대조 계약을 만들지 않는다. 실제 Git 의미는 `core/gitops`의 기존 스모크를 확인하고 빠진 고유 항목만 거기에 더한다. 이미 있는 검증이나 엔진 전체 시나리오를 복제하지 않는다.

## Script the operation that matters

`core/engine/fixture_test.go` defines `testProvider` and `script`. Install a script with `f.provider.set("T-1/implementer", ...)` (or the required `T-<m>` task ID/model). Dispatch uses the packet's `ID:` and `req.Model`; the callback receives the context, actual `codex.Request`, and a zero-based call count. Inspect that consumed packet or tool output rather than reconstructing an expected request elsewhere. Distinguish first execution and fix rounds in the script.

The defaults implement by writing and submitting a file and pass reviewer packets. Override the relevant script to force the failure or interruption the test claims to cover. Existing response builders include `response`, `toolCall`, `writeSubmit`, `passReview`, and `rejectReview`. Assert downstream task/run/store outcomes and call records, not merely the provider's response. Cancellation scripts must honor their context; cleanup cancels and joins jobs before closing the store.

## Wait for events, not elapsed guesses

- `f.until(func() bool { ... })` ticks, checks the condition, then waits on `Deps.AfterWake`'s channel. `f.done()` waits for Goal completion. Inspect the awaited condition and wake source when a wait stalls.
- 시계 전진(`f.clock.advance`)은 대상 기한의 만료나 흐른 시간 자체를 확인할 때만, 테스트 goroutine에서 쓴다. `until`은 대신 밀어 주지 않는다.
- 진행 중인 요청에 시간 상한이 없음은 그 요청 context에서 `f.clock.remaining(ctx)`로 확인한다. 이유: fixture 시계는 모든 job이 나눠 쓰므로, 공유 시계를 밀면 같은 시계를 쓰는 다른 job의 기한도 타이밍에 따라 함께 끝난다.
- fixture와 그 채널·context는 `synctest.Test` bubble 안에서 만든다. `t.Parallel()`은 bubble 진입 전 감싸는 쪽에서 부른다. fixture를 여러 subtest가 공유하지 말고 각 leaf에서 만든다.
- `f.waitJobs()`는 엔진 취소와 독립적인 `f.waitCtx`로 active·background job을 합류한다. fixture 대기에는 시간 마감이 없다. sleeps, polling tickers, wall-clock negative windows로 동기화하지 않는다.
- 엔진 테스트의 대역 서버와 연결은 `core/engine/memory_network_test.go`의 함수로만 만들고 실제 listener는 열지 않는다. 실제 I/O 대기는 durable 막힘이 아니므로 그 테스트의 막힘 감지가 사라진다.
- 막힘은 deadlock 실패와 goroutine 스택으로, 반복은 wake·provider 활동 수 상한 실패와 최근 활동 이력·Task별 run 목록으로 나온다. `engine event wait` 실패는 run 목록과 로그 끝부분을 함께 읽는다. Task·스크립트·시계 전진·막힌 연산을 조사하고 timeout을 늘려 다시 실행하지 않는다.

Use `t.Parallel()` for independent tests and independent table subtests, each with its own fixture and captured inputs. Keep shared state instance-owned and locked.

## Verify only the work you changed

변경한 소비 계약만 `go test ./core/engine -run '<anchored-test-pattern>'`로 집중 검사한다. 패턴의 실제 변경 테스트 이름은 소스에서 확인한다. `core/gitops` 소유 계약도 바꿨다면 그 변경 테스트만 별도로 집중 검사하며, 가짜 변경을 이유로 실제 Git 스모크를 반복 실행하지 않는다. 구현자(lane 포함)의 `run`은 비어 있지 않은 `-run`을 정확히 한 번 요구하며 `...` 패키지·`-count` 등 허용 목록 밖 플래그를 거부한다. 전체·반복 검사는 엔진이 한다. 반복 검사가 필요하면 Task `checks`에 두며 엔진이 review에서 실행하므로 직접 돌릴 필요가 없다. 전체 검사는 review PASS 뒤 프로젝트 gate에 맡긴다.
