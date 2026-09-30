---
title: Task Run 진행과 Session 선택 전환 - Plan
type: refactor
date: 2026-09-30
artifact_contract: ce-unified-plan/v1
execution: code
product_contract_source: github-issue-394
---

# Task Run 진행과 Session 선택 전환 - Plan

**대상:** `almightie0214/igor-theora`, [#394](https://github.com/almightie0214/igor-theora/issues/394). 최초 설계 근거는 [PR #449](https://github.com/almightie0214/igor-theora/pull/449)이며, 구현 착수 기준은 #427을 병합한 main `0a52a242`([PR #450](https://github.com/almightie0214/igor-theora/pull/450))다.
이 문서는 #394의 제품 계약과 구현·검증 계획이다. 문서 작성은 구현·실행 검증 완료를 뜻하지 않는다. #394의 기존 방향과 A1–A9, U1–U4의 의미를 유지하면서 이전·삭제와 재기동 계약을 구체화했다.

---

## Goal Capsule

- **Objective:** 사용자는 중단·리뷰·수정 뒤에도 보존한 작업을 이어가며, 같은 실패를 반복할 때 현재 코드를 유지한 채 다른 관점으로 수정할 수 있다.
- **Means:** 기존 WorkflowRun을 진행 정본으로 사용하고, 작업 결과와 정확한 Session 선택을 직접 연결한다(R1, KTD1–KTD5).
- **Authority:** 제품 요구는 #394와 R1–R13, 구현 수단은 KTD, 실행 권한은 기존 Flow Start/Stop·scope 계약이다. 단위는 이를 바꾸지 않는다.
- **Execution profile:** U1–U5 구현·검증·독립 리뷰·merge와 Issue 정리까지 수행한다. #427은 이미 병합되었으며 착수 기준에서 하나의 활성 계약으로 전환한다. 중간 커밋에 두 scheduler를 가동하지 않는다. 사용자의 현재 요청에 따라 개발 작업 전체에 토큰·시간 상한을 추가하지 않는다. 제품 내부의 현재 실행 예산·취소·lease 계약은 유지한다.
- **Stop conditions:** 원 writer 종료·미정산 효과·원 usage를 입증하지 못하면 해당 충돌 자원에서 새 효과를 보류한다. 발견한 계약 모순은 영향받는 결정만 재검토한다.
- **Tail ownership:** 실제 구현자는 정식 Flow/Studio/Bridge 수용, 최신 구조 검사, 독립 리뷰와 정확한 후보의 비강제 통합·target ref 확인을 완료한다. 변경·리뷰·검증·merge 근거는 PR에, 완료 상태는 연결된 Issue에 기록한다. 원 운영 데이터와 미정산 효과는 보존한다. 사용자 요청이 없는 외부 모델 검토는 수행하지 않는다.

---

## Product Contract

### Summary

Task Run은 새 객체가 아니라 기존 `WorkflowRun`이다. Flow가 등록한 작업의 입력·결과·완료 근거와 사용할 Session을 직접 관리한다. Task 내부 `ExecutionGraph → Node → NodeRun` 진행 계층을 제거하고 Task 간 Graph를 유지한다.

### Problem Frame

현재 WorkflowRun은 수행 identity를 제공하지만 스케줄링과 Task 완료는 Node projection이 결정한다. 같은 업무를 NodeRun과 Studio AgentRun에서 추적하고, 업무를 다시 Node/Edge로 변환한다. Session은 purpose별로 하나만 선택되어 같은 Run에서 새 구현 관점을 보존·선택할 수 없다.

### Requirements

**진행과 결과**

- R1. Flow의 기존 WorkflowRun만 Task 수행의 진행·완료·재개 정본으로 사용한다. 내부 Node 계층과 Node→WorkUnit 중간 변환을 제거한다.
- R2. 기존 WorkUnit은 수행 전에 등록한 업무 identity와 불변 입력·결과 조건을 가진다. 구현·리뷰·fix를 매번 별도 사용자 Task로 승격하지 않는다.
- R3. 선후 관계·조건 분기·병렬·합류는 정확한 업무 결과로 판정한다. 같은 후보의 필요한 결과가 모이기 전에 Task를 성공시키지 않는다.
- R4. 일반 재시도는 같은 미완료 업무와 가능한 최신 작업을 이어간다. 후보·고정 입력이 바뀌면 원 결과를 보존하는 후속 업무를 등록한다.

**Session과 문맥**

- R5. Session은 이어갈 문맥의 identity이며 재시도 횟수나 업무 단계가 아니다. 일반 fix와 중단 리뷰는 해당 Session을 재사용한다.
- R6. 같은 Run·같은 purpose의 여러 Session을 보존하고 작업 문맥별로 정확히 선택한다. 새 관점이 필요하면 기존 문맥이 읽혀도 교체할 수 있다.
- R7. 교체의 재전송·중단·재기동은 하나의 선택으로 수렴한다. 원 대화 전체를 복사하지 않고 목표·현재 작업·findings·검증 근거와 필요한 실패를 인계한다.

**권한과 원 근거**

- R8. 모델·Tool·process·Git의 실제 실행 identity·원 receipt·현재 권한을 유지한다. Session 없는 결정적 업무에 placeholder Session이나 AgentRun을 만들지 않는다.
- R9. Session·실행 교체로 누적 usage·allocation·완료 기록·미정산 효과를 초기화하지 않는다. dirty/staged/untracked 보존을 업무 완료나 rollback 허가로 간주하지 않는다.
- R10. 현재 scope·Start/Stop·pause/cancel·Crew 권한·provider/account·실제 충돌 자원을 검사한다. 조회·기동·Session 준비와 원 결과 정산은 새 실행 허가가 아니다.
- R11. 원 실행의 늦은 receipt·usage는 원 이력에 정산할 수 있다. 오래된 실행은 새 업무·Session의 현재 진행을 덮지 못한다.
- R12. 현재 실행 계약 하나만 사용하며 구형 자료는 원문과 정산 근거로 보존한다. legacy scheduler/parser fallback·dual write·자동 row 변환과 자동 성공/0 사용량 보정을 추가하지 않는다.
- R13. API·Role briefing·UI는 같은 Flow 사실을 투영한다. 현재 조회는 작은 current pointer를 사용하고 과거 원문은 정확한 identity로 페이지 조회한다.

### Scope Boundaries

기존 Budget Conductor의 최초 추산·초과 평가와 Maestro의 예외 판단은 각 owner 경로를 유지한다. 반복 정체 판단을 budget 초과 때까지 미루지 않는다. 기존 판단·교정 결과에서 새 관점 선택을 제안할 수 있지만 새 상주 판단기를 만들지 않는다.

Task Graph 제거, #379 UI 전면 개편·Session start/stop 화면, 범용 DSL/OR-join/분산 scheduler, 새 StepRun·SessionAttempt 엔진, 고정 3회 block 교체 정책, 과거 자료 삭제·자동 migration은 범위 밖이다. 성능·품질·비용 개선량은 측정 전에는 예상이다.

**Deferred for later:** #448 문맥 크기·compaction 최적화와 운영상 교체 임계치 튜닝. #371/#9의 공통 원문 읽기·paging을 재사용하며 별도 pager·인계 저장소는 만들지 않는다.

### Acceptance Examples

| 원 수용 ID | 입력·행동 | 통과 결과 |
| --- | --- | --- |
| A1 | 구현 중 연결/프로세스 중단 후 명시적 재개 | 같은 Run·업무·Session과 최신 보존 작업을 사용하며 완료 Tool을 반복하지 않음 |
| A2 | 구현 A → 리뷰 R1 → 수정 A → C2 리뷰 R2 | 같은 Run, 일반 fix는 A, 같은 후보의 중단 리뷰는 원 리뷰 Session |
| A3 | 교정 뒤 반복 정체로 구현 B 선택 | A/B 원문 보존, 같은 Run, 이후 fix는 B, provider retry/paging은 교체 사유가 아님 |
| A4 | 준비·선택·admission 사이 crash와 command replay | Session/선택/manifest 중복 없음, 늦은 원 실행이 새 선택을 덮지 못함 |
| A5 | 같은 후보 test/review 병렬 중 하나 실패 | 미완료 업무만 재시도, 정확한 required 결과 합류, sibling 진행 보존 |
| A6 | C1 pass 뒤 C2 생성 또는 review changes_requested | C1 증거를 C2에 전용하지 않음, review 완료와 Task 성공 구분 |
| A7 | dirty/index 보존, Git receipt 뒤 DB 기록 전 crash, 게시 응답 유실 | 원 근거로 복원·정산, usage/allocation/unknown 유지, 중복 효과 없음 |
| A8 | Stop 뒤 startup/query/Session 준비/늦은 정산 | 신규 효과 없음, 현재 조회는 history scan 없이 투영, 과거 원문 읽기 가능 |
| A9 | 정식 경로 구현 → 검증/리뷰 → fix/새 관점 → 재리뷰 → 게시 | 내부 Node 정본 없이 exact 후보를 게시·확인하고 Task 완료 |

---

## Planning Contract

### Key Technical Decisions

- KTD1. **업무와 실제 실행을 분리한다.** WorkUnit은 Flow의 등록 업무이고 기존 실행 기록은 배정·종료·원 효과 evidence로 좁힌다. AgentRun은 model admission 전에 없고 결정적 업무에도 없으므로 Flow 실행 identity를 대신할 수 없다(R1, R8).
- KTD2. **원 admission과 현재 claim을 분리한다.** 고정 실행 origin은 불변이며 현재 epoch/token/lease는 Flow claim이 소유한다. takeover는 원 origin을 수정하지 않고 기존 command receipt로 권한 교체를 남긴다(R8, R11).
- KTD3. **관측과 업무 수락을 분리한다.** 기존 `ObserveExecution`과 `AcceptExecution` 경계를 유지한다. 실제 종료·usage/effect를 관측한 사실과 현재 업무 결과를 사용할 수 있다는 사실을 구분한다(R3, R11).
- KTD4. **업무 등록과 required 완료 조건을 함께 수락한다.** 후속 업무·후보별 결과 조건·findings·checkpoint·Run/Task projection은 accepted 결과와 같은 Flow transaction에 기록한다(R2–R4).
- KTD5. **Session 선택은 문맥별 CAS다.** Flow 선택 key는 `WorkflowRun + purpose + ContextKey`이고 Studio는 Session/ledger를 소유한다. 구현→fix는 같은 branch/work-family key, 리뷰는 정확한 review WorkUnit key를 사용한다(R5–R7).
- KTD6. **인계는 원 참조를 나눈다.** context head, workspace 보존, accounting lineage, 완료/evidence를 별도로 연결한다. 새 B는 A의 코드를 이어받아도 A transcript head를 자동 사용하지 않는다(R7, R9).
- KTD7. **신규 활성 저장과 구형 원문 읽기를 분리한다.** 현재 typed origin으로만 admission하고, 원 native receipt와 raw source bytes는 observation·정산·명시적 연결에 사용한다(R12). 저장 전환은 아래 Storage activation 계약을 따른다.

### Execution and Work Records

기존 `flow_runs` 역할에서 보존할 기록의 설계명은 `flow_executions`다. 이는 execution evidence의 현 기록을 좁히는 것이며 별도 업무 단계 엔진을 추가하는 것이 아니다. 새 스키마의 고정 행은 execution ID, Project/Goal/Task/WorkflowRun/WorkUnit, 원 claim receipt, 고정 업무·입력/권한/resource/Session 선택 근거와 continuation/accounting source를 가진다.

`running/succeeded/failed/suspended` NodeRun 상태, Node ID·내부 graph revision·per-node ordinal은 여기에 두지 않는다. 실행 종료·결과 원문은 기존 `flow_execution_observations`에 한 번 보존하고 accepted 업무 결과는 그 원문 digest와 receipt를 참조한다. 모델 실행은 Studio AgentRun/Invocation, 결정적 실행은 원 operation 기록에 연결한다.

Flow의 current 업무 projection에는 현재 execution 참조, accepted 결과/checkpoint 참조, retry allowance·not-before와 구체적인 hold 근거만 둔다. 별도 Node와 같은 업무 lifecycle을 복제하지 않는다. WorkflowRun의 진행 CAS revision은 결과 계획의 동시성 값이며 계약 버전이 아니다.

| 현재 접점 | 보존·이전·삭제 |
| --- | --- |
| `WorkflowRun.Graph`, `StartedRevision` | 내부 graph 연결 삭제. Task 명세/Task Graph의 고정 admission 근거는 execution에 보존 |
| `PreviousCheckpoint`, `LastCheckpoint` | 유지. 이력 연결·현재 조회용이며 병렬 합류 조건으로 사용하지 않음 |
| `WorkUnit.Node`, `node:` ID 규칙 | 삭제. 업무 종류·부모·고정 입력·후보·결과 조건 직접 등록 |
| `flow_workflow_attempts` | 삭제. execution이 WorkflowRun/WorkUnit을 직접 참조 |
| `CompletionCheckpoint.SourceAttempt` | exact execution 참조로 변경. 업무별 완료 checkpoint 불변·유일성 유지 |
| `ExecutionRequest.Node`, `ExecutionGraph`, `Ordinal` | 삭제. WorkflowRun/WorkUnit/execution ID와 fixed 업무 자료 사용 |
| `TaskGraph`, `ScopeRevision` | Task dependency·scope의 고정 admission 근거 유지 |
| `Epoch`, `ClaimToken` | 현재 claim에 유지. 원 claim receipt는 execution origin에 별도 보존 |
| `Resources map[NodeID]` | WorkUnit별 binding으로 변경. physical path·EffectKey·OperationKey 검증 유지 |
| `ReplacedRuns`, `ContinuationRun`, `FreshRecovery` | exact execution source와 현재 업무 continuation 연결로 이전 |
| `Checkpoint`, `RemainingWork`, `BudgetReference` | 현재 Run의 보존 업무·누적 회계 근거로 유지 |
| `ExecutionPolicy`·policy revision/ceiling | #427 제거 상태를 전제. 대체 승인·BudgetIssuer·hard cap 추가 없음 |
| Artifact `ProducerRun` | producer execution의 고정 소속에서 업무·Run을 확인. type/digest/source 인증 유지 |
| `NodeRunRequest`, `ExecutionOrigin.NodeRun` | 현재 업무 execution origin으로 변경. 불변 Crew/Lane/admission bytes와 current claim 구분 |
| `ToolEffect`, native intent/receipt | AgentRun/Invocation/Call/operation/digest·certainty·writer 종료 근거 유지 |
| `flow_nodes` 상태/accepted/retry | 삭제. 업무 결과·현재 claim·retry 근거에서 직접 판단 |
| `studio_session_attempts` | execution→Session metadata 관계만 유지. SessionAttempt lifecycle 추가 없음 |

### Calls and Result Acceptance

`ensureWorkflowClaim`, `workflowNodeUnit`, `selectWorkflowUnit`, `persistWorkflowAttempt`의 Node 번역을 제거한다. claim은 이미 등록된 ready 업무를 직접 선택한다. `settlementLineage`의 전체 내부 graph revision 비교는 fixed 업무/입력과 exact current execution·Session 선택 검증으로 바꾼다. 무관한 sibling 등록은 해당 execution을 stale로 만들지 않는다.

`CompleteDevelopment*Result`, `DevelopmentContract`, `DecideDevelopmentResult`의 typed 의미는 유지한다. `DevelopmentWorkflowApplication`의 producer Node 탐색과 expansion의 `AddNodes/AddEdges/ReplaceNodes/CompletionNodes`는 업무/결과 등록으로 바꾼다. executor binding, integration target, conflict·triage의 업무 규칙은 Task workflow 입력으로 옮긴다.

업무 ID는 Run·원 accepted 결과 또는 등록 command·branch·업무 목적에서 안정되게 정한다. 동적 업무는 등록 authority와 입력 type/digest/source를 검증하며 누락 참조·순환 의존성·foreign source를 거부한다. 기존 subunit 완료만으로 부모·Task가 성공하지 않는 성질을 유지한다.

| 조건 | 직접 판정할 사실 |
| --- | --- |
| `requires_success` | exact 선행 업무의 accepted 성공 결과 |
| `requires_terminal` | 선행 업무의 Flow 확정 terminal 업무 결과. 일시적 transport stop은 terminal 업무 결과가 아님 |
| `orders_after` | 동일 terminal 업무 결과 이후 순서만 보장. 성공·산출물은 요구하지 않음 |
| `on_outcome` | typed accepted outcome 일치. 미선택 분기의 제외를 Flow가 기록 |
| `consumes` | exact producer 결과의 type/digest/입력 binding 일치 |

모든 required 조건은 AND다. 병렬 합류는 특정 후보의 required 결과 집합을 확인한다. 후보 binding에는 branch/semantic round, implementation source, preparation receipt, target head와 candidate commit/tree 및 gate/review 근거를 포함한다. tree가 같더라도 다른 준비 근거를 섞지 않는다. `LastCheckpoint`, Session 종료, 가장 최신 review는 합류의 대체물이 아니다. 기술적 retry는 같은 업무를 유지하고, 새 prerequisite·변경 후보 등 고정 입력이 바뀌면 source를 연결한 새 업무를 만든다.

결과 수락 transaction은 artifact와 typed 결과, CompletionCheckpoint, findings disposition, 후속 업무·required 집합·미선택 분기, integration reservation 변경, Run/Task/Goal projection, command receipt를 함께 commit한다. rollback/crash에서는 일부 성공 상태가 노출되지 않는다. `changes_requested`는 리뷰 완료이고 구현 Task 성공은 아니다. conflict 관측은 Prepare 성공과 다르다.

### Session Switch Protocol

Session 선택 projection은 exact Session, immutable source head, ContextKey, selection revision, creation/apply command와 이유를 가진다. `UNIQUE(project,workflow,purpose)`와 정산 시 purpose 포인터 무조건 upsert를 제거한다. 같은 Session의 source head 갱신도 selected Session/revision과 exact current execution을 확인한다.

Flow와 Studio를 하나의 DB transaction으로 묶지 않는다. 다음 단계의 owner receipt를 고정하고 replay한다.

1. 기존 판단/교정 결과에서 교체 이유와 exact source 업무·후보를 확인한다. 충돌 writer를 중단·join하고 Studio가 최신 dirty/staged/untracked와 source head·근거를 보존한다.
2. Studio가 안정된 creation command와 고정 handoff digest로 B를 준비한다. 같은 command는 같은 Session·준비 receipt를 반환하며 다른 payload는 거부한다. 이 단계는 모델·Tool·process를 실행하거나 Flow 선택을 바꾸지 않는다.
3. Flow는 기존 receipt replay를 먼저 처리한다. 최초 적용은 current control·source 업무/result·code 또는 보존 snapshot·writer 종료·expected selection revision·준비 receipt·충돌 자원을 검증하고 선택 CAS와 다음 업무 binding·command receipt를 함께 기록한다. 준비 중 새 후보가 생기면 오래된 인계를 적용하지 않는다.
4. 정식 admission이 해당 업무와 선택 revision을 claim한다. Studio는 준비된 B와 exact origin을 검증해 manifest를 봉인한다. 이후 fix는 이 문맥에서 선택된 B를 사용한다.

```mermaid
sequenceDiagram
  participant F as Flow
  participant B as Bridge
  participant S as Studio
  F->>B: 교체 판단과 exact source
  B->>S: writer 종료 확인 및 인계 보존
  S-->>B: 불변 보존 근거
  B->>S: command와 digest로 B 준비
  S-->>B: 같은 B 준비 receipt
  B->>F: expected selection으로 적용
  F->>F: 선택 CAS와 업무 binding commit
  F-->>B: 선택 receipt
  B->>F: 정식 claim
  F-->>B: current authority와 B
  B->>S: exact admission
```

준비 후 crash하면 A가 선택된 채 B의 준비만 남는다. 선택 commit 후 admission 전 crash하면 B를 유지하고 효과 없이 재개한다. 경합 loser는 winner를 덮지 못한다. 과거 성공 command replay는 당시 receipt를 반환하며 현재 선택을 되돌리지 않는다. Stop이 끼면 새 효과는 허용하지 않고 다음 명시적 Start에서 같은 준비/선택 근거를 재검증한다.

새 B의 초기 문맥에는 사용자 목표·결정·제약, 현재 코드·완료 업무, unresolved findings와 검증된 근거를 넣는다. 이전 원인 추정은 `claim/evidence/unverified`로 구분한다. 같은 Session 재개는 저장된 head/prepared invocation을 복원하고 실제 새 정보만 append한다. compaction/paging은 이 교체 protocol을 호출하지 않는다.

구현·fix 문맥의 ContextKey는 branch/work-family로 유지하고 review 문맥은 candidate에 bound한 업무 key를 쓴다. workspace와 ledger의 동시 writer를 각각 검사한다. private 보존 Git ref는 Run뿐 아니라 ContextKey로 분리하고 exact ref를 기존 operation resource로 예약하여 sibling snapshot이 서로 덮지 못하게 한다.

### Reconciliation and Accounting

| 도착한 근거 | 허용하는 처리 |
| --- | --- |
| 이미 accepted된 결과의 동일 identity/digest replay | 원 receipt 반환. 새 효과·새 완료 기록 없음 |
| 과거 native receipt·response·usage | 원 invocation/operation/accounting 이력 정산. current 선택/head/prepared 요청을 변경하지 않음 |
| 현재 미완료 의무의 exact 원 효과가 완료된 owner 근거 | 현재 source·후보·결과 조건을 인증한 Flow reconciliation으로 accept-only 완료. Stop을 해제하거나 재dispatch하지 않음 |
| 교체된 execution의 아직 미수락 업무 제출 | 원 증거 보존. current 업무로 사용하려면 별도의 현재 Flow owner 수락과 exact binding 검증 필요 |
| 새로운 모델·Tool·Git 효과 | current claim/control/Crew/resource/account와 업무·Session 선택 검증 필요 |

새 Session과 continuation은 기존 `studio_workflow_budget_accounts/totals`의 accounting identity별 cumulative contribution을 이어간다. 동일 누적 account를 새 호출처럼 더하지 않으며 unknown/missing usage는 0으로 바꾸지 않는다. Flow `TokenAllocation/AllocateTokens`가 allocation receipt의 유일한 writer다. Budget Conductor는 advice를 제출하고 Maestro authority로 바뀌지 않는다.

### Storage Activation and Historical Evidence

**변경된 구조의 구형 DB는 새로운 active store로 그대로 열지 않는다.** `CREATE TABLE IF NOT EXISTS`는 기존 `studio_sessions` purpose UNIQUE, `flow_work_units.node_id`와 completion의 구형 FK를 제거하지 못한다. 현재 schema의 DB를 별도로 초기화하고 명시적으로 선택한다. 같은 현재 schema의 기존 DB에는 독립 신규 table/index/trigger를 owner가 멱등 초기화한다. 원 DB는 자동 ALTER·row 변환·삭제하지 않고 원 NodeRun manifest bytes는 새 active origin parser에 넣지 않는다.

지원 baseline은 current owner command가 검증한 원 IDs/digests, Session/ledger, workspace/index, native operation·reservation, usage/allocation의 집합이다. raw source는 원문·digest 그대로 보존하고 exact native reader로 관측·정산한다. 명시적 Start는 안전하게 연결 가능한 같은 Run의 업무/Session을 현재 계약에 연결한다. 연결 불가능한 진행 자료는 이력으로 유지하고 기존 fresh 경로에서 사유·이어받은 코드/checkpoint와 제외한 source를 기록한다.

U5에서 current owner command가 원 source 위치·IDs·bytes/digests와 native reservation, writer 종료, workspace 보존 및 account별 known/unknown contribution을 봉인한다. 새 Flow는 exact 충돌 자원 보호를 설치하고 Studio는 같은 원 accounting source를 한 번 연결한다. source identity와 command receipt로 replay를 판정하며 원 lifecycle row를 복사·변환하지 않는다. 이 연결은 현 코드에 이미 완성된 기능으로 간주하지 않는다.

```mermaid
flowchart TB
  OLD[보존된 원 DB와 native 근거] --> SEAL[Owner source 봉인]
  SEAL --> NEW[현재 schema 신규 초기화]
  NEW --> LINK[Flow 보호와 Studio 회계 연결]
  LINK --> OK{필수 연결 확인}
  OK -->|확인| START[명시적 Start와 current admission]
  OK -->|미확인| HOLD[해당 충돌 자원 보류]
  OLD --> OBS[원 receipt와 usage 관측]
  OBS --> LINK
```

원 directory/DB/path identity는 보존한다. archive 읽기는 raw source·봉인 근거·형식이 유지된 native receipt에 한정하고 구형 `OpenStore`, admission parser와 Node scheduler를 활성 runtime의 실행 fallback으로 부르지 않는다. 늦은 confirmation은 같은 원 operation/account로 정산한다. 필요한 보호나 회계를 연결하지 못한 source는 연결 실패와 다음 행동을 표시하며 해당 자원 새 효과를 보류한다. 무관한 sibling에는 전역 barrier를 만들지 않는다. 새 table이 비어 있다는 사실 자체는 startup blocker나 원 effect 소멸 근거가 아니다.

### High-Level Technical Design

```mermaid
flowchart TB
  TG[Task Graph] --> WR[Flow WorkflowRun]
  WR --> W[등록 업무와 required 결과]
  W --> X[고정 실행 origin]
  X --> C[현재 claim과 충돌 resource]
  X --> A[Studio AgentRun 또는 native operation]
  A --> O[원 실행 관측과 효과 receipt]
  O --> R[Flow typed 결과 수락]
  R --> CP[불변 CompletionCheckpoint]
  R --> W
  R --> WR
```

업무 진행은 WR/W/R에만 있고 X/A/O는 실제 배정·실행·근거다. Studio ledger와 Flow 선택은 KTD5의 owner별 command로 연결한다. 기존 Room 대화 origin도 유지하며 Room 요청에 fake 업무를 발급하지 않는다.

### Dependencies and Assumptions

#446/#447의 WorkflowRun·Session·append/paging·checkpoint를 출발점으로 삼는다. #427은 PR #450으로 병합되었다. 착수 기준의 claim/material/회계 접점을 다시 확인했으며 제거된 policy·승인·ceiling을 복원하지 않는다.

Task/Run current 조회는 #447의 작은 pointer 경계를 따른다. #380/#416의 사용자 제어와 #382의 fix round·실행 retry·usage 구분은 유지한다. U1 뒤 U2와 U5의 근거 연결을 개발하고, U3와 마지막 U4 수용까지 같은 cutover branch에서 통합한다. 원 U1–U4 ID는 유지하며 추가 저장 전환은 U5다. #379 실사용/UI를 이 설계의 구현 완료까지 기다리게 하지 않는다.

---

## Implementation Units

### U1. Progress and Execution Identity

**Goal:** 업무 claim·실제 실행 origin과 Task Run 진행을 직접 연결한다. **Requirements:** R1, R2, R4, R8, R10, R11. **Dependencies:** #427 병합 완료(PR #450).

**Files:** `internal/flow/workflow.go`, `workflow_store.go`, `workflow_schema.sql`, `graph.go`, `schema.sql`, `claim.go`, `claim_store.go`, `run_resume.go`, `settlement_lineage.go`, `failure_policy.go`; `internal/studio/manifest.go`, `admission_material.go`, `execution_claim.go`; Bridge의 exact request mapping. 테스트는 `internal/flow/workflow_test.go`, `claim_test.go`, `run_resume_test.go`, `internal/studio/execution_claim_fixture_test.go`.

**Approach:** KTD1–KTD3의 fixed origin과 current claim을 연결하고 내부 Node frontier/translation을 제거한다. 새 origin의 최소 Bridge/Studio 인증도 같은 단위에 포함한다. `RegisterWorkUnit/CompleteWorkUnit`을 정식 업무 command 경계로 정리한다.

**Test scenarios:**

1. 모델 admission 이전과 Session 없는 결정적 업무 모두 durable execution origin과 current claim을 얻는다.
2. claim 만료/삭제/takeover 뒤 원 origin은 불변이고 current token만 교체된다.
3. 같은 command replay는 기존 receipt를 반환하고 새 dispatch authority를 발급하지 않는다.
4. foreign/undeclared 업무·stale token·변경된 input/authority를 거부하며 무관한 sibling 등록은 계속 실행을 허용한다.
5. transport retry는 같은 업무, 고정 입력 변경은 source-linked 후속 업무를 사용한다.

**Verification:** claim/admission에 Node 정본이 없고 R10의 실제 blocker가 유지된다. 원 origin과 현재 실행권을 독립적으로 조회할 수 있다.

### U2. Results, Branches and Joins

**Goal:** typed 결과가 다음 업무와 정확한 후보 완료를 결정한다. **Requirements:** R2–R4, R11. **Dependencies:** U1.

**Files:** `internal/flow/development_graph.go`, `development_workflow.go`, `development_expansion.go`, `settle.go`, `settle_transaction.go`, `settle_store.go`, `workflow_completion_validate.go`, `review_settlement.go`, conflict/triage/integration 접점. 테스트는 `internal/flow/workflow_test.go`, `development_workflow_test.go`, `development_expansion_test.go`, `development_settle_test.go` 및 같은 owner의 기존 crash/sibling 회귀.

**Approach:** KTD3–KTD4의 결과 write set으로 expansion/retry/Task projection을 통합한다. 업무 관계 판정은 기존 typed 의미만 옮기고 Node ports/graph lifecycle을 복제하지 않는다.

**Execution note:** 기존 rollback·process crash·sibling isolation의 실제 assertion을 새 업무 owner 경계에서 먼저 보존한다.

**Test scenarios:**

1. outcome 미선택·성공·terminal/order·artifact 소비를 판정하며 transport stop으로 terminal 조건을 열지 않는다.
2. 동적 등록의 replay·cycle/foreign/누락 입력 거부와 stable ID를 확인한다.
3. parent/subunit 완료는 required 업무와 exact 결과 전 Task 성공을 만들지 않는다.
4. C1 test pass와 review 실패에서 review만 재개하고 C2에는 C1의 pass를 적용하지 않는다.
5. result 수락 중 crash/rollback에서 checkpoint·후속 업무·required 집합·projection·receipt가 함께 보존되거나 함께 취소된다.
6. observation 후 accept 전 crash는 accept-only로 끝나며 authentic 원 receipt를 잃지 않는다.
7. review changes_requested와 Prepare conflict는 근거를 남기지만 Task를 성공시키지 않는다.

**Verification:** A2/A5/A6를 직접 증명하며 내부 graph revision expansion과 Node projection writer가 제거된다.

### U3. Session Selection and Handoff

**Goal:** 같은 Run에서 문맥 재사용과 새 관점 선택을 replay 가능하게 한다. **Requirements:** R5–R7, R9–R11, R13. **Dependencies:** U1, U2.

**Files:** `internal/studio/session.go`, `session_context.go`, `session_recovery.go`, `work_session.go`, `work_checkpoint.go`; `internal/flow/workflow_store.go`, `work_session_plan.go`; Bridge의 `session_process.go`, `session_continuation.go`와 기존 감독/Investigation 결과 연결. 테스트는 `internal/studio/session_append_test.go`, `session_recovery_test.go`, `work_session_test.go`, `work_checkpoint_test.go`, `workflow_budget_test.go`, `internal/bridge/session_head_recovery_windows_test.go`, 새 `internal/bridge/session_selection_recovery_windows_test.go`.

**Approach:** KTD5–KTD6의 per-context 선택과 Studio preparation을 적용한다. `SessionSourceRun`에 합쳐져 있던 context/workspace/accounting 참조를 나눈다. 기존 `validateSessionWriter`·Flow intent guard·native preservation을 사용한다.

**Test scenarios:**

1. 구현 A→review R1→fix A→새 B→fix B, review retry와 C2 새 review를 exact Session으로 선택한다.
2. 준비 전/후·선택 후·manifest 후 fault와 replay가 각각 같은 B·선택·manifest로 수렴한다.
3. 같은 expected selection 경합과 과거 성공 replay는 winner/current 선택을 덮지 못한다.
4. Stop이 준비/apply/admission 사이 끼면 새 효과는 0이며 명시적 Start만 재검증한다.
5. A의 late response/usage/receipt 뒤 B head/prepared 요청·업무는 불변이고 원 회계만 한 번 정산된다.
6. 새 B가 최신 dirty/staged/untracked와 누적 회계를 이어받되 provider 요청에 A 대화 전체를 자동 복사하지 않는다.
7. sibling branch의 선택·snapshot ref는 격리되고 같은 mutable ledger/worktree 동시 writer는 거부된다.
8. selected Session head 손실은 exact source로 복구하며 조회는 복구·새 Session·실행을 만들지 않는다.

**Verification:** A1/A3/A4/A7/A8의 선택·보존·회계가 정식 admission 경로에서 일치한다.

### U4. Evidence, Recovery and Product Cutover

**Goal:** 실제 효과·구형 증거·API/Role/docs를 하나의 현재 계약에 맞추고 대체된 계층을 삭제한다. **Requirements:** R8–R13. **Dependencies:** U1–U3, U5.

**Files:** `internal/flow/task_completion*.go`, `workflow_restart.go`, `workflow_recovery*.go`, execution operation/resource·token allocation 접점; `internal/studio/manifest.go`, `tool_effects.go`, `work_checkpoint*.go`, `workflow_budget.go`; `internal/bridge/development_dispatch.go`, `agent_result.go`, `task_completion_owners.go`, 조회/API 및 해당 Role 계약. 문서는 `docs/graph-execution.md`, `glossary-and-ownership.md`, `agents-and-runtime.md`, `work-session.md`, `execution-recovery-contract.md`, `studio-codex-noderun.md`. 테스트는 `internal/bridge/session_conflict_restart_windows_test.go`, `session_recovery_windows_test.go`, `session_head_recovery_windows_test.go`, 새 `internal/bridge/workflow_execution_recovery_windows_test.go`, `internal/studio/work_checkpoint_restore_test.go`, `late_original_handoff_windows_test.go`, `internal/flow/task_completion_restart_test.go`.

**Approach:** KTD7에 따라 과거 origin bytes와 현재 admission을 분리하고 `cloneRecoveryNodes/recoveryCloneEdges`를 직접 업무 복구로 바꾼다. API·Role의 Node 입력/상태와 현재 schema의 내부 Node FK를 제거한다. 원 evidence 읽기·정산은 exact native 경계에 남긴다.

**Test scenarios:**

1. 원 native receipt durable 뒤 Flow 완료 전 fault/reopen에서 같은 의무를 accept-only 정산하고 모델·Tool·Git·artifact/usage 중복이 없다.
2. authentic stopped 결과의 정산과 superseded 결과의 current 진행 거부를 각각 증명한다.
3. unknown process/Tool/Git는 exact 충돌 자원만 보호하고 독립 sibling을 진행시킨다. lease/timeout/ack/Session 교체는 해제 근거가 아니다.
4. private Git 보존 후 DB 전 crash와 게시 응답 유실을 exact 원 receipt로 복원하며 완료와 보존을 구분한다.
5. U5의 봉인·보호·회계 연결을 사용하여 raw bytes·digests를 보존하고 새 admission parser의 legacy branch 없이 exact 원 evidence를 읽거나 구체적인 연결 한계를 표시한다.
6. 원 usage unavailable/unknown과 동일 cumulative account를 새 Session/fresh 연결에서 보존하며 0/중복 합산을 만들지 않는다.
7. fresh current schema 초기화와 독립 신규 table의 기존 DB 멱등 초기화는 source 변환 없이 동작한다.
8. 정식 API/process/provider wire/Git fixture에서 A9를 완료하고 Task accepted result 뒤 다음 Task를 자동 admission한다.

**Verification:** 지원 baseline에 관한 연결/비연결 판단과 실제 effect 보호가 검증된다. 제거된 Node scheduler·origin·schema·API·Role·문서 설명의 잔존을 검사한다.

### U5. Preserved Source and Storage Activation

**Goal:** 구형 DB를 변환하지 않고 원 effects/accounting을 현재 owner 계약에 안전하게 연결한다. **Requirements:** R8–R12. **Dependencies:** U1. 활성 제품 전환은 U4 수용 후에만 허용한다.

**Files:** `internal/flow/workflow_recovery_source.go`, execution operation/resource source와 current store 초기화; `internal/studio/runtime_storage.go`, native effect/usage query와 `workflow_budget.go`; `internal/bridge/task_completion_owners.go`; 새 `internal/flow/workflow_source_activation_test.go`, `internal/studio/workflow_source_accounting_test.go`, `internal/bridge/workflow_source_activation_windows_test.go`. 정확한 파일 분리는 owner 책임에 따라 정하며 generic importer·migration framework는 만들지 않는다.

**Approach:** KTD7의 봉인 source와 current command를 구현한다. 현재 WorkflowRun/Task identity를 원 source에서 인증할 수 있으면 그 identity에 현재 업무를 연결하고, 불가능한 진행은 사유와 원 근거를 남겨 explicit Start의 fresh 경로로 처리한다. schema 바깥 source의 raw bytes·native 근거 읽기와 실제 실행을 분리한다.

**Test scenarios:**

1. 원 writer/descendant 종료·latest workspace/index와 실제 held resource를 확인하지 못하면 해당 자원의 current 효과는 시작되지 않는다.
2. 원 DB bytes/digest와 원 path identity가 유지되고 신규 current DB에 old lifecycle row 변환/복사가 없다.
3. source 봉인·보호 설치·회계 연결 각 경계의 crash/replay에서 같은 원 resource와 accounting identity가 한 번 연결된다. 부분 연결을 admission 완료로 취급하지 않는다.
4. 동일 source에 늦은 known/unknown usage 갱신과 native confirmation이 도착하면 원 contribution/hold만 정산한다. 새 Session 선택은 불변이다.
5. source payload conflict·필수 원문 손상은 구체적인 제한을 표시하고 보호를 해제하거나 usage를 0으로 보정하지 않는다.
6. 연결 가능한 같은 WorkflowRun과 연결 불가능한 explicit fresh 작업 모두 이어받은 코드/checkpoint·원 누적 회계·effects를 보존한다.

**Verification:** 새 DB만 생성한 상태에서는 원 근거가 연결됐다고 주장하지 않는다. protected source와 current admission 연결이 정식 Flow/Studio command에서 증명된다.

---

## Verification Contract

이번 설계에서는 source와 테스트 assertion만 조사했다. build·runtime·테스트를 실행하지 않았으며 실행 PASS를 주장하지 않는다. 후속 구현은 각 U의 focused Go 회귀와 Windows의 실제 process/Git/HTTP/provider wire fixture를 사용한다. 별도 runner·receipt seed로 수용 성공을 대신하지 않는다.

첫 제품 검증은 정식 경로에 최소 Task 체인을 넣는다. 구현→review→fix/새 관점→재리뷰→exact 후보 게시→Task accepted→다음 Task admission을 확인한다. fault별 비교는 원 bytes/digest, 실행·Session·checkpoint identity, effect 횟수, known/unknown usage, current 선택과 source 원문으로 한다.

구조 gate는 fresh `go build -o <task-tmp>/structurecheck[.exe] ./cmd/structurecheck` 성공 뒤 그 binary의 `-root .`를 실행한다. production 파일/함수 logical lines의 hard 상한 600/100, cyclomatic 15, nesting 4와 owner 분리를 적용한다. 해당 API/browser 소비자의 제거·변경 계약도 확인하며 unrelated 전체 suite·새 평가 엔진은 완료 선행 조건으로 늘리지 않는다.

---

## Definition of Done

- R1–R13와 A1–A9가 정식 owner 경로에서 검증되고 각 U의 fault·replay·sibling 수용이 완료된다.
- U1–U5가 하나의 active contract를 사용한다. 내부 Node scheduler/projection과 Node→업무 변환, compatibility engine과 폐기한 실험 코드를 제거한다.
- 원 execution/Session/receipt/usage/dirty 작업이 보존되고 원 evidence의 정산과 현재 업무 수락이 분리된다.
- #427의 제거된 정책·ceiling/승인을 재도입하지 않으며 기존 Budget Conductor와 Flow allocation·Studio 누적 회계를 유지한다.
- 현재 source/schema/API/Role/docs가 같은 책임 배치를 설명한다. 변경된 ownership은 AGENTS의 현재 배치에도 반영한다.
- 최신 구조 gate와 독립 리뷰가 정확한 최종 후보를 검증한다. 실제 구현의 통합·확인은 기존 비강제 merge 계약을 따른다.

---

## Sources and Implementation Notes

현재 패턴의 직접 근거는 `internal/flow/workflow.go`, `workflow_schema.sql`, `workflow_store.go`, `claim.go`, `settle.go`, `settle_transaction.go`, `settlement_lineage.go`와 `internal/studio/session.go`, `manifest.go`, `execution_claim.go`, `tool_effects.go`, `work_checkpoint.go`, `workflow_budget.go`다. 현재 코드와 채택 변경의 차이를 이전표에서 구분했다.

복구 의미는 `docs/execution-recovery-contract.md`와 `docs/inbox/accepted-result-replay-before-runtime-fencing.md`, `replacement-inherits-admitted-claim.md`, `scope-exclusion-must-fence-settlement-projections.md`, `conflict-outbox-must-preserve-effect-quarantine.md`, `budget-unknown-usage-is-not-zero.md`를 대조했다. provisional 학습은 현재 source와 맞는 근거만 사용했다. policy snapshot을 보존하던 과거 설명은 #427로 대체된다.

구현 시 확인할 항목은 저장 파일별 current schema 활성화 배치, 정확한 helper/SQL 이름과 필요한 국소 회귀 목록이다. #427의 claim/material/회계 접점은 착수 기준에서 확인했다. 이들은 자동 migration·원 근거 삭제·효과 보호 완화를 허용하는 여지가 아니다. 새로운 제품 요구나 scope 변경은 해당 결정에서 다시 판단한다.



## Implementation Grounding

- `claim_store.go`/`frontier.go`의 Node frontier, `workflow_store.go`의 `node:` 번역과 `settle_store.go`의 Node projection writer를 제거한다. 단순 table rename으로 R1의 진행 정본 전환을 대신하지 않는다.
- 기존 typed Development 결과·dependency 의미를 불변 WorkUnit 입력·결과 조건과 후보별 required 집합으로 옮긴다. Task Graph와 scope의 고정 admission 근거는 보존하며 내부 execution graph revision과 per-node ordinal은 제거한다. 공유 schema·DTO를 먼저 확정하고 claim·수락·완료가 같은 등록 업무를 사용하게 한다.
- `studio/session.go`의 purpose UNIQUE와 admission 중 암묵 선택을 Studio 준비 command·receipt와 Flow의 context별 선택 CAS로 대체한다. replay와 실제 admission은 exact selected Session을 사용한다.
- Studio request는 불변 WorkflowRun/WorkUnit/execution과 현재 claim을 구분한다. Session purpose/context key, exact Session·selection revision/receipt·preparation receipt와 context head·workspace source execution·accounting source를 별도로 바인딩한다. 결정적 업무에는 Session을 만들지 않으며 Room origin도 유지한다.
- U1/U2의 Flow claim·수락·projection은 한 owner 책임으로 통합한다. Studio/Bridge 연결은 같은 공유 schema·DTO를 소비한다. 중간 작업에서 두 scheduler를 동시에 활성화하지 않는다.
- source activation은 원 DB writer 종료, raw bytes/digest, native evidence와 원 account를 검증한다. Flow 보호와 Studio 회계 연결이 완료되어야 해당 충돌 자원의 current 효과를 허용한다. 새 DB 생성만으로 원 근거가 연결되었다고 판정하지 않는다. 격리된 current schema에서 U5를 검증한 뒤 U4 수용을 완료하고 실제 제품을 전환한다.
- exact tree identity·리뷰·검증·merge 근거는 PR에 기록하고 Issue #394는 그 PR을 연결하여 정리한다. STATUS·로드맵·진행률 문서를 함께 동기화하지 않는다.

## Assumptions

원 운영 DB는 변경하거나 초기화하지 않는다. 새 current schema는 별도 명시적으로 선택한 저장소에 초기화하며 원 source 연결은 실제 지원 가능한 native evidence로 검증한다. 데이터·작업 저장소 격리와 국소 fixture는 허용하지만 정식 파이프라인의 수용 성공을 대신하지 않는다.
이번 개발 작업 전체에 별도 토큰·시간 상한을 추가하지 않는다. 제품 내부 token allocation·lease·effect hold와 사용자 취소를 유지하고 Session 교체나 저장 전환으로 초기화하지 않는다. 실행하지 않은 검증은 PASS로 기록하지 않는다.

## Implementation Decisions

- 정산된 stop의 현재 Maestro 판단 대기 구간은 기존 Start 범위에 속한다. 즉시 runnable 업무의 부재만으로 그 범위를 종료하지 않으며 명시적 Stop·취소·교체는 유지한다.
- 원 source 연결의 대상 ContextKey를 native 조회 전에 Flow에 기록한다. 부분 연결에서는 그 문맥의 신규·현재 효과를 보류하고 독립 sibling은 진행한다. 원 계정은 해당 AccountingContext만 승계하며 독립 리뷰 계정을 합치지 않는다.
- SQLite의 `mode=ro`가 원 SHM을 바꾸는 WAL 시나리오를 실제로 관측했다. `immutable=1`은 WAL을 무시하므로 채택하지 않았다. 원 DB/WAL/SHM의 opaque raw snapshot을 private scratch에서 읽고 원 path·bytes/digest를 유지한다. active lifecycle row 변환·복사나 구형 실행 경로는 없다.
- Local API는 신뢰된 host source ID·경로 연결을 사용하며 client는 path·writer 종료 증명을 제출하지 않는다. 응답은 immutable receipt digest와 연결·정산 근거로 한정하고 raw native source는 owner에 보존한다.
