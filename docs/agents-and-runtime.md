# Agent와 Studio Runtime

> 상태: 초기 architecture authority

응답 처리·중단·효과/계량/현재 실행권의 공통 의미와 전환은
[단일 실행·복구 계약](execution-recovery-contract.md)을 따른다. #344의 Tool 처리·정의,
#345의 Role 제출 교정·공통 중단과 #346–347의 retry/fence는 현재 Studio/Flow 경로에 연결한다. 실행 briefing은
Flow/Crew/Studio의 owner query와 기존 API/UI projection을 사용하며 private Lane/context나 권한 원본을 복제하지 않는다. #343은 아래 Crew/Studio 소유권과 현재 Role 주입 계약을 변경하지 않는다.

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

같은 Role의 Agent는 같은 Skill과 직무 출력 계약을 사용한다. Agent는 지속적인 정체성이며 Tool Authority는 Agent별로 좁힐 수 있다. 모델·추론 설정이나 세션 변경은 Agent 정체성을 바꾸지 않는다.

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

모든 Role을 처음부터 구현하지 않는다. 초기 self-hosting에는 Implementer, Reviewer, Fixer와 B6의 integration conflict를 다루는 최소 Maestro Conductor가 필요하다. 사용자 Design Room의 Facilitator와 일반 incident 역할 확장은 각각 C3/C4에서 연결한다.
현재 Conductor의 conflict·같은 Task prerequisite·일반 업무 중단 조사 계약은 [역할 원문](../roles/maestro-conductor/agent.md)을
따른다. 일반 조사는 Flow의 승인된 실행 정책과 같은 scheduler를 사용하며, 입력 원문 조회는 Crew가 허용한 `source.read`로 한정한다.

독립 Reviewer는 Flow가 정식 Review Node에 배정하는 Agent이며 Implementer의 sub-agent가 아니다. 회사의 증원 승인·Coordinator 판단·재위임은 [B7 이후 위임 확장](agent-staffing-and-delegation.md)으로 분리한다. 해당 기능 없이도 bootstrap의 독립 review와 병렬 Task 실행은 제공한다.

## 역할별 `agent.md`

거대한 프로젝트 공통 계약을 모든 Agent에게 주입하지 않는다. 각 Role은 자기 작업에 필요한 계약만 가진다.

