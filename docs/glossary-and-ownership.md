# 용어와 소유권

Igor Theora는 많은 기록을 남기되, 하나의 연속 실행에 여러 lifecycle owner가 달라붙지 않도록 설계한다. 각 subsystem은 자기 정본만 쓰고 다른 subsystem에는 command, query, Artifact와 receipt로만 접근한다.

## 제품과 subsystem

| 용어 | 의미 |
| --- | --- |
| **Igor Theora** | 전체 제품. 숨은 의미는 “이거 써라”다. |
| **Maestro** | Bridge process를 기동·감시·재시작하고, 정상 retry가 소진된 incident와 예외적인 Graph 재설계를 지휘한다. |
| **Bridge** | 사용자와 시스템을 연결하는 application shell. Chat, Room, Goal·Task draft, UI/API와 설정을 제공한다. |
| **Flow** | Goal·Task Graph·WorkflowRun과 등록 업무의 owner. 고정 업무·현재 claim·accepted 결과·required 완료 조건·retry/resume·integration 정책을 소유한다. |
| **Crew** | Agent 조직의 owner. Role, 역할 계약, Skill과 Agent별 Tool authority를 관리한다. |
| **Studio** | Agent가 실제로 일하는 runtime. Room, Agent Lane, context, provider/model/account, Model Invocation, Tool·workspace·Git 실행을 관리한다. |
| **Plugin Manager** | 외부 marketplace, store, Git repository 또는 local package에서 설치되는 Plugin의 lifecycle과 permission을 관리한다. |

초기에는 Flow, Crew, Studio와 Plugin Manager가 Bridge process 안에서 in-process interface로 연결된다. 논리적 책임을 나누기 위해 처음부터 별도 RPC service로 만들지는 않는다. Maestro는 Bridge가 죽어도 살아 있어야 하므로 별도 process다.

## 업무와 수행

| 용어 | 의미 |
| --- | --- |
| **Project** | repository/workspace·설정·Goal을 묶는 durable 경계 |
| **Goal** | 사용자가 도달하려는 상위 결과 |
| **Task** | Goal을 이루기 위한 사람·Agent 관점의 작업 명세 |
| **Task Graph** | Task 간 dependency와 순서를 표현하는 immutable revision의 Graph |
| **WorkflowRun** | Task의 한 번의 전체 수행과 진행·완료·재개 정본. Task Run은 이 객체를 뜻한다. |
| **WorkUnit** | 수행 전에 등록한 업무 identity·종류·고정 입력·결과 조건. 후보나 고정 입력 변경은 원 source에 연결한 후속 업무로 등록한다. |
| **WorkDependency** | exact 업무 결과에 대한 success·terminal·outcome·consumes·ordering 조건. Required 조건은 AND다. |
| **Execution** | 업무의 실제 배정·원 admission·고정 입력·resource·Session·effect evidence에 연결한 불변 Flow 실행 기록 |
| **Claim** | Flow가 현재 Start·Workflow·업무 진행에 따라 새 ExecutionID를 원자적으로 배정하는 admission. 실행 lease·token 교체나 같은 ID의 재획득을 뜻하지 않는다. |
| **Execution Observation** | 원 실행의 종료·usage/effect·결과 원문과 digest를 한 번 보존한 관측 |
| **Accepted Work Result** | Flow가 현재 업무 조건을 검증해 원 observation digest·receipt에 연결한 수락 결과 |
| **CompletionCheckpoint** | 해당 업무의 완료와 exact execution·code·Session/ledger·evidence를 연결한 불변 기록 |
| **Artifact** | 실제 producer execution의 결과를 Flow가 수락한 immutable 자료. Room draft는 Studio 기록이며 publish 전에 Flow Artifact가 되지 않는다. |
| **Integration Candidate** | 구현 commit과 fixed target head를 합친 commit/tree·preparation provenance. Gate·review·publish가 같은 후보를 참조한다. |
| **Ready Work** | accepted 선행 결과·필수 입력·current scope/claim·실제 자원/effect 조건을 만족하는 등록 업무 |
| **Incident** | 일반 교정·retry/resume만으로 진행할 수 없어 Maestro 판단이 필요한 상태 |
| **Milestone** | 선택적인 진행 checkpoint. Goal의 필수 상위 계층이 아니며 여러 Task 또는 required 결과를 참조한다. |

