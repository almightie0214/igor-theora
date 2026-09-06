# OAuth invocation meter와 budget 경계

Studio accounting은 `InvocationMeterReceipt`를 `BudgetSummary.InvocationMeters`에 append-only로 보존한다. 이 문서는 공통 meter reducer와 pre-wire budget boundary의 구현 범위다. Production OAuth composition은 아직 활성화하지 않는다.

- `ObserveInvocationMeter`는 invocation identity별 동일 replay를 무효과로 처리하고, scope 또는 usage가 달라진 재사용을 거절한다. Provider/principal/model/protocol과 dimension별 source, token unit, inclusion, nullable value를 보존한다.
- `InvocationMeterTotal`은 호환되는 inclusion만 합산한다. Unknown, incompatible inclusion, overflow는 원 invocation reference를 남기고 nullable total을 unknown으로 유지한다. Input/cache 및 output/reasoning을 더해 이중 차감하지 않는다. 후속 known 관측은 과거 unknown을 제거하지 않는다.
- 미보고 dimension은 0이 아니다. 알려진 source·unit·inclusion 아래 value만 unknown인 관측도 허용한다. 보고된 subset이 보고된 parent보다 크면 거절한다.
- 구독 quota는 별도 quota observation이다. 현재 OAuth actual monetary cost는 미보고이며 API USD/token tariff를 적용하지 않는다. API 등가 추정은 이 accounting 경계에서 산출하지 않는다. 추후 제공하더라도 명시적인 estimate로 분리해야 한다.
- `InvocationBudgetStop`은 provider `openai`와 현재 Codex profile revision 조합만 받는다. Catalog identity를 `codex`로 변환하거나 그 namespace를 alias로 허용하지 않는다. Remote output bound와 실제 금액 근거가 없으므로 요청 output/monetary cap 및 Run input/output/reasoning/cost hard cap 조합을 거절한다. Chat의 byte/framing estimate나 로컬 stream 종료를 OAuth remote bound로 사용하지 않는다.
- Unset `MaxSteps`는 count-unbounded다. Wall deadline의 active elapsed enforcement는 기존 execution context가 담당한다. 이 순수 admission 함수는 저장된 wall 소비도 검사하지만 timer/transport/Flow reservation을 대신하지 않는다.

## Persistence와 이후 호출자 계약

Reducer는 I/O를 하지 않는다. 호출자는 canonical terminal evidence를 검증한 뒤 reducer를 적용하고 기존 `recordBudget`/`saveLoop` transaction으로 저장한다. 기존 `claimBudget`은 동일 실행 scope의 summary 전체를 후속 Run에 전달하므로 account/route 변경은 충전이 아니다. 새 field는 `omitempty`로 과거 Chat summary serialization을 변경하지 않는다. 기존 Chat tariff, terminal cap 정확 일치, checkpoint 및 receipt 정산 로직은 변경하지 않는다.

이 경계는 이후 codec/dispatch가 소비하는 seam이며 HTTP 실행이나 route activation을 추가하지 않는다. `InvocationMeterReceipt` 자체는 remote terminal/Flow settlement의 증명이 아니므로 receipt 저장만으로 미정산 effect hold를 해제해서는 안 된다.

검증: `budget_invocation_test.go`의 known→unknown→known, replay 충돌, monetary/output admission, subset 검증 및 실제 budget ledger 재조회·후속 Run 회귀. 기존 `budget*` 및 `invocation*` 회귀도 함께 실행한다.

정본: [Run budget](agent-run-budget.md), [Codex profile](studio-codex-profile.md), [OAuth task 계약](design/M5-STUDIO-OAUTH-TASKS.md).
