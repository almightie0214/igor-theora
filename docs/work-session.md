# 업무 배정과 Studio Session 선택

Task의 한 번의 전체 수행은 기존 Flow `WorkflowRun`이다. Flow는 수행 전에 WorkUnit의 identity·
고정 입력·결과 조건을 등록하고, 원 결과 수락과 완료 checkpoint를 같은 transaction으로 확정한다.
Task 내부 Node/ExecutionGraph 변환은 없다. 하위 업무 완료·부모 완료·리뷰 수행 완료·findings 해결·
review pass·Task 성공은 별도로 판정한다. 업무 조건과 합류는 [WorkflowRun 실행 모델](graph-execution.md)을 따른다.

수락된 새 Start는 새 WorkflowRun의 전체 authored 체인을 등록한다. 아래 Session 재사용·source
선택은 한 WorkflowRun 안의 업무 연결에 적용하며, Start 사이의 Session·예산 승계를 뜻하지 않는다.
체크포인트 Start도 선택 commit에서 새 workspace·Session·Lane·AgentRun을 만드는 정상 Start다.
문맥을 제공하지 않으면 현재 Task 요구를 사용한다. 이전 기록의 누락은 새 실행의 admission 조건이 아니다.

## Session과 원 참조

Studio Session은 이어갈 대화 문맥의 identity다. 재시도 횟수·업무 단계·AgentRun identity가 아니다.
같은 Run·purpose의 여러 Session을 보존한다. Session ledger는 기존 immutable Context View를
참조하며 transcript를 별도 정본으로 복제하지 않는다. Session head/generation과 Flow 완료
checkpoint는 서로 다른 저장 경계다. 원 checkpoint의 Session/ledger 위치는 paging 뒤에도 유지된다.

context를 게시하지 못한 중간 실행은 같은 Session의 인증된 source head를 지우지 않는다.
Studio admission은 선택한 실행의 자체 ledger 또는 그 admission이 인증한 exact source head를
사용한다. 둘 다 없으면 명시된 같은 Task·WorkflowRun·ContextKey·Session의 source 계보만
따라간다. 현재 head를 임의로 source로 채택하지 않으며, exact head 비교와 writer CAS는 유지한다.

Flow의 선택 key는 `WorkflowRun + purpose + ContextKey`다. 구현·일반 fix는 branch/work-family
ContextKey를, review는 exact candidate에 bound한 review WorkUnit key를 사용한다. 같은 후보의
중단 review는 원 Session을 이어간다. Provider retry·계정 변경·paging은 Session 교체 사유가 아니다.

원 참조는 목적별로 나눈다.

| 참조 | 사용하는 원 근거 |
| --- | --- |
| `ContextSourceRun` | 이어갈 Session과 immutable ledger/head |
| `WorkspaceSourceRun` | 최신 보존 코드·allocation·실제 Git 등록·writer 종료 |
| `AccountingSourceRun` | 원 누적 account·usage·allocation·unknown contribution |
| 완료/evidence 참조 | accepted 결과·불변 CompletionCheckpoint·원 receipt |

새 Start는 이전 업무를 복제하지 않은 새 WorkflowRun에서 일반 Session 준비·선택을 수행한다.
같은 Start의 자동 Task 완료 복구는 미완료 구간만 교체하며 새 ContextKey로 Session을 준비할 수 있다.
이 자동 fresh 교체의 accounting source는 기존 누적 예산을 유지하는 근거다.
회계 source만 존재하면 이전 Session transcript·ActiveWork·checkpoint·remaining work를
현재 지시로 승계하지 않는다. 최초 budget claim의 진행 상태는 admission이 선택한 exact
context source의 불변 결과에서만 읽으며, 남은 작업은 현재 admission의 값(비어 있으면 일반
Task 수행 지시)으로 초기화한다. 같은 Run의 후속 호출·저장 요청 재생은 이미 저장된 현재
ContextView와 진행을 유지한다. FreshRecovery provenance가 남아 있다는 이유로 다시 초기화하지 않는다.

새 관점 B는 A의 코드를 이어받아도 A transcript head를 자동 사용하지 않는다. 같은 Session의
재개는 저장 head/prepared invocation을 복원하고 실제 새 정보만 append한다. 문맥 읽기 허용,
자동 주입과 독립 판단은 별개다. 원문·private Lane 접근 권한은 각 owner 계약을 따른다.

## 배정과 admission

Flow는 current Crew revision·digest·적격 프로필을 읽고 업무 Role/output과 Reviewer 독립성을
검증해 Agent를 선택한다. `ClaimProjectWork`는 같은 업무/Crew snapshot을 재검증하고 배정·claim을
원자적으로 기록한다. 원 실행 배정은 고정한다. 새 execution은 기존 직원이 적격이면 우선 사용하고,
그렇지 않으면 현재 요구를 충족하는 직원을 선택한다. 원 작성자와 실행별 배정은 provenance와
독립 review 배제 근거로 유지한다.

