# M3 — B2 Flow Graph kernel

> 이 문서의 epoch/token·same-ID takeover·unknown durable hold 설명은 당시 설계 기록이다. 현재 실행권·물리 점유·보존 전환은 [단일 실행·복구 계약](../execution-recovery-contract.md)을 따른다. 당시 receipt와 검증 기록은 현재 candidate의 통과 근거가 아니다.

> 상태: implementation-ready (`M3`, Roadmap `B2`)
>
> 선행 milestone: [M2 / B1 process skeleton](M2-B1-MAESTRO-BRIDGE-PROCESS-SKELETON.md)
>
> 후속 milestone: B3 Crew registry, B4 Studio runtime

## 1. Goal

Flow가 Goal·Task와 정적인 Execution DAG를 내구성 있게 등록하고, ready Node를 중복 없이 claim하며, 실행 결과를 반영하고, process 중단 뒤 실패 지점부터 이어갈 수 있는 최소 kernel을 만든다.

완료 시 다음 behavior를 실제 SQLite와 fake executor로 확인한다.

```text
Goal과 Task A → Task B publish
→ Task A의 ready Node claim
→ fake execution result와 Artifact 정산
→ outcome에 맞는 경로만 진행
→ 진행 중 process 중단
→ 같은 DB reopen과 Flow recovery
→ 이미 완료된 Node를 재실행하지 않고 interrupted Node 재시도
→ Task A 완료
→ Task B의 첫 Node가 ready
```

B2에서 Task 완료는 generic completion contract의 충족이다. 실제 code Task의 review/merge admission은 B5/B6 template과 executor가 추가하며, fake success를 실제 integration evidence로 취급하지 않는다.

## 2. Authority와 범위

정본은 [Graph 실행 모델](../graph-execution.md), [소유권](../glossary-and-ownership.md), [구조 정책](../code-structure-policy.md), [Agent Run 예산](../agent-run-budget.md)이다.

- Flow만 Goal·Task·Graph revision·Node·Edge·NodeRun·Artifact reference와 claim state를 쓴다.
- Bridge는 B1의 DB connection을 Flow construction에 전달하고 Flow의 initialize/recover 완료 뒤 ready를 보낸다. Flow schema SQL이나 실행 결정을 Bridge에 넣지 않는다.
- Maestro의 protocol과 process 정책은 바꾸지 않는다. 개별 Node failure는 Bridge health failure가 아니다.
- Crew와 Studio는 B1 root 상태를 유지한다. B2가 Role registry, Room, Agent Run, model route나 Git service를 미리 구현하지 않는다.
- Executor는 immutable execution request를 받아 evidence를 반환한다. Flow store handle과 lifecycle mutation 권한을 받지 않는다.
- Production에 fake provider나 fake success fallback을 넣지 않는다. Fake executor는 test harness에만 두며 외부 effect를 만들지 않는다.

B2의 구체적 범위:

| 포함 | 후속 milestone |
| --- | --- |
| 정적 Task DAG와 Task별 정적 Execution DAG | 실행 중 patch·review round expansion은 B5, exceptional repair는 C4 |
| Versioned publish, 실행 전 revision 교체 | 시작된 Graph의 supersede·prerequisite 삽입은 후속 설계 |
| Typed edge, AND dependency, outcome branch와 terminal completion | OR join·임의 조건식·범용 workflow DSL은 포함하지 않음 |
| Atomic claim과 최소 execution capacity | 파일 write set conflict와 병렬 worker pool은 C5 |
| Result 정산, 안전한 retry/park와 interrupted recovery | Studio의 실제 effect reconciliation은 B4/B6 |
| Flow command/query를 호출하는 test harness | 사용자 CLI/API/UI와 자동 provider dispatch는 후속 milestone |

## 3. 구현 구조와 composition

새 최상위 subsystem을 추가하지 않는다. `internal/flow` 안에서 다음 책임을 분리한다.

```text
Flow command/query orchestration
Graph validation와 ready/completion/retry의 순수 판정
Flow-owned SQLite schema와 transaction
Execution request/result contract
```

- 순수 판정에는 immutable snapshot, explicit policy, clock observation을 입력으로 넘긴다. 판정 함수가 SQL, process spawn, model call이나 filesystem mutation을 수행하지 않는다.
- Transaction, domain decision과 presentation을 하나의 `Root` 또는 scheduler method에 몰아넣지 않는다. Private package/file 수와 symbol은 구현자가 결정한다.
- `Root`는 필요한 command/query를 제공하는 facade일 수 있지만 모든 책임을 구현하는 god object가 되어서는 안 된다.
- Bridge·Crew·Studio·Maestro는 Flow table 이름이나 SQL에 의존하지 않는다. B2에서는 Flow도 Crew/Studio package를 import할 필요가 없다.
- B1이 만든 DB handle의 close owner는 Bridge다. Flow는 자기 transaction과 실행 admission을 정리하며 공유 DB를 직접 close하지 않는다.
- Fake clock, ID source와 transaction failure hook은 실제 판정/복구 검증에 필요한 좁은 seam으로 둔다. 범용 service locator나 repository framework를 만들지 않는다.
- 모든 production/test source는 M1 구조 gate를 따른다. 구조 상한을 넘는 orchestration을 마지막 cleanup Task로 미루지 않는다.

## 4. Domain identity와 최소 persistence

### 4.1 Identity와 revision

- 내부 identity는 stable opaque ID다. 사용자가 지정하는 `goal_key`, Goal 안의 `task_key`, Graph 안의 `node_key`와 구분한다.
- B2의 `project_key`는 외부에서 받은 비어 있지 않은 namespace다. Project registry나 workspace 탐색을 만들지 않는다. 모든 command/query는 project 범위를 검사한다.
- Task Graph와 Execution Graph는 각각 `graph_id`, `revision`, `content_digest`를 가진다. Revision payload와 그 안의 Node/Edge 정의는 publish 뒤 불변이다.
- Runtime projection은 immutable 정의와 별도다. NodeRun은 실행에 사용한 두 Graph revision, input binding과 policy revision을 고정한다.
- Counter, event sequence와 ID의 정렬을 wall-clock timestamp에서 유도하지 않는다. Time은 진단·정책 입력이며 identity가 아니다.

