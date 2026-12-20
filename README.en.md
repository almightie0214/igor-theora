# Igor Theora

[한국어](README.md) · English · [Performance](#performance) · [Download for Windows](https://github.com/almightie0214/igor-theora/releases) · [Build from source](#build-from-source)

Theora lets you work with AI models to read, edit, and test code in a local project. Use the Windows app or open the console in a browser on Windows or Linux.

- **Chat** lets you ask questions, request edits, and inspect the results as you go.
- **Task** takes a goal and acceptance criteria. An orchestrator splits up the work, implementers edit the code, and an independent reviewer checks the result. After checks and review pass on a separate copy, Theora **automatically updates the target branch and pushes to `origin` if configured**.

## Performance

Theora `v0.1.6` · FeatureBench · Windows · `high` reasoning effort · December 20, 2026 (Korea Standard Time)

The official suite checks whether previously failing tests now pass (**feature tests**) and previously passing tests still pass (**regression tests**).

**Extra checks** evaluate the finished code on cases outside the official suite. Each method faced the same checks for a given task.

- **Sphinx (3 checks)** · Separate trailing text from a C declaration, reject mismatched brackets, and preserve entries defined in other documents when clearing one document.
- **SymPy (8 checks)** · Examples include checking that storing zeros explicitly in a sparse matrix gives correct results and that matrix identities still hold when entries are polynomials.

![All methods passed the official tests. With Astra, Codex CLI and Chat each passed one of 11 extra checks and Task passed ten. With Opus, each method passed one.](docs/assets/benchmark-input-en.svg)

<details>
<summary>Pass criteria and results by method</summary>

- **Sphinx** · The parser must keep `extra` separate from the declaration in `Handle; extra` and reject `int[)]`. Clearing one document must preserve child symbols defined in other documents.
- **SymPy** · When the rows of `N` form a basis for the nullspace of `A`, they must satisfy `A * N.T == 0`. Only aggregate results are available for the eight extra checks.

The comparison tools were Codex CLI on `gpt-6.3-astra` and Claude Code `2.1.353` (`--safe-mode`) on `claude-opus-5-5`. Each tool’s input token count on the same task sets the 100% baseline. Counts include cached input. A dash indicates a missing call count.

| Model · Task | Check or metric | Comparison tool | Theora Chat | Theora Task |
|:---|:---|---:|---:|---:|
| **Astra · Sphinx** | New functionality | Pass 35/35 | Pass 35/35 | Pass 35/35 |
|  | Existing behavior | Pass 81/81 | Pass 81/81 | Pass 81/81 |
|  | Separate trailing text from a declaration | Fail | Fail | **Pass** |
|  | Reject mismatched brackets | Fail | Fail | **Pass** |
|  | Preserve child symbols in other documents | Fail | Fail | **Pass** |
|  | Extra checks | 0 passed · 3 failed | 0 passed · 3 failed | 3 passed · 0 failed |
|  | Input tokens | 2,864,362 (100%) | **2,082,417** (72.7%) | 6,443,290 (224.9%) |
|  | Time (mm:ss) | **07:14** | 07:39 | 23:27 |
|  | Model calls | — | 26 | 85 |
|  | Input tokens per call | — | 80,093 | 75,803 |
| **Astra · SymPy** | New functionality | Pass 70/70 | Pass 70/70 | Pass 70/70 |
|  | Existing behavior | Pass 16/16 | Pass 16/16 | Pass 16/16 |
|  | Extra checks | 1 passed · 7 failed | 1 passed · 7 failed | 7 passed · 1 failed |
|  | Input tokens | 3,834,370 (100%) | **2,374,632** (61.9%) | 5,004,069 (130.5%) |
|  | Time (mm:ss) | 10:40 | **08:33** | 20:35 |
|  | Model calls | — | 24 | 67 |
|  | Input tokens per call | — | 98,943 | 74,688 |
| **Opus · Sphinx** | New functionality | Pass 35/35 | Pass 35/35 | Pass 35/35 |
|  | Existing behavior | Pass 81/81 | Pass 81/81 | Pass 81/81 |
|  | Separate trailing text from a declaration | Fail | Fail | Fail |
|  | Reject mismatched brackets | Fail | Fail | Fail |
|  | Preserve child symbols in other documents | Fail | Fail | Fail |
|  | Extra checks | 0 passed · 3 failed | 0 passed · 3 failed | 0 passed · 3 failed |
|  | Input tokens | 4,742,060 (100%) | **4,421,891** (93.2%) | 4,901,316 (103.4%) |
|  | Time (mm:ss) | 10:25 | **09:56** | 10:13 |
|  | Model calls | 52 | 52 | 57 |
|  | Input tokens per call | 91,193 | 85,036 | 85,988 |
| **Opus · SymPy** | New functionality | Pass 70/70 | Pass 70/70 | Pass 70/70 |
|  | Existing behavior | Pass 16/16 | Pass 16/16 | Pass 16/16 |
|  | Extra checks | 1 passed · 7 failed | 1 passed · 7 failed | 1 passed · 7 failed |
|  | Input tokens | 13,572,008 (100%) | **10,863,542** (80.0%) | 13,821,177 (101.8%) |
|  | Time (mm:ss) | 31:36 | **28:20** | 34:31 |
|  | Model calls | 96 | 89 | 94 |
|  | Input tokens per call | 141,375 | 122,062 | 147,034 |

</details>

## Get started

On Linux, [build from source](#build-from-source), open the console, and continue from step 3.

1. On 64-bit Windows, download `Theora-<version>-x64.exe` from [Releases](https://github.com/almightie0214/igor-theora/releases). Verify the source before running the unsigned installer.
2. Start the installer as a regular user. Sandbox registration requires administrator approval. **On shared PCs, turn off profile reading (`프로필 읽기 허용`)** to keep other users’ sandboxes from reading credentials in your configuration files. Open **Theora** from the Start menu.
3. In **Settings → Accounts → Add account** (`설정 → 계정 → 계정 추가`), connect your model provider.
4. Enable a model under **Settings → Models** (`설정 → 모델`). For Task, also assign models to the orchestrator, implementer, and reviewer.
5. Start a **new chat** (`새 대화`), select your project folder and model, and ask “How do I run this project and its tests? Show me the files that document the commands without changing anything.”

See the [Windows installation and removal notes](README.md#windows-설치와-제거) in Korean before uninstalling. Deleting data also removes credentials shared by other Theora installations.

## Build from source

Install [Go 1.26.0 or later](go.mod), [Node.js 24 or later](web/package.json), and Git. From the repository root, install the [supported sandbox version](core/sandbox/srt-version.txt) using the [Windows or Linux commands](README.md#샌드박스-설치). Linux also needs bubblewrap 0.5.0 or later, socat, and ripgrep.

Build the web interface before compiling the console and worker. Run these commands in PowerShell or a Linux shell.

```sh
npm --prefix web ci
npm --prefix web run build
go build -o .theora/bin/ ./cmd/theora ./cmd/theora-worker
./.theora/bin/theora console
```

Open the one-time URL printed by the console. Keep it private as it grants access to run commands on your computer. Press Ctrl+C to stop the server.

## Commands

Use `./.theora/bin/theora` for `theora` below. The command line uses the absolute path in `THEORA_HOME` or the parent of the executable’s `bin` directory. Credentials live in `~/.theora/secrets`.

```text
theora console [--port N]
theora console link
theora login <provider>
theora logout <account>
theora models [provider]

theora task add <file> [T-number]
theora run <task-id>
theora status [task-id]
theora tell <task-id> <message…>
theora measure <transcript.jsonl>
```

## Development

[Module contracts](docs/재설계-코어-인터페이스.md) · [Feature migration](docs/재설계-기능-목록.md) · [Repository checks](AGENTS.md#검사) · [MIT license](LICENSE)

[![CI](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml/badge.svg)](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml)
