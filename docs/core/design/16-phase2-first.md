## 16. Phase 2 1차 — 읽기 전용 UI, 사용량, 두 번째 provider

범위는 `TASKS.md`의 P2-T01~P2-T04 넷이다. base는 `main`에서 분기한 `core/p2`이며 Theora 자신이 `docs/core/goals/p2-1.json`으로 실행한다. 넷이 병합되면 사용자가 §16.5의 사용 확인을 한 뒤 `core/p2`를 `main`에 병합한다. §14의 조건(check exit 0, `core/**` 15,000 이하, 문서·코드 일치)은 그대로다.

### 16.1 읽기 전용 UI (`theora ui`)

> task-to-main §5 표시: Goal 카드에는 issue 링크와 Task 진행을 보인다. 모든 Task가 done이면 Goal도 done이며 착륙 단계·landing/landed 배지·PR 링크·release 칩은 없다. 텍스트 `/status`도 CLI처럼 LANDING 절 없이 Task 상태를 보인다.

- `.theora/data/core.sqlite3`를 열고 `127.0.0.1:7470`에 `http.Server`를 띄운다. 포트는 고정이다 (§8.1-2와 같은 이유로 설정 키를 늘리지 않는다). 사용 중이면 "7470 포트를 쓰는 프로세스를 종료하라"로 exit 1. `run.lock`은 잡지 않는다 (`status`·`log`와 같다). ctx 취소(Ctrl+C)에 `Shutdown`한다.
- `Host` 헤더가 `127.0.0.1:7470`·`localhost:7470`이 아니면 403 (DNS rebinding으로 외부 페이지가 log를 읽지 못하게 한다). §17.3·§17.5·§17.11-5의 쓰기 경로는 POST, 그 밖은 GET만 받는다. 다른 메서드는 405(`Allow`에 허용 메서드), 모르는 경로는 404, 모든 응답에 `Cache-Control: no-store`.
  - `/` → `cmd/theora/console/index.html` (`embed`, `text/html; charset=utf-8`). 외부 자원 없음. JS·CSS는 `/static/`에서 제공한다 (§17.11-2). 아래 텍스트 경로는 남는다.
  - `/status`, `/status/<goal>` → `theora status [goal]`과 **같은 텍스트** (`text/plain; charset=utf-8`). 같은 함수 `statusOutput`를 호출한다.
  - `/log/<goal>/<task>?attempt=n&run=id` → `theora log`와 같은 텍스트 (`--raw` 없음). `logOutput`를 호출한다. 인자가 틀리면 400.
  - `/run` → `running <pid>` 또는 `stopped`. `run.lock`의 pid와 `processAlive`로 판정한다.
  - `/usage` → `Accept`에 `text/html`이 있으면 `index.html`(사용량 화면), 없으면 `theora usage`와 같은 텍스트. 두 응답 모두 `Vary: Accept` (§17.20-3). `/usage/<goal>` → `theora usage <goal>`과 같은 텍스트 (§16.2).
- 페이지는 §17.11-2의 운영 콘솔이다. `/events`의 SSE로 `/api/snapshot`·`/api/quotas`를 갱신하며, SSE가 끊긴 동안만 60초 polling을 한다. Task 상세의 원본 토글은 `/log/<goal>/<task>` 텍스트를 보여 준다.
- 운영자 쓰기의 네 POST 경로(answer·retry·goal close·tell)와 위조 방지·폼은 §17.3을 따른다.
- Go 코드는 `cmd/theora` 안이다. §3.1의 `cmd/theora` 상한을 800에서 1,200으로 올리며 `core/policy`의 값을 같은 PR에서 고친다. HTML은 logical line에 세지 않는다 (structurecheck는 `.go`만 본다).

### 16.2 사용량 (`theora usage`)

