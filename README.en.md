# Igor Theora

English · [한국어](README.md)

Theora is a local runner that carries changes to a Git repository all the way through. The engine chains implementation, checks, independent review, fixes for review findings, and landing on the integration branch. A person decides in a Goal what should change and how to verify it, then answers the engine's questions, gives direction, or stops work.

```text
Register a Goal (console design chat or CLI goal.json)
→ Start selected Tasks in free slots
→ Implementer works in a dedicated Task worktree
→ Run checks if a committed theora.gate.json exists
→ Independent reviewer reviews the diff (findings are fixed in the same worktree)
→ Merge with the integration branch → non-force push to upstream → Task done
→ With two or more Tasks, a final Goal review Task → Goal done
```

**A saved draft, a design review PASS, registration, or closing is not completion.** Running without a gate file means nothing was checked, not that checks passed.

## Requirements

- Build: Go 1.26+, Node.js 24+ (npm). Run: Git 2.36+.
- A model provider account. CLI login supports `codex`, `claude`, and `xai`; API-key providers are added in the console.
- Provider/model/effort for the two required roles, **implementer** and **reviewer**. There is no default model, and neither role inherits from the other.
- Runs natively on Windows. On Linux/macOS drop the `.exe` from binary names. The app window (`theora window`) is Windows-only.

GitHub and `gh` are optional. The registered local Goal card is the source of truth; a GitHub issue is only a copy.

## First run

Run these from a Theora checkout. `theora` below means the built `.theora/bin/theora.exe`.

### 1. Build and add a project

```powershell
npm --prefix web ci
npm --prefix web run build
go build -o .theora/bin/theora.exe ./cmd/theora
.theora/bin/theora.exe project add "<absolute project path>" --name "<name>"
.theora/bin/theora.exe project list
```

A binary built without the web build cannot start the console (`웹 빌드 없음`, "no web build").

The target can be an existing repository or an empty directory. The integration branch is the `project.branch` setting, otherwise the current HEAD branch, or `main` for a new repository. Pick another with `--branch <name>`; add `--new-branch` to create it. This also switches your checkout to that branch.

What adding a project does:

- Adds `.theora/` to `.gitignore`, and drafts `theora.gate.json` when it finds `go.mod`, `Cargo.toml`, `package.json` (with a test script), or `pyproject.toml`. Existing files are left alone.
- Commits only those two files and pushes them upstream, without mixing in other staged files or work in progress. It may need network access and push rights.
- Without a remote, creates a local bare remote `theora-local` at `<project>/.theora/origin.git`. An incomplete user upstream is never overwritten.

Read the generated gate draft and commit any fixes to the integration branch. The engine uses the committed definition, not the working file. `project remove` only takes the project off the list; files stay.

### 2. Log in and start the engine

```powershell
.theora/bin/theora.exe login --provider codex
.theora/bin/theora.exe run --project "<absolute project path>"
```

Open the login URL in a browser and approve (for xAI, also enter the printed code). Credentials are stored under `~/.theora/secrets/`; Theora does not read other model CLIs' credentials. You can also add accounts in the console.

`run` is a foreground process that serves every registered project and also brings up the console at `http://127.0.0.1:7470/`. `--project` only picks which project the console shows first. **Without `--start`, no Task is selected and the engine waits.** `--start` starts every registered project, so on first run leave it off and `start` only what you need. Ctrl+C shuts down the whole engine (not the same as stopping a Task).

Set the implementer and reviewer separately in the console under **Settings → Account** and **Settings → Roles · Models**. Logging in does not fill the roles. The retro (`retro`), landing check (`checker`), and librarian (`librarian`) roles are optional and off unless set.

### 3. Register a Goal

