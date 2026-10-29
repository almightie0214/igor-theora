---
description: 지원 provider와 인증 파일, 계정 순서·모델 사슬 선택, 요청 재시도와 실패 분류, 사용량 관측, 응답 모델 기록(served)을 설명한다
---

# Provider와 계정

정본은 `docs/core/design/08-providers.md`(§8)다. 프로토콜은 `core/codex/`와 `core/claude/`, 계정 전환과 provider 조립은 `cmd/theora/account_*.go`의 `fileProvider`가 맡는다. 엔진은 `core/agent.Provider` 경계만 알고 전송 프로토콜·자격을 소유하지 않는다 ([[roles-and-agent-loop]]).

## provider 종류와 인증

| provider | 방식 | 인증 |
| --- | --- | --- |
| `codex` | ChatGPT Responses(OAuth 계정) 또는 OpenAI Responses(API 키 계정) | Theora가 직접 OAuth 로그인·갱신, API 키 가능 |
| `claude` | Messages | 직접 OAuth 로그인·갱신, API 키 가능 |
| `xai` | Responses | 직접 로그인 (출력된 URL + 코드) |
| `coral` | Coral Bricks Responses | API 키만 |
| `hive` | Hive Chat Completions | API 키만 |

외부 모델 CLI의 설치나 자격 파일에 의존하지 않는다. CLI와 refresh token을 공유해 서로의 토큰을 회전시키는 일을 피하기 위해서다. `core/codex`의 순서 있는 `Providers` 표가 로그인 가능 여부·API 키 가능 여부·키 헤더를 소유하고, auth 파일 목록·CLI/콘솔 허용은 거기서 파생된다. 새 키 provider는 Options 함수 + 표 항목 + `cmd/theora`의 `providerPresets` 한 줄 + 설정 이름으로 추가한다 (`core/codex/provider.go`, `options.go`).

자격은 홈 `~/.theora/config/<provider>-auth.json`, 추가 계정은 `<provider>-auth-<n>.json`(0600, temp+rename)이다. 같은 자격 파일의 자동 갱신은 `codex.LockFile`의 OS 파일 잠금으로 프로세스 간 직렬화한다. 토큰은 로그·DB·콘솔 응답에 나오지 않는다 (`core/codex/redact.go`, [[config-and-home]]).

## OpenAI(`codex`) API 키 계정

키 계정은 별도 `openai` provider가 아니라 기존 `codex` 계정 목록에 들어간다. Claude와 같은 방식이며, 계정 순서가 OAuth → 키이면 OAuth 계정이 사용량·크레딧 소진으로 막힐 때 같은 요청이 키 계정으로 넘어간다. 비용 한도는 OpenAI 대시보드에 맡기고 Theora는 지출 상한이나 금액 추정을 두지 않는다 (`docs/design/openai-api-key.md`).

