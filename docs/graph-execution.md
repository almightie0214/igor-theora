# Task Graph와 WorkflowRun 실행 모델

Flow는 Task 간 Graph와 Task 수행의 진행·완료 정본을 소유한다. Task의 한 번의 전체 수행은 기존
`WorkflowRun`이며, Flow는 수행 전에 업무를 직접 등록한다. Task 내부 ExecutionGraph·Node·NodeRun
계층이나 Node를 업무로 번역하는 scheduler는 두지 않는다. 공통 실행·복구 의미는
[단일 실행·복구 계약](execution-recovery-contract.md), Session 선택은
[업무 배정과 Session](work-session.md)을 따른다.

사용자 화면의 상태 이름·중단 이유·복구 안내는 [Task 상태 표시 계약](decisions/task-status-presentation.md)을 따른다.
내부 `parked`는 사용자 일시정지와 같지 않다.

## Task Graph

Task Graph는 Goal을 이루는 Task 사이 dependency와 순서를 표현한다. Task에는 목표·완료 조건·
예상 write/resource set·priority와 workflow 명세가 있다. Task Graph의 과거 revision은 덮어쓰지 않는다.
Task Graph revision과 scope는 원 admission 근거이며, 내부 업무 진행을 위한 Graph revision은 만들지 않는다.

```text
Goal
├─ Task A ──→ Task B
└─ Task C ──→ Task D
```

## WorkflowRun과 등록 업무

`WorkflowSpecification`은 WorkflowRun·Units·Requirements·Required와 typed 개발 업무 정의를 담는다.
`WorkUnit`은 등록 command 또는 원 accepted 결과에서 정한 안정된 업무 identity다. 업무 종류·
부모·원 source·Role/output·고정 입력·후보·결과 조건을 등록 전에 검증하고 이후 바꾸지 않는다.
구현·리뷰·fix를 매번 별도 사용자 Task로 승격하지 않는다.

```text
WorkflowRun
├─ Implement → finalize_implementation → Prepare Integration
├─ exact candidate의 Structural Gate와 독립 Review
└─ typed 결과에 따른 Fix / 새 Prepare / Publish
```

Model Invocation·ToolCall·Git 명령·로그·대화 turn은 해당 Studio 실행의 event와 receipt다.
독립 업무 identity가 필요하지 않은 호출에 WorkUnit을 만들지 않는다. 결정적 업무는 원 operation에
연결하며 placeholder Session이나 AgentRun을 발급하지 않는다. Room 요청에도 fake 업무를 만들지 않는다.

## 업무 결과 조건

| 종류 | 직접 판정할 사실 |
| --- | --- |
| `requires_success` | exact 선행 업무의 accepted 성공 결과 |
| `requires_terminal` | 선행 업무의 Flow 확정 terminal 결과. 일시적 transport stop은 terminal 업무 결과가 아님 |
| `orders_after` | 동일 terminal 결과 이후 순서. 성공·산출물은 요구하지 않음 |
| `on_outcome` | exact typed accepted outcome 일치 |
| `consumes` | exact producer 결과의 type·digest·입력 binding 일치 |

모든 required 조건은 AND다. Flow는 미선택 조건 분기를 exact source 업무·execution·accepted digest에
연결한 불변 제외 근거로 기록한다. 일반 skipped/failed 상태만으로 필수 의무를 제거하지 않는다.
누락 참조·순환 의존성·foreign source·입출력 type 불일치는 거부한다. 임의 script 조건이나 범용 OR join은 없다.

병렬 합류는 특정 후보의 required 결과 집합으로 판단한다. Branch·semantic round·implementation source·
preparation receipt·target head·candidate commit/tree·gate/review 근거를 함께 대조한다. Tree가 같아도
다른 preparation의 결과를 섞지 않는다. LastCheckpoint·Session 종료·가장 최신 review는 합류 근거가 아니다.
하위 업무 완료·부모 완료·리뷰 수행 완료·findings 해결·review pass·Task 성공은 각각 다른 사실이다.

## 원 execution과 현재 claim

`flow_executions`는 WorkflowRun·WorkUnit과 원 claim·고정 입력·권한·자원·Session·source 근거를
불변으로 보존한다. `flow_claims`는 현재 epoch/token/lease를 소유한다. Takeover는 원 origin을
고치지 않고 owner command receipt로 현재 실행권만 교체한다. 실행 기록에 별도 업무 단계 상태 기계를 두지 않는다.

