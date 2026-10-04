# 단일 실행·복구 계약

> Flow·Crew·Studio·Maestro·Bridge 사이의 현재 실행·복구 계약이다.
> 변경 이력과 검증 근거는 [설계 이슈 #343](https://github.com/almightie0214/igor-theora/issues/343)부터 [수용 이슈 #355](https://github.com/almightie0214/igor-theora/issues/355)까지의 연결 PR에 둔다.

## 1. 정본의 범위와 읽는 위치

**한 lifecycle에는 한 writer, 한 workflow에는 한 정의·해석 owner를 둔다.**
이 문서는 subsystem 사이 실행·복구의 공통 의미를 정의한다. 별도 subsystem,
RecoveryManager, runner, scheduler, checkpoint store, 범용 DSL 또는 내부 버전 호환 계약이 아니다.
구체적 타입·table·API는 각 owner의 현재 source가 정하며, 쓰이지 않는 틀을 먼저 추가하지 않는다.

| 계약 | 정본과 이 문서의 경계 |
| --- | --- |
| process 배치와 상위 subsystem 책임 | [architecture](architecture.md). Flow/Crew/Studio는 Bridge process 안, Maestro는 밖이라는 배치를 유지한다. |
| kernel의 WorkflowRun/claim/수락, integration 안전 | [graph-execution](graph-execution.md). 이 문서 §2–3은 workflow와 kernel의 책임을 정한다. Task Graph revision·진행 CAS는 내부 계약 버전이 아니다. |
| Crew 권한, Studio 실행, Reviewer 격리 | [agents-and-runtime](agents-and-runtime.md). 권한 원본과 실제 capability, admission과 실행 evidence의 구분을 유지한다. |
| 신규 시도·호출 확인·late settlement | [execution-resume](execution-resume.md). 이 문서의 효과 분리·중단 계약은 그 기존 owner 경로를 확장하며 새 replay engine을 만들지 않는다. |
| 배정·WorkRequirement·WorkSession·workspace 승계 | [work-session](work-session.md). briefing은 이 원본·projection을 연결하며 복제하지 않는다. |
| Watchdog와 Conductor의 의미적 복구 권한 | [maestro](maestro.md). 현재 일반 조사와 prerequisite/conflict 연결도 같은 owner 경계를 따른다. |
| Role의 현재 자연어/출력 계약 | [Implementer](../roles/implementer/agent.md), [Fixer](../roles/fixer/agent.md), [Reviewer](../roles/reviewer/agent.md), [Conductor](../roles/maestro-conductor/agent.md). 공통 제출/중단은 [Studio 제출 처리](../internal/studio/submission_processing.go)와 Flow stop projection에 연결한다. 구현 reference는 모델 제출 뒤 `finalize_implementation`이 발급하며, 일반 Conductor는 Investigation source와 고정 입력을 기존 loop에서 조사한다. |
| 비용·감독·progress | [agent-run-budget](agent-run-budget.md). [Budget Conductor](../roles/budget-conductor/agent.md)의 독립 assessment와 worker checkpoint를 혼동하지 않는다. 같은 budget 원본을 승계한다. |
| domain별 보존할 acceptance | [prerequisite](flow-prerequisite-recovery.md), [conflict](flow-conflict-repair.md), [publish](integration-publish.md), [reservation settlement](integration-reservation-settlement.md). domain 제약을 없애는 것이 아니라 절차 정의의 owner를 옮긴다. |

과거 B1–B6/M2–M3 단계의 구현 설명은 Git 이력으로 확인한다. 현재 재개·호출 확인과 같은 Task
prerequisite는 아래 단일 계약을 사용한다. domain 문서는 공통 의미를 복제하지 않고 이 문서에 연결한다.

## 2. 책임과 한 번의 실행 경로

| 경계 | 유일한 책임 | 하지 않는 일 |
| --- | --- | --- |
| Flow kernel | Goal/Task/Task Graph/WorkflowRun, 직접 등록 업무·required 결과, 불변 실행 origin과 current execution authority, 자원 예약, 고정 입력·권한 검증, 결과 수락과 command receipt | provider wire 해석, model/Tool/Git 실행, workflow별 단계 이름으로 다음 업무 결정 |
| Flow 안의 workflow 정의·해석 | 업무 종류·입출력·결과 조건·outcome을 해석하고 source-linked 후속 업무와 required 조건을 한 번 계산 | 별도 writer/store/scheduler, Bridge나 Maestro에 단계 해석 재위임 |
| Crew | Agent/Role/Skill/Tool 권한 및 형식 계약, 현재 허용 상한과 grant/deny | model 주장이나 Maestro 요청을 새 권한으로 승인, Flow lifecycle 쓰기 |
| Studio | 단일 model/Tool loop, 응답 처리·context/checkpoint, workspace/process/Git 효과·usage 원본과 provenance | Task 성공·후속 업무 수락, provider 종료·usage를 추측해 확정 |
| Maestro | 별도 process의 Watchdog, 정상 진행 불가의 의미적 조사·복구 방향과 정책 내 명령 | 정상 매 Run 승인, 직접 model/Tool 실행, Flow SQL 쓰기, Reviewer pass 발급 |
| Bridge/UI | 인증·transport·composition·owner 결과 투영 | 업무 단계 진행, 효과 정산 성공 추정, 독자적 실행 적격성·재개 허가 |

정상 실행은 `Flow 업무/claim → Crew 권한 → Studio 실행/근거 → workflow 해석 → Flow 수락`이다.
workflow는 순수한 등록 계획을 만들고 kernel은 exact source/result·고정 input·현재 진행 CAS·scope·권한·budget·
resource를 검증한다. accepted result, 후속 업무·required 조건, checkpoint·Run/Task projection, event와 receipt는
같은 Flow transaction으로 원자적으로 수락한다. model/Tool/Git 효과는 그 transaction 밖에서 수행한다.

정상 교정·retry로 진행할 수 없으면 owner 근거를 보존해 Maestro에 전달한다. Conductor도 Crew의
역할로 같은 Flow scheduler와 Studio loop를 사용한다. 복구 결과는 원 작업과 현재 조건에 대조해
수락한 뒤 재개·계획 수정·명시적 중단으로 연결한다. 복구 실행의 장애도 같은 경로의 입력이다.
Bridge가 죽었으면 기존 Watchdog가 정확한 process identity로 process를 먼저 복원한다.
process 재기동은 의미적 해결이나 Tool 종료의 증명이 아니다.

복구 source와 실행의 **원인 연결**은 source Task의 성공 dependency가 아니다. 막힌 업무가
성공해야 조사할 수 있는 순환을 만들지 않는다. 조사도 같은 권한·예산과 exact resource/effect fence를 사용한다.
살아 있는 실제 writer의 자원 경합을 우회하지 않되 무관한 읽기·조사·정산·독립 작업까지 전역 차단하지 않는다.

## 3. 공통 의미 계약

### 실행 identity와 데이터 보존형 구조 전환

Flow는 신규 시도마다 전역 유일한 `ExecutionID`를 발급하고 Studio는 그 ID를 공유한다.
하나의 ID에는 하나의 executor만 존재하며 종료된 ID를 다시 활성화하지 않는다. Flow 실행에
Studio admission이 없을 수 있으며(native 업무 또는 admission 전 중단), 있으면 정확히 하나다.
서버 runtime/scope epoch, claim token, 실행 lease와 같은 ID의 재획득·takeover는 사용하지 않는다.
실행권은 Flow의 현재 Start·Workflow·업무 진행과 current execution, 현재 Crew 권한으로 판정한다.
OS의 data-directory 단일 인스턴스 lock은 유지한다. Studio cursor는 기록 순서와 CAS이며
executor 교체 토큰이 아니다. UI `readEpoch`, 지식 `AuthorityEpoch`, Maestro의 SpawnID와
process generation, scope revision·Stop generation은 각자의 기존 의미를 유지한다.

OS lock 획득 뒤 신규 admission 전에 Flow는 남은 running 업무의 실행권을 종료하고 pending으로
돌린다. 원 current execution 참조는 보존하여 이력을 잃지 않는다. 실패 결과를 합성하지 않는다.
아직 Stop되지 않은 수락된 Start는 기존 복구 정책·retry·누적 예산 안에서 자동으로 새 시도를
만들 수 있다. E1 권한 종료의 확인과 E2 생성·current execution 교체는 같은 Flow transaction에
속하며, 중복 복구 요청은 E2를 추가로 만들지 않는다. 결과 없는 process restart는 의미적 작업 실패가 아니므로 startup은 retry_count와 retry_delay를 보존한다. 새 ID 발급만으로 MaxRetries=0인 수락된 Start를 막지 않는다. 실패·감독 정책의 retry 계산은 기존 실패 판정 경계에서 수행한다. Startup scan 자체는 scope 승인이나 예산 충전이 아니다. 같은 Start의 retry/Fix도 필요한 새 ExecutionID를 사용하고 누적 계정을 유지한다.
명시적 checkpoint Start만 새 Workflow·전체 업무 체인·새 allowance를 사용한다.
동일 HTTP Start command replay는 원 receipt만 반환하며 dispatch를 재실행하지 않는다.

Capacity 대기는 살아 있는 원 executor가 이어간다. 대기 전 검사만으로 다음 dispatch를
허용하지 않는다. 대기 후 admission과 dispatch 경계를 Stop과 직렬화하여 Stop 이후 새 효과를
막는다. E1의 늦은 결과는 E1 이력과 정산에만 반영하고 E2나 현재 WorkUnit의 accepted result·
producer pointer를 바꾸지 않는다. E1의 늦은 usage는 E1 예약과 같은 Start의 누적 budget에
반영하며 E2 예약을 정산하지 않는다. 원 효과의 확인과 새 실행권 발급은 독립된 경계다.

이번 사용자 승인에 한해, 위 실행 계약으로 전환하는 데 필요한 데이터 보존형 schema 재구성을
허용한다. `flow_claims`에 의존하던 자원 FK는 불변 실행의 정확한 `(Project, ExecutionID)`로
옮기고 claim 삭제 cascade를 제거한다. 과거 Project별 Flow ID가 같아도 다른 실행이며,
기존 전역 Studio ID와 Flow ID의 원 연결을 보존한다. 신규 공유 ID 규칙을 과거 행에 소급해
ID·receipt bytes·digest를 다시 쓰지 않는다. 과거 연결은 이력 조회·정산에만 사용하고 구형
executor를 재개하는 경로를 남기지 않는다.

전환은 owner의 원자적 transaction으로 수행한다. 복사본 또는 fixture에서 원 ID, receipt 원문,
digest, 정확한 FK, 미정산 예약의 보존과 실패 rollback·반복 적용·재개방을 검증한다.
범용 migration framework, 내부 계약 버전, 이중 실행 schema·fallback과 원 행의 임의 보정은
추가하지 않는다. credential·config 원본은 전환 대상이 아니며 비밀값을 조회·출력·전송하지 않는다.
운영 DB 전환·배포는 검증된 통합 후보 보고 뒤의 별도 적용 경계다. 이 문서의 계약 변경만으로
검증 성공이나 운영 전환 완료를 주장하지 않는다.

### 물리 점유와 미확정 이력

자원 경합의 정본은 현재 runtime의 살아 있는 executor·operation이다. 영속 operation·intent의
unknown은 과거 결과가 미확정이라는 뜻이며 재기동 뒤의 durable lock이 아니다. 기존 ID의
중복 dispatch 금지와 원 receipt·digest·usage 보존은 유지한다. 실제 writer가 살아 있으면 같은
key의 새 효과를 막고, 종료·descendant join·stdio drain이 끝난 뒤 물리 점유를 해제한다.
취소 요청, Flow result, registry 부재 또는 Job의 ActiveProcesses=0만으로 join을 대신하지 않는다.

Windows native child는 생성 시 Job 목록에 원자적으로 결합한다. 실행 전 Job assignment와
CreateProcess 사이의 틈을 두지 않으며 KILL_ON_JOB_CLOSE와 정확한 child process handle의
종료 대기를 사용한다. 종료 시 Job의 신규 process 결합을 막고, 확인한 구성원의 handle을
확보한 뒤 Job 종료·빈 상태와 확보한 handle의 종료를 기다린다. 이미 종료 중이라 Job 목록에서
사라진 process의 모든 대기 I/O 완료까지 증명하는 계약은 아니다. Job의 빈 상태나 이름 소멸만을
전체 I/O 완료의 증거로 쓰지 않으며, 실행 가능한 writer가 남은 상태에서는 점유를 해제하지 않는다.
재기동은 OS data-directory lock을 획득하고 이전 native child의 종료
경계를 통과한 뒤 admission을 연다. Native wrapper 밖에서 생성한 process나 PowerShell
bootstrap의 stdin EOF를 같은 보장으로 확대하지 않는다. 특히 bootstrap parent의 강제 종료가
모든 launcher child의 종료를 보장한다고 주장하지 않는다. 이 계약의 native 검증 결과는 해당
candidate evidence로 확인하며 이 문서 자체가 플랫폼별 검증 성공을 뜻하지 않는다.

Integration queue의 target별 unique index와 현재 round의 순서 조정은 유지한다. Retired
Workflow의 예약은 원 실제 writer가 종료된 뒤 기존 owner release 경로로 해제한다. 원 unknown
intent bytes를 성공으로 바꾸거나 삭제하지 않으며 현재 round의 예약을 함께 풀지 않는다.
과거 unknown 자체가 다른 Task나 같은 target의 새 작업을 영구 차단하지 않는다.

정식 게시 범위는 operator가 고정한 local bare repository다. 게시마다 expected-old H를 Git
ref transaction의 CAS로 대조한다. 원 M이 현재 ref이면 exact tree와 owner 근거로 확인하고,
H이면 현재 권한 아래 기존 게시 retry 경로를 검사한다. 다른 N이면 ref 충돌로 처리하여 새
Prepare·Gate·Review 경로에서 현재 head를 평가한다. M 반영 응답을 잃은 뒤 N으로 전진했어도
과거 intent는 unknown 이력으로 남을 수 있으며 N을 되돌리거나 target을 영구 점유하지 않는다.
이는 과거 M의 성공을 소급 합성하는 규칙이 아니다.

채택 이유는 프로세스 종료와 미확정 업무 결과를 영속 lock 하나로 합치던 경로를 제거하고,
실제 동시 writer 경합·Git CAS·원본 정산을 각 경계에서 처리하기 위함이다. trusted-local의
network·credential·Git ref 접근은 sandbox가 아니다. 기록하지 않은 arbitrary remote mutation의
종료·중복 방지·자동 복구는 보장하지 않는다. 지원하지 않는 게시 transport도 허용하지 않는다.

### Task current lifecycle과 명시적 Start

Task의 current lifecycle은 `registered`, `running`, `completed`다. 원 execution 관측·업무 결과와 실행 종료 원인은 이력과 dependency 판단에 남지만 current lifecycle을 늘리지 않는다. `running`은 current execution authority 아래 actual active Run이 있을 때만 성립한다. 오류, Stop, process 종료와 server 종료 뒤 미완료 Task는 `registered`다.

Project·Goal·Task Start는 현재 command의 immutable target, Graph range와 membership을 한 번 승인한다. Project에는 current execution을 하나만 두며 새 command는 이전 current membership을 합치지 않고 교체한다. 같은 command replay는 원 receipt를 반환한다. 수락된 Start가 Stop되지 않았다면 재기동 후에도 기존 정책과 누적 예산 안에서 dependency-ready Task와 새 ID의 자동 복구를 승인할 수 있다. 종료된 실행 ID와 scope history 자체는 실행권이 아니다.

새 Start는 같은 Goal·Task에 새 WorkflowRun과 전체 정상 체인을 원자적으로 등록한다.
최초 Start와 체크포인트 Start는 시작 commit 선택 뒤 같은 등록 경로를 사용한다.
기존 Task를 다시 publish하지 않으며, 이전 accepted 단계·dependency 결과·승인·Session을 복사하지 않는다.
새 WorkUnit·WorkExecution·claim·workspace·Session·Lane·AgentRun을 사용한다.

체크포인트는 WorkPreservation.Commit/Reference의 전체 작업 트리다. IndexCommit은 시작점이 아니다.
Bridge가 해석한 정확한 commit C를 Flow의 Start receipt와 workflow 입력에 고정하고 Studio가
새 checkout과 정상 index를 만든다. 기존 디렉터리·dirty 파일·staging·index.lock은 그대로 둔다.
문맥은 선택적 참고 자료이며 없으면 현재 Task 요구로 시작한다. 과거 loop·Session head·usage
자료의 부재를 새 Start의 복구 자격 검사로 만들지 않는다.

같은 요청 ID와 payload는 ref가 이동해도 최초 commit과 실행 receipt를 반환한다. 같은 ID의
다른 payload는 거절한다. 현재 실행 중 별도 Start는 already_running이며 새 workflow나 예산을
발급하지 않는다. Flow의 owner transaction이 경합을 직렬화한다. 새 Start의 새 WorkUnit은 새
budget identity를 갖지만 한 Start 안의 loop·retry·Fix는 누적 계정을 유지한다. 옛 usage와 늦은
응답·효과 receipt는 원 실행에 정산하며 옛 AgentRun에서 새 모델·Tool을 dispatch하지 않는다.
재기동 시 원 admission과 일치하는 봉인된 terminal 근거는 원 claim 관찰에만 사용한다.
누락·손상된 과거 근거는 원 보호를 유지한 채 건너뛰며 새 admission의 전역 조건으로 삼지 않는다.
완료 제출의 추가 owner 봉인을 loop 결과만으로 합성하지 않는다. 이미 관찰된 settled 종료와
모든 operation·call 정산이 확인되면 원 점유만 해제하고 새 workflow의 업무 결과는 바꾸지 않는다.

구현 시작 C와 게시 대상 head H는 별개다. Prepare는 현재 H와 완성된 구현을 합성해 후보 M을
만들며 Gate·Review는 H→M 전체를 검사한다. C에 이미 포함된 변경도 검증 범위에서 제외하지 않는다.
새 publication-base 계층은 두지 않는다. 현재 Crew·권한·예산과 명시적 integration/ref 보호는
유지하며, 원 unknown을 성공으로 바꾸거나 원 명령을 replay하지 않는다. 일반 process의 exact
local-release는 로컬 점유만 해제한다. 기록하지 않은 arbitrary remote mutation까지 자동 복구하는
보장은 없으며 trusted local network와 ref 접근은 격리 경계가 아니다.

한 Start 안의 자동 Task 완료 복구는 accepted ancestor·exact input·독립 sibling을 보존하고
미완료 구간만 교체한다. owner가 확인한 continuation 또는 fresh 교체는 원 source/result에 결합하며,
Flow의 수락된 Start·현재 Workflow·scope·hold 검증과 Studio/Crew의 기존 회계·효과·권한 검증을
통과해야 한다. fresh workspace도 `FreshRecovery` ancestry와 retry 사용량을 유지한다.
이 검증은 명시적 새 Start의 자격 조건이 아니며, 새 Start에서 옛 AgentRun을 재개하지 않는다.
Flow가 발급한 WorkUnit ID와 source/finalization WorkUnit 참조, 그 ID에서 파생한
`SessionPurpose`와 기본 family인 `ContextKey`는 원 identity를 그대로 사용한다.
Preserved source의 `AccountingContext`도 같은 family 참조다.
반복 recovery로 길어진 ID에도 Studio 자체 key의 256-byte 상한을 적용하지 않는다. 이 상한을
유지하면 Flow가 수용·저장한 업무를 Studio가 거절하며, ID 재작성은 기존 owner 근거를 바꾸기
때문이다. 이 참조들은 빈 값·잘못된 UTF-8·양끝 공백·NUL/CR/LF를 거절하고
exact scope와 source 검증을 유지한다. Purpose는 Session 선택·비교에 쓰는 Flow 참조이며
경로·Git ref·실행 명령이 아니다. ContextKey의 checkpoint ref와 저장 경로는 기존 digest를
사용한다. Studio의 Session·Run·명령 key 상한과 Project·Goal·Task scope 검사는 유지한다.

Startup scan, 일반 mutation wake, account 변화와 recovery poll 자체는 새 execution authority를 만들지 않는다. 현재 수락된 Start 안의 정상 스케줄링과 자동 복구는 기존 owner 권한·예산 검증을 따른다. Stop이나 execution 종료 뒤에는 이 signal로 새 claim·provider·Tool·process·Git 효과를 시작하지 않는다. 이미 durable한 terminal owner receipt는 effect-free로 관찰할 수 있지만 새 execution authority가 되지 않는다. intent-only operation은 같은 effect identity만 보호하며 비충돌 Graph work와 fresh Task Start를 전역 차단하지 않는다.

### 3.1 원본, checkpoint와 briefing

Flow의 목표·완료 조건·exact input·accepted Artifact·claim/WorkflowRun/remaining work, Crew의
Agent/Role/권한 snapshot, Studio의 context·cursor·응답/Tool receipt·workspace·계량과 Maestro의
incident/command를 각 owner에 한 번 보존한다. model이 주장한 완료와 owner가 검증한 완료를 분리한다.

briefing은 원본 reference·digest·관측 시점과 필요한 제한된 내용을 조합한다. 서로 다른 owner의
관측을 원자적 snapshot인 것처럼 표시하지 않는다. 참조만 주고 필수 내용을 실제 읽을 수 없게
하지 않으며 Tool 없는 Conductor/Reviewer에도 승인된 입력으로 필요한 근거를 제공한다.
원문 접근·redaction·private Lane 격리는 그대로 유지한다. snapshot을 읽었다는 사실은 실행권이 아니다.

일반 Investigation은 원 source Run의 Flow result/checkpoint/remaining work, Crew authority와 Studio
manifest/workspace/effect/accounting 관측을 owner별 identity·digest·관측 시각으로 전달한다. 필요한
checkpoint·workspace 내용은 live path가 아니라 `source.read`로 열 수 있는 bounded immutable source다.
Maestro는 이 근거로 verified continuation, 같은 Task의 safe fresh 또는 owner wait를 봉인한다.
Flow와 Bridge는 적용 직전에 exact source와 현재 owner 근거를 다시 확인한다. 같은 causal incident,
같은 의미 관측과 같은 recovery executable에서는 기존 command/receipt를 재사용하며 replacement Run,
polling이나 동일 binary의 process restart만으로 새 분석을 만들지 않는다. recovery executable이 바뀌면
같은 owner 근거도 한 번 다시 판정할 수 있지만 내부 계약 revision이나 호환 분기를 만들지는 않는다.

### 3.2 응답 수신, 처리와 다음 context

수신한 응답과 그 처리 결과를 분리한다. 원 응답 identity/digest에 accepted, rejected 또는 partial
처리를 연결하고, 거절 근거·교정 입력·cursor 전진이 crash 뒤에도 같은 결과로 수렴하게 한다.
저장 실패는 처리 완료가 아니며 오류를 잃은 채 다음 모델 호출로 진행하지 않는다.

새 turn은 첫 효과 전에 모든 호출의 구조·인자·노출 권한을 preflight한다. 원인 호출과 그 때문에
실행하지 않은 형제를 구분한다. 유효한 call identity에는 해당 거절/미실행 결과를 연결한다.
call 연결 자체가 손상됐으면 원문을 보존한 응답 단위 거절과 provider 계약에 맞는 교정 입력을 쓴다.
가짜 call ID, Tool receipt나 실행하지 않은 process intent를 만들지 않는다.

복원 시 이미 완료된 call은 원 receipt를 먼저 소비한다. 현재 PATH·권한·설정의 변경으로 과거
완료 효과를 다시 실행하거나 전체 turn을 미실행으로 바꾸지 않는다. 미처리 부분은 owner의 실제
경계 증거로 구별하고 새 효과 직전 claim·현재 권한·경로·자원을 다시 검사한다.

유효 Tool 정의는 Crew 권한과 Studio 실제 capability/schema의 교집합으로 한 번 구성한다.
동일 이름·동일 정의는 한 번만 노출하고 상충 정의는 구성 오류다. Crew의 빈 ceiling/deny와
Studio broker 미연결을 구별한다. configuration 오류를 모델의 인자 교정으로 무한 반복하지 않는다.
기존 admission과 저장 요청 bytes를 뒤에서 정규화하지 않는다.

현재 작업 상태 갱신은 `context.update`의 explicit `expected_state_revision`과 ID-keyed delta로만
수락한다. 결정·질문·관측 상태·대상별 검증·unverified·남은 일·pending/pin/source를 구분하고
생략 항목을 유지한다. stale delta, Pager candidate 또는 response는 현재 state/head를 덮지 않으며
수신 bytes와 거절 evidence만 보존한다. bounded Work Trail은 owner state·receipt와 #371 sealed
handoff의 claim/limitation을 투영할 뿐 현재 상태나 완료를 복원하는 정본이 아니다.

최초·follow-up·restart/resume와 새 invocation은 같은 final-envelope/Paging admission을 거친다.
비교 가능한 high-water에서만 completed causal prefix를 page-out하고, archive·successor View·
generation·head를 state/history/pending/effect/loop fence CAS 뒤 함께 publish한다. no-progress,
protected-only 초과 또는 hard-admission 실패는 변경 조건을 가진 park이며 동일 attempt를 반복하지
않는다. no-send reservation은 정산한 뒤 fresh selection identity로 다시 준비한다. 반대로 이미
committed dispatch는 current state, Work Trail이나 retrieval로 재합성하지 않고 저장된 exact
request만 replay한다.

Crew가 정한 Role 형식과 Studio의 제출 처리, workflow의 업무 의미/coverage/binding 검증,
Flow의 결과 수락은 별개다. invalid final도 위 durable 교정 경로를 사용한다. 지원되지 않는 제출
형식이나 아직 공급되지 않은 canonical reference를 모델이 만들어내게 하지 않는다.

### 3.3 의미, 물리 효과, 계량과 실행권

다음 네 질문을 하나의 `success` 또는 `waiting` 값으로 합치지 않는다.

| 질문 | 근거와 판정 |
| --- | --- |
| 업무 의미가 충족됐는가 | 모델 제출은 주장이다. workflow가 의미를 해석하고 Flow가 고정 입력·완료 조건과 결과를 수락한다. |
| 실제 operation은 어디까지 수행됐는가 | Studio의 intent·dispatch·response·Tool/process/Git receipt와 owner 확인. 수신/종료/성공/unknown을 구분한다. |
| 얼마를 소비했고 무엇이 미확인인가 | Studio 원 usage와 같은 누적 budget lineage. unknown은 0이 아니며 supervisor의 보수적 차감은 provider 확정 usage가 아니다. |
| 지금 새 효과를 시작할 수 있는가 | 현재 Flow execution authority·scope·resource·budget 및 Crew/Studio 실제 사용 권한. 과거 admission이나 receipt replay는 대체물이 아니다. |

**receipt 부재는 미실행 증거가 아니며, settled는 성공 또는 retry 허가가 아니다.**
원 receipt/usage의 늦은 확인은 원 invocation·reservation·effect identity에 정산한다. 후속 Run의
cursor·terminal 결과·자원 해제를 과거 실행자가 쓰지 못한다. 같은 근거의 재전송은 이중 차감하지 않는다.
restart·route 변경·new Run·recovery는 누적 소비나 미정산 효과를 초기화하지 않는다.

미완결 model-only 시도의 소비 포기는 원격 종료 확인이 아니다. 마지막 durable worker checkpoint,
실제 provider capability와 남은 예산으로 판단하고, token supervisor는 자기 frozen assessment를
기준으로 판단한다. 새 invocation은 새 예약과 현재 admission을 필요로 한다. provider 내부 mutation
가능성, 실제 unknown Tool/process/Git에는 model-only 포기 규칙을 적용하지 않는다.
로컬 점유 해제, 원격 상태의 불확실성, usage 보완과 충돌 자원 보호는 각각 남긴다.

미완결 Tool의 원 receipt와 그것을 다음 context에 전달한 처리 상태도 구분한다. Studio는
소비 당시 원문·digest와 중단 안내를 불변 보존하며 완료 효과를 재실행하지 않는다. Flow는
검증된 로컬 writer 종료 근거로 해당 자원을 해제할 수 있지만 역사적 unknown을 settled로
바꾸지 않는다. 임의 process의 network 효과와 Git 게시 대상은 별도 보호를 유지한다.
구체적인 저장·재관측 경계는 [공통 실행 재개](execution-resume.md)를 따른다.

### 3.4 command, 중단과 재평가

Project·Goal·Task의 current execution과 중지는 Flow의 scoped execution control이 소유한다. stop은 durable hold와 현재 exact 실행권을 먼저 commit한 뒤 Bridge의 cancellation registry에 전달한다. 종료가 확인된 writer의 dirty 보존만 좁은 snapshot 권한으로 수행하며 모델·Tool 재시작을 허가하지 않는다. Start는 frozen preview membership으로 current scope를 교체하고 새 WorkflowRun과 고정 checkpoint 입력을 등록한다. 조회·기동·cache miss는 Start를 대신하지 않는다.

cancel 전달, local process/descendant 종료, recovery readiness와 과거 effect/usage certainty는 별도 관측이다. stop receipt나 registry 부재만으로 local 종료를 확정하지 않는다. 반대로 remote effect/usage unknown만으로 확인된 local 종료를 영구 처리 중으로 표시하지 않는다. 일반 wake는 owner 재관측 신호이며 start/stop 권한을 만들거나 해제하지 않는다.

새 owner command는 stable identity, payload digest, source checkpoint/receipt, expected revision,
대상 scope와 현재 권한·budget·resource 전제에 결합한다. 동일 ID/동일 payload의 replay는 원 receipt를
반환하고 동일 ID/다른 payload는 충돌이다. 기존 receipt 조회와 **새 효과**의 현재 전제 검사를 분리한다.
기존 wait receipt를 다시 읽는 것은 새로운 admission이 아니다. 재평가한 입력으로 새 command를
요청하고, 현재 claim 인증·CAS·실제 효과 직전 검사를 다시 거친다. DB 멱등성은 외부 exactly-once가 아니다.

중단에는 reason, 실제 실패 단계, 정제된 원 오류와 원본 reference, 미완료 업무, 효과/자원 범위,
다음 owner·가능한 action 및 재평가 trigger를 남긴다. trigger는 새 receipt/확인, resource/provider 상태 변화,
입력/업무 조건/권한/budget 변경, retry eligibility 또는 명시적 사용자 행동 등 관측 가능한 조건이다.
현재 연결된 action이 없으면 그 한계와 필요한 판단을 표시한다. heartbeat만 보내는 무기한 대기를
“곧 진행”으로 표시하지 않는다. 동일 응답의 재소비는 새 시도가 아니며 이미 거절한 처리를 반복하지 않는다.

자동 progress 갱신은 유지한다. `max_steps`, no-progress 횟수 cap, 복구 전용 숨은 반복 상한을 추가하지
않는다. 교정할 정보나 권한이 없으면 근거 있는 중단/판단 요청으로 전환한다. 명시적 token/cost·정책
예산, 사용자 취소와 실제 live writer 경합은 우회하지 않는다. Unknown effect 이력은 보존하며 현재 점유와 구분한다. operational retry/확정 실패는 semantic
Review/Fix round를 증가시키지 않지만 실제 추가 모델·프로세스 소비는 원 budget에 기록한다.

### 3.5 모델 제출과 산출물 확정

현재 경로는 `모델 작업 제출 → finalize_implementation 비모델 산출물 확정 → Flow 수락 → Prepare/Gate/독립 Review/Publish`다.

finalization은 같은 workflow의 비모델 업무다. 모델의 원 Run/응답/제출 digest와 별도 finalizer
업무/operation 및 receipt를 연결한다. 구현 reference를 모델에게 미리 요구하는 순환을 제거한다.
모델 작업이 이미 끝났으면 commit/capture 재시도만으로 모델을 다시 호출하거나 workspace를 재생성하지 않는다.
Flow 수락이 유실됐으면 원 확정 receipt를 회수하며 새 commit을 만들지 않는다.

workspace 승계는 경로 문자열 일치가 아니다. allocation 원 identity, 저장소·base/head, 실제 Git 등록,
tracked/untracked/dirty 내용과 content identity, 마지막 writer/descendant의 종료·미정산 상태를 확인한다.
모델 writer에서 finalizer로 보호를 **해제했다 다시 잡는 공백 없이** 인계한다. quiescence를 확인한
내용과 실제 capture 내용이 같은지 효과 직전에 재검증한다. 외부 writer·alias·동일 호스트 Git 공유
metadata를 고려하며 trusted-local을 OS sandbox로 가장하지 않는다.

commit intent 뒤 중단됐으면 실제 Git/receipt를 대조해 기존 operation을 정산한다. 실제 writer가 남아 있으면 점유를\n유지하고 조사한다. Gate process 종료는 Gate pass가 아니다. Reviewer는 원 작성자 private Lane과
분리되고 Implementer H를 상속하지 않는다. bounded handoff claim/unverified는 검토 입력일 뿐이며
Reviewer가 exact candidate와 authorized public source를 직접 읽어 독립 판단한다. candidate/head가
바뀌면 새 Prepare/Gate/Review가 필요하다.
non-force 게시와 실제 target ref 확인 전에는 Task나 dependent next admission을 완료시키지 않는다.

Managed lock 정산도 기존 owner action이다. exact operation/lock 소유·process와 descendant 종료·현재 scope를 확인한다. timeout이나 이름이 `git.exe`인 process가 없다는 사실만으로 lock이 stale이라고 단정해 제거하지 않는다. 외부 또는 소유 불명 lock은 보호하고 구체적인 조사/판단 경로를 남긴다.

## 4. 실패별 owner·근거·다음 행동

아래는 현재 공통 경로의 owner·근거·다음 행동이다.
읽기·복원·정산은 권한 범위 안에서 가능하고 새 효과에는 항상 §3의 current admission을 적용한다.

| 실패/경계 | 판정 owner와 보존 근거 | 다음 행동과 재평가 조건 |
| --- | --- | --- |
| Tool 인자·알 수 없는 Tool·deny | Studio 응답 처리 + Crew 권한; 원 응답/call/digest, 거절 원인과 형제의 실제 미실행 근거 | 같은 loop의 durable 교정 context → 새 응답. 저장 실패면 cursor를 넘기지 않음; 일부 완료 receipt/unknown은 그대로 보존 |
| broker 부재·상충 Tool 정의 | Studio composition; 실제 capability/정의 및 미착수 근거, Crew deny와 구별 | 구성 교정/재선택 또는 명시 중단; capability/권한 변경 때 재평가. 권한을 넓혀 denial fixture를 만들지 않음 |
| invalid Role final·업무 blocker | Crew 형식, Studio 처리, workflow 의미, Flow 수락; 원 final/coverage/binding·checkpoint·남은 일 | 같은 Agent/Lane의 교정 또는 역할 공통 stop; 새 입력/교정/정책·승인 변화로 재평가. 가짜 구현 ref·성공 없음 |
| 모델 응답 유실·stream/decode 중단 | Studio; 원 intent/응답/confirmation, worker checkpoint 또는 별도 supervisor assessment, 미확인 usage | 실제 capability와 budget이 허용한 소비 포기/새 invocation 또는 구체적 중단; late 확인은 원 lineage에만 반영 |
| unknown Tool/process/Git | Studio 물리 효과 + Flow resource/admission; 원 operation, exact process/descendant, scope·receipt/미정산 | 원 unknown 이력 보존과 owner observe/settle, 실제 live writer의 충돌 자원 보호. 확정 evidence/자원 변화 후 재평가; 무관한 조사·작업은 계속 |
| 오래된 briefing·재개 관측 | Flow/Crew/Studio 각 원본과 관측 시간; WorkRequirement/WorkSession fingerprint | 부가 관측은 stale/조회 불가를 표시하고 기존 session에서 재조회. 필수 원본 손상은 별도로 차단하며 receipt replay로 새 실행권을 만들지 않음 |
| 오래된 provider catalog | Studio의 마지막 인증 관측과 현재 grant·route·옵션·context·budget | 관측 시각만으로 unknown effect나 차단을 만들지 않음. 최신 관측을 권고하고, 마지막 유효 근거가 실제 전송 조건을 증명할 때만 사용; 부족한 window·capability는 거절 |
| Paging candidate/head/state stale | Studio의 expected state revision, Context head, generation, history/pending/effect cutoff와 loop fence | stale candidate/response는 evidence로 보존하고 폐기. 현재 기준으로 필요한 새 send만 재구성하며 committed dispatch나 완료 Tool을 재실행하지 않음 |
| high-water에서 안전한 page-out 없음 | Studio의 comparable policy, final-envelope estimate, protected group과 stable no-progress identity | `context_capacity_exceeded` park와 필요한 변경 기록. 같은 oversized request/generation 반복, pin·미결 상태 삭제 또는 임의 route 확대 금지 |
| Crew Role 경로 누락 | Crew의 실패한 revision·digest, Flow의 원 Run과 미착수 checkpoint | Role 설정을 저장한 뒤 정식 Task 실행 요청. Flow가 새 revision과 현재 scope/control을 확인해 새 Run을 열고 원 미실행 결과를 보존; 같은 설정의 반복 요청은 거절 |
| 계정 auth·catalog·quota로 현재 계정을 확보하지 못함 | Studio의 계정별 blocker와 durable 비전송 거절, Flow의 `cancelled` 결과·Task hold, 현재 Crew/Studio 관측 | 현재 허용 후보만 검사한 뒤 Task를 취소한다. 계정 관측·정산·restart는 자동 재개 권한이 아니며 정식 Task 실행 요청이 현재 조건을 다시 검사한다. 원 workspace·완료 Tool·budget·effect는 유지하고 동일 Agent·계약·권한에서 Route만 바뀐 Crew 자료만 좁게 허용한다 |
| 결정적 단계의 미착수 오류 | Bridge가 확인한 원 operation 부재와 Flow의 settled 결과 | Gate는 기존 owner no-start continuation으로 새 Prepare/Gate를 요청한다. 다른 단계의 원인·입력 결함은 공통 Investigation에 연결하며 효과 성공이나 임의 재실행을 만들지 않는다 |
| Studio의 미분류 실행 오류 | Studio의 실패 단계, 안전한 오류 범주, 원 Loop·budget·effect 원본 | 동일 관측을 무한 availability wait로 되풀이하지 않고 terminal 조사 결과를 Flow의 공통 Investigation에 연결한다. 미정산 usage/Tool 이력을 보존하고 실제 live writer의 점유와 누적 budget을 유지한다 |
| commit/capture/Flow 수락 유실 | Studio 제출·workspace·Git intent/receipt, Flow acceptance receipt | 원 제출에서 비모델 확정만 재개; 실제 commit/ref/내용 대조 후 정산, unknown이면 보호·조사. 모델 작업을 반복하지 않음 |
| 진행 중 missing prerequisite | Flow source intent/고정 input·accepted C, Studio B의 일부 작업/정산, Maestro 방향 | 공통 workflow가 같은 Task 안의 C 업무와 source-linked B 후속 업무·조건을 검증·등록; C 수락 뒤 보존한 B 작업을 계속. stale/위임 밖이면 새 판단 |
| integration conflict·head 변화 | Studio conflict/ancestry/candidate, Flow source/revision·수락, Maestro 방향 | 공통 분석/수정/확정/새 Prepare·Gate·독립 Review; 게시 직전 head 재검증, 원 unknown publish 이력은 보존하고 실제 writer 종료와 현재 ref를 확인 |
| 복구 실행 자체의 crash/중단 | 각 owner의 원 incident-command/Run/checkpoint/effect·budget; 별도 recovery lifecycle 사본 없음 | Watchdog process 복원 후 같은 scheduler 재개/조사. 원 업무 성공에 조사 실행을 종속시키지 않음; 중복 command로 두 복구를 만들지 않음 |

## 5. 보존 실행과 검증

### 5.1 지원 baseline과 원본 소유권

지원 baseline은 검토된 source tree의 정식 owner command가 만든 실행이다. 원 실행의
binary/tree·config·권한·provider profile과 필요한 원본을 검증 근거에 고정한다. 임의의 과거 개발 DB를
자동 변환하거나 실행 호환하지 않는다. 현재 사용자 실행에 대응하는지 확인하기 전에 DB를 재생성하거나
복사본을 자동 기동하지 않는다. 복사본의 실제 원격 재dispatch는 금지하고 승인된 시험 환경에서 검증한다.

| 원본 | 보존과 현재 owner 투영 |
| --- | --- |
| Flow Goal/Task/Task Graph/WorkflowRun/WorkUnit/execution, 고정 input/Artifact, command/accepted result/claim/예약 | ID·원 revision·bytes/digest·lineage를 유지. 새 current claim/후속 업무/continuation은 기존 owner command로 append하고 과거 수락·원 입력을 rewrite하지 않음 |
| Studio manifest/Crew snapshot, Lane/journal/context/progress/loop | 원 Agent/Role/권한·cursor 근거와 content refs 보존. same-Run은 원 manifest 복원; 새 continuation도 같은 WorkSession 경로로 원 업무를 연결 |
| HTTP intent/response/confirmation, Tool/process/Git intent/receipt | 원 dispatch/call/operation/reservation identity와 bytes/digest 보존. 누락≠미실행, 확인은 append-only. 새 실행의 cursor/권한과 늦은 정산을 분리 |
| workspace allocation·실제 내용·Git object/ref | 원 allocation/base/등록·tracked/untracked/dirty 내용과 보호 범위 보존. path만 같다고 채택하지 않음. 이미 만들어진 commit/candidate object도 GC 뒤 참조 가능해야 함 |
| usage·retry charge·누적 budget, 미정산 효과 | 원 source budget과 현재 누적 계정 연결 유지. unknown을 0 또는 settled로 바꾸지 않음. local slot 해제와 effect 보호를 분리 |
| Maestro source/분석/봉인 command/incident와 Flow 적용 receipt | 원 source와 accepted proposal/적용 identity 보존. 현재 workflow continuation이 이를 명시 참조; 오래된 단계 runner를 선택해 다시 실행하지 않음 |

### 현재 저장 활성화와 원 source 연결

변경된 구조의 구형 DB를 current active store로 그대로 열지 않는다. 현재 schema의 저장소를 별도로
초기화하고 명시적으로 선택한다. CREATE TABLE IF NOT EXISTS만으로 구형 Session purpose UNIQUE나
내부 Node FK를 제거했다고 간주하지 않는다. 원 DB·native manifest·raw source bytes·digest·path
identity는 보존하며 자동 ALTER·row 변환·복사·삭제·보정·실행 이력 초기화를 하지 않는다.
현재 schema의 기존 DB에는 독립 신규 table/index/trigger를 해당 owner가 멱등 초기화할 수 있다.

정식 Local API의 신뢰된 설정 `PreservedSources`는 source ID와 원 DB의 절대 경로를 연결한다.
`/api/storage/source/activate`는 그 ID·현재 Task/WorkflowRun·명령과 원 workflow/account/workspace
identity를 받아 Flow 보호→Studio 봉인·회계→Flow 연결 receipt를 확정한다. HTTP 입력에는 경로와
writer 종료 증명을 받지 않는다. `/api/storage/source/query`는 저장된 보호·연결·한계만 읽으며
원 DB를 열거나 복원·실행하지 않는다. 연결 뒤에도 정식 명시적 Start가 필요하다.
연결 명령은 원 경로를 읽기 전에 현재 Task/WorkflowRun/AccountingContext의 요청 의도를 Flow에
기록한다. 부분 연결·원 파일 조회 실패에서는 그 문맥의 신규 claim과 현재 효과를 보류하며,
독립 문맥·Task는 자신의 조건과 자원 검사를 통해 계속 진행한다.
`/api/storage/source/reconcile`은 같은 source ID·새 관측 명령으로 원 native confirmation과
usage를 정산한다. 성공한 활성화·정산 명령의 replay는 원 경로·lock이 없어도 저장된 receipt를
먼저 반환한다. 새 관측만 원 writer 종료와 native 근거를 다시 인증하며 현재 Session이나 업무를
실행·재선택하지 않는다.

원 lifecycle row를 새 admission/parser로 읽어 실행하지 않는다. Source owner가 원 위치·IDs·
bytes/digests·native reservation·writer/descendant 종료·최신 workspace/index·held resource와
account별 known/unknown contribution을 확인해 봉인한다. 현재 Flow는 exact 충돌 자원 보호를,
Studio는 같은 원 accounting source 연결을 설치한다. 같은 source identity와 command payload replay는
기존 receipt를 반환하고 다른 payload는 거부한다. 부분 연결은 admission 완료가 아니다.
원 계정 승계는 연결 receipt의 `AccountingContext`에 속한 현재 업무에만 적용한다. 구현·일반
fix·새 관점은 같은 ContextKey에서 그 누적 계정을 잇고, 독립 리뷰·다른 sibling은 별도 계정을
사용한다. 원 account contribution은 Workflow 합계에 한 번만 포함한다. 현재 명세에서 단일
대상을 인증할 수 없으면 명시적으로 ContextKey를 선택하며 임의 업무의 계정을 공유하지 않는다.

WAL이 남은 SQLite 원본은 읽기 전용 연결도 SHM reader marker를 변경할 수 있다. 원 writer 종료
guard 아래 DB/WAL/SHM raw bytes를 현재 owner의 private scratch에 일시 복사하고 양쪽 fingerprint를
대조한 뒤 그 snapshot에서 committed WAL까지 읽는다. 원 path·digest는 계속 원본 identity이며
snapshot은 조회 뒤 정리한다. 현재 active table에 원 lifecycle row를 변환·복사하지 않는다.

원 writer 종료·필수 원문·자원 보호·회계 연결을 증명하지 못하면 해당 충돌 자원의 새 효과를
보류하고 한계·다음 owner/action을 표시한다. 무관한 sibling에는 전역 barrier를 만들지 않는다.
신규 table이 비어 있는 사실 자체는 startup 거부나 원 effect 소멸 근거가 아니다. 기존 DB·
native receipt를 원 위치에서 관측·정산하는 reader는 활성 구형 scheduler나 parser fallback이 아니다.

연결 가능한 같은 WorkflowRun·업무·Session은 current owner command가 인증한다. 연결할 수
없는 진행은 원 source와 사유를 남기고 명시적 Start의 fresh 경로로 이어받은 코드/checkpoint·
누적 회계·effect 보호를 연결한다. Storage 선택·봉인·조회·Session 준비는 Start/admission을 대신하지 않는다.
현재 workspace의 fresh 할당은 봉인된 원 HEAD를 사용하고 native Git receipt와 현재 실행권으로
원 tracked/untracked/dirty 파일과 staged index를 복원한다. 원 allocation·Session·loop를 새 row로
복사하지 않으며 복원 receipt replay는 이후 현재 작업을 덮어쓰지 않는다.
Late confirmation·usage는 원 operation/account contribution/hold만 정산한다. 현재 Session 선택·
head·prepared 요청은 바꾸지 않으며 unknown을 0이나 settled로 보정하지 않는다.

기존 의무의 exact 원 효과가 완료됐으면 현재 source·후보·결과 조건을 인증한 Flow reconciliation으로
accept-only 완료를 수락할 수 있다. Stop을 해제하거나 외부 효과를 다시 dispatch하지 않는다.
교체된 미수락 제출은 원 evidence로 보존하고 현재 업무 사용에는 별도 현재 owner 수락을 요구한다.
동일 accepted identity/digest replay는 원 receipt를 반환하며 새 checkpoint·Artifact·차감을 만들지 않는다.

### 5.2 지원 실행 종류와 관측 가능한 통과 조건

| 기준 실행 | 반드시 관측할 결과 |
| --- | --- |
| B0: Flow claim은 있고 Studio admission은 아직 없거나 workspace allocation 도중 | 실제 admission 부재와 손상을 구별. 기존 allocation intent/등록/보호를 확인하고 최초 admission 또는 owner 정산으로 진행; 새 workspace로 우회하지 않음 |
| B1: 원 executor의 capacity 대기와 종료 뒤 새 ID의 복구, 완료된 호출/Tool과 checkpoint 뒤 미완료 업무 | 원 source를 검증하고 새 시도에서 미완료 업무를 진행. 이전 executor cursor write 거부, 완료 Tool의 effect count 불변 |
| B2: malformed/preflight 거절 또는 일부 call receipt 이후 crash | 원 응답·이미 실행된 receipt/unknown 보존, 거절/context/cursor를 한 번 연결. owner 미실행 근거 없는 call을 재dispatch하지 않음 |
| B3: worker 미완결 model attempt 및 별도 supervisor assessment, 늦은 usage 확인 | 각각 자기 checkpoint에서 허용된 재개/명시 중단. 새 invocation만 새 예약; 원 unknown usage·누적 charge 유지, late 확인으로 이중 차감/후속 cursor 변경 없음 |
| B4: 모델 제출 완료, commit/capture 미착수·intent만·commit 후 receipt 전·capture 후 Flow 수락 전 | 원 제출에서 확정만 이어감. 원 model dispatch count 불변; 기존 commit/capture 회수 또는 unknown 보호·조사, Flow 수락 중복 없음 |
| B5: Tool/process/Git/descendant 미정산, 독립 Task도 존재 | 동일 자원은 보호하면서 비충돌 작업/허용 조사 진행. owner 확인 뒤 정산·재평가; cancel·Job accounting만으로 물리 점유 해제 없음 |
| B6: B 차단/분석 중/accepted 설계 봉인/업무 등록 후 응답 유실/C 수행/B 재개 | accepted C/적용 receipt 중복 없음. 원 B 일부 작업·input·Agent/Role/Lane/workspace/budget 유지, C input만 추가해 남은 B 수행 |
| B7: conflict 분석/수정/검토 후보/target head 변화/게시 intent 뒤 불명확 | source/ancestry/후보/Review/Gate binding 보존; 새 head 재검증, unknown 게시 정산, non-force exact ref 뒤만 완료. 무관 Task 진행 |
| B8: 일반 조사·복구 업무가 다시 중단되거나 Bridge와 함께 종료 | 같은 incident/command lineage의 기존 scheduler 실행으로 재개/재조사, 원 업무 성공 대기 cycle과 중복 recovery 없음, 원 예산 승계 |

각 행의 여러 중단 위치를 따로 시험한다. “보존 파일이 있다”, “오류 없이 열렸다” 또는 “영원히 parked”만으로
통과하지 않는다. 지원 baseline은 **남은 작업 재개 또는 근거 있는 조사·보호·구체적 다음 행동**으로
이어져야 한다. 원본 손상·권한/필수 config 상실·지원하지 않는 과거 저장 형식은 해당 owner가 원본을
그대로 두고 정확한 제한·필요 조치를 표시한다. 실제 live writer의 자원 점유는 유지한다. 이를 지원 baseline의
성공으로 계산하거나 fallback 실행으로 숨기지 않는다.

### 5.3 기준 실행 검증 순서

1. owner command로 만든 기준 실행의 원 ID·digest·effect count·budget·workspace 내용·target ref와
   실행 binary/tree·권한·provider profile을 고정한다.
2. 정확한 process/descendant와 미정산 외부 효과를 확인하고, 신규 admission을 현재 owner 제어로
   멈춘다. 권한 종료를 quiescence로 취급하지 않으며 실제 writer의 점유를 유지한다.
3. 재기동 뒤 owner reader로 원본과 현재 projection을 조회한다. source identity와 기존 receipt를
   검증한 현재 owner command로만 continuation을 연결하고, 새 효과 직전에 scope·권한·budget·resource를
   다시 확인한다. 완료된 Tool/Git 효과는 반복하지 않는다.
4. §5.2의 경계 앞뒤에 실제 process 종료, 중복 command, 늦은 receipt와 권한 변화를 넣어 원본과
   후속 결과를 비교한다. 연결할 근거가 부족하면 원본·보호를 유지하고 이유와 다음 행동을 기록한다.

## 6. 검증·리뷰·통합 기준

성공 구현 제출에는 모든 tracked/nonignored 변경의 `submitted_paths`를 명시한다. 누락된 새
source, 신뢰할 수 없는 경로·index 상태, 누락/변경된 ignored inventory acknowledgment는
모델 terminal 이전 `submission_processing`으로 durable 교정하고 다음 요청에서 이어간다.
교정은 ignored inventory의 bounded count와 opaque digest만 제공한다. ignored 원 경로·bytes는
public DTO·교정·로그·Artifact에 복제하지 않으며 모델은 normal private Git inspection으로
필요한 source가 빠지지 않았는지 확인한다. 필요한 ignored source는 현재 workspace ignore/source
규칙을 고쳐 제출한다. forced staging, 분류기나 새 실행 경로를 만들지 않는다.

Seal은 Git effect 예약 전에 같은 scope를 재검증한다. Finalizer는 기존 durable owner intent를
먼저 보존하고 source를 재검증한 뒤 Git commit/capture를 시작한다. 변경된 sealed input의 복구는
원 intent와 owner 정산 경로를 유지한다. Seal의 scope/source
검증 실패는 `ErrSubmissionNotStarted`로 구별하고 실제 Git/preservation child가 미확정인
실패는 원 receipt의 unknown 이력을 보존하고 실제 writer 종료 전 점유를 유지한다. 원 sealed receipt와 preservation intent 모두
없다는 owner 근거를 확인한 suspended operation만 Flow `NotStarted` 정산을 요청한다. 이는
성공 제출이나 Task 완료를 만들지 않는다. 새 제출 실패의 settled "submission_not_started"
이유는 Flow의 현재 authority 재검증을 거친 정식 continuation에 연결된다. 그 뒤 새 모델 요청은
현재 제출 계약으로 교정하며 원 terminal output을 변환하거나 자동 acknowledgment를 붙이지 않는다.

Studio는 기존 validator/schema 옆의 작은 순수 descriptor를 현재 제출 계약의 공통 정의로 두고,
신규·일반 재개·제출 복구의 Implementer/Fixer 새 호출에는 protected worker context로,
감독에는 평가 대상 작업의 evidence로 제공한다. `roleSubmissionSchema`는 허용 필드 목록이며
필수 목록으로 복제하지 않는다. 전체 parser나 Role schema를 복제하지 않고 실제 공유 정의만 재사용한다.
`implementation_result`/`revised_artifact`의 제출 의무와 감독 호출 자체의 `token_assessment` 출력·
Tool 없음은 별개다. stop과 다른 Role의 scope 금지를 유지하며 일반 Reviewer에 구현 제출 의무를 추가하지 않는다.

현재 계약은 optional recovery marker나 worker ContextView 없이도 공급한다. worker의 frozen Role과
retained task base를 보존하며 contextless 재개와 owner paging 뒤에도 이 안내를 유지한다. 감독의
평가 대상 계약은 frozen `Admission.Crew`에서 선택한다. 현재 계약, 현재 workspace owner 교정,
과거 복구 근거는 각각 별도 책임이다. `SubmissionIssue`·`SubmissionProcessingResult`와
`excludedInventoryCorrection`을 재사용하며 감독별 inventory scan을 만들지 않는다.
이미 저장된 provider/assessment prepared·dispatch 요청의 bytes·identity 및 Crew snapshot은
그대로 replay한다. 최신 계약은 새 관측과 새 요청에만 적용하며 과거 요청을 재합성하지 않는다.
제출 복구 provenance는 admission metadata이며 `source.read` input handle을 새로 만들지 않는다.

과거 `effect_unknown` 결과와 제출 미착수 증거는 원 실행에 보존한다. 새 Start는
checkpoint에서 전체 Workflow를 새 identity로 시작하며, 이전 TaskCompletion path를 선택하거나
원 WorkUnit·Session·workspace·budget을 이어받지 않는다. 원 operation과 observed call,
게시 intent의 미확정 이력은 해당 owner가 보존하며 새 Start로 성공 처리하거나 초기화하지 않는다. 물리 점유 종료와 retired queue release는 원 intent 성공 판정과 별개다.

같은 Start 안에서 Maestro는 현재 source와 owner observation을 검증하여 정상 continuation 또는
미완료 구간의 fresh 교체를 자동으로 요청할 수 있다. Flow는 수락된 Start의 Workflow 소속,
현재 scope·hold·source/result를 확인하고, Studio/Crew는 기존 누적 예산·미정산 효과·현재 권한을
검증한다. fresh workspace도 원 계정과 retry 사용량을 유지하며 allowance를 새로 발급하지 않는다.
이 경로는 public Start를 호출하지 않고, Stop 뒤 자동 재시작이나 이전 Workflow의 부활을 허용하지
않는다. 사용자의 명시적 새 Start만 선택 checkpoint에서 전체 체인과 새 allowance를 시작한다.
조사 소진 자체를 새 사용자 판단 대기의 조건으로 삼지 않으며, 실제 owner 거절은 해당 근거를
유지한다. 미수신 응답은 봉인된 명령·receipt identity로 회수한다.

감독의 기존 `tokenObservationTx` 공통 Work 계산은 optional proof와 독립적으로 현재 descriptor의
전체 `Procedure` 의미를 포함한다. cheap·detailed 관측과 grant 직전 검사는 같은 계산을 사용하며,
Procedure 의미가 바뀌면 Work도 바뀐다. 필드명만 hash하고 실제 규칙을 별도 중복 prose에 두거나
새 manager·registry·ledger·계산기를 만들지 않는다. 이 evidence는 감독 조언이나 예산 승인을
대신하지 않으며 기존 unknown effect·정상 중단·numeric admission 보호를 유지한다.

worker 교정 전에 frozen checkpoint를 관측한 supervisor가 `recovery_required`로 중단해 정식 retry를
소진해도 기존 scope가 추가 실행권을 만들지는 않는다. 다음 명시적 Start는 선택 checkpoint에서
새 WorkflowRun을 시작하며 이전 Session·accounting을 복구하지 않는다. 원 TokenAssessment·
AgentRun·invocation journal과 미정산 효과는 그대로 보존한다. 같은 Start 내부의 정상 loop·retry·
ResumeParked·Fix는 기존 누적 계정과 owner 근거, Maximum·numeric admission 검사를 유지한다.
step·cursor·supervisor position 또는 output 부재만으로 미dispatch나 정산 완료를 추정하지 않는다.

봉인된 tree와 scope digest/count, ignored 경로·종류 inventory digest/count가 commit/capture의
동일 identity에 연결된다. inventory digest는 ignored 경로·종류 집합, selection digest는 제출 경로,
sealed tree는 제출 내용을 묶는다. Run이 달라도 같은 inventory 집합이면 동일 digest가 정상이며
Run nonce나 excluded content hash를 추가하지 않는다. acknowledgment는 의미적 완전성을 보장하지
않는다. 같은 count의 경로·종류 변경은 거절하고 제외 파일 내용만 바뀌면 inventory hash는 유지한다.
선택 내용 변경은 sealed tree 검증으로 처리한다. inventory `Lstat` 관측은 `NotExist`만 absent로
취급하며 권한·I/O 실패는 민감한 경로·OS 원문 없는 오류로 반환해 acknowledgment와 seal을 막는다.

Finalizer는 기존 staged index나 workspace 전체를 채택하지 않고 owner Git receipt 아래 봉인된
`ProspectiveTree`를 stage하며 read-tree/write-tree 동일성 검증을 유지한다. 같은 이름의 scope
validator 호출 자체를 요구하지 않는다. Checkpoint는 성공 scope를 요구하지 않고 normal nonignored
작업을 보존하며 ignored 원 자료를 유지한다. Candidate/Gate의 strict clean checkout과 exact retained
parent/tree/object 검증에는 source ignored 예외를 적용하지 않는다.

구현·설계 변경의 검증은 다음 evidence를 구분한다. 해당 변경의 영향에 맞는 focused 범위를 쓰며
전체 suite나 실계정 사용을 무조건 실행 의무로 추가하지 않는다.

| 검증 층 | 증명하는 것 / 증명하지 않는 것 |
| --- | --- |
| 문서·source 대조 및 정적 점검 | 계약/경계/링크·diff 범위. 실행 성공·crash safety는 증명하지 않음 |
| focused owner/transaction/fixture 회귀 | 지정 입력·중단 경계에서의 deterministic 결과와 보존. 실제 process death 또는 live provider 판단을 자동 증명하지 않음 |
| 정식 최소 제품 경로 + production adapter wire fixture | Bridge→Flow/Crew/Studio 및 필요한 Maestro/UI·실제 Git 연결. scripted 모델의 판단과 합성 confirmation은 live provider가 제공한 사실이 아님 |
| 실제 process fault/reopen | 정확한 process kill/종료·재기동에서 효과 횟수·digest·budget·source·현재 ref/다음 행동 보존. 운영 복사본을 무단 외부 재dispatch하지 않음 |
| 별도 승인된 live 검증 | 실제 provider/account/profile에서 관측한 범위만 보고. 미지원 확인 capability나 미계량 사용량을 합성하지 않음 |

검증 기록에는 명령, base/head 또는 binary/tree, fixture/config·fault 지점, 실행 여부, 실제 결과와
한계를 남긴다. 미실행·환경 실패·제품 실패를 구별한다. test fixture를 production 대체 runner로 만들지 않는다.
구조 gate는 [AGENTS](../AGENTS.md)와 [구조 정책](code-structure-policy.md)의 fresh build 명령으로
실행하고 stdout JSON·stderr·exit를 보존한다. build 실패 후 이전 binary를 사용하지 않는다.

설계 변경은 행정 기록 예외가 아니다. 독립 Reviewer pass, fresh 구조 gate, reviewed tree identity,
non-force integration과 target ref 확인이라는 현재 통합 기준을 유지한다. 필요한 evidence가 없으면
해당 PR을 미충족 상태로 남긴다. 작업 상태와 검증·통합 근거는 연결된 이슈와 PR에 기록한다.
