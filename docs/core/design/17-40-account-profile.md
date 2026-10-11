### 17.40 계정 이메일·플랜·구독 만료를 세 provider 모두 보인다

**사용자 요청 (2026-10-10).** Provider 계정 상세는 Codex만 정보가 많다 (Codex id_token에는 이메일·플랜·구독 기간이 있고 Claude·xAI 자격 파일에는 없다). Claude·xAI의 구독 정보도 찾아 보이고, 만료일은 시작일로부터 매월(30~31일)로 계산한다.

**출처 (2026-10-10, 운영 자격으로 읽기 GET 한 번씩).**
- Claude: `GET https://api.anthropic.com/api/oauth/profile` (Bearer, `anthropic-beta: oauth-2025-04-20`, 자격 파일의 claude-cli `User-Agent`) → `account.email`, `organization.{organization_type: claude_max, rate_limit_tier: default_claude_max_5x, subscription_status: active, subscription_created_at}`. 만료·갱신일 필드는 없다 (`/api/oauth/account/settings`·`/api/claude_cli/bootstrap`에도 없음).
- xAI: `GET https://cli-chat-proxy.grok.com/v1/user?include=subscription` (Bearer; grok CLI `subscription_check`가 쓰는 경로) → `email`, `subscriptionTier: GrokPro`. 시작·만료일이 없다. `/v1/billing`의 `billingPeriodStart/End`는 주간 한도·월 종량 청구 기간이라 구독 기간이 아니다.
- Codex: 지금처럼 id_token의 `chatgpt_plan_type`·`chatgpt_subscription_active_until`.

**동작 (`cmd/theora/console_profile.go`).**
- `refreshProfiles`는 설정 읽기(`consoleSettings`)에서만 돈다. Claude·xAI 계정마다 자격 파일 mtime이 마지막 답보다 새롭거나(로그인, 엔진의 토큰 갱신) 답이 24시간보다 오래됐을 때만 위 주소를 한 번 묻는다 (timeout 10초). 답은 `.theora/data/account-profiles.json`(0600, temp+rename)에 key별로 둔다. 실패하면 이전 필드를 두고 `error`·시각만 바꿔, 24시간이 지나도 다음 자격 변경까지 다시 묻지 않는다. 새로고침은 프로세스 안에서 한 번에 하나(`profileMu`)이고 조회는 설정 요청의 context를 따라 취소된다 (UI 재시작의 5초 종료 안에 끝나도록). 캐시 쓰기가 실패하면 임시 파일을 지우고 이전 파일을 그대로 둔다. 콘솔은 토큰을 갱신하지 않는다 (결정 9).
- `consoleAccount`는 캐시만 읽는다 (한도 목록 등 다른 경로는 네트워크를 타지 않는다). 행에 `plan`·`subscription_status`를 더하고, 이름은 자격 파일 이메일이 없으면 프로필 이메일이다. Claude `plan`은 `rate_limit_tier`에서 `default_claude_`를 뗀 말(`Max 5x`), 없으면 `organization_type`에서 `claude_`를 뗀 말이다. `subscription_until`은 Codex는 id_token 값, Claude는 `monthlyRenewal(subscription_created_at, now)` — 시작일의 다음 매월 같은 날(그 달에 그 날짜가 없으면 말일) 중 지금 뒤의 첫 날이다. xAI는 비운다.
- 화면: 상세 칸에 `플랜 <plan> · <status>` 줄, `구독 만료` 줄은 값이 있는 계정 모두 (Codex 외에는 ` (시작일 기준 매월)`을 붙인다). account id가 비면 앞의 ` · `를 그리지 않는다.
- 예산: §3.1 `cmd/theora` 상한을 측정값 6,940으로 올린다.

완료 조건: `TestAccountProfileRefresh`(httptest: Claude 요청의 Bearer·beta·User-Agent, 두 provider 한 번씩, 자격 파일이 그대로면 다시 묻지 않고 mtime이 바뀌면 다시 묻는다, 실패한 답은 하루가 지나도 다시 묻지 않는다, 취소된 context는 묻지 않는다, `/api/settings` 행의 이름·`plan`·`subscription_status`·`subscription_until`, 캐시 파일 생성), `TestAccountProfileFailureKeepsFields`, `TestMonthlyRenewal`(23일 시작, 말일 시작의 2월·3월, 잘못된 날짜), `TestMain`이 테스트의 조회 주소를 닫힌 포트로 바꾼다, `checkAccountRowAssets`의 새 문자열. 변경 허용 경로: `cmd/theora/console_profile*.go`, `cmd/theora/console_accounts.go`, `cmd/theora/console_settings.go`, `cmd/theora/console_api.go`·`cmd/theora/telegram_settings.go`(`consoleSettings`에 요청 context를 넘기는 호출부만 — 조회 취소용), `cmd/theora/console/views.js`, `cmd/theora/console*_test.go`, `core/policy/*_test.go`(상한만), `docs/core/DESIGN.md`.

