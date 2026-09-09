# Scope preview의 policy 의미와 가용성 분리

상태: accepted

이 ADR은 Project execution policy가 scope 승인 digest에 미치는 영향을 정의한다. 실행 권한,
누적 usage, budget refill 또는 기존 Run policy의 owner를 변경하지 않는다.

## Context

[Scope preview](../execution-scopes.md#flow-preview-query-boundary)는 실행 대상의 의미가 바뀌면
새 승인을 요구하지만 단순 capacity 변화는 실제 claim에서 재검사한다. Preview가 current policy를
관측할 때 receipt 전체를 digest에 넣으면 concurrency-only 조정도 불필요한 stale 승인이 된다.
반대로 모든 policy 정보를 제외하면 명시적 zero budget으로 바뀐 preview를 이전 의미로 승인한다.

## Decision

- 동일 read transaction에서 current policy receipt와 Project의 모든 active/quarantined slot을 읽는다.
  Preview 후보와 실제 admission은 같은 policy 판정을 소비한다.
- `scopePreviewDigest`는 policy 승인 유무와 여섯 `ExecutionBudget` limit의 nil/zero/value 의미를
  포함한다. 이 값이 달라지면 신규 scope 승인에 fresh preview가 필요하다.
- Concurrency, slot 점유, policy revision·command identity·attribution 자체는 digest에서 제외한다.
  승인 budget이 같으면 concurrency-only 조정은 대기 이유와 후보만 바꾼다.
- Scope draft closure와 승인 저장은 실행 가능한 후보가 없어도 허용한다. 이는 budget/pause 해제나
  실행권이 아니며 claim은 current policy·scope·pause와 나머지 admission 조건을 다시 검사한다.
- 과거 command replay는 기존 receipt를 그대로 반환한다. 기존 Run의 immutable policy와 usage는
  새 preview·scope 승인·policy 조정으로 다시 쓰지 않는다.

## Consequences

`ExecutionScopePreview.Policy`는 관측한 exact current receipt를 제공하지만 CandidateDigest는
그 receipt 전체의 해시가 아니다. UI는 owner의 후보·이유를 소비하고 별도 policy 판정을 만들지 않는다.

회귀 근거는 `internal/flow/scope_preview_policy_test.go`, `scope_preview_policy_safety_test.go`와
`internal/bridge/local_api_scope_policy_test.go`다. Concurrency-only digest 안정성, budget/승인 유무의
stale fence, 과거 receipt replay, snapshot 일관성과 HTTP-to-admission 일치를 검증한다.
