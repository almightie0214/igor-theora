# M7 — B6 검증된 후보 게시와 Maestro conflict 복구

> 상태: 분해 완료 · 구현 대기. 선행: M6-T16 및 M6/B5 독립 마감.
>
> 실행 기준: [공통 Task 계약](B3-B7-IMPLEMENTATION-PLAN.md). 이 milestone의 15개 Task를 문서·큐에 적힌 순서대로 수행한다.

## 목표와 완료 경계

준비된 Task를 target ref별로 순서대로 재준비·검토·게시하고 exact ref 확인 뒤 후속을 admission한다. 실제 conflict는 Maestro가 기존 Flow/Crew/Studio 경계로 복구를 지휘한다.

일반 supersede/prerequisite 재설계, 전체 Incident Room UI와 binary 교체는 C4다. 정상 범위의 conflict repair는 정책 안에서 자동 진행하며 새 목표·권한·budget은 기존 승인 경계를 따른다. B6-UI의 사용자 선택 범위는 M8에서 추가한다.

각 Task는 아래 자신의 완료 조건으로 검증한다. 마지막 Task는 앞선 산출물의 통합 evidence와 다음 milestone handoff를 제공한다. 구현 후 독립 마감 전까지 milestone 전체 완료로 표시하지 않는다.

## 설계 정본