- `runs.cached_input_tokens` 컬럼(§5). `codex.Usage.CachedInput`은 이미 파싱되므로 engine→store 경로에 그대로 싣는다: `store.Usage{Input, Output, CachedInput}`, `FinishRun`이 저장하고 `Run.Usage`가 읽는다.
- 의미: `Input`은 provider가 보고한 전체 입력 토큰(캐시 적중 포함), `CachedInput`은 그중 캐시에서 읽은 토큰, `Output`은 출력 토큰. 단가는 없다 (구독 계정).
- `store.Usage(ctx, goal string) ([]UsageRow, error)`: `goal`이 비면 goal별, 있으면 그 Goal의 Task별 집계. 없는 Goal은 `status`와 같은 오류. `UsageRow{ID string; Runs, Failed, Input, Cached, Output int}`. `Runs`는 run 행 수, `Failed`는 `status='failed'` 수. `ID` 오름차순.
- `theora usage [goal]`: 열 `ID RUNS FAILED INPUT CACHED OUTPUT`과 마지막 `TOTAL` 행. `status`와 같은 tabwriter 형식.
- **Jev (§17.35-3).** Jev가 활성(§17.44: 토글이 켜져 있고 키 또는 `judge.url`이 있음)이거나 `judge_usage` 행이 있으면 마지막 열 `JEV(EST)`(그 Goal·Task의 `judge_usage` 입력 토큰으로 낸 추정 비용 `$0.0000`)을 더하고, 표 뒤에 `Jev (TypeSafe)` 표(`today (UTC)`·`month (UTC)`·`all` 행의 요청 수·입력·출력·추정 비용, 상한이 있으면 `monthly cap` 줄, `status`(§17.44의 `꺼짐`·`키 없음` 포함), 잔액 대신 `https://console.typesafe.ai/usage` 링크)를 쓴다. 둘 다 없으면 출력은 위와 같다.

### 16.3 provider 라우팅, 직접 로그인, xAI

**원칙.** 외부 CLI나 그 설정 파일에 의존하지 않는다. Codex·Claude는 PKCE, xAI는 device flow로 직접 로그인한다 (§8.1·§17.12). Theora 자체 자격 파일에 저장하고 이후 refresh도 Theora가 직접 한다. provider가 거부하면 §8.1-7처럼 설계를 고치고 응답 원문(토큰 제외)을 PR에 적는다.

**자격 파일.** `<project>/.theora/config/<provider>-auth.json` (0600, temp+rename). 공통 필드 `provider`, `access_token`, `refresh_token`, `expires_at`(RFC3339). codex는 `id_token`·`account_id`를 더 갖는다 (§8.1). claude는 `user_agent`와 선택적 `account_id`를, xai는 `id_token`·`account_id`를 더 갖는다 (§17.12). `provider`가 빈 기존 파일은 codex로 읽는다. `account_id`는 codex에만, `user_agent`는 claude에만 필수다. 기존 자체 자격 파일은 그대로 쓴다. claude는 `{"provider":"claude","api_key":"…"}` 키 계정도 허용하며 이때 OAuth 토큰·만료·`user_agent`는 필요 없고 다른 provider의 키나 `api_key`와 `access_token`의 동시는 거부한다.

