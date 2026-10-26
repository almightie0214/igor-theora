# 실제로 응답한 모델을 기록하고 요청과 다르면 로그에 보인다 (served-model)

provider가 요청한 모델 대신 다른 모델로 응답하면(서버 쪽 재라우팅·대체) 지금 Theora는 이를 모른다. 이 Goal은 응답마다 provider가 응답에 보고한 모델명을 기록하고, 그 이름이 요청 모델과 다르면 Task 로그에 한 줄로 알린다.

## 0. 결과

사용자 결정(2026-10-27, 운영 세션). 처음 질문은 "각 프로바이더에서 자동 fallback으로 내가 요청한 모델이 아닌 다른 모델이 대답할 수 있을텐데, 그게 헤더에 잡히나?"였고, 이어서 "served model 기록 + 요청 모델과 다르면 표시하는 설계 초안을 써줘. 먼저 프로바이더별로 작은 요청 하나씩 보내서 헤더·본문을 실측해."라고 요청했다. 그 뒤 "response.model은 요청모델의 값을 복사해서 넣은게 아니라 실제 응답한 모델이 들어오는거겠지?"를 물어 별칭 측정을 더했다.

지금의 동작(코드 확인):

- `fileProvider` 송신(`cmd/theora/account_switch.go`)은 응답이 성공하면 `result.Provider`·`result.Model`·`result.Account`에 보낸 요청의 값을 넣는다. 응답 헤더나 본문의 모델 값은 어떤 decoder도 읽지 않는다(`core/codex/stream.go`의 `applyEvent`, `core/claude/decode.go`의 `applyMessageEvent`, `core/codex/completions_stream.go`의 `decodeCompletions`). 그래서 `model_response` 이벤트, run 머리 모델(`runModelSQL`), `model_usage`, 콘솔의 `모델 전환` 줄은 모두 요청 모델 기준이다.
- 콘솔 로그 요약(`consoleModelFields`)은 두 경로로 payload를 받는다. `/api/log`는 저장 원문을 읽고, 실시간 push(`screenLogs`)는 `ScreenEvents`(`core/store/events.go`)가 `json_object`로 고른 필드만 받는다. 이 필드 목록에 `Cache`가 없어 실시간 행에는 재사용률이 빠지고, 예전에 `Refresh`도 같은 식으로 빠져 목록에 더한 적이 있다. 원인은 요약이 읽는 필드를 projection이 따로 나열한다는 구조다.
- Theora 자신의 대체(모델 사슬 `Fallback`과 계정 전환)는 `Tried`와 전환 로그에 이미 남는다. 이 Goal이 다루지 않는다.

실측(2026-10-27, `.theora/evidence/served-model/`. `servedprobe.go`로 provider·모델마다 "Say ok." 요청 한 번, `NoRefresh`. 원문 헤더와 SSE는 `probe-20261027/`·`probe-20261027-alias/`, 실행 출력은 `alias-stdout-20261027.txt`):

| provider | 요청 모델 | 응답 헤더 중 모델을 밝히는 것 | 응답 본문의 모델 |
| --- | --- | --- | --- |
| Codex (chatgpt.com) | gpt-6-luna, gpt-6-astra | 없음. `OpenAI-Model` 헤더는 오지 않았다. astra에만 `X-Codex-Safety-Buffering-Enabled: true`, `X-Codex-Safety-Buffering-Faster-Model: gpt-6-luna`(대체 후보 안내이지 응답 모델이 아니다) | `response.created`·`response.in_progress`·`response.completed`의 `response.model` = 요청 모델 |
| Claude OAuth | claude-haiku-5-5, claude-fable-5-1 | 없음 | `message_start.message.model` = 요청 모델 |
| Claude 키 | claude-haiku-5-5 | 없음 | `message_start.message.model` = 요청 모델 |
| xAI | grok-4.7 | 없음 | `response.*`의 `response.model` = 요청 모델 |
| Hive | deepseek-ai/deepseek-v4.1-flash-1017 | 없음 | 모든 chunk의 `model` = 요청 모델 |
| Coral | — | 로그인된 계정이 없어 측정하지 않음 | Responses 형식이라 `response.model`로 본다 |

본문 값이 요청 문자열을 복사한 것인지 서버가 쓴 것인지는 별칭 요청으로 보았다: xAI `grok-latest` → `grok-4.7`, Hive `DeepSeek-AI/DeepSeek-V4.1-Flash-1017` → `deepseek-ai/deepseek-v4.1-flash-1017`, Claude 키 `claude-haiku-4-5` → `claude-haiku-4-5-20251001`·`claude-sonnet-4-5` → `claude-sonnet-4-5-20250929`(Theora 인코더의 adaptive thinking을 옛 모델이 거부해, thinking 없는 직접 요청으로 측정). 이 셋은 서버가 해석한 모델명을 본문에 쓴다. 이것은 서버가 이름을 해석한다는 증거이지, 숨은 대체를 반드시 보고한다는 증거는 아니다. Codex는 별칭을 찾지 못했다(`gpt-6`·대문자 이름은 거부, `gpt-6-sol`은 그대로 돌아옴). 실제 대체는 어느 provider에서도 일으키지 못했다.

