# Goal Completion Gate — 완료 검토와 보완 루프

> 상태: B7 self-hosting 이후 C3-Gate에서 구현할 후속 설계 계획. Bootstrap의 현재 실행·완료 계약이 아니다.

## 1. 목적과 적용 시점

Project는 제품과 그 제약·계약을 유지하는 경계이고, Goal은 그 제품에서 이번에 달성할 결과다. Goal Completion Gate는 Goal 사이에 추가하는 승인 절차가 아니라 **해당 Goal 자체의 완료 조건**이다.

이번 Goal의 구현을 통합한 결과가 승인된 목표와 프로젝트의 방향성·복잡도 기준·제약·계약을 충족하는지 독립적으로 검토하고, 보완 작업을 지시할지 Goal을 완료할지 결정한다. 구현 Task가 모두 통합됐다는 사실은 검토 준비가 되었다는 뜻이지 gate pass가 아니다.

- 로드맵의 **C3 — Bridge Design Room 다음에 C3-Gate**로 배치한다. 기존 C4–C8 번호는 유지한다.
- B0–B7, B6-UI, M2/M3 상세 명세와 현재 Task queue의 구현·완료 조건은 변경하지 않는다. Gate 전용 table, 빈 API나 GoalRun 같은 새 실행 계층을 bootstrap에 미리 만들지 않는다.
- 기존 Task/Node/NodeRun, 독립 Reviewer, Studio 실행·evidence와 Flow template/settlement를 재사용하는 방향으로 상세화한다. 이 문서에서 SQL schema, state enum이나 정확한 API를 implementation-ready로 고정하지 않는다.
- Sub-agent 증원·재위임은 선행 조건이 아니다. C4 일반 복구가 없어도 보완 정책 소진이나 승인 범위 초과를 사용자 판단 대기로 처리할 수 있다. C6 Improvement Analyst도 필수 의존성이 아니다.

## 2. 검토 기준과 입력

승인된 Goal 명세와 적용 대상 프로젝트 기준의 exact revision을 고정한다. 프로젝트 기준은 제품 방향·핵심 사용 흐름·복잡도 정책·제약·계약·현재 비목표를 참조하는 작은 기준 묶음으로 시작한다. 기존 저장소 계약과 구조 정책을 복제하거나 별도의 상충하는 정본을 만들지 않는다.

| 검토 기준 | 확인할 내용 |
| --- | --- |
| Goal 달성 | 이번 Goal이 약속한 결과와 완료 조건을 실제로 충족했는가 |
| 방향성 | 승인된 제품 방향과 사용 흐름을 따르며 현재 단계의 비목표를 침범하지 않는가 |
| 복잡도 | Task별 변경을 합쳤을 때 책임 중복, 과도한 결합, 불필요한 추상화나 우회 구조가 생기지 않았는가 |
| 제약·계약 | 해당 Goal에 적용되는 구조·권한·데이터·인터페이스·소유권 등의 계약을 지켰는가 |

검토 입력에는 Goal/spec/template revision, 적용 기준의 reference/digest, 통합된 commit/tree 또는 Artifact snapshot, Task 결과와 integration evidence, 필요한 실행·사용 시나리오의 검증 증거를 포함한다. 구조 gate 수치뿐 아니라 통합 결과의 책임과 결합도 검토한다.

Implementer의 완료 보고나 각 Task의 review pass만으로 Goal 달성을 추정하지 않는다. 필요한 원본은 visibility를 지키며 조회한다. 증거가 부족하면 검증 부족을 명시하며 통과로 채우지 않는다.

후속 Goal에 예정된 기능, 이번 Goal과 무관한 기존 문제, 새로 떠오른 개선 아이디어를 현재 Goal의 blocking finding으로 만들지 않는다. Blocking finding은 적용 기준과 관련 구현 evidence를 가리켜야 한다. 새 요구는 별도 proposal로 분리한다. 승인된 기준이 충돌하면 Reviewer가 임의로 하나를 버리지 않고 판단을 보류한다.

## 3. 기본 동작과 판정

```text
필수 구현 Task의 독립 리뷰·통합 확인
→ Goal 검토 대상과 기준 revision 고정
→ 독립 Goal Completion Gate 실행
   ├─ pass → Flow가 완료 조건을 검증·정산 → Goal 완료
   ├─ changes_requested → 승인 범위 내 보완 Task
   │  → 독립 리뷰·통합 → 새 snapshot의 다음 Gate round
   └─ needs_attention → 근거와 필요한 판단을 남기고 대기
```

