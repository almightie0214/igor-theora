# Maestro

Maestro와 정상 workflow의 현재 경계는 [단일 실행·복구 계약](execution-recovery-contract.md)을 따른다.
일반 Conductor 조사는 공통 stop과 고정 입력에서 기존 Flow Node로 실행한다. 같은 Task prerequisite와
integration conflict도 같은 common Investigation 경로를 사용한다. Domain별 source/effect 검증은 Flow에
남지만 Maestro에 별도 analysis/repair lifecycle writer를 두지 않는다.

Maestro는 Igor Theora의 정상 scheduler가 아니다. Bridge process의 생존을 지키고, Flow의 정상 retry/resume 범위로 해결할 수 없는 incident에서 구조적 복구를 지휘한다.

현재 UI/API와 프로젝트 개발 loop의 supervised 기동은
[개발 runtime 실행 계약](supervised-development-runtime.md)을 따른다. API와 heartbeat는 같은
Bridge runtime 수명을 공유하며, 이 process 연결만으로 아래 conflict Conductor 실행까지
구현됐다고 해석하지 않는다.

```text
Flow
= 건강한 실행의 진행

Maestro
= 실행이 건강하지 않을 때의 생존과 구조 복구
```

## Process 위치

```text
OS service manager
└─ Maestro process
   └─ Bridge process
      ├─ Flow
      ├─ Crew
      ├─ Studio
      └─ Plugin Manager
```

Maestro는 Bridge가 crash, deadlock 또는 binary 교체로 종료되어도 살아 있어야 한다. Maestro 자체의 생존은 OS service manager가 담당한다.

## 두 부분

### Watchdog

모델을 사용하지 않는 최소 runtime이다.

```text
Bridge start / graceful stop / force stop
heartbeat and progress observation
hang and crash detection
restart backoff and restart limit
binary replacement and handoff
last known process identity
incident recording
```

Watchdog는 의미적 Task 판단을 하지 않는다. process가 살아 있는지, progress가 있는지, restart policy를 적용해야 하는지만 결정한다.

### Conductor

Incident의 의미를 분석하고 복구 방향을 정하는 Maestro 전용 Agent 역할이다.

```text
왜 Task A가 반복해서 실패했는가?
같은 Node를 다시 실행할 문제인가?
A의 설계를 바꾼 A′가 필요한가?
A에서 B로 가기 전에 C가 필요한가?
어떤 Artifact와 Agent Lane을 재사용할 수 있는가?
사용자 판단이 필요한가?
```

Conductor는 Crew에 등록된 Agent이고 Studio를 통해 실행된다. Studio가 정상화되지 않았다면 Watchdog가 먼저 Bridge를 재기동한 뒤 Conductor를 실행한다.
일반화 뒤에도 Conductor는 같은 Flow scheduler·Crew 권한·Studio loop를 사용한다. 원 업무와의 원인 연결을
원 업무 성공 dependency로 만들지 않으며, 복구 실행의 중단도 같은 실행·재개 계약으로 처리한다.

## 정상 실행과의 경계

다음은 Flow가 처리한다.

```text
provider overload
일회성 provider crash
usage route failover
같은 Node의 bounded resume/fresh retry
일반 review/fix loop
resource wait
integration queue wait
```

다음은 Maestro incident 후보다.

```text
Node retry/resume exhaustion
동일 Task의 반복된 의미적 실패
Ready Frontier가 비었지만 Goal이 terminal이 아님
resource나 lease가 장시간 전진하지 않음
Graph가 잘못되어 downstream input을 만들 수 없음
Bridge process crash/hang
recovery 후 동일 crash 반복
외부 effect 상태가 불명확해 자동 진행 불가
기계적인 3-way merge로 해결되지 않은 integration conflict
사용자 attention이 장시간 필요한 상태
```

Flow는 incident evidence를 immutable하게 기록하고 Maestro에 알린다. Maestro가 정상 NodeRun마다 승인하거나 개입해서는 안 된다.

