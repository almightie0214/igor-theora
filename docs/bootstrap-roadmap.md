# Bootstrap 로드맵

이 문서는 B0–B7 bootstrap의 설계와 수용 경계를 보존한다. 현재 구현 순서와 전환 조건은 [Roadmap Issue #1](https://github.com/almightie0214/igor-theora/issues/1)을 따르며, 아래 과거 Task 순서를 현재 큐로 사용하지 않는다. [M10 통합 검토·마감 근거](handoff/M10-T13-REVIEW.md)는 당시 검증 계보를 보존한다.

> 상태: 완료된 bootstrap 설계 기록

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
- B5부터 같은 Project/Goal의 독립 Task를 별도 worktree에서 실제 병렬 실행한다. Target ref별 통합 후보 준비·최종 리뷰·게시 순서는 Flow가 직렬화한다.
- 자동 merge 뒤 다음 Task가 시작되어야 한다.
- B6 뒤 B6-UI에서 최소 운영 UI와 현재 Project의 실행 범위 admission을 연결하고 B7에서 실제 사용한다. 전체 Design Room과 sub-agent는 앞당기지 않는다.
- 모든 구현 Agent는 루트 [`AGENTS.md`](../AGENTS.md)와 [`code-structure-policy.md`](code-structure-policy.md)를 따른다.
- 첫 production source 전에 [Issue #15](https://github.com/almightie0214/igor-theora/issues/15)의 structural checker와 gate seam을 만든다.

## 첫 self-hosting 완료 조건

다음 visible behavior를 실제 repository의 실행과 해당 UI/owner 근거로 확인한다. M9의 현재 수용 범위는 [사용자 승인 샘플 시나리오](design/M9-B7-SELF-HOSTING-CUTOVER.md#목표와-완료-경계)다. 기존 UI 설정·M8 acceptance를 재사용하고, 샘플의 정상 owner API 실행을 UI 전체 연속 실행으로 표현하지 않는다.

```text
1. 기존 UI 설정 근거와 정상 owner receipt로 역할별 모델·provider 계정/rotation을 확인한다.
2. 독립 샘플 A/B/C와 후속 D/E를 정상 Flow publish command로 등록한다.
3. 전체 Project/선택 Goal/Task까지 중 실행 범위를 preview하고 승인한다.
4. Flow가 dependency와 exact resource/effect 조건을 확인해 복수 Implement NodeRun을 claim한다.
5. Flow가 current Crew 명부에서 각 Run의 Implementer Agent를 선택·배정한다.
6. Studio가 실제 계정·권한·budget을 확인하고 직접 model을 호출해 Task별 worktree를 병렬 수정한다.
7. 먼저 준비된 Task부터 최신 integration head와 3-way candidate를 만든다.
8. 그 exact candidate의 structural gate와 독립 Review를 수행한다.
9. finding은 Fix 뒤 재준비·재검토하고, conflict는 Maestro 복구 경로로 해결한다.
10. 통과한 exact commit을 non-force로 게시하고 target ref에서 확인한다.
11. 나머지 독립 Task의 구현이 끝나지 않아도 준비된 Task를 개별 통합할 수 있다.
12. 승인 범위에 포함된 D의 dependency가 통합 완료되면 D가 자동으로 시작한다.
13. D가 선행 모듈을 조합하고 E가 최종 예제를 실행한다. 진행·대기·이력은 owner projection으로 대조한다.
```

기존 UI acceptance와 직접 DB seed 없는 실제 설정·등록·범위 승인·관찰을 구분해 연결하고, 겹치는 NodeRun 병렬 동작·개별 통합·D/E 후속 실행을 독립 판정하면 승인된 M9 범위의 cutover가 성립한다. 원 미정산 실행의 격리 해제나 무인 복구 완전성을 뜻하지 않는다. 모든 Task를 모아 한 번에 merge하는 batch를 기본 완료 조건으로 두지 않는다. Conflict 경로의 최소 검증은 B6 acceptance에서 별도로 확인한다. 승인한 종료점의 후속 작업은 범위 밖이면 시작하지 않는다. Sub-agent 증원 evidence는 B7 완료 조건이 아니다.

## Bootstrap quality policy

초기에는 다음 mandatory gate를 두지 않는다.

```text
전체 test suite
CI
lint
모든 Task의 browser dogfood
affected validation
별도 acceptance engine
사용자 merge 승인
```

구조 복잡도 gate는 위 목록과 별개로 bootstrap부터 mandatory다. 이는 포괄적 correctness 검증이 아니라 새 코어가 거대한 절차형 파일과 다중 owner 객체로 굳는 것을 막는 저장소 계약이다.

초기 automatic integration gate:

```text
독립 Reviewer pass
structural complexity gate pass
prepared / gated / reviewed / published tree identity
expected old head 조건부 갱신
non-force publish
remote/current ref confirmation
```

B5부터 clean 3-way candidate를 준비하고 그 결과에 structural gate와 독립 review를 적용한다. B6는 승인된 exact commit을 non-force로 게시한다. Head가 전진하면 새 candidate를 준비·재검토하고, conflict는 common Investigation workflow로 복구한다. 정확한 정본은 [Graph integration 계약](graph-execution.md#integration)과 [Maestro conflict 복구](maestro.md#integration-conflict-복구)다.

compile 또는 작은 smoke run은 Task가 요구할 때 수행할 수 있지만 Flow kernel의 영구 mandatory validation으로 하드코딩하지 않는다. 이후 검증이 필요해지면 versioned Validation Node로 Graph template에 추가한다. B6-UI의 화면 fixture와 B7의 UI cutover 확인은 해당 milestone의 검증이며 모든 개발 Task에 browser gate를 추가하는 것이 아니다.

## Milestone별 선행 계약

아래는 각 milestone의 상세 설계와 acceptance에 반영할 경계다. 새 subsystem이나 별도 범용 framework를 추가하지 않으며, 후속 요구를 M2/B1·M3/B2 Task의 완료 조건으로 당기지 않는다.

| 적용 시점 | 확정할 계약과 최소 검증 | 정본 |
| --- | --- | --- |
| B3 | Crew 설정 revision snapshot 제공. 실제 route/usage를 실행 전 mutable snapshot에 섞지 않음. | [Run Manifest](agents-and-runtime.md#run-manifest) |
| B4 | Tool 필터와 process 권한 격리 구분. 지원 platform별 실행 프로필·강제 범위·잔여 위험·우회 검증을 명시. | [실행 권한 경계](agents-and-runtime.md#실행-권한-경계) |
| B4 | Durable dispatch intent, 실행 중복 방지, descendant 정리, effect reconciliation와 자원 해제. DB claim을 external exactly-once로 간주하지 않음. | [M3 B3/B4 handoff](design/M3-B2-FLOW-GRAPH-KERNEL.md#14-b3b4-handoff) |
| B4 | 실제 route/account 선택과 Studio operation intent/response/usage. 전역 multi-account, quota identity와 provider별 rotation. | [Studio 호출 경계](graph-execution.md#studio-호출-route와-operation-evidence), [계정과 rotation](provider-accounts-and-rotation.md) |
| B4 | Context admission, 큰 payload의 원본 reference 보존, 안전한 resume 또는 명시적 park. 전체 Paging·hybrid search는 제외. | [최소 context 계약](context-and-compaction.md#b4-최소-context-admission과-resume) |
| B4 → C3 | 하나의 Studio Agent loop. B4는 NodeRun 출처부터 구현하되 Room 요청을 배제하는 identity 계약은 만들지 않음. C3에서 Room dispatch/publish 연결. | [실행 출처](agents-and-runtime.md#agent-run과-실행-출처) |
| B5 | 실제 병렬 Task claim/dispatch, 별도 worktree와 resource/budget 경계, sibling failure 격리. | [Task 병렬성](graph-execution.md#task-graph-병렬성) |
| B5 | 여러 계정의 마지막 slot 경쟁, 공유 group, failover/cooldown과 unknown effect 검증. | [계정 acceptance](provider-accounts-and-rotation.md#8-적용-시점과-acceptance) |
| B5 | 최신 head와 3-way candidate 준비, 동일 결과의 gate·독립 review, 결과·round expansion·completion·receipt의 atomic commit. | [후보 준비](graph-execution.md#b5-후보-준비와-최종-리뷰), [B5 expansion](graph-execution.md#b5-expansion과-완료-판정) |
| B6 | Target별 통합 순서, prepared/gated/reviewed/published tree 동일성, expected head 조건부 non-force publish와 durable intent/ref reconciliation. | [게시와 복구](graph-execution.md#b6-게시와-복구) |
| B6 | Conflict notification, common Investigation의 최소 Conductor와 bounded action, deterministic `development.triage` `fix_assignment` 또는 reprepare, 해결 결과의 fresh Prepare/Gate/독립 Review. 일반 Graph 재설계는 제외. | [Maestro conflict 복구](maestro.md#integration-conflict-복구) |
| B6-UI | 현재 Project의 전체/Goal/종료점 범위, Flow preview·승인·claim fencing와 복수 Goal admission. | [실행 범위](execution-scopes.md) |
| B6-UI | 목록/Graph, 클릭 즉시 선택·상세, scroll/fullscreen, 이력·Lane·설정. | [UI 설계](ui-design.md), [승인 목업](mockups/README.md) |
| 모든 입력 경로 | 초기 생성부터 Flow publish command 사용. Direct DB seed 예외 없음. B2는 test harness만 제공. | [Task 입력](bridge-and-goal-authoring.md#기존-task-직접-입력) |

B4의 실행 프로필은 강제 격리 또는 명시 승인된 trusted-local 중 실제 지원할 범위를 상세 설계에 적는다. Trusted-local을 sandbox로 주장하지 않는다. 전체 OS sandbox 구현을 M2/M3에 요구하거나 아직 정하지 않은 platform mechanism을 임의 default로 채우지 않는다.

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

M3에서는 실제 SQLite와 test-only fake executor로 검증한다. 정적 DAG의 AND edge·outcome branch·skip/completion, idempotent command, 현재 실행권에 묶인 새 ExecutionID, 원 실행 한정 late settlement와 live writer 경합를 고정한다. 실행 중 revision 변경과 review round expansion은 B5 이후로 남긴다. Production Bridge에 fake success fallback이나 실제 model dispatch를 넣지 않는다.

### B3 — Crew registry와 역할 계약

상세 명세: [M4 / B3 Task 분해](design/M4-B3-CREW-REGISTRY.md) · [공통 실행 계약](design/B3-B7-IMPLEMENTATION-PLAN.md).

목표:

- Agent, Role, Role Contract와 Agent Profile
- Role별 `agent.md`
- Implementer, Reviewer, Fixer
- Common/Role/Agent Skill reference
- Agent Tool Authority
- effective Tool intersection
- Run Manifest admission을 위한 immutable Crew 설정 snapshot

Reviewer에게 write Tool이 노출되지 않는 것을 machine policy로 보장한다. Process 실행을 통한 권한 우회와 호스트 격리 검증은 B4 실행 프로필의 책임이며 Tool 비노출만으로 검증 완료했다고 주장하지 않는다. Studio의 실제 invocation/usage evidence 기록을 Crew에 구현하지 않는다.

역할별 provider/model 선호은 설정 snapshot으로 전달한다. 실제 계정 가용성, route와 credential 처리는 B4 Studio의 책임이며 설정 화면은 B6-UI에서 연결한다.

### B4 — Studio model runtime

상세 명세: [M5 / B4 Task 분해](design/M5-B4-STUDIO-RUNTIME.md) · [공통 실행 계약](design/B3-B7-IMPLEMENTATION-PLAN.md).

M6 진입 전 인증 방향을 [Studio 자체 OAuth 계정·공통 호출 계약과 provider별 adapter 보완안](design/M5-STUDIO-OAUTH-REMEDIATION.md)에 따라 정비한다. 자체 OAuth acquisition/refresh와 직접 HTTP 호출을 사용하며 provider wire는 Theora 공통 요청·응답·Tool 계약으로 변환한다. Native credential·API key fallback은 두지 않는다. 기존 M5-T25와 독립 마감은 유지하고 보완 작업의 정식 큐 편성·구현 완료는 별도로 기록한다.

목표:

- Room, Agent Lane와 Room Journal
- direct HTTP Provider Adapter 최소 1개
- Model Catalog와 전역 multi-account registry/credential reference
- provider별 연속성 우선·순차 분산·여유 우선 선택 policy
- 실제 route와 공유 quota group에 결합된 reserve/dispatch/settle
- Model Invocation과 canonical streaming event
- Tool-call loop
- Continuation Handle과 account 전환 시 portable context 경계
- workspace read/write/process/Git capability와 실행 권한 프로필
- Crew Agent와 Flow NodeRun 연결
- Agent Run admission snapshot, append-only evidence와 terminal summary
- durable dispatch intent, 중복 실행 방지, descendant/effect reconciliation
- 최소 context admission, bounded 원본 열람과 안전한 resume/park

provider native CLI/harness에 의존하지 않는다. NodeRun 기반 Agent loop를 먼저 완성하되 실행 identity가 NodeRun 없는 Room 요청을 원천 배제하지 않게 한다. Room 요청의 사용자-facing dispatch, 상시 Context 검색·주입과 일반 Context Paging은 각각 C3, C1, C2에 남긴다.

B4 상세 설계와 fixture는 위 선행 계약을 반영한다. 숨은 step cap으로 context 문제를 회피하거나 unknown effect를 안전한 재실행으로 추정하지 않는다. Rotation은 Flow의 실패/replay 정책과 실제 예약을 우회하지 않는다. Model/account 예시를 실제 지원 catalog로 하드코딩하지 않는다.

B5의 복수 NodeRun을 실행할 수 있도록 Run별 context·workspace·receipt·cancel·budget 경계를 유지한다. B4가 별도 Task scheduler를 만들거나 하나의 전역 Agent loop로 모든 Run을 직렬화하지 않는다. 실제 병렬 claim/dispatch 연결은 B5 acceptance에서 확인한다.

### B5 — Parallel developer execution loop와 candidate 준비

상세 명세: [M6 / B5 Task 분해](design/M6-B5-PARALLEL-DEVELOPER-LOOP.md) · [공통 실행 계약](design/B3-B7-IMPLEMENTATION-PLAN.md).

목표 Graph:

```text
Implement
→ Prepare Integration
├─ clean → Structural Gate → Review
│  ├─ pass → Publish 대기
│  └─ changes_requested → Fix → Prepare / Gate / Review(next)
└─ conflict → park + durable conflict evidence
```

범위:

- Task별 branch/worktree와 실행 lineage
- 같은 Project/Goal 내 독립 Implement/Fix NodeRun의 실제 병렬 실행
- 명시적 concurrency·provider/account capacity·resource lease와 deterministic ready 선택
- 최신 target head와 implementation commit의 실제 3-way preparation
- immutable integration commit/tree와 merge provenance
- 준비한 tree의 structural gate와 Reviewer report 입력
- independent Reviewer Room/Lane
- structured verdict/findings
- bounded Fix/re-review
- Prepare/Gate/Review 결과·round expansion·completion contract의 atomic settlement
- expansion idempotency와 crash/revision conflict fixture
- no-op candidate의 동일한 검토 계약
- failure classification
- 공유 account/quota group의 병렬 경쟁·rotation·failover와 unknown-effect fixture

Review 실행 성공과 Task 완료는 다르다. B5는 검토된 candidate를 publish 전 대기로 보존하고 B6가 실제 ref 확인과 Task completion을 연결한다. `changes_requested`나 conflict만 먼저 commit해 다음 Task가 시작되는 경로를 허용하지 않는다. B2의 정적 DAG·AND 의미를 암묵적으로 바꾸지 않는다.

B5 acceptance는 실제 Run 실행 구간의 중첩, workspace/context 분리, concurrent claim의 capacity·공유 effect fencing, sibling failure/park 격리, clean 3-way·conflict evidence, gate/finding 뒤 재준비와 atomic expansion을 확인한다. 동시 expansion의 revision 충돌 때문에 정상 sibling result를 버리거나 Agent를 재실행하지 않아야 한다. 같은 repository 파일의 변경 예정 overlap은 isolated worktree의 물리 write 충돌과 구분한다.

계정 마지막 slot 경쟁, 사용 중 계정으로의 failover 대기, 같은 group의 429/cooldown, 인증 실패, 응답 유실과 중복 reservation/late result를 검증한다. 일반 account rotation이 user budget, replay safety 또는 고정 model/계정 제약을 우회하지 않는다.

### B6 — Automatic integration과 next

상세 명세: [M7 / B6 Task 분해](design/M7-B6-INTEGRATION-AND-REPAIR.md) · [공통 실행 계약](design/B3-B7-IMPLEMENTATION-PLAN.md).

범위:

- 검증된 integration candidate와 expected old head binding
- 준비된 Task의 durable integration queue와 target ref별 통합 예약
- 후보 준비·최종 리뷰·publish 직렬화와 구현 병렬성의 공존
- exact candidate의 조건부 non-force publish
- durable integration intent와 remote/current exact ref confirmation
- crash 중 `merging` recovery
- head 변경 시 새 Prepare/Gate/Review round
- common Investigation의 conflict source·Conductor 분석·bounded action과 deterministic `development.triage` `fix_assignment`/reprepare 연결
- 복구·park 시 예약 해제 또는 unknown-effect quarantine
- publish 확인 뒤 dependent next Task 자동 claim

B6는 B5가 만든 3-way candidate를 그대로 게시한다. 최소 Maestro conflict 복구를 bootstrap에 포함하며, Conductor 진단과 Fixer 수정은 B4 Studio loop 및 Flow NodeRun을 사용한다. 기존 scope/권한 안의 policy-authorized 복구에 매번 사용자 승인을 요구하지 않는다. 해결 결과는 독립 리뷰·gate를 다시 거치고, 일반 Task supersede/prerequisite 재설계는 C4에 남긴다.

B6 acceptance는 준비 순서에 따른 개별 통합, conflict 중 독립 Task 전진, repair 재전송·crash, review 중 head 변경, 미검토 tree 게시 거부, push 응답 유실·result 정산 전 crash, no-op와 next admission을 포함한다. Actual merge conflict를 단순한 head 전진 또는 provider 재시도와 혼동하지 않는다.

B6 완료 뒤 B6-UI를 연결하고 첫 self-hosting dogfood를 실행한다.

### B6-UI — 최소 운영 화면과 실행 범위

상세 명세: [M8 / B6-UI Task 분해](design/M8-B6-UI-OPERATIONS.md) · [공통 실행 계약](design/B3-B7-IMPLEMENTATION-PLAN.md).

정본: [UI 설계](ui-design.md), [실행 범위](execution-scopes.md), [Provider 설정](provider-accounts-and-rotation.md). 승인된 [v2 목업](mockups/README.md)은 reference이며 backend 구현이 아니다.

범위:

- Bridge의 최소 local UI/API, 정리된 Goal/Task 입력과 Flow publish command 연결
- 현재 Project 전체, 선택 Goal, 선택 Task까지의 preview·승인·범위 교체
- Flow-owned scope revision/receipt, dependency closure와 claim fencing
- 같은 Project의 복수 Goal 후보를 공통 capacity로 처리하는 최소 admission
- 목록과 Task Graph, 클릭 즉시 종료점 선택·상세 열기, 복수 선택
- 큰 Graph의 가로·세로 scroll, zoom/100%/맞춤·전체화면과 위치 보존
- 선행·후속·병렬 관계 및 execution/account/integration 대기 원인
- NodeRun 이력·전체 로그·checkpoint·Agent Lane·candidate/review/ref evidence
- 기존 Lane의 메시지 접수와 안전한 경계의 전달 상태
- 역할별 모델과 전역 provider account/rotation 설정
- 테마 token과 반응형 작업 영역

B6-UI는 UI 자체 scheduler, direct DB seed, 상태 직접 성공 처리와 unknown effect 강제 회수를 만들지 않는다. Scope 승인·계정 설정은 owner receipt로 확정한다. 최소 origin/session·권한 검증과 credential 비노출을 포함한다.

Acceptance는 UI 설계의 fixture와 실제 owner API 연결을 확인한다. `D까지/D만`, 실행 중 선행 중복 금지, F 이후 G claim 차단, 복수 Goal 공통 capacity와 scope restart를 검증한다. 목록/Graph·click·scroll/fullscreen·계정 설정을 mock이 아닌 backend projection으로 확인한다. C3 전체 Design Room, 일반 Room Request 실행, mid-turn steering과 sub-agent는 비목표다.

### B7 — Self-hosting cutover

상세 명세: [M9 / B7 Task 분해](design/M9-B7-SELF-HOSTING-CUTOVER.md) · [공통 실행 계약](design/B3-B7-IMPLEMENTATION-PLAN.md).

- Auto Relay queue 대신 정상 Flow owner command로 승인된 샘플 Goal/Task Graph 등록
- 역할별 model·전역 account/rotation 설정과 실행 범위 승인
- Igor Theora가 전용 샘플 repository의 Task별 worktree 수정
- 복수 독립 Task가 서로 다른 worktree에서 실제 병렬로 실행됨
- 독립 review/fix/structural gate/integration
- 준비된 Task부터 최신 head와 합친 후보를 검토하고 개별 게시
- 기존 UI acceptance와 이번 owner projection의 진행·대기·현재/과거 NodeRun 근거를 구분해 확인
- 승인된 D/E의 dependency 충족 후 자동 실행, 일반 scope 밖 admission 금지 유지
- 기존 Auto Relay는 fallback 외부 harness로 유지

위 첫 self-hosting 완료 조건과 B6-UI의 실제 사용 evidence를 충족하면 B7은 bootstrap critical path의 종료다. 독립 Reviewer는 정식 Review Node이며 sub-agent 증원·재위임은 B7 이후 별도 확장이다.

## Self-hosting 이후

### C0 — Active Context Composition ([#403](https://github.com/almightie0214/igor-theora/issues/403))

- Room Journal·Tool receipt·Artifact 원본과 기본 모델 문맥 분리
- 현재 Goal/Task, 결정, 미정산 Tool과 필요한 bounded evidence 보호
- 완료된 파일 열람·검색·명령 출력의 무조건적인 후속 요청 누적 제거
- source identity·digest·exact-open 보존
- stable prefix와 cache lineage 유지

모든 Model Invocation에서 현재 작업에 필요한 source-linked projection만 구성한다. 이 단계는 high-water를 기다리거나 기존 활성 이력을 page-out하지 않으며 compaction generation을 만들지 않는다.

### C1 — Always-on Context Retrieval and Injection ([#409](https://github.com/almightie0214/igor-theora/issues/409))

- exact Graph/Artifact reference
- Room/Lane relation
- SQLite FTS/BM25
- local embedding model download/cache
- vector index generation
- mechanical fusion/token budget
- `context.search/open/around`
- prefix cache lineage

B4의 exact reference 열람과 C1의 자동 hybrid search는 별도 범위다. C1은 향후 C2가 page-out한 자료의 복귀 경로에 한정되지 않는다. context pressure가 없어도 과거 결정·작업 학습·동일 오류 대응처럼 현재 작업에 유용한 근거를 찾아 bounded retrieval 영역에 주입한다. 검색·주입은 compaction generation이나 Context View page-out을 만들지 않고 stable prefix를 유지한다.

### C2 — Mechanical Context Paging ([#9](https://github.com/almightie0214/igor-theora/issues/9))

- Room Journal 원본 보존
- Agent Lane별 Context View
- high-water → low-water
- causal segment page-out
- atomic Context View publication
- Context View recovery
- model summary 없는 critical path

B4의 최소 admission·payload reference·park 경계를 일반적인 자동 Paging으로 확장한다. C0의 기본 문맥 선별이나 C1의 retrieval을 Paging으로 취급하지 않는다. C2를 기다리는 동안 oversized 요청을 허용하는 것은 아니다.

### C3 — Bridge Design Room

- user Chat
- Studio 공통 Agent loop에 Room request dispatch 연결
- Room request identity, 권한·예산·suspend projection
- Facilitator, Challenger, Goal Architect
- Brainstorm/Explore
- Grill/Challenge
- Synthesize
- Goal/Task Graph Draft
- 승인된 draft revision/digest의 Flow command publish

Goal/Task를 만들기 전에도 Studio Room 요청을 실행한다. Chat 전용 model/Tool loop나 placeholder Node를 추가하지 않는다. Room draft와 NodeRun output Artifact의 producer 경계를 유지한다. B6-UI의 정리된 Task 입력과 기존 Lane 메시지를 AI 기반 목표 작성·독립 Room 대화로 확장하며 기존 운영 UI를 다시 만들지 않는다.

### C3-Gate — Goal 완료 검토와 보완 루프

후속 계획: [Goal Completion Gate](goal-completion-gate.md). B7 self-hosting 이후 C3 다음에 추가하며 기존 C4–C8 번호는 유지한다. Goal 사이의 별도 승인이 아니라 해당 Goal 자체의 완료 조건이다.

- 승인된 Goal 완료 조건과 프로젝트 방향성·복잡도 기준·제약·계약의 exact revision 고정
- 통합된 구현 snapshot과 증거를 독립 Goal Reviewer가 검토
- `pass`, `changes_requested`, `needs_attention`을 검토 실행 종료와 구분
- Flow가 사전 승인된 scope·권한·budget 안의 보완 Task와 재검토를 연결하고 유효한 pass에서만 Goal 완료
- 구현 Task 통합 완료와 Goal 완료를 UI에서 구분하고 finding·보완·round 이력 표시
- 새 versioned Goal template부터 적용하며 완료된 Goal과 진행 중 계약을 소급 변경하지 않음

최소 완료 조건은 보완 Task → 독립 리뷰·통합 → 새 Gate pass → Goal 완료의 실제 흐름, 미승인 범위 확대 차단, stale/중복 결과와 crash의 조기 완료 방지, 기존 Goal 이력 보존이다. 증거 부족·기준 충돌·보완 정책 소진은 사용자 판단 대기로 남긴다. 상세한 범위와 acceptance는 후속 계획을 따른다.

C4 일반 복구, C6 Improvement Analyst와 sub-agent 기능은 bootstrap 선행 조건이 아니었다. B0–B7·B6-UI·M2/M3 완료 규칙은 당시 수용 근거로 보존한다. 현재 작업 순서는 [Roadmap Issue #1](https://github.com/almightie0214/igor-theora/issues/1)을 따르며, 지금 Gate 전용 schema·빈 API·별도 실행 계층을 추가하지 않는다. `Task까지` 실행을 Goal Gate나 보완 작업으로 암묵적으로 확대하지 않는다.

### C4 — Maestro incident semantics

B6의 integration conflict 전용 복구를 일반 incident로 확장한다.

- progress-based stuck detection
- incident evidence
- 일반 Conductor 계약
- Incident Room
- same Node repair profile
- Task A → A′ supersede
- A → C → B prerequisite insertion
- bounded restart and binary replacement

### C5 — Parallel execution 정책 확장

B5/B6에서 실제 병렬 실행·resource fencing·개별 3-way 통합·conflict 복구를 먼저 제공한다. 이 단계는 첫 병렬 동작의 선행 조건이 아니다.

- provider/account capacity 조정과 scheduling fairness 개선
- 여러 ready Task의 처리량·대기 원인 관측과 queue 정책 개선
- 필요 시 speculative candidate preparation/review와 head 변경 시 재검증
- 기존 capacity-1 target ref mutation과 sibling failure 격리 유지
- 반복 conflict와 외부 writer 경쟁에 대한 정책 개선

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

### C8 — Product surfaces 확장

B6-UI의 작업 Graph·목록·설정·이력을 기본으로 확장한다. 운영 UI와 전역 계정 설정의 첫 구현을 이 단계까지 미루지 않는다.

- Design, Execution, Operations, Improvement와 Plugin surfaces의 통합·고도화
- 고급 Graph/Room linked navigation과 시각화
- Agent Lane와 Model Invocation timeline 확장
- 일반 incident·binary restart/replacement control
- 고급 settings와 model/account 운영 분석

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

이 항목들은 필요가 관찰된 뒤 Goal/Task로 추가한다. Sub-agent의 승인된 후속 설계는 [Agent 증원과 업무 위임](agent-staffing-and-delegation.md)에 보존한다.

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

Bootstrap 당시에는 첫 self-hosting 완료 조건에 직접 필요하지 않은 기능을 critical path에 넣지 않았다. 과거 실행 순서와 완료 표시는 [Task queue](handoff/TASKS.md)에 보존하고, 현재 우선순위와 전환 조건은 [Roadmap Issue #1](https://github.com/almightie0214/igor-theora/issues/1)에서만 변경한다.