### 4.2 Flow-owned record

물리 table 이름은 구현자가 정하되 다음 durable facts가 필요하다.

| Record | 최소 내용 |
| --- | --- |
| Goal / Task | Identity, project/key, objective, current Graph reference, lifecycle projection |
| Graph revision | Kind, owner Goal/Task, revision/digest, Node/Edge/port 정의, completion contract, policy snapshot |
| Node projection | Definition reference, state, accepted Run reference, 마지막 판정 reason |
| NodeRun | ID, Node, 증가하는 run ordinal, runtime epoch, claim token, state, fixed input/policy, result/checkpoint reference |
| Artifact | ID, type, digest, payload, producer NodeRun, source lineage, project visibility |
| Flow event | 증가하는 sequence, entity/command/Run reference, transition evidence |
| Command receipt | Project+command identity, payload digest, 저장된 결과 identity |
| Runtime / claim | Runtime epoch, active Run identity, execution slot ownership와 lease metadata |

B2 Artifact는 작은 inline opaque byte payload와 SHA-256 digest를 사용한다. Payload는 최대 1 MiB이며 초과하면 typed validation error다. Git tree capture, blob filesystem store와 Room visibility는 B2에서 구현하지 않는다. 모든 Artifact는 project 범위이며 content type과 producer가 검증되어야 한다.

### 4.3 Schema와 atomic write

- Flow는 고정 schema marker 없이 현재 owner DDL의 실제 table·index·trigger 정의를 검증한다. DB 전체 `PRAGMA user_version`은 수정하지 않는다. 신규 초기화와 독립 subsystem의 멱등 생성은 Flow가 수행하며, 기존 row 변환·자동 보정은 하지 않는다.
- 빈 DB 초기화와 현재 구조의 reopen을 지원한다. 다른 물리 구조는 fail closed하고 DB를 변환·삭제하지 않는다. 이전 개발 데이터의 호환 소비는 요구하지 않는다.
- Foreign key와 unique constraint는 모든 사용하는 connection에서 유효해야 한다. `database/sql` pool 때문에 connection 설정이 일부 호출에만 적용되지 않도록 fixture로 확인한다.
- Publish, claim, result settlement마다 관련 projection, event, receipt와 resource ownership을 **같은 transaction**에서 commit한다.
- Result를 받아 Artifact만 저장되고 NodeRun은 running으로 남는 중간 상태, 또는 Node만 완료되고 event가 없는 상태를 노출하지 않는다.
- Event는 append-only audit evidence다. Current projection은 Flow가 transaction 안에서 갱신한다. B2는 범용 event-sourcing/rebuild engine을 구현하지 않으며 event와 projection 어느 쪽에도 별도 writer를 두지 않는다.
- SQLite busy/IO/commit 실패는 infrastructure error다. Node 의미적 failure로 정산하지 않고 성공 receipt도 반환하지 않는다. Commit 결과가 호출자에게 불명확하면 같은 command identity로 다시 확인한다.
- SQLite writer transaction은 짧게 유지한다. Executor 실행이나 sleep을 transaction 안에서 기다리지 않는다.

## 5. Publish와 Graph validation

### 5.1 Command와 idempotency

최소 command는 Goal+Task Graph+각 Execution Graph의 최초 publish, 실행 전 revision 교체, claim, result settlement, recovery, parked Node의 명시적 resume다. 정확한 Go method 이름은 구현자가 정한다.

- 업무 mutation command에는 project-scoped `command_id`와 canonical payload digest가 있다. 같은 ID+digest 재전송은 기존 receipt를 반환하며 event/Run/Artifact를 다시 만들지 않는다. Runtime initialize/recovery는 내부 maintenance 경계이며 runtime epoch와 대상 Run identity로 중복 정산을 막는다. Project command로 다른 project의 Run을 복구하거나 변경할 수 없다.
- 같은 ID에 다른 payload는 `idempotency_conflict`다. 안정적인 key 충돌도 기존 객체를 덮어쓰지 않는다.
- Canonical digest는 현재 typed payload의 정렬/encoding 규칙으로 계산한다. Command digest wrapper는 Kind와 Payload만 포함하며 고정 형식 Version은 두지 않는다. Map iteration, timestamp 자동 주입과 caller의 임의 JSON field 순서에 의존하지 않는다.
- 최초 publish는 전체 Goal bundle을 검증한 뒤 하나의 transaction으로 저장한다. 일부 Task만 남기는 partial publish는 없다.
- 실행 전 교체는 `expected_current_revision` CAS를 사용한다. 이 Goal에 NodeRun이 하나라도 생겼으면 B2에서는 `revision_locked`로 거부한다. 진행 중 상태를 덮어쓰지 않는다.
- 허용된 교체는 새 Task/Execution revision set을 함께 publish한다. 이전 payload는 보존하고 아직 실행되지 않은 projection만 새 정의로 교체한다. 제거된 정의가 current ready query에 섞이지 않아야 한다.

### 5.2 검증 대상

- Goal bundle은 하나 이상의 Task, 각 Task는 하나 이상의 Node를 가진다. ID/key 중복, dangling reference와 cross-project/cross-Task Node edge를 거부한다.
- Task Graph는 B2에서 `requires_success`만 지원한다. 모든 Task는 Goal 완료에 필요하다. Task 사이 Artifact port 연결은 B2 범위 밖이다.
- Execution Graph는 §6의 다섯 edge kind만 받는다. 알 수 없는 kind, self-edge, cycle과 중복 edge를 거부한다.
- Node에는 opaque `executor_key`, 허용 outcome 목록, input/output port contract와 explicit retry policy가 있다. 이 단계에서 executor key를 실제 Agent/provider로 해석하지 않는다.
- Outcome은 비어 있지 않은 선언된 label이다. `on_outcome`은 source가 선언한 label만 참조할 수 있다. `pass`/`changes_requested`는 test data이며 Flow의 예약 Role 이름이 아니다.
- `consumes`의 source output과 target input은 type이 같아야 한다. 필수 input은 정확히 한 binding만 가져야 한다. Optional/default/다중 producer input은 B2에서 거부한다.
- Root Node는 input 없이 실행할 수 있다. 외부 seed Artifact 주입은 B2에 추가하지 않는다. Input이 필요하면 앞 Node가 Artifact를 생성한다.
- Task별 `completion_nodes`는 비어 있지 않은 Node ID 목록이며 모든 항목은 DAG의 leaf여야 한다. 모든 leaf가 completion 목록에 포함되어야 한다. 목록의 의미는 §7에서 고정한다.
- 서로 다른 outcome을 같은 source에서 같은 target으로 AND 연결하는 명백히 불가능한 gate는 거부한다. 범용 논리 증명기는 만들지 않으며 runtime에서 불가능해진 dependency는 §6으로 정산한다.