설치된 CLI의 문자열(`cli-strings-20261027.txt`, 동작은 추정): Codex CLI 0.160.1에는 헤더 이름 `openai-model`과 `ModelRerouteEvent{from_model,to_model,reason}`(reason 예: `TrustedAccessForCyber`)이 있어, 재라우팅이 헤더로 알려질 수 있다. Claude Code에는 served-model 검사와 `last_served_model`이, Grok CLI에는 `served_model`·`model_changed`가 있다. 이번 측정에서 이 헤더나 필드가 실제로 온 적은 없다.

결과(착륙 뒤 참이어야 하는 것):

1. **기록.** `codex.Response`에 provider가 응답에 보고한 모델명 `Served`(JSON `Served`, 비면 생략)가 있다. Responses(Codex·xAI·Coral)는 종료 이벤트 `response.completed`·`response.failed`·`response.incomplete`의 `response.model`, Claude는 `message_start`의 `message.model`, Chat Completions(Hive)는 처음 비어 있지 않은 chunk `model`이다. 보고가 없으면 빈 값이다. `Model`은 지금처럼 보낸 요청 모델이며 `Served`가 덮지 않는다.
2. **저장.** `Served`는 지금 `model_response` 이벤트로 남는 응답(본 응답·Refresh·압축 응답)의 payload에 그대로 들어간다. 저장 형식이나 표를 따로 만들지 않는다. 실패 시도 목록 `Tried`와 judge 사용량 기록은 넓히지 않는다.
3. **실시간 projection.** `ScreenEvents`는 `model_response` payload를 필드 목록으로 다시 만들지 않고, 원문 payload에서 `Items`만 지금의 줄인 꼴(message·function_call, 본문 161자)로 바꾼다. 그래서 콘솔 요약이 읽는 응답 필드(`Served`·`Cache`·`Refresh`·`Usage` 등)는 실시간과 `/api/log`에서 같은 요약을 만든다. 실시간 행의 재사용률 누락도 이로써 없어진다.
4. **표시.** 콘솔 Task 로그의 응답 요약은 `Served`가 비어 있지 않고 `Model`과 다를 때만 `served`를 싣는다. 브라우저는 그 응답의 모델 줄 앞에, 또는 사용량이 다음 tool 줄에 붙는 보류 경로에서는 그 응답을 처리하는 자리에 `응답 모델` 줄을 `요청 · 응답`(예: `gpt-6-astra · gpt-6-luna`) 글로 그린다. Refresh 응답(`캐시 갱신` 행)에는 그리지 않는다. 같거나 비어 있으면 아무것도 더하지 않는다. 기존 `모델 전환` 줄과 run 머리 모델은 요청 모델 기준 그대로다. 설정에 별칭(예: `grok-latest`)을 쓰면 해석된 모델명이 매 응답 `응답 모델` 줄로 보이며, provider가 보고한 그대로이므로 맞는 표시다. 새 라벨은 다섯 언어 표에 있다.
5. **CLI 원문 로그**(`theora log --raw`)는 payload를 그대로 보이므로 `Served`가 따로 손대지 않아도 보인다.

확인(운영자, 착륙 뒤): 대체를 일부러 일으킬 수는 없다. 착륙 뒤 운영 DB의 새 `model_response`에 `Served`가 채워지는지(provider별로 하나씩) 읽기 전용으로 조회하고, 실행 중인 run의 실시간 로그에 재사용률이 보이는지, `Served`≠`Model`인 행이 생기면 그 run 로그에 `응답 모델` 줄이 보이는지 본다.

## 1. 부족한 것

1-1. decoder가 응답에 보고된 모델명을 읽지 않고, `Response`에 담을 자리가 없다.
1-2. 실시간 projection이 응답 필드를 따로 나열해, 요약이 읽는 필드가 늘 때마다 빠진다(지금 `Cache`).
1-3. 콘솔 로그가 요청과 다른 응답 모델을 알릴 길이 없다.

## 2. 변경 (`served-record`)

- `core/codex/types.go`: `Response.Served`.
- `core/codex/stream.go`의 `applyEvent`: 종료 이벤트의 `response.model`.
- `core/codex/completions_stream.go`의 `decodeCompletions`: chunk `model`.
- `core/claude/decode.go`의 `applyMessageEvent`: `message_start`의 `message.model`.
- `core/store/events.go`의 `ScreenEvents`: `model_response`는 원문 payload에 줄인 `Items`만 덮어쓴다.
- `cmd/theora/console_log_summary.go`의 `consoleModelFields`: 다를 때만 `served`.
- `cmd/theora/console/console.js.d/52-log.js`의 `appendModelEvent`: `응답 모델` 줄.
- `core/lang/` 다섯 언어 표: `응답 모델`.
- DESIGN §8.2(Responses SSE·Messages SSE·Chat Completions SSE 해석 문장에 보고된 모델명 읽기), §18의 run 로그 문장(ScreenEvents가 응답 payload의 Items만 줄인다는 것, `응답 모델` 줄), TESTS.md의 ResponsesProtocol·ClaudeStream·CompletionsProtocol·ConsoleLog·ConsoleNavigation 계약 문장.

