# Igor Theora

[![CI](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml/badge.svg)](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml)

English · [한국어](README.md)

An LLM coding-agent harness for Windows. The core is being rebuilt; this page stays short until then.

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
- **Task mode** targets longer, higher-risk work that requires pinned acceptance tests, orchestrated implementation, independent read-only review, and automated verification before landing. All 3 tasks landed without timeouts, and the independent reviewer caught 2 boundary-parsing bugs in Ansible and a default-namespace cache-key bug in Flipt before landing.
- Results are from a 3-task random sample and vary by task, model, and repository. Use `theora measure <transcript.jsonl>` to inspect per-session latency and token usage.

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
