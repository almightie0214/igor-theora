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

B6-UI의 최소 운영 화면은 [UI 설계](ui-design.md)와 [승인된 v2 목업](mockups/README.md)을 따른다. 실행 범위·선행 closure·복수 Goal admission은 [Flow 실행 범위](execution-scopes.md), 역할별 모델·전역 계정과 rotation은 [Provider 계정 설계](provider-accounts-and-rotation.md)가 정본이다. 전체 Design Room은 C3에서 추가하며 운영 UI 전체를 self-hosting 뒤로 미루지 않는다.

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
Goal / Task 목록과 Task Graph
현재 Project 전체 / 선택 Goal / 선택 Task까지의 실행 범위 preview와 승인
선행·후속·병렬 관계와 실행/호출/통합 대기 원인
Execution Graph
ready / running / blocked / terminal Node
현재·과거 NodeRun과 Artifact
연결된 Room과 Agent Lane
review/fix/integration 상태
```

Task 클릭은 종료점 선택과 상세 열기를 함께 수행하며 실행 자체를 시작하지 않는다. 선행 작업이 모두 유효하게 완료되어 대상이 하나일 때만 `D만 실행`으로 표시한다. Scope의 실제 계산·승인·claim 제한은 Flow가 수행한다. UI 필터와 상세 패널은 업무 lifecycle을 바꾸지 않는다.

### Operations Surface

```text
Maestro process/incident
Bridge restart
stuck/exhausted 상태
provider/model/account usage
resource와 integration queue
Project 역할별 model·추론·속도 설정
전역 provider account / 공유 quota group / rotation 설정
```

설정은 Crew/Studio/Flow의 command와 revision receipt로 확정한다. 진행 중인 Run 설정을 화면에서 덮어쓰지 않고 credential을 조회 응답이나 browser storage에 노출하지 않는다. Account 비활성화와 실제 실행 취소·effect 정산은 서로 다른 조작이다.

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

### Publish 전 작성 호출

Goal 작성은 Flow Task 실행과 별개다. 작성 case는 입력 출처와 원문, Goal·Task 초안, 의존관계의 근거·불확실성·질문, 불변 revision과 정확한 등록 승인을 보존한다. Issue draft에서 시작할 수 있으며 Room 출처가 없을 때 가짜 Room·Lane·WorkExecution을 생성하지 않는다. 실제 Room 메시지가 출처이면 원래 관계와 열람 권한을 검증한다.

작성 호출은 기존 model/account/Role/Tool authority와 공통 호출 writer를 사용한다. selection ID가 CallID이며 실제 Studio 실행 또는 작성 case/revision에 명시적으로 연결한다. selection·credential·intent·response·usage·rotation은 한 정본에서 처리하고 작성 기록에 별도 호출 원장을 복제하지 않는다. 첫 연결은 Tools 없는 명시적 요청이다. Flow 실행의 재시도·세션·예산 lifecycle을 작성 case에 복제하지 않으며 `studio_runs`를 작성 호출 때문에 일반화하지 않는다.

공통 selection과 intent의 owner는 실제 Studio 실행 binding 또는 작성 case/revision/input/principal/authority/Role digest다. 응답과 전송 전 no-send는 같은 CallID의 공통 response journal에 기록하며 no-send와 intent는 함께 성립할 수 없다. 원본 응답 bytes·usage·늦은 응답의 binding은 보존한다. 작성 요청은 한 번만 전송하며 자동 재시도하지 않는다. 같은 저장 요청의 복구는 아직 intent가 없을 때만 전송을 진행하고, intent 이후에는 저장된 결과 또는 unknown을 반환한다. unknown을 새 요청 ID로 우회하지 않는다. 첫 연결의 비용 경계는 명시적 요청당 한 번의 도구 없는 호출이며, adapter가 지원하지 않는 원격 금액·출력 상한을 보장한다고 표시하지 않는다.

모델이 제안한 각 선행 관계에는 대응하는 근거가 있어야 한다. 불확실성과 질문을 별도 표시하고 사용자가 편집 초안에 채택한 뒤 정확한 등록 후보를 승인한다. source와 authority 또는 승인 ID를 모델 출력에서 받지 않는다. 같은 DB transaction에서 최신 작성 head와 Crew authority를 확인한 뒤 intent를 기록하며, 완료 응답 저장에는 이후 작성 head의 변경을 요구하지 않는다.

Task는 순서와 독립적인 local key로 서로를 참조한다. 삭제된 key는 다른 Task에 재사용하지 않으며, 정확한 등록 후보를 준비할 때만 기존 위치 기반 compiler로 변환한다. 기존 self/duplicate/missing/cycle validation과 Flow.Publish를 재사용한다. Goal 편집이 작성한 Task 본문을 자동 재생성하지 않는다.

등록 준비는 최종 Decision ID와 registration key를 한 번 예약하고 완전한 PublishCommand와 digest를 저장한다. 사용자는 그 정확한 후보를 승인하며 등록은 저장된 명령으로 수행한다. source/Goal revision은 출처와 변경 안내이고, 이후 초안이 수정되었다는 이유로 이미 검토한 후보의 등록을 막지 않는다. 최신 초안과의 semantic equality 분류나 숫자 비교를 등록 gate로 두지 않는다. 편집 CAS는 다른 탭의 편집을 덮어쓰지 않기 위한 경계이며 승인 payload의 불변성과 구분한다.

한 작성 case에서 등록을 시도한 후보는 고정한다. 응답 유실 뒤 다른 후보가 제출돼도 기존 Decision과 receipt를 복구하며 UI는 실제 원래 구성을 표시한다. 등록 후 실행 이력이 없는 Goal의 DAG 병렬 가능·dependency-ready·claim 후보·자원/통합 대기는 기존 Flow scope preview로 보여 준다. 이후 실행 상태는 기존 runtime graph에서 조회한다. 어느 작성·등록 경로도 Start를 호출하지 않는다.

승인에는 실제 principal과 정확한 command digest를 결합한다. 등록 시 현재 target·authority를 확인하고, 모델 출력이나 일반 JSON import로 Decision 승인을 위조할 수 없게 한다. 결과가 불명확한 승인은 같은 준비/Decision을 조회하고, publish 응답 유실은 기존 command/digest의 Flow receipt로 복구한다. 새로운 승인·key·모델 재생성으로 미확정 등록을 우회하지 않는다. 등록은 Start하지 않는다. 실행·재시도·세션·예산은 기존 [Agent와 Studio Runtime](agents-and-runtime.md#agent-run과-실행-출처)과 [예산 계약](agent-run-budget.md)에 유지한다.

B6-UI의 기존 NodeRun/Lane에 대한 메시지 접수·안전한 경계의 전달은 독립 Room Request 실행과 다르다. 접수/대기/전달된 invocation을 구분하고, fixed input·목표·권한을 변경해야 하는 지시는 Flow의 별도 admission 경계로 전달한다. 실행 중 메시지 수신을 막거나 즉시 반영된 것처럼 표시하지 않는다.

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

### 공통 Task 명세 골격

Form, API와 향후 Design Room은 `/api/authoring/templates`가 반환하는 같은 `TaskContentTemplate`을 사용한다. 이 골격은 `GoalDraftTask.Content`의 사람이 읽는 명세 형식이며 별도 lifecycle이나 schema revision이 아니다. Browser는 새 작업에 골격을 채우고, 채우지 않은 원문 그대로는 preview와 publish가 거부된다. 기존 자유 텍스트를 자동 변환하거나 과거 draft를 보정하지 않는다.

```markdown
## 목표

