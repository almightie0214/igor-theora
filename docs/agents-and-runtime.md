# Agent와 Studio Runtime

> 상태: 초기 architecture authority

Crew는 **누가 어떤 역할·기술·권한으로 일하는가**를 관리하고, Studio는 **그 Agent가 어떤 Room, context, model, Tool과 workspace로 실제 작업하는가**를 관리한다.

```text
Crew
= 직원과 역량

Studio
= 직원이 일하는 공간·모델·도구·작업 환경
```

## Crew 책임

Crew는 다음 정본을 소유한다.

```text
Agent
Role
Role Contract / agent.md
Agent Profile
Skill
Tool Authority
```

Crew가 소유하지 않는 것:

```text
Room transcript
provider HTTP request
model continuation
NodeRun lifecycle
Graph routing
workspace와 Git operation
```

## Role과 Agent

Role은 직종이고 Agent는 실제 직원이다.

```text
Role: Reviewer

Agents:
- general-reviewer
- architecture-reviewer
- security-reviewer
```

같은 Role의 Agent라도 고유 Skill, Tool Authority, model requirement와 context policy가 다를 수 있다.

초기 Role 후보:

```text
Facilitator
Challenger
Goal Architect
Planner
Implementer
Reviewer
Fixer
Coordinator
Maestro Conductor
Failure Analyst
Improvement Analyst
Skill Author
```

모든 Role을 처음부터 구현하지 않는다. 초기 self-hosting에는 Implementer, Reviewer, Fixer와 최소 Facilitator만 필요하다.

## 역할별 `agent.md`

거대한 프로젝트 공통 계약을 모든 Agent에게 주입하지 않는다. 각 Role은 자기 작업에 필요한 계약만 가진다.

```text
roles/
├─ implementer/agent.md
├─ reviewer/agent.md
├─ fixer/agent.md
├─ facilitator/agent.md
├─ challenger/agent.md
├─ goal-architect/agent.md
├─ maestro-conductor/agent.md
└─ improvement-analyst/agent.md
```

Role Contract는 두 면을 가진다.

### 자연어 계약

모델이 읽는 책임, 절차와 금지사항이다.

예: Reviewer

```text
- Task와 exact candidate를 독립적으로 검토한다.
- Implementer의 자기 보고를 사실로 간주하지 않는다.
- 코드를 수정하지 않는다.
- structured finding과 verdict만 제출한다.
```

### Machine policy

Studio가 실제로 강제하는 권한과 input/output 경계다.

```text
허용:
- workspace.read
- workspace.diff
- review.submit

금지:
- workspace.write
- git.commit
- git.merge
- graph.apply
```

자연어 계약을 모델이 무시해도 Machine policy가 실제 write를 막아야 한다.

## Agent Profile

Agent Profile은 다음을 묶는다.

```text
Role와 Role Contract
공통·Role·Agent 고유 Skill
Tool Authority
model capability requirement와 선호
context policy
budget policy
output contract
```

Profile은 영속 설정이고 NodeRun마다 다시 만들어지는 lifecycle 객체가 아니다. 특정 실행에서 실제 사용한 exact revision과 route는 Flow의 Run Manifest에 기록한다.

## Tool Authority

Tool 권한의 정본은 Session이나 Node가 아니라 Agent다.

```text
공통 Agent 권한
+ Role 기본 권한
+ Agent 고유 권한
- explicit deny
= Agent Tool Authority
```

실제 Model Invocation에서 노출되는 Tool은 Agent의 최대 권한보다 넓어질 수 없다.

```text
Agent Tool Authority
∩ Project policy
∩ Room visibility
∩ Node execution scope
∩ 활성 capability
= Effective Tool Set
```

Session, Room, Node와 Skill은 권한을 좁힐 수는 있지만 확대할 수 없다.

### 예시

| Agent Role | 주요 Tool |
| --- | --- |
| Implementer | workspace read/write, diff, process run, node result submit |
| Reviewer | workspace read/diff, review submit |
| Fixer | workspace read/write, process run, revised Artifact submit |
| Challenger | Room read, question/challenge submit |
| Improvement Analyst | execution evidence read, proposal/issue submit |
| Maestro Conductor | incident read, Graph revision command, task supersede/prerequisite request |

