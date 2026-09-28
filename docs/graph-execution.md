# Graph 실행 모델

> 상태: 초기 architecture authority

Flow 안의 workflow 정의·해석과 kernel의 검증·수락 책임, 공통 실패 의미와 보존 전환은
[단일 실행·복구 계약](execution-recovery-contract.md)이 정한다. 정상 workflow는 Flow의 단일
stage/Role/입출력/outcome 정의와 typed 결과·Graph 변경 계획을 사용하며 Bridge는 executor composition만 맡는다.
비모델 산출물 확정은 #350, prerequisite/conflict 지휘 전환은 #352/#353의 구현 범위다.
아래 Graph history의 revision은 보존할 업무 이력이며 내부 V1/V2 실행기나 호환 분기를 뜻하지 않는다.

Flow는 Igor Theora의 실행 정본이다. Graph는 단순한 시각화나 dependency metadata가 아니라 다음 질문에 직접 답해야 한다.

```text
무엇이 실행 가능한가?
왜 이 작업이 막혀 있는가?
어디까지 성공했는가?
어느 실행에서 실패했는가?
무엇을 그대로 재사용할 수 있는가?
어느 지점부터 다시 시작해야 하는가?
```

사용자 화면의 상태 이름·중단 이유·복구 안내는 [Task 상태 표시 계약](decisions/task-status-presentation.md)을 따른다. 내부 `parked`는 사용자 일시정지와 같지 않다.

## 두 수준의 Graph

### Task Graph

Goal을 이루기 위해 무엇을 해야 하는지 표현한다.

```text
Goal
├─ Task A
├─ Task B
└─ Task C

A ──→ B
A ──→ C
B ──→ D
C ──→ D
```

Task에는 목표, 완료 조건, dependency, 예상 write/resource set, priority와 template reference가 있다. Task Graph는 versioned이며 과거 revision을 덮어쓰지 않는다.

### Execution Graph

Task가 실제로 어떻게 수행됐는지 표현한다.

```text
Implement
→ Prepare Integration
→ Structural Gate
→ Review
├─ pass → Publish Integration
└─ changes_requested → Fix → Prepare / Gate / Review #2
```

Task Graph의 하나의 Task는 실행 시 execution subgraph로 확장된다. 구현·리뷰·수정·통합을 Workflow code에 하드코딩하기보다 versioned template에서 생성할 수 있게 한다.

## Node

Node는 다음 중 하나 이상을 만족하는 의미적 작업 단위다.

- 독립적인 성공·실패 상태가 필요하다.
- 독립적으로 retry 또는 resume해야 한다.
- 별도 Agent Role이나 Tool authority가 필요하다.
- 다른 Node가 소비할 Artifact를 만든다.
- process restart를 넘어 진행 상태가 살아야 한다.
- UI에서 별도 진행 단위로 보여야 한다.

초기 Node 종류:

```text
Agent
Review
Integration
Decision
Human Input
Graph Revision
External Action
```

다음은 기본적으로 Node가 아니다.

```text
Model Invocation 한 번
ToolCall 한 번
로그 한 줄
Git 명령 한 번
Agent의 일반 대화 turn
```

이들은 실행 출처에 따라 NodeRun 또는 Room 요청 내부의 event와 receipt다. NodeRun 없는 Room 대화를 위해 placeholder Node를 만들지 않는다.

## Edge

Edge는 제한된 typed relation만 사용한다.

| 종류 | 의미 |
| --- | --- |
| `requires_success` | source Node가 성공해야 target이 ready가 된다. |
| `requires_terminal` | source의 성공 여부와 관계없이 terminal이어야 한다. |
| `on_outcome` | source가 특정 outcome을 냈을 때만 target 경로가 열린다. |
| `consumes` | source output Artifact를 target input port로 전달한다. |
| `orders_after` | data dependency는 없지만 실행 순서를 제한한다. |

임의 script expression을 Edge condition으로 허용하지 않는다. 새 condition은 typed semantics와 deterministic evaluation이 필요할 때만 추가한다.

Artifact Edge는 source output type과 target input type이 맞아야 한다.

```text
PrepareIntegration.candidate: git-tree
→ Review.candidate: git-tree
```

B2의 첫 구현은 [M3 상세 명세](design/M3-B2-FLOW-GRAPH-KERNEL.md)에 따라 incoming edge를 AND로 평가한다. 미선택 outcome 경로는 skipped로 전파하고, branch별 completion leaf로 Task 완료를 판정한다. `orders_after`는 source terminal 이후 순서를 보장하며 성공이나 Artifact 전달을 요구하지 않는다. OR join과 실행 중 Graph 변경은 아직 지원하지 않으며 후속 milestone에서 명시적으로 확장한다.

## NodeRun

Node는 논리적 작업이고 NodeRun은 실제 한 번의 수행이다.

```text
Implement Node
├─ Run 1: provider crash
├─ Run 2: 같은 Agent Lane resume, overload
└─ Run 3: 새 model route, success
```

하나의 NodeRun 실패가 곧 Node 또는 Task 실패는 아니다. 위 예시는 Flow가 별도 Run continuation을
승인한 경우이며, provider 장애·route 변경마다 새 NodeRun을 만든다는 규칙이 아니다.
현재 same-Run 재개는 [공통 실행 재개](execution-resume.md)를 따른다.

