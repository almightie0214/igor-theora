# Studio catalog·quota 관측

Studio가 소유하는 OAuth 관측 저장 및 route admission 경계다. [설계 §8](design/M5-STUDIO-OAUTH-REMEDIATION.md#8-catalogquotabudget)과 [Codex profile](studio-codex-profile.md)을 따른다. Production transport/NodeRun composition은 아직 활성화하지 않는다. 기존 API-key `ResolveModel`, selection 및 Run receipt는 변경하지 않는다.

## Evidence와 admission

- `catalog_observation.go`의 provider/auth/inference endpoint/opaque verified principal scope, source URL, observation time, profile revision, catalog revision을 immutable `studio_observations`에 저장한다. 동일 revision의 다른 bytes는 conflict이며 reopen 이후에도 원본을 읽는다.
- `admitCatalog`는 trusted composition용 내부 경계다. 모델·effort·wire tier를 정확히 선택하고 요구 capability가 관측과 구현 양쪽에 존재해야 한다. 구현 capability 인자는 operator/model input이 아니다. 실제 Codex codec 미완성이므로 현재 production caller는 없다.
- 신규 admission의 freshness는 로컬 보수적 정책 15분이다. 미래 관측과 만료 관측은 unavailable이다. 이는 provider 보장 TTL이 아니다. 기존 Run은 저장된 `CatalogRoute`를 유지하며 최신 catalog로 자동 교체하지 않는다. 해당 route는 dispatch 권한이 아니며 T38 composition에서 Run material에 고정해야 한다.
- `Snapshot`은 evidence가 없으면 빈 문자열이다. 별칭에 날짜나 가짜 snapshot을 붙이지 않는다. Credential refresh 및 account configuration revision은 catalog revision과 독립이다.

## Codex source adapter

`codex_observation.go`는 bounded JSON decoder이며 네트워크를 호출하지 않는다. Source evidence는 Thrago revision `78d8d064ebd34e62e99d9e6adbe1a50cb385ca11`의 [chat_models.go](https://github.com/almightie0214/igor-thrago/blob/78d8d064ebd34e62e99d9e6adbe1a50cb385ca11/internal/provider/codex/chat_models.go), [usage_parse.go](https://github.com/almightie0214/igor-thrago/blob/78d8d064ebd34e62e99d9e6adbe1a50cb385ca11/internal/provider/codex/usage_parse.go)다. 2026-09-06 로컬 pinned Git object를 확인했다. 테스트의 model 이름과 wire는 합성 fixture이며 실제 계정 entitlement나 live 성공이 아니다.

`/models?client_version=0.146.0`의 slug, supported_reasoning_levels, service_tiers를 읽는다. 기본 effort를 추정하지 않고 wire tier 생략은 pinned Responses profile의 standard 의미다. Fast UI alias와 unknown summary 지원을 추측하지 않는다. Text 관측만 제공하며 구현 capability와 교집합을 거쳐야 한다. 1 MiB, JSON depth 및 중복 key 검증은 기존 OAuth parser를 재사용한다. 다른 provider 경로를 등록하지 않는다.

## Quota와 Flow 분리

`/backend-api/wham/usage`의 snake_case primary/secondary window에서 percent, duration, reset을 독립 보존한다. 미보고는 unknown이며 reset 경과도 자동 replenishment가 아니다. Source·scope mismatch는 거부한다. Quota projection에는 concurrency available/used/capacity를 넣지 않는다. Flow의 `ReservationPort.Availability`는 advisory이고 `Reserve`만 atomic capacity를 집행한다. 관측 저장/조회는 Flow hold를 변경하거나 해제할 callback이 없다.

Verified grant activation은 provider/issuer/workspace의 canonical hash를 quota group으로 사용한다. Local account 이름이나 subject 차이로 같은 workspace capacity를 곱하지 않는다. 같은 principal 중복 등록 금지는 기존대로 유지한다. 기존 history의 group은 재작성하지 않으며 새 activation snapshot만 canonical group을 가진다. Provider의 실제 quota scope 보장은 여전히 unknown이므로 이 그룹은 보수적인 로컬 공유 제한이다.

## 검증

`go test ./internal/studio -run "TestCatalog|TestQuotaObservation|TestCodexObservation|TestVerifiedGrant|TestSelection" -count=1`로 unsupported 요구, scope/source, freshness, alias, immutable replay/reopen, 두 verified 계정의 shared workspace group, quota unknown 및 기존 Flow selection 경계를 확인한다. HTTP 관측 수집, codec 실행과 production Run wiring은 후속 bounded transport/composition 작업의 소유이며 관측 fixture로 ready를 만들지 않는다.
