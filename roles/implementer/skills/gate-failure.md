---
description: Use in a fix round whose Round message contains gate output.
---
# Diagnose the first gate failure

## Read the evidence before editing

1. First read the Round message's per-command gate summaries, failure excerpts, and numbered findings. If you need more detail, read the original output with `read_output "gate-<run>-<n>"`. Inspect the committed `theora.gate.json` in the target tree, not an assumed global gate. In this repository the 4-stage order is `prepare` (`npm --prefix web ci --prefer-offline --no-audit --no-fund`), pre-test `commands` (`npm --prefix web run build`, `go build ./...`, `go vet ./...`, `go run ./cmd/structurecheck -root .`, `npm --prefix web run typecheck`, `npm --prefix web run gate -- lint {changed-file}`), structured `tests` (`go`, `node-test`, unit `vitest`, browser `vitest`), then `after_tests` `commands` (`npm --prefix web run gate -- e2e {changed-file}`, `npm --prefix web run gate -- uicheck {changed-file}`).
2. Find the first command with a nonzero exit. DESIGN §6 stops there: later commands were not run, not passed. A test entry with no reachable tests is skipped with `no affected tests`, and a command with no matching `paths` is skipped with `no matching changes`.
3. For test output, locate `--- FAIL:` and the following assertion text, then the package result `FAIL\t<pkg>` (Go output may use whitespace instead of a tab). A `[build failed]` result means compilation or test setup failed, not that an assertion failed. Read the compiler's file/line diagnostics. Gate commands have no time limit, so a `panic: test timed out` comes from a `-timeout` inside the command itself; read that timeout and the goroutine stacks to find the blocked operation rather than extending it. Notice truncated output and do not claim to have read the missing part.
4. When a Round message starts with `# 사람이 멈춘 검사`, a person stopped a running check or gate command instead of letting it hang. Read the reported command, elapsed time, unfinished units, and output tail first. Diagnose what blocked or slowed that unit before resubmitting; do not submit unchanged into the same stop unless you establish with evidence that the candidate did not cause it.

Even a frequently failing test needs current evidence.

## Reproduce only the failing path

For a reported test TestX in a repository package, replace the placeholders in:

```text
go test ./<pkg> -run '^TestX$'
```

앵커와 실제 변경·실패 테스트 이름으로 범위를 좁힌다. 관련 fixture·subtest·실패 입력은 유지한다. 빌드 실패는 범위 안의 소스 오류를 먼저 고친 뒤 좁힌 테스트를 실행한다. 구현자(lane 포함)의 `run`은 비어 있지 않은 `-run`을 정확히 한 번 요구하며 `...` 패키지·`-count` 등 허용 목록 밖 플래그를 거부한다. 전체·반복 검사는 엔진이 한다. 반복 검사가 필요하면 Task `checks`에 두며 엔진이 review에서 실행하므로 직접 돌릴 필요가 없다. 전체 검사는 review PASS 뒤 프로젝트 gate가 한다.

If the failing package was not changed, still attempt this narrow reproduction before calling it a flake. Check whether the intended contract change explains the failure. A non-reproduction is evidence only for that command and run, not proof that the gate was wrong. Report the original failure, actual reproduction command, exit/output, and any observed flake evidence in summary, following the contract's check-evidence rules.

## Fix the reported policy, not the check

- `structurecheck` hard findings: use the reported function/file identity.

## Why a non-Go change selected a test

Structured `tests` entries use `core/codegraph` reverse reachability from changed declarations, `//go:embed` patterns, and test `//theora:reads <pattern>...` directives (as well as each entry's `config` patterns) to select test cases. Thus a non-Go edit may legitimately select a test that depends on it through embed, `//theora:reads`, or runner `config`. Keep `//theora:reads` declarations accurate; do not remove or narrow a declaration to avoid running a failing test.

Sources: DESIGN §3, §6 and §12; `theora.gate.json`; `docs/code-structure-policy.md`.
