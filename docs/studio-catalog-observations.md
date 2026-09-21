# Studio catalog·quota 관측

Studio가 소유하는 OAuth 관측 저장 및 route admission 경계다. [설계 §8](design/M5-STUDIO-OAUTH-REMEDIATION.md#8-catalogquotabudget)과 [Codex profile](studio-codex-profile.md)을 따른다. `ObserveCodex` fixed HTTP 수집과 현재 exact selection은 [production 계약](studio-codex-production.md)을 따른다. NodeRun 연결은 [현재 composition](studio-codex-noderun.md)에 있다. 과거 receipt는 보존하지만 API-key 실행이나 version별 호환 경로는 제공하지 않는다.

## Evidence와 admission

- `catalog_observation.go`의 provider/auth/inference endpoint/opaque verified principal scope, source URL, observation time, profile revision, catalog revision을 immutable `studio_observations`에 저장한다. 동일 revision의 다른 bytes는 conflict이며 reopen 이후에도 원본을 읽는다.
- `admitCatalog`는 trusted composition용 내부 경계다. 모델·effort·wire tier를 정확히 선택하고 요구 capability가 관측과 구현 양쪽에 존재해야 한다. 구현 capability 인자는 operator/model input이 아니다. 현재 selection/dispatch는 실제 grant/config binding과 Crew의 effort/tier/required capability까지 추가로 검사한다.
- 신규 admission의 freshness는 사용자 요청에 따른 국소 우회로 1,500분이다. quota 관측의 15분 최신성은 별도로 유지한다. 미래 관측과 만료 관측은 unavailable이다. 이는 provider 보장 TTL이 아니다. 기존 Run은 저장된 `CatalogRoute`를 유지하며 최신 catalog로 자동 교체하지 않는다. 해당 route는 dispatch 권한이 아니며 T38 composition에서 Run material에 고정해야 한다.
- `Snapshot`은 evidence가 없으면 빈 문자열이다. 별칭에 날짜나 가짜 snapshot을 붙이지 않는다. Credential refresh 및 account configuration revision은 catalog revision과 독립이다.

## Codex source adapter

`codex_observation.go`는 bounded JSON decoder이며 네트워크를 호출하지 않는다. Source evidence는 Thrago revision `78d8d064ebd34e62e99d9e6adbe1a50cb385ca11`의 [chat_models.go](https://github.com/almightie0214/igor-thrago/blob/78d8d064ebd34e62e99d9e6adbe1a50cb385ca11/internal/provider/codex/chat_models.go), [usage_parse.go](https://github.com/almightie0214/igor-thrago/blob/78d8d064ebd34e62e99d9e6adbe1a50cb385ca11/internal/provider/codex/usage_parse.go)다. 2026-09-06 로컬 pinned Git object를 확인했다. 테스트의 model 이름과 wire는 합성 fixture이며 실제 계정 entitlement나 live 성공이 아니다.

`/models?client_version=0.153.4`의 slug, supported_reasoning_levels, service_tiers를 읽는다. 기본 effort를 추정하지 않고 wire tier 생략은 pinned Responses profile의 standard 의미다. `display_name`과 `service_tiers`의 `id/name/description`을 함께 보존한다. Fast 표시는 관측 name이며 wire ID를 치환하지 않는다. Unknown summary 지원을 추측하지 않는다. 실제 수집 경로는 text 입력 모델에 기존 native function 지원을 부여한다. `tool_mode`는 Codex 클라이언트의 도구 노출 metadata로 보존하며 Theora의 `tool_call` 분류 조건으로 사용하지 않는다. 명시적으로 text 입력이 없는 모델은 제외한다. Context metadata의 누락은 default로 채우지 않는다. Capacity admission은 관측 window에서 Studio의 시스템 여유분 `min(ceil(window/8), 16000)`를 뺀 값과 최종 envelope 추정을 비교한다. Effective input percentage는 관측 metadata이며 선택 정책이나 필수 reserve 근거가 아니다. 1 MiB, JSON depth 및 중복 key 검증은 기존 OAuth parser를 재사용한다. 다른 provider 경로를 등록하지 않는다.

## Quota와 Flow 분리

운영 account 화면의 **모델 카탈로그 / 사용량 다시 조회**는 관리자 mutation 권한으로 `POST /api/studio/accounts/observe`를 호출한다. 같은 exclusive runtime의 `Studio.ObserveCodex`가 현재 grant/account configuration에 묶인 새 관측을 기록한다. Account 운영 한도 변경 뒤에는 이 조회의 새 catalog revision으로 역할 route를 다시 검증한다. 자동 재조회·model 호출·capacity 변경·hold 해제는 하지 않는다. UI는 조회 시각과 revision, 모델 옵션, 사용량 snapshot만 표시하고 secret/내부 binding을 보관하지 않는다. 이후 계정 변경·관측 만료와 실제 admission의 유효성은 owner가 다시 검증한다.

`/backend-api/wham/usage`의 snake_case primary/secondary window에서 percent, duration, reset을 독립 보존한다. 미보고는 unknown이며 reset 경과도 자동 replenishment가 아니다. Source·scope mismatch는 거부한다. Quota projection에는 concurrency available/used/capacity를 넣지 않는다. Flow의 `ReservationPort.Availability`는 advisory이고 `Reserve`만 atomic capacity를 집행한다. 관측 저장/조회는 Flow hold를 변경하거나 해제할 callback이 없다.

Verified grant activation은 provider/issuer/workspace의 canonical hash를 quota group으로 사용한다. Local account 이름이나 subject 차이로 같은 workspace capacity를 곱하지 않는다. 같은 principal 중복 등록 금지는 기존대로 유지한다. 기존 history의 group은 재작성하지 않으며 새 activation snapshot만 canonical group을 가진다. Provider의 실제 quota scope 보장은 여전히 unknown이므로 이 그룹은 보수적인 로컬 공유 제한이다.

## 검증

`go test ./internal/studio -run "TestCatalog|TestQuotaObservation|TestCodexObservation|TestVerifiedGrant|TestSelection" -count=1`로 unsupported 요구, scope/source, freshness, alias, immutable replay/reopen, 두 verified 계정의 shared workspace group, quota unknown 및 기존 Flow selection 경계를 확인한다. T45의 추가 HTTP 수집·binding race·exact wire fixture는 codex_observe_windows_test.go와 codex_route_windows_test.go에 있다. Production Run wiring은 T38이며 관측 fixture로 ready를 만들지 않는다.

## 역할 모델 선택과 Fast

공식 [Codex Fast 문서](https://learn.chatgpt.com/docs/agent-configuration/speed)를 2026-09-11 확인했다. Fast는 동일 모델의 처리 속도와 사용량을 바꾸며 effort나 Spark 같은 별도 모델과 독립이다. 문서의 config 값 `fast` 자체는 OAuth wire 증거로 사용하지 않는다. 같은 날 로컬 Codex OAuth 모델 캐시의 공개 모델 필드에서 `service_tiers: [{id: "priority", name: "Fast", ...}]`와 모델 표시 이름을 확인했다. 이는 형태 확인이며 Theora의 특정 계정 entitlement나 live 호출 성공을 증명하지 않는다.

실제 선택은 Studio가 해당 계정의 현재 grant/configuration에 묶어 저장한 마지막 인증 관측을 사용할 수 있다. RoleAccounts는 전역 로그인 계정의 Provider/Protocol, 모델 표시 이름/effort/tier metadata와 `CatalogStale`을 projection으로 반환하며 private principal/credential은 반환하지 않는다. 연결 해제 계정은 `account_access_denied`로 표시한다. 관측 시각만 오래된 경우 모델 목록을 숨기지 않고 새 관측을 권고한다. UI는 name이 Fast인 관측 tier의 정확한 ID를 선택하고 Crew route → 새 Run binding → codec의 `service_tier`에 그대로 전달한다. 표준은 기존 profile대로 tier 생략이다. 전송 직전 현재 grant와 최신 인증 관측의 모델·옵션·context window를 다시 확인하며 미지원 조합은 거부한다. 기존 Run의 selection 원본은 소급 변경하지 않는다.

선택 이후 최신 catalog가 모델·옵션을 철회한 비전송 거절은 원 context와 reservation을 봉인해 사유를 보존한다. 최신 관측에서 지원이 다시 확인되거나 Crew Role이 지원되는 모델을 선택하면 정식 Task 실행 요청으로 새 Run을 열 수 있다. 같은 지원 불가 관측의 요청은 거절한다. Role 경로만 바뀐 경우 기존 Agent·Role 계약·Tool 권한을 유지하는 Crew 자료만 새 Run에 사용하며, 원 workspace와 누적 budget은 그대로 승계한다.

`TestRoleFastProjectionBindingAndWire`와 `TestCodexProductionExactWireAndReopen`은 관측 metadata, 역할 검증, immutable Run 조립과 실제 encoded/HTTP tier를 합성 fixture로 검증한다. Browser acceptance는 역할 복사 대상별 검증, 지원되지 않는 effort/Fast 보존, 권한·프로젝트 분리와 정확한 command 재전송을 검사한다.

Bridge의 Crew 저장 경로는 변경된 route(Registry 변경 시 전체 route)를 Studio에서 최종 검증한다. 미지원/만료 catalog는 409 `role_catalog_changed`로 거부한다. 기존 exact Crew command receipt는 재검증보다 먼저 조회하여 이후 catalog 변경에도 원래 저장 결과를 반환한다. 미변경 route의 관측을 갱신하거나 기존 Run을 재작성하지 않는다.
