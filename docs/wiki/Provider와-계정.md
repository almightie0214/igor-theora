---
description: provider 6종의 직접 프로토콜과 로그인, 계정 자격 파일과 순서, 요청 재시도·오류 분류·계정 상태, 엔진 쪽 backoff와 인증 대기
---

# Provider와 계정

Theora는 외부 모델 CLI 없이 provider에 직접 요청하고 로그인·refresh도 직접 한다. provider는 `codex`, `claude`, `xai`, `coral`, `hive`, `tokenharbor`이다(`core/codex/provider.go`의 `Providers`). 로그인이 되는 것은 codex·claude·xai이고, 나머지는 키 전용이다.

## 코드 위치

| 위치 | 역할 |
| --- | --- |
| `core/codex` | 공용 `Client`/`Options`(요청 인코딩·스트림 디코딩·헤더·한도·거절 훅), `Auth`(자격 파일 읽기·refresh·OS 파일 잠금 `LockFile`), 로그인 흐름(`login.go`, `device.go`), 모델 카탈로그, 포털 조회(`portal*.go`), 쿼터·사용량 관측, 비밀 가리기(`redact.go`), 판정기 요청(`judge.go`) |
| `core/claude` | Claude 메시지 프로토콜의 인코드/디코드와 쿼터. `codex`만 import한다 |
| `cmd/theora/providers.go` | provider 이름 → `codex.Options` 프리셋 표(`providerPresets`) |
| `cmd/theora/account_*.go` | 자격 파일 목록·순서·로그인 수락·계정 전환(`fileProvider`)·계정 상태 |
| `core/engine/provider.go` | 엔진 쪽 관찰자(`observedProvider`)와 인증 대기 |

## 자격과 계정

- 자격은 홈 `~/.theora/config/<provider>-auth.json`(첫 계정), `<provider>-auth-<n>.json`(두 번째부터)에만 0600으로 둔다(`accountFileName`, `cmd/theora/account_login.go`). 토큰은 로그·DB·오류·콘솔에 넣지 않는다. provider 오류는 알려진 자격 값으로 가린다.
- 계정 순서는 `accounts.json`, 모델 사슬은 역할 목록 순서다. `fileProvider.Complete`(`cmd/theora/account_switch.go`)가 다음 (계정, 모델) 후보를 골라 보내고 막힌 대상은 건너뛴다. 창이 부족한 모델(`ErrWindowTooSmall`)이 먼저 오면 뒤의 작은 창으로 대체하지 않는다.
- refresh는 엔진이 OS 파일 잠금 아래 하고 UI는 하지 않는다. 계정 상태는 홈 `accounts.state`에 두고 한도·잔액 관측은 홈 DB(`quotas`, `quota_observations`)에 쓴다. 포털 조회는 사용량 화면을 볼 때만 한다.
- 로그인은 임시 파일에 먼저 쓰고 `acceptLoggedInAccount`가 provider 일치·중복 계정(`account_already_registered`)을 확인한 뒤 새 번호를 `renameExclusive`로 선점한다. 번호는 한 번 쓰이면 재사용하지 않는다.
- **다시 로그인(relogin).** 구독 계정은 같은 key의 자격 파일을 refresh·UA 갱신과 같은 파일 잠금 안에서 원자 교체한다(`replaceLoggedInAccount`). 순서·번호·크레딧 설정은 바뀌지 않는다. API 키 계정에는 쓰지 않으며 같은 신원이 다른 key에 있으면 거부한다. 토큰 교환 거부에는 짧은 OAuth `error` 식별자만 남긴다.
- 구독 프로필(플랜·만료)은 `account-profiles.json` 캐시를 쓰며 자격 파일 변경, 24시간 경과, 저장된 만료 시각 경과일 때만 다시 묻는다(`cmd/theora/console_profile.go`).

## 요청 재시도와 오류 뜻

`codex.Client.Complete`(`core/codex/client.go`)는 연결 실패·408·429·5xx에 짧은 지수 재시도(최대 5회)를 한다. 429는 provider `Limit` 훅, 그 밖의 non-2xx(408·5xx 제외)는 provider `Reject` 훅 → 400 "model is not supported" → 401·403 → 나머지 순으로 판정한다. HTTP 429 훅과 stream `failed`는 `core/codex`의 코드 표 하나로 뜻을 정한다.

| 코드·조건 | 오류·계정 상태 | 최종 실패 |
| --- | --- | --- |
| `usage_limit_reached` | quota, 계정 상태 없음, 사용량 멈춤 | `provider_unavailable` |
| `insufficient_quota`, `credit_balance_exhausted`, 지출 한도 계열 | credit, 계정 `exhausted`·`credit:`로 1시간 쉼 | `provider_unavailable` |
| `usage_not_included`, 훅이 가리지 않은 401·403, 로그인 없음·refresh 실패 | 자격 거절 `ErrProviderRejected`, 계정 `rejected` | `provider_rejected` |
| `context_length_exceeded` | context 초과, 계정 상태 없음 | `context_overflow` |
| 모델 미지원 코드, 400 "model is not supported" | `ErrModelUnsupported`, 계정 `exhausted`·`model_unsupported:`로 1시간 쉼 | `provider_unavailable` |
| 훅이 분류하지 않은 나머지 4xx, 표에 없는 stream `failed` | 요청 거부 `ErrRequestRejected`, 계정 상태 없음 | `internal_error` |

- 요청 거부는 그 요청 안에서만 같은 (계정, 모델)을 빼고 다음 대상으로 넘기며(전환 reason `request`) 다른 run·다음 요청에는 남지 않는다. 모든 대상이 거부하면 오류 원문을 run 결과에 남긴다.
- `rejected`는 거부를 낸 자격 판(API 키·access token·refresh token) 동안 유지하고, 자격 파일이 다른 판으로 바뀌면 풀린다. 이전 판의 늦은 거부는 새 판을 막지 않는다. 남은 대상이 없으면 엔진 admission과 해당 설계 대화는 자격 파일이 바뀔 때까지 인증 대기한다. 요청 거부는 인증 대기를 만들지 않는다.
- provider 장애와 소진은 Task의 결함이 아니다. 전역 backoff이며 attempt를 쓰지 않는다([[Task-생명주기]]).

## 엔진에서의 반영

`observedProvider.Complete`는 응답마다 엔진 상태를 갱신한다: 성공이면 backoff를 0으로 되돌리고, `ErrProviderUnavailable`이면 `limits.provider_backoff_initial`에서 두 배씩 `provider_backoff_max`까지 늘린 `startAfter`를 정하고 그 시각에 `Wake`를 예약한다(`core/engine/wake.go`의 `wakeAfter`). `ErrProviderRejected`는 `observeAuth` → 인증 대기 pause로 이어진다. `canStart`가 이 상태를 보고 새 구현 admission을 막는다 → [[엔진-스케줄러]]. 인증 대기와 setup 필요는 콘솔 받은편지함에 행으로 나온다 → [[콘솔]].

provider 요청 키(`CacheKey`, `RunID`)는 프로젝트 key를 접두로 붙여 프로젝트끼리 캐시 이름공간을 나눈다(`projectProvider`, `core/engine/types.go`).