## 6. Typed edge와 Ready Frontier

### 6.1 AND semantics

하나의 target에 들어오는 edge는 모두 AND다. `on_outcome`도 OR join을 암묵적으로 만들지 않는다. 각 edge는 `satisfied`, `waiting`, `impossible` 중 하나로 평가하고 reason과 source reference를 반환한다.

| Edge | satisfied | waiting | impossible |
| --- | --- | --- | --- |
| requires_success | Source Node succeeded | Source nonterminal | Source failed/skipped |
| requires_terminal | Source succeeded/failed/skipped | Source nonterminal | 없음 |
| orders_after | Source succeeded/failed/skipped | Source nonterminal | 없음; 결과 Artifact는 전달하지 않음 |
| on_outcome | Source succeeded이고 accepted outcome 일치 | Source nonterminal | 다른 outcome 또는 failed/skipped |
| consumes | Source succeeded이고 accepted Run의 port Artifact 존재 | Source nonterminal | Source failed/skipped |

`consumes`에서 source가 succeeded인데 required output이 없다면 정상 waiting이 아니라 integrity error다. Success settlement에서 이 상태를 만들지 못하도록 §9가 검사한다. DB corruption을 조용히 skip/fail로 치환하지 않는다.

### 6.2 미선택 branch와 join

- Pending Node의 incoming edge 중 하나라도 impossible이면 `skipped`로 정산한다. 아직 waiting인 다른 edge가 있어도 그 AND 조건은 더 이상 충족될 수 없다.
- Skip에는 `branch_not_selected`, `upstream_failed`, `upstream_skipped` 등 source-linked reason을 남긴다. 복수 reason은 안정 정렬하고 결과를 단일 임의 오류로 덮지 않는다.
- Skip 전파는 deterministic topological order로 fixed point까지 수행한다. 별도 NodeRun이나 executor 호출을 만들지 않는다.
- 서로 배타적인 branch를 하나의 AND join으로 연결하면 그 join도 skipped된다. B2는 OR merge를 지원한다고 주장하지 않는다.
- Branch별 leaf를 `completion_nodes`에 선언하면 선택된 branch의 leaf 성공과 미선택 branch의 skip으로 Task를 완료할 수 있다. B5가 공통 integration join을 도입하려면 새 명세와 fixture로 semantics를 확장해야 한다.

```text
Decide(outcomes: left, right)
├─ on_outcome(left)  → LeftEnd
└─ on_outcome(right) → RightEnd

completion_nodes = [LeftEnd, RightEnd]
Decide=success(left) → LeftEnd ready, RightEnd skipped
LeftEnd succeeded   → Task succeeded
```

### 6.3 Ready query와 order

Node가 ready하려면 다음이 모두 참이어야 한다.

```text
Current Graph의 pending Node
Task의 모든 requires_success dependency 충족
Incoming edge 모두 satisfied
Input Artifact binding 유효
Retry not-before 도달
같은 Node의 active Run 없음
Execution capacity 사용 가능
```

Ready는 별도 authoritative state로 저장하지 않는다. Query는 candidate ID와 `waiting_dependency`, `parked`, `retry_wait`, `capacity_wait` 등의 설명을 반환하며, claim에서 같은 조건을 transaction 안에서 다시 검사한다.

순서는 Task priority 내림차순, task key 오름차순, node key 오름차순으로 고정한다. Priority가 없으면 `0`이다. Ready query 결과를 읽었다는 이유로 실행권을 얻지 않는다.

Ready/claim은 project와 Goal을 명시해 수행한다. B2는 Goal 사이 우선순위 scheduler를 만들지 않는다. 여러 query가 참조하는 Graph·Run·Artifact는 하나의 일관된 read snapshot에서 읽는다.

## 7. Node·Task·Goal 완료 판정

### 7.1 State

| Entity | B2 state |
| --- | --- |
| Node | pending, running, parked, succeeded, failed, skipped |
| NodeRun | running, succeeded, failed, interrupted, suspended |
| Task | pending, active, parked, succeeded, failed, skipped |
| Goal | active, parked, succeeded, failed |

- Node terminal은 succeeded/failed/skipped다. NodeRun의 running 이외 state는 해당 물리 실행 기록의 종료이며 변경하지 않는다.
- Claim은 Node pending → running과 NodeRun 생성을 함께 수행한다. Retry는 과거 Run을 running으로 되돌리지 않고 같은 Node의 다음 ordinal Run을 만든다.
- Node `succeeded`의 outcome은 업무 분기다. 예를 들어 Review가 `changes_requested`를 정확히 반환했다면 실행은 성공한 것이다. Provider failure와 혼동하지 않는다.
- Node failure는 retry policy가 semantic terminal을 선택했을 때만 쓴다. 일시 오류와 예산 소진만으로 상위 Task를 즉시 실패시키지 않는다.
- B2는 canceled/superseded를 받는 빈 API를 만들지 않는다. 취소와 실행 중 Graph repair는 effect settlement까지 포함해 후속 설계한다.

### 7.2 Task와 Goal

Skip 전파 뒤 다음 순서로 판정한다.

