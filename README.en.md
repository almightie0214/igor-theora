# Igor Theora

[![CI](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml/badge.svg)](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml)

English · [한국어](README.md)

An LLM coding-agent harness for Windows and Linux. The core is being rebuilt; this page stays short until then.

## Source of truth

- Module contracts: [docs/재설계-코어-인터페이스.md](docs/재설계-코어-인터페이스.md)
- Where old features go: [docs/재설계-기능-목록.md](docs/재설계-기능-목록.md)
- Repository rules: [AGENTS.md](AGENTS.md)

## Performance

Measured on 3 unseen tasks sampled randomly from SWE-bench Pro V2 (Ansible Python 3.12, Flipt Go, Element Web TypeScript) on 2026-12-18 (KST), using the same model (`gpt-6.3-astra`, high reasoning effort), Windows local sandbox execution, a 50-minute per-task limit, and official Linux Docker grading images.

| Mode | Tasks Passed | Official Tests Passed | Total Wall Time | Total Input Tokens (incl. cache) | Output Tokens |
|---|---:|---:|---:|---:|---:|
| Theora Chat (auto-approve) | 3 / 3 | 140 / 140 | 18m 06s | 2,474,873 | 42,188 |
| Codex CLI | 2 / 3 | 138 / 140 | 18m 38s | 3,810,660 | 36,400 |
| Theora Task | 2 / 3 | 138 / 140 | 48m 21s | 9,676,812 | 95,909 |

- **Chat mode** targets fast single-session work: in roughly the same wall time as Codex CLI (18m 06s vs. 18m 38s), it used 35.1% fewer total input tokens and passed all 3 tasks (Ansible 48/48, Flipt 10/10, Element Web 82/82), helped by line-range reads, direct edits from search context, batched independent tool calls, background command completion delivery, and per-session Windows private temp directories.
- **Task mode** targets longer, higher-risk work that requires single-implementer-by-default execution (feature + `auto` regression tests together), clean-copy automated checks, independent read-only final review, and safe landing. All 3 tasks above landed without timeouts, and the independent reviewer caught 2 boundary-parsing bugs in Ansible and a default-namespace cache-key bug in Flipt before landing.

### v0.1.4 Task Simplification & Larger Task Measurements

In `v0.1.4`, pre-implementation acceptance-test pinning was removed in favor of **single-implementer-by-default assignment, `wait=true` on `spawn`/`fix`, lightweight fresh fix sessions above 100K tokens, tighter `ask` thresholds with autonomous collaborator repair, and direct `auto`-test execution by the independent read-only final reviewer**. Measured on 2026-12-19 (KST) under the same model (`gpt-6.3-astra`, high reasoning effort), Windows local sandbox, and local official test suites:

| Task (Scale) | Arm | Official Tests | Extra Edge-Case Audit | Total Input Tokens (incl. cache) | Wall Time |
|---|---|---:|---:|---:|---:|
| Element Web voice-broadcast constraints (`check_conflict`, prohibited test edits) | Codex CLI (`trio94`) | 61 / 61 | — | 1,729,478 | 6m 24s |
| Element Web voice-broadcast constraints | Prior Task (pre-pinned) | 61 / 61 | Prohibited expectations preserved | 3,490,171 (96 calls) | 13m 44s |
| Element Web voice-broadcast constraints | **v0.1.4 Task** | **61 / 61** | Prohibited expectations 100% preserved · 1 send-failure sequence bug fixed | **1,781,743** (45 calls · -48.9%) | **10m 07s** (-26.3%) |
| FeatureBench Sphinx C-domain (8 files · 457 LOC) | Codex CLI | 35/35 · 81/81 | 0 / 3 | 2,864,362 | 7m 14s |
| FeatureBench Sphinx C-domain | Theora Chat | 35/35 · 81/81 | 1 / 3 | 4,213,354 (48 calls) | 9m 58s |
| FeatureBench Sphinx C-domain | **v0.1.4 Task** | **35/35 · 81/81** | **3 / 3** (6 real parser/symbol bugs caught by reviewer, 0 `ask`, R1 impl 8m 31s / 3.74M) | 10,564,558 (134 calls) | 24m 07s |
| FeatureBench SymPy `DomainMatrix.nullspace` (18 files · 2,684 LOC) | **Theora Chat** | **70/70 · 16/16** | 1 / 8 | **2,717,354** (-29.1%) | **9m 19s** (-12.8%) |
| FeatureBench SymPy `DomainMatrix.nullspace` | Codex CLI | 70/70 · 16/16 | 1 / 8 | 3,834,370 | 10m 40s |
| FeatureBench SymPy `DomainMatrix.nullspace` | Theora Task (single-impl) | 70/70 · 16/16 | **7 / 8** (quotient-ring, sparse zero-pivot, `QQ[x]` content, zero-matrix `c * P` fixed) | 10,878,686 (112 calls) | 23m 22s |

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