- **표와 자격.** `codex.Providers`의 codex 항목이 `Key: true`이고 `KeyOnly`는 아니라 OAuth 로그인이 그대로 남는다. 자격 파일 검증·콘솔 `/provider/key` 허용은 이 표에서 파생된다 (`core/codex/provider.go`). 프로젝트·조직 ID는 받지 않는다. 인증은 `Authorization: Bearer <키>` 하나이며 workspace 필드는 Claude만 쓴다 (`cmd/theora/console_provider.go`의 `providerKey`).
- **요청 갈래.** `CodexOptions(auth)`는 `auth.IsAPIKey()`로 갈라진다 (`core/codex/options.go`). 키 분기는 `POST https://api.openai.com/v1/responses`, `ModelsURL`은 `https://api.openai.com/v1/models`, 추가 헤더 없음, 본문·디코더는 OAuth와 같고 `QuotaURL`·`Quota`·`QuotaFromHeaders`는 없다. 그래서 `ChatGPT-Account-ID`·`OpenAI-Beta`·`Originator`·`session_id` 같은 ChatGPT 전용 헤더와 `wham/usage` 조회·`x-codex-*` 해석은 OAuth 계정에만 있다. 조회 대상이 아니므로 콘솔 계정 행은 `api_key` 종류, 플랜 `API 크레딧`, tracked false로 나온다 (`cmd/theora/console_accounts.go`). OAuth 분기의 URL·헤더는 바뀌지 않았다. `cmd/theora/providers.go`의 `providerPresets`가 `codex.CodexOptions`를 `codex` 항목에 연결한다.
- **크레딧 소진.** 키 분기의 `Limit`인 `codexKeyLimit`(`core/codex/limit.go`)은 429 본문의 `error.type`이 `insufficient_quota`이거나 `error.code`가 `credit_balance_exhausted`·`organization_spend_limit_exceeded`·`project_spend_limit_exceeded`·`organization_usage_limit_exceeded`이면 `ErrCreditExhausted{Status:429}`로 끝내고 재시도하지 않는다. 그 계정은 한 시간 소진 상태가 되어 다음 계정·항목으로 넘어간다. `rate_limit_exceeded` 같은 다른 429는 기존 재시도를 따른다. OAuth의 `codexAccountLimit`은 `usage_limit_reached`·`usage_not_included`만 본다.
- **모델 없음.** 키 분기의 `Reject`는 HTTP 404의 원문 `error.code`가 `model_not_found`일 때만 `ErrModelUnsupported{Status:404}`로 바꾼다(ChatGPT 전용 모델 등). 다른 404와 OAuth의 404는 공용 거부다. `model_not_found` 코드는 공식 오류 문서에 없고 설계 시점에 공개 API 응답을 확인하지 못했다. 다른 코드가 오면 공용 거부 note로 드러난다. 미지원이 계정 전체를 한 시간 소진시키는 기존 규칙은 그대로이므로 ChatGPT 전용 모델로 소진된 키 계정은 다른 모델에도 한 시간 쓰이지 않는다.
- **모델 목록.** `Client.CatalogModels`는 `CatalogURL`이 비고 `ModelsURL`이 있으면 `ListedModels`(`data[].id`, 창 0)를 읽고, 그렇지 않으면 ChatGPT 카탈로그를 읽는다 (`core/codex/catalog.go`). 그래서 첫 계정이 키 계정이어도 명령 계층의 `provider == "codex"` 분기 하나가 자격 종류에 맞는 목록을 얻고, `Catalog`가 양수 창만 남기므로 키 목록의 창은 비어 역할 창은 저장 능력·코드 표로 정해진다.
- **키 확인 문구.** 등록 때 `checkProviderKey`가 `Client.CheckAccess`(`/v1/models` GET 한 번)를 보내고 200이면 저장한다. 식별된 거부가 아닌 실패는 `providerKeyRejection(name, …)`이 표의 provider 이름으로 `<Name> 키 확인 실패 (HTTP <n>)`을 만든다(`cmd/theora/console_key_error.go`). 예전에는 provider와 무관하게 `Claude 키 확인 실패`로 나왔다. 401·403은 "키가 거부됐습니다"로, workspace 문구는 Claude 전용이다. 번역 문구는 `core/lang/*/api.json`에 있다.
- **보안 정본.** 외부 전송 대상 표(`docs/core/design/13-security.md` §13.4)의 Codex 행은 OAuth 목적지(chatgpt.com·auth.openai.com)와 키 계정 목적지(api.openai.com의 `/v1/responses`·`/v1/models`, Bearer API 키)를 구분해 적는다.
- **하지 않은 것·확인하지 못한 것.** 크레딧 잔액 표시는 이 Goal 밖이며 후속 Goal이 실제 응답을 확인한 뒤 설계한다(후보 경로 `dashboard/billing/credit_grants`는 공식 문서에 없다). `OpenAI-Organization`·`OpenAI-Project` 헤더, 별도 `openai` provider, (계정, 모델) 단위 소진, SSE `response.failed`의 `insufficient_quota` 처리도 하지 않았다. OAuth Codex 본문(`include`·`store:false`·`prompt_cache_key`·`tool_choice`)을 공개 API가 그대로 받는지는 설계 시점에 실행해 보지 않았고, 착륙 뒤 실제 키로 키 계정을 맨 앞에 둔 대화 한 턴 확인은 운영자 몫이다. 이 위키는 그 결과를 확인하지 못했다.

## 계정 추가 화면