1. Task dependency가 failed/skipped이면 아직 시작하지 않은 dependent Task와 그 pending Node를 `skipped(dependency_failed)`로 정산한다. Dependency 실패는 독립 Task를 정지시키지 않는다.
2. Task의 모든 Node가 terminal이면, failed Node가 없고 completion Node 중 하나 이상이 succeeded일 때 Task succeeded다. 나머지는 Task failed다. 모든 leaf가 skipped인 빈 성공은 허용하지 않는다.
3. 미완료 Task에 runnable/running Node 또는 유한한 retry/capacity wait가 있으면 active다. 아직 Task dependency를 기다리고 실행 history가 없으면 pending이다.
4. 전진 가능한 경로 없이 parked Node 또는 quarantined slot을 기다리면 Task parked다. 활성 Run의 일시적인 capacity 점유와 해제 경로가 없는 quarantine을 구분한다. Ready Frontier가 비었다는 사실만으로 실패시키지 않는다.
5. Goal은 모든 Task succeeded이면 succeeded, 모든 Task terminal인데 하나라도 failed/skipped이면 failed다. 독립 Task에 전진할 경로가 있으면 active를 유지하며, 남은 작업이 park에 의해서만 막히면 parked다.

`requires_terminal`로 cleanup Node를 실행할 수 있어도 선행 failed Node를 성공으로 세탁하지 않는다. Retry 가능한 실패는 Node를 terminal failed로 만들기 전에 §10에서 처리한다.

Read model이 Task/Goal 상태를 임의로 추정해 별도 저장하지 않는다. Flow가 전이를 event와 함께 정산한다. 아직 projection을 반영하지 못한 read는 commit 이전 snapshot을 볼 수 있지만 부분 commit을 보아서는 안 된다.

## 8. Atomic claim과 execution lease

### 8.1 Claim transaction

```text
command receipt 확인
→ current revision / Task dependency / Node / input / capacity 재확인
→ 다음 NodeRun ordinal과 claim token 발급
→ running NodeRun + Node projection + slot ownership + event + receipt commit
→ commit된 execution request 반환
```

- 같은 Node에는 active Run을 하나만 허용하는 DB 제약이 필요하다. 두 caller가 같은 ready snapshot을 보아도 claim winner는 하나다.
- 실행 capacity는 Flow construction의 explicit policy이며 B2 기본은 `1`이다. Schema는 전역 singleton active Task/Run을 강제하지 않는다. Capacity `2` fixture에서 독립 Node 두 개의 claim이 가능해야 한다.
- Capacity 부족은 `no_ready(capacity_wait)`다. 부분 claim을 남기지 않는다.
- `no_ready`도 해당 command의 관측 receipt로 고정한다. 상태 변경 뒤 다시 claim을 시도할 때는 새 command ID를 사용하며, 같은 ID의 재전송으로 나중에 다른 Node를 claim하지 않는다.
- 같은 claim command 재전송은 기존 Run receipt를 돌려줄 뿐 두 번째 execution 권한을 발급하지 않는다. Caller는 receipt를 재생했다고 executor를 재호출하지 않는다. Claim receipt는 외부 effect의 exactly-once를 보장하지 않는다.
- Execution request는 NodeRun ID, runtime epoch, claim token, Graph revision, fixed input Artifact와 policy revision을 포함한다. Provider prompt나 mutable DB pointer를 포함하지 않는다.

### 8.2 Lease와 runtime epoch

- Flow initialize는 B1 data-directory exclusive lock 아래에서 새 runtime epoch를 durable하게 발급한다. 같은 live Flow instance를 중복 initialize하지 않는다.
- Active claim은 epoch와 token에 묶인다. Lease duration은 construction policy로 명시하며 B2 fake fixture 기본은 30초다. Test는 clock을 주입하고 실제 sleep으로 만료를 기다리지 않는다.
- Capacity와 lease duration은 양수, retry count/delay는 0 이상이어야 한다. Invalid policy는 초기화 또는 publish에서 거부하며 보정한 숫자로 조용히 실행하지 않는다.
- 같은 process에서 lease deadline은 monotonic clock으로 판단한다. Persistent UTC time은 진단용이며 다른 process의 monotonic deadline처럼 비교하지 않는다.
- 새 Bridge epoch가 생기면 이전 epoch의 running claim은 복구 대상이다. SQLite reopen 시점의 wall-clock 이동과 관계없이 old owner로 처리한다.
- Lease 갱신은 current epoch/token을 가진 실행의 liveness observation을 받는 Flow command다. 이 값은 Studio의 의미적 Progress Lease와 다르며 Agent Step cap으로 바꾸지 않는다.
- Lease 만료는 실행권 회수의 근거이지 외부 effect가 끝났다는 증거가 아니다. §11의 replay safety 확인 없이 replacement를 실행하지 않는다.

## 9. Result와 Artifact settlement

Executor result에는 다음이 필요하다.

```text
NodeRun ID / runtime epoch / claim token
result identity와 canonical digest
execution class
선언된 outcome (success에 필수)
output port → Artifact payload/type/digest
effect_state (settled | unknown)와 replay_class (side_effect_free | unknown)
optional checkpoint / remaining work / budget exhaustion evidence
```

- Project와 result identity/digest에 해당하는 기존 accepted receipt를 먼저 확인한다. 같은 accepted result는 restart 뒤에도 기존 receipt를 반환하며 lifecycle을 다시 쓰지 않는다. 다른 payload의 두 번째 result는 conflict다. 새로운 result를 수락할 때 current epoch/token, NodeRun running 상태와 Graph binding을 확인한다.
- Lease expiry/recovery가 먼저 commit했다면 과거 실행의 success를 현재 Node에 적용하지 않는다. Late result는 `stale_run`으로 거부하고 source-linked diagnostic을 남길 수 있지만 Artifact나 downstream admission을 만들지 않는다.
- Result가 먼저 유효하게 commit했다면 recovery는 그 terminal Run을 변경하지 않는다. Race의 승패는 Flow transaction으로 결정한다.
- Success는 declared outcome과 모든 required output port를 검증한 뒤에만 수락한다. Unknown outcome, 누락/중복 port, type/digest mismatch, cross-project lineage는 거부한다.
- 잘못된 result는 정상 success나 임의 semantic failure로 치환하지 않는다. Validation error를 반환하고 Run은 running을 유지한다. Caller가 바로잡지 못하면 lease/recovery가 처리한다.
- Artifact, accepted result, terminal NodeRun, Node state, slot의 release 또는 quarantine, skip/completion 전파, event와 command receipt를 한 transaction으로 commit한다. Effect가 settled일 때만 slot을 해제하고 unknown이면 §11처럼 보존한다.
- 실패한 Run의 output을 성공 input port로 공개하지 않는다. Checkpoint는 복구 evidence로 보존할 수 있지만 `consumes`의 정상 Artifact와 구분한다.
- 성공 뒤 workspace나 provider 상태가 달라져도 accepted Artifact 내용은 바뀌지 않는다. 큰 payload/Git receipt의 실물 검증은 해당 executor milestone에서 추가한다.

