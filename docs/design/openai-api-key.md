# OpenAI 계정에 API 키 연결을 더한다 (openai-api-key)

OpenAI(`codex`) provider가 OAuth 계정과 함께 API 키 계정을 받아, 키 계정의 요청은 `api.openai.com`으로 보내고, 계정 순서에 따라 OAuth 크레딧이 소진되면 키 계정으로 넘어간다.

## 0. 결과

**요청.** "openai oauth credit 말고, api key 등록해서 사용하는것도 추가해야겠어." 이어서 "api키만 넣어도 되는지, 프로젝트 아이디같은것도 넣어야되는지 확인하고 진행해줘. claude처럼, 크레딧 잔액이 떠야돼."

**사람이 정한 것.**
1. 키 계정은 별도 provider가 아니라 기존 OpenAI(`codex`) 계정 목록에 들어간다. Claude와 같은 방식이다.
2. 비용은 OpenAI 대시보드의 지출·크레딧 한도에 맡긴다. Theora에는 지출 상한이나 금액 추정을 두지 않는다.
3. 이 Goal은 키 요청까지만 다룬다. 크레딧 잔액 표시는 확인을 거친 뒤 별도 Goal로 만든다. 사람이 후보로 알려 준 경로는 `https://api.openai.com/v1/dashboard/billing/credit_grants`이다.