Clean integration과 단순 head 전진은 Flow의 정상 경로다. Integration conflict는 동일 입력의 기계적 retry로 해결되지 않으므로 불필요한 provider/NodeRun retry를 소진하지 않고 conflict incident로 전달할 수 있다.

## Incident

### 일반 업무 중단

Flow는 공통 stop의 원 Run·result digest·Task intent를 보존하고 Maestro에 조회한다.
승인된 Conductor 실행 정책의 `InvestigateStops`가 있을 때 일반 조사 Node를 같은 Task에
등록한다. 원 업무의 성공은 조사의 prerequisite가 아니다. 조사도 일반 작업과 같은
상위 실행 budget과 exact resource/effect fence를 사용하며, `source.read`는 Crew가 허용한 경우에만 조사 Run에 공급된
고정 입력·Tool 원문을 읽는다. 다른 Agent의 private Lane과 원 workspace 쓰기는 제공하지 않는다.

조사 briefing은 analysis Run의 scratch만 보여주지 않는다. 원 source Run의 bounded Flow 진행 근거와
Studio가 봉인한 checkpoint·workspace status/diff source를 함께 제공한다. Studio 관측 실패는 receipt
누락·손상, stale ownership, path 누락, Git read 실패와 bounded content로 구분한다. 서로 다른 owner의
관측 시각은 그대로 유지하며 하나의 원자 snapshot이라고 표시하지 않는다.
Bridge는 exact 조사 claim의 원 Run·Task·work identity를 대조하고 Flow result digest와 bounded 정산
요약, 실제 progress checkpoint reference, 이미 봉인된 Studio source handle·size·projection digest를
관측 전용 envelope로 연결한다. `source.read`는 이 handle의 size 이내 bounded byte range만 연다.
일반 Session 작업에는 이 조사 snapshot을 자동 주입하지 않으며 원 claim·private Lane·workspace 경로는
공개하지 않는다. 관측 envelope는 원 실행 재개나 effect 정산의 authority가 아니다.
원 loop의 checkpoint 포인터가 비어도 Studio는 검증된 최신 progress row의 reference와 원문 digest를
`retained` 관측으로 제공한다. 이 읽기 전용 관측은 포인터·종료 결과를 보정하거나 continuity authority를 부여하지 않는다.

계획은 accepted repair_proposal Artifact로 보존한다. Maestro는 원 source·분석 Run에
결합한 command를 봉인하고, Flow/Studio/Crew의 현재 source·Graph revision·권한·workspace·
effect·budget 검증을 거쳐 원 업무에 구체적인 안내를 전달한다. 원 입력은 바꾸지 않는다.
검증된 원 업무는 같은 Agent/Lane/workspace와 누적 사용량을 이어가는 continuation이며, Task 성공은
후속 실제 실행과 기존 검토·게시 조건을 통과해야 한다.

