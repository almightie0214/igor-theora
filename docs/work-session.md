# 업무 배정과 Studio 세션 승계

실행·복구에서 보존할 원본과 현재 권한의 구분은 [단일 실행·복구 계약](execution-recovery-contract.md)을 따른다.
아래 WorkRequirement/WorkSession은 실행 briefing이 재사용하는 현재 owner 경계이며 별도 준비·checkpoint
정본을 만들지 않는다. 현재 `/api/execution/query`와 정식 Agent invocation context는 이 원본의 bounded reference/digest와 owner별 관측 시각만 조합하며 실행권을 발급하지 않는다. Agent 전달은 exact Lane/AgentRun/NodeRun fence와 evidence-not-instructions 분류를 요구한다. #350의 산출물 확정 인계는 원 workspace 내용·Git identity와 공백 없는 보호를
추가 검증하고, #352는 기존 prerequisite 연속성을 보존해 workflow 지휘만 전환한다. 이 연결 문서의
추가는 해당 후속 구현이나 검증 완료를 의미하지 않는다.

Flow는 `PlanProjectWorkAgents`에서 current Crew revision·digest와 적격 프로필을 읽고,
결정론적 기본값 또는 적격 집합 안의 advisory 결과로 Agent를 선택한다. `ClaimProjectWork`는
같은 work/Crew snapshot을 재검증해 선택과 claim을 원자적으로 기록한다. 기존 배정과 원 작성자
연속성은 다시 선택하지 않으며 Reviewer/구현자의 동일 Task identity 재사용은 거부한다.