**확인한 사실(설계 시점).**
- 프로젝트 ID는 넣지 않아도 된다. OpenAI 공식 API 문서(https://developers.openai.com/api/reference/overview)의 인증은 `Authorization: Bearer <키>` 하나다. `OpenAI-Organization`·`OpenAI-Project` 헤더는 여러 조직에 속하거나 예전 사용자 키로 프로젝트를 고를 때만 필요하다. 그래서 이 Goal은 키만 받는다.
- 크레딧 소진 응답은 공식 오류 문서(https://developers.openai.com/api/docs/guides/error-codes)에 있다. HTTP 429와 함께 `error.code`가 `credit_balance_exhausted`·`organization_spend_limit_exceeded`·`project_spend_limit_exceeded`·`organization_usage_limit_exceeded` 중 하나로 오고, `error.type`은 `insufficient_quota`일 수 있다. 같은 문서는 이 오류를 재시도해도 풀리지 않는다고 적는다.

**결과(관찰 가능한 상태).**
1. 콘솔 계정 화면의 OpenAI(`Codex`) 행에서 API 키를 등록할 수 있다.
   - 등록할 때 `GET https://api.openai.com/v1/models`에 `Authorization: Bearer <키>`로 한 번 확인하고, 200이면 저장한다.
   - 계정 행 이름은 `API 키 …<끝 4자>`, 플랜은 `API 크레딧`이다.
   - 새 계정은 OpenAI 계정 순서 맨 뒤에 붙는다.
2. 키 계정의 모델 요청은 `POST https://api.openai.com/v1/responses`로 간다.
   - 인증은 Bearer 키 하나다. `ChatGPT-Account-ID`·`OpenAI-Beta`·`Originator`·`User-Agent: codex_cli_rs`·`session_id` 같은 ChatGPT 전용 헤더는 보내지 않는다.
   - 본문은 OAuth Codex 요청과 같다.
   - OAuth 계정의 요청·헤더·조회는 바뀌지 않는다.
3. 계정 순서가 OAuth → 키일 때, OAuth 계정이 사용량 정지나 크레딧 소진으로 막히면 같은 요청이 키 계정으로 간다. 이 부분은 기존 선택 규칙 그대로다.
4. 키 계정의 실패는 다음처럼 처리한다.
   - 위 크레딧 소진 429: 재시도 없이 `ErrCreditExhausted`로 처리한다. 그 계정은 한 시간 소진 상태가 되고 다음 계정·항목으로 넘어간다.
   - HTTP 404 `error.code=model_not_found`(ChatGPT에만 있는 모델 등): `ErrModelUnsupported`로 처리한다. 기존 규칙대로 그 계정이 한 시간 소진 상태가 되고 다음으로 넘어간다.
   - 401: 기존 키 거부 규칙을 따른다.
5. 키 계정은 ChatGPT 사용량 조회(`wham/usage`)와 `x-codex-*` 헤더 해석을 하지 않는다.
6. 모델 목록 조회의 첫 계정이 키 계정이면 ChatGPT 카탈로그 대신 `/v1/models` 목록을 읽는다.
7. 키 확인이 401·403 등 식별된 거부가 아닌 이유로 실패하면, 콘솔 오류는 그 provider 이름으로 표시된다(`Codex 키 확인 실패 (HTTP <n>)`). 지금은 provider와 상관없이 `Claude 키 확인 실패`로 나온다.
8. DESIGN의 외부 전송 대상 정본(§13.4)에 Codex 키 계정의 목적지가 적힌다. 대상은 api.openai.com의 Responses·모델 목록·API 키 확인이며 인증은 Bearer API 키다. 기존 OAuth 목적지와 구분해 적는다.

**검사.**
- 리뷰 전(구현자): §4 Task 단락의 완료 조건 테스트. gate가 실행한다.
- 착륙 뒤 콘솔 화면 검수(REVIEW-PROTOCOL §8). 운영자가 이 PC의 Theora 콘솔에서 한다. OpenAI 행에 키 입력이 보이는지, 잘못된 키는 오류로 거부되는지, 등록한 키가 `API 키 …<끝 4자>` 행으로 순서 맨 뒤에 붙는지 본다. 화면 모양은 [UI 설계 기준](../core/ui-design-standard.md), 동작은 [UI/UX 원칙](../core/uiux-principles.md)에 맞는지 본다. 증거는 계정 화면 확인 결과다.
- 착륙 뒤 실제 요청 확인. 운영자가 이 PC의 실제 OpenAI 키로 한다.
  - 키 계정을 OpenAI 계정 순서 맨 앞으로 옮기고 설계 대화 한 턴을 보낸다.
  - 답이 정상으로 끝나는지, 그 run의 응답 기록 계정이 키 계정 key(`codex-<n>`)인지 본다. 그런 다음 순서를 되돌린다.
  - 이 확인이 필요한 이유: OAuth Codex 본문(`include:[reasoning.encrypted_content]`, `store:false`, `prompt_cache_key`, `tool_choice:auto`)을 공개 API가 그대로 받는지 설계 시점에 실행해 보지 않았다.
  - 증거는 대화 답과 run의 계정 기록이다.

## 1. 현재 상태와 빠진 것

1. OpenAI provider 표 항목에 키 허용이 없다(`core/codex/provider.go:11` `{ID: "codex", Name: "Codex", Login: true}`). 그래서 `Auth.validate`가 codex 키 파일을 `ErrAuthFileInvalid`로 거부하고(`core/codex/auth.go:107-109`), 콘솔 `/provider/key`도 400으로 거부한다(`cmd/theora/console_provider.go:113-115`).
2. `CodexOptions`는 자격 종류와 관계없이 ChatGPT backend용이다. URL은 `chatgpt.com/backend-api/codex/responses`(`core/codex/options.go:13`), 조회는 `wham/usage`·`codexQuota`·`codexQuotaHeaders`(`:14-16`), 한도 해석은 `codexAccountLimit`(`:17`), 헤더는 `ChatGPT-Account-ID`·`OpenAI-Beta`·`Originator`·`User-Agent`·`session_id`(`:25-28`)다. 키 계정에 쓸 `ModelsURL`도 없다. 키 등록 확인(`Client.CheckAccess`)과 모델 목록은 ModelsURL을 쓴다(`docs/core/design/08-providers.md:64`, `core/codex/catalog.go:82-84`).
3. 공개 API의 크레딧 소진 429를 계정 소진으로 읽는 경로가 없다. `codexAccountLimit`은 `error.type`의 `usage_limit_reached`·`usage_not_included`만 본다(`core/codex/limit.go:105-111`). 그 밖의 429는 재시도하고 한도에 닿으면 `ErrProviderUnavailable`이 된다(`08-providers.md:98`). 그러면 계정을 넘기지 못하고 같은 소진을 다섯 번 다시 보낸다.
4. 공개 API의 모델 없음 404를 모델 미지원으로 읽지 않는다. 공용 규칙은 HTTP 400의 `model is not supported`만 `ErrModelUnsupported`로 바꾼다(`core/codex/client.go:317-321`). 나머지는 `ErrProviderRejected`이고, 계정 선택은 이를 자식 수명 동안의 rejected로 둔다(`08-providers.md:148`). Coral은 같은 문제를 preset Reject로 풀었다(`core/codex/options.go:39-47`).
5. Codex 모델 목록은 `CatalogModels`가 고정 ChatGPT 카탈로그 URL만 읽는다(`core/codex/catalog.go:54-58`). 명령 계층은 provider 이름이 `codex`이면 이 함수를 부르고(`cmd/theora/console_settings.go:328-332`, `cmd/theora/model_roles.go:19-22`), 계정 순서의 첫 계정을 쓴다(`cmd/theora/console_settings.go:286-299`). 첫 계정이 키 계정이면 ChatGPT 카탈로그에 API 키를 보내 실패한다.
6. 키 확인 실패의 마지막 오류 문구가 provider와 상관없이 `Claude 키 확인 실패 (HTTP %d)`다(`cmd/theora/console_key_error.go:32`). 이 함수는 모든 키 provider의 확인 실패를 받는다(`cmd/theora/console_provider.go:164-167`). 지금 Coral·Hive도 같은 잘못된 이름을 보이고, OpenAI 키도 같은 경로로 들어온다.
7. 외부 전송 대상의 정본인 DESIGN §13.4 표의 Codex 행은 `chatgpt.com의 Responses·모델 카탈로그·wham/usage, auth.openai.com OAuth`뿐이다(`docs/core/design/13-security.md:52`). 다른 키 provider는 같은 표에 목적지·경로와 `Bearer API 키` 조건을 적는다(`13-security.md:55-56`). 이 Goal의 키 계정은 api.openai.com으로 키를 보내므로 이 행이 함께 바뀌어야 한다. DESIGN에서 이 host들을 적는 곳을 검색해 보니 §8(`08-providers.md`)과 §13.4 두 곳이었다.

**그대로 쓰는 것(확인).**
- 키 자격 파일 형식·표시 이름(`core/codex/auth.go:51-76`).
- 자격 종류 변경 거부(`auth.go:358`).
- 키 계정의 CLI 버전·프로필 생략(`core/codex/cli_version.go:120`, `cmd/theora/console_profile.go:73`).
- 콘솔 계정 행의 `api_key` 분기와 조회 대상 판정(`cmd/theora/console_accounts.go:45-51`). QuotaURL이 없으면 tracked는 false다.
- 새 계정을 순서 맨 뒤에 붙이기(`cmd/theora/account_login.go:104`).
- 모델 미지원·크레딧 소진의 계정 1시간 소진(`cmd/theora/account_switch.go:322-327`).
- 계정 전환 때 자기 Codex reasoning 제외(`08-providers.md:164`). OAuth 계정의 암호화 reasoning이 키 계정 요청에 실리지 않는다.
- 콘솔 키 등록 계약 테스트는 provider 표를 돌며 Key인 provider를 모두 검사한다(`cmd/theora/console_account_contract_test.go:234-249`).

## 2. 동작

### 2.1 provider 표와 자격

`codex.Providers`의 codex 항목에 `Key: true`를 더한다. `KeyOnly`는 false로 두어 OAuth 로그인이 그대로 남고, `KeyHeader`는 비워 Bearer를 쓴다. 자격 파일 검증·표시·`/provider/key` 허용은 표에서 파생되므로 따로 고치지 않는다. workspace id는 지금처럼 Claude에만 유효하다. 콘솔은 OpenAI에 workspace 필드를 받지 않는다(`console_provider.go:123-126`).

### 2.2 `CodexOptions`의 키 분기

`CodexOptions(auth)`는 `auth.IsAPIKey()`로 갈라진다. Claude의 `Options`(`core/claude/options.go:14`)와 같은 방식이다. OAuth 분기는 지금과 바이트 단위로 같다.

키 분기는 다음과 같다.
- `URL`: `https://api.openai.com/v1/responses`
- `ModelsURL`: `https://api.openai.com/v1/models`
- `QuotaURL`·`Quota`·`QuotaFromHeaders`: 없음. 조회는 `ErrQuotaUnsupported`이고 계정 행은 tracked false다.
- `Encode`: OAuth와 같은 `requestBody`. include·tool_choice·service_tier를 포함한다. 공개 API의 수용 여부는 §0의 착륙 뒤 확인이 본다.
- `Decode`: `decodeProgress`. Codex 출처 reasoning은 기존 규칙으로 전달된다.
- `Headers`: 빈 map. 인증 헤더는 공통 Client가 붙인다.
- `Limit`: 429 본문의 `error.code`가 `credit_balance_exhausted`·`organization_spend_limit_exceeded`·`project_spend_limit_exceeded`·`organization_usage_limit_exceeded` 중 하나이거나 `error.type`이 `insufficient_quota`이면 `ErrCreditExhausted{Status:429}`. 그 밖의 429(`rate_limit_exceeded`·`slow_down` 등)는 nil이며 기존 재시도를 그대로 따른다.
- `Reject`: HTTP 404의 원문 `error.code`가 `model_not_found`이면 `ErrModelUnsupported{Status:404}`. 다른 404와 그 밖의 상태는 nil을 돌려 공용 규칙으로 넘긴다.

`model_not_found` 코드는 공식 오류 문서에 없다. 공개 API가 없는 모델에 주는 응답을 설계 시점에 실제로 확인하지 못했다. 다른 코드가 오면 지금처럼 공용 거부가 되며, 그 사실은 `provider model unsupported`가 아니라 거부 note로 드러난다.

### 2.3 모델 목록

`Client.CatalogModels`가 preset의 출처를 보고 고른다.
- `CatalogURL`이 비어 있고 `ModelsURL`이 있으면 `ListedModels`와 같은 `data[].id` 목록을 돌려준다. 공개 API 목록에는 창 필드가 없으므로 창은 0이다.
- 그렇지 않으면 지금처럼 Codex 카탈로그 URL을 읽는다.

`Catalog`는 지금처럼 양수 창만 남긴다. 그래서 키 계정 목록에서 창은 비고, 역할 창은 저장 능력·코드 표로 정해진다(`cmd/theora/model_roles.go:26-40`). 명령 계층의 `provider == "codex"` 분기는 그대로 두며, 같은 함수가 자격 종류에 맞는 목록을 돌려준다.

### 2.4 키 확인 오류 문구

`claudeKeyRejection`의 마지막 문구를 provider 표시 이름을 받는 `"%s 키 확인 실패 (HTTP %d)"`로 바꾼다. `checkProviderKey`가 표의 Name을 넘긴다. Claude 전용 문구(workspace 400·404)와 401·403 문구는 그대로다. 함수 이름이 Claude 전용처럼 읽히므로 provider 공용 이름으로 바꾼다.

언어 표: 지금 이 문구를 가진 area는 `api.json`이고 새 키도 같은 area에 둔다. 옛 키는 지운다.

### 2.5 DESIGN

이 Task가 다음 절을 현재 동작으로 고쳐 쓴다.

`docs/core/design/08-providers.md`:
- §8.1: 첫 문단의 codex 인증 설명, API 키 문단의 Codex 키 헤더, 콘솔 키 확인 URL.
- §8.2: Responses URL·헤더 문단, 429 Limit 문단, Reject 문단의 Codex 키 규칙.
- §8.3: Codex 카탈로그 항목의 키 계정 목록.
- §8.4: 계정 추가 문단의 키 연결 provider.
- §8.5: Quota 표의 Codex 행에 키 계정은 헤더 해석·조회 없이 `API 크레딧`만 표시함.

`docs/core/design/13-security.md`:
- §13.4: 네트워크 대상 표의 Codex 행. 기존 OAuth 목적지(chatgpt.com의 Responses·모델 카탈로그·wham/usage, auth.openai.com OAuth)는 OAuth 계정 조건으로 남긴다. 키 계정 목적지는 따로 적는다: api.openai.com의 Responses(`/v1/responses`)와 모델 목록·API 키 확인(`/v1/models`), 인증은 Bearer API 키. 표기는 같은 표의 Coral·Hive 행 형식을 따른다.

## 3. 하지 않는 것

1. 크레딧 잔액 표시. 후속 Goal로 한다. 사람이 알려 준 `GET https://api.openai.com/v1/dashboard/billing/credit_grants`는 공식 API 문서에 없다. CodexBar 문서(https://github.com/steipete/CodexBar/blob/main/docs/openai.md)에는 이 경로가 예전 사용자 키에서만 응답하고 프로젝트 키는 거부된다고 적혀 있다. 후속 Goal은 실제 키 또는 Claude식 포털 세션으로 응답을 확인한 뒤 설계한다. 그 Goal이 새 목적지를 더하면 §13.4도 함께 고친다.
2. `OpenAI-Organization`·`OpenAI-Project` 헤더와 그 입력 칸. 여러 조직 계정·예전 사용자 키의 프로젝트 지정이 필요해지면 따로 한다.
3. 별도 `openai` provider, Theora 쪽 지출 상한·금액 추정.
4. 모델 미지원을 계정 전체가 아니라 (계정, 모델) 단위로 좁히는 것. 지금 규칙(`08-providers.md:146`)을 모든 provider에 그대로 둔다. 그래서 ChatGPT 전용 모델로 소진된 키 계정은 한 시간 동안 다른 모델에도 쓰지 않는다.
5. SSE `response.failed`의 `insufficient_quota` code 처리. 기존 사용량 규칙(`08-providers.md:204`, `cmd/theora/account_switch.go:335`)을 그대로 둔다. 이 Goal이 다루는 소진 경로는 HTTP 429다.
6. 프로젝트가 허용하지 않은 service_tier의 400(`Invalid service_tier argument`)을 따로 해석하는 것. 공용 거부로 남는다.
7. 화면 구조 변경. 키 입력 칸은 기존 provider 표의 Key 값으로 나타난다.

## 4. Task

width: tasks 1 chain 1 start 1 review-deps 0

1. **`openai-key` — OpenAI 계정에 API 키 연결을 더한다** (~270)
   - 읽을 것: DESIGN §3(특히 §3.2 금지 어휘, §3.3 테스트 규칙, §3.5), §8.1, §8.2, §8.3, §8.4, §8.5, §13(비밀 비노출), §13.4(네트워크 대상).
   - 다루는 빠진 것: 1–7.
   - 완료 조건 테스트:
     - `TestAuthentication` 표 줄 추가:
       - codex `api_key`만 있는 파일은 LoadAuth가 받고 `API 키 …<끝 4자>`로 표시한다.
       - codex 키 + access_token 혼합 파일은 거부한다.
       - codex 키 Client의 모델 요청은 `Authorization: Bearer <키>`만 싣고 `ChatGPT-Account-ID`·`OpenAI-Beta`·`Originator`·`session_id`가 없으며, 본문은 OAuth Codex와 같다.
       - OAuth codex 요청의 URL·헤더는 바뀌지 않는다.
     - `TestProviderQuota` 표 줄 추가:
       - codex 키의 429 `error.code`가 네 크레딧 코드이거나 `error.type=insufficient_quota`이면 송신 1회로 `ErrCreditExhausted`다.
       - codex 키의 429 `rate_limit_exceeded`는 기존 재시도를 따른다.
       - codex 키 조회는 `ErrQuotaUnsupported`다.
     - `TestProviderRetry` 표 줄 추가:
       - codex 키의 404 `error.code=model_not_found`는 `ErrModelUnsupported{Status:404}`다.
       - 다른 404는 `ErrProviderRejected`다.
       - OAuth codex의 같은 404는 공용 거부를 유지한다.
     - `TestModelCatalog` 표 줄 추가: codex 키 Client의 `CatalogModels`는 `ModelsURL`의 `data[].id`를 창 0으로 돌려주고, OAuth codex는 카탈로그 URL을 읽는다.
     - `TestConsoleAccounts`:
       - provider 표를 도는 키 등록 사례가 codex를 포함해 통과한다. Bearer 모델 GET 1회, 키 저장, `api_key` 행, tracked false를 확인한다.
       - 키가 아닌 provider 거부 사례에서 codex가 빠진다.
       - 비거부 실패(예: 500)는 `<provider Name> 키 확인 실패 (HTTP 500)`과 502다.
     - §13.4 Codex 행이 키 계정 목적지(api.openai.com `/v1/responses`·`/v1/models`, Bearer API 키)를 OAuth 목적지와 구분해 적는지는 독립 검토가 문서 diff로 확인한다. 문서 문장은 테스트로 단언하지 않는다(§3.3).
   - 변경 허용 경로: `core/codex/provider.go`, `core/codex/options.go`, `core/codex/limit.go`, `core/codex/catalog.go`, `core/codex/contract_authentication_test.go`, `core/codex/contract_provider_quota_test.go`, `core/codex/contract_provider_retry_test.go`, `core/codex/contract_model_catalog_test.go`, `core/codex/provider_fixture_test.go`, `cmd/theora/console_key_error.go`, `cmd/theora/console_provider.go`, `cmd/theora/console_account_contract_test.go`, `core/lang/`, `docs/core/design/08-providers.md`, `docs/core/design/13-security.md`, `docs/core/TESTS.md`.
   - touches: `core/codex/provider.go`, `core/codex/options.go`, `core/codex/catalog.go`, `cmd/theora/console_key_error.go`, `cmd/theora/console_provider.go`, `core/lang/en/api.json`, `core/lang/ja/api.json`, `core/lang/zh-Hans/api.json`, `core/lang/zh-Hant/api.json`, `docs/core/design/08-providers.md`, `docs/core/design/13-security.md`.
   - deps: 없음.

   brief — 이유: OpenAI OAuth 크레딧이 떨어진 뒤에도 사람이 등록한 API 키로 작업을 이어 가기 위해서다. 결과: codex 계정 목록이 키 계정을 받아 공개 API로 요청하고, 크레딧 소진·모델 없음을 계정 전환으로 처리하며, 새 전송 목적지를 보안 정본에 적는다. 방법: provider 표의 Key, Claude처럼 자격 종류로 갈라지는 preset, Coral과 같은 Limit·Reject hook, 기존 계정 선택·키 등록 경로를 쓴다.
