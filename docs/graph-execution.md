# Graph 실행 모델

> 상태: 초기 architecture authority

Flow는 Igor Theora의 실행 정본이다. Graph는 단순한 시각화나 dependency metadata가 아니라 다음 질문에 직접 답해야 한다.

```text
무엇이 실행 가능한가?
왜 이 작업이 막혀 있는가?
어디까지 성공했는가?
어느 실행에서 실패했는가?
무엇을 그대로 재사용할 수 있는가?
어느 지점부터 다시 시작해야 하는가?
```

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
→ Review
├─ pass → Integrate
└─ changes_requested → Fix → Review #2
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

이들은 NodeRun 내부 event와 receipt다.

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
Implement.candidate: git-tree/v1
→ Review.candidate: git-tree/v1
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

하나의 NodeRun 실패가 곧 Node 또는 Task 실패는 아니다.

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

Artifact에는 stable identity, content digest, producer NodeRun, source lineage와 visibility가 있어야 한다. 큰 payload는 content-addressed blob으로 외부화할 수 있다.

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

## 실패 지점에서 재시작

프로그램이 중단된 경우 전체 Graph를 다시 시작하지 않는다.

```text
1. running lease가 만료된 NodeRun을 interrupted로 기록한다.
2. 이미 성공한 Node와 Artifact는 그대로 둔다.
3. interrupted Node의 input, workspace, Agent Lane, Tool effect를 확인한다.
4. 같은 Node의 다음 NodeRun을 생성한다.
5. downstream Node는 기존 Edge에 의해 계속 대기한다.
```

예:

```text
Implement = succeeded
Review #1 = changes_requested
Fix #1 / Run 1 = interrupted
Review #2 = pending
Integrate = pending

restart 후
→ Fix #1 / Run 2부터 진행
```

## Loop 표현

Execution Graph에는 실제 cycle을 만들지 않는다. 반복은 매 라운드 새 Node로 펼쳐 DAG를 유지한다.

```text
Review #1
→ Fix #1
→ Review #2
→ Fix #2
→ Review #3
```

이렇게 해야 review round, finding lineage, retry limit와 실패 지점을 명확하게 볼 수 있다. 같은 review result로 동일한 expansion이 중복 생성되지 않도록 source Node와 result digest를 idempotency identity로 사용한다.

## 초기 개발 template

```text
Implement
→ Review #1
├─ pass → Integrate
├─ changes_requested → Fix #1 → Review #2
└─ parked → Human Input
```

정책:

- Reviewer는 독립 Room 또는 격리된 Agent Lane을 사용한다.
- 작은 finding은 원 Implementer Lane을 resume할 수 있다.
- 구조적 결함, 반복 실패 또는 context 오염은 독립 Fixer Agent를 사용할 수 있다.
- review round는 bounded다.
- Review pass 뒤 reviewed exact tree를 integration한다.
- Bootstrap mode에서는 mandatory validation Node를 두지 않는다.
- merge가 remote/current integration head에 확인된 뒤에만 다음 Task를 진행한다.
- no-op candidate도 Reviewer pass이면 정상 완료할 수 있다.

## Integration

Flow는 integration의 정책과 순서를 소유하고 Studio는 실제 Git operation을 수행한다.

```text
Flow
- integration queue 순서
- expected base/head
- merge strategy
- conflict outcome
- 다음 Task admission

Studio
- tree capture
- commit creation
- 3-way merge 실행
- push
- remote ref 확인
```

초기에는 direct non-force fast-forward integration을 우선한다. base가 전진했거나 conflict가 발생하면 force하지 않고 Node를 blocked/parked 상태로 두고 후속 Graph 경로를 선택한다.

병렬 실행이 추가되면 구현과 리뷰는 병렬로 진행할 수 있지만 integration-head mutation은 capacity 1 resource로 직렬화한다.

## Dynamic Graph Revision

Maestro 또는 권한 있는 Planner는 current Graph의 변경안을 만들 수 있다. 실제 revision write와 구조 검증은 Flow가 수행한다.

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

실제 병렬화는 self-hosting loop 이후에 추가하지만, schema나 owner가 전역 단일 active Task를 강제해서는 안 된다.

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