Task 내부 ExecutionGraph·Node·NodeRun 계층은 사용하지 않는다. 대체된 명칭은 당시 Git 이력의
provenance로만 읽으며 현재 scheduler/admission parser로 해석하지 않는다.

```text
Goal의 업무 관계        → Task Graph
Task의 한 번의 전체 수행 → WorkflowRun
수행 전 등록한 업무      → WorkUnit
업무의 원 실행 근거      → Execution
현재 실행권             → Claim
이어갈 대화 문맥          → Studio Session
Agent의 실제 작업 loop   → AgentRun
모델 HTTP 호출 한 번     → Model Invocation
개별 도구 요청           → ToolCall
```

Session 없는 결정적 업무는 native operation과 receipt로 연결한다. Placeholder Session·AgentRun은
만들지 않는다. Room 대화에 Goal/Task/WorkUnit을 요구하지 않는다.

## Agent와 협업

| 용어 | 의미 |
| --- | --- |
| **Role** | Agent의 직종과 책임. Implementer, Reviewer, Challenger 등이 있다. |
| **Role Contract** | 해당 Role이 지켜야 하는 자연어·기계 정책. 본문 파일 이름은 `agent.md`다. |
| **Agent** | 하나의 Role, Skill, Tool authority와 model 요구 정책을 가진 실제 직원 |
| **Skill** | 모델이 특정 일을 수행하는 방법·지식·절차·참고 자료 묶음 |
| **Tool** | 모델이 호출할 수 있는 구조화된 기능 |
| **Tool Authority** | Agent가 원칙적으로 사용할 수 있는 최대 Tool 범위. 실제 프로세스 격리 보장과는 구분한다. |
| **Run Manifest** | Studio가 기록하는 실행 evidence bundle. Immutable admission snapshot, append-only 실행 evidence와 immutable terminal summary로 나누며 Flow는 업무 execution에서 참조한다. |
| **Room** | 사용자와 여러 Agent가 협업하는 durable 공간 |
| **Room Request** | Studio가 보존하는 승인된 Room 실행 요청. Stable request ID, trigger journal event, scope와 승인 provenance를 가진다. |
| **Execution Origin** | Agent Run이 시작된 출처. WorkExecution 또는 Room Request 중 정확히 하나이며 권한·예산·결과 정산 경계를 결정한다. |
| **Session** | 이어갈 대화 문맥의 identity. Studio가 Session/ledger를 보존하고 Flow가 Run·purpose·ContextKey별 선택 CAS를 소유한다. |
| **ContextKey** | 구현·fix의 branch/work-family 또는 exact review 업무를 구별하는 선택 key. Session purpose 하나만으로 문맥을 고르지 않는다. |
| **Agent Lane** | 특정 Agent가 하나의 Room에서 유지하는 독립 문맥과 실행 lineage |
| **Shared Board** | Room 참여자들이 명시적으로 공유한 결정, 질문, note와 Artifact |
| **Agent Run** | Studio가 한 Agent에게 승인된 작업 요청을 수행시키는 전체 loop. 업무 execution 또는 Room Request에 연결되며 여러 Model Invocation과 Agent Step을 포함할 수 있다. |
| **Agent Step** | model output, Tool 실행과 결과 반영으로 이어지는 한 행동 주기. 기본적으로 관측값이며 완료 판정 그 자체가 아니다. |
| **Model Invocation** | Agent가 provider model을 실제로 한 번 호출한 실행 |
| **Continuation Handle** | provider가 제공한 response, conversation 또는 session identity. Agent Lane을 최적화하기 위한 선택적 내부 자산이다. |
| **Execution Budget** | Agent Run에 명시적으로 적용되는 token·비용 자원 정책. 경과시간과 Step 수는 관측값이며 실행 상한이 아니다 |
| **Progress Lease** | Studio가 기계적으로 관찰한 진전이 있을 때 자동 갱신하는 Agent Run의 실행 구간 |
| **Budget Exhaustion** | 명시된 실행 예산이 소진된 상태. 의미적 작업 실패와 구분하며 checkpoint와 resumability를 가진다. |

