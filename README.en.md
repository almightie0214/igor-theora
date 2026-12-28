# Igor Theora

[한국어](README.md) · English · [Download for Windows](https://github.com/almightie0214/igor-theora/releases) · [Build from source](#build-from-source) · [Development](#development)

Theora lets you read, edit, and test code with AI models in a project on your computer. Use the Windows app or open the console in a browser on Windows or Linux. Commands run on your computer. The conversation, relevant code, and command output are sent to the models you choose.

| What you want to do | Where to start |
|---|---|
| Understand a project and make changes one step at a time | [Start a chat](#first-chat). Select **Plan** to see an approach before editing. |
| Try several solutions to the same problem | [Compare models](#worktrees-and-model-comparison) in separate working copies and bring back the result you want. |
| Delegate implementation, checks, and review | Give a [Task](#tasks) a goal and acceptance criteria. **By default, passing changes are pushed to `origin` if configured.** |
| Run a check or make a change at a set time | [Schedule](#schedules) a read-only chat or a Task. |

## Demo

A neighborhood bakery's owner starts from an empty folder, makes a home page, and keeps working on it, in eight scenes. You do not need to know code to follow it. Each scene is an animated picture of what happens on screen, without sound, that plays again from the start.

### 1. Make it by describing it · 41 s

**The problem:** Handing work to an AI raises a worry: what will it write or delete on my computer?  
**In Theora:** Before a file is written, Theora shows what the AI wants to write and asks. Later you let it write inside this folder without asking.

![1. Make it by describing it](docs/demo/demo-1-create.webp)

### 2. See it on a phone and fix it · 37 s

**The problem:** The page looks fine on my screen and broken on a customer's phone.  
**In Theora:** The side panel switches to a phone's width. You press the spot that looks wrong and it is attached to your message.

![2. See it on a phone and fix it](docs/demo/demo-2-phone.webp)

### 3. The AI asks instead of guessing · 25 s

**The problem:** Given a loose request, an AI decides for itself and builds it.  
**In Theora:** When something is yours to decide, the AI asks with choices. You pick, and it builds that.

![3. The AI asks instead of guessing](docs/demo/demo-3-ask-back.webp)

### 4. Take it back and ask again · 47 s

**The problem:** You get a result you did not want and cannot tell what changed, so you cannot put it back.  
**In Theora:** One request goes back as a whole, and you ask differently. This also works in a folder that does not use Git.

![4. Take it back and ask again](docs/demo/demo-4-revert-and-retry.webp)

### 5. A plan first, with my say in it · 47 s

**The problem:** You find out a big change is not what you wanted only after it is built.  
**In Theora:** In Plan mode the AI only reads and offers a plan. You say what to change, and it builds only when you approve.

![5. A plan first, with my say in it](docs/demo/demo-5-plan-first.webp)

### 6. Give the job to two AIs and compare · 1 min 22 s

**The problem:** You only learn which AI did better by trying them, and trying them one by one is tedious.  
**In Theora:** The same words go to several AIs at once. Each works in its own copy, and you bring in the one you like.

![6. Give the job to two AIs and compare](docs/demo/demo-6-compare-two-ais.webp)

### 7. A big job and a small one at the same time · 1 min 11 s

**The problem:** While a long job runs you cannot make a small urgent change.  
**In Theora:** The big job runs in a separate copy. Meanwhile the small one is done in the original, and then they are joined.

![7. A big job and a small one at the same time](docs/demo/demo-7-two-jobs-at-once.webp)

### 8. Keep going past a limit · 1 min 0 s

**The problem:** When a limit is hit mid-work everything stops, and another tool needs it all explained again.  
**In Theora:** The same chat is carried on by the next account, and after that by another company's model. The chat keeps a line saying what it moved to and why.

![8. Keep going past a limit](docs/demo/demo-8-limits.webp)

Every scene shows Theora v0.4.3 at real speed, uncut within a scene. What the AIs say and the pages they make are scripted. Writing files, asking, reverting, bringing in, and moving between accounts and companies really happened. The companies northwind and lakeside are made up, and the mouse pointer was added for the recording.

## Get started

### Install on Windows

1. On 64-bit Windows, check the tag and installer name on [Releases](https://github.com/almightie0214/igor-theora/releases). The installer for `v0.4.3` is `Theora-0.4.3-x64.exe`. It is unsigned, so Windows may display a warning.
2. Run the installer as a regular user. Registering the sandbox for model commands requires administrator approval. **On shared PCs, turn off access to development tools and settings in your profile.** Other users’ sandboxes could read credentials in your configuration files.
3. Open **Theora** from the Start menu. See [Windows setup and removal](#windows-setup-and-removal) for permissions and troubleshooting.

On Linux, [build from source](#build-from-source) and open the one-time URL printed by the console. You can also [connect from a phone](#connect-from-a-phone).

### First chat

1. Open **Settings → Accounts → Add account**. Choose a company and [connect a model](#connect-models) using an API key, a subscription, or an installed command-line tool.
2. Enable a model under **Settings → Models → Models in use**.
3. Open **New chat** and choose a project folder. If you leave it empty, Theora creates an empty Git repository for this chat.
4. Select **Choose model** in the message box and check the permission mode. A new chat starts with the model of your latest chat and the permission mode of the latest chat in the same project. A project you open for the first time starts in **Ask**. Select **Plan** for read-only access.

> Without changing any files, find the commands to run this project and its tests. Show me the files and lines that document them.

Click a file and line in the answer to open the source beside the chat. After an edit, press `Alt+2` to open **Changes**. Comment on changed lines and send the comments with your next request.

### Permissions

Press `Shift+Tab` in the message box to switch modes. These defaults apply to Theora’s own tools when no specific rule takes precedence.

| Mode | Files and commands |
|---|---|
| **Plan** | Read only. Comment on the plan or approve it to start implementation. Available for direct connections and Claude Code. |
| **Ask** | Ask before writing files or running commands not classified as read-only. Commands run in the sandbox. With no model to judge, a command first runs in a sandbox where it can write no file, and only those that have to write ask. |
| **Auto** | Edit files in the working folder and run sandboxed commands within the allowed scope. A judge model evaluates requests such as writes outside that folder. |
| **Full access** | After the judge checks a shell command, it runs **as your user, without file or network isolation**. |

Use **Settings → Permissions → Test rules** to check a file path, web address, or MCP tool. Even sandboxed commands can reach local servers on this computer. Reverting files cannot undo requests already sent or changes to external services.

### Worktrees and model comparison

In a Git repository with at least one commit, choose whether a new chat edits the project folder directly or starts in a **New worktree**. When starting from the current branch, you can include uncommitted changes.

Choose **Choose model → Compare several models**, select two to four models, and send one request. Each model gets its own chat and working copy, starting from the same files. Inspect the answers and diffs, then select **Bring into the project folder** on the result you want.

### Chats and panels

| Action | Default shortcut or input |
|---|---|
| Find chats, messages, files, and actions / search this chat | `Ctrl+K` / `Ctrl+F` |
| Reference a file, chat, or terminal / choose a skill or action | `@` / `/` |
| Show chats side by side / open a new panel tab | `Ctrl+\` / `Alt+P` |
| Ask a read-only **Side question** without interrupting the main chat | `Alt+Q` |
| Open the relationship graph, changes, canvas, terminal, to-dos, files, or browser | `Alt+1` through `Alt+7`, respectively |
| Expand work steps / rewind to an earlier message | `Ctrl+D` / `Alt+U` |
| Open the overview / see shortcuts and the guide | `Alt+0` / `Ctrl+/` |

- **Terminal:** This is your own shell, not the model’s sandbox. In an existing chat, `!git status` runs the command as you. Check the output in the message box before sending it.
- **Browser:** Theora uses Edge, Chrome, or Chromium installed on the host. Open a development server, try phone, tablet, and desktop widths, and use **Pick from page** to point out a problem. Select **Take over** to interact with a page the model is using.
- **GitHub:** In the PR tab, select **Connect** to configure the GitHub MCP server. Create a pull request, check test results and review threads, or merge if authorized. Rules for model calls to MCP tools do not govern actions you take directly in the UI. If chat cannot create a PR, click the GitHub connection status in **Settings → MCP**. For available but unselected tools, use **Choose chat tools → Select PR write tools → Save**. If the server does not offer them, check read-only settings and repository permissions, then reconnect. Switching to Full access does not grant GitHub permissions.
- **Settings → Memory and instructions:** Keep preferences for all projects separate from notes for one project. They take effect in new chats. Use skills, plugins, and MCP to configure reusable instructions and external tools.

## Connect models

Open **Settings → Accounts → Add account**. For a command-line interface (CLI), install the corresponding program on this computer first.

| Connection | Options and requirements |
|---|---|
| API key | `openai`, `anthropic`, `xai`, `gemini` (AI Studio), `coral`, `hive`, `tokenharbor` |
| Service account | `vertex` with service account JSON |
| Direct subscription | ChatGPT (`codex`) via browser or device code; Claude (`claude`) via a browser on the same computer |
| Official CLI | Codex CLI (`codex-cli`), Claude Code (`claude-cli`), Antigravity (`agy`), Grok (`grok-cli`) |
| Custom API | Save a versioned base URL and a format: `responses`, `chat_completions`, `messages`, or `gemini`. Then add an account for the server. Leave the key blank for a local server without authentication. |
| Custom ACP | Register a trusted local agent command and its arguments separately. Authenticate through the agent. |
| Judge only | `typesafe` or `google` decision API key |

**`codex` and `claude` are unofficial direct subscription connections.** Theora stores and refreshes OAuth tokens and sends official CLI versions and identifiers. These connections may stop working if the services change. Choose `codex-cli` or `claude-cli` to let the official CLI manage login instead.

### Accounts and limits

- **Accounts** shows account order and remaining quotas by company. When a quota runs out or authentication fails, Theora tries the next account, then the next model configured for that role. This may send chat and tool history to another provider.
- Set the order in **Models → Models for each role**. If a direct API model is missing from chat, check login and **Models in use**. If its context window is unknown, add it to a role and set the size in tokens. Configure **Read** to read web sources. **Judge** picks, among the models in use, direct API models and judge-only models such as Jev. If you set none, a judge-only account judges, and without one the model you are chatting with does. If you connected only command-line tools, no model can judge: **Auto** then refuses MCP calls and connections outside the allowed list, and **Full access** asks about every shell command. Adding one direct API account solves this.
- **Token usage** shows usage by project and date range and supports CSV export. Unreported usage is not zero. Subscription quotas are separate from token counts.

Credentials live under `~/.theora/secrets/` in your user profile. Codex CLI and Claude Code use separate directories for each account. Removing an account deletes its directory, including external sessions. Antigravity and Grok CLI each support a single account.

Direct APIs and Claude Code with native tools disabled use Theora tools. Other CLIs and custom ACP agents rely on their own isolation for native tools. Theora cannot intercept every action they take.

## Tasks

1. In **Settings → Models**, assign models to **Coordinator**, **Implementer**, and **Reviewer**.
2. Describe the goal and acceptance criteria in the project chat. For example: “Create a Task to trim whitespace around search queries. A whitespace-only query should show all results. Preserve the current sort order and test both behaviors.”
3. Check the project, target branch, commands, limits, and how to apply the result on the registration card. Registration starts the Task. For a folder without Git, the card also covers repository creation and the initial commit.
4. Open the Task to see progress, commands, failures, and the final report. Send additional instructions from chat while it runs.

**Tasks apply changes automatically by default, with no spending or time limit.** If `origin` lacks the target branch, Theora pushes the branch when you register the Task, even if you choose **After passing → Apply after review**. This can send your unpushed local commits. Review lets you inspect the Task’s changes and destination before applying them. When applying changes, Theora pushes to `origin` if configured, using your Git settings and credentials, before attempting to update the local branch.

### What gets checked

The coordinator organizes the work. The implementer writes code and regression tests in a separate working copy. Theora selects the files to apply and runs setup and checks on a clean copy. The reviewer evaluates the diff from the base and execution evidence against the acceptance criteria.

- Prepare project instructions (`AGENTS.md` or `CLAUDE.md`) and `theora.gate.json` on the target branch. Theora runs the checks from the base, not a definition edited by the implementer. Changes made only in a chat’s worktree are not part of the Task.
- `paths` matches both names of a renamed file but does not track dependencies. Omit it for builds and integration checks that must always run. Each verification gets a fresh directory and cache, but uses this computer’s OS and tools.
- **Check conflict exceptions** are for new requirements that directly contradict tests the Task explicitly forbids changing. If setup succeeds, no command is interrupted, and only checks fail, the coordinator can explain the conflict and the reviewer can accept it. The models judge the evidence. **The default policy can therefore apply changes with failing checks.** Set **Check conflict exceptions → Apply after review** to inspect just these cases.

### Limits and recovery

Set cumulative limits on uncached tokens, cost in USD, or active seconds at registration. Zero means unlimited. Uncached tokens count input minus cached input plus output. A cost limit needs prices per million tokens for all models, including fallbacks, under **Settings → Token usage → Model prices**. Estimates can differ from actual charges.

Requests in flight and external CLI turns may exceed the limit. To resume after hitting one, raise the cumulative cap under **Change limits**. A Task ends if usage needed for a cap cannot be recovered.

If a push is interrupted, start with **Check result and recover locally**. An uncertain result blocks archival and deletion. A moved base requires verification again. Discarding a Task is final.

### Schedules

In **Overview → Schedules → New schedule**, choose a project, model, prompt, and time. Run once, daily, on weekdays, weekly, or at a preset interval from 15 minutes to 12 hours.

- **Ask:** Each run starts a fresh read-only chat. For example, ask for a weekday morning summary of changes that still need tests.
- **Task:** Ask in chat to schedule a Task. Creating the schedule sends nothing to `origin`. Each run registers a new Task with the same specification and first pushes the target branch if it is missing from `origin`. Automatic application can push changes on every run. Check the destination and tests on the registration card.

Schedules use the host computer’s clock. **Keep the console running.** A run is skipped if the previous one is unfinished or the scheduled time is more than ten minutes past. Check the schedule history for outcomes and reasons.

## Windows setup and removal

The app installs under `%LOCALAPPDATA%\Programs\Theora`. It needs WebView2, Node.js 22.12 or later, Git 2.31 or later, and the bundled sandbox. Setup can download missing prerequisites. If administrator approval was canceled, run setup again to install the protected helper. Use **Settings → Status** to check sandbox registration and profile access. See the [notices](installer/windows/NOTICE.en.txt) for bundled software.

The app looks for a new version on GitHub when it starts and once a day, and tells you at the top of the window. **Settings → General → Update** shows the installed version, and so does **Settings → Status** in any browser. Nothing is downloaded or installed until you press **Update**. If Tasks, conversations or terminal programs are running, the app lists them and asks before it stops them. **They do not start again by themselves in the new version.** Windows may ask for administrator approval during setup. If setup fails, the previous app opens again and shows why. Versions up to v0.3.1 lack this, so download the next setup file yourself.

Close other Theora sessions under the same Windows account before uninstalling from **Settings → Apps → Installed apps**. Data is kept by default. **Deleting data removes the entire installation directory and `%USERPROFILE%\.theora\secrets`, including credentials shared by other installations.** Either choice revokes the account’s profile and persistent write grants. Machine-wide sandbox registration is separate. See the [detailed Windows notes in Korean](README.md#windows-설치와-제거).

## Console access and shutdown

`theora console` listens on `127.0.0.1` and prints a one-time login URL. To get a new one, leave the server running and use `theora console link` in another terminal with the same home.

> **Anyone with the login URL or QR code can run commands on this computer as you.** Keep both private.

### Connect from a phone

1. Connect the PC and phone to Tailscale. Point Tailscale Serve’s default HTTPS address at the console. For port 7317, run `tailscale serve --bg http://127.0.0.1:7317` on the PC.
2. In the Windows app, open **Settings → General → Connect from a phone → Show QR code**. Scan it and close it. For the CLI, append the phone path printed by `theora console link` to the Serve address.
3. The console searches for a free port starting at 7317 and remembers it. If it changes, update Serve with the new port shown by Theora.

Closing the Windows app window normally leaves the server in the notification area. Quitting stops Tasks in the same home and shuts down the server. Press `Ctrl+C` to stop a command-line server. Check **Overview** for errors and **Settings → Status** for diagnostics.

## Build from source

Install [Go 1.26.0 or later](go.mod), [Node.js 24 or later](web/package.json), and Git. From the repository root, install the [supported sandbox](core/sandbox/srt-version.txt) using the [Windows or Linux commands](README.md#샌드박스-설치). Windows requires one administrator-approved `theora-srt windows-install --allow-loopback` after installation. Linux also needs bubblewrap 0.5.0 or later, socat, and ripgrep.

Build the web interface first, then compile the console and worker into the same `bin` directory. Run these commands in PowerShell or a Linux shell:

```sh
npm --prefix web ci
npm --prefix web run build
go build -o .theora/bin/ ./cmd/theora ./cmd/theora-worker
./.theora/bin/theora console
```

Open the printed URL and continue with [your first chat](#first-chat).

### Commands

Use `./.theora/bin/theora` for `theora` below. The Windows installer does not include this CLI. The CLI uses the absolute path in `THEORA_HOME` or the parent of its `bin` directory. The Windows app always uses the latter.

```text
theora console [--port N]
theora console link
theora login <provider>
theora login codex --device-code
theora logout <account>
theora models [provider]
theora task add <file> [T-number]
theora run <task-id>
theora status [task-id]
theora tell <task-id> <message…>
theora task diff T-1
theora task apply T-1 <review-id>
theora task discard T-1 <review-id>
theora task limits T-1 --max-tokens 800000 --max-seconds 7200
theora measure <transcript.jsonl>
```

Set defaults in `task_defaults` in the home’s `config/theora.json`. Override them in a registration file with, for example, `"controls":{"landing_mode":"auto","on_check_conflict":"review","max_tokens":500000}`. Omitted values inherit the defaults at registration.

After an interrupted push, run `theora run T-1` to check the remote history. **Only after server logs confirm that the push did not land**, use `theora task confirm-unpushed T-1 <result-commit> <observed-remote-commit>` to release protection. This command does not retry the push.

## Development

[Build and verification commands](README.md#개발과-검사) · [Module contracts](docs/재설계-코어-인터페이스.md) · [Task controls](docs/운영-통제-설계.md) · [Repository rules](AGENTS.md) · [MIT license](LICENSE)

[![CI](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml/badge.svg)](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml)
