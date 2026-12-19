# Igor Theora

[![CI](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml/badge.svg)](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml)

English · [한국어](README.md)

An LLM coding-agent harness for Windows and Linux. The core is being rebuilt; this page stays short until then.

## Source of truth

- Module contracts: [docs/재설계-코어-인터페이스.md](docs/재설계-코어-인터페이스.md)
- Where old features go: [docs/재설계-기능-목록.md](docs/재설계-기능-목록.md)
- Repository rules: [AGENTS.md](AGENTS.md)

## Performance (`v0.1.4`)

Measured on 2026-12-19 (KST) against Codex CLI using the same model (`gpt-6.3-astra`, high reasoning effort), Windows local sandbox execution, and local official test suites. Input tokens include cache.

### 1. Element Web voice-broadcast constraints (SWE-bench Pro V2)

Implement voice-broadcast `last_chunk_sequence` reporting and start pre-condition checks while honoring an explicit constraint not to edit existing test expectations.

| Harness | Official Tests | Calls | Total Input Tokens | Wall Time |
|---|---:|---:|---:|---:|
| **Theora Task** | **61 / 61** | 45 | 1,781,743 | 10m 07s |
| Codex CLI | 61 / 61 | — | 1,729,478 | 6m 24s |

- **Beyond official tests**: Both harnesses passed all 61 official tests and preserved the locked test expectations. However, Codex CLI incremented `++this.lastChunkSequence` *before* sending a chunk and did not serialize overlapping chunk uploads. Acting on its independent reviewer's finding, **Theora Task** updated the sequence only after `sendMessage` succeeds and serialized overlapping uploads so `stop()` waits for pending sends.
- **Why it matters**: Official Jest mocks only exercise a single happy-path send, so they miss this bug. On a real network failure or overlapping upload, Codex CLI's implementation reports an unsent chunk number as `last_chunk_sequence` in the broadcast state event, violating the Matrix voice-broadcast sequence invariant.

### 2. Sphinx C-domain (FeatureBench · 8 files · 457 LOC)

Implement Sphinx C-domain AST, parser, and symbol-tree interfaces. Official tests consist of 35 fail-to-pass (F2P) and 81 pass-to-pass (P2P) tests.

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
- **Why it matters**: These are core C-grammar and Sphinx incremental-build invariants, not synthetic checks. If clearing `types` wipes out `Point.x` declared in `members`, cross-document symbol lookups break during incremental rebuilds; accepting malformed brackets lets invalid C declarations render silently.

### 3. SymPy `DomainMatrix.nullspace` (FeatureBench · 18 files · 2,684 LOC)

Implement SymPy `DomainMatrix.nullspace` across 18 files. Official tests consist of 70 F2P and 16 P2P tests.

| Harness | Official Tests | Extra Audit | Calls | Total Input Tokens | Wall Time |
|---|---:|---:|---:|---:|---:|
| **Theora Chat** | **70/70 · 16/16** | 1 / 8 | 32 | **2,717,354** | **9m 19s** |
| Codex CLI | 70/70 · 16/16 | 1 / 8 | — | 3,834,370 | 10m 40s |

- **Beyond official tests**: At identical official (`70/70 · 16/16`) and extra-audit (`1/8`) scores, **Theora Chat** used **29.1% fewer total input tokens** and finished **12.8% faster** than Codex CLI.
- **Why it matters**: This isolates pure harness efficiency at equal output quality under the same model and grading harness—driven by line-range reads, direct edits from search context, batched independent tool calls, and background command completion delivery.

### Modes summary

- **Chat mode**: Built for fast single-session work, reducing exploration tokens and latency on wide multi-file repositories like SymPy.
- **Task mode**: Runs single-implementer-by-default execution, clean-copy automated checks, direct test execution by an independent read-only final reviewer, and safe landing—suited for higher-risk tasks where protocol and edge-case bugs missed by official tests matter.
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