- [graph-execution.md#b6-게시와-복구](../graph-execution.md#b6-게시와-복구)
- [graph-execution.md#통합-순서와-worktree](../graph-execution.md#통합-순서와-worktree)
- [maestro.md#bootstrap-integration-conflict-복구](../maestro.md#bootstrap-integration-conflict-복구)
- [agent-run-budget.md](../agent-run-budget.md)

## Task별 완료 경계

### M7-T01

**Target별 durable integration queue**

- 담당: Flow.
- 선행: M6-T16 및 M6/B5 독립 마감.
- 먼저 읽기: [정본 절](../graph-execution.md#통합-순서와-worktree)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: 준비 event sequence·priority·stable identity로 queue를 저장하고 target마다 Prepare/Gate/Review/Publish 예약 하나를 부여한다.
- 완료 조건: Restart 뒤 순서가 같고 다른 Task의 구현 완료를 일괄 기다리지 않는다. Model 실행 동안 DB transaction/process mutex를 잡지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M7-T02

**Publish admission과 durable intent**

- 담당: Flow.
- 선행: M7-T01.
- 먼저 읽기: [정본 절](../graph-execution.md#b6-게시와-복구)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: C/H/M, target, exact tree, gate/verdict와 expected old head를 검증해 mutation 전 durable integration intent를 만든다.
- 완료 조건: 미검토/다른 tree·stale reservation·중복 intent를 거부한다. 새 mutation 권한이 없는 unknown intent에는 reconciliation만 허용한다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M7-T03

**Expected-old 조건의 non-force Git 게시**

- 담당: Studio.
- 선행: M7-T02.
- 먼저 읽기: [정본 절](../graph-execution.md#b6-게시와-복구)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Flow의 publish admission/intent를 받아 Studio internal Git executor가 exact M을 H→M ancestry 보존 조건으로 게시한다. 실제 ref update/transport 경계에 expected-H 조건을 결합하고 effect/ref evidence를 Flow에 반환한다.
- 완료 조건: 외부 writer가 ref를 바꾸는 경합에서 fail closed하고 force publish하지 않는다. 단순 사전 read+무조건 push로 CAS를 대신하지 않는다. Publish 시 다른 merge tree를 계산하지 않는다. Git transport/credential은 Studio에만 두고 Studio는 Flow table이나 Task completion을 쓰지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M7-T04

**Exact ref 확인과 응답 유실 reconciliation**

- 담당: Studio.
- 선행: M7-T03.
- 먼저 읽기: [정본 절](../graph-execution.md#b6-게시와-복구)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Intent와 target ref를 대조해 exact M 확인 또는 불확실한 effect evidence를 반환한다. Local/remote target을 명시한다.
- 완료 조건: Push 성공 응답만으로 성공하지 않는다. Push 응답 유실·result commit 전 crash에서 blind replay하지 않고 remote 상태를 확인할 수 없으면 park/quarantine한다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M7-T05

**Head 변경의 atomic 재준비 round**

- 담당: Flow.
- 선행: M7-T04.
- 먼저 읽기: [정본 절](../graph-execution.md#b6-게시와-복구)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: 게시 전 H 변화는 head_changed result와 새 Prepare/Gate/Review revision으로 atomic settlement한다.
- 완료 조건: Tree가 우연히 같아도 새 H binding을 재검토한다. Duplicate/head-change exhaustion이 Task 성공·무한 round를 만들지 않고 미정산 intent를 먼저 reconcile한다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M7-T06

**Conflict durable notification과 query**

- 담당: Flow.
- 선행: M7-T05.
- 먼저 읽기: [정본 절](../maestro.md#bootstrap-integration-conflict-복구)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Source conflict identity·revision·H/C/merge-base/effect reference를 durable notification으로 제공하고 acknowledged receipt를 처리한다.
- 완료 조건: Flow restart/재전송에서 같은 conflict가 식별된다. Notification 기록이 Node/Task 성공이나 직접 Maestro store write를 만들지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M7-T07

**최소 Conductor의 Crew 역할 계약**

- 담당: Crew.
- 선행: M7-T06.
- 먼저 읽기: [정본 절](../agents-and-runtime.md#role과-agent)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Conflict 분석용 Conductor agent.md·read authority·structured repair proposal output과 역할 모델 설정 reference를 추가한다.
- 완료 조건: Conductor는 Crew snapshot으로 resolve되고 write 권한/Graph mutation을 얻지 않는다. Coordinator/staffing 역할이나 새 공통 prompt를 추가하지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M7-T15

**Conflict 분석의 Flow command와 atomic admission**

- 담당: Flow.
- 선행: M7-T07.
- 먼저 읽기: [정본 절](../maestro.md#bootstrap-integration-conflict-복구)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Maestro가 소비할 typed conflict-analysis request를 정의한다. Source notification·현재 revision·scope·budget·effect 상태를 검증해 Conductor analysis Node와 completion 대기·event/receipt를 atomic하게 연결하고 기존 claim/request로만 dispatch한다.
- 완료 조건: 동일 notification/command와 Maestro·Bridge restart에서 analysis Node 하나와 active NodeRun 최대 하나를 확인한다. Stale revision·잘못된 scope·소진 예산·미정산 effect는 dispatch 전에 거부/park한다. 분석 성공은 Task 완료가 아니고 기존 Publish completion을 보존한다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M7-T08

**Maestro conflict incident의 중복 방지**

- 담당: Maestro.
- 선행: M7-T15.
- 먼저 읽기: [정본 절](../maestro.md#bootstrap-integration-conflict-복구)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Flow notification을 소비하고 source identity에 묶인 incident·진단 요청 receipt를 저장한다. M7-T15의 Flow conflict-analysis command로 Conductor 실행을 요청하고 Flow result/query로 결과를 읽는다.
- 완료 조건: Maestro/Bridge restart·중복 알림이 두 incident/진단 Run을 만들지 않는다. Process supervisor의 health 실패와 의미적 conflict lifecycle을 분리한다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M7-T09

**Maestro의 제한된 repair 결정**

- 담당: Maestro.
- 선행: M7-T08.
- 먼저 읽기: [정본 절](../maestro.md#bootstrap-integration-conflict-복구)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Conductor 결과와 현재 head/revision을 읽어 재준비·original_implementer_resume·isolated_fixer·park/사용자 판단의 typed command를 결정한다. M6-T14의 두 수정 배정 계약을 재사용한다.
- 완료 조건: 기존 scope/권한/budget 내 policy-authorized repair는 매회 승인 대기가 없다. 의미/권한 변경과 일반 Graph redesign은 명시적으로 park/승인 요청한다. 별도 model loop를 만들지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M7-T10

**Flow repair command의 atomic 적용**

- 담당: Flow.
- 선행: M7-T09.
- 먼저 읽기: [정본 절](../maestro.md#bootstrap-integration-conflict-복구)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Source conflict·expected revision·scope·budget·수정 배정·command digest를 검증하고 repair Node/Edge/completion/event/receipt를 한 transaction에 적용한다.
- 완료 조건: 잘못된 scope/revision·forged source·미허용 수정 배정을 거부하고 재전송·crash에 중복 repair Run이 없다. Effect가 남은 branch를 조기 대체하지 않는다. M6-T14의 Run/Lane·authority/usage binding을 보존한다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M7-T11

**Conflict 수정 배정의 해결 후보와 재검토**

- 담당: Studio / Flow template 소비.
- 선행: M7-T10.
- 먼저 읽기: [정본 절](../maestro.md#bootstrap-integration-conflict-복구)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: M6-T14의 typed 배정에 따라 원 Implementer의 기존 Lane/checkpoint에서 새 Run으로 재개하거나 독립 Fixer Lane/workspace로 conflict packet을 전달한다. 소유된 repair workspace와 새 구현 Artifact를 기존 Prepare/Gate/Review로 연결한다.
- 완료 조건: 두 배정에서 실제 conflict 해결·새 manifest·기존 terminal 기록 보존을 확인한다. Maestro 승인만으로 게시하지 않고 resolver private Lane 없이 독립 리뷰한다. 재진입한 최신 H로 재준비하며 수정 Run의 effect/권한 경계를 유지한다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M7-T12

**Park·conflict의 통합 예약 정산**

- 담당: Flow.
- 선행: M7-T11.
- 먼저 읽기: [정본 절](../graph-execution.md#통합-순서와-worktree)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Descendant/effect 정산 evidence에 따라 target 예약을 해제하거나 정확한 미정산 resource만 quarantine한다.
- 완료 조건: Conflict 조사 중 정산된 target에서 독립 Task가 전진한다. Unknown resource를 재사용하지 않고 budget exhaustion 뒤 재진입은 최신 candidate 검토부터 시작한다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M7-T13

**Publish 확인 뒤 Task 완료와 next admission**

- 담당: Flow.
- 선행: M7-T12.
- 먼저 읽기: [정본 절](../graph-execution.md#b6-게시와-복구)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Trusted ref confirmation을 기존 intent에 한 번 정산하고 Task completion·dependent ready/event/receipt를 atomic하게 반영한다.
- 완료 조건: No-op도 gate/review/ref 확인을 거친다. Old Run의 late success를 새 Run에 붙이지 않고 duplicate confirmation/crash에 다음 Task가 중복 claim되지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M7-T14

**B6 통합·conflict crash matrix 인계**

- 담당: Flow / Maestro / Studio 검증.
- 선행: M7-T13.
- 먼저 읽기: [정본 절](../bootstrap-roadmap.md#b6--automatic-integration과-next)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: 개별 준비 순서, review 중 H 변화, publish 응답 유실, conflict 자동 진단/수정/재검토, repair 재전송·reopen을 기존 fixture로 검증한다.
- 완료 조건: 실제 non-force target ref와 prepared/gated/reviewed/published tree를 대조한다. Conflict 중 sibling 전진·no-op·다음 Task 조기 admission 금지와 구조 gate를 확인하고 M8 인계를 남긴다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.
