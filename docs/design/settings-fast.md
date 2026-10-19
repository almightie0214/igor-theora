# 설정 화면 밖에서는 계정 프로필 조회를 기다리지 않는다 (settings-fast)

## 0. 결과

사용자 요청(2026-10-19): 비서 ↔ 설계를 오가면 화면이 가끔 늦게 열린다.

- 계정 프로필(Claude·xAI 이메일·플랜) 조회는 설정 화면의 전체 읽기에서만 한다. 비서·설계·비교와 설정 화면의 부분 읽기(알림·한도·회고·비서 설정 저장 뒤 재읽기, 설정 화면 밖의 로그인 완료 대기 읽기)는 저장된 프로필로 바로 답한다. 설정 화면에서 로그인 이벤트로 다시 하는 전체 읽기는 새 계정 프로필을 보이도록 지금처럼 조회한다.
- 확인: 프로필 서버가 느린(예: 3초) fixture에서 `/api/settings`는 그 조회를 부르지 않고 답하고, `/api/settings?profiles=1`은 지금처럼 조회 뒤 새 프로필로 답한다.

### 측정 (2026-10-19, 이 세션)

브라우저에서 비서 ↔ 설계를 3회 왕복했다. 화면은 진입 때마다 `/api/settings`를 읽는다(DESIGN §20). 첫 전환의 `/api/settings`가 2,907 ms, 나머지 다섯 번은 6~7 ms였다. 그 시각(17:49)에 `.theora/data/account-profiles.json`의 claude `at`이 갱신됐다. 엔진이 17:20에 Claude 토큰을 갱신해 auth 파일 mtime이 프로필 답보다 새로워졌기 때문이다.

## 1. 부족한 것

1. `consoleSettings`가 모든 `/api/settings` 읽기에서 응답 전에 `refreshProfiles`를 동기로 부른다. 자격 mtime이 바뀔 때마다(토큰 갱신마다) 또는 24시간마다 다음 읽기가 프로필 네트워크 조회를 `profileMu` 안에서 차례로 기다린다. 프로필을 쓰지 않는 비서·설계·비교도 같이 기다린다.

## 2. Task

### profile-on-settings — 프로필 조회를 설정 화면 전체 읽기로 한정한다

읽을 것: 본 설계 §0~2, DESIGN §8.5의 프로필 문단(`docs/core/design/08-providers.md`), §18의 설정 화면(`docs/core/design/18-console.md`).

- `/api/settings`는 query `profiles=1`일 때만 `refreshProfiles`를 부른다. 없으면 조회 없이 저장 프로필(`account-profiles.json`)로 계정 표시를 만든다. 두 GET 경로(`console_api.go`, `telegram_settings.go`의 `settings`)가 같은 규칙을 쓴다. 그 밖의 `consoleSettings` 호출은 조회하지 않는다.
- 콘솔은 설정 화면의 전체 읽기(`view`의 설정 렌더 읽기 — 설정 화면의 로그인 이벤트 재읽기 포함 — 와 409 충돌 뒤 재읽기)에만 `?profiles=1`을 붙인다. 설정 화면 밖의 로그인 완료 대기 읽기 등 다른 읽기는 그대로 둔다.
- 조회 조건(mtime·24시간·실패 기록)·캐시 파일 형식·응답 필드는 바꾸지 않는다. goroutine·새 설정·dependency는 더하지 않는다. 생산 변경 예상 약 15~30줄. 전체 검사는 gate가 한다.
- DESIGN §8.5 프로필 문단(“설정 읽기는 … 조회한다”)을 현재 동작으로 고친다.

변경 허용 경로:
- `cmd/theora/console_settings.go`
- `cmd/theora/console_retro.go`
- `cmd/theora/console_api.go`
- `cmd/theora/telegram_settings.go`
- `cmd/theora/console/console.js`
- `cmd/theora/console_profile_contract_test.go`
- `cmd/theora/console_account_contract_test.go`
- `cmd/theora/console_write_contract_test.go`
- `cmd/theora/console_toast_test.mjs`
- `cmd/theora/console_account_table_test.mjs`
- `cmd/theora/console_assistant_settings_test.mjs`
- `cmd/theora/console_assistant_test.mjs`
- `cmd/theora/console_mcp_test.mjs`
- `cmd/theora/console_restart_test.mjs`
- `cmd/theora/console_rows_test.mjs`
- `cmd/theora/console_toolbar_test.mjs`
- `docs/core/design/08-providers.md`

touches: `cmd/theora/console_settings.go`, `cmd/theora/console_retro.go`, `cmd/theora/console_api.go`, `cmd/theora/telegram_settings.go`, `cmd/theora/console/console.js`, `docs/core/design/08-providers.md`. deps: 없음.

완료 조건:
- 느린 프로필 fixture에서 `/api/settings`는 프로필 서버 호출 0회로 저장 프로필을 담아 답하고, `?profiles=1`은 기존 조회 조건대로 호출해 새 이메일·플랜을 담는다.
- 기존 프로필 조회 조건 계약(자격 변경 없으면 실패를 다시 묻지 않음 등)을 `?profiles=1` 경로로 지킨다.
- 실제 JS 실행 또는 기존 콘솔 테스트로 설정 화면 렌더 읽기만 `profiles=1`을 쓰고 설계·비서·비교 진입 읽기는 쓰지 않음을 확인한다.

brief — 왜: 토큰 갱신 뒤 첫 설정 읽기가 프로필 네트워크 조회를 기다려 비서·설계 진입이 수 초 늦다. 무엇을: 프로필 조회를 설정 화면 전체 읽기(`?profiles=1`)로 한정하고 나머지 읽기는 저장 프로필로 즉시 답한다. 어떻게: refreshProfiles 호출을 query 조건으로 감싸고 콘솔의 설정 화면 읽기 두 곳에 query를 붙인다.

## 3. 착륙 뒤 운영자 확인

- 토큰 갱신 직후 비서 ↔ 설계 전환이 지연 없이 열리는지 본다. 설정 화면 진입은 그때 프로필 조회만큼 늦을 수 있다(지금과 같음).
