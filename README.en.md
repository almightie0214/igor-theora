# <img src="docs/brand/logo/icon-64.png" width="40" alt=""> Igor Theora

[한국어](README.md) · English · [日本語](README.ja.md) · [简体中文](README.zh.md)

**Read, edit, and test code with AI on your PC.** Use the Windows app or a browser on Windows or Linux. [Connect Codex CLI, Claude Code, or a model API](#connect-models) to work with one model or compare how several models solve the same problem.

**[Install on Windows](#install-on-windows)** · **[Build on Windows or Linux](#build-from-source)** · [First chat](#first-chat) · [Product page](https://igor-theora.pages.dev/?lang=en) · [Development](#development)

Suppose adding a space at the end of a search query makes all the results disappear.

| Goal | How to do it in Theora |
|---|---|
| Find the cause | [Ask in chat](#first-chat): “Where does the code compare my search term? Show me the file and line.” Open the code from the reply. |
| Compare fixes | [Ask two to four models](#worktrees-and-model-comparison) for the same fix. Each edits a separate copy. Compare the diffs and pick one. |
| Hand off the fix and tests | Create a [Task](#tasks): “Ignore leading and trailing spaces. Show all results for a spaces-only query. Test both cases.” **By default, Tasks apply changes automatically and push to `origin` if configured.** |

[Continue on your phone](#connect-from-a-phone) · [Talk to Theora](#talk-to-theora) · [Check other projects](#other-chats-and-tasks) · [Schedule a check](#schedules)

Theora edits files and runs commands on your PC. It sends the conversation, relevant code, and command output to models. Depending on your [model settings](#accounts-and-limits), a model from another company may handle part of the work or take over a chat.

## Get started

<!-- guide -->

### Install on Windows

1. On 64-bit Windows, download `Theora-<version>-x64.exe` from **Assets** on the [latest release](https://github.com/almightie0214/igor-theora/releases/latest). You don’t need a source archive. The installer is unsigned, so Windows may display a warning.
2. Run the installer as a regular user. Registering the sandbox for model commands requires administrator approval. **On shared PCs, turn off access to development tools and settings in your profile.** Other users’ sandboxes could read credentials in your configuration files.
3. Open **Theora** from the Start menu. See [Windows setup and removal](#windows-setup-and-removal) for permissions and troubleshooting.

Already installed? [Check for updates](#windows-setup-and-removal). On **Linux**, [build from source](#build-from-source) and open the one-time URL from the terminal in your browser.

### First chat

1. **Connect an account.** In **New chat**, click **Add account** to open Accounts, then click **Add account** there. [Connect a model](#connect-models) with a subscription login, an installed command-line tool, or an API key.
2. **Check the model** shown under **You are all set** and click **Start your first chat**. If Git or the sandbox reports a problem, open **Check results** for details.
3. **Open a project.** Click **Playground** or the current folder name in the message box, then **Open another folder…** and choose the project folder. Leaving **Playground** selected starts an empty Git repository just for this chat.
4. **Start with a question.** New projects start in **Ask**. For read-only access, choose [Plan](#permissions), available with direct connections, Claude Code, and Codex CLI.

> Without changing files or running commands, find out how to run this project and its tests. Show me the files and lines that document the commands.

Click a file and line in the reply to open the source beside the chat. If the README is missing instructions, try asking in **Ask** mode: “Add the test command you found to the README.” Press `Alt+2` to open **Changes**, comment on a changed line, and send the comment with your next request.

If you see **No model to use**, click it to check the model list. See [Accounts and limits](#accounts-and-limits) for login and model settings.

### Permissions

Click the model or permission mode in the message box to change it. `Shift+Tab` also switches modes. A new chat uses the model from your latest chat and the permission mode from the last chat started in that project. These defaults apply to Theora’s own tools when no specific rule takes precedence.

| Mode | Files and commands |
|---|---|
| **Plan** | Read only. Comment on the plan or approve it to start implementation. Available for direct connections, Claude Code, and Codex CLI. |
| **Ask** | Before writing files or running commands not classified as read-only, say in plain words what is about to happen and ask. Commands run in the sandbox. Without a permission check model, Theora asks right away if the model requests write access or the working directory is missing. It tries other commands first in a sandbox that blocks all file writes. |
| **Auto** | Do what can be undone without asking. Files are backed up before they change, and commands run in the sandbox. A permission check model evaluates requests such as changes outside the working folder. |
| **Full access** | After the permission check model checks a shell command, it runs **as your user, without file or network isolation**. |

**If a command was automatically denied**, expand **Work history** in the chat to see why. You can’t approve it there. Make a new request explaining what needs doing and what you authorize. Theora evaluates the new request on its own terms.

Use **Settings → Permissions → Test rules** to check a file path, web address, or MCP tool. Even sandboxed commands can reach local servers on this computer. Reverting files cannot undo requests already sent or changes to external services.

### Worktrees and model comparison

In a Git repository with at least one commit, choose whether a new chat edits the project folder directly or starts in a **New worktree**. When starting from the current branch, you can include uncommitted changes.

Open **Choose model → Compare several models…**, select two to four models, and send one request. Each model gets its own chat and working copy, starting from the same files. Inspect the answers and diffs, click **Choose** next to the result you want, then confirm in the **Bring into the project folder** window.

### Chats and panels

In the Windows app, drag chats in the sidebar, chat tabs, or panel tabs to rearrange them. Press `Esc` or switch windows to cancel a drag.

| Action | Default shortcut or input |
|---|---|
| Find chats, messages, files, and actions / search this chat | `Ctrl+K` / `Ctrl+F` |
| Reference a file, chat, or terminal / choose a skill or action | `@` / `/` |
| Show chats side by side / open a new panel tab | `Ctrl+\` / `Alt+P` |
| Ask a read-only **Side question** without interrupting the main chat | `Alt+Q` |
| Open the relationship graph, changes, canvas, terminal, to-dos, files, or browser | `Alt+1` through `Alt+7`, respectively |
| Turn voice mode on or off (Windows app, even while you use another window) | `Ctrl+Alt+V` |
| Expand work steps / rewind to an earlier message | `Ctrl+D` / `Alt+U` |
| Open the overview / see shortcuts and the guide | `Alt+0` / `Ctrl+/` |

- **Terminal:** This is your own shell, not the model’s sandbox. In an existing chat, `!git status` runs the command as you. Check the output in the message box before sending it.
- **Browser:** Theora uses Edge, Chrome, or Chromium installed on the host. Open a development server, try phone, tablet, and desktop widths, and use **Pick from page** to point out a problem. Select **Take over** to interact with a page the model is using.
- **Apps on this PC**: Ask for something like “check it in Calculator”, and the model views, clicks, and types in the windows you have open. It rarely touches your cursor or focus, so you can keep using the PC. A window may come to the front briefly. Theora asks the first time an app is used, and every time for actions that are hard to undo, such as sending or deleting. **What an allowed window shows is sent to the model.** Terminals and Theora itself are off limits, and web browser windows are read-only. To always block an app, choose **Apps on this PC** under **Settings → Permissions → Add rule**. On Linux, this works on X11, GNOME, and KDE Plasma. On GNOME or KDE with Wayland, first turn on **GNOME connection** or **KDE connection** under **Settings → Permissions**. GNOME needs you to log out and back in the first time.
- **GitHub:** In the PR tab, select **Connect** to configure the GitHub MCP server. Create a pull request, check test results and review threads, or merge if authorized. Rules for model calls to MCP tools do not govern actions you take directly in the UI. If chat cannot create a PR, click the GitHub connection status in **Settings → MCP and skills**. For available but unselected tools, use **Choose chat tools → Select PR write tools → Save**. If the server does not offer them, check read-only settings and repository permissions, then reconnect. Switching to Full access does not grant GitHub permissions.
- **Settings → Memory and instructions:** Keep preferences for all projects separate from notes for one project. They take effect in new chats. Use skills, plugins, and MCP to configure reusable instructions and external tools.

### Talk to Theora

1. In **Settings → Notifications and voice → Speech recognition**, click **Install automatically**. Theora downloads [TinyASR](https://github.com/dkaraush/tinyasr) models for Korean, Chinese, Japanese and English, including speech and language detection (about 153 MB to download, 180 MB installed). No graphics card is required. If you previously installed Whisper through Theora, choose **Switch to TinyASR**. Theora removes its old recognizer and models only after checking the new ones. The voice that reads answers aloud ([Supertonic 3](https://huggingface.co/Supertone/supertonic-3), about 154 MB) comes with it.
2. Click the microphone at the top of the window to open the voice bar, then click **Start voice mode**. In the Windows app, `Ctrl+Alt+V` turns it on or off directly.
3. With local TinyASR, the voice bar shows what it hears as you speak. Only the final transcript is sent to the open chat when you stop. Dictation previews words below your draft and appends the final text when you finish. External servers and browsers without live capture show only the final transcript. New answers are read aloud without code or tables. Click **Speaking** in the voice bar to stop the reading.

- **Answer a card:** When a card asks about a permission or a plan, say something short and clear such as “approve” or “cancel”. Pick a choice by its number or name. Anything ambiguous approves nothing, and Theora asks you to choose on screen.
- **Use a wake word:** With **Waiting for wake word** on, only speech that starts with “Theora” is sent, and it keeps waiting for the wake word after reading you the answer. Say just “Theora” and the next thing you say is taken without the name. If the name is misheard, click **Add to wake words** next to what was heard. You can also say “standby” or “stop voice mode”.
- **Dictate:** The microphone in the message box only turns speech into text there. Edit it, then send it yourself.
- **Change the reading voice:** In **Settings → Notifications and voice → Reading voice**, choose one of five female and five male voices and click **Listen** to hear it. If it is not on this computer yet, click **Download** there. Until then, or with **Voice of the device**, answers are read with the voice that comes with Windows or your phone. Chinese sentences always use the voice of the device. The [terms of use](https://huggingface.co/Supertone/supertonic-3/blob/main/LICENSE) of the model list what is not allowed, such as impersonation.

Recordings are not saved to disk. The local recognizer uses no network port and loads one language at a time. Automatic detection chooses among the four languages for each recording. For short commands, selecting a language is more reliable. It stops after 15 minutes without use or when the console closes. The reading voice is also made on this computer and is not saved to disk. To use your own OpenAI-compatible speech server, choose **External server** under **Speech recognition** and enter its address. A server on another computer needs an HTTPS address, and your recordings are then sent to it. Listening pauses while the window or tab is hidden.

### Other chats and Tasks

From any chat, you can ask about and manage the chats and Tasks of every project. Theora can read another chat, start a new one, pass on a message, or stop a chat that is running.

> Find the chats in all my projects that are waiting for my answer and tell me what they ask.

| Action | Plan | Ask | Auto and Full access |
|---|---|---|---|
| Read the overall status or another chat | Yes | Yes | Yes |
| Start, message, or stop a chat | No | Asks first | Yes, but **Auto** asks before starting a chat with Full access |
| Answer another chat’s card, change its permission mode, apply or discard a Task, archive or delete | No | Asks every time | Asks every time |

The card names the project, the chat, and the action. If the target changes before you approve, nothing is done.

## Connect models

<!-- guide -->

Open **Settings → Accounts → Add account**. After you pick a company, it shows the ways it supports in this order: **Subscription · direct**, **Subscription · official program**, and **API key**. An official program (Codex CLI, Claude Code, Antigravity CLI, Grok CLI, Muse Code) that is not on this PC is marked **Needs install**, and its screen shows the install command and a **Check again** button.

| Connection | Options and requirements |
|---|---|
| **Subscription · direct** | ChatGPT (`codex`) via browser or device code; Claude (`claude`) via a browser on the same computer. Nothing to install |
| **Subscription · official program** | Codex CLI (`codex-cli`), Claude Code (`claude-cli`), Antigravity CLI (`agy`), Grok CLI (`grok-cli`), Muse Code (`muse-cli`, in testing). Logs in with the program installed on this PC |
| **API key** | `openai`, `anthropic`, `xai`, `gemini` (AI Studio), `meta`. For Google, choose **Gemini** or **Vertex AI** (service account JSON) |
| **Custom → API address** | Enter a name, a versioned base URL, a format (OpenAI Responses, Chat Completions, Anthropic Messages, or Gemini), and the key in one form. Leave the key blank for a local server without authentication. If the server’s model list does not report a context size, the number of tokens a model can read at once, enter that too. |
| **Custom → Other program** | Register a trusted program that supports ACP (the feature other apps call) with its command and arguments separately. Authenticate in that program. |
| **Permission checks only** | API key for `typesafe` (Jev) or `google` (Gemini decision). Used only to decide whether a command or tool may run, never in chats. |

Connect the following services through **Custom → API address**. Theora recognizes a service by its address, so it still shows the balance and notices when the credit runs out. Accounts you connected by name earlier keep working.

| Service | Address | Format |
|---|---|---|
| Coral | `https://inference.coralbricks.ai/v1` | OpenAI Responses |
| Hive | `https://api-cdn.thehive.ai/api/v3` | Chat Completions |
| Token Harbor | `https://tokenharbor.ai/v1` | OpenAI Responses |

**`codex` and `claude` are unofficial direct subscription connections that go around the official programs.** Theora stores and refreshes OAuth tokens and sends the version and identifiers of each official program. These connections may stop working if the services change. Choose `codex-cli` or `claude-cli` to let the official program manage login instead.

### Accounts and limits

- In the table under **Accounts**, set the order of companies and accounts, and check the remaining limits. When a limit runs out or authentication fails, Theora uses the next account of the same company. Once all of them are blocked, the models under **Settings → Models → Lead model** take over the chat, one after another. If that is a model of another company, the content and tool history of the chat go to that company too. If you do not want this, take that company’s model out of the list. No chat goes on with a company that is not on it.
- Go to **Settings → Models** to choose models and their order for each role. Each role uses only the models on its list. When you connect an account, Theora fills in one model per company. Lists you edit stay as you left them until you choose **Fill in automatically**. Theora announces new model versions but waits for you to switch.

| Role | What it does |
|---|---|
| Lead model | Breaks a Task into parts, checks results, and takes over chats blocked by limits or authentication failures. |
| Work model | Creates and edits files in Tasks. It can also take on larger edits and tests in chats. |
| Review model | Checks the result of a Task against the acceptance criteria. |
| Web reading model | Finds answers in external material such as web pages. |
| Permission check model | Decides whether a command or tool may run. It also writes chat titles and commit messages. |

**When a chat hands off work**, the work model’s provider receives the assignment and its tool history. The work model uses the same folder and permissions as the chat. Expand the assignment in the chat to see what it did. Cost depends on both models’ rates and usage.

To keep the work with your chat model, put it first under **Settings → Models → Work model**. An empty list also keeps the work in the chat, but **leaves Tasks without a model to edit files**.
- Under **Models in use**, only the latest version of each kind is on. To use an earlier one, expand **earlier versions** and turn it on. If a direct API model is missing, check login. If its context size is unknown, add it to a role and set the size in tokens.
- A **Permission check model** has to be a direct API model or one that only checks permission, such as Jev. If you connected only command-line tools, nothing can check permission: **Auto** then refuses MCP calls and connections outside the allowed list, and **Full access** asks about every shell command. Add a direct API account or an account for permission checks only.
- **Token usage** shows usage by project and date range and supports CSV export. Unreported usage is not zero. Subscription quotas are separate from token counts.

Credentials live under `~/.theora/secrets/` in your user profile. Codex CLI and Claude Code use separate directories for each account. Removing an account deletes its directory, including external sessions. Antigravity CLI, Grok CLI and Muse Code each support a single account.

Direct connections, Claude Code, and Codex CLI use only Theora’s tools. Update Codex CLI if it cannot restrict tools to those supplied by Theora. Theora also provides its file and shell tools to Antigravity CLI, Grok CLI, Muse Code, and custom agents and instructs them to use these tools. Their built-in tools rely on the agent’s own isolation. Theora cannot intercept every action they take.

## Tasks

<!-- guide -->

1. The **Lead model**, **Work model**, and **Review model** are filled in when you connect an account. To change one, open its role in **Settings → Models**.
2. Describe the goal and acceptance criteria in the project chat. For example: “Create a Task to trim whitespace around search queries. A whitespace-only query should show all results. Preserve the current sort order and test both behaviors.”
3. Check the project and target branch, then review the registration card for limits and how changes will be applied. To see the check commands, click **View in panel** and expand **Check definition · theora.gate.json**. Registration starts the Task. For a folder without Git, the card also covers repository creation and the initial commit.
4. Open the Task to see progress, commands, failures, and the final report. Send additional instructions from chat while it runs.

**Tasks apply changes automatically by default, with no spending or time limit.** If `origin` lacks the target branch, Theora pushes the branch when you register the Task, even if you choose **After passing → Apply after review**. This can send your unpushed local commits. Review lets you inspect the Task’s changes and destination before applying them. When applying changes, Theora pushes to `origin` if configured, using your Git settings and credentials, before attempting to update the local branch.

### What gets checked

The lead model organizes the work. The work model writes code and regression tests in a separate working copy. Theora selects the files to apply and runs setup and checks on a clean copy. The review model evaluates the diff from the base and execution evidence against the acceptance criteria.

- Prepare project instructions (`AGENTS.md` or `CLAUDE.md`) and `theora.gate.json` on the target branch. Theora runs the checks from the base, not a definition edited by the work model. Changes made only in a chat’s worktree are not part of the Task.
- `paths` matches both names of a renamed file but does not track dependencies. Omit it for builds and integration checks that must always run. Each verification gets a fresh directory and cache, but uses this computer’s OS and tools.
- **Check conflict exceptions** are for new requirements that directly contradict tests the Task explicitly forbids changing. If setup succeeds, no command is interrupted, and only checks fail, the lead model can explain the conflict and the review model can accept it. The models judge the evidence. **The default policy can therefore apply changes with failing checks.** Set **Check conflict exceptions → Apply after review** to inspect just these cases.

### Limits and recovery

Set cumulative limits on uncached tokens, cost in USD, or active seconds at registration. Zero means unlimited. Uncached tokens count input minus cached input plus output. For a cost limit, go to **Settings → Token usage → Model** and click **Add price** or the displayed amount for each model, including fallbacks, to enter prices per million tokens. Estimates can differ from actual charges.

Requests in flight and external CLI turns may exceed the limit. To resume after hitting one, raise the cumulative cap under **Change limits**, click **Save limits**, then click **Start**. A Task ends if usage needed for a cap cannot be recovered.

If a push is interrupted, start with **Check result and recover locally**. An uncertain result blocks archival and deletion. A moved base requires verification again. Discarding a Task is final.

### Schedules

In **Overview → Schedules → New schedule**, choose a project, model, prompt, and time. Run once, daily, on weekdays, weekly, or at a preset interval from 15 minutes to 12 hours.

- **Ask:** Each run starts a fresh read-only chat. For example, ask for a weekday morning summary of changes that still need tests.
- **Task:** Ask in chat to schedule a Task. Creating the schedule sends nothing to `origin`. Each run registers a new Task with the same specification and first pushes the target branch if it is missing from `origin`. Automatic application can push changes on every run. Check the push destination on the registration card and expand **Check definition · theora.gate.json** in the panel to see what will be checked.

Schedules use the host computer’s clock. **Keep the console running.** A run is skipped if the previous one is unfinished or the scheduled time is more than ten minutes past. Check the schedule history for outcomes and reasons.

## Windows setup and removal

On first installation, setup and the app use the Windows display language if it is Korean, English, Japanese, or Simplified Chinese. Other languages default to English. To change the app language, go to **Settings → Display and chats**. The interface, the notices and errors Theora writes, and the instructions it gives models all use that language. Earlier chats and records stay as they were saved, and a running Task finishes in the language it started in.

The app installs under `%LOCALAPPDATA%\Programs\Theora`. It needs WebView2, Node.js 22.12 or later, Git 2.31 or later, and the bundled sandbox. Setup can download missing prerequisites. If administrator approval was canceled, run setup again to install the protected helper. Use **Settings → App and status → Check results** to check sandbox registration and profile access. See the [notices](installer/windows/NOTICE.en.txt) for bundled software.

The app checks GitHub for updates when it starts, every hour, and whenever you open Settings, and tells you at the top of the window. When the Theora window is not in front, it also sends one Windows notification for each new version. **Settings → App and status → Update** shows the installed version, and so does **Check results** under **App and status** in any browser. Nothing is downloaded or installed until you press **Update**, which looks again and installs the latest version at that moment. Before updating, the app lists running Tasks, chats generating a response or waiting for your reply, background commands, and programs running in terminals. It asks whether to stop them and update. **They do not start again by themselves in the new version.** The app then quits and opens again in the new version. No setup window appears unless it takes long. Windows asks for administrator approval only when the new version changes what needs it. If setup fails, the previous app opens again and shows why. You can also see and start an update from a phone or browser connected to the app. The connection drops during setup and comes back in the new version. Administrator approval is only possible at the PC, so if the new version needs it, the app keeps running and tells you to update there. Versions up to v0.3.1 lack this, so download the next setup file yourself.

Close other Theora sessions under the same Windows account before uninstalling. In Windows **Settings → Apps → Installed apps**, click `…` to the right of **Theora**, then select **Uninstall**. Data is kept by default. **Deleting data removes the entire installation directory and `%USERPROFILE%\.theora\secrets`, including credentials shared by other installations.** Either choice revokes the account’s profile and persistent write grants. Machine-wide sandbox registration is separate. See the [detailed Windows notes in Korean](README.md#windows-설치와-제거).

## Console access and shutdown

<!-- guide -->

`theora console` listens on `127.0.0.1` and prints a one-time login URL. To get a new one, leave the server running and use `theora console link` in another terminal with the same home.

> **Anyone with the login URL or QR code can run commands on this computer as you.** Keep both private.

### Connect from a phone

1. Connect the PC and phone to Tailscale. Point Tailscale Serve’s default HTTPS address at the console. For port 7317, run `tailscale serve --bg http://127.0.0.1:7317` on the PC.
2. In the Windows app, open **Settings → App and status → Connect from a phone → Show QR code**. Scan it and close it. For the CLI, append the phone path printed by `theora console link` to the Serve address.
3. The console searches for a free port starting at 7317 and remembers it. If it changes, update Serve with the new port shown by Theora.

Closing the Windows app window normally leaves the server in the notification area. Quitting stops Tasks in the same home and shuts down the server. Press `Ctrl+C` to stop a command-line server. Check **Overview** for errors and **Settings → App and status** for diagnostics.

## Build from source

Install [Go 1.26.0 or later](go.mod), [Node.js 24 or later](web/package.json), and Git. From the repository root, install the [supported sandbox](core/sandbox/srt-version.txt) using the [Windows or Linux commands](README.md#샌드박스-설치). Windows requires one administrator-approved `theora-srt windows-install --allow-loopback` after installation. Linux also needs bubblewrap 0.5.0 or later, socat, and ripgrep.

Build the web interface first, then compile the console and worker into the same `bin` directory. Run these commands in PowerShell or a Linux shell:

```sh
npm --prefix web ci
npm --prefix web run build
go build -o .theora/bin/ ./cmd/theora ./cmd/theora-worker
```

**Only for built-in speech recognition**, run `node installer/build-asr.mjs` before starting the console. This requires current stable Rust (MSVC on Windows) and `curl`. The script builds the TinyASR helper in the same `bin` directory.

Start the console:

```sh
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

After an interrupted push, run `theora run T-1` to check the remote history. **Only after the server’s push history confirms that the changes were not applied to the remote**, use `theora task confirm-unpushed T-1 <result-commit> <observed-remote-commit>` to release protection. This command does not retry the push.

## Development

[Build and verification commands](README.md#개발과-검사) · [Module contracts](docs/재설계-코어-인터페이스.md) · [Task controls](docs/운영-통제-설계.md) · [Repository rules](AGENTS.md) · [MIT license](LICENSE)

[![CI](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml/badge.svg)](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml)
