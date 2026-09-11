# Studio catalog·quota 관측

Studio가 소유하는 OAuth 관측 저장 및 route admission 경계다. [설계 §8](design/M5-STUDIO-OAUTH-REMEDIATION.md#8-catalogquotabudget)과 [Codex profile](studio-codex-profile.md)을 따른다. `ObserveCodex` fixed HTTP 수집과 현재 exact selection은 [production 계약](studio-codex-production.md)을 따른다. NodeRun 연결은 [현재 composition](studio-codex-noderun.md)에 있다. 과거 receipt는 보존하지만 API-key 실행이나 version별 호환 경로는 제공하지 않는다.

## Evidence와 admission

- `catalog_observation.go`의 provider/auth/inference endpoint/opaque verified principal scope, source URL, observation time, profile revision, catalog revision을 immutable `studio_observations`에 저장한다. 동일 revision의 다른 bytes는 conflict이며 reopen 이후에도 원본을 읽는다.
- `admitCatalog`는 trusted composition용 내부 경계다. 모델·effort·wire tier를 정확히 선택하고 요구 capability가 관측과 구현 양쪽에 존재해야 한다. 구현 capability 인자는 operator/model input이 아니다. 현재 selection/dispatch는 실제 grant/config binding과 Crew의 effort/tier/required capability까지 추가로 검사한다.
- 신규 admission의 freshness는 로컬 보수적 정책 15분이다. 미래 관측과 만료 관측은 unavailable이다. 이는 provider 보장 TTL이 아니다. 기존 Run은 저장된 `CatalogRoute`를 유지하며 최신 catalog로 자동 교체하지 않는다. 해당 route는 dispatch 권한이 아니며 T38 composition에서 Run material에 고정해야 한다.
- `Snapshot`은 evidence가 없으면 빈 문자열이다. 별칭에 날짜나 가짜 snapshot을 붙이지 않는다. Credential refresh 및 account configuration revision은 catalog revision과 독립이다.

## Codex source adapter

`codex_observation.go`는 bounded JSON decoder이며 네트워크를 호출하지 않는다. Source evidence는 Thrago revision `78d8d064ebd34e62e99d9e6adbe1a50cb385ca11`의 [chat_models.go](https://github.com/almightie0214/igor-thrago/blob/78d8d064ebd34e62e99d9e6adbe1a50cb385ca11/internal/provider/codex/chat_models.go), [usage_parse.go](https://github.com/almightie0214/igor-thrago/blob/78d8d064ebd34e62e99d9e6adbe1a50cb385ca11/internal/provider/codex/usage_parse.go)다. 2026-09-06 로컬 pinned Git object를 확인했다. 테스트의 model 이름과 wire는 합성 fixture이며 실제 계정 entitlement나 live 성공이 아니다.

`/models?client_version=0.153.4`의 slug, supported_reasoning_levels, service_tiers를 읽는다. 기본 effort를 추정하지 않고 wire tier 생략은 pinned Responses profile의 standard 의미다. Fast UI alias와 unknown summary 지원을 추측하지 않는다. 실제 수집 경로는 text 입력 모델에 기존 native function 지원을 부여한다. `tool_mode`는 Codex 클라이언트의 도구 노출 metadata로 보존하며 Theora의 `tool_call` 분류 조건으로 사용하지 않는다. 명시적으로 text 입력이 없는 모델은 제외한다. Context metadata의 누락은 default로 채우지 않는다. Capacity admission은 관측 window에서 Studio의 시스템 여유분 `min(ceil(window/8), 16000)`를 뺀 값과 최종 envelope 추정을 비교한다. Effective input percentage는 관측 metadata이며 선택 정책이나 필수 reserve 근거가 아니다. 1 MiB, JSON depth 및 중복 key 검증은 기존 OAuth parser를 재사용한다. 다른 provider 경로를 등록하지 않는다.

## Quota와 Flow 분리

운영 account 화면의 **모델 카탈로그 / 사용량 다시 조회**는 관리자 mutation 권한으로 `POST /api/studio/accounts/observe`를 호출한다. 같은 exclusive runtime의 `Studio.ObserveCodex`가 현재 grant/account configuration에 묶인 새 관측을 기록한다. Account 운영 한도 변경 뒤에는 이 조회의 새 catalog revision으로 역할 route를 다시 검증한다. 자동 재조회·model 호출·capacity 변경·hold 해제는 하지 않는다. UI는 조회 시각과 revision, 모델 옵션, 사용량 snapshot만 표시하고 secret/내부 binding을 보관하지 않는다. 이후 계정 변경·관측 만료와 실제 admission의 유효성은 owner가 다시 검증한다.

`/backend-api/wham/usage`의 snake_case primary/secondary window에서 percent, duration, reset을 독립 보존한다. 미보고는 unknown이며 reset 경과도 자동 replenishment가 아니다. Source·scope mismatch는 거부한다. Quota projection에는 concurrency available/used/capacity를 넣지 않는다. Flow의 `ReservationPort.Availability`는 advisory이고 `Reserve`만 atomic capacity를 집행한다. 관측 저장/조회는 Flow hold를 변경하거나 해제할 callback이 없다.

Verified grant activation은 provider/issuer/workspace의 canonical hash를 quota group으로 사용한다. Local account 이름이나 subject 차이로 같은 workspace capacity를 곱하지 않는다. 같은 principal 중복 등록 금지는 기존대로 유지한다. 기존 history의 group은 재작성하지 않으며 새 activation snapshot만 canonical group을 가진다. Provider의 실제 quota scope 보장은 여전히 unknown이므로 이 그룹은 보수적인 로컬 공유 제한이다.

## 검증

`go test ./internal/studio -run "TestCatalog|TestQuotaObservation|TestCodexObservation|TestVerifiedGrant|TestSelection" -count=1`로 unsupported 요구, scope/source, freshness, alias, immutable replay/reopen, 두 verified 계정의 shared workspace group, quota unknown 및 기존 Flow selection 경계를 확인한다. T45의 추가 HTTP 수집·binding race·exact wire fixture는 codex_observe_windows_test.go와 codex_route_windows_test.go에 있다. Production Run wiring은 T38이며 관측 fixture로 ready를 만들지 않는다.