| 판정 | 의미와 후속 행동 |
| --- | --- |
| `pass` | 검토 대상이 적용 기준을 충족함. Flow가 유효한 binding과 필수 작업·effect 정산을 확인한 뒤에만 Goal 완료 |
| `changes_requested` | 기준 위반과 필요한 보완이 식별됨. Goal은 미완료로 유지하고 보완 후 재검토 |
| `needs_attention` | 증거 부족, 기준 충돌, 범위 초과 또는 정책 소진으로 자동 판단·진행 불가. 사용자 판단 또는 지원되는 incident 경로로 대기 |

Gate 실행이 정상 종료됐다는 사실과 인수 통과는 다르다. `changes_requested`를 반환한 검토 NodeRun이 정상적으로 정산되어도 Goal을 성공시키지 않는다. Provider 오류·예산 소진·effect_unknown 같은 실행 evidence도 업무 판정과 구분하며 기존 retry/park/reconciliation 계약을 따른다.

이전 Task 성공, accepted Artifact와 통합 이력을 지우거나 실패로 되돌리지 않는다. 보완과 검토는 새 Task/Node 및 round history로 추가하고 Graph의 실제 cycle이나 과거 Run 재활성화로 표현하지 않는다.

판정은 검토한 Goal·기준·snapshot·round identity에 결합한다. 관련 구현이나 기준이 바뀌면 과거 pass를 새 결과에 재사용하지 않는다. 다른 Goal의 무관한 진행을 일괄 중지시키지 않으며, 최신 제품 전체를 검토했다고 주장하려면 그 실제 결합 snapshot에 대한 검토 evidence가 있어야 한다.

## 4. 보완 지시와 실행 승인

보완 요구는 적용 기준, 실제 위반 근거, 필요한 변경, 확인 가능한 완료 조건을 포함한다. Agent는 findings와 보완 요구를 제출하고, Flow가 승인·budget·Graph 계약을 확인해 보완 업무를 편성한다. Reviewer가 코드를 직접 수정하거나 Task/Goal 상태를 직접 쓰지 않는다.

도입 시 Goal 실행 승인에 다음을 포함하는 명시적 보완 정책을 선택할 수 있게 한다.

```text
허용된 Goal 목적과 수정 scope
허용 Role / Tool authority
보완·검토에 사용할 승인 예산과 round 정책
새 보완 Task를 자동 편성할 수 있는 범위
사용자 판단이 필요한 조건
```

이 정책으로 **사전 승인된 보완**만 새 Task로 자동 편성할 수 있다. 새 기능·다른 Goal·수정 scope 확대·권한 확대·예산 증액은 별도 승인을 요구한다. 남은 예산을 매 round 초기화하거나 다른 계정으로 우회하지 않는다.

현재 [실행 범위 계약](execution-scopes.md)의 새 Task 재승인 원칙은 지금 변경하지 않는다. C3-Gate 상세 설계·구현에서 사전 승인된 보완 정책, scope revision과 실제 Task membership의 원자적 갱신을 함께 추가하고, 그 정책이 없는 요청에는 기존 재승인 경계를 유지한다. Gate finding만으로 임의의 Task를 active scope에 넣지 않는다.

`D Task까지 실행`은 계속 D의 기존 completion까지다. 그 선택만으로 Goal Gate·보완 Task·다음 Goal을 자동 실행하지 않는다. Gate가 활성화된 Goal 전체 실행은 Gate와 승인 가능한 보완 범위를 preview에 표시한 뒤 승인받는다.

같은 finding의 반복이나 명시적 검토·보완 budget 소진은 대기와 사용자 판단으로 전환한다. C4가 준비되면 정상 정책으로 전진할 수 없는 경우 Maestro 복구와 연결한다. 이를 관리형 Agent Run의 숨은 작은 step cap으로 구현하지 않는다.

## 5. 소유권과 기록

| 역할 | 책임 |
| --- | --- |
| Bridge | 프로젝트 기준·Goal 승인 전달, 완료 검토·보완·판정 근거의 UI projection |
| Crew | 독립 Goal Reviewer의 Role Contract, authority와 모델 요구/설정 |
| Studio | 기존 Agent loop로 검토 실행, exact input/manifest/journal과 execution evidence 기록 |
| Flow | Gate 결과 수락, 보완 권한·budget·Graph/scope 검증, 완료 조건과 Goal lifecycle의 유일한 writer |
| Maestro | 정상 검토·보완 정책으로 전진할 수 없을 때 지원되는 범위의 예외 복구 |