## 10. Failure, retry와 park

### 10.1 Explicit policy

Node definition에는 `policy_revision`, `max_retries`, `retry_delay`, `on_exhausted`가 필수다. `max_retries`는 첫 Run 이후 추가 failure retry 횟수이며 `0`도 유효하다. `on_exhausted`는 `park` 또는 `fail`이다. Publish 시 미지정 policy를 숨은 default로 채우지 않는다.

이 숫자는 **NodeRun 간 retry budget**이다. 하나의 Agent Run 안의 Model Invocation·ToolCall·Agent Step 횟수를 제한하지 않는다. B2는 `max_steps` default, provider clamp나 Progress Lease 판정기를 만들지 않는다.

### 10.2 Pure decision

| Execution evidence | Run 기록 | Node와 다음 행동 |
| --- | --- | --- |
| success + valid outputs + effect settled | succeeded | Node succeeded, Artifact 공개 |
| retryable_failure + effect settled + replay safe | failed | Retry 여유가 있으면 pending + not-before, 없으면 explicit on_exhausted |
| fatal_failure + effect settled | failed | Node failed |
| parked + effect settled | suspended | Node parked, 이유와 remaining work 유지 |
| budget_exhausted + effect settled | suspended | Node parked, checkpoint/resumability 유지; semantic fail과 retry 소진으로 치환하지 않음 |
| effect_unknown 또는 effect_state unknown | suspended | Node parked, slot quarantine, 자동 재실행 금지 |
| retryable_failure + effect settled + replay class unknown | suspended | Node parked(replay_unsafe), slot 해제, 자동 재실행 금지 |

- Effect 상태를 먼저 판단한다. Success나 fatal_failure라는 label만으로 unknown effect를 해제하지 않는다. Settled는 기존 실행의 effect 정산 여부이고 replay safe는 같은 작업을 다시 수행해도 되는지이므로 두 사실을 합치지 않는다.
- Provider 이름/문자열 오류를 판정 함수에서 분석하지 않는다. B4 adapter가 이 경계에 맞는 normalized evidence를 제공한다.
- B2가 자동 retry하는 것은 side-effect-free fake execution뿐이다. Replay-safe 선언은 graph author나 모델의 자기 보고만으로 신뢰하지 않으며 trusted executor adapter의 evidence로 받는다.
- Retry not-before는 같은 epoch에서 monotonic duration으로 판정한다. Restart 시 남은 지연을 wall clock으로 추측하지 않고 저장된 explicit retry delay를 새 epoch에서 다시 기다릴 수 있다. 이 보수적 재대기는 retry count를 증가시키지 않는다.
- Policy exhaustion은 reason/history를 가진 parked 또는 failed evidence로 남긴다. Maestro Conductor 호출이나 Incident Room은 B2에 만들지 않는다.
- `ResumeParked`는 expected current Run과 command identity를 검사한다. B2는 replay-safe checkpoint를 가진 일반 park만 새 Run 대상으로 해제한다. Consumed retry count는 초기화하지 않는다.
- Budget exhaustion 뒤 resume에는 새로 승인된 budget reference가 필요하며 잔여 자원을 임의로 충전하지 않는다. B2는 reference를 보존하고 실제 자원 집행은 B4에 남긴다.
- `effect_unknown`, `replay_unsafe`와 retry-exhausted park는 B2의 generic resume로 우회하지 못한다. 후속 reconciliation/repair 명세가 생길 때까지 query 가능한 parked 상태로 유지한다.
- Manual budget 승인 UI는 B2에 만들지 않는다. Resume는 trusted in-process caller가 검증한 새 budget reference를 받는 경계이며 test harness가 이를 제공한다. Model output의 임의 reference를 승인 evidence로 인정하지 않는다.

## 11. Restart, expiry와 crash recovery

### 11.1 Recovery 순서

Bridge의 B1 exclusive runtime lock과 SQLite open 뒤, Flow가 다음을 ready 전에 수행한다.

```text
지원 schema 확인
→ 새 runtime epoch 발급
→ 과거 epoch running Run을 interrupted로 정산
→ old claim token 무효화
→ replay safety 판정
→ safe Node는 retry policy로 pending/park/fail
→ unknown Node는 parked
→ skip/completion projection 정산
→ Flow initialize 완료
```

- B2 fake request에는 trusted harness가 지정한 side-effect-free replay class를 claim 시 고정한다. Crash 후 result가 없어도 이 class로 안전성을 판단할 수 있다.
- 실제 effect executor의 safety가 없으면 unknown이다. File/Git/process가 끝났다고 추정하거나 provider 요청을 무조건 재전송하지 않는다.
- 같은 epoch의 lease expiry도 token을 회수하고 Run을 interrupted로 정산한다. 새 Run 생성에는 retry policy와 replay-safe 확인이 필요하다.
- Interrupted Run은 failure 관측으로 한 번만 센다. 자동 replacement를 허용할 때 추가 retry 한 회를 소비하며 `max_retries=0`이면 첫 interrupted Run 뒤에도 on_exhausted를 적용한다. Recovery 재호출은 이미 정산된 Run을 다시 세지 않는다.
- 이미 succeeded/failed/suspended/interrupted인 Run과 Artifact는 그대로 보존한다. Terminal history를 현재 실행처럼 재사용하지 않는다.
- Replay-safe Run은 slot을 해제할 수 있다. Unknown effect는 해당 slot을 quarantine한 채 park하고 다른 실행이 그 자원을 안전하다고 재사용하지 못하게 한다. Capacity가 남으면 독립 Task는 진행 가능하다.
- B2의 slot quarantine은 실제 workspace/write-resource fencing의 대체물이 아니다. B4/C5에서 외부 실행 종료와 resource settlement를 연결해야 한다.
- Recovery가 실패하면 Bridge는 ready를 보내지 않는다. DB를 지우거나 모든 Goal을 failed로 덮는 fallback은 없다.

