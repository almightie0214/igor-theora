# Bridge와 Goal 작성

> 상태: 초기 architecture authority

Bridge는 Igor Theora의 사용자-facing application shell이다. 단순 Web UI가 아니라 사용자, Room, Goal·Task draft와 내부 subsystem을 연결하는 입구다.

```text
사용자
↕
Bridge
↕
Flow / Crew / Studio / Plugin Manager
```

Bridge는 owner의 정본을 직접 만들거나 추정하지 않는다. Chat과 draft를 제공하고 typed command를 각 owner에 전달한다.

## Bridge가 제공하는 Surface

### Design Surface

```text
Chat
Brainstorm / Explore
Grill / Challenge
Goal Draft
Task Graph Draft
Decision과 Open Question
Publish
```

### Execution Surface

```text
Goal / Task Graph
Execution Graph
ready / running / blocked / terminal Node
NodeRun과 Artifact
연결된 Room과 Agent Lane
review/fix/integration 상태
```

### Operations Surface

```text
Maestro process/incident
Bridge restart
stuck/exhausted 상태
provider/model/account usage
resource와 integration queue
```

### Improvement Surface

```text
Improvement Proposal
Pattern Mining / Failure Analysis / Flow Mining evidence
Goal·Task 후보
GitHub Issue 후보
```

### Plugin Surface

```text
외부 Plugin 검색·설치·업데이트
permission과 trust
Project activation
Plugin Host 상태
```

`Surface`는 Bridge가 제공하는 UI 구역의 이름이며 최상위 subsystem 이름은 Bridge다.

## Bridge Chat은 Room이다

Bridge가 별도의 chat lifecycle과 transcript store를 만들지 않는다.

```text
Bridge에서 새 채팅 생성
→ Studio에 Design Room 생성
→ 사용자와 Agent가 Room에 참여
→ Bridge는 Room Journal projection을 표시
```

이렇게 해야 Chat에서 시작한 논의가 Agent 협업, Goal Draft, Task Graph와 분리되지 않는다.

Bridge는 Room Journal의 write owner가 아니며 Studio의 Room command를 호출한다.

### Publish 전 Agent 실행

Design Room은 Goal/Task를 publish하기 전에도 Agent를 호출할 수 있다. Studio의 Agent Run은 NodeRun 또는 승인된 Room 요청 중 하나를 출처로 사용한다. Room request ID와 trigger journal event를 durable하게 연결하고, 같은 요청의 재전송을 새 실행으로 오인하지 않는다.

Room 요청에도 Crew authority, Project policy, request scope, budget, context admission과 effect reconciliation을 적용한다. Bridge는 별도 model/Tool loop를 만들지 않으며 Chat을 위해 placeholder Flow Node를 생성하지 않는다. 실행 결과·대기·suspend는 Studio의 Room projection으로 표시한다.