`ObserveExecution`은 원 종료·usage/effect 결과를 `flow_execution_observations`에 한 번 보존한다.
`AcceptExecution`은 현재 업무 조건을 검증하고 그 관측 digest·receipt를 accepted 결과에 연결한다.
관측된 종료와 사용할 수 있는 업무 결과는 다르다. 오래된 원 receipt·usage는 원 이력에 정산할 수
있지만 새 업무·Session의 선택·head·cursor를 덮지 못한다.

## Ready 업무와 재개

Flow는 current WorkflowRun의 등록 업무·accepted 결과·제외 근거·retry not-before·현재 Start/scope·
claim·물리 자원과 미정산 effect에서 ready 업무를 직접 고른다. 별도의 Node projection이나 다른
subsystem의 authoritative ready 상태는 없다. 작은 provider 장애가 Task·Goal을 즉시 terminal로 만들지 않는다.

일반 retry는 같은 미완료 업무와 가능한 최신 Session·workspace·checkpoint를 이어간다.
후보·고정 입력·결과 조건이 바뀌면 원 결과를 보존하는 source-linked 후속 업무를 등록한다.
무관한 sibling 등록은 실행 중 업무의 고정 입력과 claim을 stale로 만들지 않는다.
Operational 재개·commit/capture retry는 semantic Review/Fix round를 늘리지 않는다.
진행하는 Agent Run은 Step 수로 중단하지 않으며 예산·진전·교정은 [Agent Run 예산](agent-run-budget.md)을 따른다.

```text
원 업무·execution·admission·checkpoint·실제 효과 확인
→ 현재 Start/scope·claim·권한·자원 인증
→ 완료된 operation receipt 재사용
→ 같은 Session의 다음 미완료 경계 재개
→ 바뀐 고정 입력만 source-linked 후속 업무로 등록
→ exact required 결과가 모인 뒤 Run/Task 완료
```

오류·Stop·process/server 종료 뒤 미완료 Task는 registered이며 다음 명시적 Start를 기다린다.
기동·조회·Session 준비·늦은 정산은 신규 model/Tool/process/Git 실행권을 만들지 않는다.

## Artifact

Flow Artifact는 실제 producer execution의 결과를 수락한 immutable 자료다. Stable identity·type·
content digest·producer execution·source lineage·visibility를 보존한다. Git tree·diff·implementation
report·review findings/verdict·decision·merged commit 등이 해당한다. 큰 payload는 content-addressed
blob으로 외부화할 수 있다. Room draft는 Studio 협업 기록이며 publish 전에 Flow Artifact가 되지 않는다.

## B5 expansion과 완료 판정

Typed workflow는 accepted 결과에서 후속 업무와 required 완료 조건을 한 번 계산한다. Flow는 다음을
같은 transaction으로 수락한다. 과거 내부 Graph expansion을 위한 Node/Edge/revision은 생성하지 않는다.

```text
exact source/result·고정 입력·현재 진행 CAS 검증
→ 원 결과·findings·conflict/head-change 근거 수락
→ source-linked 후속 업무와 후보별 required 조건 등록
→ checkpoint·Run/Task projection·event·command receipt commit
```

계산은 순수하며 transaction 안에 model/Tool/Git 효과를 넣지 않는다. Reader는 변경 전 또는 결과·
후속 의무가 함께 수락된 snapshot만 본다. 동일 결과 replay는 원 receipt를 반환하고 업무·findings·
checkpoint를 중복 생성하지 않는다. CAS 충돌은 최신 source에서 계획을 재계산할 사유이며 효과를 반복할 근거가 아니다.
유효하지 않은 계획은 전체 rollback한다. 실행 중 업무의 정의·입력·권한을 몰래 바꾸지 않는다.

Review changes_requested와 structural hard violation은 수정할 업무 outcome이다. Gate operational failure와
구분하며 gate pass로 취급하지 않는다. Unresolved findings는 인증된 fix_assignment와 후속 Fix로 연결한다.
Round 수나 Step 수를 admission cap으로 쓰지 않는다. 대체할 업무의 writer/effect를 먼저 확인하고
unknown 자원은 보호한다. Task의 최종 required 업무는 exact target ref 확인을 마친 Publish다.

## 초기 개발 workflow

