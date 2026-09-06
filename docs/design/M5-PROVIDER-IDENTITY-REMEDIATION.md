# M5-T41 — Catalog·budget·Codex codec의 provider identity 정합성

GitHub 추적: [#127](https://github.com/almightie0214/igor-theora/issues/127).

T33 추가 검토 F-T33-01을 해소한다. T34 완료 뒤 T35 앞에 실행하며 기존 Task ID·완료 이력은 보존한다. 담당은 Studio의 common invocation admission과 Codex protocol 경계다.

## 확인된 문제

- 고정 T33 `be7c652bde9a7d3b68bc8c3ef6460720cf65c7ef`의 `InvocationBudgetStop`은 provider `codex`만 허용한다. 기존 account/grant 및 `validObservationScope`/`CatalogRoute`의 provider 정본은 `openai`이며 OAuth auth와 `codex-oauth-profile-v1` protocol이 호출 경로를 구분한다.
- 고정 snapshot의 실제 `recordCatalog → admitCatalog → CanonicalInvocationRequest → InvocationBudgetStop` 연결 probe가 정상 카탈로그 route·미지정 cap·미정산 effect 없음에도 `usage_unsettled`로 실패했다. 기존 별개 budget fixture는 PASS, 실제 go test exit 1/skip 0이다. 원본 evidence는 `.git/codex-orchestration/planning-sync-20260906/t33/probe`다. HTTP 송신 또는 production 활성화 실패를 재현했다고 주장하지 않는다.
- 먼저 읽기: [OAuth T32–T35](M5-STUDIO-OAUTH-TASKS.md), [공통 invocation](../studio-invocation-protocol.md), [OAuth meter](../studio-oauth-meter.md), `catalog_observation.go`, `budget_invocation.go`, T34가 추가한 Codex request codec 및 fixture.

## 완료 조건

1. 기존 provider/auth/profile 정본을 바꾸지 않고 새 OAuth budget admission과 Codex codec이 catalog가 반환한 같은 provider/principal/model/protocol identity를 소비하게 한다. 편의를 위해 invocation identity를 `openai ↔ codex`로 암묵적으로 변환하거나 account/provider 정본·과거 receipt/meter bytes를 재작성하지 않는다. T34의 `EncodeCodexInvocation`, `decodeCodexFrames` provider guard와 `finishItem`의 mapping provider 생성에도 같은 불일치가 확인됐으므로 동일 연결 동작의 범위에서 함께 수정한다.
2. 실제 persisted catalog route에서 유효한 common request를 만들고 uncapped budget admission 및 T34 request encoding을 연결하는 회귀를 추가한다. Fixture 모델·capability/effort가 충족한 조건과 미검증 외부 조건을 구분하며 production activation이나 live 성공으로 승격하지 않는다.
3. 잘못된 provider/protocol, unknown monetary/output bound의 명시 hard cap, unresolved effect는 계속 거부한다. Known/unknown usage provenance, 누적 소비·후속 Run·reopen·count-unbounded 및 기존 T40 grant binding을 보존한다. 잘못된 namespace를 지원하는 alias를 새로 열어 테스트를 통과시키지 않는다.
4. 원 F-T33-01 재현을 변경하지 않고 수정된 exact snapshot에서 성공을 확인한다. 관련 catalog/budget/codec focused 회귀 및 fresh checker build/direct run의 stdout JSON·stderr·실제 exit를 남긴다. 이미 검증된 전체 suite를 새 근거 없이 반복하지 않는다.
5. 수정한 경계의 as-built 문서·fixture를 정합화하고 독립 검토를 받는다. Test-only synthetic provider 이름과 활성 가능한 정본 identity를 구분한다. Worker가 TASKS/CURRENT_STATE의 완료 체크를 직접 갱신하지 않는다.

## 제외와 인계

Provider catalog·OAuth acquisition·HTTP transport의 새 기능, T35 persistence/dispatch나 T38 production wiring을 선행 구현하지 않는다. 새 abstraction/manager/alias registry나 lifecycle writer를 추가하지 않는다. 구조 상한을 유지한다.

T41 뒤 [T42 native mapping 보완](M5-NATIVE-MAPPING-REMEDIATION.md)을 수행하고 T42에서 정지한다. F-T33-01 및 F-T34-01 소멸과 T33/T34/계획/수정의 결합 후보를 검토한 뒤 non-force 게시·exact remote ref 확인을 수행한다. 해결 후 T35–T39로 이어가며 마지막 종료선은 T39다. 전체 M5의 모든 보완을 포함한 독립 검토와 사용자 마감 재승인 전 M6를 자동 시작하지 않는다.
