# Igor Theora

[![CI](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml/badge.svg)](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml)

English · [한국어](README.md)

An LLM coding-agent harness for Windows. The core is being rebuilt; this page stays short until then.

## Source of truth

- Module contracts: [docs/재설계-코어-인터페이스.md](docs/재설계-코어-인터페이스.md)
- Where old features go: [docs/재설계-기능-목록.md](docs/재설계-기능-목록.md)
- Repository rules: [AGENTS.md](AGENTS.md)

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
