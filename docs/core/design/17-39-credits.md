### 17.39 한도는 사용량으로 판단한다 (계정 잠금 없앰, 크레딧 허용 설정, 10분 조회)

**관측 (2026-10-10, 운영 세션).**
- 09:40 KST reviewer(`roles.reviewer` = `claude-fable-5-1`, run 1600)가 Anthropic 429 `rate_limit_error`를 받았다. 이번 주 Fable 전용 주간 한도가 100%였다. §17.14-3대로 `anthropic-ratelimit-unified-status: rejected`이므로 `ErrAccountExhausted{Until: unified-reset}`가 되었고, reset이 주간 리셋(3시간 뒤)이라 §17.14-2의 상한으로 `exhausted_until` = 지금 + 1시간이 됐다. 상태가 계정 단위(§17.15 결정 6)라 같은 계정의 `claude-opus-5-5`도 10:40까지 쓰지 못했다. implementer는 codex로 넘어갔고, reviewer를 Opus로 바꾼 뒤의 run 1613~1615는 요청 없이 `account_exhausted`로 실패했다. 같은 시각 `oauth/usage`는 5h 5%, 주간 전체 77%, `weekly_scoped`(Fable) 100%였고 Opus 요청은 200이었다. 운영 세션이 엔진을 멈추고 `accounts.state`의 claude 항목을 지운 뒤 다시 켰다.
- **Fable 거절 응답 원문 (같은 날, 운영 자격으로 한 번 보냄).** HTTP 429, 본문 `{"type":"error","error":{"type":"rate_limit_error","message":"This request would exceed your account's rate limit. Please try again later."},…}`. 헤더: `anthropic-ratelimit-unified-status: rejected`, `-representative-claim: seven_day_overage_included`, `-7d_oi-utilization: 1.0`, `-7d_oi-status: rejected`, `-7d_oi-reset`, `-7d_oi-surpassed-threshold: 1.0`, `-7d-utilization: 0.77`, `-7d-status: allowed_warning`, `-5h-utilization: 0.09`, `-5h-status: allowed`, `-overage-status: rejected`, `-overage-disabled-reason: out_of_credits`, `retry-after: 8417`(리셋까지 초). **거절 응답에도 창마다 사용률이 온다.** `unified-status`는 계정 전체 값처럼 보이지만 Fable 창 하나로 `rejected`가 됐다. 같은 계정의 Opus 200 응답에는 `7d_oi` 헤더가 없다 (§17.11 재관측과 같다).
- 같은 날 xAI billing(`?format=credits`): `creditUsagePercent` 72, `onDemandCap.val` 0, `onDemandUsed.val` 0, `prepaidBalance.val` 0. Codex 응답 헤더: `x-codex-credits-has-credits: True`, `-balance: 62400.65…`, `-unlimited: False`.
- 지금의 잠금은 "방금 거절됐으니 당분간 묻지 않는다"는 기억이다. 요청마다 목록 첫 항목부터 보므로(§17.15-3) 기억이 없으면 매 턴 429를 받는다. 그런데 기억이 리셋 시각(최대 1시간)까지 가므로, 리셋권·크레딧 충전으로 풀려도 엔진은 계속 피하고, 모델 전용 한도 하나가 같은 계정의 다른 모델까지 막는다.

**사용자 결정 (2026-10-10).**
1. 시각으로 잠그지 않는다. 사용량을 알고 있으므로 **해당 창이 100%면 그 대상을 건너뛰고** 목록의 다음으로 간다.
2. 429를 받으면 그 응답 헤더의 사용률로 사용량을 갱신한다 (거절 응답에 값이 있다. 값을 지어내는 대비책은 두지 않는다).
3. 크레딧(한도 뒤 과금) 사용 여부는 구독 계정마다 설정에서 정한다 (console-regroup §0(10)의 변경).
4. Codex·xAI에도 같은 규칙을 쓴다.
5. 건너뛰는 대상이 있는 동안 그 계정의 사용량을 10분마다 조회한다.

