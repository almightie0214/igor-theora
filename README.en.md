# Igor Theora

[![CI](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml/badge.svg)](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml)

English · [한국어](README.md)

An LLM coding-agent harness for Windows and Linux. The core is being rebuilt; this page stays short until then.

## Source of truth

- Module contracts: [docs/재설계-코어-인터페이스.md](docs/재설계-코어-인터페이스.md)
- Where old features go: [docs/재설계-기능-목록.md](docs/재설계-기능-목록.md)
- Repository rules: [AGENTS.md](AGENTS.md)

## Performance (`v0.1.4`)

Measured on 2026-12-19 (KST) against Codex CLI using the same model (`gpt-6.3-astra`, high reasoning effort), Windows local sandbox execution, and local official test suites. Input tokens include cache, and counts in parentheses are model requests.

### 1. Element Web voice-broadcast constraints (SWE-bench Pro V2 · existing test expectations locked)

| Harness | Official Tests | Summary | Total Input Tokens (Calls) | Wall Time |
|---|---:|---|---:|---:|
| **Theora Task** | **61 / 61** | Locked expectations 100% preserved · 1 send-failure sequence bug fixed | 1,781,743 (45) | 10m 07s |
| Codex CLI | 61 / 61 | Passed official tests | 1,729,478 | 6m 24s |

### 2. Sphinx C-domain (FeatureBench · 8 files · 457 LOC)

| Harness | Official Tests (F2P · P2P) | Edge-Case Audit | Summary | Total Input Tokens (Calls) | Wall Time |
|---|---:|---:|---|---:|---:|
| **Theora Task** | **35/35 · 81/81** | **3 / 3** | Independent reviewer caught & fixed 6 parser/symbol bugs | 10,564,558 (134) | 23m 59s |
| Theora Chat | 35/35 · 81/81 | 1 / 3 | Passed official tests · 1 extra edge case passed | 4,213,354 (48) | 9m 58s |
| Codex CLI | 35/35 · 81/81 | 0 / 3 | Passed official tests · 0 extra edge cases passed | 2,864,362 | 7m 14s |

### 3. SymPy `DomainMatrix.nullspace` (FeatureBench · 18 files · 2,684 LOC)

| Harness | Official Tests (F2P · P2P) | Edge-Case Audit | Summary | Total Input Tokens (Calls) | Wall Time |
|---|---:|---:|---|---:|---:|
| **Theora Chat** | **70/70 · 16/16** | 1 / 8 | 29.1% fewer input tokens & 12.8% faster than Codex CLI | **2,717,354** (32) | **9m 19s** |
| Codex CLI | 70/70 · 16/16 | 1 / 8 | Passed official tests | 3,834,370 | 10m 40s |

- **Chat mode** targets fast single-session work with line-range reads, direct edits from search context, batched independent tool calls, background command completion delivery, and per-session Windows private temp directories.
- **Task mode** targets higher-risk work with single-implementer-by-default execution (feature + automated regression tests together), clean-copy automated checks, independent read-only final review with direct test execution, and safe landing.
- Results are from small task samples and vary by task, model, and repository. FeatureBench `Official Tests (F2P · P2P)` lists fail-to-pass and pass-to-pass counts. Use `theora measure <transcript.jsonl>` to inspect per-session latency and token usage.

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
