# M6 — B5 병렬 개발 실행과 검토할 integration candidate

> 선행 M10·M5/B4의 [coordinator 마감](../handoff/M10-T13-REVIEW.md)을 확인했다. 개별 진행·완료는 GitHub Task Issue와 [실행 큐](../handoff/TASKS.md)를 따른다. 기존 승인에 따라 추가 마감 재승인 없이 진행한다.
>
> 실행 기준: [공통 Task 계약](B3-B7-IMPLEMENTATION-PLAN.md). 모든 Task를 `{solo}`로 수행한다. 기존 T01–T16의 ID는 유지하고 연결부 리뷰 T17·T18·T19를 각각 T05·T08·T14 뒤에 실행한다. 실제 순서는 [Task 큐](../handoff/TASKS.md)가 정본이다.

인증·provider 전환은 [M5 자체 OAuth 보완안](M5-STUDIO-OAUTH-REMEDIATION.md)과 [T26–T39 실행 계약](M5-STUDIO-OAUTH-TASKS.md)을 따른다. 계정 연결·갱신, Theora 공통 요청·응답·Tool 계약과 초기 Codex(OpenAI) adapter/예산 경계가 검증되기 전에는 기존 API key fixture만으로 M6 선행 조건을 충족했다고 판단하지 않는다. 다른 provider의 실제 활성화는 사용자 선택에 따라 후속 작업이며 서로 다른 wire fixture의 공통 계약 검증과 구분한다. 이 문서 수정은 M6 실행 시작이나 보완 구현 완료를 뜻하지 않는다.

## 목표와 완료 경계

독립 Task를 실제 병렬 구현하고 최신 target head와 합친 immutable candidate를 구조 검사·독립 Review/Fix하여 publish 전 대기 상태로 보존한다.

실제 target ref 게시와 Task completion은 M7이다. Conflict는 source-linked park까지이며 Maestro 복구는 M7에서 연결한다. B2의 정적 DAG/AND 계약, budget·replay safety는 유지한다. Staffing/일반 Graph redesign은 제외한다.

각 Task는 아래 자신의 완료 조건으로 검증한다. 마지막 Task는 앞선 산출물의 통합 evidence와 다음 milestone handoff를 제공한다. 구현 후 독립 마감 전까지 milestone 전체 완료로 표시하지 않는다.

## 중간 리뷰와 마감 리뷰

2026-09-08 사용자 지시에 따라 T17·T18·T19는 해당 구간의 연결부를 독립 검토하고 발견한 지적사항을 해결한 뒤 후속 구현을 허용하는 필수 Task다. 개별 구현 Task의 독립 review·구조 gate·exact tree·non-force 통합·target-ref 확인은 그대로 유지한다. 리뷰어는 구현자와 독립된 세션으로 배정하며 자기 리뷰를 독립 PASS로 기록하지 않는다.

- 리뷰 입력은 해당 구간의 exact base/head/tree, 선행 public 계약, 변경 경로, focused 검증과 기존 review 근거다. 앞선 전체 코드·대화·로그를 매번 반복 제출하지 않는다. 이전 코드라도 이번 변경이 영향을 준 경계는 검토한다.
- Finding은 source에서 독립적으로 확인하고 구현자 또는 별도 Fixer가 수정한다. 수정 delta와 영향받은 연결부를 재검토하고 필요한 회귀·fresh 구조 gate를 통과해야 해당 리뷰 Task가 완료된다. 지적사항 목록만 남기고 다음 구간으로 넘어가지 않는다. 큰 수정은 미완료 범위를 새 보완 Task로 분리하고 다음 구간 앞에 배치하며 해결 전 리뷰 Task를 완료 처리하지 않는다.
- T17 이후 T06, T18 이후 T09, T19 이후 T15가 진행된다. 모든 중간 리뷰와 수정은 `{solo}`이며 공용 큐·통합은 조율자/AR의 기존 소유권을 따른다.
- T16 및 coordinator의 마일스톤 마감 리뷰는 전체 실행 흐름, 구간 사이 연결, 누락된 수용 조건, crash/reopen·동시성, M7 인계 경계와 중간 finding의 해소·후속 회귀 여부에 집중한다. 중간 리뷰의 exact source 근거를 재사용하고 전체 구현을 처음부터 다시 리뷰하는 것을 기본으로 요구하지 않는다. 근거가 없거나 후속 변경으로 무효화된 경계는 다시 검토한다.
- AR 오류의 이벤트 전달·진단·Codex 외주·재개는 [현재 조율 계약](../handoff/COORDINATION.md)을 따른다. 이 운영 연결은 M6 제품 기능의 일부가 아니다.

