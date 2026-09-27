# Task 상태와 중단 이유의 표시

이 문서는 [Task 완료 의도](../execution-recovery-contract.md#task-완료-의도와-단일-start)의 사용자 상태 표시 계약이다. UI 표시의 정본은 [공통 표시 모델](../../web/task-graph-model.js), lifecycle 정본은 [Flow completion](../../internal/flow/decision_completion.go)이다.

## 목록과 Graph의 기본 표시

Task는 승인된 membership의 **선택 범위**, 실제 Run의 **현재 실행**, Flow가 확정한 **완료**를
별도 사실로 표시한다. 선택 범위와 현재 실행은 동시에 참일 수 있다. 아이콘·텍스트를 색과
함께 제공하며, 상세를 열기 위해 클릭한 Task를 실행 범위로 해석하지 않는다.

미완료 Task의 사용자 동사는 Start 하나다. 선택한 작업의 일반 복구는 Maestro가 처리하며,
목록에 retry·continue 선택이나 반복 Start를 요구하지 않는다. `parked`·`failed`·retry와
investigation은 상세 실행 이력에 남긴다. owner 대기·중지·pause·새 권한 필요를 감추지 않고,
조회 실패나 stale 근거로 진행 중·완료를 만들어 내지 않는다.

## 상세의 lifecycle 원본

| Flow Task 상태 | 상세 표시 | 진입·이탈 |
| --- | --- | --- |
| `pending` | 대기 | 시작 이력 없이 선행을 기다린다. 선행 충족 뒤 진행하거나 선행 실패로 건너뛴다. |
| `active` | 진행 중 | 실행 중이거나 진행 가능한 내부 단계가 있다. 자원·재시도 대기와 양립한다. 완료·실패·더 진행할 수 없는 상태로 전이할 수 있다. |
| `parked` | 중단 · 확인 필요 | 비종결이지만 진행 가능한 내부 단계가 없다. 원인별 승인·정산·복구 후 Flow가 다시 계산한다. 사용자 pause라는 뜻이 아니다. |
| `succeeded` | 완료 | 모든 내부 단계가 종결되고 실패 없이 완료 지점이 성공했다. 과거 Run 하나의 성공으로 추정하지 않는다. |
| `failed` | 실패 | 모든 내부 단계가 종결됐으나 Task 성공 조건이 충족되지 않았다. 예산 소진 자체는 이 상태가 아니다. |
| `skipped` | 건너뜀 | 미시작 Task의 선행이 실패하거나 건너뛰어졌다. |

Goal은 모든 Task 성공이면 완료, 모두 종결이면 실패, 진행 가능한 Task가 있으면 진행 중, 그 외에는 중단으로 집계한다. 승인 범위 완료와 Goal 완료는 다르다. 범위 밖 미완료 Task를 성공으로 위장하지 않는다. 개별 실패의 상세 원본을 보존하면서도, 활성 완료 의도에 따른 검증된 새 실행은 새 Graph projection에서 진행할 수 있다.

## 이유와 다음 행동

상태와 함께 선행 대기, 자원 대기, 사용자 일시정지, 예산 소진, 통합 대기, 확인·복구 필요를 표시한다. 한 Task 안에 복수 이유가 있으면 하나로 덮지 않는다.

- 선행·자원·안전한 재시도 대기: owner가 조건 변화에 따라 재평가한다. 사용자는 선행 상세와 점유 상태를 조회할 수 있으며 UI가 scheduler를 복제하지 않는다.
- 사용자 일시정지: 승인 범위의 실행 제어에서 해제한다. 기존 실행을 즉시 취소하거나 정산하지 않는다.
- 예산 소진: 실행 설정과 원래 Run의 예산·checkpoint를 확인한다. [예산 정책](../agent-run-budget.md)에 따라 미지정 step은 count-unbounded다. 설정 revision 변경은 기존 누적 소비 초기화나 충전 승인이 아니다.
- 효과 미확정·격리·안전한 replay 미확인: 개발 세션의 정확한 효과 evidence를 확인한다. 확인 전에 재실행하지 않는다. 안전한 retry 안내보다 이 경고를 우선한다.
- 통합·검증·수정 한도: 개발 세션에서 candidate·검증·ref 확인 및 복구 근거를 조회한다. 일반 일시정지 해제로 처리하지 않는다.
- 인증: 계정 설정에서 인증을 확인한다. 로컬 API 인증 실패와 provider 호출 효과는 별개이며 로그인 성공은 replay 허가가 아니다.
- context 초과: 원래 실행 상세와 trusted context 구성을 확인한다. 같은 envelope를 다시 보내거나 모델 설정 저장만으로 기존 invocation을 바꾸지 않는다.
- 미보고·알 수 없는 이유: 상세 원본을 조회하도록 안내한다. 이유가 없거나 재개 가능하다고 추정하지 않는다.

## 관측 경계

Task 목록의 상태 열은 현재 실행·완료 아이콘과 선택 범위 표시를 제공하고, 펼친 영역은 구현 → 통합 준비 → 구조 검사 → 독립 검토 → 게시처럼 선언된 전체 구간을 표시한다. 각 구간에 완료·진행·대기·중단 아이콘을 붙이고 실행 중인 구간은 테두리와 배경으로 강조한다. 준비·수정 등 추가 구간도 존재하면 표시한다. 반복 실행은 같은 구간으로 묶고 branch별 최신 Round의 상태를 집계하며 Retired binding은 제외한다. 이는 구간 요약 순서이며 실제 의존성이나 실행 권한을 새로 정의하지 않는다. 완료된 작업도 전체 구간을 유지하며 Task 완료만으로 각 Node의 성공을 추정하지 않는다. 관측이 없거나 오래되었으면 구간 이름을 유지하고 상태 미확인 아이콘을 표시한다. 긴 Node ID와 실행 이력은 상세에 남기고 상태 설명은 툴팁과 접근성 이름으로 제공한다.

그래프·목록·상세는 공통 모델을 사용한다. 목록 응답에 이유가 없으면 조회 전으로 표시하고, `/api/execution/query`의 같은 Flow transaction에서 읽은 `Runtime.Tasks`, 현재 Run identity, 이유, scope와 control을 함께 사용한다. `Admission`은 같은 transaction의 정규화된 retry 관측을 사용하여 현재 정책·예산·통합 fence를 보충한다. Project·Goal·Graph revision이 다르면 합성하지 않는다. 새 목록 조회는 이전 이유 cache를 버리고 늦은 응답을 차단한다. 상세 이력 새로고침도 같은 표시 cache를 갱신하며 실패하면 이전 이유를 현재 근거로 남기지 않는다. 이 관측은 admission authority가 아니며 별도 내부 단계 runtime 조회와 관측 시점이 같다고 주장하지 않는다.

`RunHistory.Result`는 executor의 Class·Reason·Outcome·EffectState와 Flow의 immutable DecisionReason을 공개한다. 원 executor payload의 digest는 유지하고 Flow 판정을 같은 저장 결과에 별도로 기록한다. 계정 준비·컨텍스트·admission·검증 승인·검증 수정·검토 확인·게시 확인의 실제 producer가 분류를 제공한다. 과거 시도의 retry_wait/retry_exhausted/replay_unsafe는 그 시도의 정산 판정이며 현재 재실행 허가가 아니다. 현재 이유에는 만료된 retry_wait나 단순 claimed 기록을 합치지 않는다. 재개되어 pending인 Node는 과거 중단 이유를 현재 이유로 상속하지 않는다.

Studio의 `PreparationReasons`는 실제 계정 선택에서 관측한 인증·구성·용량·갱신 문제를 기존 ContextView의 준비 거절 근거에 보존한다. 두 번째 이후 호출의 선택 실패는 기존 실행 journal의 `selection_failure` 관측으로 Invocation과 안전한 이유 코드만 append하며 `SelectionFailures`로 공개한다. 이 기록은 interrupted loop를 완료 처리하거나 기존 효과를 정산하지 않는다. `Diagnostics`는 해당 Run의 이미 정제된 HTTP 응답 분류만 제공한다. UI는 Project 관측 안에서 Goal·Task·Node·NodeRun이 일치할 때만 연결한다. Flow와 Studio는 별도 관측이며 원자적 교차 owner snapshot이라고 주장하지 않는다. 계정 오류나 컨텍스트 거절이 독립적인 미정산 효과를 해제하지 않으며, provider 원문·credential·claim token·private context·budget checkpoint는 이 projection에 공개하지 않는다.

실행 이력은 **현재 Task 상태**와 **그 NodeRun의 결과**를 별도 열로 표시한다. Run의 `suspended`·`interrupted`·slot quarantine을 Task 실패로 합치지 않는다. 과거 Run 결과는 현재 Task completion으로 덮어쓰지 않는다. 내부 원본 evidence는 진단 상세에 남긴다.

상세의 설정·계정 이동은 조회 경로이며 mutation이 아니다. 실제 재개·정산은 기존 owner의 authority, expected revision, exact receipt 검증을 유지한다. 공개 query에 없는 context/auth/admission 이유를 enum만 보고 만들어내지 않는다.

현재 지원하는 조치는 이유에 맞는 계정/역할 모델/실행 설정 이동, 승인 범위의 일시정지 제어 확인, 기존 개발 세션의 승인·검토·정산 근거 조회다. 일반 화면에 일괄 재시도 버튼을 추가하지 않는다. 컨텍스트 복구·예산 재승인·효과 정산은 해당 owner의 기존 승인 경계를 따른다. 상세 원본의 기술 언어 전면 정리와 새로운 복구 편집기는 후속 UX 범위이며, 여기서는 현재 가능한 조치를 정확히 안내한다.
