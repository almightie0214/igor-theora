# Igor Theora

[![CI](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml/badge.svg)](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml)

English · [한국어](README.md)

An LLM coding-agent harness for Windows and Linux. The core is being rebuilt; this page stays short until then.

## Source of truth

- Module contracts: [docs/재설계-코어-인터페이스.md](docs/재설계-코어-인터페이스.md)
- Where old features go: [docs/재설계-기능-목록.md](docs/재설계-기능-목록.md)
- Repository rules: [AGENTS.md](AGENTS.md)

## Performance (`v0.1.5`)

Measured on 2026-12-19 (KST) under Windows local sandbox execution and local official test suites, comparing against **Claude Code (`2.1.353`, `--safe-mode`)** and **Codex CLI** using identical models and `high` reasoning effort. Input tokens include cache.

### A. `claude-opus-5-5` vs. Claude Code (`v0.1.5`)

#### 1. Sphinx C-domain (FeatureBench · 8 files · 457 LOC)

Implement Sphinx C-domain AST, parser, and symbol-tree interfaces. Official tests consist of 35 fail-to-pass (F2P) and 81 pass-to-pass (P2P) tests.

| Harness | Official Tests | Calls | Total Input Tokens | Wall Time |
|---|---:|---:|---:|---:|
| **Theora Chat** | **35/35 · 81/81** | **45** | 4,768,241 | **9m 05s** |
| **Theora Task** | **35/35 · 81/81** | 67 | 5,134,153 | 11m 32s |
| Claude Code | 35/35 · 81/81 | 52 | 4,742,060 | 10m 25s |

- **Beyond official tests**: All three passed every official test (`35/35 · 81/81`). Using `shell` `stdin` for multi-line scripts and 600-line range reads, **Theora Chat** matched Claude Code's input tokens (`4.77M` vs. `4.74M`) while cutting calls by **13.5%** and finishing **1m 20s faster**. **Theora Task** used fewer implementer tokens (`4,419,432` across 51 calls) than Claude Code, and its read-only reviewer ran multi-line `stdin` probes to catch and fix a cross-document `Symbol.clear_doc` data-loss bug where clearing one document deleted child symbols (`A.x`) declared in another document (Claude Code's patch deletes `A.x`).
- **Why it matters**: During incremental Sphinx rebuilds, clearing one document must not wipe out child symbols belonging to other documents or cross-references and inventory entries break silently—a case not covered by the official suite.

#### 2. SymPy `DomainMatrix.nullspace` (FeatureBench · 18 files · 2,684 LOC)

Implement SymPy `DomainMatrix.nullspace` across 18 files. Official tests consist of 70 F2P and 16 P2P tests.

| Harness | Official Tests | Extra Audit | Calls | Total Input Tokens | Wall Time |
|---|---:|---:|---:|---:|---:|
| **Theora Task** | **70/70 · 16/16** | 1 / 8 | **86** | **9,826,688** | **31m 30s** |
| Claude Code | 70/70 · 16/16 | 1 / 8 | 96 | 13,572,008 | 31m 36s |
| Theora Chat | 70/70 · 16/16 | 1 / 8 | 108 | 16,058,770 | 36m 07s |

- **Beyond official tests**: At identical official (`70/70 · 16/16`) and extra mathematical audit (`1/8`) scores, **Theora Task**—including its orchestrator (2 calls) and independent reviewer (10 calls)—used **27.6% fewer total input tokens (-3.75M)**, **10.4% fewer calls**, fewer output tokens (`87,901` vs. `92,920`), and slightly less wall time than Claude Code. Theora Chat took 18.3% more input tokens on this run due to fine-grained shell turns.
- **Why it matters**: Like-for-like efficiency comparison at identical quality on an 18-file feature implementation, noting that single-run (`n=1`) variance on large tasks is substantial.

---

### B. `gpt-6.3-astra` vs. Codex CLI (`v0.1.4`)

#### 1. Element Web voice-broadcast constraints (SWE-bench Pro V2)

Implement voice-broadcast `last_chunk_sequence` reporting and start pre-condition checks while honoring an explicit constraint not to edit existing test expectations.

