---
description: Use in a fix round whose Round message contains gate output.
---
# Diagnose the first gate failure

This guidance adds no tools, permissions, or editable paths. Follow the Task and role contract, including DESIGN §3.5 for adjacent changes. The engine runs the merge gate; do not take over candidate capture or integration.

## Read the evidence before editing

1. Read the Round message's gate output and numbered findings. Inspect the committed `theora.gate.json` in the target tree, not an assumed global gate. In this repository the order is affected selection (`go run ./cmd/affected`), `go build ./...`, `go vet ./...`, `go test {affected} -count=1 -timeout=25m`, then `go run ./cmd/structurecheck -root .`.
2. Find the first command with a nonzero exit. DESIGN §6 stops there: later commands were not run, not passed. If affected selection fails, diagnose that error; the engine does not replace it with the full suite. An empty selection skips only commands containing `{affected}` and records `no affected packages`.
3. For test output, locate `--- FAIL:` and the following assertion text, then the package result `FAIL\t<pkg>` (Go output may use whitespace instead of a tab). A `[build failed]` result means compilation or test setup failed, not that an assertion failed. Read the compiler's file/line diagnostics. For `panic: test timed out`, read the timeout and goroutine stacks to find the blocked operation; do not simply extend the timeout. Notice truncated output and do not claim to have read the missing part.

The 2026-10-12 observations in `docs/design/role-contracts.md` §0 counted 174 failed gates: core/engine 85, cmd/theora 36, core/policy 16, cmd/structurecheck 15. These are historical observations, not a diagnosis of this failure. Even a frequently failing test needs current evidence.

## Reproduce only the failing path

Use the run tool with an argv array allowed by this run's `run_allow`; no shell, pipes, or changes to the allowlist. For a reported test TestX in a repository package, replace the placeholders in:

```text
go test ./<pkg> -run '^TestX$' -count=1
```

The anchors avoid running similarly named tests; `-count=1` avoids cached results. Keep the relevant fixture, subtest, and failure input. For build failures, first correct the reported source error within scope, then run the narrow test. Do not rerun whole-repository build, vet, formatting, or tests yourself merely to duplicate the engine gate.

If the failing package was not changed, still attempt this narrow reproduction before calling it a flake. Check whether the intended contract change explains the failure. A non-reproduction is evidence only for that command and run, not proof that the gate was wrong. Report the original failure, actual reproduction command, exit/output, and any observed flake evidence in submit notes. Do not edit unrelated tests, delete or skip tests, relax assertions, or change `theora.gate.json` to hide a failure. Apply only the permitted adjacent changes; ask_user for a genuine out-of-scope decision.

## Fix the reported policy, not the check

- `TestPolicyForbiddenIdentifiers`: rename the offending identifier or filename and its references. DESIGN §3.2 checks forbidden substrings case-insensitively, including test function names. Do not use `t.Helper()`. Renaming only the production declaration leaves offending test identifiers behind.
- `structurecheck` hard findings: use the reported function/file identity. Production files have a 600 logical-line hard limit, test files 900; functions have 100 logical lines, complexity 15, and nesting depth 4. Split at a real responsibility boundary, not into forwarding wrappers or arbitrary numbered files. Run `go run ./cmd/structurecheck -root <package directory>` after a package change (or the Task's explicitly requested root).
- `TestPolicyLineBudget`: DESIGN §3.1 makes `theora.budget.json` the authority. When an intended change hits that ceiling, raise the affected value to the measured count in the same Task, retaining the measurements in the report; do not guess padding or weaken the policy. `core/policy` measures token-bearing production lines, package counts, and schema tables. This budget update does not waive function/file structure limits or authorize extra behavior.

## Why a non-Go change selected a test package

`cmd/affected/packages.go` parses string literals from each `_test.go`. When no containing Go package is found, a changed file can match a literal full repository-relative path, basename, or containing directory (including any ancestor directory). A basename glob also matches when all directory segments are literals in the same test file. Selection then includes reverse importers; Go changes additionally select core/policy. Thus a Markdown or SQL edit may legitimately select tests that read it. Keep literal paths in such tests so selection can find them; do not remove the reference to avoid running a failing test. The run tool cannot feed stdin to affected with a shell pipe; exercise it through an existing targeted test when necessary.

After fixing the cause, run the tests you wrote or changed narrowly and report only checks actually executed. Inspect diff/status and submit each numbered finding's disposition exactly once. A gate-only Round without findings needs no invented findings.

Sources: `docs/design/role-contracts.md` §0 and §5; DESIGN §3 and §6 (`docs/core/design/03-budgets.md`, `06-gate.md`); `theora.gate.json`; `cmd/affected/packages.go` and `main.go`; `docs/code-structure-policy.md`.