```text
NodeRun failure
- 물리 실행 한 번이 실패했다.

Node failure
- retry/resume policy가 소진됐거나 의미적으로 수행 불가능하다.

Task failure
- Task completion으로 가는 실행 경로가 더 이상 없다.

Goal failure
- Goal Graph가 더 이상 만족 가능한 경로를 갖지 않는다.
```

작은 provider 장애가 상위 lifecycle 전체를 즉시 terminalize하지 않는다.

선택한 미완료 Task의 실행 의도는 개별 Run·investigation 실패 뒤에도 유지된다.
Flow는 [Task 완료 의도](execution-recovery-contract.md#task-완료-의도와-단일-start)에 따라
검증된 continuation 또는 같은 Task의 fresh 개발 경로를 설치한다. 이전 Graph의 실패가
새 projection에서 정확히 대체된 작업의 완료를 막지는 않지만, 무관한 실패 선행 조건을
무시하지 않는다. 현재 Graph의 내부 실패 상태와 Task 완료 의도의 포기를 구분한다.

## Artifact

NodeRun output은 mutable workspace의 “현재 상태”가 아니라 immutable Artifact로 고정한다.

초기 Artifact 예:

```text
Goal Draft
Task Graph Draft
Decision
Git Tree
Git Diff
Implementation Report
Review Findings
Review Verdict
Graph Patch
Merged Commit
Improvement Proposal
```

Artifact에는 stable identity, content digest, producer NodeRun, source lineage와 visibility가 있어야 한다. 큰 payload는 content-addressed blob으로 외부화할 수 있다. Publish 전 Room draft의 producer와 Flow Artifact의 경계는 [Bridge와 Goal 작성](bridge-and-goal-authoring.md)의 공유 Artifact 절을 따른다.

## Ready Frontier

Node가 ready가 되려면 최소한 다음을 만족해야 한다.

```text
incoming Edge 조건 만족
필수 input Artifact 존재
Graph revision이 current
Node가 canceled/superseded/terminal이 아님
resource와 concurrency slot 사용 가능
사용자 또는 Maestro가 pause하지 않음
```

Ready 상태를 여러 subsystem이 각각 authoritative하게 저장하지 않는다. current Graph와 resource truth에서 계산하고, 실제 claim decision만 durable하게 기록한다.

Claim은 NodeRun identity, runtime epoch와 token에 묶이며 result 정산에서도 검증한다. Lease 만료는 외부 effect 종료를 증명하지 않는다. Replay safety가 불명확하면 자동 재실행하지 않고 park하며, 늦게 도착한 과거 Run 결과가 현재 Node와 Artifact를 변경하지 못하게 한다. B2의 정적 Graph state와 완료·복구 규칙은 [M3 §6–11](design/M3-B2-FLOW-GRAPH-KERNEL.md)에 정의한다.

## Retry와 resume

Flow는 Node policy와 Studio가 반환한 normalized execution result를 이용해 다음 행동을 결정한다.

```text
same Agent Lane / continuation resume
same Node / new Model Invocation
same Node / fresh Agent Lane
same Node / workspace retained
same Node / workspace rebuilt from input Artifact
Node failure
Incident escalation
```

위 선택지가 일반 retry의 직원·세션·workspace 초기화를 허용하지는 않는다. 현재 원 업무의 승계와
명시적인 예외 배정은 [WorkSession](work-session.md)을 따르며 원본·누적 소비·unknown 효과를 유지한다.

Studio는 provider-specific error를 다음과 같은 stable class로 정규화한다.

```text
success
declared_error
parked
overload
usage_limit
provider_crash
session_degraded
truncated
effect_unknown
capability_unavailable
```

Flow의 retry decision은 spawn, model call과 Git mutation이 없는 deterministic policy로 둔다. 동일한 evidence와 policy revision은 동일한 action을 만든다.

B4에서 안전한 context를 구성하지 못한 경우에는 `parked(reason=context_capacity_exceeded)`로 연결한다. 동일한 oversized envelope를 일반 provider retry로 반복하지 않으며, 새 Context View나 허용된 route 변경과 effect safety가 확인되어야 재개할 수 있다. 이는 B2에 provider-specific 판정이나 새 executor를 추가하는 요구가 아니다.

## 실패 지점에서 재시작

프로그램이 중단된 경우 전체 Graph를 다시 시작하지 않는다. 현재 계약은
[공통 실행 재개](execution-resume.md)와 [업무 세션 승계](work-session.md)를 따른다.

```text
1. 원 NodeRun·고정 입력·admission·checkpoint와 실제 효과 원본을 확인한다.
2. 이미 성공한 Node와 Artifact는 그대로 둔다.
3. Flow가 현재 scope·자원·claim을 인증하고 만료된 실행권만 교체한다.
4. 기존 loop는 같은 AgentRun/Lane에서 다음 미완료 경계를 이어간다.
5. 별도 Run이 필요한 continuation만 Flow 정책과 원 lineage 검증 뒤 생성한다.
6. downstream Node는 기존 Edge와 실제 accepted 결과에 따라 대기·진행한다.
```

예:

```text
Implement = succeeded
Review #1 = changes_requested
Fix #1 / Run 1 = 미완료 checkpoint 보존
Prepare / Gate #2 = pending
Review #2 = pending
Publish Integration = pending

restart 후 현재 claim과 효과 확인
→ Fix #1 / Run 1의 남은 작업부터 재개
→ 실제 unknown 효과는 보호·조사, 승인된 별도 continuation만 새 Run
```

operational 복원·commit/capture 재시도 자체로 새 semantic Review/Fix round를 만들지 않는다.
실제 추가 소비는 원 budget에 남기며, 효과 정산·재시도 가능·업무 성공을 구별한다.

## Loop 표현

Execution Graph에는 실제 cycle을 만들지 않는다. 반복은 매 라운드 새 Node로 펼쳐 DAG를 유지한다.

```text
Review #1
→ Fix #1
→ Prepare / Gate #2
→ Review #2
→ Fix #2
→ Prepare / Gate #3
→ Review #3
```

이렇게 해야 review round, finding lineage, retry limit와 실패 지점을 명확하게 볼 수 있다. 같은 review result로 동일한 expansion이 중복 생성되지 않도록 execution Graph identity, source Node와 accepted result digest를 idempotency identity로 사용한다. 사용하는 template revision도 고정한다.

### B5 expansion과 완료 판정

B2의 정적 DAG에서는 Review가 `changes_requested`를 정상 반환한 것도 Node 실행 성공이다. B5에서는 Review finding, structural violation, merge conflict와 B6 publish의 `head_changed`에 따른 후속 경로가 아직 없다는 이유로 Task를 성공 또는 실패로 조기 정산하면 안 된다.

B5의 versioned 개발 template은 다음을 **하나의 Flow transaction**으로 commit한다.

```text
current revision / accepted result / expansion identity 검증
→ source 결과와 findings / conflict / head-change evidence 정산
→ 필요한 Prepare / Gate / Review / Fix / branch completion Node·Edge 추가
→ 새 immutable Graph revision과 completion contract 게시
→ skip / Task·Goal completion / Ready Frontier 판정 반영
→ event / command·result·expansion receipt commit
```

- Expansion 계획은 순수하게 계산하고 transaction 안에서 expected revision과 입력을 재검증한다. 외부 model/Tool/Git 실행을 transaction 안에 넣지 않는다.
- Reader와 scheduler는 변경 전 snapshot 또는 확장·정산이 모두 끝난 snapshot만 본다. Review 결과만 먼저 성공으로 공개하고 나중에 확장하는 두 단계 처리는 B5의 기본 계약이 아니다.
- 새 revision에서도 과거 NodeRun의 실행 revision, accepted result와 terminal history는 덮어쓰지 않는다. 현재 topology/completion projection만 새 revision을 따른다.
- 병렬 sibling Task의 expansion만으로 이미 실행 중인 다른 NodeRun을 stale로 만들지 않는다. Flow는 그 Run의 claim revision, fixed input/policy와 Node binding이 현재 revision lineage에서도 유효한지 검증하고 결과를 수락한다. 실행 중인 Node의 정의·input·권한을 바꾸는 patch는 정당한 revoke/effect 정산 없이 적용하지 않는다. Revision CAS 충돌은 최신 snapshot에서 expansion 계획을 재계산할 사유이며 Agent/Tool 실행을 반복할 근거가 아니다.
- 동일 result 재전송은 기존 expansion receipt를 반환한다. 다음 round, findings와 event가 중복 생성되지 않는다.
- 유효하지 않은 expansion은 전체 transaction을 rollback하며 Task 완료나 downstream admission을 남기지 않는다.
- correction round 횟수를 admission이나 완료 근거로 사용하지 않는다. Unresolved findings는 accepted assignment와 Fix successor 경로로 이어지며 실제 scope·authority·effect·resource blocker가 없으면 계속 진행한다.
- Structural hard violation은 수정이 필요한 업무 outcome이며 통과한 gate로 취급하지 않는다. Gate 실행 자체의 operational failure와 구분한다. Merge conflict는 valid integration candidate를 만들지 않고 checkpoint/evidence를 가진 park로 반환한다.
- 새 round가 기존 미완료 branch를 대체할 때에는 해당 실행의 effect가 settled인지 확인한 뒤 template-owned pending/parked Node를 `skipped(template_replaced)`로 정산한다. Running 또는 unknown-effect branch는 정리·reconciliation 전까지 대체하지 않는다. 과거 NodeRun과 accepted result는 보존하고 새 revision의 completion leaf를 명시한다.
- 실제 개발 Task의 completion leaf는 B6의 exact ref 확인을 마친 Publish Integration이다. B5의 candidate 준비·gate·review 성공이나 conflict 진단/수정만으로 Task를 완료하지 않는다. B5 acceptance는 publish 전 대기를 검증하며 fake integration success로 대체하지 않는다.
- Branch별 completion leaf와 AND semantics는 유지한다. 공통 OR join이 필요하면 별도 typed semantics와 fixture를 추가하며 기존 AND를 조용히 바꾸지 않는다.

B5 acceptance에는 결과 정산·expansion commit 전후 crash, 같은 result 재전송, 동시 sibling expansion의 revision CAS 충돌과 in-flight result 수락, 반복 correction, 대체 branch의 effect 확인과 다음 Task 조기 claim 방지를 포함한다. B6는 common conflict Investigation decision/command receipt와 publish/head-change 결과에도 같은 원자성·중복 방지 계약을 적용한다. B2의 `revision_locked`와 정적 완료 판정은 그대로 둔다.

## 초기 개발 template

```text
Implement
→ Prepare Integration #1
├─ clean → Structural Gate #1 → Review #1
│  ├─ pass → Publish Integration → exact ref 확인 → 다음 Task
│  └─ changes_requested → Fix #1 → Prepare / Gate / Review #2
└─ conflict → park + common Investigation source/receipt
   → Conductor bounded action
      ├─ Fix → development.triage → fix_assignment → ordinary Fix(next correction round)
      └─ reprepare → fresh Prepare / Gate / independent Review(same semantic round)
```

Structural hard violation도 Gate-backed `fix_assignment`가 수락된 뒤 다음 correction round의 Fix/Prepare/Gate/Review로 연결한다. Publish의 `head_changed`는 최신 head를 사용한 same-round fresh Prepare/Gate/Review attempt로 연결한다. 각 attempt는 새 Node/Run identity와 exact Prepare ancestry를 사용한다.

정책:

- Reviewer는 독립 Room 또는 격리된 Agent Lane을 사용한다.
- 작은 finding은 원 Implementer Lane을 resume할 수 있다.
- 구조적 결함, 반복 실패 또는 context 오염은 독립 Fixer Agent를 사용할 수 있다.
- correction과 operational recovery는 current scope·authority·effect settlement, resource/provider budget과 no-progress owner로 제어한다. round 또는 Agent Step 횟수는 admission 상한이 아니다.
- 최종 Reviewer는 최신 integration head와 합친 exact candidate 및 그 structural report를 검토한다.
- Bootstrap mode에서 structural gate는 필수이며 전체 test/CI를 위한 별도 mandatory validation engine은 두지 않는다.
- Publish 결과가 remote/current integration ref에서 확인된 뒤에만 해당 Task를 완료하고 그 완료에 의존하는 다음 Task를 admit한다.
- no-op candidate도 Reviewer pass와 동일한 gate/head/ref 확인 조건을 충족해야 한다.

독립 Review는 Flow template의 정식 업무이며 Implementer의 증원 요청에 의존하지 않는다. 실행 중 sub-agent를 증원·재위임하는 기능은 [B7 이후 위임 확장](agent-staffing-and-delegation.md)에서 기존 expansion과 자원 계약을 재사용한다. 해당 확장 전에는 staffing 전용 경로나 placeholder Node를 만들지 않는다.

## Integration

Flow는 integration의 정책·Graph·순서를 소유하고 Studio는 실제 Git operation을 수행한다. Maestro는 common
Investigation을 통해 conflict 복구 방향을 지휘한다. 후보를 준비하는 실행과 target ref를 게시하는 실행을 구분한다.

```text
Flow
- integration queue 순서
- expected base/head
- merge strategy
- candidate / review / gate / publish binding
- conflict park와 accepted common Investigation action 적용
- 다음 Task admission

Studio
- Task별 workspace와 candidate tree capture
- 정책이 허용한 3-way merge와 commit preparation
- push
- remote ref 확인
```

### B5 후보 준비와 최종 리뷰

B5부터 실제 clean 3-way merge를 지원한다. Task별 구현 worktree와 integration 대상 W를 분리하며, 후보 준비나 conflict 수정이 W의 published ref를 먼저 바꾸지 않는다.

```text
H = 이번 준비에서 고정한 target ref의 current commit
C = Task가 제출한 immutable implementation commit
M = H와 C를 Git merge semantics로 합친 immutable integration commit

structural gate가 검사한 M의 tree
= 독립 Reviewer가 검토한 M의 tree
= target ref에 게시하는 M의 tree
```

- Candidate evidence는 Project/Task, target ref, H, C, merge-base lineage, merge strategy/configuration revision, M의 commit/tree와 preparation receipt를 묶는다. 필요한 Git object는 restart와 GC 뒤에도 유효하도록 보존한다.
- Git의 merge-base·rename·conflict semantics를 사용하며 임의 파일 덮어쓰기로 merge를 흉내 내지 않는다. Conflict나 operational failure를 clean merge로 간주하지 않는다.
- Diverged history의 M은 H와 C를 부모로 갖는다. FF 또는 이미 통합된 no-op이면 불필요한 merge commit을 만들지 않고 해당 exact commit과 ancestry/no-op evidence를 보존할 수 있다.
- Reviewer에게 Task 명세, 원래 C의 변경과 provenance, H 대비 M의 diff, 필요한 source와 M의 structural report를 제공한다. Implementer 또는 conflict resolver의 private Lane과 자기 승인을 review evidence로 사용하지 않는다.
- Finding을 수정하면 새 immutable 후보를 만들고 다시 Prepare/Gate/Review한다. Clean merge, accepted
  conflict Investigation action 또는 이전 C의 review pass가 새 M의 검토를 대신하지 않는다.

### B6 게시와 복구

M을 만들 때 3-way merge를 사용해도 target ref의 H → M 갱신은 ancestry를 보존하는 **non-force fast-forward**다. B6는 gate와 독립 review를 통과한 exact M만 게시하며 publish 단계에서 다른 merge 결과를 다시 계산하지 않는다.

- Trusted composition이 외부 candidate·gate·implementation 근거를 먼저 확보한 뒤 Flow가 Review pass 정산과 해당 branch/round의 Publish readiness를 같은 transaction에 기록한다. Commit 뒤 응답 유실·재시작에도 일반 admission이 게시를 이어가며 Review 재실행이나 별도 성공 callback을 요구하지 않는다. 실패하면 두 상태 모두 rollback하고 Git 효과는 transaction 밖에서 실행한다. 상세 계약은 [Flow Publish readiness](integration-publish.md#flow-publish-readiness)를 따른다.
- 새 mutation 전 durable integration intent에 candidate identity, target ref, expected old head H, M의 commit/tree와 review/gate reference를 저장한다.
- Expected old head 조건을 실제 ref 갱신 경계에서 검증한다. 별도의 head read 뒤 무조건 push하는 구현이나 internal queue lock만으로 외부 writer와의 경쟁을 막았다고 판단하지 않는다.
- 아직 게시하지 않은 candidate의 H가 달라졌으면 `head_changed`로 반환하고 새 H를 기준으로 같은 semantic round의 fresh Prepare/Gate/Review attempt를 만든다. 미정산 dispatch가 있으면 head 변경을 새 mutation의 허가로 삼지 않고 effect reconciliation을 먼저 수행한다. 결과 tree가 우연히 같아도 새 preparation의 review/gate binding을 다시 확인한다.
- Push 성공 응답만 믿지 않고 target ref가 exact M인지 확인한 뒤 Task 완료와 dependent next admission을 허용한다. No-op도 review/gate와 expected head/ref 확인을 생략하지 않는다.
- Push 뒤 응답 또는 result commit을 잃으면 intent와 실제 ref를 대조해 이미 수행된 integration을 정산한다. Old Run의 늦은 success를 현재 Run에 적용하지 않고, Flow의 후속 reconciliation command/receipt로 같은 intent의 효과를 한 번만 수락한다. 확인되지 않은 push는 blind replay하지 않으며 effect가 불명확하면 park한다.

### 통합 순서와 worktree

독립 Task는 각자의 worktree에서 구현한다. 준비된 Task 중 dependency·priority·durable queue order를 만족하는 항목부터 최신 W와 합친 후보를 만든다. 준비 순서는 Flow가 수락한 event/queue sequence로 보존하고 동률은 stable identity로 결정한다. Process 재시작이나 wall clock 차이로 순서를 다시 추정하지 않는다. 모든 Task의 구현이 끝날 때까지 기다리는 batch가 기본은 아니다.

초기 통합은 target ref별로 Prepare/Gate/Review/Publish 한 경로씩 진행한다. 이 예약은 Flow가 소유하며 DB transaction이나 process mutex를 model 실행 동안 붙잡지 않는다. Conflict, 명시적 park 또는 budget exhaustion 시 descendant/effect를 정산한 뒤 예약을 해제해 독립 Task가 진행할 수 있게 한다. 재진입 시 최신 head로 다시 준비한다. Unknown effect가 남은 자원은 reconciliation 전까지 quarantine한다.

Review의 `changes_requested` 또는 Gate의 `gate_violation`으로 Fix round를 설치할 때도 기존 candidate의 예약을 같은 result/revision transaction에서 정산·해제한다. Fix 완료 후 새 Prepare는 자신의 round identity로 일반 ready 순서에 참여하며 기존 예약을 상속하지 않는다. Target effect가 미정산이면 result·round·예약 변경을 함께 거부하고 원 evidence를 보존한다. Target과 무관한 terminal unknown 자원은 정확한 lease를 유지한다.

Common conflict Investigation이 승인한 reprepare의 Prepare가 budget으로 park된 뒤, 예약 정산과 명시적
budget 승인으로 재진입할 때는 accepted Investigation의 `RequiresSuccess` 선행 조건을 새 Prepare에도
보존한다. Flow는 immutable common Investigation decision/receipt, 원 Prepare의 branch/round와 현재
accepted Investigation Run을 인증하며 무관한 외부 선행 조건을 버리거나 허용하지 않는다.
Candidate·gate·review Artifact는 같은 semantic round의 exact fresh attempt에서 다시 생성한다.

예를 들어 A, C, B 순서로 준비되면 W0+A의 후보를 검토·게시해 W1을 만들고, W1+C → W2, W2+B → W3를 같은 조건으로 처리한다. A/B/C가 함께 있어야 유효한 기능이라면 하나의 Task 안의 병렬 Node와 명시적인 AND 입력으로 결합하고, 하나의 후보·최종 리뷰·publish completion을 사용한다. 서로 독립적인 Task의 완료를 암묵적으로 bundle 완료로 바꾸지 않는다.

### Conflict와 Maestro

B5의 준비 단계에서 충돌한 결과는 `parked(reason=integration_conflict)`와 source-linked conflict evidence로
반환한다. B6의 현재 경로는 [Maestro conflict 복구](maestro.md#integration-conflict-복구)를 따른다. Flow가
durable notification과 common Investigation source/receipt를 함께 보존하고 같은 conflict를 두 consumer가
중복 처리하지 않도록 source identity를 고정한다.

Maestro의 `ReconcileInvestigations`는 normal Conductor Investigation을 지휘한다. Flow가 accepted bounded
action을 current source/revision/policy/scope/effect/head/lineage에 다시 대조한다. Fix action은 deterministic
`development.triage`가 real `fix_assignment`를 만든 뒤 ordinary Fix로 실행하고, reprepare는 새 Prepare부터
시작한다. 두 경로 모두 fresh Prepare/Gate/independent Review와 expected head/exact ref 조건을 그대로
적용한다. Maestro가 conflict를 확인했다는 사실만으로 publish하거나 Task를 완료하지 않는다.

B5/B6 acceptance에는 clean 3-way, 실제 conflict, common Investigation 복구 뒤 재검토, review 중 head 변경,
미검토 merge tree 게시 거부, crash/common command replay와 integration result, no-op, 통합 예약
해제/quarantine 및 다음 Task 조기 admission 방지를 포함한다.

## Dynamic Graph Revision

Maestro 또는 권한 있는 Planner는 current Graph의 변경안을 만들 수 있다. 실제 revision write와 구조 검증은 Flow가 수행한다. B6의 conflict 복구는 현재 Task의 bounded common Investigation 경로에 한정한다.
현재 [진행 중 같은 Task의 prerequisite 복구](flow-prerequisite-recovery.md)는 이미 좁은 정식 경로다.
아래 일반적인 Task supersede와 Task 수준의 prerequisite 재설계는 C4 범위이며 그 현재 경로나 B5의
정상 template expansion과 구분한다. #352/#353은 domain 안전 조건을 유지한 지휘 전환이지 임의 Graph DSL의 도입이 아니다.

### Task supersede

```text
revision 1:
A → B

A 반복 실패

revision 2:
A  = historical exhausted
A′ = supersedes A
A′ → B
```

A′가 A의 downstream을 그대로 이어받으려면 output contract가 호환되어야 한다.

### 누락된 Task 삽입

```text
revision 1:
A → B

B에 필요한 준비 C 발견

revision 2:
A → C → B
```

Flow는 다음을 검사한다.

- cycle이 생기지 않는가
- terminal history를 rewrite하지 않는가
- input/output contract가 맞는가
- patch가 duplicate가 아닌가
- current revision을 기준으로 작성됐는가
- resource/write set이 유효한가

## Task Graph 병렬성

Task dependency와 write/resource conflict를 통과한 Task는 동시에 ready가 될 수 있다.

```text
Ready Frontier
├─ Task A / Implement
├─ Task B / Implement
└─ Task C / Research
```

Flow는 deterministic order, configured capacity와 resource lease를 기준으로 maximal non-conflicting set을 claim한다. 한 Task의 provider 오류는 다른 Task의 NodeRun을 닫지 않는다.

B5부터 실제 독립 Task의 Implement/Fix NodeRun을 동시에 실행한다. Flow는 NodeRun claim에서 명시된 실행 capacity와 실제 write/effect scope를 검증하고 Studio에 여러 실행 요청을 전달한다. 실제 provider/account의 호출 capacity는 Studio가 route를 resolve한 뒤 아래 호출 자원 계약으로 별도 예약한다. NodeRun claim만으로 임의 계정 호출권을 얻지 않는다. Studio나 Agent가 별도의 Task scheduler를 만들지 않는다.

Task별 worktree는 서로 다른 물리 write scope다. 같은 repository 파일을 변경할 예정이라는 사실만으로 병렬 실행을 금지하지 않으며 source overlap은 통합 conflict의 검토 입력으로 남긴다. 공유 workspace, 외부 effect 대상 또는 capacity가 제한된 자원은 같은 resource lease로 충돌을 막는다. Dependency가 있는 Task를 병렬화하거나 한 worktree를 여러 Implementer가 공동 수정하지 않는다.

현재 Flow admission 경계는 `ClaimCommand.Resources`의 Node별 `ExecutionResources`다. 신뢰된 composition이 `WritePaths`에 절대 물리 경로를, `EffectKeys`에 alias·Project와 무관한 공유 DB/ref/effect identity를 지정한다. 경로는 기존 ancestor의 symlink와 Windows 대소문자를 정규화하며 directory와 descendant를 함께 배타적으로 예약한다. `..` component가 있는 입력 경로는 claim·사용 권한 검증 모두에서 정규화 전에 거부한다. Symlink 이후의 parent traversal을 lexical clean하면 실제 쓰기 대상과 다른 resource가 되므로, 미존재 descendant를 포함해 이를 추측하지 않는다. Windows에서는 생성 시 다른 경로와 alias가 되는 끝의 `.`·공백 component도 claim·사용 권한 검증에서 거부한다. 미존재 경로는 `EvalSymlinks`만으로 이 alias를 해소할 수 없다. Source overlap 목록은 이 scope가 아니다. 명시된 resource map은 모든 ready Node를 포함해야 하며, nil은 기존 resource-free executor 호환용이지 write 권한이 아니다.

`Claim`은 동일 transaction에서 비충돌 ready Node·execution slot·resource·receipt를 저장한다. 충돌 시 `resource_wait` receipt를 반환하고 Graph Edge를 추가하지 않는다. 대기 receipt 재전송은 대기를 그대로 반환하므로 새 admission에는 새 command identity를 쓴다. WritePaths와 EffectKeys는 `flow_slots`의 정상 정산·quarantine 수명을 따른다. Quarantined slot과 이전 epoch의 stale slot은 자원 근거와 충돌 보호를 유지하지만 현재 epoch의 active executor capacity에는 포함하지 않는다. takeover는 현재 capacity를 다시 획득한 뒤 같은 Run의 token을 교체한다. Adapter는 사용 직전 `Root.ValidateExecutionResources(ctx, request, wanted)`로 exact claim·epoch/token·lease와 실제 scope를 검사하고 사용 중 lease를 유지한다. Private operator-owned root의 안정성과 실제 DB/ref alias를 동일 key로 매핑하는 책임은 composition에 있다. 이는 임의 filesystem 변경을 차단하는 sandbox가 아니다. Studio worktree 할당은 trusted composition 경계이며 resource API만으로 자동 할당하지 않는다.

`OperationKeys`는 claim에 고정한 공유 효과 예약의 허용 범위다. 모델 실행 동안 점유하지 않으며 `ReserveExecutionOperation`으로 실제 effect 직전에 예약해야 한다. 다른 Run의 장기 EffectKeys 및 미정산 operation과 같은 key의 write-capable claim은 충돌하며, 획득된 같은 operation identity는 다시 dispatch할 수 없다. File write/patch와 process는 operation reservation 안에서 실제 effect와 Studio receipt 저장을 끝낸다. 실행 완료 근거를 받은 `SettleExecutionOperation`만 정상 해제한다. 미정산 operation이 있으면 slot 삭제도 거부한다. 기존 DB에도 owner가 독립 table/index/trigger를 멱등 생성하며 기존 row를 변환하거나 정산하지 않는다. Tool 완료 receipt와 Flow 정산 사이 중단은 claim 전에 원 operation과 Studio receipt digest를 settlement-only command로 확인한다. 이전 epoch의 operation에 exact Studio intent가 없으면 effect 전 crash로 확인하고, 현재 epoch의 intent 부재는 진행 중일 수 있으므로 해제하지 않는다. 이 확인은 current claim을 발급하거나 stale 실행권을 복원하지 않는다. Gate cleanup은 기존 exact Gate 확인 transaction 안에서 정산한다. 다른 Git 효과의 불완전 실행은 receipt 없이 재실행하거나 성공으로 추측하지 않는다.

`Root.DispatchReady`는 `DispatchCommand.Concurrency`와 runtime capacity를 별도로 적용하는 bounded admission wave다. 기존 `Claim`을 ready 순서로 호출해 비충돌 set을 확보한 뒤 transaction 밖에서 동시에 실행하며, 재전송된 claim은 dispatch하지 않는다. 각 fresh claim 직후 Flow는 admission 대기용 lease 갱신을 시작하고, 실행 직전에 마지막 갱신과 worker join을 마친 뒤 executor에 갱신 책임을 넘긴다. 갱신 실패는 취소된 executor context와 해당 Run의 오류로 전달하며 만료된 권한을 되살리지 않는다. 경로 정규화는 admission lock 밖에서 수행해 sibling lease 갱신을 막지 않는다. 대기·다음 wave에는 새 `Claim.CommandID`를 사용한다. `DispatchBatch.Runs`는 claim 순서의 request·개별 `Cancel`·buffered `Done` 결과를 제공한다. Executor 실패는 해당 Run 결과에만 남고 sibling을 취소하지 않는다. 부분 admission 오류에도 반환된 batch를 drain해야 하며, 취소·executor 반환 자체로 effect 종료를 추정하지 않는다.

Bridge의 `RunReadyNodeRuns`는 이미 게시된 설정을 사용하는 foreground composition 경계다. `Config.ExecutionCapacity`의 0은 기존 serial 기본값이며, 병렬 실행은 양수 capacity와 concurrency를 명시한다. Node별 `AgentBinding`과 claim의 물리 workspace/scratch scope를 대조한 뒤 각 실행의 lease를 독립 유지하며 Studio에 전달한다. Run별 Lane·context·result와 기존 Studio route 예약은 그대로 사용한다. `Stop`은 전체 batch를 취소하고 effect/result 정산을 drain한 뒤 store를 닫는다. 자동 frontier refill·retry scheduler·CLI/UI 자동 활성화·Publish 연결은 이 API의 동작이 아니다.

B6는 준비된 Task의 통합 순서를 durable하게 선택하고 target ref별 후보 준비·최종 리뷰·게시를 직렬화한다. 구현 concurrency와 통합 capacity를 하나의 전역 active Task 상태로 합치지 않는다. Conflict로 parked된 Task는 독립 Task를 실패시키지 않는다. C5는 이 bootstrap 동작 위에서 고급 fairness·throughput 정책을 확장한다.

### 호출 route와 자원 예약

**실제 호출할 provider/account와 유효한 호출 예약은 반드시 일치해야 한다.** Studio는 route를 선택하고 호출·effect evidence를 제공한다. Flow는 opaque resource identity를 사용하는 단일 capacity/lease 정본을 관리하며 provider HTTP protocol이나 credential을 알 필요가 없다. 허용된 route라는 사실이나 manifest에 route를 기록했다는 사실은 capacity 획득의 대체물이 아니다.

```text
NodeRun claim과 실행 slot 확보
→ Studio가 허용된 provider/model/account route resolve
→ Flow에 실제 route의 resource key와 invocation/dispatch identity로 예약 요청
→ 필요한 capacity 예약을 atomic commit
→ Studio가 binding과 실행권을 확인하고 durable dispatch 뒤 HTTP 호출
→ 호출 종료/effect evidence 정산
→ Flow가 해당 호출 예약만 해제
```

- NodeRun execution slot은 하나의 현재 로컬 업무 실행 구간을 제어한다. Claim/takeover 때 확보하고 terminal/suspend에 따라 active capacity에서 반환한다. Unknown effect의 quarantined resource와 이전 epoch의 stale resource는 별도로 남는다. Provider/account 호출 slot은 개별 Model Invocation의 실제 원격 실행 구간을 제어하며 매 호출 전에 확보한다. 이 slot들, resource 보호와 누적 비용 budget을 하나의 숫자로 합치지 않는다.
- Resource key는 실제 제한을 공유하는 provider/account와 필요한 model/quota group에 대응한다. 여러 alias 또는 Project가 같은 제한을 공유하면 같은 key를 사용한다. 필요한 capacity 차원을 한 transaction에서 함께 검증·예약하고 일부만 잡은 채 나머지를 기다리지 않는다.
- 예약은 execution origin, Agent Run, invocation/dispatch identity, route/resource key와 epoch/token에 결합한다. 동일 예약·해제 command의 재전송은 기존 receipt를 반환한다. 같은 예약으로 두 번째 dispatch를 시작하거나 과거 token으로 새 호출의 slot을 해제하지 않는다. 예약은 external exactly-once를 보장하지 않으며 Studio의 dispatch deduplication과 effect reconciliation도 필요하다.
- Route 변경·failover·resume 뒤의 새 호출도 실제 새 resource key에 대한 예약을 먼저 확보한다. 기존 계정 예약을 이름만 바꿔 사용하거나 허용된 route 목록만 보고 호출하지 않는다. 한 계정의 자리가 없으면 현재 후보의 다른 계정을 즉시 검사하고, 후보를 모두 소진하면 provider 요청 없이 해당 Task를 취소한다. capacity 반환만으로 자동 재개하지 않으며 사용자의 명시적 Task 시작 뒤 현재 조건에서 새 예약을 확보한다. Adapter의 숨은 retry가 이 경계를 우회해서는 안 된다.
- 완료/거절/취소 등 trusted evidence로 기존 원격 호출의 종료를 확인하거나, [공통 실행 재개](execution-resume.md#체크포인트-이후-미완결-모델-시도의-재개)가 허용하는 model-only 시도의 소비 포기를 정산한 뒤 해당 로컬 호출 점유를 반환한다. 후자는 원격 종료나 usage 확정이 아니다. HTTP 응답 유실, stream 단절, timeout, lease 만료나 NodeRun suspend만으로 종료를 추정하지 않는다. 실제 unknown Tool/process/Git 효과와 충돌 자원은 보호하며 replacement도 현재 admission과 replay safety 확인 전 시작하지 않는다. capability·계량과 자원 범위 fence는 #346–347의 현재 경로다.
- 원격 호출이 종료되고 로컬 Tool 실행이나 사용자 입력을 기다리는 동안에는 provider/account 호출 slot을 붙잡지 않는다. NodeRun slot과 workspace/effect resource의 반환 여부는 각각의 수명·정산 정책을 따른다. Slot 대기를 Node 실패나 예산 충전의 근거로 삼지 않는다.
- C3에서 Room Request를 연결할 때에도 같은 계정의 capacity 정본을 사용한다. Room 전용 무제한 pool이나 capacity를 얻기 위한 placeholder Node를 만들지 않는다.

B4는 최초 HTTP 호출부터 이 계약과 reserve/dispatch/settle 경계를 구현한다. B5는 실제 병렬 Run에 연결해 최소한 다음 fixture를 확인한다.

1. A 계정의 마지막 slot이 사용 중이고 즉시 사용할 대체 계정이 없으면 다른 Run의 Task를 취소한다. A가 정산·해제돼도 자동 재개하지 않으며, 명시적 Task 시작 뒤에만 새 호출을 예약한다.
2. 두 caller가 마지막 slot을 동시에 요청해도 하나만 성공하며 다른 alias/Project로 같은 계정 한도를 우회하지 않는다.
3. 예약과 해제의 중복 command, route/resource mismatch와 stale token을 거부하거나 idempotently 처리하며 추가 dispatch나 잘못된 slot 해제가 없다.
4. 호출 종료 뒤 Tool 실행 동안 provider slot을 반환하고, 허용된 model-only 소비 포기와 실제 unknown-effect 자원 보호를 구분한다. 후자는 restart 후에도 보호하며 late result가 새로운 호출의 자원을 해제하지 않는다.

이는 B7 이후 sub-agent 확장과 독립적인 bootstrap 자원 안전 계약이다. M3/B2의 fake executor와 execution lease 의미를 바꾸거나 provider 구현을 앞당기는 요구가 아니다.

## Graph와 Room의 연결

Node는 실행에 사용할 Room policy를 지정할 수 있다.

```text
reuse_room
fork_room
isolated_room
new_shared_room
```

그러나 Room은 Flow 소유가 아니다. Flow는 필요한 협업 형태와 input을 요청하고 Studio가 Room/Agent Lane을 생성·선택한다.

## Graph가 아닌 것

- Context retrieval 결과를 Graph Node로 만들지 않는다.
- 단순 ToolCall이나 file read를 Node로 만들지 않는다.
- Skill, Role Contract와 Tool Authority 관계를 Edge로 표현하지 않는다.
- provider-native multi-agent topology를 Execution Graph의 정본으로 받아들이지 않는다.
- 컴팩션 generation을 업무 Node로 만들지 않는다.

Graph는 durable하고 독립적으로 관찰·재시작할 가치가 있는 업무 인과관계에 집중한다.

### 개발 Graph의 필수 통합 대상

현재 development template은 신뢰된 Project Git 대상이 필수다. 빈 `IntegrationGitTargetKey`는 등록 시 거부하며 Prepare/Gate/Review/Publish는 해당 대상의 예약 검사를 생략하지 않는다. Implement와 Fix의 독립 작업은 병렬 실행할 수 있고, 같은 대상의 최종 통합 단계는 직렬화한다. Generic Graph나 resource-free Node를 개발 template으로 간주하지 않는다.