### 11.2 Crash 지점별 기대값

| 중단 지점 | Reopen 뒤 기대값 |
| --- | --- |
| Publish transaction commit 전 | Goal bundle과 receipt가 없으며 같은 command 재시도 가능 |
| Publish commit 뒤 응답 전 | 같은 command가 기존 Goal/revision receipt 반환 |
| Claim commit 전 | Run/slot ownership 없음 |
| Claim commit 뒤 executor 호출 전 | Old Run interrupted; side-effect-free이고 retry budget이 남으면 다음 ordinal로 retry, 그 외 on_exhausted 또는 unknown park |
| Executor 완료 뒤 result commit 전 | 완료를 추정하지 않음; replay safety에 따라 retry/park |
| Result transaction 중간 | Artifact/Run/event/projection 모두 rollback 또는 모두 commit |
| Result commit 뒤 응답 전 | 같은 result는 기존 receipt 반환; 다음 Node 입력 중복 없음 |
| Old result가 recovery 뒤 도착 | stale_run; 현재 Node·Artifact·slot을 변경하지 않음 |

같은-process retry와 process restart는 위 fact를 공유한다. Test 전용 direct table update로 정상 복구 경로를 대체하지 않는다.

## 12. B2 execution harness와 Bridge 연결

- Production Flow는 typed publish/query/claim/settle/resume 경계를 제공한다. B2에서는 model executor가 없으므로 Bridge에 자동 fake dispatch loop를 등록하지 않는다.
- Test harness가 실제 Flow command를 호출해 ready claim → fake execute → result settlement → 다음 claim을 수행한다. 이 loop는 test code이며 업무 상태를 별도로 저장하지 않는다.
- Fake executor의 응답은 입력 Artifact, 선언된 outcome과 scripted failure로 결정된다. API key, 외부 네트워크와 Git 변경을 요구하지 않는다.
- File-backed SQLite fixture가 persistence 정본 검증이다. In-memory fake store만 통과한 것으로 완료하지 않는다.
- Crash probe는 test-owned helper process로 같은 Flow initialization/command를 호출하고 선택한 commit 경계에서 멈춘다. Parent가 exact handle만 종료하고 Wait한 뒤 같은 DB를 reopen한다. Production에 crash flag나 hidden test command를 넣지 않는다.
- Helper도 B1 runtime lock 절차를 따른다. Test를 쉽게 하려고 동시에 같은 data directory를 두 runtime에 열지 않는다.
- B1 Bridge smoke는 Flow schema/initialize/recover가 ready 이전에 끝나고 stop 시 Flow admission이 닫힌 뒤 DB/lock이 해제되는지 확인한다. Graph 입력용 public CLI/API나 direct DB seed를 새로 만들지 않는다.
- Graceful shutdown에서는 새 claim을 막고 실행 중 command transaction을 취소/완료 정산한다. 아직 running인 execution은 성공으로 위조하지 않고 다음 reopen에서 recovery한다.

## 13. Acceptance criteria

B2 전체 완료 조건이다. 각 Task는 §15의 자기 경계부터 검증하고 마지막 Task에서 통합 확인한다.

1. **Persistence:** B1 빈 DB에 Flow schema를 만들고 같은 DB reopen으로 Goal, revision, Run, Artifact, event와 receipt가 보존된다. 미래 schema 거부, transaction rollback, foreign-key/unique constraint를 확인한다.
2. **Publish:** 같은 command 재전송은 같은 receipt이며 다른 payload는 conflict다. Cycle, dangling reference, 잘못된 port/outcome/completion과 cross-project 요청은 partial write 없이 거부한다. 실행 전 revision CAS와 실행 후 revision_locked를 확인한다.
3. **Ready/branch:** 선형, diamond AND, left/right outcome fixture에서 순서와 ready reason을 확인한다. 미선택 branch는 skipped, 모든 branch가 skipped이면 Task 성공이 아니며, OR join을 암묵적으로 허용하지 않는다.
4. **Completion:** Task A → B에서 A completion 전에는 B를 claim할 수 없다. Cleanup 성공이 failed Node를 숨기지 않고, 독립 Task의 실행은 sibling failure에 의해 즉시 종료되지 않는다. Park/resource/retry wait를 Task/Goal failure로 오인하지 않는다.
5. **Claim:** 같은 Node의 동시 claim에서 winner 하나, active Run 하나, slot 하나를 확인한다. Capacity `2`에서 독립 Node 두 개는 claim 가능하다. 같은 command 재전송은 새 Run을 만들지 않는다.
6. **Settlement:** Accepted outcome과 Artifact port/type/digest, duplicate result, conflicting result, stale epoch/token을 검증한다. 잘못된 result는 success나 downstream input을 만들지 않는다.
7. **Retry:** Fake clock으로 explicit retry count/delay와 exhaustion park/fail을 검증한다. Budget exhaustion은 suspended/parked이며 checkpoint와 승인 budget reference를 잃지 않는다. `max_steps`나 Agent Step clamp가 없다.
8. **Recovery:** §11.2의 commit 전후 crash matrix를 실제 file-backed DB와 owned helper에서 검증한다. Recovery를 반복해도 retry count와 event가 중복 증가하지 않는다. 성공한 Node는 다시 실행하지 않으며 late result는 반영하지 않는다.
9. **Effect safety:** Unknown replay class는 park/quarantine되고 자동 replacement나 generic resume가 거부된다. Side-effect-free fixture만 안전한 다음 Run으로 진행한다.
10. **End-to-end:** A의 선행 Node 성공 → 다음 Node interrupted → reopen → 해당 Node의 새 Run 성공 → 선택 branch 완료 → B ready를 command/query만으로 확인한다. Event/receipt와 실제 상태가 대응하고 direct SQL로 완료 상태를 seed하지 않는다.
11. **Bridge/ownership:** B1 real binary smoke가 유지되고 Flow recovery 실패 시 ready를 보내지 않는다. Flow-owned SQL은 Flow 밖에서 사용하지 않으며 Maestro/Crew/Studio에 Graph lifecycle이 추가되지 않는다.
12. **Quality/handoff:** `go test ./...`, `go build ./cmd/...`와 M1 §3의 build/direct-run 구조 gate가 통과한다. Test/build/DB는 task tmp에 두며 exact child cleanup 뒤 B3/B4 handoff를 공개한다. 이 검증은 B2 구현에 필요한 범위이며 Flow kernel의 영구 Validation Node가 아니다.