이 결정은 §17.15 결정 4("미리 건너뛰지 않는다")와 결정 6의 소진 부분(계정 단위)을 바꾼다. 거부(`rejected`)와 모델 미지원(§17.19-1)은 이 절이 바꾸지 않는다.

#### 17.39-1 창과 모델

- **창의 적용 범위.** 라벨이 `<기간> · <이름>` 꼴인 창(지금은 Claude의 `1주 · Fable`)은 **모델 전용**이며, 모델 id를 소문자로 바꾼 값에 `<이름>`의 소문자가 들어 있는 모델에만 적용된다 (`1주 · Fable` → `claude-fable-5-1`). 그 밖의 창은 그 계정의 모든 모델에 적용된다 (Claude `5h`·`1주`, Codex `5h`·`1주`·`<시간>h`, xAI `1주`).
- **판단에 쓰지 않는 창.** `ResetsAt`이 zero인 창(xAI 헤더의 `요청`·`토큰`)과 `ResetsAt`이 지난 창. 리셋이 지난 창은 값이 낡았으므로 다음 응답·조회가 새 값을 줄 때까지 100%로 보지 않는다.
- **Claude 헤더의 모르는 창.** §17.11-3은 `5h`·`7d`·`7d_oi` 밖의 `k`를 버린다. 이를 바꿔, 모르는 `k`는 그 요청의 모델 전용 창으로 둔다: 라벨 `<k> · <요청 모델 id>`. 이런 헤더는 그 모델 응답에만 온다고 본다 (`7d_oi`가 Fable 요청에만 오는 것과 같다). 그래서 `QuotaFromHeaders`는 요청 모델 id를 인자로 받는다. `7d_oi` → `1주 · Fable` 표는 그대로다 (`oauth/usage`의 `weekly_scoped` 라벨과 같아야 두 출처가 같은 창을 갱신한다).

#### 17.39-2 크레딧

- **적용 범위.** `credits.json`은 구독 계정의 한도 뒤 추가 사용량에만 해당하며 Claude API 키의 조직 API 크레딧에는 영향을 주지 않는다. 키는 provider 이름이 아니라 계정 key다. 첫 계정의 key가 provider 이름과 같으면 그 값만 적용하며 예전 provider 단위 값을 다른 계정으로 옮기지 않는다.
- **설정.** `.theora/config/credits.json` (0600, temp+rename): `{"claude":true,"codex-2":false}`. 계정 key가 없거나 파일이 없으면 `false`(크레딧을 쓰지 않는다). `accounts.json`과 같은 이유로 `theora.json`에 넣지 않으며 같은 규칙으로 읽는다: `fileProvider`가 mtime이 바뀌었을 때만 다시 읽고, 형식이 틀리면 WARN 한 줄과 함께 파일이 없는 것처럼 읽는다 (§17.14-1).
- **쓸 수 있는 크레딧 (계정마다, `Quota.CreditState` `"usable"`·`"none"`·`""`(모름)).** 응답 헤더와 조회가 모두 갱신한다. 규칙은 하나다: 출처가 아래 필드를 주면 그 값으로 바꾸고, 그 필드가 없으면(헤더가 빠진 응답, 형식에 필드가 없는 조회) 이전 값을 남긴다. `""`는 아직 어느 출처도 값을 주지 않은 계정뿐이다. 아래 필드는 모두 `usable`·`none` 중 하나를 정하므로, 충전·활성화 뒤의 조회(17.39-4)는 `none`을 `usable`로 바꾼다.
  - Claude: 헤더 `anthropic-ratelimit-unified-overage-status`가 `allowed`·`allowed_warning`이면 `usable`, `rejected`면 `none`. 조회는 `extra_usage.is_enabled`가 참이면 `usable`, 거짓이면 `none`.
  - Codex: 헤더 `x-codex-credits-unlimited`가 `True`이거나 `x-codex-credits-has-credits`가 `True`면 `usable`, `has-credits`가 `False`면 `none`. 조회는 `credits.unlimited`·`credits.has_credits`로 같게 정한다.
  - xAI: 조회의 `prepaidBalance.val` > 0이거나 `onDemandUsed.val` < `onDemandCap.val`이면 `usable`, 아니면 `none` (필드 이름대로의 해석이며 0이 아닌 값은 관측하지 않았다. 처음 관측하면 운영 세션이 이 항목에 적는다). 헤더는 갱신하지 않는다.
