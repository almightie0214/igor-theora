# Bootstrap 로드맵

> 상태: 초기 implementation roadmap

목표는 완성된 제품을 한 번에 만드는 것이 아니라, 기존 Auto Relay를 외부 개발 harness로 사용해 Igor Theora의 최소 self-hosting loop를 먼저 살리는 것이다.

```text
Auto Relay가 Igor Theora를 구현
→ Igor Theora가 Task를 실행
→ Igor Theora가 자기 source를 구현·리뷰·merge
→ 다음 Task부터 Igor Theora가 자기 자신을 성장시킴
```

## Bootstrap 운영 원칙

- 새 repository에서 시작한다.
- 기존 Igor-Thrago DB, API와 migration compatibility를 구현하지 않는다.
- Go를 기본 구현 언어로 사용한다.
- SQLite를 durable local store로 사용한다.
- Flow, Crew와 Studio는 초기에는 Bridge process 안의 in-process module이다.
- Maestro만 별도 process로 시작한다.
- 모든 기능을 범용화하기 전에 하나의 실제 vertical loop를 먼저 완성한다.
- 초기 실행은 직렬이어도 되지만 schema와 owner가 전역 단일 실행을 영구 강제하지 않는다.
- 자동 merge 뒤 다음 Task가 시작되어야 한다.
- 모든 구현 Agent는 루트 [`AGENTS.md`](../AGENTS.md)와 [`code-structure-policy.md`](code-structure-policy.md)를 따른다.
- 첫 production source 전에 [Issue #15](https://github.com/almightie0214/igor-theora/issues/15)의 structural checker와 gate seam을 만든다.

## 첫 self-hosting 완료 조건

다음 visible behavior가 실제 repository에서 한 번 연속으로 일어나야 한다.

```text
1. Task A가 durable queue/Graph에 등록된다.
2. Flow가 Implement Node를 ready/claim한다.
3. Crew가 Implementer Agent를 resolve한다.
4. Studio가 직접 provider/model을 호출해 worktree를 수정한다.
5. 독립 Reviewer가 exact candidate를 검토한다.
6. finding이 있으면 원 Implementer 또는 독립 Fixer가 수정한다.
7. Reviewer pass와 structural gate 뒤 exact reviewed tree를 non-force integration한다.
8. remote/current integration head에서 merge를 확인한다.
9. Task A가 완료되고 Task B가 자동으로 시작된다.
10. Task B가 Igor Theora 자체 source를 변경하는 작업이다.
```

Task B가 시작되면 첫 self-hosting cutover가 성립한다.

## Bootstrap quality policy

초기에는 다음 mandatory gate를 두지 않는다.

```text
전체 test suite
CI
lint
browser dogfood
affected validation
별도 acceptance engine
사용자 merge 승인
```

구조 복잡도 gate는 위 목록과 별개로 bootstrap부터 mandatory다. 이는 포괄적 correctness 검증이 아니라 새 코어가 거대한 절차형 파일과 다중 owner 객체로 굳는 것을 막는 저장소 계약이다.

초기 automatic integration gate:

```text
독립 Reviewer pass
structural complexity gate pass
reviewed exact tree identity
expected base/head 확인
non-force merge/push
remote/current ref confirmation
```

compile 또는 작은 smoke run은 Task가 요구할 때 수행할 수 있지만 Flow kernel의 영구 mandatory validation으로 하드코딩하지 않는다. 이후 검증이 필요해지면 versioned Validation Node로 Graph template에 추가한다.

## Critical path

### B0 — Repository authority와 structural complexity gate

추적: [Issue #15](https://github.com/almightie0214/igor-theora/issues/15)

상세 명세: [M1 / B0 milestone](design/M1-B0-REPOSITORY-STRUCTURE-GATE.md)

정책 baseline:

- 루트 `AGENTS.md`
- glossary와 ownership
- architecture
- code structure and complexity policy
- Graph execution
- Agent/Studio runtime
- Context와 compaction
- Maestro
- self-improvement
- Plugin boundary
- implementation Issues

구현 범위:

- Go parser/AST 기반 structural checker
- production Go 파일 soft 400 / hard 600 logical lines
- test Go 파일 soft 600 / hard 900 logical lines
- 함수 soft 60 / hard 100 logical lines
- cyclomatic complexity hard 15
- nesting depth hard 4
- generated/vendor/fixture/static-data의 명시적 예외
- deterministic report와 hard violation nonzero exit
- Reviewer 입력용 soft warning
- bootstrap integration 전 gate command seam

B0의 T05 이전 큐 구간인 M1-T01–T04 및 보완 M1-T07에서는 동일한 문서 기준을 Implementer와 독립 Reviewer가 직접 검사하고 근거를 남긴다. M1-T07은 선행 테스트의 확인된 구조 위반을 해소하는 보완 Task이며 T04와 T05 사이에 실행한다. CLI가 완성되는 M1-T05 자체의 integration부터 build한 checker binary를 직접 실행해 같은 상한을 기계적 gate로도 강제한다. M1-T06의 계약 공개까지 적용을 미루지 않는다.

### B1 — Process skeleton

상세 명세: [M2 / B1 milestone](design/M2-B1-MAESTRO-BRIDGE-PROCESS-SKELETON.md)

목표:

```text
maestro process
└─ bridge process
   ├─ flow
   ├─ crew
   └─ studio
```

범위:

- Go module과 최소 binary
- Maestro가 Bridge child process를 exact identity로 기동·종료
- Bridge health/heartbeat
- data directory와 SQLite open
- module ownership boundary
- structured log

비목표:

- 의미적 incident 분석
- UI
- model invocation
- Plugin host

### B2 — Flow Graph kernel

상세 명세: [M3 / B2 milestone](design/M3-B2-FLOW-GRAPH-KERNEL.md)

목표:

```text
Goal → Task Graph
Task → Execution Graph
Node → NodeRun → Artifact
```

범위:

- Goal, Task, Graph Revision
- Node, typed Edge, NodeRun, Artifact reference
- append-only event/journal과 current projection
- ready frontier
- atomic claim
- NodeRun terminal과 retry policy seam
- restart 뒤 interrupted Run 판정

M3에서는 실제 SQLite와 test-only fake executor로 검증한다. 정적 DAG의 AND edge·outcome branch·skip/completion, idempotent command, epoch/token에 묶인 claim, late result 거부와 unknown-effect park를 고정한다. 실행 중 revision 변경과 review round expansion은 B5 이후로 남긴다. Production Bridge에 fake success fallback이나 실제 model dispatch를 넣지 않는다.

### B3 — Crew registry와 역할 계약

목표:

- Agent, Role, Role Contract와 Agent Profile
- Role별 `agent.md`
- Implementer, Reviewer, Fixer
- Common/Role/Agent Skill reference
- Agent Tool Authority
- effective Tool intersection
- Run Manifest snapshot

Reviewer에게 write Tool이 노출되지 않는 것을 machine policy로 보장한다.

### B4 — Studio model runtime

목표:

- Room, Agent Lane와 Room Journal
- direct HTTP Provider Adapter 최소 1개
- Model Catalog와 account binding
- Model Invocation과 canonical streaming event
- Tool-call loop
- Continuation Handle
- workspace read/write/process/Git capability
- Crew Agent와 Flow NodeRun 연결

provider native CLI/harness에 의존하지 않는다.

### B5 — Developer execution loop

목표 Graph:

```text
Implement
→ Review
├─ pass → Integrate
└─ changes_requested → Fix → Review(next)
```

범위:

- Task별 branch/worktree
- Implementer Agent 실행
- immutable candidate tree
- independent Reviewer Room/Lane
- structured verdict/findings
- bounded Fix/re-review
- no-op completion
- failure classification

### B6 — Automatic integration과 next

범위:

- reviewed tree freeze
- expected base/head
- commit creation
- structural gate result binding
- non-force fast-forward 또는 initial 3-way integration
- remote/current ref confirmation
- crash 중 `merging` recovery
- merge 뒤 next ready Task 자동 claim
- integration conflict park

B6 완료 뒤 첫 self-hosting dogfood를 실행한다.

### B7 — Self-hosting cutover

- Auto Relay queue 대신 Igor Theora의 Goal/Task Graph에 자기 개선 Task 등록
- Igor Theora가 자기 repository worktree 수정
- 독립 review/fix/structural gate/integration
- 다음 자기 Task 자동 시작
- 기존 Auto Relay는 fallback 외부 harness로 유지

B7은 bootstrap critical path의 종료다.

## Self-hosting 이후

### C1 — Mechanical Context Paging

- Room Journal 원본 보존
- Agent Lane별 Context View
- high-water → low-water
- causal segment page-out
- atomic Context View publication
- Context View recovery
- model summary 없는 critical path

### C2 — Hybrid Context Resolver

- exact Graph/Artifact reference
- Room/Lane relation
- SQLite FTS/BM25
- local embedding model download/cache
- vector index generation
- mechanical fusion/token budget
- `context.search/open/around`
- prefix cache lineage

### C3 — Bridge Design Room

- user Chat
- Facilitator, Challenger, Goal Architect
- Brainstorm/Explore
- Grill/Challenge
- Synthesize
- Goal/Task Graph Draft
- user/trusted publish

### C4 — Maestro incident semantics

- progress-based stuck detection
- incident evidence
- Conductor Agent
- Incident Room
- same Node repair profile
- Task A → A′ supersede
- A → C → B prerequisite insertion
- bounded restart and binary replacement

### C5 — Parallel execution

- configurable concurrency
- provider/account slots
- write/resource lease
- multiple ready Node claim
- independent sibling failure
- capacity-1 integration head
- deterministic integration queue
- conflict repair Graph

### C6 — Improvement Analyst

- execution metric projection
- manual/idle analysis
- Pattern Mining, Failure Analysis와 Flow Mining
- Improvement Proposal
- Bridge Improvement Inbox
- Goal/Task Draft 또는 GitHub Issue

### C7 — Plugin Manager

- external package manifest
- trust and permission
- local Git/package install
- Project activation
- out-of-process Plugin Host
- GitHub Tool Plugin

### C8 — Product surfaces

- Design, Execution, Operations, Improvement와 Plugin surfaces
- Graph/Room linked navigation
- Agent Lane와 Model Invocation timeline
- incident and restart control
- settings and model/account management

## 이후 확장 후보

```text
Child/delegated Agent
advanced Graph templates
model routing optimization
async Tool runtime
mid-turn steering
external Plugin marketplace
Skill publication workflow
canary-based policy revision
multi-project scheduling
remote Studio process
```

이 항목들은 필요가 관찰된 뒤 Goal/Task로 추가한다.

## Task 분할 규칙

Auto Relay 또는 Igor Theora가 구현할 Task는 다음 원칙을 따른다.

- 하나의 visible behavior를 완결한다.
- 서로 다른 lifecycle owner를 한 Task에서 동시에 재설계하지 않는다.
- schema와 executor를 한꺼번에 범용화하지 않는다.
- 다음 Task가 소비할 exact output과 boundary를 명시한다.
- compatibility, migration와 production hardening은 bootstrap behavior와 섞지 않는다.
- 문서가 보장하는 일반론을 Task마다 재서술하지 않고 관련 section을 참조한다.
- 초기 critical path의 Task는 순차적으로 merge한다.
- production 파일·함수의 hard ceiling을 후속 cleanup으로 미루지 않는다.
- 수치를 맞추기 위한 분할이 아니라 owner, decision/effect와 변경 이유를 기준으로 나눈다.

## Auto Relay 사용 방식

- Auto Relay는 외부 developer orchestration host다.
- Igor Theora repository의 Task를 구현·리뷰·수정·integration한다.
- Auto Relay worker는 이 저장소의 `AGENTS.md`와 역할에 맞는 설계 문서를 먼저 따른다.
- 새 source의 lifecycle 정본은 Auto Relay가 아니라 Igor Theora 문서와 Git history다.
- Auto Relay 내부 역사적 strict/legacy compatibility를 새 source에 포팅하지 않는다.
- 필요한 행동 의미만 참고한다.

참고할 핵심 행동:

```text
queue progression
worktree isolation
session resume/fallback
independent review and fixer loop
bounded retry
salvage
integration and next task
```

## 로드맵 변경

이 문서는 고정 release plan이 아니다. Maestro와 Improvement Analyst가 만든 Proposal 또는 사용자 Design Room을 통해 새 Goal/Task Graph revision으로 발전할 수 있다.

그러나 첫 self-hosting 완료 조건을 달성하기 전에는 critical path에 직접 필요하지 않은 기능을 끼워 넣지 않는다.
