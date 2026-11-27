---
description: 직접 요청 provider의 자격과 계정, Vertex AI 서비스 계정과 Gemini 프로토콜, 재시도와 오류 분류
---

# Provider와 계정

Theora는 자격 파일 provider에는 외부 모델 CLI 없이 직접 요청하고 필요한 로그인·refresh도 직접 한다. 이 provider는 `codex`, `claude`, `xai`, `coral`, `hive`, `tokenharbor`, `vertex`이다(`core/codex/provider.go`의 `Providers`). 로그인이 되는 것은 codex·claude·xai이고, 나머지는 키 전용이다. Vertex AI는 일반 API 키 대신 서비스 계정 JSON을 쓴다.

여기에 더해 사용자가 터미널에서 로그인한 공식 바이너리를 turn마다 띄우는 CLI provider `agy`·`claudecode`가 역할 provider 목록(`core/config/context.go`의 `Providers`, `CLIProviders`)에 있다. CLI의 로그인·refresh는 공식 바이너리가 맡는다. Windows agy는 별도로 자격 증명 칸을 계정별로 보관·교대하고 명시적 거절과 quota를 계정에 반영한다 → [[agy-계정과-사용량]], [[구독-CLI-provider]].

## 코드 위치

| 위치 | 역할 |
| --- | --- |
| `core/codex` | 공용 `Client`/`Options`(요청 인코딩·스트림 디코딩·헤더·한도·거절 훅), `Auth`(자격 파일 읽기·refresh·OS 파일 잠금 `LockFile` — 잠금 자체는 `core/fileio`의 `TryLockFile`에 위임하고 `Auth`는 취소 계약만 가진다 → [[환경-준비-캐시]]), 로그인 흐름(`login.go`, `device.go`), 모델 카탈로그, 포털 조회(`portal*.go`), 쿼터·사용량 관측, 비밀 가리기(`redact.go`), 판정기 요청(`judge.go`) |
| `core/claude` | Claude 메시지 프로토콜의 인코드/디코드와 쿼터. `codex`만 import한다 |
| `cmd/theora/providers.go` | provider 이름 → `codex.Options` 프리셋 표(`providerPresets`) |
| `cmd/theora/account_*.go` | 자격 파일 목록·순서·로그인 수락·계정 전환(`fileProvider`)·계정 상태 |
| `core/engine/provider.go` | 엔진 쪽 관찰자(`observedProvider`)와 인증 대기(`providerAuthTime`이 `config.SecretsDir()`의 자격 파일 시각을 본다) |

## 자격과 계정

