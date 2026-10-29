---
description: 지원 provider와 인증 파일, 계정 순서·모델 사슬 선택, 요청 재시도와 실패 분류, 사용량 관측, 응답 모델 기록(served)을 설명한다
---

# Provider와 계정

정본은 `docs/core/design/08-providers.md`(§8)다. 프로토콜은 `core/codex/`와 `core/claude/`, 계정 전환과 provider 조립은 `cmd/theora/account_*.go`의 `fileProvider`가 맡는다. 엔진은 `core/agent.Provider` 경계만 알고 전송 프로토콜·자격을 소유하지 않는다 ([[roles-and-agent-loop]]).

## provider 종류와 인증

| provider | 방식 | 인증 |
| --- | --- | --- |
| `codex` | ChatGPT Responses | Theora가 직접 OAuth 로그인·갱신 |
| `claude` | Messages | 직접 OAuth 로그인·갱신, API 키 가능 |
| `xai` | Responses | 직접 로그인 (출력된 URL + 코드) |
| `coral` | Coral Bricks Responses | API 키만 |
| `hive` | Hive Chat Completions | API 키만 |

외부 모델 CLI의 설치나 자격 파일에 의존하지 않는다. CLI와 refresh token을 공유해 서로의 토큰을 회전시키는 일을 피하기 위해서다. `core/codex`의 순서 있는 `Providers` 표가 로그인 가능 여부·API 키 가능 여부·키 헤더를 소유하고, auth 파일 목록·CLI/콘솔 허용은 거기서 파생된다. 새 키 provider는 Options 함수 + 표 항목 + `cmd/theora`의 `providerPresets` 한 줄 + 설정 이름으로 추가한다 (`core/codex/provider.go`, `options.go`).

자격은 홈 `~/.theora/config/<provider>-auth.json`, 추가 계정은 `<provider>-auth-<n>.json`(0600, temp+rename)이다. 같은 자격 파일의 자동 갱신은 `codex.LockFile`의 OS 파일 잠금으로 프로세스 간 직렬화한다. 토큰은 로그·DB·콘솔 응답에 나오지 않는다 (`core/codex/redact.go`, [[config-and-home]]).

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