Goal Reviewer는 구현자의 sub-agent가 아니며 검토 대상 구현·보완에 참여한 Agent의 자기 승인을 최종 pass로 사용하지 않는다. 독립 context와 read-only 계약을 유지한다. 기존 Task Reviewer의 변경 검토를 대체하지 않고 Goal의 통합 결과를 별도로 검토한다.

Flow의 결과 수락·보완 expansion·completion projection과 receipt는 원자적으로 정산되어야 한다. Gate 결과만 먼저 완료로 노출한 뒤 보완을 추가하지 않는다. Crash·동일 결과 재전송·stale round에서 보완 Task를 중복 생성하거나 Goal을 조기 완료하지 않아야 한다. Unknown effect를 완료나 자원 해제로 세탁하지 않는다.

Gate는 C6 Improvement Analyst의 제안 활동과 구분한다. Analyst는 일하는 방식의 개선 과제를 제안하며 Goal 완료 권한을 얻지 않는다. 별도의 제품 manager나 중복 lifecycle owner를 추가하지 않는다.

## 6. 활성화와 UI

실제 도입은 새 versioned Goal template/completion policy부터 시작한다. 이미 완료된 Goal을 다시 미완료로 만들지 않고, 진행 중 Goal의 완료 조건도 사용자에게 알리지 않은 채 바꾸지 않는다. 진행 중 적용이 필요하면 명시적인 revision 전환과 영향 검토·승인을 요구한다.

UI는 `구현 통합 완료`, `완료 검토 중`, `보완 중`, `판단 대기`, `Goal 완료`를 owner projection으로 구분한다. 이는 후속 UX 구분이며 지금 B2에 추가할 state enum이 아니다. 검토 기준, snapshot, finding, 보완 Task와 round 이력을 연결한다. Task 개수나 검토 Agent의 종료만으로 Goal 완료를 합성하지 않는다.

Gate 도입 자체는 Goal 간 dependency나 모든 Goal의 직렬 실행을 추가하지 않는다. 지원되는 dependency가 완료를 요구하는 경우에만 유효한 Goal 완료를 소비한다. 독립 Goal은 기존 scope·capacity·resource 조건 안에서 진행한다.

## 7. 후속 milestone 완료 조건

아래 항목은 C3-Gate의 실제 구현 acceptance이며 이번 문서 변경이나 B7의 완료 조건이 아니다.

1. Task들이 통합되어도 Gate 통과 전에는 Goal이 미완료이고, `changes_requested` 검토 실행의 정상 종료가 Goal 성공이 되지 않는다.
2. 방향성·복잡도·프로젝트 계약 위반을 source-linked finding과 구체적인 보완 요구로 반환한다. 무관한 개선 제안은 완료 blocker와 분리한다.
3. 사전 승인된 보완 Task → 독립 리뷰·통합 → 새 Gate pass → Goal 완료를 확인하고 기존 Task/Artifact history를 보존한다.
4. 미승인 새 업무·권한·예산 확대는 실행되지 않는다. `Task까지` 선택이 Goal Gate나 보완 loop로 암묵적으로 확대되지 않는다.
5. 기준 충돌·증거 부족·반복 보완·예산 소진은 판단 대기로 남고, C4나 sub-agent가 없어도 완료를 위조하지 않는다.
6. Snapshot/기준/round 변경, 중복 결과와 crash 경계에서 stale pass·중복 보완·조기 완료·unknown-effect 해제가 없다. 독립 Goal의 무관한 진행은 차단하지 않는다.
7. 새 template 적용과 기존 Goal의 이력을 구분하고 UI에 구현 완료·Gate 상태·보완 근거가 정확히 표시된다.

범용 acceptance engine, 전체 프로젝트 재설계, 모든 과거 결함의 일괄 수정, 새 Goal 간 scheduler, sub-agent 기능과 production 구현의 선행 stub은 비목표다. 상세 설계에서는 기존 [Graph 실행](graph-execution.md), [구조 정책](code-structure-policy.md), [Agent 실행](agents-and-runtime.md), [예산](agent-run-budget.md), [UI](ui-design.md) 계약과 함께 구현 단위를 확정한다.