## 14. B3/B4 handoff

후속 milestone은 다음 실제 산출물을 소비한다.

- Flow-owned SQLite schema와 immutable Graph revision/Artifact/result contract.
- Project-scoped idempotent publish/query, deterministic ready/completion 판정.
- Atomic claim과 NodeRun ID/epoch/token, fixed input/policy를 가진 execution request.
- Result settlement와 normalized failure/retry/park boundary.
- Restart recovery, late result 거부와 unknown-effect quarantine evidence.
- Bridge composition에 연결된 Flow initialize/shutdown boundary.

B3 Crew는 Role/Agent와 Tool authority를 resolve하며 Flow table을 쓰지 않는다. B4 Studio는 실제 executor adapter, Agent Run/checkpoint와 effect receipt를 연결한다. `executor_key`를 model 이름으로 간주하지 않는다.

B4가 실제 effect를 도입하기 전에 dispatch intent, execution deduplication, descendant process 정리, effect reconciliation와 resource release를 설계해야 한다. B2의 DB claim을 external exactly-once로 해석해서는 안 된다. B5/B6는 review branch expansion과 integration admission을 명시한 Graph/template 계약을 추가한다.

## 15. Task decomposition

초기 B2는 아래 순서로 실행한다. 모든 항목은 `{solo}`이며 Task별로 자기 변경과 기존 검증이 통과하는 tree를 남긴다. 후속 기능의 미구현은 현재 Task의 실패 사유가 아니다. 실제 추가한 resource의 cleanup과 fail-closed boundary는 해당 Task부터 충족해야 한다.

| Task | 구현과 이번 완료 조건 | 후속 Task에 남기는 것 |
| --- | --- | --- |
| M3-T01 | §3–5의 typed identity/Graph/port/policy와 순수 validation을 만든다. Cycle·중복·dangling·outcome·port·completion fixture를 통과한다. | SQL 저장과 command receipt는 T02–03이다. |
| M3-T02 | §4.2–3의 Flow schema, connection invariant와 transaction boundary를 구현한다. File DB initialize/reopen, 손상된 현재 구조 거부와 rollback을 검증한다. | Publish command와 lifecycle 판정은 후속이다. 아직 Bridge root에 미완성 recovery를 연결하지 않는다. |
| M3-T03 | §5.1의 bundle publish/query, canonical digest/receipt와 실행 전 revision CAS를 연결한다. 재전송·충돌·partial write 방지와 historical revision 조회를 검증한다. | Claim 이후 revision lock의 통합 검증은 T05다. |
| M3-T04 | §6–7의 edge/ready/skip/completion 순수 판정을 만든다. Linear·AND diamond·outcome·park·dependency failure를 snapshot fixture로 검증한다. | 판정의 SQL lifecycle 반영은 T05–06이다. |
| M3-T05 | §8의 epoch 초기화, atomic claim/slot, lease renew와 execution request를 구현한다. Concurrent claim·capacity·receipt 재전송·revision_locked를 검증한다. | Result settlement와 expiry/restart 전이는 T06·T08이다. 모든 fixture DB/connection은 정리한다. |
| M3-T06 | §9의 result/Artifact atomic settlement와 T04의 skip/completion 반영을 연결한다. 정상 branch의 다음 Node/Task ready, output 오류와 duplicate/conflicting result를 검증한다. | Retryable 결과의 자동 재실행은 T07, stale recovery race는 T08이다. 미지원 class는 typed error로 거부한다. |
| M3-T07 | §10의 failure/retry/park/resume를 pure policy와 transaction에 연결한다. Fake clock으로 count/delay/exhaustion, budget checkpoint와 resume 조건을 검증한다. | 이전 epoch와 lease expiry recovery는 T08이다. |
| M3-T08 | §11의 interrupted recovery, token 회수, replay-safe retry와 unknown quarantine을 구현한다. File DB reopen·반복 recovery·late result·expiry race fixture를 통과한다. | 실제 process kill matrix와 Bridge wiring은 T09다. |
| M3-T09 | §12–14의 Bridge initialize/shutdown과 owned crash helper를 연결한다. §13 전체, crash matrix, A → B end-to-end, B1 smoke와 구조 gate를 확인하고 B3/B4 handoff를 공개한다. | 실제 Agent/provider/Git 실행, 실행 중 Graph 변경은 후속 milestone이다. |
| M3-T10 | §17.1에 따라 resumed Run의 replacement가 immutable checkpoint·remaining work·승인 budget binding을 보존하도록 보완한다. Reopen·동일 epoch expiry·retryable result 세 경로와 retry/safety 불변을 검증한다. | Runtime read query는 T11이다. |
| M3-T11 | §17.2에 따라 persisted ready/runtime 상태의 project·Goal-scoped read-only query를 제공하고 snapshot consistency·무변경·scope를 검증한다. T10과 함께 §13 및 B3/B4 handoff를 재확인한다. | 사용자 HTTP/CLI/UI, Artifact payload 전달과 실제 effect 실행은 후속 milestone이다. |

## 16. Non-goals와 위험 경계