- **store.** `quotas`에 열 `credit_state TEXT NOT NULL DEFAULT ''`를 더한다. `SaveQuota`·`MergeQuota` 모두 값이 비어 있지 않을 때만 바꾼다 (위 규칙). `MergeQuota`는 바뀌면 `true`다. `GET /api/quotas` 행에 `credit_state`를 더한다.

#### 17.39-3 고르기 (`fileProvider`)

- **건너뛰기.** §17.15-3에서 항목의 계정이 "쓸 수 있다"의 조건에 하나를 더한다: 그 계정의 창 중 그 항목 모델에 적용되고(17.39-1) 판단에 쓰는 창이 `UsedPercent` ≥ 100이면 쓸 수 없다. 단 `credits.json`의 그 계정 key가 `true`이고 그 계정의 `CreditState`가 `usable` 또는 `""`이면 쓸 수 있다 (모르면 보내고 provider가 판단하게 한다. 거절되면 그 응답 헤더가 `none`을 준다). 판단은 요청마다 메모리 사본으로 한다: 엔진 자식이 시작할 때 `quotas` 표를 읽고, `MergeQuota`·`SaveQuota`를 부를 때 같은 값으로 바꾼다. 재시작을 넘는 기억은 `quotas` 표이며 따로 두지 않는다.
- **시도 단위.** 한 `Complete`에서 같은 (계정, 모델)을 두 번 쓰지 않는다. 사용량 때문에 끝난 시도(`ErrQuotaReached`, 아래 SSE failed)는 그 (계정, 모델)만 시도한 것으로 두고, 같은 계정은 목록의 다른 모델에 다시 쓸 수 있다 (예: Fable 429 → 같은 claude 계정의 Opus). 거부·모델 미지원은 §17.14-2·§17.15-3대로 계정 단위다.
- **API 크레딧 소진 예외.** `ErrCreditExhausted`(잔액 부족·지출 한도)는 `exhausted`, `until` 지금 + 1시간, `reason` `credit: <본문>`으로 계정 전체를 건너뛰고 같은 요청을 다음 계정·대상으로 보낸다. 전부 막히면 `ErrAccountExhausted`다. 1시간 뒤 다시 시도하고 소진이면 다시 1시간이며, 재시작 때는 이 소진을 되살리지 않는다 (모델 미지원만 남기는 규칙 유지). 지출 한도 429 `enforced_spend_limit_reached`는 백오프 재시도가 아니라 이 예외다.
- **429 (`Client`).** 429 응답에도 `QuotaFromHeaders`를 부른다. 돌려받은 창 중 `UsedPercent` ≥ 100인 것이 있거나, Codex 본문 `error.type`이 `usage_limit_reached`면 재시도 없이 `ErrQuotaReached{Quota, Body}`로 끝낸다 (`Quota`는 헤더에서 읽은 창. 없으면 빈 값. `Unwrap`은 `ErrProviderUnavailable`. Body는 scrub한 본문). Codex `usage_not_included`는 지금처럼 거부다. 그 밖의 429는 지금처럼 백오프 재시도(§8.2)이며, 재시도 한도에 닿으면 `ErrProviderUnavailable`이다. 백오프한 429의 헤더도 버리지 않는다: `Client`는 이번 호출에서 읽은 헤더(429들과 최종 응답)를 창 라벨·필드별로 누적한다. 같은 라벨의 창과 같은 필드(plan·credits·`CreditState`)는 나중 관측이 이기고, 다른 라벨의 창은 남는다 (§17.11-3 `MergeQuota`와 같은 규칙). 최종 결과(성공 응답 또는 재시도 한도 오류와 함께 돌려주는 `Response`)의 `Quota`는 이 누적값이다. `fileProvider`는 지금처럼 오류와 관계없이 `Response.Quota`가 있으면 병합한다.
- **`ErrQuotaReached` (`fileProvider`).** 그 계정 key로 `Quota`를 병합한 뒤 위 판단을 다시 한다. 그 대상이 이제 쓸 수 없으면 같은 요청을 다음 계정·항목으로 보낸다. 쓸 수 있다고 나오면(헤더에 그 모델의 100% 창이 없음: Codex 본문만 있던 경우, xAI의 `요청`·`토큰`) 그 계정의 `Client.Quota` 조회를 곧바로 한 번 하고 (15초 ctx, 계정마다 1분에 한 번까지. 성공은 `SaveQuota`, 실패는 `SaveQuotaError`. §17.11-3 새로고침과 같은 코드) 다시 판단한다. 그래도 쓸 수 있으면 일시적 거절로 보고 이번 `Complete`에서만 그 계정을 시도한 것으로 둔 채 다음 계정·항목으로 같은 요청을 보낸다. 어느 경우에도 `accounts.state`의 계정 상태는 바꾸지 않는다.
- **SSE failed 응답.** `ErrorCode`가 `usage_limit_reached`·`rate_limit_exceeded`·`insufficient_quota`인 응답(§17.14-2)은 빈 `Quota`의 `ErrQuotaReached`와 같이 처리한다 (조회 후 판단). 이 응답은 `Status` `failed`인 채로 돌려주지 않는다 (engine `observedProvider`가 auth pause로 보지 않게). `context_length_exceeded`는 지금처럼 전환 없이 그대로 돌려주고, `server_is_overloaded`·`server_error`는 지금처럼 `Client`가 재시도한다 (§17.19-1). 그 밖의 code는 지금처럼 거부다.
- **쓸 수 있는 것이 없으면.** 목록의 대상 중 하나라도 사용량(건너뛰기·`ErrQuotaReached`·위 SSE failed) 또는 모델 미지원(§17.19-1)으로 막혔으면 `Response{Tried}`(failed 응답은 담지 않는다)와 `ErrAccountExhausted`를 돌려준다. `Until`은 건너뛰게 한 창의 `ResetsAt`과 모델 미지원 `exhausted_until` 중 가장 이른 값이고, 일시적 거절만 있어 아는 시각이 없으면 zero다. agent loop는 지금처럼 `provider_unavailable`·§4.4 백오프다. 막힌 이유가 거부뿐이면 지금처럼 이번 `Complete`의 마지막 결과(거부 또는 failed 응답 → auth pause)다. 아무것도 시도하지 못했으면 지금처럼 `not logged in`이다.
- **없애는 것.** 사용량 때문에 `accounts.state`에 `exhausted`를 쓰는 것, 그 `until`의 1시간 상한과 zero면 10분 규칙(§17.14-2·§17.15-3), Codex·Claude `Limit` hook의 `ErrAccountExhausted`(§17.14-3. 위 `Client` 규칙이 대신한다), 429 재시도 한도 뒤의 `ErrAccountExhausted{Until: zero}` fallback(§17.14-3). `exhausted`는 모델 미지원(§17.19-1)과 위 API 크레딧 소진 예외에 남는다. §17.15-3의 `exhausted_until` 규칙은 모델 미지원에만 남는다. 엔진 자식이 시작할 때 `accounts.state`의 `exhausted` 중 `reason`이 `model_unsupported: `로 시작하지 않는 것은 되살리지 않는다.
- **기록.** 대상을 건너뛸 때마다 INFO를 남기지 않는다 (요청마다 나온다). 계정·모델별 건너뛰기 판단이 바뀔 때(시작·끝) INFO `provider quota skip`(account, model, 창 라벨, used_percent, resets_at, credits 설정(계정 key로 읽음)·상태) 한 줄을 남기고 wake 주소에 접속한다. 전환 로그 `provider model switch`·`provider account switch`의 reason은 `quota`다.