[이 작업이 끝나면 달라지는 결과]

## 입력과 제약

- [사용할 자료, 인터페이스와 지켜야 할 제약]
- [관련 계약 변경이 필요하면 AGENTS.md의 공통 판단 원칙에 따라 채택안·이유·변경 계약·유지할 성질·미결 사항을 기재. 해당 없으면 생략]

## 기대 산출물

- [코드, 문서, 설정 또는 다른 산출물]

## 완료 조건

- [관찰 가능한 완료 조건]

## 검증

- 명령 또는 시나리오:
- 통과 증거:

## 범위 밖

- [이번 작업에서 하지 않을 것]
```

완료 조건은 Agent의 자기 보고가 아니라 test, build, 구조 gate, 실제 사용 시나리오 또는 owner receipt로 판정할 수 있게 적는다. 검증은 먼저 가장 작은 정식 경로를 지정하고, 전체 suite나 반복 검사는 변경 범위와 실패 근거가 요구할 때만 추가한다. 적용할 수 없는 항목은 삭제하거나 이유를 적으며 허구의 입력·증거를 채우지 않는다.

완료 조건은 판정 주체가 해당 시점에 접근 가능한 근거로 확인할 수 있어야 한다. 선행 Task의 accepted result, dependency 해제, admission과 게시 순서처럼 Flow가 소유하는 lifecycle 조건은 Goal/Flow 수용에서 확인하고 Implementer나 Reviewer가 제출하는 산출물의 완료 조건에 중복해서 넣지 않는다. Reviewer가 cross-Task 사실을 판정해야 한다면 해당 owner receipt를 review 입력으로 제공하는 경로부터 명시하며 검색이나 추정에 맡기지 않는다.

Task를 작성하는 설계 담당과 직접 개발 세션은 [AGENTS의 공통 판단 원칙](../AGENTS.md#설계구현검토의-공통-판단-원칙)을 적용한다. 사용자 목표와 현재 설계 수단을 구분하고, 요구를 막거나 특례를 만드는 제한은 유지·변경·제거·통합안을 비교해 결정한다. 현행 허용 목록 때문에 목표를 줄이거나 설계 판단을 구현 담당에게 전부 넘기지 않는다. 결정은 위 입력과 제약 또는 기존 설계/PR의 결정 위치에 남기고 다른 곳에서는 링크한다. 모든 Task에 대안 보고서나 새 승인 단계를 요구하지 않는다.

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

Target이 설정된 신규 development Task에는 현재 Task intent digest와 host authority에 묶인
conflict repair policy를 고정한다. 기본 action은 `original_implementer_resume`와 `reprepare`,
Task 전체 repair 한도는 개발 round 한도에서 최초 round를 뺀 값이다. Policy의 canonical digest와
budget reference는 승인 그 자체가 아니다. 실제 복구는 현재 Flow scope와 해당 policy를 포함한
초기 Task delegation의 승인을 별도로 확인한다. 기존 Graph에는 정책을 소급해서 추가하지 않는다.

운영 UI의 `새 목표 등록`은 목표 제목/설명, Task 제목/내용과 선행 Task 체크박스를 받는다. `GoalDraft`와 `/api/authoring/templates`, `/preview`, `/publish`가 일반 입력과 향후 #10 Design Room이 공유하는 authoring seam이다. Browser는 내부 Graph를 만들거나 command identity/revision을 입력받지 않는다. 서버가 등록 재확인용 무작위 key를 제공하고 Project/key에서 Goal·Graph·Node·command identity를 결정적으로 구성한다. 이 key는 권한이 아니며 모든 요청에 기존 Project/session/mutation fence를 적용한다.

현재 catalog는 `development` 한 가지다. Flow의 구현 → 통합 준비 → 구조 검사 → 독립 리뷰 → 통합 확인 단계 계약과 fix/triage executor를 조립하며 각 Task의 `T1`, `T2` 등은 사람이 읽는 표시 key다. 기본 retry 1회·최대 개발 round 3회는 NodeRun/개발 수정 정책이고 Agent Step cap이 아니다. 등록은 작업 환경·Crew·Tool authority를 만들지 않는다. 신뢰된 host의 `LocalAPIConfig.Development`가 있으면 그 target pin의 key를 Graph에 고정하고 기존 세션이 Task 설명 및 현재 Crew Agent/Role에서 실행 binding을 구성한다. 실행에는 별도 scope 승인이 필요하다. Target을 추정하거나 외부 저장소 경로를 사용자 입력에서 신뢰하지 않으며 기존 Graph를 자동 보정하지 않는다.

제목은 Objective, 설명과 작업 본문은 Description으로 현재 Flow bundle에 보존한다. immutable bundle digest는 본문까지 포함하고 ClaimMaterial은 제목과 본문을 함께 실행 입력으로 전달한다. preview는 저장이나 dispatch 없이 길이/필수 입력, 유효한 선행 선택과 순환 여부를 검사하고 오류를 입력 위치에 반환한다. 게시 때 같은 검증과 Flow Publish의 canonical validation을 다시 적용한다.

초안과 미확정 등록의 정확한 payload는 Project별 browser sessionStorage에 보존한다. 인증 정보는 저장하지 않는다. 취소는 폼을 닫고 초안을 보관하며, 응답 유실 때는 수정/새 등록을 막고 같은 payload로 Flow receipt를 재확인한다. 재시도에서 인증이 거절되어도 과거 commit 여부가 확정된 것은 아니다. storage 쓰기가 불가능하면 등록 전송을 막는다. 성공 후에만 다른 목표를 만들 수 있다. JSON 가져오기는 프로젝트 연결의 개발 도구에 남긴다. 다른 화면의 초안/재접속도 [운영 화면 복구](../web/README.md#초안과-미확정-결과-복구)의 동일한 비밀 제외·동일 identity 원칙을 따른다.

Bootstrap 입력기, 사용자 CLI/API와 test fixture도 Flow의 canonical Goal/Task publish command로 수렴한다. 편의를 이유로 외부 producer가 Flow table에 Task를 직접 seed하는 예외는 두지 않는다.

- 최초 생성부터 Graph validation, project scope, stable key와 command idempotency를 적용한다.
- Goal/Task/Graph, event와 receipt는 Flow transaction으로 함께 저장한다.
- 외부 producer는 state, NodeRun, Artifact 수락과 merge 결과를 직접 수정하지 않는다.
- Seed helper가 필요하면 Flow command를 호출하는 얇은 입력 adapter로 만든다.

M3/B2에서는 test harness가 이 경계를 검증한다. 이 문구가 B2에 사용자 CLI/API, Room publish나 direct DB seed를 추가하라는 요구는 아니다. B6-UI에서는 이미 정리한 Goal/Task 명세를 입력·가져와 같은 command로 등록하고, 실행 범위의 별도 승인 뒤에 실행한다.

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

B6-UI는 B6 이후 B7 전에 최소 운영 화면을 제공한다.

```text
1. 정리된 Goal/Task 입력과 Flow publish command
2. 전체 Project / 선택 Goal / Task까지 실행 범위 preview와 승인
3. 목록·Task Graph와 병렬/대기 관계
4. Task 상세, 현재·과거 NodeRun, 로그·Agent Lane·review/integration evidence
5. Project 역할 모델과 전역 provider multi-account/rotation 설정
6. 안전한 pause/resume·사용자 판단 전달과 기존 Lane 메시지 접수/전달 상태
```

Self-hosting 이후 C3에서는 다음 Design Room 기능을 연결한다.

```text
1. 독립 Room message UI/API와 Room Request dispatch
2. Facilitator 단일 Agent Chat
3. Challenger 호출과 Challenge mode
4. Goal Draft / Task Graph Draft
5. 사용자 publish
6. 기존 Flow Graph 화면과 source Design Room 연결
7. 다중 Agent Lane 협업과 Shared Board 확장
```

B6-UI의 목업은 제품 실행 코드가 아니다. UI가 자체 scheduler나 계정 reservation 정본을 만들지 않으며 상태 직접 성공 처리·unknown effect의 임의 해제를 제공하지 않는다. M2/M3와 relay-owned 작업 순서는 그대로 유지한다.
