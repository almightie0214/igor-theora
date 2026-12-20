# Igor Theora

[![CI](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml/badge.svg)](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml)

English · [한국어](README.md)

An LLM coding-agent harness for Windows and Linux. The core is being rebuilt; this page stays short until then.

## Source of truth

- Module contracts: [docs/재설계-코어-인터페이스.md](docs/재설계-코어-인터페이스.md)
- Where old features go: [docs/재설계-기능-목록.md](docs/재설계-기능-목록.md)
- Repository rules: [AGENTS.md](AGENTS.md)

## Performance (`v0.1.6`)

Measured on 2026-12-20 (KST) under Windows local sandbox (Git Bash) execution and local official test suites, comparing against **Codex CLI** and **Claude Code (`2.1.353`, `--safe-mode`)** using identical models and `high` reasoning effort. Input tokens include cache.

### A. `gpt-6.3-astra` vs. Codex CLI (`v0.1.6`)

#### 1. Sphinx C-domain (FeatureBench · 8 files · 457 LOC)

Implement Sphinx C-domain AST, parser, and symbol-tree interfaces. Official tests consist of 35 fail-to-pass (F2P) and 81 pass-to-pass (P2P) tests.

| Harness | Official Tests | Extra Audit | Calls | Total Input Tokens | Wall Time |
|---|---:|---:|---:|---:|---:|
| **Theora Task** | **35/35 · 81/81** | **3 / 3** | 85 | 6,443,290 | 23m 27s |
| **Theora Chat** | **35/35 · 81/81** | 0 / 3 | **26** | **2,082,417** | 7m 39s |
| Codex CLI | 35/35 · 81/81 | 0 / 3 | — | 2,864,362 | **7m 14s** |

- **Beyond official tests**: All three passed every official test (`35/35 · 81/81`). **Theora Chat** used **27.3% fewer total input tokens** than Codex CLI, while **Theora Task** passed all 3 edge-case invariants outside the official suite:
  1. Trailing semicolon and leftover token handling (`Handle; extra`) — failed on Codex CLI & Theora Chat, **passed on Theora Task**
  2. Rejecting unbalanced parentheses/brackets (`Red = ( ;`, `int x = ) ;`, `int[)]`) — failed on Codex CLI & Theora Chat, **passed on Theora Task**
  3. Preserving child symbols owned by other documents in `Symbol.clear_doc` — failed on Codex CLI & Theora Chat, **passed on Theora Task**
  - Theora Task's independent reviewer caught and fixed **9** parser and symbol-tree defects in total, including callback parameter signature collisions, cross-document `Symbol.merge_with`/`direct_lookup` leaks, stale symbols left after duplicate-parameter errors, and malformed operator expressions.
- **Why it matters**: These are core C-grammar and Sphinx incremental-build invariants, not synthetic checks.

#### 2. SymPy `DomainMatrix.nullspace` (FeatureBench · 18 files · 2,684 LOC)

Implement SymPy `DomainMatrix.nullspace` across 18 files. Official tests consist of 70 F2P and 16 P2P tests.

| Harness | Official Tests | Extra Audit | Calls | Total Input Tokens | Wall Time |
|---|---:|---:|---:|---:|---:|
| **Theora Task** | **70/70 · 16/16** | **7 / 8** | 67 | 5,004,069 | 20m 35s |
| **Theora Chat** | **70/70 · 16/16** | 1 / 8 | **24** | **2,374,632** | **8m 33s** |
| Codex CLI | 70/70 · 16/16 | 1 / 8 | — | 3,834,370 | 10m 40s |

- **Beyond official tests**: All three passed every official test (`70/70 · 16/16`). At equal quality (`1/8`), **Theora Chat** used **38.1% fewer total input tokens** and finished **2m 07s faster** than Codex CLI. At only **1.3x** Codex CLI's input tokens, **Theora Task**'s independent reviewer caught and fixed **8** mathematical edge-case defects (unordered quotient-ring `nullspace`, explicit sparse zeros, `EX` domain `c * P == A`, non-GCD zero-matrix errors, order-independent `QQ[x]` `content`), raising the extra-audit score from **`1/8` to `7/8`**.
- **Why it matters**: Official tests mostly cover well-behaved `ZZ`/`QQ` matrices, whereas SymPy's domain system requires `A * N.T == 0` and `c * P == A` to hold across quotient rings, `EX`, sparse zeros, and polynomial domains.

---

### B. `claude-opus-5-5` vs. Claude Code (`v0.1.6`)

#### 1. Sphinx C-domain (FeatureBench · 8 files · 457 LOC)

| Harness | Official Tests | Calls | Total Input Tokens | Wall Time |
|---|---:|---:|---:|---:|
| **Theora Chat** | **35/35 · 81/81** | 52 | **4,421,891** | **9m 56s** |
| Claude Code | 35/35 · 81/81 | 52 | 4,742,060 | 10m 25s |

- **Beyond official tests**: Both passed every official test (`35/35 · 81/81`). With Windows Git Bash and omitted Claude thinking summaries (`thinking.display: "omitted"`), **Theora Chat** used **6.8% fewer total input tokens** and finished **29s faster** than Claude Code.
- **Why it matters**: Like-for-like single-session efficiency comparison under identical model and grading conditions.

#### 2. SymPy `DomainMatrix.nullspace` (FeatureBench · 18 files · 2,684 LOC)

| Harness | Official Tests | Extra Audit | Calls | Total Input Tokens | Wall Time |
|---|---:|---:|---:|---:|---:|
| **Theora Task** | **70/70 · 16/16** | 1 / 8 | **94** | 13,821,177 | 34m 31s |
| Claude Code | 70/70 · 16/16 | 1 / 8 | 96 | **13,572,008** | **31m 36s** |

- **Beyond official tests**: Both matched on official (`70/70 · 16/16`) and extra-audit (`1/8`) scores. Including its orchestrator (2 calls) and independent reviewer (8 calls, 3m 14s), **Theora Task** used fewer total calls than Claude Code (`94` vs. `96`) with zero `shell_output` polling loops and clean auto-landing under the reviewer's 180s default command timeout.
- **Why it matters**: Large single-run (`n=1`) benchmarks carry high exploration variance; this confirms multi-agent verification overhead remains close to single-agent cost under the same model.

### Modes summary

- **Chat mode**: Built for fast single-session work using a Git Bash (`bash.exe`) sandbox shell on Windows, 600-line range reads, direct edits from search context, batched independent tool calls, `shell` `stdin` multi-line scripting, and line-buffered background command delivery.
- **Task mode**: Runs single-implementer-by-default execution, clean-copy automated checks, direct targeted test execution and `stdin` adversarial probing by an independent read-only final reviewer (with a 180s default command timeout), and safe landing.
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