#### 17.39-4 10분 조회 (엔진 자식)

- 엔진 자식은 tick마다 메모리 사본을 보고, **지금 건너뛰는 창이 하나라도 있는 계정** 중 마지막 조회(성공·실패 모두, 17.39-3의 즉시 조회 포함)가 10분보다 오래된 계정을 §17.11-3 새로고침 작업과 같은 goroutine으로 조회한다 (돌고 있으면 그 작업이 덮는다). 건너뛰는 계정이 없으면 조회하지 않는다. 리셋권을 쓰거나 크레딧을 충전하면 늦어도 10분 뒤 조회가 100% 미만이나 `usable`을 주고 다음 요청부터 그 대상으로 돌아온다. 새로고침 버튼은 바로 반영한다.
- 마지막 조회 시각은 메모리에만 둔다 (재시작 직후 건너뛰는 계정은 곧바로 한 번 조회된다).

#### 17.39-5 화면

- **설정 → Provider 계정.** 구독 계정 행의 동작 칸에 체크박스 `한도 뒤 크레딧`(처음 값은 `credits.json`)을 둔다. 바꾸면 `POST /provider/credits` `{account, allow}`가 0600 temp+rename으로 쓰고 wake한다. account는 세 provider의 `readAccountOrder`가 자격 파일로 찾은 key이며 API 키 계정이 아니어야 하고 allow는 bool이어야 한다(아니면 400). accounts.json에 없어도 자격 파일이 있으면 찾는다. 쓸 때 찾은 구독 계정에 없는 키를 지운다. 엔진이 꺼져 있어도 쓰며 `GET /api/settings`의 `credits`는 찾은 구독 계정 key → bool 사전이다.
- **사용량 칸.** `quotaCells`(§17.37)의 창 줄에서, 판단에 쓰는 창이 100% 이상이면 `건너뜀` 칩을 붙인다 (그 계정 key가 크레딧 허용이고 `credit_state`가 `none`이 아니면 대신 `크레딧` 칩). 계정 배지 `한도 소진 · <until>까지`는 모델 미지원에만 남고, API 크레딧 소진 예외는 `크레딧 소진 · <until>까지`다.