| Harness | Official Tests | Calls | Total Input Tokens | Wall Time |
|---|---:|---:|---:|---:|
| **Theora Task** | **61 / 61** | 45 | 1,781,743 | 10m 07s |
| Codex CLI | 61 / 61 | — | 1,729,478 | 6m 24s |

- **Beyond official tests**: Both harnesses passed all 61 official tests and preserved the locked test expectations. However, Codex CLI incremented `++this.lastChunkSequence` *before* sending a chunk and did not serialize overlapping chunk uploads. Acting on its independent reviewer's finding, **Theora Task** updated the sequence only after `sendMessage` succeeds and serialized overlapping uploads so `stop()` waits for pending sends.
- **Why it matters**: Official Jest mocks only exercise a single happy-path send, so they miss this bug. On a real network failure or overlapping upload, Codex CLI's implementation reports an unsent chunk number as `last_chunk_sequence` in the broadcast state event, violating the Matrix voice-broadcast sequence invariant.

#### 2. Sphinx C-domain (FeatureBench · 8 files · 457 LOC)

| Harness | Official Tests | Extra Audit | Calls | Total Input Tokens | Wall Time |
|---|---:|---:|---:|---:|---:|
| **Theora Task** | **35/35 · 81/81** | **3 / 3** | 134 | 10,564,558 | 23m 59s |
| Theora Chat | 35/35 · 81/81 | 1 / 3 | 48 | 4,213,354 | 9m 58s |
| Codex CLI | 35/35 · 81/81 | 0 / 3 | — | 2,864,362 | 7m 14s |

- **Beyond official tests**: All three passed every official test (`35/35 · 81/81`), but diverged on 3 edge-case invariants outside the official suite:
  1. Trailing semicolon and leftover token handling (`Handle; extra`) — failed on Codex CLI & Theora Chat, **passed on Theora Task**
  2. Rejecting unbalanced parentheses/brackets (`Red = ( ;`, `int x = ) ;`, `int[)]`) — failed on Codex CLI & Theora Chat, **passed on Theora Task**
  3. Preserving child symbols owned by other documents in `Symbol.clear_doc` — failed on Codex CLI, **passed on Theora Chat & Theora Task**
  - Theora Task's independent reviewer also caught and fixed pointer-signature whitespace mismatches (`int *const p` vs. `int *const`), cross-document `Symbol.merge_with` ID collisions, and `sizeof(1)` parsing failures.
- **Why it matters**: These are core C-grammar and Sphinx incremental-build invariants, not synthetic checks.

#### 3. SymPy `DomainMatrix.nullspace` (FeatureBench · 18 files · 2,684 LOC)

| Harness | Official Tests | Extra Audit | Calls | Total Input Tokens | Wall Time |
|---|---:|---:|---:|---:|---:|
| **Theora Chat** | **70/70 · 16/16** | 1 / 8 | 32 | **2,717,354** | **9m 19s** |
| Codex CLI | 70/70 · 16/16 | 1 / 8 | — | 3,834,370 | 10m 40s |

- **Beyond official tests**: At identical official (`70/70 · 16/16`) and extra-audit (`1/8`) scores, **Theora Chat** used **29.1% fewer total input tokens** and finished **12.8% faster** than Codex CLI.
- **Why it matters**: Pure harness efficiency at equal output quality under the same model and grading harness.

### Modes summary

- **Chat mode**: Built for fast single-session work using 600-line range reads, direct edits from search context, batched independent tool calls, `shell` `stdin` multi-line scripting, and background command completion delivery.
- **Task mode**: Runs single-implementer-by-default execution, clean-copy automated checks, direct test execution and `stdin` adversarial probing by an independent read-only final reviewer, and safe landing.
- Results are from small task samples and vary by task, model, and repository. Use `theora measure <transcript.jsonl>` to inspect per-session latency and token usage.

## Build and check

Requires Go and Node.js. The sandbox uses Windows-native srt.

```powershell
npm --prefix web ci
npm --prefix web run build
go build ./...
go vet ./...
go run ./cmd/structurecheck -root .
go test -count=1 -timeout=0 ./...
```

## Commands

The home is `THEORA_HOME`, or the parent of `<home>\bin\` holding the executable. Secrets live in `~/.theora/secrets`.

```text
theora console [--port N] | console link | task add <file> [T-number] | run <task-id> | status [task-id] | tell <task-id> <text…> | login <provider> | models [provider]
```