## 설계 정본

- [graph-execution.md#b5-expansion과-완료-판정](../graph-execution.md#b5-expansion과-완료-판정)
- [graph-execution.md#b5-후보-준비와-최종-리뷰](../graph-execution.md#b5-후보-준비와-최종-리뷰)
- [graph-execution.md#task-graph-병렬성](../graph-execution.md#task-graph-병렬성)
- [agents-and-runtime.md#독립-reviewer](../agents-and-runtime.md#독립-reviewer)
- [provider-accounts-and-rotation.md#8-적용-시점과-acceptance](../provider-accounts-and-rotation.md#8-적용-시점과-acceptance)

## Task별 완료 경계

### M6-T01

**개발 template의 outcome과 completion 계약**

- 담당: Flow.
- 선행: [M10-T13의 최종 통합 리뷰·마감 인계](M10-PR133-REVIEW-REMEDIATION.md#m10-t13) 이후 M5-T39 및 coordinator의 M5/B4 독립 마감. [현재 조율 계약](../handoff/COORDINATION.md)에 따라 review/gate/tree/non-force/target-ref admission을 유지하며, 이미 승인된 후속 진행에 추가 사용자 마감 재승인을 요구하지 않는다.
- 먼저 읽기: [정본 절](../graph-execution.md#초기-개발-template)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Implement/Prepare/Gate/Review/Fix/Publish의 현재 단일 input/output 계약·typed outcome·completion leaf를 정의하고 publish 미연결 상태를 park한다.
- 완료 조건: Review pass·changes_requested·gate violation·conflict가 Task 성공을 만들지 않는다. AND/skip 의미를 바꾸거나 fake Publish success를 쓰지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M6-T02

**Task별 worktree 할당과 재열람**

- 담당: Studio.
- 선행: M6-T01.
- 먼저 읽기: [정본 절](../graph-execution.md#통합-순서와-worktree)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Task/Run lineage에 묶인 branch/worktree를 할당하고 exact path·base·ownership receipt를 보존한다. Workspace lease는 Flow 경계를 사용한다.
- 완료 조건: 두 Task의 같은 source path 수정이 실제로 격리된다. Reopen은 소유한 worktree만 재사용하고 다른 사용자의 worktree를 덮어쓰거나 삭제하지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M6-T03

**Immutable 구현 Artifact와 Git object 보존**

- 담당: Studio.
- 선행: M6-T02.
- 먼저 읽기: [정본 절](../graph-execution.md#b5-후보-준비와-최종-리뷰)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: 구현 결과 commit C/tree/base/provenance와 content-addressed output을 capture하고 Flow Artifact reference로 전달한다. 필요한 object를 수명에 맞게 보존한다.
- 완료 조건: Dirty/untracked 변경 누락을 검출하고 저장 후 수정이 기존 C를 바꾸지 않는다. Restart/GC 뒤에도 exact object를 읽을 수 있으며 Flow table에 쓰지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M6-T04

**물리 workspace와 공유 effect lease**

- 담당: Flow.
- 선행: M6-T03.
- 먼저 읽기: [정본 절](../graph-execution.md#task-graph-병렬성)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Execution claim에서 실제 write/effect resource scope를 검사한다. 독립 worktree의 source overlap과 공유 DB/ref/physical path 경쟁을 구분한다.
- 완료 조건: 같은 물리 resource는 중복 claim되지 않는다. 별도 worktree의 같은 파일명은 허용하고 일시 resource 대기를 영구 dependency Edge로 저장하지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M6-T05

**복수 Implement NodeRun의 실제 dispatch**

- 담당: Flow.
- 선행: M6-T04.
- 먼저 읽기: [정본 절](../graph-execution.md#task-graph-병렬성)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Ready 순서·명시 concurrency·capacity로 복수 request를 Studio에 dispatch하고 Run별 cancel/result를 정산한다.
- 완료 조건: 실제 실행 구간이 두 개 이상 겹친다. Sibling failure/park가 다른 Run을 종료하지 않고 workspace/context/receipt가 섞이지 않는다. Provider slot은 Studio route 예약을 별도로 거친다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M6-T06

**Review round expansion의 순수 계획**

- 담당: Flow.
- 선행: M6-T17(T01–T05 연결부 리뷰와 지적 수정 완료).
- 먼저 읽기: [정본 절](../graph-execution.md#b5-expansion과-완료-판정)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Source result·template revision으로 다음 Fix/Prepare/Gate/Review와 completion 교체 계획을 순수하게 계산한다.
- 완료 조건: 같은 source identity/result digest는 같은 expansion이다. Cycle/잘못된 output/round exhaustion을 판정하고 running/unknown-effect branch 대체를 거부한다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M6-T07

**결과와 expansion의 단일 transaction**

- 담당: Flow.
- 선행: M6-T06.
- 먼저 읽기: [정본 절](../graph-execution.md#b5-expansion과-완료-판정)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: T06 계획을 result/Artifact·새 revision·completion·ready/skip·event/receipt와 같은 Flow transaction에 반영한다.
- 완료 조건: Commit 전후 crash와 재전송에서 중복 round·부분 성공·다음 Task 조기 claim이 없다. Invalid expansion은 전부 rollback한다. 외부 effect는 transaction 밖에서 실행한다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M6-T08

**Sibling revision 충돌과 in-flight 결과 수락**

- 담당: Flow.
- 선행: M6-T07.
- 먼저 읽기: [정본 절](../graph-execution.md#b5-expansion과-완료-판정)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: 동시 expansion CAS 충돌 시 최신 snapshot에서 계획만 재계산하고 기존 Run의 fixed input/binding lineage를 검증한다.
- 완료 조건: 독립 sibling expansion 때문에 유효 result를 버리거나 Agent/Tool을 재실행하지 않는다. 실제 input/권한이 달라진 binding은 revoke·effect 정산 없이 수락하지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M6-T09

**Clean 3-way integration 후보 준비**

- 담당: Studio.
- 선행: M6-T18(T06–T08 연결부 리뷰와 지적 수정 완료).
- 먼저 읽기: [정본 절](../graph-execution.md#b5-후보-준비와-최종-리뷰)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Git merge semantics로 H/C/merge-base/strategy revision에 묶인 M을 별도 candidate workspace에서 만든다.
- 완료 조건: Diverged merge·rename·FF·no-op의 commit/tree/provenance를 검증한다. Published ref를 움직이지 않고 임의 파일 overwrite로 merge를 흉내 내지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M6-T10

**Prepare conflict와 operational failure evidence**

- 담당: Studio.
- 선행: M6-T09.
- 먼저 읽기: [정본 절](../graph-execution.md#conflict와-maestro)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: 실제 merge conflict의 경로·원본·head/commit·effect evidence를 보존해 Flow의 integration_conflict park로 반환한다.
- 완료 조건: Conflict를 valid candidate로 제출하지 않는다. Git 실행 실패와 conflict를 구분하고 정산되지 않은 작업 공간/effect는 재사용하지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M6-T11

**Exact candidate의 structural gate executor**

- 담당: Studio.
- 선행: M6-T10.
- 먼저 읽기: [정본 절](../code-structure-policy.md#9-기계적-gate)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: M의 tree에서 task tmp로 checker를 새로 build하고 성공한 binary만 direct-run한다. Canonical stdout·stderr·exit와 tree binding을 보존한다.
- 완료 조건: Hard violation과 operational failure를 구분하고 soft report를 Review input에 포함한다. 이전 binary fallback과 candidate 변경을 거부하며 승인 execution profile 안에서 실행한다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M6-T12

**독립 Reviewer의 입력과 Lane 구성**

- 담당: Studio / Crew 소비.
- 선행: M6-T11.
- 먼저 읽기: [정본 절](../agents-and-runtime.md#독립-reviewer)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Task 명세·C provenance·H 대비 M diff·필요 source·exact gate report만으로 Reviewer packet과 별도 Room/Lane을 만든다.
- 완료 조건: Implementer/resolver private Lane을 전달하지 않는다. Reviewer의 source write를 권한 정책으로 막고 scratch와 candidate를 구분한다. 실행 프로필의 실제 보장 범위를 표시한다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M6-T13

**Structured verdict와 finding 수락**

- 담당: Flow.
- 선행: M6-T12.
- 먼저 읽기: [정본 절](../agents-and-runtime.md#독립-reviewer)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Reviewer structured output을 검증하고 candidate/tree/head/gate reference와 verdict/findings를 atomic result로 수락한다.
- 완료 조건: Malformed verdict·다른 candidate의 pass·hard violation이 있는 pass를 거부한다. Review 실행 성공과 개발 Task 완료를 구분하며 봉인 결과를 덮어쓰지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M6-T14

**원 Implementer/독립 Fixer 배정과 새 review round**

- 담당: Flow template / Studio 소비.
- 선행: M6-T13.
- 먼저 읽기: [정본 절](../agents-and-runtime.md#fix-경로)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: 확인된 finding의 수정 배정을 original_implementer_resume 또는 isolated_fixer로 고정한다. 전자는 기존 Implementer Lane/checkpoint에 새 Run·manifest를 연결하고 후자는 격리된 Fixer Lane을 만든다. 두 경로 모두 새 C→Prepare/Gate/Review로 전개한다.
- 완료 조건: 국소 finding은 원 Implementer 경로, 구조 finding은 독립 Fixer 경로로 검증한다. Terminal Run을 reopening하지 않고 Crew authority·과거 소비/미정산 usage를 보존한다. Reviewer는 수정하지 않으며 명시 round exhaustion은 checkpoint와 finding을 가진 park다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M6-T15

**병렬 계정 경쟁과 failover 검증**

- 담당: Flow / Studio 검증.
- 선행: M6-T19(T09–T14 연결부 리뷰와 지적 수정 완료).
- 먼저 읽기: [정본 절](../provider-accounts-and-rotation.md#8-적용-시점과-acceptance)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: 마지막 slot·공유 group·다른 Project alias·사용 중 account failover·cooldown·auth·응답 유실의 동시 fixture를 연결한다.
- 완료 조건: 같은 reservation/late result가 이중 dispatch/release를 만들지 않는다. 원격 종료 후 local Tool 대기에는 provider slot이 반환되고 unknown effect는 유지된다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M6-T16

**병렬 후보·Review/Fix 통합 인계**

- 담당: Flow / Studio 검증.
- 선행: M6-T15.
- 먼저 읽기: [정본 절](../bootstrap-roadmap.md#b5--parallel-developer-execution-loop와-candidate-준비)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: 독립 A/B의 실제 실행 중첩, candidate/gate/review, Fix 재준비·crash/reopen을 연결해 M7용 reviewed-candidate handoff를 만든다.
- 완료 조건: C/H/M과 report/verdict identity가 맞고 publish 전에는 Task/후속이 완료·claim되지 않는다. Conflict/park sibling의 격리와 구조 gate를 확인한다.
- 마감 검토: T17·T18·T19의 exact review/수정 근거와 T15 결과를 재사용해 전체 흐름·구간 간 연결·누락·후속 회귀·M7 경계를 독립 검토한다. 발견된 지적은 수정·재검증한 뒤 인계하며 M7 자동 진입 전에 coordinator가 M6 마감을 확인한다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M6-T17

**실행 격리 연결부 리뷰와 지적 수정**

- 담당: 독립 Reviewer / Flow·Studio의 해당 구현 owner.
- 선행: M6-T05. 실행 위치는 T05 뒤·T06 앞이다.
- 먼저 읽기: 이 문서의 중간 리뷰 계약, T01–T05와 실제 public boundary, [Task Graph 병렬성](../graph-execution.md#task-graph-병렬성).
- 산출물: template outcome·worktree ownership/reopen·immutable Artifact/object 보존·물리 resource lease·복수 dispatch/cancel/result의 연결부에 대한 exact source 리뷰와 확인된 finding 수정.
- 완료 조건: 별도 worktree의 같은 파일 수정 허용, 공유 물리 자원 경쟁 차단, Run별 취소/결과 격리와 미정산 effect 보존을 검증한다. 지적사항을 해결하고 수정 delta·영향 경계의 독립 재검토 및 merge admission을 마쳐야 T06을 진행한다.
- 인계: GitHub Issue에 진행/완료를, PR에 검토·수정·검증·exact tree·통합 근거를 한 번 기록하고 서로 연결한다. 큐 체크만 최소 projection으로 반영한다.

### M6-T18

**결과 정산과 Graph 확장 연결부 리뷰 및 지적 수정**

- 담당: 독립 Reviewer / Flow.
- 선행: M6-T08 및 M6-T17. 실행 위치는 T08 뒤·T09 앞이다.
- 먼저 읽기: 이 문서의 중간 리뷰 계약, T06–T08와 T17에서 검증한 선행 계약, [B5 expansion과 완료 판정](../graph-execution.md#b5-expansion과-완료-판정).
- 산출물: 순수 expansion 계획·result/Artifact/Graph/completion의 단일 transaction·sibling CAS 충돌·in-flight binding lineage에 대한 exact source 리뷰와 확인된 finding 수정.
- 완료 조건: crash/reopen·동시 expansion·중복/지연 결과에서 부분 반영·중복 round·불필요한 Agent/Tool 재실행·후속 조기 claim이 없고 권한 변경/unknown-effect 경계가 유지된다. 수정 delta·영향 경계의 독립 재검토 및 merge admission을 마쳐야 T09를 진행한다.
- 인계: GitHub Issue와 PR에 기존 T17 근거, 이번 검토·수정·검증·통합 근거를 연결한다. 앞 구간의 전체 리뷰를 반복하지 않는다.

### M6-T19

**통합 후보·Review/Fix 연결부 리뷰와 지적 수정**

- 담당: 독립 Reviewer / Flow·Studio의 해당 구현 owner.
- 선행: M6-T14 및 M6-T18. 실행 위치는 T14 뒤·T15 앞이다.
- 먼저 읽기: 이 문서의 중간 리뷰 계약, T09–T14와 T18에서 검증한 결과/expansion 계약, [B5 후보 준비와 최종 리뷰](../graph-execution.md#b5-후보-준비와-최종-리뷰).
- 산출물: C/H/M lineage·실제 Git merge/conflict·fresh gate report·독립 Reviewer authority·verdict 수락·두 Fix 배정과 새 review round의 연결부에 대한 exact source 리뷰와 확인된 finding 수정.
- 완료 조건: 검사·리뷰한 exact candidate가 일치하고 stale/다른 candidate의 pass와 gate violation pass를 거부한다. 수정 후 새 후보/검토, Lane·권한·usage/effect 보존, conflict/operational failure 구분과 publish 전 미완료 경계를 검증한다. 수정 delta·영향 경계의 독립 재검토 및 merge admission을 마쳐야 T15를 진행한다.
- 인계: GitHub Issue와 PR에 T17/T18 근거와 이번 검토·수정·검증·통합 근거를 연결해 T16의 전체 흐름·누락 검토 입력으로 제공한다.