저장소 개발의 공통 판단 원칙은 [루트 AGENTS.md](../AGENTS.md#설계구현검토의-공통-판단-원칙)에 한 번 둔다.
Implementer·Reviewer·Fixer는 Role 입력에 그 원문이 없으면 노출된 `workspace.read`로 읽는다.
Reviewer는 exact candidate에서 읽으며, 읽은 문서나 구현자 설명이 현재 실행 권한을 확대하지 않는다.
설계 담당의 적용 지점은 [공통 Task 명세](bridge-and-goal-authoring.md#공통-task-명세-골격)이며 별도 Planner Role을 요구하지 않는다.

현재 전달 경로는 Crew의 `LoadRoleContracts` → 게시된 Role snapshot → Studio의 모델 입력이다.
Role 원문은 포함되지만 AGENTS 원문이나 Markdown 링크의 대상이 자동으로 펼쳐지는 것은 아니다.
새 Project 초기화는 저장소의 Role을 읽고, 기존 Project는 게시된 Crew snapshot을 사용하므로 파일 수정만으로
기존 Run의 지침이 교체되지는 않는다. 기존 Project에 적용하려면 Crew의 Role 게시 경로로 반영하고
이후 admission에서 사용한다. 문서 대조·입력 fixture와 실제 Agent의 판단 결과는 별도 근거로 기록한다.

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

자연어 계약을 모델이 무시해도 Machine policy가 실제 write를 막아야 한다. 이 보장은 Tool 이름 필터만으로 성립하지 않으며 아래 실행 권한 경계에서 지원 프로필과 실제 강제 범위를 함께 정한다.

## Agent와 Role 설정

별도 Profile 계층은 없다. Role은 출력 계약·model capability 요구·Skill을 소유하고,
Agent는 ID·Role reference·Tool 정책을 가진다. 이번 목표·입력·수용 조건은 Flow 업무에 둔다.
Role의 Skill catalog와 선택된 body는 Crew 설정에서 한 번 고정한다. 같은 Role의 Agent별
Skill 변형은 없으며, Common/Project Skill도 Role에 적용한 같은 resolution을 공유한다.

Studio admission은 exact Agent·Role·Skill·권한·모델 설정의 Crew snapshot을 보존한다.
실제 route와 사용 이력은 append-only evidence다. 설정 변경은 과거 snapshot을 다시 쓰지 않는다.
사용되지 않던 Tendency enum은 제거했으며 실행 budget·Progress Lease의 독립 정책은 유지한다.

## Tool Authority

Tool 권한의 정본은 Session이나 Node가 아니라 Agent다.

```text
공통 Agent 권한
+ Role 기본 권한
+ Agent 고유 권한
- explicit deny
= Agent Tool Authority
```

실제 Model Invocation에서 노출되는 Tool은 Crew가 인정한 권한과 최초 위임 상한보다 넓어질 수 없다.

```text
(Agent Tool Authority + Crew의 해당 업무에 유효한 임시 grant)
∩ Project policy
∩ Room visibility
∩ Execution origin scope
∩ 활성 capability
= Effective Tool Set
```

Execution origin scope는 NodeRun 실행에서는 Node execution scope, Room 요청 실행에서는 승인된 Room request scope다. Session, Room, Node와 Skill은 권한을 좁힐 수는 있지만 확대할 수 없다.

업무 한정 grant는 [Crew runtime의 임시 Tool 계약](crew-runtime.md#업무-한정-임시-tool)에 따른다.
Crew가 현재 Role·명시적 deny·최초 사용자/host 상한을 검사하며 Maestro 판단을 거치지 않는다.
Studio는 추가 Tool admission을 append-only로 보존하고 다음 모델 호출에 새 보호 문맥을 연결한다.
기존 admission과 Agent 기본 권한은 변경하지 않으며 실제 사용 직전에 다시 유효성을 검사한다.

### 예시

| Agent Role | 주요 Tool |
| --- | --- |
| Implementer | workspace read/write, diff, process run, node result submit |
| Reviewer | workspace read/diff, `context.search`, historical `source.read`, review submit |
| Fixer | workspace read/write, process run, revised Artifact submit |
| Challenger | Room read, question/challenge submit |
| Improvement Analyst | execution evidence read, proposal/issue submit |
| Maestro Conductor (bootstrap) | incident/workspace read, diff, structured repair proposal |

최소 Conductor는 [Crew 계약](crew-conductor.md)에 따라 분석과 제안만 수행한다.
현재 같은 Task prerequisite 설계도 승인된 입력의 제안이며 Graph write 권한이 아니다.
일반 Task supersede/Graph redesign도 Agent Tool로 자가 승인하지 않는다.

Integration과 merge는 일반 Agent Tool로 노출하지 않는다. Flow가 Prepare/Publish Integration Node를 결정하고 Studio의 internal Git executor를 호출한다. Maestro는 conflict 복구를 지휘하며 target ref를 직접 수정하거나 Reviewer pass를 발급하지 않는다.

Studio의 Git executor는 stdout만 상태·OID·경로·object payload로 해석한다. 성공한 명령의 stderr 경고도 `studio_git_diagnostic` 로그로 보존하며, 실패는 원래 exit error와 stdout/stderr 진단을 함께 반환한다. Bridge process에서는 같은 spawn identity를 가진 JSON 로그에 기록한다. 사용자 Git 설정의 경고를 숨기거나 경고를 dirty 상태로 취급하지 않는다.

### 실행 권한 경계

Tool 노출, workspace 분리와 OS 권한 격리는 서로 다른 보장이다. `process.run`으로 실행한 shell, interpreter, Git, Skill script와 자식 프로세스도 같은 권한 검토 대상이다. Tool 목록에서 `git.merge`를 제외하거나 Task별 worktree를 만들었다는 이유만으로 integration ref와 runtime DB가 보호됐다고 판단하지 않는다.

실제 프로세스 실행의 지원 platform별 프로필, revision, Project 승인 receipt, 강제 수단, 잔여 위험과 검증 fixture는 [Process 실행 프로필 ADR](decisions/process-execution-profiles.md)이 정한다. 후속 executor는 이 지원표만 구현하며 native 검증 전에는 활성화하지 않는다.

- **격리 실행:** Agent 코드의 쓰기 범위는 할당된 workspace와 scratch로 제한한다. Flow/Crew/Studio DB, 권한 설정, 다른 실행의 workspace, integration ref와 credential은 그 범위 밖에 둔다. 직접 Tool 호출뿐 아니라 자식 프로세스와 우회 경로에서도 제한이 유지되어야 한다. Git metadata, ref와 설정의 공유 범위도 검사한다.
- **Trusted-local 실행:** 강제 격리를 제공하지 않는 bootstrap 프로필은 Project 운영자의 명시적 승인을 요구한다. 실행 코드가 호스트 사용자 권한에 접근할 수 있다는 잔여 위험과 profile revision을 admission manifest에 남긴다. 이를 sandbox나 적대적 코드에 대한 write 차단으로 표시하지 않는다. 미선택 또는 지원하지 않는 프로필로 조용히 fallback하지 않는다.

어느 프로필에서도 Studio Tool broker는 Effective Tool Set을 검사하며, integration은 일반 Agent 명령이 아니라 Flow의 internal executor 경로를 사용한다. Integration credential을 일반 Agent의 prompt, Tool result나 process environment에 상속하지 않는다. Trusted-local에서는 이것만으로 동일 호스트 사용자에 대한 credential 격리까지 보장하지 않음을 명시한다.

Candidate 코드의 build/test, Skill script와 구조 gate 실행도 코드 실행이다. 이들을 validation이라는 이유로 더 넓은 호스트 권한에서 실행하지 않는다. Read-only Reviewer의 scratch 사용과 candidate/source 수정 권한은 구분한다.

B4 fixture는 Tool 비노출뿐 아니라 직접 호출 우회, child process, workspace 경계, runtime DB/ref 접근과 credential 상속을 점검한다. 격리 프로필은 금지된 효과의 실제 거부를 검증하고, trusted-local은 명시 승인·위험 표시와 제공하는 제한만 검증한다. Descendant 종료, durable dispatch intent와 effect reconciliation은 M2/M3 handoff의 선행 조건을 함께 따른다.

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
기본 활성 문맥 구성
Context retrieval과 주입
Context Paging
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

Agent의 현재 작업 상태는 arbitrary 대화 요약이 아니라 Studio의 revisioned ActiveWork다.
`context.update`는 expected revision에 대한 decision/question delta와 observed state,
target-specific verification, unverified, remaining work, pending input, pin, required source를
명시한다. 누락 항목은 유지되며 accepted state, 모델 claim과 검증 결과는 서로 대체하지 않는다.
Studio는 owner state와 durable receipt, #371 sealed handoff로 bounded non-authoritative Work Trail을
구성하고 새 invocation마다 교체한다. 원문은 #409 공통 `source.read` authority로 다시 연다.

Studio는 admitted model의 비교 가능한 high-water에서만 completed causal prefix를 page-out한다.
low-water, protected prefix, unresolved effect, atomic generation/head CAS와 stable no-progress
identity를 집행하며, ordinary state/trail/retrieval 변경은 Paging generation을 만들지 않는다.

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

인증의 목표 경로는 Studio 자체 OAuth 계정으로 수행하는 직접 HTTP 호출이다. 공통 요청·응답·Tool 계약은 Theora가 정의하고 OpenAI, xAI, Anthropic 및 이후 provider마다 OAuth/HTTP adapter가 해당 wire와 양방향 변환한다. OpenAI Responses 등 특정 provider의 schema나 SSE를 Studio loop의 정본으로 쓰지 않는다. Native CLI credential을 참조하지 않으며 [M5 보완안](design/M5-STUDIO-OAUTH-REMEDIATION.md)에 공통 계약·adapter 경계와 전환을 정리한다. 이 방향 결정은 아직 OAuth adapter가 구현됐다는 뜻이 아니다.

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

### 실제 route와 호출 admission

B4부터 Studio는 매 Model Invocation의 실제 route를 resolve한 뒤 해당 provider/account의 opaque resource key로 Flow의 호출 예약을 확보한다. HTTP dispatch 직전에 origin/Run·invocation identity·resource key·epoch/token binding을 확인하며, 예약이 없거나 실제 route와 다르면 요청을 보내지 않는다. Initial route 선택, failover, resume와 account/model 변경 모두 같은 경계를 따른다.

계정 A의 자리가 없으면 현재 후보의 다른 계정을 새 reservation으로 즉시 검사한다. 후보를 모두 소진하면 해당 Task를 취소하며 account/capacity 변화만으로 자동 재개하지 않는다. 기존 계정 예약을 새 계정 호출에 재사용하지 않는다. 현재 허용된 model-only 소비 포기와 원격 종료 확인의 구분은 [공통 실행 재개](execution-resume.md#체크포인트-이후-미완결-모델-시도의-재개)를 따른다. 로컬 점유 반환을 원격 종료·usage 확정으로 취급하지 않으며 실제 unknown Tool/process/Git 효과를 blind replay하지 않는다. 새 호출은 항상 명시적 Task 재개 뒤 현재 admission과 새 예약이 필요하다. Remote 호출이 종료된 뒤 로컬 Tool 실행을 기다리는 동안에는 provider 호출 slot을 유지하지 않는다. NodeRun execution slot과 workspace 자원은 별도 정산한다.

예약·해제·중복 dispatch·unknown-effect quarantine의 정본과 B4/B5 fixture는 [호출 route와 자원 예약](graph-execution.md#호출-route와-자원-예약)을 따른다. Studio가 별도 authoritative capacity counter나 숨은 retry scheduler를 만들지 않는다. Route 권한·예산 검증과 capacity 검증은 모두 필요하다.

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
Project-readable projection이 없는 구현자 설명
이전 Reviewer의 결론
“완료했다”는 자기 보고
```

Reviewer가 같은 상위 Room에 보이더라도 Context Resolver가 private Lane과 Implementer H를
열람시키지 않는다. #371 handoff의 bounded summary/claims/evidence/unverified는 exact candidate에
묶인 untrusted Work Trail 입력이며 pass가 아니다. Reviewer는 같은 제출의 limitation·partial·
omitted 범위를 유지하고 `workspace.read`와 Project-readable `source.read`로 candidate와 근거를
직접 연다. Flow가 발행한 lesson과 Studio의 Project-readable 설명도 claim일 뿐이며 exact candidate
tree, 구조 gate와 독립 verdict를 대신하지 않는다.

B5부터 최종 Reviewer는 최신 integration head와 Task 변경을 합친 candidate를 검토한다. Input에는 Task 명세, implementation provenance, fixed target head 대비 candidate diff, exact tree와 그 structural report를 포함한다. Conflict resolver의 private Lane과 Maestro의 repair 승인도 review pass를 대신하지 않는다. Candidate/head가 바뀌면 Flow가 새 preparation과 review binding을 요청한다.

병렬 Task마다 별도 implementation workspace와 실행 lineage를 유지한다. Flow가 선택한 하나의 integration candidate에 대해 Prepare/Gate/Review/Publish를 진행하는 동안 다른 Task의 model/Tool 실행은 설정된 capacity 안에서 계속할 수 있다.

## Fix 경로

리뷰 지적 검증·수정은 현재 implementation 작성자의 업무 연속이다. Flow가 검토 근거를 인증해 자동 배정하며 지적별 처리와 근거는 다음 독립 Reviewer에게 전달한다. 모든 지적 종류는
원 작성자의 exact Agent·Role·Skill·Lane·workspace로 연결한다. Reviewer는 별도 직원의
독립 업무이며 구현자의 private session을 넘겨받거나 직접 수정하지 않는다.

Studio WorkSession은 Flow가 봉인한 이전 Run·continuation/replacement 및 implementation
lineage를 조회하고 자신의 terminal/effect 근거를 검증한다. WorkSessionWorkspace가 실제
allocation receipt와 Git 등록을 다시 확인한다. Bridge는 이 owner 결과를 연결한다.
일반·구현 업무의 `PlanWorkWorkspace`는 신규 경로보다 기존 admission을 먼저 선택하고
원 ExecutionScope·Session 및 worktree receipt를 반환한다. Flow는 계획의 WritePaths를
예약한다. 구현 재개는 새 설정의 부모 디렉터리를 함께 예약하지 않고 원 scratch와
receipt·commit 기록을 포함한 allocator slot을 예약한다. same-Run의 현재 claim
epoch/token은 원 admission이나 allocation origin에 덮어쓰지 않는다.
`ValidateWorkWorkspace`는 사용 직전 저장 admission·receipt·Git 등록을 다시 열고
현재 Flow 자원 lease를 검사한다. 새 구현 업무의 `OpenImplementationWorkspace`는
현재 main target의 exact commit을 확인해 기존 allocator로 작업 worktree를 만들고,
기존 업무는 원 worktree를 유지한다. 명시 predecessor의 누락·손상·미정산은
새 workspace나 직원으로 우회하지 않는다. admission되지 않은 replacement만 건너뛴다.
같은 검토 업무의 재시도는 같은 Reviewer Lane과 exact packet을 사용한다. 새로운 candidate나
변경된 수용 조건에 이전 검토 문맥·pass를 재사용하지 않는다.

Flow AssignWorkAgent는 Graph/Node 업무의 Agent·Role과 source Run을 영속 기록한다.
같은 업무의 재시도·재접속에서 현재 설정의 다른 Agent로 교체하지 않는다. 독립 Reviewer는
같은 Task 구현에 참여한 Agent와 분리한다. 새 table은 기존 DB에도 멱등 생성하며 기존
실행·미정산 자료를 변환하거나 과거 배정을 만들어 채우지 않는다.

배정 초과·반복 지적만으로 새 세션을 만들지 않는다. Studio가 정산한 감독 복구 근거와
Flow의 검증된 recovery continuation이 함께 있을 때만 새 Lane을 만들고 같은 Agent·Role·
Skill·코드·workspace·checkpoint·누적 사용량·교정 계획을 보존한다. unknown effect는 거부한다.
Maestro conflict에서 승인한 독립 Fixer의 별도 문맥 경계는 유지한다.

## Run Manifest

Run Manifest는 Studio가 기록하는 실제 Agent 실행의 evidence bundle이다. Flow는 NodeRun에 manifest reference를 연결하며 Studio의 실행 기록을 직접 수정하지 않는다. 실행 전 설정과 나중에 관찰한 사실을 하나의 mutable snapshot으로 섞지 않는다.

### Admission snapshot

Agent 실행 admission 전에 고정하며 이후 덮어쓰지 않는다.

```text
Agent Run identity와 execution origin
Agent와 Role 설정 revision
Role Contract digest
허용 Skill catalog/revision과 초기 선택
Effective Tool Set와 authority digest
execution profile, scope와 승인 reference
Room / Agent Lane
초기 provider route와 허용 routing policy
초기 Context View와 input references
resolved budget source
명시적인 자원 예산과 정책 출처
```

### Append-only execution evidence

실제 사용 시점에 exact revision과 identity를 추가한다.

```text
Model Invocation별 provider / model / opaque account reference
invocation/dispatch identity와 실제 resource key·예약/정산 receipt
실제로 로드한 Skill revision
Context View와 주입 source ranges
Continuation Handle 사용 여부와 lineage
Tool invocation과 effect receipt
Agent Step / Model Invocation / ToolCall 수
Progress Lease와 checkpoint references
usage와 cache lineage
```

허용된 route 변경이나 Skill의 지연 로드는 admission snapshot을 rewrite하지 않는다. Route 변경 기록은 새 계정의 호출 예약을 대신하지 않으며 위 호출 admission을 다시 거친다. 권한·예산을 늘리는 변경은 별도의 승인 evidence와 새 admission 경계를 요구하며 과거 실행에 소급하지 않는다.

### Terminal summary

Studio가 해당 Agent 실행을 정산한 뒤 admission snapshot과 execution evidence를 참조하는 immutable summary를 만든다. Outcome, output submission digest/reference, 사용량, suspend reason과 resumability를 포함한다. 이후 Flow가 수락한 Artifact와 NodeRun outcome은 Flow의 settlement에 기록하고 manifest를 참조한다. 아직 수락되지 않은 output을 accepted Artifact로 표시하지 않는다.

Resume가 새 Agent Run을 만들면 새 manifest에서 이전 checkpoint와 manifest를 참조한다. Run Manifest는 evidence이며 별도 lifecycle owner가 아니다. B3는 Crew 설정 snapshot을 제공하고, 실제 admission/evidence/summary 기록은 B4 Studio가 연결한다.

## Agent-turn async

한 Model Invocation 안에서 provider가 async Tool calling을 지원하면 Studio는 pending Tool을 관리하면서 model이 독립 작업을 계속하게 할 수 있다.

```text
Tool A running
Tool B completed
model reasoning continues
Tool A result returns with original call identity
```

pending Tool의 durable state, 중복 실행 방지와 result delivery는 Studio 책임이다. provider-native async는 Flow의 Node/Edge와 독립적인 내부 최적화다.

## Agent Run과 실행 출처

Agent Run은 Studio가 한 Agent에게 승인된 작업 요청을 수행시키는 전체 loop다. 여러 Model Invocation과 Agent Step을 포함하며 다음 두 실행 출처 중 정확히 하나에 연결된다.

```text
NodeRun 실행 요청 → Agent Run → Model Invocation / ToolCall
Room 요청        → Agent Run → Model Invocation / ToolCall
```

- **NodeRun 출처:** Flow의 NodeRun ID/epoch/token, fixed input과 execution scope에 묶인다. Studio는 normalized evidence를 반환하며 Node lifecycle과 retry/resume 결정은 Flow가 소유한다.
- **Room 요청 출처:** Studio가 보존한 Room request ID, trigger journal event와 승인된 request scope에 묶인다. Budget과 effect permission은 Project policy와 Crew authority 안에서 실행 전에 resolve한다. Bridge는 Studio의 Room command를 호출할 뿐 별도 Agent loop나 실행 writer를 만들지 않는다.

동일 요청의 재전송으로 Agent 실행이나 Tool effect가 중복되지 않도록 origin/request identity를 durable하게 보존한다. Room 요청이라는 이유로 Tool 권한, effect reconciliation, context admission과 budget 집행을 우회하지 않는다. NodeRun 없는 실행의 결과·대기·suspend는 Studio의 Room 실행 기록으로 남고 Flow의 Task 상태를 합성하지 않는다.

현재 #9 product-path evidence는 NodeRun Implementer→finalization/Prepare/Gate→Reviewer에서
공통 Studio context engine의 반복 Paging과 exact handoff/source 읽기를 검증한다. Agent Run
identity와 origin-neutral context primitives는 NodeRun을 유일한 가능한 출처로 고정하지 않되,
Room request의 사용자-facing dispatch와 publish는 #10/C3에서 연결한다. Chat을 위해 placeholder
Node를 만들거나 C3에서 별도 Tool loop를 복제하지 않는다.

## Agent Run과 행동 예산

관리형 Implementer, Reviewer와 Fixer의 스텝 수는 telemetry이며 실행 상한이 아니다. `max_steps` 설정과 실행 차단 경로는 없으며 Studio나 Provider Adapter가 횟수 상한을 추가하지 않는다.

Step 수는 telemetry와 no-progress detection에 사용한다. 진전하는 작업은 durable checkpoint와 Progress Lease의 기계적 자동 갱신으로 이어간다. 명시적인 token·비용 예산이 소진된 경우에도 의미적 작업 실패와 구분하고, checkpoint·remaining work·resumability를 실행 출처에 맞게 반환한다.

Count-unbounded는 context window가 무한하다는 뜻이 아니다. 요청 크기와 큰 Tool payload를
제한하고, 비교 가능한 high-water에서는 oldest completed causal prefix만 page-out한다. 안전한
candidate가 없으면 같은 oversized/no-progress 요청을 반복하지 않는다. 최초·후속·resume·새 send는
같은 admission을 사용하고 committed dispatch replay는 exact stored request를 사용한다. 자세한
계약은 [Context 기록, 구성, 검색과 Paging](context-and-compaction.md)을 따른다.

자세한 예산 정본은 [Agent Run 진행과 예산 정책](agent-run-budget.md)이다.
