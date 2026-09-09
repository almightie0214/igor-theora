# M11 — 리뷰 지적 보완

2026-09-09 사용자 지시에 따라 M11을 M7과 M8 사이의 보완 단계로 둔다. 실행 위치는 [TASKS](../handoff/TASKS.md), 원 검토 범위는 [M8 중간 리뷰 계약](M8-B6-UI-OPERATIONS.md#중간-리뷰와-m11-보완)을 따른다. GitHub milestone 객체를 만들거나 진행률을 중복 집계하지 않는다.

## 등록과 실행

- M8-T23 또는 M8-T24의 독립 리뷰에서 나온 finding을 source에서 검증한 뒤 실제 수정이 필요한 항목만 M11-T01부터 고유 ID로 등록한다. 관련 책임을 함께 고쳐야 하는 finding은 한 Task로 묶을 수 있다. 빈 구현 Task나 이미 해소된 M7 지적을 만들지 않는다.
- T24에서 추가 지적이 나오면 기존 M11 마지막 ID 다음에 후속 Task를 추가한다. 기존 ID·완료 체크·기존 실행 결과를 재사용하거나 되돌리지 않는다.
- 각 Task에 원 리뷰/PR·exact base/head/tree·finding ID, 재현 조건, 담당 owner·수정 경계, 직접 선행, 필요한 focused 검증과 수용 조건을 명시하고 대응 Issue를 연결한다. 모든 수정은 `{solo}`로 진행하며 공용 큐·통합은 coordinator/AR의 기존 경로를 따른다.
- T23/T24 완료는 독립 검토와 finding 검증·후속 명세 인계의 완료다. Finding이 남아 있으면 무지적 PASS나 M8 후속 진입 승인을 뜻하지 않는다. 검토 Task를 미완료로 묶어 M11 수정이 실행될 수 없는 순환 의존성을 만들지 않는다.
- Coordinator는 T23/T24 종료 경계에서 후속 명세를 대조해 M11 설계·Issue·TASKS를 추가하고 다음 M8 구현을 중지한 상태로 통합한다. 각 편성 변경에도 독립 리뷰·fresh 구조 gate·reviewed tree·non-force 통합·target-ref 확인을 적용한다.
- T23의 등록된 후속 수정·재검토가 끝나야 M8-T08을, T24의 추가 후속 수정·재검토가 끝나야 M8-T21을 진행한다. T24 시점의 미완료 M11 Task도 M7/M8 사이 큐 구간에 추가하므로 남은 M8보다 먼저 실행한다. 지적이 없으면 빈 M11 Task 없이 다음 M8 구간을 진행한다.

## 수정 완료와 인계

각 Task는 의미 있는 재현, 해당 owner의 최소 수정, 필요한 focused 회귀, 수정 delta와 영향 경계의 별도 독립 Reviewer, fresh 구조 gate 및 exact reviewed tree의 non-force 통합·target-ref 확인으로 마감한다. 현재 단일 계약과 lifecycle writer를 유지하고 기존 Run·미정산 effect·사용자 작업물을 보존한다. 진행/완료는 Issue, 구현·리뷰·검증·통합 근거는 PR에 기록한다.

실행 stop line은 T23 → 해당 M11 후속 → T24 → 추가 M11 후속 → T18 순으로 제어한다. 이벤트 기반 조율을 유지하며 명시적 사용자 중지/취소는 재개 승인보다 우선한다. M8-T18의 실제 backend UI acceptance와 최종 독립 마감은 유지하고 M11 해소 근거를 재사용한다. T24 이후 등록될 수 있는 지적까지 미리 해소됐다고 선언하지 않는다.

## Task 명세

확인된 지적이 생기는 해당 리뷰 경계에서 이 절에 구체 Task를 추가한다. 이 문서 생성 자체는 구현 Task나 지적사항 완료를 뜻하지 않는다.