**Console design chat (default).** Pick a project, settle the outcome, scope, verification method, and exclusions in the chat, then ask for a draft. When the designer saves a draft, an independent design review runs; registration is a separate request from the person. Registering from the chat selects the new Tasks to run immediately. See the pre-registration checklist in [Operator brief §2](docs/core/OPERATOR-BRIEF.md#2-goal-작성-체크리스트-등록-전) (Korean).

**CLI JSON.** Registers a card directly without design review. Gate and independent review after implementation are the same. Leave out `id`; the engine numbers from `G-1` and `T-1`.

```json
{
  "title": "First docs change",
  "spec": "Add a docs automation note to README. Verify the note is in README.md as published on the integration branch upstream.",
  "tasks": [{
    "title": "Add one line to README",
    "spec": "Append the line 'This project automates docs changes with Theora.' to the end of README.md. Change nothing else. Done when upstream README.md contains this line.",
    "touches": ["README.md"], "allowed": ["README.md"]
  }]
}
```

```powershell
.theora/bin/theora.exe goal add .theora/goal.json --project "<absolute project path>"
.theora/bin/theora.exe start G-1 --project "<absolute project path>"
.theora/bin/theora.exe status G-1 --project "<absolute project path>"
```

CLI registration selects new Tasks only when auto-start is on. If the engine started in waiting mode, run `start`. The JSON format (required fields, `deps`, `related_goals`) is in [DESIGN §10](docs/core/DESIGN.md#10-cli) (Korean).

## While it runs

Every command takes `--project "<absolute project path>"`. IDs can be `G-<n>`, `G-<n>/T-<m>`, a project-prefixed `<PREFIX>-<n>`, or a bare `T-<m>`. For the full command list, run `theora help`.

| To | Command |
| --- | --- |
| Stop | `theora stop G-<n>[/T-<m>]` stops only that scope. A bare `theora stop` also turns auto-start off. |
| Resume | `theora start G-<n>[/T-<m>]`. Unfinished prerequisite Tasks are selected too. |
| Give direction | `theora task tell G-<n>/T-<m> "<instruction>"` or the Task detail input. It doesn't interrupt the current attempt; it goes with the next implementation request. It doesn't restart a stopped Task or reopen a closed one. |
| Answer a question | Open the **Goal chat** from the inbox, Task detail, or board. Questions from the same Goal collect in one chat. Check which Task asked before answering. |
| Close | Stop first, then `theora goal close G-<n> "<reason>"`. Unfinished Tasks are closed. **Closed is not done.** |
| Reopen a closed Task | `theora task reopen G-<n>/T-<m>`, then `theora start`. Reopening alone doesn't run it. |
| Edit a registered Goal | Read with `theora goal show G-<n> [--design]` and update through the design chat, or `theora goal update <patch.json>`. The design can't change once Goal review has started. |

A successful start, stop, or tell means the request was accepted. Check `status` and Task detail to see that it actually stopped or took effect. Ordinary failures are retried by the engine with a new attempt; it doesn't ask a person to retry each error. If `status` says a restart is needed, restart `run`. Settings such as roles and limits apply from the next run. Details: [DESIGN §4](docs/core/DESIGN.md#4-실행-모델), [§15](docs/core/DESIGN.md#15-엔진-프로세스).

## Confirming completion

- In the console Goal card or `theora status G-<n>`, check that the Goal and every Task (including the final Goal review Task) are `done`.
- Compare the Task detail's `MERGED_COMMIT` with the integration branch upstream for what actually landed. Fast-forwarding your own checkout is best-effort; failing to do so is not a publish failure.
- Check `theora log G-<n>/T-<m>`, `theora usage G-<n>`, and the real result. Gate and independent review don't replace checking actual use after landing. See [Operator brief §4](docs/core/OPERATOR-BRIEF.md#4-사용-확인).

## When start is refused

| Symptom | What to do |
| --- | --- |
| Project validation failed | Read every printed cause (directory, repository, integration branch, path length, uncommitted changes to target files). Don't discard user changes. |
| Head differs from remote / push rejected | Sync with the remote and add again. Don't force-push around it. |
| Incomplete upstream | Fix the remote, merge, and tracking ref of `project.branch`. Adding the project can succeed while the engine still can't take it. |
| `setup_needed` | Set the implementer and reviewer roles. |
| Provider auth rejected | Check the run error and account state, then log in again. Never paste raw tokens into chats or logs. |
| Gate format error / check failure | Fix the cause. Don't pass by removing checks. |
| Engine is on but only waits | Check run selection, unfinished prerequisites, required roles, and project participation. Without `--start`, waiting is expected. |

## Trust boundary

**This is a tool for trusted repositories under your own account. There is no OS sandbox.**

- Model writes are confined to the Task worktree. Relative paths with `..`, `.git`, `.theora`, or links escaping the worktree are rejected.
- **Read tools (`read_file`, `list_dir`, `search`) read outside the worktree via absolute paths.** Only `~/.theora/secrets/` (including links to it) is blocked. Other repositories, other tools' credentials such as `~/.ssh`, `~/.codex`, `~/.claude`, and `~/.theora/config/` are all readable. Whatever is read stays unredacted in model conversations and records.
- Task commands and the repository's build/test scripts run with your OS permissions. Dangerous Git, `gh`, and `theora` commands are refused by a fixed list, but that is accident prevention only; aliases and calls inside scripts are not guaranteed to be caught. Task commands don't ask for per-command approval (assistant-chat PC actions have their own approval).
- Outbound traffic: provider APIs (work material), Git upstream (fetch/push), optional GitHub integration, judge and embedding services when enabled, and configured MCP servers. Details: [DESIGN §13](docs/core/DESIGN.md#13-보안).

Theora itself handles credentials only in its own home files and memory, and never puts them in logs, the DB, or console responses. Don't put secrets in Goals, chats, or evidence. Browser logins and account, permission, or billing changes are for a person to do.

## Settings and docs

| Location | Contents |
| --- | --- |
| `~/.theora/config/theora.json` | Machine-wide settings: role provider/model/effort, limits, tools. Console settings are saved here. Missing means defaults; invalid is an error. |
| `~/.theora/config/` | Other non-secret settings (`design-model.json`, `judge.json`). |
| `~/.theora/secrets/` | All secrets: account credentials, portal sessions, browser profiles, judge and Google keys, MCP, telegram, push keys, and so on. |
| `<project>/.theora/config/theora.json` | Only the `project` block: integration branch and optional contract path. |
| `<project>/.theora/data/core.sqlite3` | The project's Goals, Tasks, and run history. Account state and usage live in `~/.theora/data/`. |

Every role first receives the shared contract `roles/AGENTS.md` (overridable with `project.harness_contract`), followed by the project's `.theora/AGENTS.md` if present. A `.theora/roles/<role>/` directory replaces that role's default contract. The target repository's root `AGENTS.md` and `CLAUDE.md` are not read. If a contract can't be read, it's an error, not a silent fallback. Details: [DESIGN §11](docs/core/DESIGN.md#11-설정), [§12](docs/core/DESIGN.md#12-역할).

**Gate.** `theora gate [--all] --project "<absolute project path>"` runs the checks on the current tree and prints argv, exit code, and output per command. By default it runs only checks touched by changes; `--all` runs everything. Exit codes: 0 pass, 1 failure, 2 format error; with no file it prints `검사 없음` ("no checks") and exits 0, which is not a pass. Example definition: [theora.gate.json](theora.gate.json); rules: [DESIGN §6](docs/core/DESIGN.md#6-gate).

**Notifications.** Read them in the console inbox. Per-device PWA push is turned on and tested under **Settings → Notifications** ([DESIGN §19](docs/core/DESIGN.md#19-알림받은편지함)).

Docs (Korean): [Design](docs/core/DESIGN.md) · [Operator brief](docs/core/OPERATOR-BRIEF.md) · [Structure policy](docs/code-structure-policy.md) · [Wiki](docs/wiki/index.md)

## Lineage

- [Auto Relay](https://github.com/almightie0214/Auto-Relay): queue, wave/member, worktree, review/fix, rotation, salvage, integration
- [Igor-sir](https://github.com/almightie0214/igor-sir): direct provider protocol, durable conversation ledger, compaction, Tool authority and RPC boundaries
- [Igor-Thrago](https://github.com/almightie0214/igor-thrago): Role routing, shared Tool model, UI, Task Graph, worktree, provenance

None of these are runtime dependencies or compatibility references. Igor Theora's current docs and code are the only authority.