#### 17.39-6 구현 순서와 범위

이 절의 Task가 고친다: §3.2 "설정은 한 파일"의 예외에 `credits.json`(17.39-2), §17.11-3(429 응답의 헤더 hook, `QuotaFromHeaders`의 모델 인자, Claude 모르는 `k`, `credit_state`, "주기 조회는 없다" → 17.39-4), §17.14-2·§17.14-3·§17.15-3(위 "없애는 것"과 시도 단위), §17.15 결정 4·6 끝에 "사용량 판단은 §17.39가 바꿨다" 한 줄, §17.15-5의 전환 reason에 `quota`, §17.19-1-3의 "§17.14-2의 상한" 참조.

1. **`quota-skip`** — 17.39-1, 17.39-2(설정 읽기·`CreditState`·store), 17.39-3. 완료 조건:
   - `TestClaudeRejectedHeadersMergeQuota`: 위 관측의 Fable 429 헤더 → 재시도 없이 `ErrQuotaReached`, 창 `1주 · Fable` 100·`1주` 77·`5h` 9, `CreditState` `none`.
   - `TestScopedWindowSkipsOnlyThatModel`: 같은 claude 계정에서 `1주 · Fable` 100 → 목록 `[fable, opus]`의 요청이 opus로 가고 `accounts.state`의 claude 계정이 `exhausted`·`until`을 갖지 않음 (성공의 `active` 기록은 지금 그대로).
   - `TestFableQuotaThenOpusSameAccount`: 미리 아는 사용량 없이 Fable 요청이 위 관측의 429를 받음 → 같은 `Complete`에서 같은 claude 계정의 Opus로 보내 성공, 다음 `Complete`는 Fable을 건너뜀.
   - `TestBackoff429HeadersReachQuota`: 100% 창이 없는 429(`5h` 77) 뒤 헤더 없는 200 → `Response.Quota`에 77이 담겨 병합됨. 429 `5h` 77 뒤 200 `1주` 20 → 둘 다 담김. 429 `5h` 77 뒤 429 `1주` 20 뒤 헤더 없는 200 → 둘 다 담김. 429 `5h` 77 뒤 429 `5h` 80 → 80. 재시도 한도까지 429면 오류와 함께 누적값.
   - `TestBlockedTargetsResult`: (사용량 건너뛰기 + 거부) → `ErrAccountExhausted`(사용량 창의 리셋), (거부만) → 마지막 거부, (사용량 SSE failed만) → 돌려준 `Response.Status`가 `failed`가 아님, `context_length_exceeded` 응답은 전환 없이 그대로.
   - `TestAccountWindowSkipsAllModels`: `5h` 100 → 그 계정의 모든 모델을 건너뛰고 다음 계정으로.
   - `TestWindowPastResetIsIgnored`, `TestZeroResetWindowIsIgnored`(xAI `요청` 100).
   - `TestCreditsSettingKeepsTarget`: (허용, `usable`)·(허용, `""`) → 보냄, (허용, `none`)·(금지, `usable`) → 건너뜀. `credits.json` mtime이 바뀌면 다음 요청부터 적용.
   - `TestTransientQuotaTriesNextTarget`: xAI `토큰` 100(리셋 zero)의 429 → 조회가 100 미만 → 이번 요청만 다음 대상, 다음 `Complete`는 다시 첫 대상.
   - `TestCodexLimitBodyQueriesQuota`: Codex 429 `usage_limit_reached`(사용률 헤더 없음) → 재시도 없이 `wham/usage` 조회 한 번 → 100이면 건너뜀, 99면 이번 요청만 다음 대상. 1분 안의 두 번째는 조회하지 않음.
   - `TestPlain429KeepsBackoff`: 100% 창도 Codex 한도 본문도 없는 429 → 지금의 백오프 재시도, 한도에 닿으면 `ErrProviderUnavailable`.
   - `TestAllTargetsSkippedReturnsEarliestReset`(모델 미지원 cooldown이 섞이면 둘 중 이른 값), `TestClaudeUnknownWindowIsModelScoped`(`7d_xx` → `7d_xx · <모델 id>`).
   - 기존 `TestFileProviderSwitchesOnExhausted`·`TestFileProviderNoUsableAccount`·`TestRunDepsWithAccountCooldown`은 사용량 경로에 맞게 고치고, 모델 미지원 경로는 그대로 통과한다.