사용자가 [명시적으로 다시 Start](execution-recovery-contract.md#task-current-lifecycle과-명시적-start)하면
고정한 checkpoint commit의 전체 tree에서 새 WorkflowRun과 정상 작업 체인을 시작한다.
새 claim·Session·Lane·workspace·budget을 사용하며, 이전 실행의 미확정 효과·receipt·사용량은
원 owner의 이력으로 보존한다. Maestro의 조사 결과는 history와 사용자 결정의 근거이며
그 자체로 새 Start나 새 예산의 실행 authority가 아니다.

같은 Start 내부의 자동 retry·continuation·completion recovery는 기존 실행 권한과 누적 예산을
유지한다. 조사 실패·소진만으로 필수 사용자 승인 단계를 추가하지 않는다. 원 workspace의
continuation을 검증할 수 없으면 기존 `RecoverTaskCompletion`과 Flow/Studio/Crew의 현재 owner
검증이 허용하는 fresh 작업을 같은 Start 내부에서 진행할 수 있다. 이 fresh 작업도 원 회계
lineage·소비·잔여 allowance·retry 정책을 이어받으며 새 Start의 새 예산을 자동 발급하지 않는다.
미정산 효과·권한·예산 조건이 충족되지 않으면 해당 owner의 대기·승인 경로를 유지한다.
server restart나 ordinary recovery poll은 새 Start를 만들지 않으며, 같은 Start의 허용된 복구를
진행할 수 있다.

동일 command의 전송 재시도는 원 receipt를 반환한다. 같은 명령의 미수신 응답은 재기동 뒤에도
회수한다. 재평가 가능한 owner 대기와 obsolete 명령은 성공 receipt와 구분하며, 한 Task의
차단이 다른 Task의 복구를 막지 않는다. 의미적 거절은 원 receipt에 이유를 남기고 같은 incident의
다음 계획 generation으로 연결한다. 조사 자체의 invalid submission, model 대기와 Tool 미확정
효과는 기존 Studio 처리·takeover 계약을 사용한다. 현재 지원하는 계획은 원 scope 안의 안내를
통한 continuation, 같은 Start의 owner-verified fresh 작업, 재관측 대기와 구체적 사용자 판단 요청이다.
모델이 `fresh_work` 권한을 발급하지 않으며, Conductor의 제안이나 같은 incident의 결정 재사용도
현재 source·scope·owner 검증을 생략하지 않는다.
임의 Graph DSL, 권한 확대, prerequisite/conflict 절차 전환은 포함하지 않는다.

continuation의 조건은 인용된 고정 입력 port와 exact digest로 제한하며 owner가 원문과 직접
대조한다. 자유 서술이나 외부 검증 완료 주장은 재개 허가가 아니다. observe와 조사 자체의
settled stop은 causal incident의 Flow·Crew·Studio 의미 관측 또는 recovery executable이 바뀐 뒤에만
재분석/재개한다. 재기동과 polling은 관측 변화가 아니다. unknown effect와 예산 거절은 해당
owner의 확인·승인 경로를 유지한다. 완료된 지휘는 polling에서 제외하고, 미수신 receipt는
Maestro의 봉인된 pending command에서 회수한다. 이력은 삭제하지 않는다.

Incident는 최소한 다음을 가진다.

```text
incident identity and class
source Goal / Task / Node / NodeRun
failure and retry history
latest Graph revision
input/output Artifact lineage
Agent, Skill, Tool and model history
workspace and effect state
available safe actions
process/runtime observations
```

Incident의 상태는 process 상태와 의미적 해결 상태를 구분한다.

```text
open
investigating
waiting_for_user
repair_planned
applying
resolved
parked
```

## Incident Room

복잡한 incident는 다중 Agent Room에서 분석할 수 있다.

```text
Incident Room
├─ Maestro Conductor
├─ Failure Analyst
├─ Planner
├─ 관련 Implementer
├─ optional Domain Specialist
└─ optional 사용자
```

참여 Agent는 각자의 Role Contract, Skill과 Tool Authority를 유지한다. Incident Room이라는 이유로 권한이 합쳐지지 않는다.

Shared Board에는 다음이 올라간다.

```text
failure evidence
current Graph
known safe Artifact
unresolved effects
candidate explanations
repair options
user decisions
```

## 복구 행동

### Integration conflict 복구

Conflict도 일반 Conductor Investigation을 사용한다. 일반적인 Graph 재설계·Incident Room UI 전체를
이 경로에 섞지 않고, 현재 허용된 conflict action만 typed plan으로 적용한다.

```text
Studio가 conflict evidence 반환
→ Flow가 해당 통합 경로 park + durable notification/common Investigation source/receipt 기록
→ settled target reservation release (unknown effect는 그대로 보호)
→ Maestro ReconcileInvestigations가 common Investigation 실행 요청
→ Flow NodeRun으로 Studio가 Conductor 분석 실행
→ accepted repair_proposal에 bounded Conflict action 저장
→ Bridge가 current target head / Studio lineage owner proof만 조합
→ Flow ApplyInvestigation이 source/revision/policy/scope/effect/head/lineage 재검증
→ reprepare 또는 deterministic development.triage → ordinary Fix/finalization
→ fresh Prepare → Gate → 독립 Review
→ Flow의 publish admission → Studio non-force publish / exact ref 확인
```

- Evidence에는 Project/Task/Prepare Run, implementation commit, target H, merge-base lineage, strategy,
  conflict 종류·경로·원본 reference/digest와 effect 상태를 포함한다. 원 conflict bytes는 이후 head가
  바뀌어도 rewrite하지 않는다.
- Conflict notification과 common Investigation source/receipt는 Flow settlement transaction이 함께
  저장한다. 별도 acknowledgment나 Maestro conflict progress table은 없다.
- Conductor는 Crew가 관리하는 역할이며 Studio의 normal Agent loop를 사용한다. 별도 conflict model/Tool
  runner가 없다.
- Maestro/Conductor는 원 Implementer Fix, isolated Fixer, fresh reprepare 또는 사용자 판단 같은 bounded
  방향을 제안한다. Flow가 current revision/policy/scope/effect/head와 source lineage를 다시 검증한 뒤에만
  workflow delta를 적용한다. Bridge는 이 단계 진행을 해석하지 않는다.
- Project policy가 허용하는 기존 목표·scope·권한 안의 conflict repair는 매번 사용자 승인을 받지 않고 진행할 수 있다. Goal 의미·권한·integration policy를 바꾸는 행동은 기존 승인 정책을 따른다. 지원하지 않는 일반 Graph 재설계가 필요하면 해당 경로를 park한다.
- Conflict Fix는 real `flow.development.fix_assignment` Artifact를 normal deterministic triage producer가
  만든다. 가짜 ReviewVerdict나 `Node.ConflictRepair` authority를 만들지 않는다.
- Maestro의 결정이나 Fix 성공은 Reviewer pass가 아니다. 수정 결과는 fresh Prepare/Gate/independent
  Review를 거쳐야 한다. Git 실행과 target ref mutation은 Studio internal executor, Node/Task 완료와
  다음 admission은 Flow가 소유한다.
- Known-settled conflict의 target reservation은 common source settlement에서 release되어 조사/model 대기
  중 같은 target의 독립 candidate 준비/검토를 막지 않는다. Actual publication은 normal reservation과
  expected-old-head로 직렬화한다. Unknown effect는 먼저 reconciliation한다.

검증에는 conflict 뒤 자동 진단·수정·재검토·게시, 잘못된 scope/revision의 repair 거부, notification/command 재전송, 복구 중 crash와 head 변경, 미검토 해결 결과의 게시 거부 및 독립 Task 진행을 포함한다.

### 같은 Node 재실행

다른 Agent, model, Skill set 또는 workspace rebuild로 같은 Node를 다시 시도한다.

```text
Node N
├─ Run 1..3 exhausted
└─ Run 4 / Maestro-authorized repair profile
```

Node 의미와 input/output contract가 같다면 새 Task를 만들지 않는다.

### Task supersede

기존 Task 설계 자체가 잘못된 경우 A′를 만든다.

```text
revision 1:
A → B

revision 2:
A  = exhausted historical Task
A′ = supersedes A
A′ → B
```

A의 history와 Artifact를 수정하거나 삭제하지 않는다. A′가 downstream을 그대로 이어받으려면 output contract가 호환되어야 한다.

### prerequisite 삽입

현재 같은 Task 안에서 진행 중 B의 누락 선행 업무 C를 넣는 좁은 경로는
[prerequisite 복구](flow-prerequisite-recovery.md)가 정한다. 업무 정의·진행 해석은 Flow workflow가
소유한다. 다음 Task 수준의 일반 삽입 예시는 별도 후속 범위다.

누락된 Task C가 필요한 경우 새 revision에서 삽입한다.

```text
revision 1:
A → B

revision 2:
A → C → B
```

C는 B가 요구하는 input Artifact를 명시적으로 만들어야 한다.

### subgraph park/cancel

안전하게 자동 진행할 수 없거나 사용자의 결정이 필요한 경우 관련 subgraph만 park한다. 독립 Task는 정책상 계속 진행할 수 있다.

### process restart

Watchdog가 Bridge를 정상 종료하고 재시작한다. 정상 종료가 불가능하면 bounded drain 뒤 강제 종료한다. 이름 기반 global process kill은 사용하지 않고 정확한 child process identity를 사용한다.

### binary replacement

새 binary 준비, 기존 Bridge drain, process 교체, health confirmation과 rollback을 관리한다. source merge와 running binary 교체는 별개의 사실이다.

## Graph revision authority

Maestro는 exceptional Graph repair를 지시할 authority를 가진다. 그러나 Graph storage를 직접 수정하지 않는다.

```text
Maestro
→ typed Graph revision command

Flow
→ current revision 확인
→ cycle/input/output/history/resource 검증
→ 새 Graph Revision append
→ Ready Frontier 재계산
```

이 경계는 Maestro를 단순 advisory Agent로 만들기 위한 것이 아니라, 의미적 authority와 구조 write owner를 분리하기 위한 것이다. policy가 허용하면 Maestro command는 사람 승인 없이 적용될 수 있다.

## 사용자 승인 정책

Incident 행동은 위험도에 따라 project policy로 정한다.

### 자동 허용 가능

```text
같은 Node의 Agent/model 교체
read-only 조사 Node 추가
기존 output contract를 유지하는 prerequisite 추가
park와 bounded restart
기존 목표·권한을 유지하는 integration conflict 분석·수정 경로 요청
```

### 명시 승인 권장

```text
Goal 의미 변경
Tool Authority 확대
external Plugin 설치
secret/network permission 추가
integration policy 변경
force operation
```

Bootstrap 단계에서는 source가 Git으로 보호되더라도 force-push, destructive delete와 credential 변경은 자동화하지 않는다.

## Restart 후 복구

현재 same-Run claim transfer, 원 admission·Lane 복원과 늦은 정산은
[공통 실행 재개](execution-resume.md)를 따른다. 재시작만으로 모든 Run을 interrupted로 바꾸거나
새 NodeRun을 만들지 않는다. 이미 terminal인 Node와 Artifact를 유지하고 원 checkpoint·workspace·
효과·누적 소비를 확인한다. Flow가 현재 scope·claim·자원과 continuation policy를 검증한 뒤
같은 실행의 남은 경계 또는 명시적으로 승인된 후속 Run을 진행한다. 실제 unknown 효과는 보존하며,
정상 경로로 전진할 수 없는 근거 있는 중단만 Maestro의 의미적 복구 대상으로 보낸다.

restart 자체가 모든 Task와 Goal을 실패시키지 않는다.

## Progress와 stuck 판정

단순 wall-clock timeout만으로 stuck를 판정하지 않는다. progress evidence를 본다.

```text
NodeRun event sequence advance
Model Invocation activity
Tool progress/receipt
Artifact production
Room user wait
resource lease state
```

정상적인 장기 model/tool 실행과 deadlock을 구분하기 위해 Node/Tool별 activity policy를 둔다.
중단의 원인·다음 owner/action·재평가 trigger는 공통 실행·복구 계약을 따른다. heartbeat나 반복 횟수만으로
진전을 선언하거나 숨은 step/no-progress 상한을 만들지 않는다.

## Maestro가 하지 않는 일

- 정상 Ready Frontier scheduling
- 모든 NodeRun의 retry 승인
- provider HTTP request 조립
- Agent Role, Skill과 Tool Authority 수정
- Room context 컴팩션
- Git merge의 실제 process 실행
- 실행 evidence rewrite
- 자기 자신의 Tool 권한 확대

일반 Investigation이 같은 Flow scheduler를 사용하며, prerequisite와 conflict도 그 command·receipt
경로로 연결된다. 별도 수동 복구 command, Incident Room 전체, 일반 Task supersede와 binary
replacement/rollback은 이 경로의 자동 실행 조건이 아니다. 과거 B1–B6/M2–M3 단계의 구현 순서는
Git 이력에 둔다.
