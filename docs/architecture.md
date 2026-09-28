# 전체 아키텍처

실행·복구의 현재 책임과 검증 경계는 [단일 실행·복구 계약](execution-recovery-contract.md)이 정한다.
이 문서는 process 배치와 상위 owner를 설명한다.

Igor Theora는 graph-native 실행, 역할별 Agent 협업, 직접 provider model 호출, 자동 integration과 예외 복구를 하나의 제품으로 제공한다. 물리적으로는 작게 시작하되 책임과 writer 경계는 처음부터 분명히 둔다.

## Process topology

```text
OS service manager
└─ Maestro process
   └─ Bridge process
      ├─ Bridge UI/API
      ├─ Flow module
      ├─ Crew module
      ├─ Studio module
      └─ Plugin Manager module
```

### Maestro process

Bridge와 운명을 공유하지 않는 최소 process다.

- Bridge 시작·정상 종료·강제 종료·재시작
- heartbeat와 progress 감시
- restart loop 제한
- binary 교체와 handoff
- stuck/exhausted incident 개설
- 필요 시 Conductor Agent를 통한 Graph 재설계 지시

Maestro 자신을 살리는 일은 systemd, Windows Service 같은 OS service manager에 맡긴다.

### Bridge process

사용자-facing application shell이자 초기 composition root다.

- Chat과 Room UI/API
- brainstorming, grilling, synthesis와 publish
- Goal·Task draft와 사용자 승인
- Graph, Room, Agent, usage와 incident projection
- Flow, Crew, Studio와 Plugin Manager 조립

Bridge는 Goal·Graph·Agent·Room의 정본 writer가 아니며 workflow 단계·수락·재개를 독자적으로 결정하지 않는다.

## Logical modules

### Flow

Flow는 실행 lifecycle의 유일한 owner다.

```text
Goal / Task Graph
Execution Graph
Node / Edge / NodeRun
Ready Frontier
Agent Selection / Assignment
Execution Progression / Acceptance
Retry / Resume
Resource scheduling
Artifact progression
Project knowledge publish / revoke
Integration policy
Graph Revision
```