```text
Implement → finalize_implementation → Prepare Integration
├─ clean → Structural Gate → 독립 Review
│  ├─ pass → Publish → exact ref 확인
│  └─ changes_requested → triage/fix_assignment → Fix → 새 Prepare/Gate/Review
└─ conflict → park + common Investigation source/receipt
   ├─ Fix → development.triage → fix_assignment → ordinary Fix
   └─ reprepare → 새 Prepare/Gate/독립 Review
```

Reviewer는 별도 직원과 격리 Lane으로 실행한다. 일반 fix는 선택된 구현 Session을 이어가고 새 후보의
review는 후보에 bound한 별도 문맥을 사용한다. 같은 후보의 중단 review는 해당 Session과 exact packet을
유지한다. 새로운 관점 선택은 [문맥별 Session CAS](work-session.md#session-선택과-새-관점)의 owner 경로를 따른다.
독립 Review는 Implementer의 증원 요청에 의존하지 않는 정식 업무다. Staffing 전용 경로나
placeholder는 [B7 이후 위임 확장](agent-staffing-and-delegation.md) 범위 전에는 추가하지 않는다.

Bootstrap은 독립 Reviewer pass·structural gate·reviewed tree identity·non-force integration·target ref
확인을 요구한다. 전체 test/CI를 위한 별도 mandatory engine은 두지 않는다. No-op 후보도 같은 조건을 충족한다.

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
- 아직 게시하지 않은 candidate의 H가 달라졌으면 `head_changed`로 반환하고 새 H를 기준으로 같은 semantic round의 source-linked Prepare/Gate/Review 후속 업무를 만든다. 미정산 dispatch가 있으면 head 변경을 새 mutation의 허가로 삼지 않고 effect reconciliation을 먼저 수행한다. 결과 tree가 우연히 같아도 새 preparation의 review/gate binding을 다시 확인한다.
- Push 성공 응답만 믿지 않고 target ref가 exact M인지 확인한 뒤 Task 완료와 dependent next admission을 허용한다. No-op도 review/gate와 expected head/ref 확인을 생략하지 않는다.
- Push 뒤 응답 또는 result commit을 잃으면 intent와 실제 ref를 대조해 이미 수행된 integration을 정산한다. Old Run의 늦은 success를 현재 Run에 적용하지 않고, Flow의 후속 reconciliation command/receipt로 같은 intent의 효과를 한 번만 수락한다. 확인되지 않은 push는 blind replay하지 않으며 effect가 불명확하면 park한다.

### 통합 순서와 worktree

독립 Task는 각자의 worktree에서 구현한다. 준비된 Task 중 dependency·priority·durable queue order를 만족하는 항목부터 최신 W와 합친 후보를 만든다. 준비 순서는 Flow가 수락한 event/queue sequence로 보존하고 동률은 stable identity로 결정한다. Process 재시작이나 wall clock 차이로 순서를 다시 추정하지 않는다. 모든 Task의 구현이 끝날 때까지 기다리는 batch가 기본은 아니다.

초기 통합은 target ref별로 Prepare/Gate/Review/Publish 한 경로씩 진행한다. 이 예약은 Flow가 소유하며 DB transaction이나 process mutex를 model 실행 동안 붙잡지 않는다. Conflict, 명시적 park 또는 budget exhaustion 시 descendant/effect를 정산한 뒤 예약을 해제해 독립 Task가 진행할 수 있게 한다. 재진입 시 최신 head로 다시 준비한다. Unknown effect가 남은 자원은 reconciliation 전까지 quarantine한다.

Review의 `changes_requested` 또는 Gate의 `gate_violation`으로 Fix round를 설치할 때도 기존 candidate의 예약을 같은 결과 수락 transaction에서 정산·해제한다. Fix 완료 후 새 Prepare는 자신의 round identity로 일반 ready 순서에 참여하며 기존 예약을 상속하지 않는다. Target effect가 미정산이면 result·round·예약 변경을 함께 거부하고 원 evidence를 보존한다. Target과 무관한 terminal unknown 자원은 정확한 lease를 유지한다.

Common conflict Investigation이 승인한 reprepare의 Prepare가 budget으로 park된 뒤, 예약 정산과 현재
budget 근거으로 재진입할 때는 accepted Investigation의 `RequiresSuccess` 선행 조건을 새 Prepare에도
보존한다. Flow는 immutable common Investigation decision/receipt, 원 Prepare의 branch/round와 현재
accepted Investigation Run을 인증하며 무관한 외부 선행 조건을 버리거나 허용하지 않는다.
Candidate·gate·review Artifact는 같은 semantic round의 exact 후속 업무에서 다시 생성한다.

예를 들어 A, C, B 순서로 준비되면 W0+A의 후보를 검토·게시해 W1을 만들고, W1+C → W2, W2+B → W3를 같은 조건으로 처리한다. A/B/C가 함께 있어야 유효한 기능이라면 하나의 Task 안의 병렬 업무와 명시적인 AND 입력으로 결합하고, 하나의 후보·최종 리뷰·publish completion을 사용한다. 서로 독립적인 Task의 완료를 암묵적으로 bundle 완료로 바꾸지 않는다.

### Conflict와 Maestro

B5의 준비 단계에서 충돌한 결과는 `parked(reason=integration_conflict)`와 source-linked conflict evidence로
반환한다. B6의 현재 경로는 [Maestro conflict 복구](maestro.md#integration-conflict-복구)를 따른다. Flow가
durable notification과 common Investigation source/receipt를 함께 보존하고 같은 conflict를 두 consumer가
중복 처리하지 않도록 source identity를 고정한다.

Maestro의 `ReconcileInvestigations`는 normal Conductor Investigation을 지휘한다. Flow가 accepted bounded
action을 current source/고정 입력/scope/effect/head/lineage에 다시 대조한다. Fix action은 deterministic
`development.triage`가 real `fix_assignment`를 만든 뒤 ordinary Fix로 실행하고, reprepare는 새 Prepare부터
시작한다. 두 경로 모두 fresh Prepare/Gate/independent Review와 expected head/exact ref 조건을 그대로
적용한다. Maestro가 conflict를 확인했다는 사실만으로 publish하거나 Task를 완료하지 않는다.

B5/B6 acceptance에는 clean 3-way, 실제 conflict, common Investigation 복구 뒤 재검토, review 중 head 변경,
미검토 merge tree 게시 거부, crash/common command replay와 integration result, no-op, 통합 예약
해제/quarantine 및 다음 Task 조기 admission 방지를 포함한다.

## Task Graph 변경과 같은 Task의 선행 업무

Task 간 Graph의 변경안은 권한 있는 Planner/Maestro가 제안하고 Flow가 검증·수락한다.
아래 일반 Task supersede·Task 삽입은 C4 확장 범위다. Task 내부 진행에 새 Graph revision을 만들지 않는다.

현재 [같은 Task prerequisite 복구](flow-prerequisite-recovery.md)는 exact source와 보존 작업을 확인하고
source-linked 선행·후속 WorkUnit을 등록한다. 선행 결과를 추가 입력으로 소비할 때 원 고정 입력을
rewrite하지 않는다. 원 업무·결과는 보존하고 이어받을 Session·workspace·checkpoint·누적 회계를 연결한다.
복구의 원인 source를 성공 dependency로 바꿔 조사 대기 cycle을 만들지 않는다.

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

Flow는 deterministic order와 exact resource lease를 기준으로 현재 가능한 non-conflicting set을 claim한다. 한 Task의 provider 오류는 다른 Task의 execution을 닫지 않는다.

B5부터 실제 독립 Task의 Implement/Fix execution을 동시에 실행한다. Flow는 execution claim에서 dependency, 중복 Run과 실제 write/effect scope를 검증하고 Studio에 여러 실행 요청을 전달한다. Studio는 각 호출 직전에 실제 provider/account 상태·권한·budget을 검사한다. execution claim만으로 임의 계정 호출권을 얻지 않는다. Studio나 Agent가 별도의 Task scheduler를 만들지 않는다.

Task별 worktree는 서로 다른 물리 write scope다. 같은 repository 파일을 변경할 예정이라는 사실만으로 병렬 실행을 금지하지 않으며 source overlap은 통합 conflict의 검토 입력으로 남긴다. 공유 workspace나 외부 effect 대상은 같은 resource lease로 충돌을 막는다. Dependency가 있는 Task를 병렬화하거나 한 worktree를 여러 Implementer가 공동 수정하지 않는다.

현재 Flow admission 경계는 `ClaimCommand.Resources`의 WorkUnit별 `ExecutionResources`다. 신뢰된 composition이 `WritePaths`에 절대 물리 경로를, `EffectKeys`에 alias·Project와 무관한 공유 DB/ref/effect identity를 지정한다. 경로는 기존 ancestor의 symlink와 Windows 대소문자를 정규화하며 directory와 descendant를 함께 배타적으로 예약한다. `..` component가 있는 입력 경로는 claim·사용 권한 검증 모두에서 정규화 전에 거부한다. Symlink 이후의 parent traversal을 lexical clean하면 실제 쓰기 대상과 다른 resource가 되므로, 미존재 descendant를 포함해 이를 추측하지 않는다. Windows에서는 생성 시 다른 경로와 alias가 되는 끝의 `.`·공백 component도 claim·사용 권한 검증에서 거부한다. 미존재 경로는 `EvalSymlinks`만으로 이 alias를 해소할 수 없다. Source overlap 목록은 이 scope가 아니다. 명시된 resource map은 모든 ready 업무를 포함해야 한다. Resource-free 결정적 업무에도 nil 자료가 write 권한을 만들지는 않는다.

`Claim`은 동일 transaction에서 비충돌 ready 업무·claim lease·resource·receipt를 저장한다. 충돌 시 `resource_wait` receipt를 반환하고 업무 dependency를 추가하지 않는다. 대기 receipt 재전송은 대기를 그대로 반환하므로 새 admission에는 새 command identity를 쓴다. WritePaths와 EffectKeys는 exact resource와 미정산 효과의 정산·quarantine 수명을 따른다. 이전 epoch의 stale ownership은 현재 실행 수를 제한하지 않지만 원 자원과 충돌하는 새 효과는 막는다. takeover는 같은 Run의 현재 전제를 재검증한 뒤 token을 교체한다. Adapter는 사용 직전 `Root.ValidateExecutionResources(ctx, request, wanted)`로 exact claim·epoch/token·lease와 실제 scope를 검사하고 사용 중 lease를 유지한다. Private operator-owned root의 안정성과 실제 DB/ref alias를 동일 key로 매핑하는 책임은 composition에 있다. 이는 임의 filesystem 변경을 차단하는 sandbox가 아니다. Studio worktree 할당은 trusted composition 경계이며 resource API만으로 자동 할당하지 않는다.

`OperationKeys`는 claim에 고정한 공유 효과 예약의 허용 범위다. 모델 실행 동안 점유하지 않으며 `ReserveExecutionOperation`으로 실제 effect 직전에 예약해야 한다. 다른 Run의 장기 EffectKeys 및 미정산 operation과 같은 key의 write-capable claim은 충돌하며, 획득된 같은 operation identity는 다시 dispatch할 수 없다. File write/patch와 process는 operation reservation 안에서 실제 effect와 Studio receipt 저장을 끝낸다. 실행 완료 근거를 받은 `SettleExecutionOperation`만 정상 해제한다. 미정산 operation이 있으면 slot 삭제도 거부한다. 기존 DB에도 owner가 독립 table/index/trigger를 멱등 생성하며 기존 row를 변환하거나 정산하지 않는다. Tool 완료 receipt와 Flow 정산 사이 중단은 claim 전에 원 operation과 Studio receipt digest를 settlement-only command로 확인한다. 이전 epoch의 operation에 exact Studio intent가 없으면 effect 전 crash로 확인하고, 현재 epoch의 intent 부재는 진행 중일 수 있으므로 해제하지 않는다. 이 확인은 current claim을 발급하거나 stale 실행권을 복원하지 않는다. Gate cleanup은 기존 exact Gate 확인 transaction 안에서 정산한다. 다른 Git 효과의 불완전 실행은 receipt 없이 재실행하거나 성공으로 추측하지 않는다.

Flow runner는 ready 순서의 후보를 계속 조회해 현재 비충돌 작업을 claim하고 transaction 밖에서 실행한다. 조회 page와 전달 buffer는 메모리 경계일 뿐 작업 수 quota가 아니며, 막힌 첫 후보 뒤의 독립 작업도 검사한다. 각 fresh claim의 lease를 실행 직전 재검증하고 executor가 유지한다. 갱신 실패는 취소된 exact Run에 전달하며 sibling을 취소하거나 만료된 권한을 되살리지 않는다. 반환된 실행은 모두 종료 관측까지 drain하고, executor 반환 자체로 외부 effect 종료를 추정하지 않는다.

동일 Start command 재전송은 원 receipt를 반환한다. 현재 epoch의 같은 활성 scope에서만
아직 exact path의 recovery receipt가 없는 의무를 이어가고 runner를 깨운다. 이미 완료한 recovery는
현재 Run으로 다시 계획하지 않으며, Stop·scope 교체·종료 뒤 replay는 실행권을 복원하지 않는다.

Bridge는 Start intent와 owner port를 조립하고 Flow runner를 깨운다. Flow가 Crew 명부에서 Agent를 선택해 claim과 함께 기록하고 Studio에 exact 배정을 전달한다. Run별 Lane·context·workspace·result는 분리하며 Start HTTP 종료로 실행을 취소하지 않는다. `Stop`은 durable hold와 exact dispatch 취소를 연결하고 Flow가 종료 관측과 남은 effect/result 정산을 drain한다.

B6는 준비된 Task의 통합 순서를 durable하게 선택하고 target ref별 후보 준비·최종 리뷰·게시를 직렬화한다. 구현 실행 수와 target별 통합 예약을 하나의 전역 active Task 상태로 합치지 않는다. Conflict로 parked된 Task는 독립 Task를 실패시키지 않는다. C5는 이 bootstrap 동작 위에서 고급 fairness·throughput 정책을 확장한다.

### Studio 호출 route와 operation evidence

Flow claim은 Agent 배정과 업무 실행권을 고정하지만 provider/account 호출권을 발급하지 않는다.
Studio가 허용된 provider/model/account route를 선택하고 각 외부 효과 직전에 현재 claim, 권한, budget,
credential, catalog와 실제 provider 상태를 검사한다.

```text
Flow가 exact Agent와 execution을 배정·claim
→ Studio가 허용 route와 account 선택
→ Studio가 invocation operation intent 저장
→ HTTP 전송·응답·usage 또는 no-send/unknown 근거 저장
→ Flow가 exact 종료를 관측
→ 업무 결과와 WorkflowRun 진행을 별도로 수락
```

Studio의 operation identity는 Project/WorkflowRun/WorkUnit/execution/AgentRun/invocation/dispatch/route와 현재 실행권에
결합한다. 동일 operation의 replay는 저장된 evidence를 반환하며 새 HTTP 요청을 보내지 않는다.
HTTP intent와 response 사이의 중단은 증거가 부족하면 `effect_unknown`으로 남기고, 늦은 응답과 usage는
원 operation에만 반영한다. 완료/거절/취소의 trusted evidence나 허용된 model-only 소비 포기 없이
timeout, lease 만료, local 반환만으로 원격 종료를 추정하지 않는다.

실제 provider quota·rate limit·인증·catalog 실패는 해당 호출의 좁은 blocker다. 다른 허용 계정이 있으면
Studio가 현재 후보 안에서 선택할 수 있지만, 후보 수나 로컬 설정값을 전체 작업 수 제한으로 바꾸지 않는다.
Room Request도 같은 Studio 호출 경계를 사용하며 capacity를 얻기 위한 placeholder 업무나 별도 pool을 만들지 않는다.

## 업무와 Room의 연결

업무는 실행에 사용할 Room policy를 지정할 수 있다.

```text
reuse_room
fork_room
isolated_room
new_shared_room
```

그러나 Room은 Flow 소유가 아니다. Flow는 필요한 협업 형태와 input을 요청하고 Studio가 Room/Agent Lane을 생성·선택한다.

## 업무로 등록하지 않는 것

- Context retrieval 결과를 Graph 업무로 만들지 않는다.
- 단순 ToolCall이나 file read를 업무로 만들지 않는다.
- Skill, Role Contract와 Tool Authority 관계를 Edge로 표현하지 않는다.
- provider-native multi-agent topology를 Flow 업무 진행의 정본으로 받아들이지 않는다.
- 컴팩션 generation을 업무 업무로 만들지 않는다.

Flow는 durable한 등록 업무와 accepted 결과의 인과관계만 진행 근거로 사용한다.

### 개발 workflow의 필수 통합 대상

현재 development template은 신뢰된 Project Git 대상이 필수다. 빈 `IntegrationGitTargetKey`는 등록 시 거부하며 Prepare/Gate/Review/Publish는 해당 대상의 예약 검사를 생략하지 않는다. Implement와 Fix의 독립 작업은 병렬 실행할 수 있고, 같은 대상의 최종 통합 단계는 직렬화한다. 일반 등록 업무나 resource-free 업무를 개발 template으로 간주하지 않는다.