- 자격은 홈 `~/.theora/secrets/<provider>-auth.json`(첫 계정), `<provider>-auth-<n>.json`(두 번째부터)에만 0600으로 둔다(`accountFileName`, `cmd/theora/account_login.go`). 계정 순서 `accounts.json`, 크레딧 `credits.json`, 포털 세션 `*.portal.json`과 브라우저 프로필 `*.browser/`도 같은 디렉터리이며 호출 지점은 `secretsDir()`(`cmd/theora/home_paths.go`)를 쓴다 → [[홈-비밀-디렉터리]]. 토큰은 로그·DB·오류·콘솔에 넣지 않는다. provider 오류는 알려진 자격 값으로 가린다.
- 계정 순서는 `accounts.json`, 모델 사슬은 역할 목록 순서다. `fileProvider.Complete`(`cmd/theora/account_switch.go`)가 다음 (계정, 모델) 후보를 골라 보내고 막힌 대상은 건너뛴다. 창이 부족한 모델(`ErrWindowTooSmall`)이 먼저 오면 뒤의 작은 창으로 대체하지 않는다. agy 대상에는 Theora 창 판정·compaction을 하지 않는다(`windowTooSmall`이 `sent.Provider != "agy"`일 때만 창을 비교한다) → [[CLI-대상의-루프와-작업-폴더#agy에는 창을 맡긴다]].
- OAuth 자격의 refresh는 엔진이 OS 파일 잠금 아래 하고 UI는 하지 않는다. Vertex 서비스 계정의 메모리 토큰 발급은 별도다(아래 참조). 계정 상태는 홈 `accounts.state`에 두고 한도·잔액 관측은 홈 DB(`quotas`, `quota_observations`)에 쓴다. 포털 조회는 사용량 화면을 볼 때만 한다.
- 로그인은 임시 파일에 먼저 쓰고 `acceptLoggedInAccount`가 provider 일치·중복 계정(`account_already_registered`)을 확인한 뒤 새 번호를 `renameExclusive`로 선점한다. 번호는 한 번 쓰이면 재사용하지 않는다.
- **다시 로그인(relogin).** 구독 계정은 같은 key의 자격 파일을 refresh·UA 갱신과 같은 파일 잠금 안에서 원자 교체한다(`replaceLoggedInAccount`). 순서·번호·크레딧 설정은 바뀌지 않는다. API 키 계정에는 쓰지 않으며 같은 신원이 다른 key에 있으면 거부한다. 토큰 교환 거부에는 짧은 OAuth `error` 식별자만 남긴다.
- 구독 프로필(플랜·만료)은 `account-profiles.json` 캐시를 쓰며 자격 파일 변경, 24시간 경과, 저장된 만료 시각 경과일 때만 다시 묻는다(`cmd/theora/console_profile.go`).

## Vertex AI와 Gemini

`vertex`는 서비스 계정의 GCP 프로젝트를 사용하며 Gemini 고유 `streamGenerateContent` API로 요청한다. 프로젝트는 JSON의 `project_id`, 위치는 `global`이다. 파트너 모델, 별도 프로젝트·지역 선택, gcloud ADC와 OpenAI 호환 엔드포인트는 이 경로의 범위가 아니다. 결제·크레딧 자격은 GCP 쪽 조건에 따르며 Theora가 잔액을 표시하거나 사용 가능성을 보장하지 않는다.

### 자격과 토큰

- 콘솔 키 추가(`cmd/theora/console_provider.go`의 `providerKey`)는 서비스 계정 JSON을 공통 파서로 검증하고 접근 확인 뒤 `service_account`로 저장한다. `core/codex/service_account.go`의 `parseServiceAccount`는 16 KiB 이하, `service_account` 타입, 프로젝트·이메일·PKCS#8 RSA 개인 키를 요구한다. `core/codex/auth.go`의 `IsAPIKey`는 이름과 달리 이 정적 자격도 포함한다. `KeyIdentity`는 이메일과 키 ID로 중복을 정하고 `cmd/theora/console_accounts.go`는 키 계정 행에 이메일을 표시한다.
- `Auth.bearer`는 서비스 계정으로 RS256 JWT를 서명해 Google 토큰 엔드포인트와 교환한다. JSON의 `token_uri`는 목적지로 쓰지 않는다. 토큰은 파일에 쓰지 않고 Auth 메모리에 자격 revision별로 캐시하며 만료 60초 전부터 새로 발급한다. 파일 refresh를 막는 `NoRefresh`에서도 발급할 수 있다. 토큰은 자격 판본이 아니므로 토큰 변경만으로 거부 상태가 풀리지 않는다.
- 요청의 프로젝트 URL·토큰·가림·거부 revision은 같은 자격 스냅샷에서 나온다. 중간에 자격을 다시 읽어도 그 요청은 기존 스냅샷을 쓰고 다음 요청이 새 자격을 쓴다. `authorized`는 401에서 보낸 토큰을 제외하고 한 번 재발급해 재시도한다. 같은 Auth의 동시 401은 새 토큰을 공유할 수 있다. 재차 401이나 403은 공용 자격 거부다.
- `core/codex/auth.go`의 `postToken`은 교환 사실을 분리하고, OAuth `exchangeTokens`는 기존처럼 실패를 거부로 해석한다. 서비스 계정은 확정 거부 응답과 유효하지 않은 성공 본문만 자격 거부로 보고, 연결·읽기 실패와 429·5xx는 일시 장애로 다룬다. `core/codex/redact.go`는 `private_key`를 공통 비밀 필드에 포함하고 원본 및 이스케이프된 값도 가린다.

### 모델과 대화 변환

- `core/codex/options.go`의 `VertexOptions`는 Model Garden 목록에서 이름 마지막 부분이 `gemini-`로 시작하는 모델만 고른다. `core/codex/catalog.go`의 `ListedModels`는 페이지 토큰을 따라 최대 20쪽, 쪽당 1 MiB를 읽는다. 목록에는 창 크기를 추정해 넣지 않는다. 공용 창 측정이 출력 상한 거부 등으로 실패하면 사람이 공식 문서의 창 값을 직접 입력할 수 있다. 강도 측정도 공용 규칙을 쓴다.
- `core/codex/gemini.go`의 `geminiBody`는 지시·메시지·이미지·도구를 Gemini `contents`와 `parts`로 변환한다. 앞선 model 호출에 대한 도구 출력은 호출 순서대로 user content 앞에 놓고, 사이에 끼어든 안내와 이미지는 그 뒤에 둔다. 응답 이름은 대응 호출에서 찾는다. 내부 `CallID`는 호출과 출력을 연결할 뿐 v1 wire의 필드로 보내지 않는다. 강도가 있으면 대문자 `thinkingLevel`로 전달한다.
- `core/codex/gemini_stream.go`의 `decodeGemini`는 텍스트를 합치고 thought 텍스트는 진행 표시에만 쓴다. 함수 호출의 thought signature는 그 호출의 `CallID`를 가리키는 작은 `reasoning` Item으로 기록한다. `geminiBody`는 같은 호출에만 서명을 붙인다. 삭제된 호출의 서명이 다른 호출에 붙지 않으며, model content의 첫 호출에 서명이 없으면 `skip_thought_signature_validator`를 쓴다. `cmd/theora/account_state.go`의 `reasoningOwner`·`providerReasoning`은 이 서명을 vertex 소유로 분류해 다른 provider나 전환된 계정으로의 전달을 제한한다. Gemini 고유 API를 쓰는 이유도 서명을 호출 part에 보존하기 위해서다.
- 스트림은 `STOP`을 완료, `MAX_TOKENS`를 미완료로 읽고 다른 종료 이유와 차단은 실패로 기록한다. usage는 입력·암묵 캐시 입력·출력과 thought 토큰을 관측한다. 명시적 `cachedContents` 생성은 하지 않는다.

실제 서비스 계정으로 계정 추가, 모델 목록, 측정, run과 과금 차감을 운영 관찰하는 것은 설계의 별도 확인 항목이다. 이 위키 갱신에서는 그 실행이나 성공을 확인하지 않았다.

## 요청 재시도와 오류 뜻

`codex.Client.Complete`(`core/codex/client.go`)는 연결 실패·408·429·5xx에 짧은 지수 재시도(최대 5회)를 한다. 429는 provider `Limit` 훅, 그 밖의 non-2xx(408·5xx 제외)는 provider `Reject` 훅 → 400 "model is not supported" → 401·403 → 나머지 순으로 판정한다. HTTP 429 훅과 stream `failed`는 `core/codex`의 코드 표 하나로 뜻을 정한다.

| 코드·조건 | 오류·계정 상태 | 최종 실패 |
| --- | --- | --- |
| `usage_limit_reached` | quota, 계정 상태 없음, 사용량 멈춤 | `provider_unavailable` |
| `insufficient_quota`, `credit_balance_exhausted`, 지출 한도 계열 | credit, 계정 `exhausted`·`credit:`, 끝나는 시각 없이 유지, 잔액 조회가 풀 때까지(아래 "크레딧 소진 유지와 풀림") | `provider_unavailable` |
| `usage_not_included`, 훅이 가리지 않은 401·403, 로그인 없음·refresh 실패 | 자격 거절 `ErrProviderRejected`, 계정 `rejected` | `provider_rejected` |
| `context_length_exceeded` | context 초과, 계정 상태 없음 | `context_overflow` |
| 모델 미지원 코드, 400 "model is not supported" | `ErrModelUnsupported`, 계정 `exhausted`·`model_unsupported:`로 1시간 쉼 | `provider_unavailable` |
| 훅이 분류하지 않은 나머지 4xx, 표에 없는 stream `failed` | 요청 거부 `ErrRequestRejected`, 계정 상태 없음 | `internal_error` |

- 사용량 멈춤은 재시도 없이 그 응답에서 끝난다. 사용률이 한도를 넘으면 provider가 100%를 넘는 값(Anthropic 헤더의 `5h-Utilization: 1.06` 등)을 보내는데, 이 값은 유효한 관측이라 창에 그대로 남는다(깎지 않는다). 사용률 해석 다섯 곳(`core/claude/quota.go`의 `quotaFromHeaders`·`claudeQuota`, `core/codex/quota_headers.go`의 `headerPercent`, `core/codex/quota.go`의 `codexQuota`·`xaiQuota`)은 상한을 두지 않고 변환한 최종 값이 유한한 0 이상일 때만 창을 만든다. 예전에는 상한을 넘는 값을 버려 한도를 넘긴 응답에서 그 창이 사라졌고, 남은 창이 가득하지 않아 일반 재시도로 빠져 같은 429를 여러 번 보내다 `model request retry limit`으로 끝났으며 다음 계정으로도 넘어가지 못했다. `xaiQuotaHeaders`는 `remaining`/`limit`에서 계산해 100을 넘지 않고 `coralQuota`는 창을 만들지 않는다.
- 요청 거부는 그 요청 안에서만 같은 (계정, 모델)을 빼고 다음 대상으로 넘기며(전환 reason `request`) 다른 run·다음 요청에는 남지 않는다. 모든 대상이 거부하면 오류 원문을 run 결과에 남긴다.
- `rejected`는 거부를 낸 자격 판(API 키·서비스 계정 원본·access token·refresh token) 동안 유지하고, 자격 파일이 다른 판으로 바뀌면 풀린다. 이전 판의 늦은 거부는 새 판을 막지 않는다. 남은 대상이 없으면 엔진 admission과 해당 설계 대화는 자격 파일이 바뀔 때까지 인증 대기한다. 요청 거부는 인증 대기를 만들지 않는다.
- provider 장애와 소진은 Task의 결함이 아니다. 전역 backoff이며 attempt를 쓰지 않는다([[Task-생명주기]]).
- 요청 전에 건너뛴 대상(이유·창·초기화 시각)은 `Tried`와 별도로 `Response.Skipped`에 담겨 run 이벤트와 `theora log`에 남는다 → [[건너뛴-모델-기록]].
- 오류로 끝난 마지막 대상의 실패 응답 usage도 버리지 않는다. `fileProvider.Complete`의 `triedError`가 실패 응답을 `Tried`에 넣고 `sendAccount`가 실패 응답에도 Provider·Model·Account를 채워 `usage` 표 `tried` 행이 한 번 생긴다(HTTP·CLI 공통).
- CLI provider의 모델 미지원은 위 계정 단위 1시간 쉼 대신 (provider·모델·강도) 단위 쉼(`accounts.state`의 `cli_cooldowns`)으로 기록된다 → [[구독-CLI-provider#사슬·계정·설정에 잇기]].

## 모든 대상이 막혔을 때의 오류

`fileProvider.Complete`(`cmd/theora/account_switch.go`)는 `nextModel`로 (계정, 모델) 후보를 고르다 대상이 없으면 `noTarget`으로 최종 오류를 정한다. 오류 종류는 사유에 따라 갈린다. 둘 다 `provider_unavailable`이다.

| 막힘의 구성 | 최종 오류 | 대화 턴 |
| --- | --- | --- |
| 마지막 선택에서 `quotaSkip`으로 건너뛴 대상이 있거나, 이 요청에서 사용량 멈춤(`accountResult`의 상태 `quota`)으로 끝난 대상이 있음 | `ErrQuotaReached`. `Quota.Windows`는 마지막 선택의 차단 창만, `Body`는 마지막 사용량 멈춤 원문 | `사용량 부족 · <provider> / <model> · <MM-DD HH:MM> 리셋 · …` 줄(`core/engine/designer.go`의 `designQuotaText`). 차단 창이 없으면 리셋 절이 없다 |
| 크레딧 소진·모델 미지원만 | `ErrAccountExhausted`, `Until`은 마지막 선택의 `until` | 일반 턴은 줄 없이 대기, 검토 지적 반영 턴은 `provider_unavailable` 문구 |
| 둘 다 아님 | 마지막 요청 거부·자격 거부, 시도가 없으면 로그인 없음. 단 사슬에 바이너리가 없어 빠진 CLI 대상이 있으면(`blockedTargets.missing`) 인증 대기 대신 바이너리 없음 `ErrProviderUnavailable`(전역 backoff 재시도) | 지금까지와 같음 |

- **관측과 사실을 나눈다.** 저장 상태(`quotas`, `accounts.state`)에서 읽은 막힘은 선택 한 번의 관측이다. `blockedTargets`(`cmd/theora/quota_skip.go`)는 `nextModel` 한 번이 새로 만들어 돌려주고 `Complete`는 앞선 선택의 것을 이어 쓰지 않는다. `usage`·`until`·`changed`와 차단 창 목록(`windows`, `selectAccount`의 `quotaSkip`이 돌려준 창, 같은 계정·창은 한 번)을 담는다. 반면 이 요청이 받은 사용량 멈춤은 요청 동안 남는 사실이라 `Complete`가 지역 변수 `quota`(`ErrQuotaReached`)로 따로 갖는다.
- **이유.** 한 요청 안에서도 저장된 창은 바뀐다. `quotaRecheck`의 조회 결과를 `keepQueried`가 그 계정의 창 전체로 바꿔 쓰므로, 앞선 선택에서 건너뛴 창이 뒤 선택에서는 없을 수 있다. 앞선 선택에서만 보인 막힘이 마지막 실제 오류(요청 거부 등)를 소진 실패로 바꾸거나 사라진 창의 리셋 시각을 남기지 않게 하려는 규칙이다. 사용량 멈춤 오류가 담은 창을 직접 모으지도 않는다. 그 창은 `accountResult`가 저장하고, 그 계정이 여전히 막혀 있으면 다음 선택에서 `quotaSkip`(모델에 적용되는 창 중 reset이 가장 늦은 것)이 같은 기준으로 돌려준다. 그 모델을 막지 않은 창의 리셋이 보이지 않게 하는 선택이다.
- **창 없는 사용량 멈춤.** Codex `usage_limit_reached` 본문에 50% 헤더 창, stream `failed`의 `rate_limit_exceeded`, 다시 조회하니 가득한 창이 없는 경우가 있다. 그래서 사용량 멈춤 판정은 창이 모였는지가 아니라 상태 `quota` 사실로 한다.
- **엔진은 그대로.** `core/engine`의 `finishDesignTurn`이 `ErrQuotaReached`만 `사용량 부족` 줄로 끝내므로 계정 층이 맞는 오류를 돌려주는 것이 경계다. 엔진이 `ErrAccountExhausted`를 사용량 부족으로 다시 추측하게 하지 않았다. 한도가 풀려도 스스로 이어가지 않고 사용자가 다시 보내면 답하지 못한 메시지를 포함해 이어간다. Task run은 둘을 `provider_unavailable`로 같게 다룬다.
- 계약 설명은 `docs/core/DESIGN.md` §8. 한도 초과의 실제 화면은 아직 운영에서 관찰하지 못했다(다음 Claude 5시간 한도 초과 때 확인할 계획이며 지금은 미확인이다).

## 크레딧 소진 유지와 풀림

크레딧 없는 계정을 시간 경과로 다시 시험하지 않는다. 예전에는 1시간 쉬고 다시 골라, 첫 순서의 크레딧 없는 API 키가 1시간마다·엔진 재시작마다 실제 요청으로 재확인됐고 그때마다 계정 전환으로 그 run이 reasoning 문맥을 잃었다(`SwitchedProviders`, `providerReasoning`). 현재 규칙은 `cmd/theora/account_switch.go`, `cmd/theora/account_state.go`, `cmd/theora/quota_skip.go`, `cmd/theora/child_signals.go`에 있다.

- **상태.** 크레딧 소진은 `accounts.state`의 `exhausted` + 사유가 `credit:`로 시작하는 상태이며 `Until`이 없다. 판별은 `creditExhausted`(`account_state.go`) 하나를 `selectAccount`·`recordAccountOutcome`·`markAccountActive`·`resetAccounts`·`keepQueried`가 같이 쓴다. 원문이 빈 오류도 같다. 모델 미지원(`model_unsupported:`)의 1시간 쉼과 재시작 복원은 그대로다.
- **기록은 한 곳.** `sendAccount`가 `client.Complete` 결과를 `accountOutcome`으로 판정해 크레딧 소진이면 그 자리에서 `recordAccountOutcome`을 부른다. 역할 요청·판정 요청(`judgeComplete`)·캐시 갱신(`refreshAccount`)이 모두 이 길을 지나므로 세 길 모두 소진을 남긴다. 판정·캐시 갱신은 그 밖의 결과를 여전히 기록하지 않는다. 역할 요청의 `accountResult`는 크레딧 소진을 다시 쓰지 않아, 두 처리 사이에 잔액 조회가 상태를 풀어도 같은 실패가 되살리지 못한다.
- **우선순위와 지킴.** `recordAccountOutcome`은 크레딧 소진 > 자격 거부 > 그 밖의 순이다. 직전이 크레딧 소진이면 늦은 모델 미지원·자격 거부·성공이 덮지 못하고(`markAccountActive`도 시각과 무관하게 지우지 않음), 새 결과가 크레딧 소진이면 먼저 기록된 거부를 바꾼다. 그래서 거부가 재시작(`resetAccounts`)이나 자격 판 변경(`replacedRejections`)으로 지워져도 잔액 확인 없이 다시 고르지 않는다. `selectAccount`는 `accountExhaustion`으로 이 계정을 시각 없이 막고, 크레딧 소진·모델 미지원만으로 모든 대상이 막히면 `ErrAccountExhausted`(전역 backoff)다. 사용량 창이 섞이면 위 "모든 대상이 막혔을 때의 오류" 규칙이 우선한다. `resetAccounts`는 크레딧 소진과 끝나지 않은 모델 미지원을 되살리고 `rejected`·`active`는 버린다(거부는 재시작에 풀린다).
- **풀림은 잔액 조회 하나.** 기록 때 그 계정의 `quotas[key].CreditState`를 `accountState.Credit`에 적는다. `fileProvider.quota`(`child_signals.go`)는 조회 시작 시각을 호출 지역값으로 잡아 `keepQueried`(`quota_skip.go`)에 넘긴다. `keepQueried`는 그 시작이 소진 상태의 `At`보다 뒤일 때만 본다. 결과가 `none`이면 `Credit`을 `none`으로, `At`을 그 조회 시작으로 바꾸고, `usable`이며 기록된 `Credit`이 `usable`이 아니면 상태를 지운다. 조회 실패, 이미 `usable`이던 소진 때의 `usable`(지출 한도처럼 잔액이 아닌 원인), 더 오래 전에 시작해 늦게 도착한 결과는 아무것도 바꾸지 않는다. 기동 때 읽은 저장 잔액(`setQuotas`)과 응답 헤더 관측(`saveQuota`)도 풀지 않는다. 자격 판은 토큰 자동 갱신에도 바뀌어 크레딧 변화의 근거가 아니므로 쓰지 않는다.
- **잔액을 읽을 수 없는 계정.** 포털 세션이 없는 API 키는 소진 때 `Credit`이 빈 값이다. 크레딧을 채운 뒤 계정 줄에서 포털 로그인으로 잔액을 읽게 하면 사용량 조회가 `usable`을 읽어 풀린다. 연결 해제 뒤 다시 연결하면 새 key라 옛 상태와 무관하다.
- **화면.** 콘솔 계정 줄은 기존 `크레딧 소진` 배지를 그대로 쓰며 `Until`이 없어 `…까지` 설명이 붙지 않는다 → [[콘솔]].
- **전환 로그 reason.** `previousTarget`은 직전 계정이 `rejected`·`exhausted`가 아니면 그 계정이 그 모델에서 `quotaSkip`으로 건너뛰어질 때만 `quota`, 아니면 `order`(앞 순서 계정으로 복귀)를 준다. 이전에는 이 경우를 모두 `quota`로 적어 증상이 사용량 대체처럼 보였다. agy에는 세 번째 값 `slot`이 있다. 로그인 칸 획득 실패나 선택 순회 중 칸 점유·사전 정산 실패로 직전 agy 대상을 실제로 건너뛰어 다른 계정·모델로 우회할 때만 `from="agy/..."`과 가림 처리된 `detail`을 남긴다 → [[agy-계정과-사용량#시작 정산 뒤 재확인과 칸 우회 전환 기록]].
- **하지 않은 것.** 시간·재시작·토큰 갱신으로 재확인하기, 크레딧 소진을 자격 판에 묶기, 코드를 잔액형·한도형으로 나눠 규칙 둘 두기, 계정 순서 변경, 콘솔 "다시 시도" 버튼. 계약 설명은 `docs/core/DESIGN.md` §8.

## 엔진에서의 반영

`observedProvider.Complete`는 응답마다 엔진 상태를 갱신한다: 성공이면 backoff를 0으로 되돌리고, `ErrProviderUnavailable`이면 `limits.provider_backoff_initial`에서 두 배씩 `provider_backoff_max`까지 늘린 `startAfter`를 정하고 그 시각에 `Wake`를 예약한다(`core/engine/wake.go`의 `wakeAfter`). `ErrProviderRejected`는 `observeAuth` → 인증 대기 pause로 이어진다. `canStart`가 이 상태를 보고 새 구현 admission을 막는다 → [[엔진-스케줄러]]. 인증 대기와 setup 필요는 콘솔 받은편지함에 행으로 나온다 → [[콘솔]].

provider 요청 키(`CacheKey`, `RunID`)는 프로젝트 key를 접두로 붙여 프로젝트끼리 캐시 이름공간을 나눈다(`projectProvider`, `core/engine/types.go`).