설정의 `계정 추가` dialog는 snapshot의 공급자 목록으로 공급자마다 `구독`·`API` 버튼 한 줄을 그리고, API는 같은 dialog의 키 단계(뒤로·보기 버튼·필드 오류)로 이어진다. 구독 로그인과 서버의 키 확인·저장 계약은 그대로다 ([[console-account-add]]).

## 계정 순서와 모델 사슬

- 계정 순서는 홈 `accounts.json`의 provider별 key 배열이다. 역할 설정은 모델 **목록**이며 요청마다 첫 항목부터, 각 항목 안에서는 계정 순서로 쓸 수 있는 대상을 찾는다 (`fileProvider`, `cmd/theora/account_switch.go`). 앞 항목을 막던 조건이 풀리면 다음 요청은 다시 앞에서 시작한다.
- 선택한 대상의 모델 창이 요청의 `NeedsWindow`보다 작으면 `codex.ErrWindowTooSmall`을 돌려주고 다음 대상으로 넘어가지 않는다. 사슬 순서가 우선순위이기 때문이다.
- 구독 크레딧 사용은 `credits.json`, 사용량 관측은 홈 DB의 `quotas` 표다 ([[storage-sqlite]]). 조회 실패는 마지막 성공 값을 유지하고 오류·시각만 남긴다.

## 실패와 대기

`fileProvider`가 전환할 대상을 다 살핀 뒤 엔진의 `observedProvider`가 결과를 본다 (`core/engine/provider.go`).

- completed는 backoff를 지운다.
- 과부하·서버 장애·모델 미지원·크레딧/사용량 소진은 unavailable 계열로 전역 admission backoff를 늘린다 (`limits.provider_backoff_initial`/`_max`, 기본 1분~30분).
- 거부(`ErrProviderRejected`)나 `context_length_exceeded`가 아닌 failed 응답은 전역 인증 대기다. 같은 거부를 반복하는 attempt를 열지 않기 위해서다. 로그인·로그아웃은 설정 판본 변경으로 다음 admission에 반영된다 ([[engine-process]]).
- context 초과는 agent의 `budget_exhausted`이지 인증 대기가 아니다.
- Refresh와 채팅 모델 판정은 `observedProvider` 밖에서 실행되어 본 작업의 backoff·인증 대기 상태를 바꾸지 않는다 ([[judge-service]]).
- 위 전역 backoff·인증 대기는 Task admission(`canStart`)의 정책이다. 설계 대화(채팅) 시작은 이를 보지 않고 입력의 모델 snapshot으로 시작하며, 채팅 자신의 실패는 대화별 `chatWait`(unavailable은 그 대화의 지수 backoff, rejected·반복 불완전 응답은 요청 모델의 자격 변경)로 같은 턴의 재시도를 미룬다 ([[chat-standby]]).

## 응답한 모델 기록 (served-model)

provider가 요청과 다른 모델로 응답할 수 있어(서버 쪽 재라우팅 등) decoder가 응답 본문의 모델명을 `codex.Response.Served`에 모은다. 확인한 위치는 `core/claude/decode.go`(`result.Served`)와 `core/codex`의 Responses/Completions 디코더이며, 각각 `ServedModels` 계약 테스트가 있다. 이름에 model이 든 응답 헤더 중 `OpenAI-Model`은 콘솔 로그가 요청 `Model`과 다를 때만 `served`에 싣는다. 콘솔은 `served`가 있으면 응답 모델 행에 `요청 모델 · 다른 값들`을 보인다 (`docs/core/design/18-console.md` §18.6). 대체를 일부러 일으킬 수 없어 어떤 신호로 알려지는지는 설계 시점에 알 수 없었고, 그래서 신호를 모두 남기는 방식이다 (`docs/design/served-model.md`). 이 기록은 표시용이며 실행 판단에 쓰지 않는다. 실제 대체가 관측됐는지는 이 위키가 확인하지 못했다.

## 사용량과 한도

콘솔 계정·사용현황은 홈 관측을 읽는다. 헤더 기반 `MergeQuota`와 조회 기반 `SaveQuota`가 있고 같은 응답 헤더마다 DB를 쓰지 않도록 값이 바뀔 때만 `observed_at`을 갱신한다 (`core/codex/quota.go`, `quota_headers.go`, `core/store/quotas.go`).