## 3. 하지 않는 것

- `OpenAI-Model` 같은 응답 헤더 읽기. 측정에서 오지 않았고 의미는 CLI 문자열로 본 추정뿐이다. 실제 재라우팅 기록에서 헤더로만 알려진다는 것이 보이면 그때 더한다.
- `model_usage`·run 머리 모델·비용 집계를 응답 모델로 바꾸는 것. 측정에서 다른 적이 없어, 다른 행이 쌓이는지 먼저 본다.
- 요청과 다를 때 알림(Telegram·inbox)이나 run 중단·재시도. 표시가 먼저다.
- 설계 대화 화면의 모델 표시, `Tried`·judge 사용량 기록의 응답 모델.
- Codex의 safety buffering 헤더(`X-Codex-Safety-Buffering-*`). 응답 모델이 아니라 대체 후보 안내다.

## 4. Task

Task 하나라 `goal-review`는 붙지 않는다.

1. **`served-record` — 응답 모델을 기록하고 요청과 다르면 로그에 보인다** (production 약 50줄, 언어 표 별도). 읽기: 이 설계 §0~3, DESIGN §8.2 요청·응답(Responses SSE, Claude Messages SSE, Chat Completions SSE), §18 run 로그의 요약 이벤트·model request/response·Refresh 문장. 코드: `core/codex/types.go`의 `Response`, `core/codex/stream.go`의 `applyEvent`, `core/codex/completions_stream.go`의 `decodeCompletions`, `core/claude/decode.go`의 `applyMessageEvent`, `core/store/events.go`의 `ScreenEvents`, `cmd/theora/screen_rows.go`의 `screenLogs`, `cmd/theora/console_log_summary.go`의 `consoleModelFields`, `cmd/theora/console/console.js.d/52-log.js`의 `appendModelEvent`·`modelRow`·`flushModel`. 부족한 것: 1-1~1-3. 완료 조건: §0 결과 1~5가 반영되고, `TestResponsesProtocol`에 종료 이벤트의 `response.model`이 `Served`가 되는 사례가, `TestClaudeStream`에 `message_start`의 `message.model`이 `Served`가 되는 사례가, `TestCompletionsProtocol`에 chunk `model`이 `Served`가 되는 사례가, `TestScreenQueries`에 `model_response`의 projection이 `Items`만 줄이고 `Served`·`Cache`·`Refresh`·`Usage`를 원문 그대로 두는 사례가, `TestConsoleLog`에 `Served`가 `Model`과 다를 때만 요약에 `served`가 있고 같거나 비면 없는 사례와 `Served`·`Cache.PrevInput`이 있는 응답의 요약이 `ScreenEvents` projection과 `/api/log`에서 같은 사례가, `TestConsoleNavigation`(`console_route_log_test.mjs`)에 `served`가 있는 응답이 모델 줄 경로·보류 사용량 경로·보류 flush 경로에서 각각 그 응답 자리에 `응답 모델` 줄을 `요청 · 응답` 글로 그리고, `served`가 없는 응답과 Refresh 응답에는 그리지 않는 사례가, `TestLanguageBoard`의 라벨 목록에 `응답 모델`이 있다. 리뷰 전 필수 검사: `go test ./core/codex -run '^(TestResponsesProtocol|TestCompletionsProtocol)$' -count=1`, `go test ./core/claude -run '^TestClaudeStream$' -count=1`, `go test ./core/store -run '^TestScreenQueries$' -count=1`, `go test ./cmd/theora -run '^(TestConsoleLog|TestConsoleNavigation|TestLanguageBoard)$' -count=1`. 변경 허용 경로: `core/codex/types.go`, `core/codex/stream.go`, `core/codex/completions_stream.go`, `core/codex/contract_responses_protocol_test.go`, `core/codex/contract_completions_protocol_test.go`, `core/claude/decode.go`, `core/claude/contract_claude_stream_test.go`, `core/store/events.go`, `core/store/contract_screen_queries_test.go`, `cmd/theora/console_log_summary.go`, `cmd/theora/console_contract_test.go`, `cmd/theora/contracts_test.go`, `cmd/theora/console/console.js.d/52-log.js`, `cmd/theora/console_route_log_test.mjs`, `cmd/theora/console_language_board_test.mjs`, `core/lang/`, `docs/core/design/08-providers.md`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`.