Claude API 키 계정은 선택적 `workspace_id`를 저장한다. 조직 범위의 identity-linked 키는 Claude Console의 Workspaces에서 확인한 `wrkspc_…` ID가 필요하다. 값이 있으면 등록 확인·모델 목록·Messages 요청에 `anthropic-workspace-id`를 보낸다. 특정 워크스페이스에 속한 기존 키는 생략할 수 있다. 계정 중복은 API 키와 워크스페이스 ID의 쌍으로 판별한다. [공식 인증 문서](https://platform.claude.com/docs/en/manage-claude/authentication#select-a-workspace).

**로그인 `theora login --provider claude`.** §17.12의 PKCE로 브라우저 승인·JSON token 교환을 한다. `account_id`는 응답의 `account.uuid`(없으면 빈 값), `user_agent`는 GitHub 최신 CLI 버전과 바닥 버전 중 큰 값이다. GitHub 실패는 로그인을 막지 않는다.

**로그인 `theora login --provider xai`.** §17.12의 device flow로 URL과 코드를 표시하고 token endpoint를 polling한다. `account_id`는 `id_token` payload의 `sub`이며 서명 검증 없이 추출만 한다. CLI 설치나 기존 CLI 자격은 필요 없다.

둘 다 이미 연결돼 있어도 다음 계정을 추가한다 (§17.14-1. 임시 파일에 받은 뒤 번호를 확보하고 목록 맨 뒤에 둔다). `theora logout --provider <p> [--account <key>]`는 그 계정만 지운다 (기본 key는 `<p>`. 표시 파일은 남긴다). `--provider` 기본값은 `codex`이며 codex는 §8.1 그대로다.

**refresh.** 시점은 §8.1과 같다 (만료 60s 전, 401 시 1회). 본문 필드는 셋 공통으로 `grant_type=refresh_token`, `refresh_token`, `client_id`. 응답 `access_token`, `refresh_token`(없으면 기존 유지), `expires_in`(없으면 3600).

| provider | token URL | client_id | 형식 |
| --- | --- | --- | --- |
| codex | `https://auth.openai.com/oauth/token` | `app_EMoamEEZ73f0CkXaXp7hrann` | JSON |
| claude | `https://platform.claude.com/v1/oauth/token` | `9d1c250a-e61b-44d9-88ed-5944d1962f5e` | JSON, 헤더 `User-Agent: <user_agent>` |
| xai | `https://auth.x.ai/oauth2/token` | `b1a00492-073a-47ea-816f-4c329264a828` | `application/x-www-form-urlencoded`, 헤더 `Accept: application/json` |

**클라이언트 구조.** `codex.Client`가 인증·refresh·재시도·SSE 프레임·오류 본문 scrub을 담당하고, 프로토콜은 `codex.Options`의 hook 셋으로 바꾼다.

```go
type Options struct {
    URL, TokenURL string
    Encode  func(Request) ([]byte, error)                 // nil이면 §8.2 본문
    Decode  func(io.Reader) (Response, error)             // nil이면 DecodeStream
    Headers func(run string) map[string]string            // Authorization·Content-Type·Accept는 Client가 항상 설정. nil이면 §8.2 헤더
    // Now, Wait, Logger, IdleTimeout은 그대로
}
func Frames(r io.Reader, fn func(event, data string) (terminal bool, err error)) error   // SSE 프레임 리더. DecodeStream과 claude가 쓴다
func CodexOptions(auth *Auth) Options   // §8.2 그대로 (ChatGPT-Account-ID, OpenAI-Beta, Originator, User-Agent, session_id)
func XAIOptions() Options               // 아래
```

`Request`에 `Provider string`이 생긴다 (본문에는 넣지 않는다. 라우팅용). 429 로그의 헤더 접두에 `anthropic-ratelimit-`를 더한다. 재시도 상태·백오프·Retry-After는 §8.2 그대로다.

**xAI 요청.** `POST https://api.x.ai/v1/responses`. 추가 헤더 없음. 본문은 §8.2와 같되 `include`를 보내지 않고, `tools`가 비면 `tool_choice`도 보내지 않는다 (xAI는 tools 없는 `tool_choice`를 400 `A tool_choice was set on the request but no tools were specified.`로 거부한다, 2026-10-06 live 관측). 응답의 `reasoning` item은 §8.2처럼 raw로 되돌려 보낸다. 모델 기본값은 두지 않는다 (사용자가 `roles`에 적는다. 예 `grok-4.5`).

**역할별 provider.** `config.roles.<role>.provider` (§11). engine `Role`에 `Provider`를 더하고 `agent.Spec.ProviderName` → `codex.Request.Provider`로 전달한다 (`Spec.Provider`는 기존 provider 인터페이스 필드라 이름을 달리한다). `cmd/theora`의 fileProvider는 계정 key마다 `{경로, mtime, *codex.Auth, *codex.Client}`를 자식 수명 동안 유지한다. `req.Provider`(빈 값은 codex)의 순서상 첫 쓸 수 있는 계정(auth 파일 존재·cooldown 경과·거부되지 않음)을 요청마다 고르며, `accounts.json`은 mtime 변경 때만 다시 파싱하고 파일 추가·삭제는 다음 요청에 반영한다 (§17.14-1). mtime 변경은 같은 `Auth.Reload`로 처리하며 모델·한도·UA는 같은 계정 객체를 쓴다. 시작 검사도 같은 선택을 쓰므로 첫 파일 없이 번호 계정만 있어도 시작할 수 있다. 복원된 소진 상태로 쓸 계정이 없을 때의 `ErrAccountExhausted`는 시작 실패가 아니라 이후 `Complete`의 backoff로 처리한다. 소진·거부 오류와 context 초과 이외의 SSE failed 응답은 §17.14-2대로 같은 요청을 다음 계정으로 보낸다. 남은 소진 계정이 있으면 가장 이른 `Until`의 `ErrAccountExhausted`, 없으면 이번 마지막 거부 오류·failed 응답을 그대로 돌려준다. 시도할 계정이 없으면 `ErrProviderRejected{Body: "not logged in to <provider>; run theora login --provider <provider>"}`다. ctx 취소·컨텍스트 초과·모델 요청의 5xx·연결 실패·기타 오류는 전환하지 않는다. §17.15의 목록 항목 순서 × 해당 provider 계정 순서로 확장한다. `Request.Fallback`은 events에 넣지 않으며 응답의 provider·모델·계정과 전환 전 SSE failed의 `Tried` 사용량은 남긴다. engine은 거부를 일으킨 역할을 기억하고, admission은 **그 역할 목록의 모든 provider**의 기본 auth 파일과 번호 auth 파일(n ≥ 2)의 mtime 최댓값(`authTime`)이 바뀌면 재개한다. 새 번호 계정 추가도 이 값에 반영된다 (목록 밖 provider 파일·표시 파일·로그인 임시 파일은 무관하다).

### 16.4 Claude provider (`core/claude`)

`core/claude`는 `codex.Options`를 돌려주는 preset 하나와 그 hook들이다. `core/codex`의 `Request`·`Response`·`Item`·`Usage`·`ToolSpec`·`Options`·오류·`Frames`만 쓴다.

**요청.** `POST https://api.anthropic.com/v1/messages`. 헤더: `anthropic-version: 2023-06-01`, `anthropic-beta: oauth-2025-04-20,claude-code-20250219`, `User-Agent: <자격 파일의 user_agent>`, `x-app: cli`. 키 계정은 Bearer 대신 `x-api-key`로 인증하고 추가 헤더는 `anthropic-version`만 보내며 OAuth 갱신·구독 사용량 조회를 하지 않는다. 본문:

```json
{"model": "<model>", "max_tokens": 64000, "stream": true,
 "system": [{"type": "text", "text": "You are Claude Code, Anthropic's official CLI for Claude."},
            {"type": "text", "text": "<instructions>", "cache_control": {"type": "ephemeral", "ttl": "1h"}}],
 "messages": [...],
 "tools": [{"name": "...", "description": "...", "input_schema": <parameters>}],
 "output_config": {"effort": "<effort>"},
 "thinking": {"type": "adaptive", "display": "summarized"}}
```

첫 system block의 문장은 OAuth 토큰이 요구하는 고정 문자열이다. `instructions`가 비면 둘째 block을 생략한다 (빈 text block의 `cache_control`은 400 `system.1: cache_control cannot be set for empty text blocks`로 거부된다, 2026-10-06 live 관측). `effort`가 비어 있으면 `output_config`를 생략한다.

Item → `messages` 변환:
- message(user) → `{"role":"user","content":[{"type":"text","text":...}]}`, message(assistant) → role `assistant`의 text block.
- function_call → assistant block `{"type":"tool_use","id":<CallID>,"name":<Name>,"input":<Arguments를 JSON object로>}`. `Arguments`가 유효한 JSON object가 아니면 `{}`.
- function_call_output → user block `{"type":"tool_result","tool_use_id":<CallID>,"content":<Output>}`.
- reasoning → assistant block에 `Raw`를 그대로 (thinking block의 `signature` 포함 재전송).
- 같은 role이 연속되면 content를 하나의 message로 합친다 (Messages API는 role 교대를 요구한다). 순서는 유지하되, user message 안에서는 `tool_result` block을 text block보다 앞에 둔다 (Messages API 요구. loop의 반복 경고가 병렬 tool 결과 사이에 들어올 수 있다). 결과는 Item 목록만으로 정해지므로 이전 요청의 prefix는 바뀌지 않는다.
- packet(`items[0]`의 user message)의 마지막 block과 마지막 message의 마지막 block에 `"cache_control": {"type": "ephemeral", "ttl": "1h"}`를 붙인다. packet 경계는 같은 role의 checkpoint 등과 합친 뒤에도 packet block 자체에 남는다. system·packet·마지막 message의 셋이며 같은 block이면 중복하지 않아 상한 4 안이다. compaction 뒤에도 instructions·packet prefix를 캐시에서 읽을 수 있다.

**응답 SSE.** 처리 이벤트: `message_start`(`message.usage`), `content_block_start`(`content_block.type` = `text`·`tool_use{id,name}`·`thinking`·`redacted_thinking`), `content_block_delta`(`delta.type` = `text_delta.text`, `input_json_delta.partial_json` 누적, `thinking_delta.thinking`, `signature_delta.signature`), `content_block_stop`(block 확정), `message_delta`(`delta.stop_reason`, `usage.output_tokens`), `message_stop`(종료), `error`(`error.type`·`error.message`, 종료). 그 밖은 무시. `message_stop`·`error` 없이 스트림이 끝나면 `provider_unavailable`.

**요청별 진행 관측 (chat-experience §7.1).** Messages decode hook은 선택적 `Request.Observer`에 content block index를 `StreamEvent.Item`으로 전달한다 (`Part`는 0). text block의 초기 text와 `text_delta`는 `append`/`text`, tool_use의 `input_json_delta.partial_json`은 `append`/`arguments`이며 tool id를 `ItemID`·`CallID`, 이름을 `Name`에 넣는다. 서로 끼어든 block도 index별로 구분하며 완성·종료 전 즉시 전달한다. thinking·signature·redacted block은 observer에 보내지 않는다. 최종 Response의 reasoning과 usage는 아래 변환을 그대로 유지한다. nil observer는 기존 결과와 같고, observer 오류는 `ErrStreamObserver`로 반환하여 provider 장애 재시도·부분 tool 반환을 막는다. attempt 시작·무효화와 재시도는 공유 Client의 §17.30 경계를 따른다.

Response 변환:
- text block → `Item{Kind: "message", Role: "assistant", Text}`. 빈 text는 버린다.
- tool_use → `Item{Kind: "function_call", CallID: id, Name, Arguments: 누적 JSON}` (비면 `{}`).
- thinking → `Item{Kind: "reasoning", Raw: {"type":"thinking","thinking":...,"signature":...}}`. `signature`가 빈 thinking(출력 상한으로 block 도중 끊김)은 다시 보낼 수 없으므로 버린다. redacted_thinking → `Raw: {"type":"redacted_thinking","data":...}`.
- Status: `end_turn`·`tool_use`·`stop_sequence` → `completed`, `max_tokens` → `incomplete`, `refusal` → `failed`(Error `refusal`), `error` 이벤트 → `error.type`이 `overloaded_error`·`api_error`면 `codex.ErrProviderUnavailable`(백오프 후 재시도. 스트림 중 과부하는 흔하고, `failed`면 engine이 인증 정지로 처리한다), 그 밖은 `failed`(Error = message).
- Usage: `Input = input_tokens + cache_read_input_tokens + cache_creation_input_tokens`, `CachedInput = cache_read_input_tokens`, `Output = output_tokens`. `message_delta`의 값이 `message_start`의 값을 덮어쓴다.

HTTP 오류 분류·재시도·scrub은 `codex.Client`가 §8.2대로 한다. 예외: Claude HTTP 400 본문에 `prompt is too long`이 있으면 컨텍스트 초과로 분류하고 재시도하지 않는다. agent loop의 run 실패는 `budget_exhausted`이며 attempt를 소모하되 engine은 인증 관측·admission 정지를 하지 않는다. 다른 400은 그대로 `provider_rejected`다. 본문에 `model is not supported`가 있으면 §8.2의 `ErrModelUnsupported`다.

### 16.5 사용 확인 (P2-T04 뒤, main 병합 전)

`OPERATOR-BRIEF.md` 6절에 따라 운영 세션이 수행하고 `docs/core/acceptance/p2-1-evidence.md`에 남긴다. 브라우저 로그인이 필요한 항목만 사용자가 미리 해 둔다.

1. `scripts/check.ps1` exit 0 (§16.6 이후로는 `theora gate`).
2. `theora ui`를 열어 P2 Goal의 Task 넷이 `done`이고 각 Task의 log가 보인다.
3. `theora usage p2-first`가 Task 넷의 토큰을 보여 주고 `CACHED`가 0이 아니다.
4. CLI 자격 없이 직접 로그인으로 `theora login --provider claude`·`--provider xai`가 성공하고(§17.12, 브라우저 승인은 사용자), `THEORA_LIVE=1`로 `TestLiveSmokeClaude`·`TestLiveSmokeXAI`가 통과한다. 거부되면 응답 원문(토큰 제외)을 적고 §16.3·§16.4를 고친 뒤 후속 Goal로 코드를 맞춘다.

### 16.6 merge gate (`theora.gate.json`)

P2 운영에서 gate(`config.gate.commands`)와 merge 조건(`scripts/check.ps1`)이 달라 gofmt 위반이 gate를 통과했다. 둘을 하나로 합친다. **merge 조건 = gate**이고, 정의는 대상 프로젝트에 커밋되어 버전 관리된다. Theora는 언어를 모른다. 언어별 차이는 각 프로젝트의 gate 파일이 진다.

**파일.** 대상 프로젝트 루트의 `theora.gate.json` (Git에 커밋한다. `.theora/` 아래가 아니다):

```json
{"commands": [["go","build","./..."], ["go","vet","./..."], ["go","test","./...","-count=1"]], "timeout": "30m"}
```

선택 `affected`는 argv 하나이며, 명령의 `{affected}` 인자를 stdout의 비지 않은 줄들로 펼친다 (§6). 키 없이 자리를 쓰면 오류, 빈 출력이면 해당 명령은 skipped, 명령 실패는 gate 실패다. `commands`는 argv 배열의 배열이며 1개 이상, 각 argv는 비지 않는다. `timeout`은 선택(기본 30m). 모르는 키는 오류. 이 저장소의 파일은 build·vet 뒤 테스트 명령을 `["go","run","./cmd/gatetest","-timeout=45m","{affected}"]`로 실행하고, 마지막에 `["go","run","./cmd/structurecheck","-root","."]`를 실행한다. `affected` 명령은 `["go","run","./cmd/affected"]`다. 도구는 선택 집합을 확장·중복 제거하여 나머지 패키지를 한 번에 검사한 뒤 선택된 cmd/theora만 별도 검사한다 (§6). 각 go test는 `-count=1 -timeout=45m`을 쓰고 첫 실패에서 중단한다. 이 저장소의 총 상한은 `timeout` 60m이며 build·vet·두 테스트 묶음·structurecheck가 공유하므로 두 묶음에 각각 45분을 보장하지 않는다. 공통 gate 기본 30m와 init 초안은 바뀌지 않는다. 직접 go test가 아닌 도구 명령이므로 후보 통과 패키지 재사용·untouched-package 자동 추가 재검사는 적용하지 않고 실패 시 전체 affected를 일반 fix round에서 재검사한다. 이는 대기 여유와 검사 분리의 완화책이며 부하 원인이나 flake 제거를 확정하지 않는다.

**엔진이 읽는 버전.** gate는 후보 commit의 파일이 아니라 **통합 브랜치 쪽 commit의 파일**로 실행한다. 후보 worktree gate(§4.3-4)는 attempt의 `base_commit`, 병합 tree gate(§4.3-6-2)는 병합 대상인 새 head의 `theora.gate.json`을 `git show <commit>:theora.gate.json`으로 읽는다. 그래서 implementer의 diff가 gate를 약하게 바꿔도 자기 검사에는 적용되지 않는다. gate 파일 변경이 Task 범위인지는 reviewer가 판단한다 (§12). 파일이 없으면(`gitops.ErrFileNotFound`만 없음) gate run을 열지 않고 capture 다음 review로 가며, capture 결과에 `gate: "absent"`를 남긴다. 병합 tree gate도 정의가 없으면 재실행까지 생략하고 merge 결과에 같은 표식을 남긴다. 다른 읽기 오류는 오류다. 파일이 있고 형식이 틀리거나 commands가 비면 gate run을 열어 실패하고 출력에 이유를 적는다. gate run이 없으면 gate_skip 기억은 읽거나 쓰지 않고 implementer의 `# Gate output`도 생략한다. Task가 gate 파일을 더하거나 지워도 자기 attempt에는 base 정의가 적용되며, 추가한 정의는 병합 뒤 다음 Task부터 적용된다. packet의 "Gate commands"(§7.7)도 base의 파일에서 온다. 파일이 없으면 `(없음: theora.gate.json이 base에 없다)`를, reviewer의 "Gate results"에는 `theora.gate.json 없음: 이 저장소에는 검사 명령이 없다. 검사 결과 없이 diff만으로 판정한다.`를 싣는다.

**`theora run` 시작 검사.** 통합 브랜치 head에 `theora.gate.json`이 없으면 INFO `gate: none`으로 시작을 허용한다. 파일이 있는데 틀리면 "theora.gate.json을 정의하라 (theora init이 초안을 쓴다)"로 exit 2다. 파일이 없는데 아래 표의 표지가 head에 있으면 WARN `gate 없음: <표지>가 있다. theora.gate.json을 두라`를 한 번 남긴다. 자동 생성·commit은 하지 않는다.

**`theora gate`.** cwd 또는 `--project`의 **현재 tree**에 있는 `theora.gate.json`을 엔진 gate와 같은 `core/gate` 코드(같은 환경변수 allowlist·timeout·출력 상한)로 실행하고, 명령마다 argv·exit code·출력을 표준 출력에 쓴다. 모두 0이면 exit 0, 하나라도 실패하면 exit 1, 파일이 없으면 `theora.gate.json 없음: 검사 없음` 한 줄에 exit 0, 파일이 있는데 틀리면 exit 2. 사람이 merge 전에 돌리는 merge 조건이다. `.theora/config/theora.json`이 없어도 동작한다 (이때 branch는 main). affected 입력은 `project.branch` upstream과 HEAD의 merge-base..HEAD 변경 경로에 미커밋 추적·미추적 경로를 더한다. `--all`이면 affected 명령을 실행하지 않고 `{affected}`를 `./...`로 펼친다.

**`theora init`의 초안.** `theora.gate.json`이 이미 있으면 건드리지 않는다. 없으면 프로젝트 루트의 표지 파일로 초안을 쓰고 그 내용을 출력하며 "확인 후 커밋하라"고 안내한다. 여러 표지가 있으면 표의 위쪽 하나만 쓴다:

| 표지 | 초안 `commands` |
| --- | --- |
| `go.mod` | `go build ./...`, `go vet ./...`, `go test ./... -count=1` |
| `Cargo.toml` | `cargo build`, `cargo test` |
| `package.json` (`scripts.test`가 있을 때) | `npm test` |
| `pyproject.toml` | `pytest` |
| 해당 없음 | 쓰지 않는다. `run` 시작 검사가 안내한다 |

lint·format 검사는 프로젝트마다 도구가 달라 초안에 넣지 않는다. 표는 실제로 쓰는 언어가 생길 때 늘린다.

**gofmt.** `gofmt -l`은 위반이 있어도 exit 0이라 gate 명령으로 쓸 수 없다. 이 저장소는 `cmd/structurecheck`(`internal/structurecheck`)가 `go/format`으로 각 `.go` 파일을 포맷해 원문과 다르면 hard finding으로 보고한다 (root 바로 아래 `.theora`·`.relay`와 검사 root가 아닌 디렉터리 중 `.git` 항목이 있는 디렉터리 아래 전체는 제외).

**지우는 것.** `config.gate`(§11), `theora structurecheck` 내부 명령과 `cmd/theora/structurecheck.go`, `scripts/check.ps1`·`check.sh`. `config.gate`와 `theora structurecheck`는 `p2-gate` Goal의 Task가 지운다. `scripts/check.*` 삭제와 merge 조건 문구 교체(AGENTS.md·REVIEW-PROTOCOL·IMPLEMENTER-BRIEF·TASKS.md 머리말·OPERATOR-BRIEF)는 `gate-cli`가 병합되어 `theora gate`가 생긴 뒤 운영 세션이 문서 커밋 하나로 한다 (그 전에는 지금 문구가 유효하다).

### 16.7 운영 개선 (P2 운영 관측)

P2 무인 운영에서 운영자가 손으로 메우거나 attempt를 버린 지점이다. 각 항목은 독립이다.

**1. 통합 head에 게시한 뒤 done.** task-to-main 2절과 §4.3-6이 이 항을 대체한다. upstream이 없으면 통합 head는 `refs/theora/<branch>`이고 게시는 그 ref의 원자 CAS다. fetch 자리는 사용자 `<branch>`가 자손일 때 따라잡는 CAS이며 갈라짐은 상태·WARN으로 알리고 엔진 ref 위에서 진행한다. 네 번의 CAS 거부는 `merge_raced`이고 로컬 모드는 push 호출·`push_failed` 기록이 없다. Task는 upstream을 fetch한 remote-tracking main H에 병합·gate하고 `merge_validated {H,N}` note 뒤 mutex 안에서 N을 remote main으로 non-force push한다. 성공한 merge run의 H..N 결과 저장 뒤에만 done이며, 응답 유실·재시작은 fetch로 N의 포함을 확인하고 같은 범위를 기록한다. push 실패는 같은 run의 네 번 한도에서 재시도하고 exit code를 결과에 남긴다. 게시 여부를 알 수 없으면 `interrupted` + `publication_unknown`으로 attempt를 유지한다. 로컬 main 전진은 engine의 best-effort 작업으로 WARN 뒤 매 tick 재시도하며 dirty 질문을 하지 않는다. Goal 브랜치는 생성·push하지 않는다. git stderr는 로그에 넣지 않는다. 인증은 사용자의 git 설정을 그대로 쓰고 push만 system gitconfig를 읽는다 (`GIT_CONFIG_NOSYSTEM` 해제). force push는 하지 않는다.

**2. 변경 없는 fix round.** fix round(round ≥ 2)에서 implementer가 아무 파일도 바꾸지 않고 submit하면 `empty_candidate`로 attempt를 버리지 않는다. 직전 `candidate_commit`을 그대로 쓰고, 그 round를 일으킨 단계로 돌아간다: gate 실패로 시작된 round면 같은 후보로 gate를 다시 실행하고(일시 실패·flake 대응), review로 시작된 round면 dispositions를 담아 review로 간다 (implementer가 모든 finding을 근거와 함께 거절한 경우). round 수는 그대로 하나 쓴다. round 1의 무변경은 지금처럼 `empty_candidate`다. capture run은 `candidate_commit`에 직전 값을 적고 result에 `"unchanged": true`를 남긴다. 병합 tree gate 실패로 시작된 round의 무변경 submit은 후보 gate·review와 capture sync를 건너뛰고 merge로 가며, merge는 head가 그대로여도 병합 tree gate를 다시 돈다 (후보 C는 이미 gate·review를 통과했다).

**3. `theora goal update <goal.json>`.** 등록된 Goal의 `title`·`spec`과, 파일에 있는 Task 중 이미 등록된 id의 `title`·`spec`을 고친다. Task 삭제·기존 deps 삭제는 거부한다. pending·blocked Task(goal-review 제외)에는 선행을 더할 수 있고, Goal 경계를 넘는 사이클은 거부한다 (prerequisite-add). Task 추가는 goal review 시작 전까지, 새 Task는 goal-review 앞에 들어간다. touches 변경은 다음 tick의 병렬 판정부터 쓰인다. `running`인 Task의 spec은 진행 중인 attempt에 반영되지 않고 **다음 attempt의 packet부터** 쓰인다 (packet은 prepare에서 한 번 채워져 그 attempt의 모든 round·review가 재사용한다). `done` Task의 변경은 거부한다. 검증은 `goal add`와 같은 형식 규칙(§10)이다. 한 트랜잭션이며 부분 적용은 없다. 바뀐 항목 수를 출력한다.

**4. `theora log` 출력 크기.** text 출력(UI `/log` 포함)에서 `model_request`의 `Instructions`는 run마다 첫 요청에서만 전문을 쓰고, 이후 요청은 `instructions: same as first request (<n> chars)`로 줄인다. `Items`는 요청마다 직전 요청 뒤에 추가된 항목만 쓴다. `--raw`는 지금처럼 events 원문 그대로다. 저장 형식(events)은 §17.6-1의 참조 형식으로 대체하고, 읽을 때는 같은 절의 조립 함수로 요청을 펼친다.

**5. `theora goal close <goal> <reason>`.** 쪼개거나 대체해 더 진행하지 않을 Goal을 닫는다. 그 Goal에 `running` Task가 있으면 거부한다. `done`이 아닌 Task(pending·ready·blocked·paused)를 attempt를 유지하며 모두 blocked, reason `closed: <reason>`으로 바꾸고 `done`은 그대로 둔다 (schema 변경 없음). Goal 상태는 §4.2대로 `closed`로 계산되고 `status`·UI에 그렇게 보인다. 닫힌 Task는 `task retry`로 다시 열 수 있다 (blocked → ready 기존 전이. 의존이 아직 done이 아니면 pending으로 돌아간다). engine은 closed reason의 blocked Task를 다른 blocked와 같이 다루며 시작하지 않는다.

**6. UI 테스트와 실제 포트.** `TestUICancellationStopsServer`·`TestUIRefusesBusyPort`가 실제 `127.0.0.1:7470`을 잡아, `theora run` 중 운영자가 `theora ui`를 띄워 두면 모든 gate가 실패했다. listen 주소를 `cmd/theora` 내부에서 주입하고(production은 고정 `127.0.0.1:7470`, 설정 키 없음) 두 테스트는 임시 포트(`127.0.0.1:0` 또는 미리 잡은 임의 포트)를 쓴다. 포트 사용 중 오류 문구는 실제로 쓰려던 포트 번호를 담는다 (production에서는 7470).