2. **`quota-poll-credits`** (선행 `quota-skip`) — 17.39-4, 17.39-5. 완료 조건: `TestSkippedAccountPolledEveryTenMinutes`(건너뛰는 계정은 10분 뒤 조회, 그 전과 건너뛰는 계정이 없을 때는 조회 없음, 조회가 99를 주면 다음 요청이 그 대상으로 감), `TestConsoleProviderCredits`(POST 검증·파일 쓰기·`/api/settings`의 `credits`·체크박스와 `건너뜀`·`크레딧` 칩 자산).

두 Task 모두 gate exit 0. 변경 허용 경로: `core/codex/**`, `core/claude/**`, `core/store/**`, `cmd/theora/**`, `core/policy/**`(§3.1 상한을 측정값으로 올릴 때만), `docs/core/DESIGN.md`(위에 적은 절과 §3.1 측정값, §17.39. §3.2는 `credits.json` 예외 문장만).

- 운영 확인(Goal 뒤 운영 세션): Fable 주간이 100%인 동안 reviewer 목록을 `[fable, opus]`로 두고 opus로 가는지, `provider quota skip` INFO와 10분 조회를 본다. Codex·xAI의 실제 한도 429를 처음 만나면 원문(토큰 제외)을 이 절의 관측에 적는다.