Flow가 발급한 `FreshRecovery`는 원본부터 현재 source까지의 Node·Run 목록과 복구 결정을 묶는다.
목록은 평평한 `Sources`이며 중간 fresh 실행이 manifest 이전에 실패해도 원 account와 그
중간 호출 근거를 잃지 않는다. Flow가 각 Node의 실제 Run 집합을 다시 대조한다.
Studio `AdmitFreshWork`는 새 workspace를 사용하면서 원 누적 account를 비공개 admission
seal로 승계한다. 일반 `Admit`은 봉인 없는 recovery를 거절한다. 후속 continuation도 같은
account를 유지한다. 원 workspace·Lane·checkpoint를 재사용하는 `WorkSession`과 이
accounting 승계는 별개이며, 상세 선택 규칙은 [명시적 재실행 계약](execution-recovery-contract.md#task-current-lifecycle과-명시적-start)을 따른다.

Flow.WorkRequirement는 업무 identity, Task/Execution Graph identity·revision·digest,
executor와 stage/Role/output 요구, 원 입력 binding·payload·digest·sources, 기존 배정과
source Run, continuation/replaced Run 순서·checkpoint·remaining work·budget reference를
묶은 detached projection이다. Review/Fix/conflict/prerequisite의 봉인 근거는 원 Node와
입력 자료에 그대로 보존한다. 별도 준비 table이나 lifecycle writer를 만들지 않는다.
`QueryAdmissionWork(Project)`, `PlanWorkSession`, claim 인증 후의
`QueryWorkRequirement(claim)`와 `ReadClaimMaterial`은 같은 builder를 사용한다.
Project 조회는 승인 scope의 dependency-ready 자료를 같은 Flow read에서 구성한다.
이 조회의 후보별 session 소비·조회 최적화는 각각 #306·#255의 후속 범위다.

preclaim Request에는 RunID·epoch·token이 없다. observation은 scope/control/policy와
Node 상태·retry eligibility를 고정하며 fingerprint는 관측 자료의 digest다.
`ProjectClaimCommand.ExpectedWork`로 제출한 준비 근거가 Graph·입력·배정·continuation·
scope·policy 변경으로 달라지면 `ErrWorkRequirementStale`로 재준비하고 새 command ID를
사용한다. exact command receipt replay는 이 재검사보다 먼저 처리한다. 자원 점유는 업무
fingerprint와 별도이며 dependency·중복 Run·mutable workspace/ref·미정산 효과 같은 exact blocker만
`resource_wait`로 남긴다. 숫자형 작업 수와 `capacity_wait`는 admission 조건이 아니다.

신규 admission은 current Crew revision+digest를 한 번 고정한다. Flow는 기존 배정·원 작성자·
Role/output·Reviewer 독립성과 Crew 프로필을 대조해 직원을 선택하고 claim과 함께 기록한다.
Studio는 그 exact identity와 같은 revision의 Role/Tool ceiling을 admission에서 다시 검증한다.
stage→Role/output 요구와 직원 선택·배정은 Flow, Role/Tool ceiling과 프로필 명부는 Crew,
실제 native schema와 process capability 교집합은 Studio.WorkToolNames가 소유한다. Bridge에 Tool whitelist를
두지 않는다. 봉인된 conflict/prerequisite 분석은 입력 evidence만 소비하므로 Studio가
filesystem/process Tool을 노출하지 않는다. Project stage 구성은 직원 선택을 미리 실행하지 않으며 Input/Prepare/Publish는
모델 직원이 필요 없다. Gate는 모델 admission 없이 실제 실행 시 process principal과
현재 위임·권한을 검사한다.

same-Run은 현재 Flow claim 인증 뒤 Studio.NodeRunManifest와 원 Crew bytes/digest를
먼저 복원한다. 원 직원의 현재 삭제·Role 변경이나 잘못된 새 binding은 원 admission을
바꾸지 않는다. 현재 claim epoch/token은 실행권이며 원 manifest·Lane·workspace·budget에
덮어쓰지 않는다. 새 Run continuation도 Flow lineage와 Studio.WorkSession의 원 snapshot을
우선한다. 실제 admission 부재인 `sql.ErrNoRows`만 신규 준비로 이어질 수 있으며 retained
manifest의 decode·identity·Lane·Crew 손상은 충돌로 거절한다. Crew의 retained revision
조회 실패도 admission 부재로 취급하지 않는다.

prerequisite/conflict **신규 적용**은 원 manifest/Crew로 작성자 identity를 복원한 뒤
현재 같은 직원의 Role·Tool ceiling, Studio 정산·workspace·budget과 현재 위임을 검사한다.
exact command receipt replay에는 현재 직원 재선택을 요구하지 않는다. Tool 임시 grant의
철회·만료와 process 권한은 기존 Studio/Crew 실제 사용 경계에서 계속 검사한다.

Studio.WorkSession은 Flow가 제공한 원 업무·이전 Run/수정 lineage로 exact manifest와
정산 근거를 읽는다. admission되지 않은 replacement는 건너뛰되 실행 중·unknown effect는
건너뛰지 않는다. Studio.WorkSessionWorkspace는 이전 실제 allocation과 Git 등록을 검증한다.
Flow.PlanWorkSession은 claim 전에 현재 Node 입력과 승계 lineage를 읽기 projection으로
제공한다. 이 단계의 Request에는 RunID/token이 없으며 Studio의 WorkSession과 연결해
이전 실제 경로를 자원 예약에 포함한다. 계획은 실행권이 아니며 claim과 사용 시 다시 검증한다.

Studio.PlanScratch는 root/identity에서 정확한 경로를 계획하고 AllocateScratch는 Flow의
예약 검증 callback 뒤에만 생성한다. 실제 생성은 Studio 책임이며 Bridge가 디렉터리를
생성하지 않는다. Studio.PlanTaskPaths는 동일 host roots 아래 Project/Goal/Task별 독립
컨테이너를 계획한다. Flow가 예약한 뒤 AllocateTaskPaths가 생성하고 실제 Git worktree는
그 아래 Run별 receipt로 관리한다. 기존 파일·불완전 할당은 삭제하거나 자동 보정하지 않는다.
공유 Git target과 mutable workspace는 Flow의 exact resource 예약으로 실행 구간을 보호하고,
process/Tool/Git 효과의 intent·결과·unknown 증거는 Studio가 원 operation identity로 보존한다.
모델 실행 동안에는 형제 Task의 컨테이너나 repository 전체를 점유하지 않는다.

일반 리뷰 지적 수정은 원 작성자의 Crew·Lane·workspace·누적 budget을 유지한다.
Common conflict Investigation의 Fix action은 deterministic triage producer가 만든 봉인된 `fix_assignment`로
같은 세션 계획 경계를 사용한다. 신규 독립 Fixer는 원 작성자의 private 세션을 선택하지 않으며, 이후
동일 Fix 재개는 자신의 세션을 유지한다.
같은 Review의 retry는 동일 Reviewer·exact candidate packet을 유지한다.
원 작성자 수정의 Role은 `RoleSourceRun`의 Flow 배정에서 읽는다. 원 작성자가 이전
isolated Fixer인 경우에도 그 Fixer의 Role·output 계약을 유지하며 Implementer로 바꾸지
않는다. Flow-only source에 직원 배정이 없으면 source reference를 유지하고 Studio의
exact 복원을 요구한다. 이 상태를 새 직원 선택의 Role로 간주하지 않는다.
Studio 감독이 실제 문맥 복구를 요구하고 Flow가 ledger를 검증한 continuation에서만
새 Lane을 만들며 직원·Role·Skill·코드·소비·실패/교정 근거를 유지한다.

검증은 WorkAgent의 reopen·claim transfer·독립 Reviewer fence, Studio WorkSession의
동일 Lane/감독 복구 Lane·checkpoint·누적 소비·unknown effect 거부, Reviewer exact packet
continuation, 일반 등록 및 여러 review/fix round를 포함한다. #248의 정식 Maestro 개발
세션 연결과 #249의 일반 Task 감독 binding은 별도 제품 연결 범위다.

Review triage는 Flow가 근거를 인증해 원 작성자의 검증·수정 업무로 자동 배정한다. 사람의 분류 확인을 기다리지 않는다. 지적별 처리 근거와 제출 coverage는 [Fix assignment](fix-assignment.md)의 현행 계약을 따른다.