Crew는 Role/Tool ceiling과 명부를, Studio는 실제 native schema·process capability 교집합을
소유한다. Bridge에 별도 Tool whitelist를 두지 않는다. 봉인된 conflict/prerequisite 분석은 입력
evidence만 소비한다. Input/Prepare/Publish/finalization 같은 결정적 업무는 모델 직원·Session·
AgentRun이 필요하지 않다. Gate는 모델 admission 없이 실제 process principal·현재 위임·권한을 검사한다.

살아 있는 원 executor의 capacity 대기 복귀는 현재 Flow 실행권 인증 뒤 원 Studio manifest와 불변 Crew bytes/digest·Lane·
workspace·budget을 먼저 복원한다. 종료된 실행은 재활성화하지 않으며 새 시도는 새 ExecutionID와 원 source 참조를 사용한다.
실제 admission 부재인 `sql.ErrNoRows`만 신규 준비로 이어진다. Manifest decode·identity·Lane·Crew
손상과 retained revision 조회 실패를 부재로 취급하지 않는다. 현재 직원의 삭제·Role 변경이나 새
binding으로 과거 admission을 다시 쓰지 않는다. 실제 새 효과에는 현재 권한을 다시 검사한다.

Studio admission 인증 뒤 trusted composition이 Flow `BindWorkContext`로 exact Session과 source를
연결한다. 이는 일반 문맥 재사용 기록이며 새 관점을 선택하는 명령이 아니다. Lane/AgentRun 교체는
논리 Session 교체와 다르다. 원 작성자가 isolated Fixer이면 원 Role/output을 유지한다.
Fixer 이름이나 Role만으로 Session을 선택하지 않는다. Review는 독립 직원·격리 Lane과 exact packet을 사용한다.

## WorkRequirement와 계획 조회

Flow WorkRequirement는 Project/Goal/Task/WorkflowRun/WorkUnit, Task Graph/scope의 admission
근거, stage/Role/output, 고정 input binding·payload·digest·sources, 배정, continuation/replaced
execution·checkpoint·remaining work·budget/source 참조를 담은 detached projection이다.
`QueryAdmissionWork`, `PlanWorkSession`, claim 인증 뒤 `QueryWorkRequirement`와
`ReadClaimMaterial`은 같은 업무 근거를 사용한다. 별도 준비 store나 lifecycle writer는 없다.

Preclaim Request에는 execution RunID이 없다. Fingerprint는 control/scope·고정 업무·
입력·배정·continuation·선택 근거의 관측 digest이며 실행권이 아니다. `ExpectedWork`가 달라지면
`ErrWorkRequirementStale`로 재준비하고 새 command ID를 사용한다. Exact receipt replay는 현재
전제 재검사보다 먼저 처리한다. 자원 점유는 fingerprint와 별개이며 dependency·중복 실행·
workspace/ref·미정산 효과의 exact blocker만 `resource_wait`로 남긴다. 숫자형 작업 수 cap은 없다.

현재 API/Role/UI 조회는 Flow의 작은 current WorkflowRun·업무·Session·checkpoint pointer를
사용한다. 과거 실행 원문은 exact source identity로 기존 `source.read`와 paging을 통해 연다.
조회 최적화를 위해 별도 pager·인계 저장소·진행 정본을 만들지 않는다.
`/api/execution/query`의 owner 관측을 원자적 snapshot처럼 표시하지 않으며 어느 projection도 실행권을 발급하지 않는다.

## Session 선택과 새 관점

Studio는 Session·ledger·준비 receipt를, Flow는 현재 선택·selection revision·업무 binding을 소유한다.
두 owner를 하나의 DB transaction으로 묶지 않는다. 선택에는 exact Session·immutable source head·
ContextKey·creation/apply command·이유를 남긴다.

1. 기존 판단·교정 근거에서 교체 이유와 source 업무·후보를 확인한다. 충돌 writer/descendant를
   중단·join하고 최신 dirty/staged/untracked·source head·검증 근거를 Studio가 보존한다.
2. Studio가 stable creation command와 고정 handoff digest로 B를 준비한다. 같은 command는 같은
   Session·receipt를 반환하고 다른 payload는 거부한다. 준비는 모델·Tool·process를 실행하거나 Flow 선택을 바꾸지 않는다.
3. Flow는 receipt replay를 먼저 처리한다. 최초 적용은 current control·exact source/result·
   code/snapshot·writer 종료·expected selection revision·준비 receipt·충돌 자원을 검증한다.
   선택 CAS와 다음 업무 binding·command receipt를 함께 기록한다.