Room은 provider-native session이 아니다. 하나의 Room에 여러 Agent가 참여할 수 있고, 각 Agent Lane은 서로 다른 provider/model과 Continuation Handle을 사용할 수 있다.

관리형 Agent Run에는 step ceiling이 없다. Studio나 Provider Adapter가 `20`, `50` 같은 작은 숨은 기본값을 추가하지 않는다. Context window의 수용 한도와 누적 실행 budget은 별도 제약이다. 자세한 정본은 [Agent Run 진행과 예산 정책](agent-run-budget.md)과 [Context admission 계약](context-and-compaction.md#현재-context-admission과-resume)이다.

## 대화 protocol

| 용어 | 의미 |
| --- | --- |
| **Brainstorm / Explore** | 평가를 유보하고 가능성과 대안을 넓히는 대화 protocol |
| **Grill / Challenge** | 가정·모순·누락·실패 가능성을 공격적으로 검토하는 대화 protocol |
| **Synthesize** | 대화 결과를 Goal, Task, Decision과 열린 질문으로 구조화하는 protocol |
| **Publish** | 사용자의 승인 또는 trusted policy 뒤 draft를 Flow의 정식 Goal·Task Graph로 등록하는 protocol |
| **Challenger** | Grill/Challenge를 수행하는 Agent Role |
| **Facilitator** | Room 진행, turn 조정과 사용자 의도 정리를 맡는 Agent Role |

Brainstorm과 Grill은 별도 subsystem이 아니라 Bridge가 노출하고 Studio가 실행하는 Room protocol이다.

## Context와 기억

| 용어 | 의미 |
| --- | --- |
| **Room Journal** | Room의 원본 message, event, decision과 Artifact reference를 append-only로 보존하는 정본 |
| **Context View** | 특정 Agent Lane이 현재 model에 전달하기 위해 사용하는 compacted projection |
| **Context Pager** | high-water에서 오래된 완결 segment를 기계적으로 page-out해 context window를 확보하는 구성 요소 |
| **Context Resolver** | exact reference, Graph/Artifact lineage, FTS/BM25와 embedding을 이용해 관련 원본 segment를 기계적으로 선택하는 구성 요소 |
| **Context Composer** | Role Contract, Skill, Tool, protected state, retrieved segment와 최근 대화를 provider envelope로 조립하는 구성 요소 |
| **Archive Segment** | Room Journal의 안정된 sequence 범위, hash, 관계 metadata와 원본 위치를 가진 검색 단위 |
| **Semantic Enrichment** | 검색 품질을 높이기 위한 선택적 label·embedding·reranking metadata. 컴팩션의 필수 단계가 아니다. |

## 자가개선과 Plugin

| 용어 | 의미 |
| --- | --- |
| **Improvement Analyst** | 실행을 관찰·진단·분석하고 Improvement Proposal을 제출하는 Agent. 직접 구현하거나 정본을 변경하지 않는다. |
| **Improvement Proposal** | 반복 패턴, 근거, 진단, 예상 효과와 제안 Goal·Task를 담은 Artifact |
| **Pattern Mining** | 여러 번 재사용되는 유용한 수행 패턴을 Skill 후보로 발견하는 분석 |
| **Failure Analysis** | 반복되는 실패·낭비를 기존 Skill, 계약, Tool, routing, Graph 또는 source 개선 후보로 분류하는 분석 |
| **Flow Mining** | 반복되는 업무/결과 경로를 workflow template 후보로 발견하는 분석 |
| **Plugin** | 외부에서 설치되는 확장 패키지 |
| **Plugin Host** | Plugin Manager 내부에서 외부 Plugin을 permission-scoped process 또는 runtime으로 실행하는 부품 |

Provider Adapter, Workspace Service, SQLite Store, Git Executor와 Flow 업무 scheduler는 내부 구현이며 Plugin이 아니다.

## 정본 owner

| 정본 | owner |
| --- | --- |
| Goal, Task Graph와 Graph Revision | Flow |
| WorkflowRun, 등록 WorkUnit·결과 조건, 불변 execution origin·observation·accepted 결과 | Flow |
| Ready 업무, current claim·retry 근거·required 합류, token allocation과 integration policy | Flow |
| 병렬 Task claim, target ref별 통합 예약과 candidate/review/gate/publish binding | Flow |
| 업무 결과/Artifact·CompletionCheckpoint 수락과 command/result receipt, ContextKey별 Session 선택 | Flow |
| Agent, Role, Role Contract와 Role Skill | Crew |
| Skill, Agent Tool Authority와 기본 실행 성향 | Crew |
| Room, Room Request, Agent Lane, Session/ledger, Room draft와 Room Journal | Studio |
| provider/model/account와 Model Invocation | Studio |
| Agent Run, Run Manifest, Progress Lease, checkpoint와 budget 집행 | Studio |
| Room Request의 Project/Crew policy 범위 내 budget resolve | Studio |
| Context Paging, retrieval, composition과 prefix cache | Studio |
| Tool 호출 loop와 실제 internal capability 실행 | Studio |
| Task별 workspace, 3-way candidate 준비와 검증된 commit의 실제 Git publish | Studio |
| 외부 Plugin 설치, version, permission과 host | Plugin Manager |
| Chat·draft UI, 사용자 승인 전달과 read projection | Bridge |
| process lifecycle과 정상 정책 소진 뒤 exceptional incident authority | Maestro |
| 기계적 merge로 해결되지 않은 integration conflict의 복구 지휘 | Maestro |

## 하드 소유권 규칙

1. Flow만 Goal·Task·Task Graph·WorkflowRun과 등록 업무의 진행·결과 수락을 변경한다. 원 execution origin은 불변이고 현재 claim은 별도로 관리한다.
2. Crew만 Agent, Role Contract, Skill과 Tool Authority 정본을 변경한다.
3. Studio만 Room, Agent Lane, Context View, Agent Run과 Model Invocation 실행 정본을 변경한다.
4. Maestro만 Bridge process를 시작·중지·교체하고 exceptional Graph repair를 지시한다.
5. Bridge는 정본을 합성하지 않고 owner의 projection을 표시하며 command를 전달한다.
6. Plugin은 Flow, Crew 또는 Studio의 DB를 직접 수정하지 않는다.
7. Agent는 결과와 proposal을 제출할 뿐 Graph, Skill registry, 권한 또는 merge 정본을 직접 변경하지 않는다.
8. 하나의 사실에 writer를 둘 이상 두지 않는다.
9. subsystem 간 호출은 초기에는 in-process일 수 있지만 stable domain contract를 통해서만 수행한다.
10. 내부 package 이름이나 persistence가 바뀌어도 외부 domain verb와 identity는 보존할 수 있게 한다.
11. Agent Step 수는 telemetry이며 실행 상한으로 사용하지 않는다. 명시적인 토큰·비용 자원 예산과 출처는 Run Manifest에 남긴다.

세부 진행·결과 조건은 [WorkflowRun 실행 모델](graph-execution.md), Session 선택·workspace·
누적 회계는 [업무 배정과 Session](work-session.md), native receipt·늦은 정산·저장 활성화는
[단일 실행·복구 계약](execution-recovery-contract.md)을 따른다. Studio의 Room origin은 별도 사용자
dispatch/publish 연결 범위를 앞당기지 않는다. Maestro의 복구 지휘는 Flow write나 Studio Git 실행을 대신하지 않는다.
