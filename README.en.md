# Igor Theora

[![CI](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml/badge.svg)](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml)

English · [한국어](README.md)

**A local harness for Agentic Software Engineering.** Theora combines Hybrid Code GraphRAG for task context with LLM execution governance that separates design, implementation, verification, and integration.

## What & Why

Naive coding-agent loops drift beyond scope, skip checks, accumulate stale context, retry indefinitely, and introduce regressions. Theora controls execution through a Goal's Task DAG, isolated worktrees, independent review, recorded checks, and explicit pause conditions. People define the outcome, verification criteria, and decisions that need their input.

It targets **any Git repository**: Go, TypeScript/JavaScript, Python, Rust, and others through repository-specific build/test commands. One host manages multiple projects. Language-independent orchestration is distinct from AST support, which covers Go, TS/JS, and Python.

## Architecture & Pipeline

```mermaid
flowchart LR
    D["Design Chat<br/>Read-only · Attachments · Independent design review"] --> S["Task DAG Scheduler"]
    S --> I["Isolated Worktree<br/>Implementer"]
    I --> C["Candidate Checks<br/>2a base/candidate regression"]
    C --> R["Independent Reviewer<br/>+ cause root-cause check"]
    R --> G["Selective / Full Gate"]
    G --> M["Serialized Non-Force Merge"]
    M --> F["Final goal_review<br/>Full-suite Gate"]
    F --> W["Async Wiki Update<br/>librarian"]
```

Findings and failed checks return to a repair round. During implementation, `cause` checks whether findings submitted as fixed have been resolved at their root. The engine serializes integration and non-force upstream publication per project. Goals with two or more implementation Tasks receive a final `goal_review`; wiki updates are optional and asynchronous.

## 3-Layer Context & RAG Architecture

1. **Agentic Wiki RAG — `librarian`.** Incrementally updates `docs/wiki/index.md` and its `[[wikilink]]` knowledge graph after Goal merges. `Wiki-Base` and `Wiki-Goals` Git trailers track coverage. The wiki guides navigation; **code remains authoritative**.
2. **Hybrid Code GraphRAG.** [`core/codegraph`](core/codegraph) builds declaration-level AST call/reference graphs for Go, TS/JS, and Python. [`relevant_graph.go`](core/engine/relevant_graph.go) expands one-hop neighboring files. Depending on pool size, [`relevant.go`](core/engine/relevant.go) and [`retrieval_rank.go`](core/engine/retrieval_rank.go) rerank with switchable `embedding` similarity or `decision` (`Judge`) probability scores in [0,1]. Empirical calibration of these probabilities is unverified. `Read`/`Edited`/`Unused`/`Missed` and `graph_expanded` close the telemetry loop between retrieval and use, supporting Retrieval Precision/Recall analysis. It supplies usage proxies, not ground-truth labels or automatic training.
3. **Multimodal Visual UI Gate.** [`uicheck`](cmd/theora/uicheck.go) sends Theora console screenshots to `Judge.NoulsImages`; `--calibrate` contrasts clean and defective screens. **All default questions currently have failure blocking disabled.** Captures and scores do not establish enforced UI regression coverage or visual verification for every target application.

## Execution Governance & Trust Boundary

| Boundary | Current behavior |
| --- | --- |
| Designer | `read_file`/`list_dir`/`search` stay inside the project checkout. Uses `goal_show`/`project_list` and attachments; no arbitrary PC writes or command execution. Claude CLI native tools are disabled. Draft saving and registration use managed design actions. |
| Implementer | Theora file writes stay inside the Task worktree. Default `ReadDeny`: `~/.theora/secrets/`, `~/.ssh`, `~/.aws`, `~/.gnupg`, `~/.codex`, `~/.claude`. `tools.outside_read_off: true` disables all outside reads. |
| Progress and cost | Both gate and candidate checks use `RunIdleTimeout` plus an injected `Clock`. `limits.max_split_depth` counts applied splits across a Goal; `limits.goal_budget_usd` checks recorded spend. Limits pause work with an inbox handoff notice. Both default to 0 (unlimited); spend checks are not real-time billing caps. |
| Final verification | Both direct PASS and repair paths of `goal_review` run the configured full suite with `--all` semantics, backing up selective Task tests. No gate definition means skipped checks, not verification. |
| Storage | Schema v5. Writable Open upgrades from v4 through consecutive steps after taking a WAL-safe backup. All steps commit in one transaction after integrity and FK checks, or roll back on failure. Unsupported older and newer databases are rejected. |