4. 정식 claim/admission이 exact 업무와 선택 revision을 인증한다. Studio가 B와 원 origin을 검증해
   manifest를 봉인한다. 이후 일반 fix는 이 ContextKey에서 선택된 B를 사용한다.

준비 뒤 crash하면 A 선택과 B 준비가 남는다. 선택 commit 뒤 admission 전 crash하면 B를 유지하고
같은 receipt로 재개한다. 경합 loser는 winner를 덮지 못한다. 과거 성공 command replay는 당시
receipt를 반환하며 현재 선택을 되돌리지 않는다. 같은 Session source head 갱신도 selected
Session/revision과 exact current execution을 확인한다. 무조건 purpose 포인터 upsert는 허용하지 않는다.

Stop이 끼면 새 효과를 허용하지 않는다. 다음 명시적 Start는 새 WorkflowRun과 새 준비·선택을 사용한다.
B의 초기 문맥은 목표·결정·제약·현재 코드·완료 업무·unresolved findings·검증 evidence를 사용한다.
이전 원인 추정은 claim/evidence/unverified로 구분하고 원 대화 전체를 자동 복사하지 않는다.
고정 3회 교체 정책이나 새 상주 판단기는 두지 않는다. 기존 교정·Budget Conductor·Maestro 판단은 각 owner 경로를 유지한다.
정산된 stop의 현재 Maestro 판단이 대기하는 동안 기존 명시적 Start 범위는 유지한다.
이때 즉시 runnable 업무가 없는 구간은 권한 종료 사유가 아니다. Stop·취소·scope 교체는
그대로 권한을 종료하거나 교체하며, 과거 source가 현재 업무를 다시 시작할 수는 없다.

## Workspace와 완료 보존

Workspace 승계는 경로 일치가 아니다. Studio WorkSessionWorkspace는 실제 allocation receipt·Git 등록·
base/head·tracked/untracked/dirty 내용·마지막 writer/descendant와 effect 상태를 검증한다.
Flow는 계획의 exact 물리 경로·allocator slot·공유 ref/effect를 예약하고 Studio가 실제 할당한다.
기존 파일·불완전 allocation·누락 predecessor·unknown을 새 workspace로 우회하거나 자동 보정하지 않는다.

Studio PlanScratch/PlanTaskPaths는 경로만 계획하고 AllocateScratch/AllocateTaskPaths는 Flow 예약
검증 뒤 생성한다. Bridge는 디렉터리를 생성하지 않는다. 일반 재개는 현재 설정의 새 부모 경로가
아니라 원 scratch/worktree/receipt slot을 보호한다. `ValidateWorkWorkspace`는 사용 직전 admission·
receipt·실제 Git 등록과 current execution authority를 다시 연다. Task 컨테이너나 repository 전체를 모델 실행 동안 점유하지 않는다.

완료 파일 변경은 Studio가 private checkpoint ref에 Git 객체를 먼저 보존하고 exact commit/tree·
Session/ledger 근거를 Flow에 전달한다. Ref는 Run과 ContextKey로 분리하고 기존 operation resource로
예약하여 sibling snapshot이 서로 덮지 못하게 한다. Private 보존은 branch HEAD/index나 최종 commit
계보를 바꾸지 않는다. 중단 snapshot·dirty/staged/untracked 보존은 업무 완료·rollback 허가가 아니다.
모델 writer에서 finalizer로는 보호 공백 없이 인계하며 원 Git receipt 뒤 DB fault는 기존 operation으로 정산한다.

## 회계와 원 결과 정산

Session·Lane·execution 교체는 누적 usage·allocation·완료 기록·미정산 효과를 초기화하지 않는다.
Studio의 기존 workflow budget account는 accounting identity별 contribution을 이어가며 같은 account를
중복 합산하지 않는다. Unknown/missing usage는 0이 아니다. Flow TokenAllocation/AllocateTokens가
allocation receipt의 유일한 writer이고 Budget Conductor는 advice를 제출한다.
#427에서 제거한 정책 승인·ceiling을 재도입하지 않는다.

늦은 native receipt·response·usage는 원 invocation/operation/accounting 이력에 정산한다.
현재 의무의 exact 원 효과가 완료됐으면 Flow가 source·후보·결과 조건을 인증해 accept-only로
수락할 수 있다. 이는 Stop 해제나 재dispatch가 아니다. 교체된 미수락 제출은 원 evidence로 보존하고
현재 업무 사용에는 별도 owner 수락을 요구한다. 보존 source 연결과 storage activation은
[단일 복구 계약](execution-recovery-contract.md#51-지원-baseline과-원본-소유권)을 따른다.

Review triage는 인증한 근거로 원 작성자의 검증·수정 업무를 자동 배정한다. 사람의 분류 확인을
기다리지 않으며 지적별 처리·제출 coverage는 [Fix assignment](fix-assignment.md)를 따른다.