Flow는 provider request, prompt, Skill body, Room transcript 또는 Tool wire를 직접 다루지 않는다.
Flow 안에서 workflow 정의·해석은 업무 의미와 변경안을, kernel은 lifecycle·현재 전제 검증·수락과
원자적 write를 담당한다. 정상 개발 경로는 `developmentDefinition`에서 단계·Role·입출력·outcome을,
`CompleteDevelopment*Result`와 `DevelopmentWorkflowApplication`에서 typed 결과와 다음 Graph 변경안을
정한다. Bridge는 이 결과를 독립 재해석하지 않는다. 별도 writer나 scheduler를 만들지 않으며
[현재 실행·복구 계약](execution-recovery-contract.md#2-책임과-한-번의-실행-경로)을 따른다.

### Crew

Crew는 직원과 역량 명부의 owner다.

```text
Agent
Role
Role Contract / agent.md
Skill
Tool Authority
```

Crew는 실제 provider/model/account를 선택하거나 업무별 Agent를 배정하거나 Model Invocation을 실행하지 않는다. Role이 필요한 model capability·출력 계약·동일 Skill을 소유하고 Agent가 자신의 Tool 정책을 가진다. Flow는 현재 명부 snapshot에서 Agent를 선택하고, 실제 route는 Studio가 resolve한다.

### Studio

Studio는 Agent가 실제로 일하는 runtime이다.

```text
Room / Agent Lane / Room Journal
Context Pager / Resolver / Composer
Project-readable source index / per-invocation retrieval pack
Provider Adapter / Model Catalog / Account
Model Invocation / Continuation Handle
Tool-call loop
Workspace / process / Git execution
Usage / cache lineage
```

Studio의 provider integration은 provider native harness가 아니라 직접 HTTP protocol adapter다.

### Plugin Manager

Plugin Manager는 외부 확장 lifecycle을 관리한다.

```text
discover / install / update / remove
version pin
trust and permission
Project activation
Plugin Host execution
```

내부 service와 provider adapter는 Plugin Manager를 통하지 않는다.

## 정상 실행 경로

```text
Bridge
→ Goal·Task Graph publish command

Flow
→ ready Node 계산
→ Role과 input Artifact를 가진 execution request 생성
→ Crew 명부 snapshot에서 적격 Agent 선택
→ 선택과 claim을 같은 transaction에서 재검증·기록

Studio
→ Flow가 배정한 exact Agent의 Room 또는 Agent Lane 선택
→ context와 effective Tool set 조립
→ provider/model 직접 호출
→ Tool/workspace 실행
→ 원 실행 결과와 operation evidence 반환

Flow
→ NodeRun 종료 관측 기록
→ 업무 결과·Artifact를 별도로 검증하고 수락
→ outcome Edge 활성화
→ 독립 Task의 worktree별 병렬 실행과 통합 순서 선택
→ 최신 head와 candidate 준비 / structural gate / review / fix 진행
→ 검증된 exact commit 게시와 target ref 확인
→ completion 조건을 만족한 다음 ready Node 실행
```

Crew와 Studio는 Node의 성공, 실패 또는 다음 경로를 결정하지 않는다. Studio가 반환한 실행 결과를 Flow가 현재 Node policy와 Graph 상태에 따라 해석한다.

B5/B6부터 병렬 구현과 3-way 통합을 제공한다. Flow는 dependency·중복 Run·mutable resource lease와 target ref별 통합 예약을 소유하며 전체 작업 수를 제한하지 않는다. Studio는 Task별 workspace와 model/Tool 실행을 분리하고 후보 준비와 게시를 수행한다. 최종 review/gate는 게시할 exact candidate에 묶이며 head가 바뀌면 새 후보를 준비·검토한다.

## 예외 실행 경로

```text
실행 중 교정·재개 필요
→ Studio의 원본·처리 결과 / Flow의 정상 continuation policy
→ 정상 경로로 전진할 수 없는 근거 있는 중단
→ Incident
→ Maestro의 조사·복구 방향
→ 같은 Flow/Crew/Studio 실행과 Flow 검증·재개
```

위 공통 경로의 일반 Maestro 연결은 #351에서 이루어졌고, 같은 Task prerequisite와 integration conflict도
#352/#353에서 common Investigation으로 전환됐다. 현재 retry policy와 원본 보존은 유지하며
step/no-progress 횟수 cap을 추가하지 않는다.

Maestro는 다음을 선택할 수 있다.

- 같은 Node를 다른 Agent/model 정책으로 다시 시도
- Task A를 재설계한 A′로 supersede
- A와 B 사이에 누락된 Task C 삽입
- subgraph park 또는 cancel
- 사용자 판단을 위한 Incident Room 개설
- Bridge process restart 또는 binary 교체

의미적 판단은 Maestro Conductor와 필요한 Agent가 수행할 수 있고, 구조적 Graph revision 검증과 실제 write는 Flow가 수행한다.

Integration conflict는 common Investigation의 좁은 domain variant다. Flow가 durable conflict
notification과 common Investigation source/receipt를 함께 보존하고 Maestro의 `ReconcileInvestigations`가
normal Conductor Investigation을 지휘한다. Accepted Fix action은 deterministic `development.triage`가
real `fix_assignment`를 만든 뒤 ordinary Fix로 실행하고, reprepare는 새 Prepare부터 시작한다. 두 경로 모두
fresh Prepare/Gate/independent Review와 정상 publish 계약을 따른다.
현재 [같은 Task 안의 prerequisite 복구](flow-prerequisite-recovery.md)는 구현된 좁은 경로다.
위 선택지 중 일반 Task supersede·Task 수준의 임의 prerequisite 재설계와 Incident Room 전체는 후속
범위이며 #343의 구현 범위가 아니다. 전환 전후 source별 단일 소비자와 보존 조건은 공통 계약을 따른다.

## 저장 구조

초기에는 하나의 SQLite database를 사용할 수 있다. 하지만 table과 writer ownership은 논리적으로 분리한다.

```text
Flow-owned
- Goal / Task / Graph revision
- Node / Edge / NodeRun
- Artifact reference / resource lease / integration

Crew-owned
- Agent / Role / Role Contract revision
- Skill revision / Tool Authority

Studio-owned
- Room / Agent Lane / Room Journal
- Context View / Archive Segment / retrieval record
- Model Invocation / provider lineage / Tool invocation

Plugin Manager-owned
- installed Plugin / permission / activation / host state
```

Maestro는 Bridge database가 잠기거나 손상되어도 restart 결정을 내릴 수 있도록 작은 독립 incident/runtime store를 갖는 편이 좋다.

한 database를 공유해도 다른 module의 table을 직접 update하지 않는다.

`internal/budgetplan`은 토큰 감독 요청·조언·배정 receipt와 overflow를 검사하는 순수
산식만 공유한다. Flow와 Studio는 이 계약을 command port로 교환하며 이 package에는
lifecycle, 저장소, provider 실행이나 권한 발급이 없다. Bridge는 port 연결만 수행한다.

## Interface boundary

초기에는 in-process interface를 사용한다.

```text
Crew → Flow      current profile registry snapshot
Flow → Studio    exact Agent execution / resume / cancel
Studio → Flow    read-only Graph context / typed domain command
Bridge → owners  query / command
Maestro → Bridge process control
Maestro → Flow   exceptional recovery command
```

처음부터 HTTP/RPC를 사용하지 않는 이유:

- serialization과 protocol migration 비용 회피
- distributed transaction과 partial failure 방지
- local debugging 단순화
- self-hosting bootstrap 속도 확보

그러나 호출은 stable domain contract와 opaque identity를 통해 수행한다. 나중에 Studio 또는 Plugin Host를 별도 process로 분리해야 한다면 동일 contract 뒤에 transport adapter를 추가한다.

## 외부 API namespace

외부 이름은 내부 module 이름과 분리한다.

```text
goals.*
tasks.*
graphs.*
nodes.*
runs.*
rooms.*
agents.*
skills.*
tools.*
maestro.*
plugins.*
```

내부에서 Crew, Studio 또는 persistence 이름이 바뀌더라도 public domain verb는 유지할 수 있어야 한다.

## 실행과 협업의 직교성

Graph와 Room은 서로 다른 축이다.

```text
Graph
= 무엇이 어떤 조건으로 진행되는가

Room
= 사용자와 Agent가 어떤 공동 문맥에서 협업하는가
```

- 하나의 Room이 여러 Node를 걸쳐 유지될 수 있다.
- 하나의 Node에 여러 Agent가 같은 Room에서 참여할 수 있다.
- 독립 retry, 권한, output 또는 approval이 필요하면 별도 Node로 승격한다.
- 모든 Agent turn을 Node로 만들지 않는다.
- 독립 Reviewer는 기존 실행 Room의 raw private context를 공유하지 않는 forked/isolated Room을 기본으로 한다. Crew가 허용한 `context.search`와 historical `source.read`로 Project-readable 설명·원문을 읽을 수 있지만 이를 verdict나 실행 권한으로 승격하지 않는다.

## 내부 비동기 층

비동기는 세 층으로 분리한다.

| 층 | owner | 예시 |
| --- | --- | --- |
| Graph async | Flow | 독립 Node와 Task의 병렬 실행 |
| Agent-turn async | Studio | 한 Model Invocation 안의 비동기 ToolCall과 pending result |
| System async | Maestro | process crash, restart, 장기 stuck와 incident |

Provider-native async나 multi-agent 기능은 Studio 내부 최적화일 뿐 Flow Graph의 정본을 대체하지 않는다.

## 초기 배포 원칙

- 새 repository에서 시작한다.
- 기존 database와 API compatibility를 구현하지 않는다.
- Auto Relay는 새 코어를 만드는 외부 개발 harness로 사용할 수 있다.
- 첫 self-hosting에는 실제 병렬 Task와 순차 3-way 통합·Maestro conflict 복구를 포함한다. 범용 workflow DSL, marketplace, 고급 memory와 speculative 병렬 integration 정책은 후속 범위다.
- 외부 harness의 bootstrap 구현 Task는 작은 순차 변경으로 완성하고, 새 제품의 병렬 실행·review/merge/next 동작을 검증한다.