실행 출처의 정본은 [Agent와 Studio Runtime](agents-and-runtime.md#agent-run과-실행-출처), 예산은 [Agent Run 진행과 예산](agent-run-budget.md)을 따른다. B4는 공통 실행 계약과 NodeRun 기반 loop를 먼저 만들고, 사용자-facing Room request dispatch와 publish 연결은 C3 범위다.

## 회사의 증원 승인과 직접 보고

Bridge는 이미 publish된 업무에서 선임/후임이 제출한 증원 요청을 회사의 승인 경로로 연결한다. Project decision policy 안에서 필요성, 역할·scope와 재산정 예산을 판단하며 허용 범위를 넘으면 사용자에게 올린다. Flow가 request/approval/budget/업무 Graph의 정본을 기록하고 Crew와 Studio가 승인된 Agent를 resolve·실행한다.

선임이 요청했다고 곧바로 spawn하지 않는다. 후임의 재위임도 승인과 예산 재산정이 필요하다. 최초 선임 포함 depth 3을 상한으로 하며 depth별 고정 인원 수를 두지 않는다. 후임은 선임에게 기본 보고하면서 예산·scope 변경, 선임 응답 불가 또는 지시 충돌을 회사에 직접 보고할 수 있다.

승인 모델이 필요하면 기존 Crew Coordinator와 Studio runtime을 사용한다. Bridge는 별도 Agent loop나 Flow 예산 table writer를 만들지 않으며 승인 provenance를 typed command로 전달한다. 같은 보고/event/result를 선임과 회사 projection이 참조한다.

B5에는 최소 증원 command·판정·projection을 포함한다. 전체 C3 Design Room을 먼저 구현하지 않는다. 정본과 depth·budget·실행 수명·Graph 계약은 [Agent 증원과 업무 위임](agent-staffing-and-delegation.md)을 따른다.

## Brainstorm과 Grill의 차이

### Brainstorm / Explore

가능성을 넓히는 단계다.

```text
또 어떤 방법이 있는가?
다른 구조는 가능한가?
기존 제약을 바꾸면 무엇이 가능한가?
```

기본 태도:

- 성급하게 평가하지 않는다.
- 선택지와 관점을 늘린다.
- 서로 다른 Agent의 아이디어를 병렬로 받을 수 있다.

주요 Agent:

```text
Facilitator
Ideator
Researcher
Domain Specialist
```

### Grill / Challenge

이미 나온 아이디어와 draft의 약점을 찾는 단계다.

```text
왜 이 선택이 맞는가?
숨은 가정은 무엇인가?
반례와 실패 경로는 무엇인가?
A에서 B로 가려면 C가 빠진 것 아닌가?
완료 조건이 실제로 판정 가능한가?
```

기본 태도:

- 적극적으로 의심한다.
- 이미 답한 질문을 중복하지 않는다.
- 해결되지 않은 취약점을 추적한다.

주요 Agent:

```text
Challenger
Architecture Reviewer
Security/Domain Specialist
```

둘은 경쟁 기능이 아니라 이어지는 사고 protocol이다.

```text
Explore
→ Synthesize
→ Challenge
→ Revise
→ Publish
```

필요하면 여러 번 왕복할 수 있지만 모든 대화 turn을 Execution Graph Node로 만들지는 않는다.

## Design Room

기본 Design Room 참여자:

```text
사용자
Facilitator
Challenger
Goal Architect
optional Researcher
optional Domain Specialist
```

### Facilitator

- 사용자의 의도와 범위를 정리한다.
- Explore와 Challenge의 순서를 조절한다.
- 이미 답한 질문과 열린 질문을 구분한다.
- 필요할 때 다른 Agent turn을 요청한다.

### Challenger

- 가정, 모순, 누락과 위험을 압박한다.
- 질문을 제출하고 답변 뒤 남은 취약점을 갱신한다.
- Goal이나 Task 정본을 직접 publish하지 않는다.

### Goal Architect

- 대화와 Shared Board를 Goal Draft와 Task Graph Draft로 구조화한다.
- 사용자의 목적을 임의로 확대하지 않는다.
- Decision, rejected option과 open question을 분리한다.

## 공유 Artifact

대화 전체가 Goal 정본이 되지 않는다. 중요한 결과를 구조화된 협업 산출물로 만든다.

```text
Problem Statement
Goal Draft
Constraint Set
Decision Log
Rejected Options
Open Questions
Task Graph Draft
Risk Register
Improvement Proposal
```

Publish 전 draft는 Studio의 Room/shared record이며 source Room, message/segment range, producer Agent/Agent Run과 digest를 가리킨다. 이를 NodeRun이 생성한 Flow-owned output Artifact와 혼동하지 않는다. Draft를 만들기 위해 가짜 producer NodeRun을 발급하지 않는다.

Publish는 승인된 draft의 정확한 내용과 source reference를 Flow command로 전달하는 경계다. B2는 NodeRun output만 Artifact로 수락하고 외부 seed Artifact를 지원하지 않는다는 계약을 유지한다. C3는 Room draft를 Goal/Task publish input으로 연결하며 draft row를 Flow Artifact table에 직접 복사하지 않는다.

## Goal

Goal은 사용자가 도달하려는 상위 결과다.

좋은 Goal은 다음을 가진다.

```text
objective
constraints
completion conditions
scope / non-goals
owner Project
source Room and decisions
```

Mission이라는 용어는 사용하지 않는다. `Milestone`은 Goal 아래의 선택적 checkpoint이며 Goal의 필수 상위 계층이 아니다.

## Task

Task는 Goal을 이루기 위한 사람·Agent 관점의 작업 명세다.

```text
objective
inputs and expected outputs
completion condition
dependencies
write/resource hints
execution template
priority
source Goal revision
```

Task와 execution Node는 다르다.

```text
Task: Context Paging 구현

Execution Subgraph:
Implement
→ Prepare Integration
→ Structural Gate / Review
→ 필요 시 Fix와 새 Prepare / Gate / Review
→ Publish Integration
```

## Publish 경계

Agent가 만든 Goal/Task Draft는 정본이 아니다.

```text
Design Room
→ Goal Draft + Task Graph Draft
→ 사용자 또는 trusted policy 승인
→ Bridge가 publish command
→ Flow가 새 Goal/Task Graph Revision 생성
```

사용자 승인 mode:

### Manual

UI 또는 명시적 자연어 승인 뒤 publish한다.

### Trusted Room

해당 Room에서 “이대로 등록”, “진행해” 같은 명시적 발언을 publish authorization으로 사용할 수 있다.

### Automatic Intake

정해진 source의 Improvement Proposal 같은 draft를 Inbox에 자동 등록한다. 바로 실행 Graph에 넣는 것과는 구분한다.

승인은 사용자/정책 provenance와 해당 draft revision/digest에 연결한다. 승인 뒤 바뀐 draft나 Agent가 인용한 발언을 새 publish authorization으로 간주하지 않는다. Bridge의 optimistic UI가 owner receipt보다 먼저 Goal이나 Task를 authoritative하게 표시하지 않는다.

## 기존 Task 직접 입력

Bootstrap 입력기, 사용자 CLI/API와 test fixture도 Flow의 canonical Goal/Task publish command로 수렴한다. 편의를 이유로 외부 producer가 Flow table에 Task를 직접 seed하는 예외는 두지 않는다.

- 최초 생성부터 Graph validation, project scope, stable key와 command idempotency를 적용한다.
- Goal/Task/Graph, event와 receipt는 Flow transaction으로 함께 저장한다.
- 외부 producer는 state, NodeRun, Artifact 수락과 merge 결과를 직접 수정하지 않는다.
- Seed helper가 필요하면 Flow command를 호출하는 얇은 입력 adapter로 만든다.

M3/B2에서는 test harness가 이 경계를 검증한다. 이 문구가 B2에 사용자 CLI/API, Room publish나 direct DB seed를 추가하라는 요구는 아니다.

## Room과 Execution Graph 연결

Goal/Task publish 뒤에도 source Design Room reference를 유지한다.

Execution Node는 다음 Room policy를 요청할 수 있다.

```text
reuse source Room
new Execution Room
fork source decisions only
isolated Review Room
```

사용자는 Execution Surface에서 Node를 선택해 관련 Room과 Agent Lane으로 이동할 수 있어야 한다.

## Grilling 강도

사용자 경험을 위해 Challenge protocol 강도를 조절한다.

```text
light
standard
aggressive
final-gate-only
```

- `light`: 치명적인 모순만 질문
- `standard`: 주요 가정과 완료 조건 검토
- `aggressive`: 반례, 운영·복구·권한까지 폭넓게 압박
- `final-gate-only`: draft publish 직전에 한 번 독립 검토

강도는 질문 수를 무제한 늘리는 permission이 아니다. 이미 답한 항목, accepted decision과 사용자 피로를 Context에 반영한다.

## Bridge와 compaction

Bridge UI는 원본 Room Journal을 페이지네이션한다. 사용자 화면의 history를 삭제하거나 요약해서 대체하지 않는다.

모델 context를 사용하는 Facilitator, Challenger와 Goal Architect의 Agent Lane은 Studio의 기계적 Context Paging과 Resolver를 사용한다.

```text
Bridge chat history
= 원본 Room Journal projection

Agent context
= Agent Lane별 Context View
```

## Bridge가 하지 않는 일

- Goal/Task Graph DB 직접 update
- Agent, Skill 또는 Tool Authority 수정
- provider/model 직접 호출
- Context compaction 자체 수행
- NodeRun 성공·실패 판정
- Git merge
- process restart
- external Plugin process 직접 실행

## 초기 구현 범위

Self-hosting critical path 뒤 다음 순서로 구현한다.

```text
1. Room message UI/API
2. Facilitator 단일 Agent Chat과 Room request dispatch
3. Challenger 호출과 Challenge mode
4. Goal Draft / Task Graph Draft
5. 사용자 publish
6. Flow Graph projection
7. 다중 Agent Lane tab과 Shared Board
```
