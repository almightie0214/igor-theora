# Igor Theora

[한국어](README.md) · English · [Performance](#performance) · [Download for Windows](https://github.com/almightie0214/igor-theora/releases) · [Build from source](#build-from-source)

Theora lets you work with AI models to read, edit, and test code in a local project. Use the Windows app or open the console in a browser on Windows or Linux.

- **Chat** lets you ask questions, request edits, and inspect the results as you go.
- **Task** takes a goal and acceptance criteria. By default, one implementer handles both the code and regression tests. The orchestrator splits the work into large pieces only when needed. All implementers on a Task share one working copy.

Theora pins a candidate snapshot, selects files for export, and runs setup and checks on a clean, separate copy. A reviewer evaluates the execution evidence and **the diff from the base for files selected for export** against the acceptance criteria. By default, once verification passes, Theora **automatically lands the change on the target branch**. If `origin` is configured, Theora **pushes there first**, then attempts to update the local branch.

<details>
<summary>What Task checks and what it can access</summary>

- **Check selection** · In `theora.gate.json`, `paths` matches changed files at or below the listed paths, including both names of a renamed file. It does not trace module dependencies. Pair fast path-specific checks with core build and integration checks that omit `paths` so they run on every candidate.
- **Excluded paths** · Theora rejects a Git-tracked file or its parent directory in `exclude` at registration and when checking the base. Landing stops if the actual commit would differ from the reviewed changes.
- **Conflicting checks** · If setup succeeds, no command is interrupted, and failures occur only in `checks`, the program allows final review when `check_conflict` contains a nonempty string. An explicit empty list of findings passes review if the candidate is unchanged and no other rejection reason remains.
- **Model judgment** · The orchestrator and reviewer are instructed to accept an exception only when every failure stems directly from a new requirement contradicting an existing test the Task explicitly forbids changing. The reviewer should check each failure and reject defects or insufficient evidence. The program does not independently verify the prohibition or the evidence. A reviewer oversight can allow automatic landing with failing checks.
- **Environment** · Each verification starts with a fresh directory and cache. Results can vary across machines because the operating system and tool versions are not pinned as they would be in a fully specified container.
- **Access and side effects** · Sandboxed commands can reach local servers on this computer via loopback. Blocking a change after failed verification cannot undo network requests or changes already made to external services. Pushes run outside the sandbox with your Git settings and credentials and may include unpushed local commits on the target branch.

</details>

## Connect models

Open **Settings → Accounts → Add account**. Use `openai` for an official OpenAI API key or `codex-cli` for the official Codex CLI, which manages its own login. **`codex` is an unofficial direct OAuth connection to a ChatGPT subscription.** Theora stores and refreshes its tokens in `~/.theora/secrets/`. This connection sends Codex CLI identifiers and version information and may stop working if the service changes.

| Connection | Provider ID | Setup and discovery |
|---|---|---|
| Direct API | `openai`, `anthropic`, `xai`, `gemini`, `coral`, `hive`, `tokenharbor` | API keys; use an AI Studio key for Gemini |
| Direct API | `vertex` / `typesafe`, `google` | Vertex service account JSON / judge-only API keys |
| Direct ChatGPT subscription | `codex` | Run `theora login codex` for a local browser or `theora login codex --device-code` for a device code. Register multiple accounts for ordered fallback on quota or authentication errors. |
| Codex 0.179.0 | `codex-cli` | `codex login`, `codex login status`, then `codex app-server --stdio` for accounts, models, rate limits and turns |
| Claude Code | `claude-cli` | `claude auth login`, `claude auth status`, then `claude -p` with rate limits from the response stream |
| Antigravity / Grok | `agy` / `grok-cli` | `agy login` / `grok login`, then `agy acp --disable-telemetry` / `grok agent --no-leader stdio`. One account each |

Each Codex CLI or Claude Code login creates a separate `CODEX_HOME` or `CLAUDE_CONFIG_DIR` under `~/.theora/secrets/cli-accounts/<provider>/<account>/`. Add multiple accounts, rename or reorder them and refresh quotas under Accounts. `theora logout codex-cli-2` removes that account's entire directory, including external sessions, leaving the `.used` marker to reserve its number. Wait until an active account is idle before removing it. Antigravity uses the OS keyring. Theora sets `GROK_HOME` but does not assume separate Grok logins are isolated.

For compatible servers, add a **custom API** with its versioned base URL and format (`responses`, `chat_completions`, `messages` or `gemini`), then add the key separately. Leave it empty for servers without authentication. For **custom ACP**, register a trusted command and its arguments separately and sign in through that agent. Remove role references and registered accounts before deleting a definition. `GET` and `PUT /api/settings/providers` read and replace `custom_providers` in the Theora home's `config/theora.json`. For example:

```json
{"custom_providers":[{"id":"custom:local","base_url":"http://127.0.0.1:11434/v1","format":"chat_completions"},{"id":"acp:local","command":"opencode","args":["acp"]}]}
```

Task implementers and reviewers run commands in the Theora sandbox through the authenticated `theora` MCP tools `shell`, `shell_output` and `shell_stop`. Reviewers have read-only workspace access. Orchestrators and readers have no shell tools.

In **Settings → Models**, mix API and CLI targets in fallback order for chat, orchestrator, implementer, reviewer and reader. The judge uses direct APIs only. A direct API model needs a known context size for chat; set it on a role if missing. CLI models do not. Select supported reasoning levels and service tiers (`service_tier`, e.g. `priority` for `openai`, `codex` and `codex-cli`) in chat and role settings. On quota exhaustion or authentication rejection, Theora passes the conversation and tool history to the next account, then the next target. Only the same account and model can resume an external session.

**Isolation and usage:** Direct APIs and Claude Code with native tools disabled use Theora tools (`theora-srt` in sandbox mode). Other CLI and ACP agents rely on their own isolation for native tools. Theora mediates approval requests it receives, serves role tools through authenticated local MCP and independently checks Task candidates. It cannot intercept every action of an external agent. Usage totals include reported tokens only; missing usage is marked unknown and official CLI calls use subscription quotas. Task checks limits around each CLI turn, not each request within that turn. If usage required for a token or cost cap is unavailable and cannot be recovered, the Task ends with `usage_unknown`.

## Optional Task controls

Tasks default to automatic landing, including reviewer-accepted check conflicts, with no token, cost or time limit. Put defaults in `config/theora.json` under the Theora home. For example, this configuration requests review only for accepted conflicts.

```json
{
  "task_defaults": {
    "landing_mode": "auto", "on_check_conflict": "review",
    "max_tokens": 0, "max_cost_usd": "0", "max_seconds": 0
  }
}
```

In the file passed to `theora task add`, use `"controls": {"landing_mode":"review","max_tokens":500000}` to review every passing candidate and set a limit of 500,000 **uncached tokens**. `max_tokens` counts input tokens minus cached input tokens plus output tokens. Omitted fields inherit the defaults at registration. Zero removes a limit. You can also choose these values on the registration card.

Only active execution time counts. Requests already in flight may exceed a limit. Increase cumulative limits before resuming. A cost cap uses fixed USD prices per million tokens, with up to six decimal places. Write a price for every model in use, including fallbacks, on its row of Token usage in the console's settings, or under “Change limits” of a stopped Task. It is kept in `prices` of `config/theora.json` as `{"openai/planner":{"date":"2026-12-20","input":"1","cached_input":"0.5","cache_write":"1","output":"3"}}`. These are illustrative rates. Estimated cost can differ from billing.

Inspect the private candidate, destination and local commits before approving. Approval pushes to the single verified `origin` destination, if configured, then updates the local branch. A moved base requires another run and a fresh approval. Discard is final. Uncertain landing results block archival and deletion until recovery.

```text
theora status T-1
theora task diff T-1
theora task apply T-1 <review-id>
theora task discard T-1 <review-id>
theora task limits T-1 --max-tokens 800000 --max-seconds 7200
theora run T-1
```

Review reads the saved candidate and destination. Approval rechecks the branch and address. Non-UTF-8 patches carry a warning and the original bytes in `patch_base64`. The console returns HTTP 400 for invalid input, 404 for a missing Task and 409 for a state conflict.

After an interrupted push, run `theora run T-1` to check the remote history. **Only after server logs confirm that the push did not land**, use `theora task confirm-unpushed T-1 <result-commit> <observed-remote-commit>` to release protection. This command never retries a push. If usage is pending after landing, `run` settles usage without publishing again.

## Performance

Theora `v0.1.6` · FeatureBench · Windows · `high` reasoning effort · December 20, 2026 (Korea Standard Time)

These results cover **two FeatureBench tasks on Windows, Sphinx and SymPy**. They do not establish a full benchmark score or predict performance on other repositories. Task, including its separate verification step, took longer and used more input tokens overall than Chat. Task had fewer failures on the extra checks with Astra and the same number with Opus. All three extra Sphinx checks overlapped with examples in the `v0.1.6` final review instructions. The results below predate the change to task-independent guidance. The [re-evaluation plan](docs/성능-재검증-계획.md) (in Korean) explains this limitation and how to select fresh tasks.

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

### Terminal-Bench 2.1 (10 tasks · Astra 6.3)

We selected **10 Windows-compatible tasks** from the [89 tasks at `12b75656`](https://github.com/harbor-framework/terminal-bench-2-1/tree/12b7565679ce5006230b820666353673a133db93/tasks). Each method had one scored run per task with `gpt-6.3-astra` at `high` reasoning effort. We ran the tasks on Windows and graded each submission in a fresh Linux container with networking disabled. A pass required all official tests to pass. The results apply only to this sample.

For the first five tasks, we used Codex CLI runs from December 20, 2026 and Theora runs from just before the merge. All 32 files changed in `88a50a39` matched their recorded pre-merge versions. On December 21 (Korea Standard Time), we ran all three methods on five more tasks using the merged commit. We selected the new tasks in advance and kept all 15 results.

| Method | Passed | Total tokens | Cached input | New input | Output | Uncached total | Est. cost (USD) | Median time (s) |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| Codex CLI | 10/10 | 2,508,229 | 2,279,247 | 192,722 | 36,260 | 228,982 | 3.9039 | 73.750 |
| Theora Chat | 10/10 | 1,094,233 | 895,908 | 150,284 | 48,041 | 198,325 | 3.4823 | 64.755 |
| Theora Task | 9/10 | 4,224,595 | 3,776,811 | 362,700 | 85,084 | 447,784 | 7.8157 | 137.640 |

New input excludes cached input. The uncached total adds output, including reasoning, to new input. We estimated costs at USD 8 per million new input tokens, USD 0.40 per million cached input tokens and USD 40 per million output tokens. These estimates do not represent subscription charges. Times exclude grading.

Chat and Codex CLI both passed all 10 tasks. Chat used 13.4% fewer uncached tokens and cost an estimated 10.8% less. Chat had a shorter median run time, but its 10 runs took longer in total (1,838.00 seconds versus 1,251.52 for Codex CLI).

Theora Task passed nine of ten and used 138,230 uncached tokens for review alone. On the interpreter task, repeated reviews and revisions ran into the 2,400-second limit before Task could apply the required file to the target branch. That run accounted for 52.7% of Task’s estimated cost.

<details>
<summary>Results by task and measurement conditions</summary>

Each cell shows **tests passed / tests run · uncached tokens · seconds**. The last five rows are the new tasks.

| Task | Codex CLI | Theora Chat | Theora Task |
|---|---:|---:|---:|
| `cancel-async-tasks` | 6/6 · 12,814 · 60.17 | 6/6 · 8,875 · 49.58 | 6/6 · 29,562 · 172.33 |
| `regex-log` | 1/1 · 11,537 · 65.70 | 1/1 · 10,217 · 58.73 | 1/1 · 16,870 · 81.38 |
| `log-summary-date-ranges` | 2/2 · 11,037 · 50.03 | 2/2 · 9,133 · 42.44 | 2/2 · 27,459 · 141.19 |
| `polyglot-c-py` | 1/1 · 20,951 · 85.50 | 1/1 · 9,928 · 70.78 | 1/1 · 15,988 · 96.33 |
| `regex-chess` | 4/4 · 39,060 · 256.94 | 4/4 · 36,678 · 301.12 | 4/4 · 54,617 · 344.09 |
| `constraints-scheduling` | 3/3 · 21,309 · 52.70 | 3/3 · 9,874 · 42.66 | 3/3 · 21,758 · 87.66 |
| `sqlite-db-truncate` | 1/1 · 10,858 · 44.91 | 1/1 · 8,107 · 36.64 | 1/1 · 16,007 · 68.81 |
| `llm-inference-batching-scheduler` | 6/6 · 21,469 · 81.80 | 6/6 · 23,103 · 105.67 | 6/6 · 34,113 · 134.09 |
| `circuit-fibsqrt` | 3/3 · 26,470 · 126.58 | 3/3 · 27,444 · 174.66 | 3/3 · 34,728 · 235.31 |
| `schemelike-metacircular-eval` | 1/1 · 53,477 · 427.19 | 1/1 · 54,966 · 955.72 | **0/1 · 196,682 · 2400.42** |

We treated `/app` as the Windows project root and ran the official `tests/test_outputs.py` with dependencies preinstalled. We capped Task at 200,000 uncached tokens and graded the files it applied to the target branch. Codex CLI and Chat had no such token limit. The first five tasks had a 900-second limit except for Theora on `regex-chess` (3,600 seconds). The new tasks used their published limits of 900–3,600 seconds. Up to two new runs overlapped, which may affect timings.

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

The [Task controls design](docs/운영-통제-설계.md) describes the policies and recovery procedure in Korean.

[![CI](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml/badge.svg)](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml)