**This is not an OS sandbox for untrusted repositories or scripts.** Commands and external CLIs execute with the user's OS permissions; file-tool restrictions do not contain their entire execution.

## Quick Start & Commands

Build: Go 1.26+, Node.js 24+. Run: Git 2.36+, a provider account. Windows example; omit `.exe` on Linux/macOS.

```powershell
npm --prefix web ci
npm --prefix web run build
go build -o .theora/bin/theora.exe ./cmd/theora
.theora/bin/theora.exe project add "<absolute target repository path>" --name "<name>"
.theora/bin/theora.exe login --provider codex
.theora/bin/theora.exe run --project "<absolute target repository path>"
```

`project add` can create `.gitignore` and a gate draft, commit those changes, and publish them upstream. Without a remote, it creates a local bare remote. Review the generated gate.

At `http://127.0.0.1:7470/`, configure provider/model/effort separately for required roles `implementer` and `reviewer`; no default model is supplied. Design chat proceeds through draft, independent design review, and a human registration request. A cold `run` without `--start` waits with no Tasks selected; chat registration selects its new Tasks.

Below, `theora` denotes the built binary. Run in the target checkout or add `--project "<path>"`.

| Purpose | Command |
| --- | --- |
| CLI registration and start | `theora goal add <goal.json>` → `theora start G-1` |
| Stop and direct | `theora stop G-1` · `theora task tell G-1/T-1 "<instruction>"` |
| Inspect | `theora status G-1` · `theora log G-1/T-1` · `theora usage G-1` |
| Design, checks, help | `theora goal show G-1 --design` · `theora gate --all` · `theora help` |
| Database management | `theora db backup [--out <path>]` · `theora db migrate` · `theora db restore <backup-path>` |

Database commands default to the current project; choose `--project <dir>` or `--home`, never both. `backup` preserves the schema version and includes committed WAL contents. Default backups are named `<db>.bak-v<version>-<UTC-timestamp>`; existing output files are not overwritten. `migrate` and writable Open during `run` share the same upgrade pipeline. Read-only access instead asks you to migrate. Future versions require updating the version constant and schema, then appending consecutive migration steps.

Stop both the engine and console before `restore`; `theora stop` alone does not exit those processes. Restore validates and stages the backup, takes a safety snapshot of the existing database, cleans WAL/SHM files, and atomically replaces the database. It retains the backup's schema version: run `db migrate` to upgrade again after restoring v4. Database backups do not include project files, settings, or credentials.

Registration, request acceptance, and closing are not completion. Check every Task's `done`, `MERGED_COMMIT`, upstream, and actual outcome. JSON, settings, and recovery: [DESIGN](docs/core/DESIGN.md) and [operator brief](docs/core/OPERATOR-BRIEF.md).

## Verification & Benchmarks

[CI](.github/workflows/ci.yml) runs on both `ubuntu-latest` and `windows-latest`: `go build ./...`, `go vet ./...`, `structurecheck`, Go tests (`-race` for selected core packages plus all remaining packages on Linux, full `go test ./...` on Windows), and Web typecheck, lint, unit tests, and build. It does not run every Go package under `-race` or verify UI behavior with live accounts.

[`benchmarks/swebench/`](benchmarks/swebench/) contains a prepared, locally unit-tested harness for data preparation, patch extraction, and official evaluation integration. **Live Docker + Provider SWE-bench runs remain a separate, unverified evaluation step. No benchmark scores or solve rates are claimed.**

[Design](docs/core/DESIGN.md) · [Operations](docs/core/OPERATOR-BRIEF.md) · [Structure policy](docs/code-structure-policy.md) · [Wiki](docs/wiki/index.md)