Integration과 merge는 일반 Agent Tool로 노출하지 않는다. Flow가 Integration Node를 결정하고 Studio의 internal Git executor를 호출한다.

## Skill

Skill은 ChatGPT/Codex의 Skill과 같은 개념이다.

```text
특정 일을 수행하는 절차
판단 기준
참고 지식과 문서
템플릿과 예시
선택적 script/resource
필요 capability
```

Skill은 Crew가 관리한다.

### Skill 범위

```text
Common Skill
- repository-navigation
- evidence-reading
- structured-reporting

Role Skill
- implementer/go-implementation
- reviewer/code-review
- planner/graph-decomposition

Agent-specific Skill
- 특정 Agent에게만 부여한 전문 절차

Project Skill
- 특정 repository에서만 유효한 지식과 방식
```

설치된 Skill 전체를 매 turn context에 넣지 않는다.

```text
Agent 기본 Skill
+ Role Skill
+ Node required Skill
+ 기계적 Skill routing
= 현재 작업의 Skill 후보
```

처음에는 Skill 이름, 설명과 trigger만 catalog로 제공하고 선택된 Skill의 본문만 Context Composer가 로드한다.

Skill은 Tool 권한을 추가하지 않는다. Skill이 capability를 요구할 수는 있지만 Agent Tool Authority에 없는 Tool을 얻게 만들 수 없다.

## Studio 책임

Studio는 다음을 소유한다.

```text
Room
Agent Lane
Room Journal
Context View
Context Paging와 retrieval
Provider Adapter
Model Catalog와 account
Model Invocation
Continuation Handle
Tool-call loop
Workspace, process와 Git execution
Usage와 prefix-cache lineage
```

Studio가 소유하지 않는 것:

```text
Agent의 Role과 최대 Tool Authority
Node 성공·실패와 다음 Edge
Goal·Task Graph
exceptional Graph redesign authority
```

## Room

Room은 사용자와 여러 Agent가 협업하는 durable 공간이다.

```text
Design Room
├─ 사용자
├─ Facilitator Lane
├─ Challenger Lane
├─ Goal Architect Lane
└─ Shared Board
```

한 Room의 참가자가 모두 같은 raw context를 받지는 않는다. 각 Agent는 자기 Lane을 가진다.

### Shared Board

명시적으로 공유되는 것:

```text
Decision
Open Question
Note
Goal/Task Draft
Artifact
상태 보고
```

다른 Agent의 private Lane transcript, provider raw artifact와 내부 draft는 자동 공유하지 않는다.

> 같은 Room은 같은 머릿속이 아니라 같은 회의실이다.

## Agent Lane

Agent Lane은 특정 Agent가 특정 Room에서 유지하는 durable 작업 문맥이다.

```text
Agent identity
Role Contract revision
Lane journal
Context View revisions
Model Invocation lineage
Continuation Handle
shared Artifact references
```

Agent Lane은 provider-native session보다 상위 개념이다. provider가 바뀌거나 native handle이 사라져도 Lane identity와 Room은 유지된다.

## Model Invocation

Model Invocation은 Agent가 model을 한 번 직접 호출한 실행이다.

```text
Agent Lane
├─ Invocation 1 / OpenAI model
├─ Invocation 2 / same Continuation Handle
└─ Invocation 3 / xAI model, portable context rebuild
```

Studio는 provider native CLI나 coding harness를 사용하지 않는다. 각 provider의 HTTP protocol을 직접 구현하고 canonical event와 Tool call로 정규화한다.

## Provider Adapter와 Model Catalog

Provider Adapter는 내부 source이며 Plugin이 아니다.

Studio가 관리할 capability 예:

```text
tool_call
parallel_tool_call
async_tool_call
mid_turn_steering
background_response
native_continuation
persisted_reasoning
structured_output
vision
reasoning_effort_change
```

Flow나 Crew는 provider 이름보다 capability requirement를 표현한다. 실제 provider/model/account route는 Studio가 model catalog와 account 상태를 보고 결정한다.

Provider-specific failure는 stable outcome class로 normalize해 Flow에 반환한다.

## Collaboration protocol

