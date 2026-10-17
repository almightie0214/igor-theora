---
description: Use in a fix round whose Round message contains gate output.
---
# Diagnose the first gate failure

## Read the evidence before editing

1. First read the Round message's per-command gate summaries, failure excerpts, and numbered findings. If you need more detail, read the original output with `read_output "gate-<run>-<n>"`. Inspect the committed `theora.gate.json` in the target tree, not an assumed global gate. In this repository the order is affected selection (`go run ./cmd/affected`), `go build ./...`, `go vet ./...`, `go test {affected} -count=1 -timeout=25m`, then `go run ./cmd/structurecheck -root .`.
2. Find the first command with a nonzero exit. DESIGN §6 stops there: later commands were not run, not passed. If affected selection fails, diagnose that error; the engine does not replace it with the full suite. An empty selection skips only commands containing `{affected}` and records `no affected packages`.
3. For test output, locate `--- FAIL:` and the following assertion text, then the package result `FAIL\t<pkg>` (Go output may use whitespace instead of a tab). A `[build failed]` result means compilation or test setup failed, not that an assertion failed. Read the compiler's file/line diagnostics. For `panic: test timed out`, read the timeout and goroutine stacks to find the blocked operation; do not simply extend the timeout. Notice truncated output and do not claim to have read the missing part.

The 2026-10-12 observations in `docs/design/role-contracts.md` §0 counted 174 failed gates: core/engine 85, cmd/theora 36, core/policy 16, cmd/structurecheck 15. These are historical observations, not a diagnosis of this failure. Even a frequently failing test needs current evidence.

## Reproduce only the failing path

For a reported test TestX in a repository package, replace the placeholders in:

```text
go test ./<pkg> -run '^TestX$' -count=1
```

The anchors avoid running similarly named tests; `-count=1` avoids cached results. Keep the relevant fixture, subtest, and failure input. For build failures, first correct the reported source error within scope, then run the narrow test.

If the failing package was not changed, still attempt this narrow reproduction before calling it a flake. Check whether the intended contract change explains the failure. A non-reproduction is evidence only for that command and run, not proof that the gate was wrong. Report the original failure, actual reproduction command, exit/output, and any observed flake evidence in summary, following the contract's check-evidence rules.

## Fix the reported policy, not the check

- `TestPolicyForbiddenIdentifiers`: rename the offending identifier or filename and its references. Renaming only the production declaration leaves offending test identifiers behind.
- `structurecheck` hard findings: use the reported function/file identity.
- `TestPolicyLineBudget`: follow the packet's `# Code size budget` instructions. `core/policy` measures token-bearing production lines, package counts, and schema tables.

## Why a non-Go change selected a test package

`cmd/affected/packages.go` parses string literals from each `_test.go`. When no containing Go package is found, a changed file can match a literal full repository-relative path, basename, or containing directory (including any ancestor directory). A basename glob also matches when all directory segments are literals in the same test file. Selection then includes reverse importers; Go changes additionally select core/policy. Thus a Markdown or SQL edit may legitimately select tests that read it. Keep literal paths in such tests so selection can find them; do not remove the reference to avoid running a failing test. The run tool cannot feed stdin to affected with a shell pipe; exercise it through an existing targeted test when necessary.

Sources: `docs/design/role-contracts.md` §0 and §5; DESIGN §3 and §6 (`docs/core/design/03-budgets.md`, `06-gate.md`); `theora.gate.json`; `cmd/affected/packages.go` and `main.go`; `docs/code-structure-policy.md`.