- B2에 구현·리뷰·통합의 Role 이름이나 `pass` 전용 분기를 하드코딩하지 않는다.
- Dynamic Graph revision과 OR join은 아직 지원하지 않음을 validation/API 문서에 명시한다. 기존 AND semantics를 나중에 조용히 OR로 바꾸지 않는다.
- DB record의 immutable identity가 external effect의 idempotency를 대신하지 않는다. Unknown 상태를 safe로 승격하는 편의 fallback은 없다.
- Slot lease와 Studio Progress Lease는 서로 다른 목적이다. Liveness renew를 의미적 진전이나 무제한 budget 승인으로 해석하지 않는다.
- Pending/parked/no-ready를 무조건 failed 또는 Maestro restart로 변환하지 않는다.
- B2에서 모든 후속 Node kind의 placeholder executor, workflow DSL, UI, public protocol, generic migration framework와 multi-project scheduler를 만들지 않는다.
- Node/Task/Goal projection, journal과 receipt가 별도 writer를 갖게 하지 않는다. Command별 transaction invariant는 첫 persistence 구현부터 적용한다.

## 17. 누적 마감 리뷰 보완

M3-T01–T09의 고정 범위 `1744bbf5e99b84bf09d6bbdaeeee41fcde7b061b` → `43c6d14fabe1900a3267609d2a702c1c40d8f821`를 독립 검토한 결과, 아래 두 항목은 기존 B2 계약의 미충족이다. 새 후속 기능을 추가하는 범위가 아니다. T09의 완료 기록은 보존하며 T10 → T11을 M4 앞에서 실행한다. 두 보완 뒤 새 material delta의 독립 검토와 구조 gate, reviewed tree identity 및 target ref 확인을 마쳐야 M3를 승인한다.

### 17.1 M3-T10 — replacement의 continuation 보존

근거는 §4.1, §10, §11과 §13.7이다. 독립 리뷰 F01 및 조율 C-M3-002를 재현했다.

```text
R1 budget_exhausted(checkpoint C, remaining W, spent budget B0)
→ ResumeParked(R1, 새 승인 B1)
→ R2 claim(C, W, B1)
→ R2의 result 전 reopen/lease expiry 또는 settled retryable_failure
→ 허용된 R3 claim에서도 C, W, B1 보존
```

현재 `loadContinuation`은 최신 Run의 `result`만 읽어 NULL 또는 일반 retryable result에서 빈 continuation을 반환한다. R2의 전체 request는 immutable claim receipt/event에 이미 저장돼 있다. 기존 evidence가 삭제된다는 결함이 아니라 replacement request가 그 admitted binding을 이어받지 못하는 결함이다.

- 각 허용된 replacement는 이전에 고정한 checkpoint·remaining work·승인 budget reference와 provenance를 이어받는다. 새로운 유효 checkpoint가 있는 경우 그 명시적 evidence를 따르며 임의의 오래된 history를 선택하지 않는다.
- 기존 immutable claim request/receipt 재사용을 우선 검토한다. 필요한 persistence 표현은 구현자가 정하되 불필요한 schema 변경, generic continuation framework나 다른 subsystem writer를 추가하지 않는다.
- Terminal history, accepted result, 원 claim/Resume receipt를 바꾸지 않는다. Command replay가 새 admission이나 budget 승인을 만들지 않는다. Retry 소비량을 초기화하거나 budget을 자동 충전하지 않는다.
- File-backed DB에서 reopen, 같은 epoch lease expiry, 정상 `retryable_failure` 각각을 검증한다. C/W/B1의 동일성, 새 ordinal/token, 한 번의 retry 증가, 반복 recovery와 receipt 재전송의 불변을 확인한다.
- Unknown effect/replay-unsafe 및 retry-exhausted 경로는 기존 park/quarantine을 유지하고 자동 replacement나 generic resume를 허용하지 않는다. 현재 B2에 실제 외부 자원 소비가 있다고 주장하지 않는다.
- Focused regression, 전체 Go test/command build와 fresh build/direct 구조 gate를 수행하고 stdout/stderr/exit 및 source identity를 task tmp에 남긴다. 실제 변경에서 책임 분리를 유지하며 worker가 queue/handoff 완료 표식을 쓰지 않는다.

### 17.2 M3-T11 — Flow 소유의 persisted ready/runtime query

근거는 §6.3, §10의 query 가능한 parked 상태, §13.3·12와 §14다. 독립 리뷰 F02 및 조율 C-M3-001은 public in-process read boundary의 누락을 확인했다. `QueryBundle`은 immutable 정의만 반환하고, `DecideFrontier`는 caller가 만든 snapshot을 요구하며 durable snapshot loader는 private다.

- Project와 Goal을 명시하는 exported Flow query가 실제 저장된 current Graph·Node/Run·Artifact binding과 capacity/retry 관측을 하나의 일관된 read snapshot으로 읽고 기존 pure evaluator를 호출한다.
- Ready candidate ID·결정 순서·reason, 현재 Node/Task/Goal 상태 및 park/retry/active Run/quarantine을 구분하는 데 필요한 evidence를 owned value로 반환한다. Mutable store/DB handle을 외부로 내보내지 않는다.
- Read는 실행권을 주지 않고 NodeRun·slot·event·receipt·lifecycle projection을 생성/갱신하지 않는다. Clock/retry 관측이 필요하면 기존 monotonic 정책을 따르며 query 때문에 retry 기간이나 사용량이 리셋되지 않는다.
- Project isolation, current revision filtering, read-only 성질과 settlement 동시성에서의 Graph/Run/Artifact consistency를 검증한다. Claim의 reason을 무조건 `parked`로 바꾸는 것으로 이 read API를 대신하지 않는다.
- 최초 claim 전, active capacity 점유, retry 대기, 일반 park, unknown-effect quarantine, 완료 및 reopen 뒤를 fixture로 확인한다. Query만 반복해도 durable event/receipt/Run/slot 수와 lifecycle은 변하지 않아야 한다.
- SQL은 Flow 안에 두며 기존 판정과 transaction 경계를 책임 기준으로 재사용한다. 공개 HTTP/CLI/UI, provider dispatch, Artifact payload 전달 API, B4 reconciliation을 선행 구현하지 않는다.
- `docs/flow-kernel-boundary.md`에 실제 소비 API와 한계를 반영하고 T10의 세 경로를 포함한 전체 Go test/command build, B1 smoke와 fresh build/direct 구조 gate evidence를 task tmp에 보존한다. Native Windows 실행과 Unix compile-only를 구분한다. 최종 milestone 승인은 조율의 독립 review/gate/ref 확인 뒤에 한다.