Studio는 Room 안에서 누가 언제 말하는지 Session Protocol을 실행할 수 있다.

### User-directed

사용자가 특정 Agent를 직접 호출한다.

### Facilitated

Facilitator가 다음 질문과 참여 Agent를 조정한다.

### Panel

여러 Agent가 독립적으로 답하고 Facilitator가 결과를 종합한다.

### Brainstorm / Explore

평가를 유보하고 선택지를 넓힌다.

### Grill / Challenge

가정, 누락, 모순, 실패 가능성을 압박한다.

### Incident Room

Maestro Conductor, Failure Analyst, Planner, 관련 Implementer와 사용자가 복구 방향을 논의한다.

Protocol은 대화 순서를 관리할 뿐 Graph outcome을 직접 결정하지 않는다.

## 독립 Reviewer

Reviewer는 기본적으로 실행 Room에서 필요한 Artifact만 fork한 별도 Room 또는 isolated Lane에서 수행한다.

포함:

```text
Task specification
acceptance
exact candidate tree/diff
필요 source
Reviewer Role Contract
```

제외:

```text
Implementer private Lane
구현자의 설계 합리화
이전 Reviewer의 결론
“완료했다”는 자기 보고
```

Reviewer가 같은 상위 Room에 보이더라도 Context Resolver가 private Lane을 열람시키지 않는다.

## Fix 경로

두 경로를 모두 지원한다.

### 원 Implementer가 수정

```text
Review Findings
→ 기존 Implementer Agent Lane resume
```

작은 국소 finding과 구현 문맥이 유용한 경우에 적합하다.

### 독립 Fixer가 수정

```text
Review Findings
→ isolated Fix Room
→ Fixer Agent
```

구조적 결함, 반복 실패, 오염된 context 또는 다른 관점이 필요한 경우에 적합하다.

Reviewer가 직접 수정하는 경로는 두지 않는다.

## Run Manifest

각 NodeRun에는 실제 실행 설정을 immutable하게 기록한다.

```text
Agent와 Agent Profile revision
Role Contract digest
사용한 Skill revision
Effective Tool Set와 authority digest
Room / Agent Lane
provider / model / account
Context View와 source ranges
input Artifact
output Artifact
Continuation Handle 사용 여부
execution tendency와 resolved budget source
step cap의 명시값 또는 unset
Agent Step / Model Invocation / ToolCall 수
Progress Lease와 checkpoint references
budget exhaustion과 resumability
usage와 cache lineage
```

Run Manifest는 과거 실행을 설명하는 evidence이며 별도 lifecycle owner가 아니다.

## Agent-turn async

한 Model Invocation 안에서 provider가 async Tool calling을 지원하면 Studio는 pending Tool을 관리하면서 model이 독립 작업을 계속하게 할 수 있다.

```text
Tool A running
Tool B completed
model reasoning continues
Tool A result returns with original call identity
```

pending Tool의 durable state, 중복 실행 방지와 result delivery는 Studio 책임이다. provider-native async는 Flow의 Node/Edge와 독립적인 내부 최적화다.

## Agent Run과 행동 예산

Agent Run은 특정 Agent가 하나의 NodeRun 책임을 완료하기 위해 이어가는 전체 작업 loop다. 하나의 Agent Run은 여러 Model Invocation과 Agent Step을 포함할 수 있다.

```text
NodeRun
└─ Agent Run
   ├─ Model Invocation
   ├─ ToolCall / ToolResult
   └─ 다음 Model Invocation
```

관리형 Implementer, Reviewer와 Fixer에는 작은 전역 `max_steps` 기본값을 두지 않는다. 미지정 step ceiling은 count-unbounded를 의미하며, Studio나 Provider Adapter가 임의로 `20`, `50` 같은 값으로 바꾸지 않는다.

Step 수는 telemetry와 no-progress detection에 사용한다. 진전하는 작업은 durable checkpoint와 Progress Lease의 기계적 자동 갱신으로 계속할 수 있다. 명시적인 token·비용·시간·step 예산이 소진된 경우에도 의미적 작업 실패와 구분하고, checkpoint·remaining work·resumability를 Flow에 반환한다.

자세한 정본은 [Agent Run 진행과 예산 정책](agent-run-budget.md)이다.
