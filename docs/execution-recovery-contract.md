# 단일 실행·복구 계약과 단계별 전환

> 설계 정본 — [#343](https://github.com/almightie0214/igor-theora/issues/343).
> 이 문서는 목표 책임·전환·검증 기준이다. 문서 통합은 후속 production 구현, 실행 검증,
> 운영 acceptance 또는 다음 이슈 착수를 뜻하지 않는다. 현재 동작과 적용 시점은 아래에서 구분한다.

## 1. 정본의 범위와 읽는 위치

**한 lifecycle에는 한 writer, 한 workflow에는 한 정의·해석 owner를 둔다.**
이 문서는 subsystem 사이 실행·복구의 공통 의미와 전환 기준만 정의한다. 별도 subsystem,
RecoveryManager, runner, scheduler, checkpoint store, 범용 DSL 또는 내부 버전 호환 계약이 아니다.
구체적 타입·table·API는 실제 소비자를 전환하는 PR에서만 정하고, 쓰이지 않는 틀을 먼저 추가하지 않는다.

| 계약 | 정본과 이 문서의 경계 |
| --- | --- |
| process 배치와 상위 subsystem 책임 | [architecture](architecture.md). Flow/Crew/Studio는 Bridge process 안, Maestro는 밖이라는 배치를 유지한다. |
| kernel의 Graph/claim/수락, integration 안전 | [graph-execution](graph-execution.md). 이 문서 §2–3은 workflow와 kernel의 책임, §6은 단계 전환을 정한다. Graph history revision/CAS를 내부 V1/V2 실행 계약으로 해석하지 않는다. |
| Crew 권한, Studio 실행, Reviewer 격리 | [agents-and-runtime](agents-and-runtime.md). 권한 원본과 실제 capability, admission과 실행 evidence의 구분을 유지한다. |
| 기존 same-Run 재개·호출 확인·late settlement | [execution-resume](execution-resume.md). 이 문서의 효과 분리·중단 계약은 그 기존 owner 경로를 확장하며 새 replay engine을 만들지 않는다. |
| 배정·WorkRequirement·WorkSession·workspace 승계 | [work-session](work-session.md). briefing은 이 원본·projection을 연결하며 복제하지 않는다. |
| Watchdog와 Conductor의 의미적 복구 권한 | [maestro](maestro.md). 일반 실행 연결과 prerequisite/conflict의 지휘 전환 시점은 이 문서 §6이다. |
| Role의 현재 자연어/출력 계약 | [Implementer](../roles/implementer/agent.md), [Fixer](../roles/fixer/agent.md), [Reviewer](../roles/reviewer/agent.md), [Conductor](../roles/maestro-conductor/agent.md). 공통 제출/중단은 [Studio 제출 처리](../internal/studio/submission_processing.go)와 Flow stop projection에 연결한다. 구현 reference는 모델 제출 뒤 `finalize_implementation`이 발급하며, 일반 Conductor는 Investigation source와 고정 입력을 기존 loop에서 조사한다. |
| 비용·감독·progress | [agent-run-budget](agent-run-budget.md). [Budget Conductor](../roles/budget-conductor/agent.md)의 독립 assessment와 worker checkpoint를 혼동하지 않는다. 같은 budget 원본을 승계한다. |
| domain별 보존할 acceptance | [prerequisite](flow-prerequisite-recovery.md), [conflict](flow-conflict-repair.md), [publish](integration-publish.md), [reservation settlement](integration-reservation-settlement.md). domain 제약을 없애는 것이 아니라 절차 정의의 owner를 옮긴다. |

기존 문서의 B1–B6/M2–M3 설명은 당시 단계와 아직 전환하지 않은 소비자의 동작을 설명한다.
“restart면 반드시 새 Run”, “미완결 모델이면 항상 원격 종료까지 모든 진행 금지”, “prerequisite는
전부 미래 기능”이라는 일반화는 현재 재개/호출 확인 및 같은 Task prerequisite 계약에 적용하지 않는다.
§6의 해당 PR 전까지 현재 소비자를 유지하고, 그 PR에서 충돌하는 설명과 대체 코드를 같이 제거한다.
이 문서에 정의한 같은 계약을 domain 문서에 다시 복제하지 않고 링크한다.

## 2. 책임과 한 번의 실행 경로

| 경계 | 유일한 책임 | 하지 않는 일 |
| --- | --- | --- |
| Flow kernel | Goal/Task/Graph/NodeRun lifecycle, claim/epoch, scheduler, 자원 예약, 현재 입력·권한·revision 검증, 결과 수락, 검증된 Graph mutation과 command receipt | provider wire 해석, model/Tool/Git 실행, workflow별 단계 이름으로 다음 업무 결정 |
| Flow 안의 workflow 정의·해석 | 업무 단계·입출력·완료 조건·outcome 의미와 다음 Graph 변경안을 한 번 계산 | 별도 writer/store/scheduler, Bridge나 Maestro에 단계 해석 재위임 |
| Crew | Agent/Role/Skill/Tool 권한 및 형식 계약, 현재 허용 상한과 grant/deny | model 주장이나 Maestro 요청을 새 권한으로 승인, Flow lifecycle 쓰기 |
| Studio | 단일 model/Tool loop, 응답 처리·context/checkpoint, workspace/process/Git 효과·usage 원본과 provenance | Task 성공·다음 Graph 경로 수락, provider 종료·usage를 추측해 확정 |
| Maestro | 별도 process의 Watchdog, 정상 진행 불가의 의미적 조사·복구 방향과 정책 내 명령 | 정상 매 Run 승인, 직접 model/Tool 실행, Flow SQL 쓰기, Reviewer pass 발급 |
| Bridge/UI | 인증·transport·composition·owner 결과 투영 | 업무 단계 진행, 효과 정산 성공 추정, 독자적 실행 적격성·재개 허가 |

정상 실행은 `Flow 업무/claim → Crew 권한 → Studio 실행/근거 → workflow 해석 → Flow 수락`이다.
workflow는 순수한 변경안을 만들고 kernel은 현재 source/result/revision·고정 input·scope·권한·budget·
resource를 검증한다. accepted result, Graph 확장, completion projection, event와 receipt는 기존
Flow transaction으로 원자적으로 수락한다. model/Tool/Git 효과는 그 transaction 밖에서 수행한다.

정상 교정·retry로 진행할 수 없으면 owner 근거를 보존해 Maestro에 전달한다. Conductor도 Crew의
역할로 같은 Flow scheduler와 Studio loop를 사용한다. 복구 결과는 원 작업과 현재 조건에 대조해
수락한 뒤 재개·계획 수정·명시적 중단으로 연결한다. 복구 실행의 장애도 같은 경로의 입력이다.
Bridge가 죽었으면 기존 Watchdog가 정확한 process identity로 process를 먼저 복원한다.
process 재기동은 의미적 해결이나 Tool 종료의 증명이 아니다.

복구 source와 실행의 **원인 연결**은 source Task의 성공 dependency가 아니다. 막힌 업무가
성공해야 조사할 수 있는 순환을 만들지 않는다. 조사도 같은 capacity·권한·예산을 사용한다.
실제 unknown 자원을 우회하지 않되 무관한 읽기·조사·정산·독립 작업까지 전역 차단하지 않는다.

## 3. 공통 의미 계약

### 3.1 원본, checkpoint와 briefing

Flow의 목표·완료 조건·exact input·accepted Artifact·claim/Graph/remaining work, Crew의
Agent/Role/권한 snapshot, Studio의 context·cursor·응답/Tool receipt·workspace·계량과 Maestro의
incident/command를 각 owner에 한 번 보존한다. model이 주장한 완료와 owner가 검증한 완료를 분리한다.

briefing은 원본 reference·digest·관측 시점과 필요한 제한된 내용을 조합한다. 서로 다른 owner의
관측을 원자적 snapshot인 것처럼 표시하지 않는다. 참조만 주고 필수 내용을 실제 읽을 수 없게
하지 않으며 Tool 없는 Conductor/Reviewer에도 승인된 입력으로 필요한 근거를 제공한다.
원문 접근·redaction·private Lane 격리는 그대로 유지한다. snapshot을 읽었다는 사실은 실행권이 아니다.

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
| 지금 새 효과를 시작할 수 있는가 | 현재 Flow claim/epoch·scope·resource·budget 및 Crew/Studio 실제 사용 권한. 과거 admission이나 receipt replay는 대체물이 아니다. |

**receipt 부재는 미실행 증거가 아니며, settled는 성공 또는 retry 허가가 아니다.**
원 receipt/usage의 늦은 확인은 원 invocation·reservation·effect identity에 정산한다. 후속 Run의
cursor·terminal 결과·자원 해제를 과거 실행자가 쓰지 못한다. 같은 근거의 재전송은 이중 차감하지 않는다.
restart·route 변경·new Run·recovery는 누적 소비나 미정산 효과를 초기화하지 않는다.

미완결 model-only 시도의 소비 포기는 원격 종료 확인이 아니다. 마지막 durable worker checkpoint,
실제 provider capability와 남은 예산으로 판단하고, token supervisor는 자기 frozen assessment를
기준으로 판단한다. 새 invocation은 새 예약과 현재 admission을 필요로 한다. provider 내부 mutation
가능성, 실제 unknown Tool/process/Git에는 model-only 포기 규칙을 적용하지 않는다.
로컬 점유 해제, 원격 상태의 불확실성, usage 보완과 충돌 자원 보호는 각각 남긴다.

### 3.4 command, 중단과 재평가

새 owner command는 stable identity, payload digest, source checkpoint/receipt, expected revision,
대상 scope와 현재 권한·budget·resource 전제에 결합한다. 동일 ID/동일 payload의 replay는 원 receipt를
반환하고 동일 ID/다른 payload는 충돌이다. 기존 receipt 조회와 **새 효과**의 현재 전제 검사를 분리한다.
기존 wait receipt를 다시 읽는 것은 새로운 admission이 아니다. 재평가한 입력으로 새 command를
요청하고, 현재 claim 인증·CAS·실제 효과 직전 검사를 다시 거친다. DB 멱등성은 외부 exactly-once가 아니다.

중단에는 reason, 실제 실패 단계, 정제된 원 오류와 원본 reference, 미완료 업무, 효과/자원 범위,
다음 owner·가능한 action 및 재평가 trigger를 남긴다. trigger는 새 receipt/확인, resource/capacity 변화,
입력/Graph/권한/budget 변경, retry eligibility 또는 명시적 사용자 행동 등 관측 가능한 조건이다.
현재 연결된 action이 없으면 그 한계와 필요한 판단을 표시한다. heartbeat만 보내는 무기한 대기를
“곧 진행”으로 표시하지 않는다. 동일 응답의 재소비는 새 시도가 아니며 이미 거절한 처리를 반복하지 않는다.

자동 progress 갱신은 유지한다. `max_steps`, no-progress 횟수 cap, 복구 전용 숨은 반복 상한을 추가하지
않는다. 교정할 정보나 권한이 없으면 근거 있는 중단/판단 요청으로 전환한다. 명시적 token/cost·정책
예산, 사용자 취소와 실제 unknown effect는 우회하지 않는다. operational retry/확정 실패는 semantic
Review/Fix round를 증가시키지 않지만 실제 추가 모델·프로세스 소비는 원 budget에 기록한다.

### 3.5 모델 제출과 산출물 확정

현재 경로는 `모델 작업 제출 → finalize_implementation 비모델 산출물 확정 → Flow 수락 → Prepare/Gate/독립 Review/Publish`다.

finalization은 같은 workflow의 비모델 업무다. 모델의 원 Run/응답/제출 digest와 별도 finalizer
Node/operation 및 receipt를 연결한다. 구현 reference를 모델에게 미리 요구하는 순환을 제거한다.
모델 작업이 이미 끝났으면 commit/capture 재시도만으로 모델을 다시 호출하거나 workspace를 재생성하지 않는다.
Flow 수락이 유실됐으면 원 확정 receipt를 회수하며 새 commit을 만들지 않는다.

workspace 승계는 경로 문자열 일치가 아니다. allocation 원 identity, 저장소·base/head, 실제 Git 등록,
tracked/untracked/dirty 내용과 content identity, 마지막 writer/descendant의 종료·미정산 상태를 확인한다.
모델 writer에서 finalizer로 보호를 **해제했다 다시 잡는 공백 없이** 인계한다. quiescence를 확인한
내용과 실제 capture 내용이 같은지 효과 직전에 재검증한다. 외부 writer·alias·동일 호스트 Git 공유
metadata를 고려하며 trusted-local을 OS sandbox로 가장하지 않는다.

commit intent 뒤 중단됐으면 실제 Git/receipt를 대조해 기존 operation을 정산한다. unknown이면 보호를
유지하고 조사한다. Gate process 종료는 Gate pass가 아니다. Reviewer는 원 작성자 private Lane과
분리되고 exact candidate·head·gate binding만 검토한다. head가 바뀌면 새 Prepare/Gate/Review가 필요하다.
non-force 게시와 실제 target ref 확인 전에는 Task나 dependent next admission을 완료시키지 않는다.

#354에서 연결할 managed lock 정산도 기존 owner action이다. exact operation/lock 소유·process와 descendant 종료·현재 scope를 확인한다. timeout이나 이름이 `git.exe`인 process가 없다는 사실만으로 lock이 stale이라고 단정해 제거하지 않는다. 외부 또는 소유 불명 lock은 보호하고 구체적인 조사/판단 경로를 남긴다.

## 4. 실패별 owner·근거·다음 행동

아래는 목표 공통 경로의 acceptance다. 현재 없는 연결은 §6의 담당 PR에서만 설치한다.
읽기·복원·정산은 권한 범위 안에서 가능하고 새 효과에는 항상 §3의 current admission을 적용한다.

| 실패/경계 | 판정 owner와 보존 근거 | 다음 행동과 재평가 조건 | 첫 담당 |
| --- | --- | --- | --- |
| Tool 인자·알 수 없는 Tool·deny | Studio 응답 처리 + Crew 권한; 원 응답/call/digest, 거절 원인과 형제의 실제 미실행 근거 | 같은 loop의 durable 교정 context → 새 응답. 저장 실패면 cursor를 넘기지 않음; 일부 완료 receipt/unknown은 그대로 보존 | #344 |
| broker 부재·상충 Tool 정의 | Studio composition; 실제 capability/정의 및 미착수 근거, Crew deny와 구별 | 구성 교정/재선택 또는 명시 중단; capability/권한 변경 때 재평가. 권한을 넓혀 denial fixture를 만들지 않음 | #344 |
| invalid Role final·업무 blocker | Crew 형식, Studio 처리, workflow 의미, Flow 수락; 원 final/coverage/binding·checkpoint·남은 일 | 같은 Agent/Lane의 교정 또는 역할 공통 stop; 새 입력/교정/정책·승인 변화로 재평가. 가짜 구현 ref·성공 없음 | #345 |
| 모델 응답 유실·stream/decode 중단 | Studio; 원 intent/응답/confirmation, worker checkpoint 또는 별도 supervisor assessment, 미확인 usage | 실제 capability와 budget이 허용한 소비 포기/새 invocation 또는 구체적 중단; late 확인은 원 lineage에만 반영 | #346 |
| unknown Tool/process/Git | Studio 물리 효과 + Flow resource/admission; 원 operation, exact process/descendant, scope·receipt/미정산 | 해당 충돌 자원 보호, owner observe/settle. 확정 evidence/자원 변화 후 재평가; 무관한 조사·작업은 계속 | #347, action 연결 #354 |
| 오래된 briefing·재개 관측 | Flow/Crew/Studio 각 원본과 관측 시간; WorkRequirement/WorkSession fingerprint | owner 재조회/새 command 또는 명시 중단. TTL만 늘리거나 receipt replay로 새 실행권을 만들지 않음 | #348 |
| commit/capture/Flow 수락 유실 | Studio 제출·workspace·Git intent/receipt, Flow acceptance receipt | 원 제출에서 비모델 확정만 재개; 실제 commit/ref/내용 대조 후 정산, unknown이면 보호·조사. 모델 작업을 반복하지 않음 | #350 |
| 진행 중 missing prerequisite | Flow source intent/고정 input·accepted C, Studio B의 일부 작업/정산, Maestro 방향 | 공통 workflow가 같은 Task 안의 C Node와 dependency를 검증·적용; C 수락이 B의 추가 입력을 충족하면 B 계속. stale/위임 밖이면 새 판단 | #352 |
| integration conflict·head 변화 | Studio conflict/ancestry/candidate, Flow source/revision·수락, Maestro 방향 | 공통 분석/수정/확정/새 Prepare·Gate·독립 Review; 게시 직전 head 재검증, unknown publish는 먼저 정산 | #353 |
| 복구 실행 자체의 crash/중단 | 각 owner의 원 incident-command/Run/checkpoint/effect·budget; 별도 recovery lifecycle 사본 없음 | Watchdog process 복원 후 같은 scheduler 재개/조사. 원 업무 성공에 조사 실행을 종속시키지 않음; 중복 command로 두 복구를 만들지 않음 | #351; 전체 연결 #355 |

## 5. 실제 결정 경로의 유지·이동·삭제 지도

아래 경로는 #343에서 읽은 production 진입점이다. 파일 이동량이 아니라 **누가 무엇을 결정하는가**가
전환 대상이다. 각 담당 PR은 변경 후 실제 진입점으로 링크를 갱신하고, 기능을 보존한 회귀와 대체 코드
제거를 같은 PR에 포함한다. 원 evidence를 삭제한다는 뜻이 아니다.

| 현재 경로와 확인한 결정 | 유지할 것 | 이동·교체·삭제할 결정과 담당 |
| --- | --- | --- |
| [native_loop_protocol.go](../internal/studio/native_loop_protocol.go) `planNativeTurn`/`decodeNativeTool` → [invocation_turn.go](../internal/studio/invocation_turn.go) `consumeInvocationTurn` | 이미 있는 전체 turn preflight, 실제 broker/권한 검사, 원 call/response | Tool 거절은 #344의 durable 교정, Role final은 [submission_processing.go](../internal/studio/submission_processing.go)의 durable 거절·교정과 공통 stop 경로를 사용 |
| [loop_resume.go](../internal/studio/loop_resume.go) `suspendLoop`/`resumeLoop` | loop owner/cursor CAS, checkpoint digest 검증, 같은 Run/context 복원 | 분류 안 된 오류를 무조건 `execution_reconciliation_required`로 축약하는 경로를 #344–345의 처리 범위부터 제거. 나머지 실제 unknown 보호는 #347까지 보존 |
| [call_retry.go](../internal/studio/call_retry.go) `CodexRecoveryCapabilities`/`checkpointAttemptComplete`/`recordCheckpointRetry`/`checkpointRetryCharge` | adapter의 실제 recovery capability, worker progress와 supervisor accepted assessment, retry/wait disposition, 원 응답 보존과 budget/action 정산 | #346–347의 현재 경로. strict budget·미지원 recovery는 원 unknown을 유지하고 이유/다음 행동을 기록하며 Tool/process/Git 보호와 분리 |
| [invocation_turn.go](../internal/studio/invocation_turn.go) `invocationTurnEvidence`/`consumeToolResult` | 원 call identity·digest 대조와 완료 receipt 재사용은 evidence-only. pending call만 현재 권한과 effect 직전 검사를 수행 | #347의 현재 경로. 삭제된 Run 전체 fence 대신 복원·현재 실행권·operation/resource 보호를 분리 |
| [work_requirement.go](../internal/flow/work_requirement.go) builder/`QueryWorkRequirement`, [work_session.go](../internal/studio/work_session.go) `WorkSession`/`WorkSessionWorkspace`, [execution_projection.go](../internal/bridge/execution_projection.go), [agent_briefing.go](../internal/bridge/agent_briefing.go) | detached Flow projection, 원 Role/배정, Studio exact lineage/allocation·Git 검증 | owner briefing이 기존 query의 reference/digest·관측 시각을 Run별로 조합하고 exact Agent context에도 evidence-only로 공급. Bridge/UI의 중복 checkpoint·budget store 또는 별도 preparation truth를 만들지 않음 |
| [failure_policy.go](../internal/flow/failure_policy.go) `decideFailure`/`decideWorkRetry` | normalized evidence 기반 순수 결정, settled와 replay permission의 분리. quarantined/stale slot resource는 보존하되 현재 executor capacity와 분리 | #347의 현재 경로; provider 오류 문자열 목록이나 모든 중단의 quarantine 일반화를 추가하지 않음 |
| [development.go](../internal/flow/development.go) `developmentDefinition`, [development_workflow.go](../internal/flow/development_workflow.go) `CompleteDevelopment*Result`/`DevelopmentWorkflowApplication` | 정상 stage·Role·입출력·outcome 의미와 다음 Graph 변경 계획을 한 workflow 경계에서 생성 | Bridge의 `developmentVerdict`와 expansion input binding 계산은 제거했다. [development_model.go](../internal/bridge/development_model.go)는 Crew/Studio admission, exact Review packet·candidate binding과 typed 결과 전달만 담당 |
| [development_model.go](../internal/bridge/development_model.go) 모델 제출 seal과 [development_deterministic.go](../internal/bridge/development_deterministic.go) `developmentFinalize` | Studio commit/capture executor, source AgentRun과 finalization NodeRun provenance, 현재 lease 분리 | 모델 실행 안의 commit/capture 연쇄는 제거했다. 모델 Node는 submission만 만들고 일반 비모델 Node가 확정한다. |
| [incident/process_peer.go](../internal/maestro/incident/process_peer.go) `RunProcessPeer`/`reconcileProcessPeer` | process 세대별 인증된 peer 연결, 관측 오류와 Watchdog restart 구별 | [일반 조사 지휘](../internal/maestro/incident/investigation.go)가 공통 중단 source를 소비한다. prerequisite/conflict별 reconcile dispatch는 각각 #352/#353에서 제거. 일반 경로가 미전환 source를 중복 소비하지 않음 |
| [incident/investigation.go](../internal/maestro/incident/investigation.go) `ReconcileInvestigations`/`deliverInvestigationPlan`, [investigation_apply.go](../internal/flow/investigation_apply.go) `ApplyInvestigation` | 원 source·accepted proposal·봉인 common command/receipt와 설계 근거 | prerequisite와 conflict 모두 공통 Investigation 계획·command/replan을 사용한다. domain별 source/effect 검증은 Flow에 남기되 전용 Maestro analysis→seal→apply→release, conflict repair progress와 Bridge 단계 해석은 삭제한다. |
| [prerequisite_apply.go](../internal/flow/prerequisite_apply.go) `applyPrerequisiteGraph`/`buildPrerequisiteGraph`, [prerequisite_release.go](../internal/flow/prerequisite_release.go) `activatePrerequisiteNodes` | exact common receipt 우선, intent/revision/effect/port 검증, Graph+projection+receipt 원자성, B input에 C만 추가 | workflow가 typed prerequisite 의미를 한 번 해석하고 kernel이 검증·write한다. Graph 적용과 activation은 같은 Flow transaction이며 별도 prerequisite release command는 없다 |
| [workspace_operation.go](../internal/studio/workspace_operation.go) `ObserveWorkspaceOperation`/`ReconcileWorkspaceOperation`, [Flow operation 수락](../internal/flow/execution_operation_workspace.go) `AcceptWorkspaceOperation` | pre-admission allocation의 원 intent/receipt, 실제 Git/경로 검증 | 정식 execution/wake가 기존 owner port를 소비한다. manifest 부재를 효과 부재로 해석하지 않고 원 allocation/operation의 현재 권한을 재검사. 취소된 원 결과는 보존하며 새 효과·새 Run 정산 전에 현재 Task 실행 요청을 확인. 권한 거절은 원 작업을 보호하되 독립 작업 admission을 차단하지 않음 |
| [gate_operation.go](../internal/studio/gate_operation.go) `ObserveGateOperation`, [Flow 결과 수락](../internal/flow/execution_operation_result.go)과 [Gate continuation](../internal/flow/owner_gate_continuation.go) | Studio의 정확한 Gate 종료 근거·candidate/config 대조, Flow 확인 receipt | 단계별 Run ID/API 조합 지휘 제거. 실제 pass receipt는 원 suspended 결과를 덮지 않는 owner acceptance로 원 producer와 Review에 연결. 새로운 검사 시도는 현재 Task 실행 요청으로 같은 semantic round에 등록. process 종료를 Gate pass나 새 실행권으로 바꾸지 않음 |

## 6. 13개 단일 PR의 의존성과 완료 경계

의존성은 **#343 → #344 → #345 → #346 → #347 → #348 → #349 → #350 → #351 → #352 → #353 → #354 → #355**다.
각 행은 바로 앞 PR의 통합을 입력으로 사용하며, 별도 후속 기능을 앞 PR의 완료 조건으로 당기지 않는다.
진행 상태·검증 결과·SHA는 해당 이슈와 단일 연결 PR에만 기록한다. 이 표는 상태 tracker가 아니다.

| 이슈 | 선행 입력 → 이번 PR의 유일한 추가 산출물 | 삭제·즉시 보존·미전환 소비자 | 그 PR에서 끝낼 검증 |
| --- | --- | --- | --- |
| #343 | 현재 source/정본/이슈 → 책임·공통 의미·경로/삭제 지도·baseline/전환/검증 기준 | production/Role 주입/schema는 유지. 새 runner/API/table 없음 | 문서 충돌·경로·의존성/실패/보존 행렬, 독립 설계 review. 구현 완료 선언 없음 |
| #344 | §3 처리 계약 → durable Tool 거절·교정, 단일 유효 Tool 정의, 기존 상세 화면의 최소 원인 표시 | 해당 Tool 오류의 무근거 reconciliation 및 중복 노출 제거. final Role·모델 유실·전역 fence는 미전환 | 다중 call preflight, partial receipt, malformed 연결, persist/context/cursor crash, deny/broker/정의 충돌, current authority |
| #345 | durable 처리 결과 → 모든 Role의 final 교정과 공통 업무 stop | 역할별 가짜 성공/중단 해석과 해당 기본 대기 제거. 기존 prerequisite 기능·reference 공급 경계 유지; #350을 선행 요구하지 않음 | Implementer/Fixer/Reviewer/Conductor 잘못된 final·semantic coverage, 중단/재개·같은 Lane·budget·권한. reference 미공급은 명시 한계이지 합성값이 아님 |
| #346 | 공통 checkpoint/stop → 기존 model retry의 capability·usage·역할 기준 정리 | 오류 이름/특정 protocol 예외 중복 제거. Tool/process/Git unknown과 supervisor assessment 독립성 유지 | worker와 supervisor의 실제 각 checkpoint, intent/stream/decode 유실, late 확인·이중 계량·엄격 예산, production adapter wire와 합성 확인 구별 |
| #347 | 정리된 처리·retry → 복원/현재 admission/operation·자원 fence 및 attach/takeover/resume 통합 | 전역 unknown 장벽과 중복 적격성 판정 교체. 기존 단계별 복구 소비자는 #354까지 단독 유지 | stale executor·동일 claim 중복·자원 충돌/독립 진행, receipt 없음·실제 unknown·late settlement, 재기동 후 원 scope |
| #348 | owner 원본·통합 admission → briefing/stop/재평가와 기존 API/UI 투영 | 중복 원본 store·UI의 성공/재개 추측 제거. 일반 Maestro 실행은 #351 전까지 미연결이라고 표시 | 필수 원문 읽기, tool-less 입력, redaction/Reviewer 격리, stale 관측·명시 wake, 현재 근거 기반 action |
| #349 | 위 공통 계약 + 현 정상 개발 경로 → Flow 내 정상 workflow 정의·해석 분리 | Bridge의 정상 단계/결과 결정 제거. commit/capture는 #350까지 현재 단독 경로; prerequisite/conflict 지휘도 그대로 단독 유지 | 정상 Implement/Fix/Prepare/Gate/Review/Publish 회귀, atomic expansion/receipt, sibling CAS, 지원 단계 변경의 국소성. semantic round와 operational retry 구분 |
| #350 | 정상 workflow → 모델 제출과 비모델 commit/capture 확정 분리 | 모델 호출 안의 확정 연쇄·미래 canonical ref 요구 제거. 원 제출·workspace·Git executor와 Review/publish 조건 유지 | 제출 뒤·commit intent/실행/receipt·Flow 수락 전후 crash, 모델/효과 중복 없음, 공백 없는 workspace 보호와 내용 동일성, operational round/소비 |
| #351 | 공통 stop/briefing + workflow/확정 → 일반 Maestro 조사·계획·같은 실행·검증·재개 | 별도 recovery loop 없음. **prerequisite/conflict source는 일반 consumer에서 제외**, 각 기존 consumer가 담당 | 기존 특수 오류명이 아닌 장애의 정식 경로, source 성공 dependency 없는 조사, command 재전송, 복구 실행 crash·취소·budget·Watchdog |
| #352 | 일반 복구 → 같은 Task prerequisite를 공통 workflow로 전환 | Maestro 단계/ID 규칙과 Bridge 전용 해석·release 지휘 제거. **conflict는 기존 consumer 하나 유지** | B 일부 작업→C accepted output→B 연속 실행, 원 입력 불변/추가 입력 한 개, stale/권한 밖 거절, seal/apply 응답 유실, 같은 source 중복 소비 없음 |
| #353 | prerequisite 전환 → conflict를 공통 workflow로 전환 | conflict 특수 지휘 제거. workspace/Gate 정산 소비자는 #354까지 유지 | ancestry/source/candidate 보존, independent Review·fresh Gate·head 변경·non-force/exact ref, effect settled 뒤 예약 해제, unknown descendant 보호 |
| #354 | 두 domain 전환 → workspace/Gate/Git 정산을 owner action·정식 실행/UI에 연결 | Bridge 단계 API/내부 Run ID 조합 지휘 제거. 기존 executor/receipt/scheduler 재사용 | allocation-before-admission, exact process/descendant·managed lock, Gate 종료≠pass, Git intent/receipt·늦은 정산, action 조회≠실행권, current scope 재검사 |
| #355 | 각 PR에서 이미 보존 회귀를 마친 결과 → 전체 연결·실제 process fault·운영 acceptance | 남은 대체 지휘/죽은 경로 제거 확인. 새 운영 runner/seed/crash API 없음 | §7 baseline 전체, 실제 process kill/reopen, 서로 다른 비특수 장애 2개, 단계 추가 국소성, UI 다음 행동, effect count/digest/budget/target 비교 |

각 PR은 바꾸는 source·관련 정본·Role(해당하는 경우)·fixture·최소 API/UI 소비와 대체 코드 제거를
함께 끝낸다. 전체 UI 재설계, Plugin 체계, 범용 Task supersede/Graph DSL, throughput/fairness 프로젝트는
이 순서의 비범위다. 다른 열린 이슈는 현재 main에서 중복 여부를 확인할 뿐 자동 재배정·종료하지 않는다.

## 7. 보존 실행과 PR별 전환 절차

### 7.1 지원 baseline과 원본 소유권

최초 지원 baseline은 **#343 PR의 검토된 base tree가 정식 owner command로 만든 실행**이다.
각 후속 PR은 직전 통합 tree가 만든 같은 종류의 실행과 이미 이어받은 baseline도 포함한다.
최초 base tree에 아직 없는 상태는 만들었다고 가정하지 않는다. B2는 처리 결과 없는 원 응답/부분 receipt를 포함하고, 분리된 finalizer가 없는 B4는 기존 capture 경계에서 확보한다. B8은 #351의 일반 복구 경로 도입 때 처음 생성해 이후 baseline에 추가한다. 정확한 binary/tree·config/권한·provider profile·필요 원본 목록은 검증 PR에 고정한다. 임의 과거 개발 DB의
호환을 약속하지 않는다. 현재 사용자 실행에 대응되는 baseline인지 확인하기 전에 DB를 재생성하거나
복사본을 자동 기동하지 않는다. 복사본의 실제 원격 재dispatch는 금지하고 승인된 시험 환경에서 검증한다.

| 원본 | 보존과 현재 owner 투영 |
| --- | --- |
| Flow Goal/Task/Graph/NodeRun, 고정 input/Artifact, command/accepted result/claim/예약 | ID·원 revision·bytes/digest·lineage를 유지. 새 current claim/Graph revision/continuation은 기존 owner command로 append하고 과거 수락·원 입력을 rewrite하지 않음 |
| Studio manifest/Crew snapshot, Lane/journal/context/progress/loop | 원 Agent/Role/권한·cursor 근거와 content refs 보존. same-Run은 원 manifest 복원; 새 continuation도 같은 WorkSession 경로로 원 업무를 연결 |
| HTTP intent/response/confirmation, Tool/process/Git intent/receipt | 원 dispatch/call/operation/reservation identity와 bytes/digest 보존. 누락≠미실행, 확인은 append-only. 새 실행의 cursor/권한과 늦은 정산을 분리 |
| workspace allocation·실제 내용·Git object/ref | 원 allocation/base/등록·tracked/untracked/dirty 내용과 보호 범위 보존. path만 같다고 채택하지 않음. 이미 만들어진 commit/candidate object도 GC 뒤 참조 가능해야 함 |
| usage·retry charge·누적 budget, 미정산 효과 | 원 source budget과 현재 누적 계정 연결 유지. unknown을 0 또는 settled로 바꾸지 않음. local slot 해제와 effect 보호를 분리 |
| Maestro source/분석/봉인 command/incident와 Flow 적용 receipt | 원 source와 accepted proposal/적용 identity 보존. 현재 workflow continuation이 이를 명시 참조; 오래된 단계 runner를 선택해 다시 실행하지 않음 |

원본을 current owner가 이미 제공하는 reader로 읽고, 현재 명령으로 **새 continuation/projection을 원본에
연결**하는 것은 과거 row 변환이 아니다. 내부 V1/V2 판별, legacy parser/runner fallback, migration,
dual read/write, 자동 row 보정, 실행 이력 초기화는 추가하지 않는다. 새 저장이 필요하면 같은 현재 계약의
owner가 독립 feature 자료를 멱등 초기화할 수 있지만 기존 bytes나 확정되지 않은 효과를 고치지 않는다.
이 방식으로 표현할 수 없는 저장 변경은 해당 PR의 설계·보존 검증을 먼저 다시 맞춘다.

### 7.2 지원 실행 종류와 관측 가능한 통과 조건

| 기준 실행 | 처음 영향을 주는 PR | 전환 후 반드시 관측할 결과 |
| --- | --- | --- |
| B0: Flow claim은 있고 Studio admission은 아직 없거나 workspace allocation 도중 | #347; allocation action #354 | 실제 admission 부재와 손상을 구별. 기존 allocation intent/등록/보호를 확인하고 최초 admission 또는 owner 정산으로 진행; 새 workspace로 우회하지 않음 |
| B1: 같은 Run의 대기·claim takeover, 완료된 호출/Tool과 checkpoint 뒤 미완료 업무 | #344–347 | 원 Agent/Lane/input/workspace를 복원해 다음 미처리 경계부터 진행. 이전 executor cursor write 거부, 완료 Tool의 effect count 불변 |
| B2: malformed/preflight 거절 또는 일부 call receipt 이후 crash | #344–345 | 원 응답·이미 실행된 receipt/unknown 보존, 거절/context/cursor를 한 번 연결. owner 미실행 근거 없는 call을 재dispatch하지 않음 |
| B3: worker 미완결 model attempt 및 별도 supervisor assessment, 늦은 usage 확인 | #346 | 각각 자기 checkpoint에서 허용된 재개/명시 중단. 새 invocation만 새 예약; 원 unknown usage·누적 charge 유지, late 확인으로 이중 차감/후속 cursor 변경 없음 |
| B4: 모델 제출 완료, commit/capture 미착수·intent만·commit 후 receipt 전·capture 후 Flow 수락 전 | #350 | 원 제출에서 확정만 이어감. 원 model dispatch count 불변; 기존 commit/capture 회수 또는 unknown 보호·조사, Flow 수락 중복 없음 |
| B5: Tool/process/Git/descendant 미정산, 독립 Task도 존재 | #347; action #354 | 동일 자원은 보호하면서 비충돌 작업/허용 조사 진행. owner 확인 뒤 정산·재평가; lease 만료·cancel만으로 effect 해제 없음 |
| B6: B 차단/분석 중/accepted 설계 봉인/Graph 적용 후 응답 유실/C 수행/B 재개 | #352 | accepted C/적용 receipt 중복 없음. 원 B 일부 작업·input·Agent/Role/Lane/workspace/budget 유지, C input만 추가해 남은 B 수행 |
| B7: conflict 분석/수정/검토 후보/target head 변화/게시 intent 뒤 불명확 | #353 | source/ancestry/후보/Review/Gate binding 보존; 새 head 재검증, unknown 게시 정산, non-force exact ref 뒤만 완료. 무관 Task 진행 |
| B8: 일반 조사·복구 Node가 다시 중단되거나 Bridge와 함께 종료 | #351; 전체 #355 | 같은 incident/command lineage의 기존 scheduler 실행으로 재개/재조사, 원 업무 성공 대기 cycle과 중복 recovery 없음, 원 예산 승계 |

각 행의 여러 중단 위치를 따로 시험한다. “보존 파일이 있다”, “오류 없이 열렸다” 또는 “영원히 parked”만으로
통과하지 않는다. 지원 baseline은 **남은 작업 재개 또는 근거 있는 조사·보호·구체적 다음 행동**으로
이어져야 한다. 원본 손상·권한/필수 config 상실·지원하지 않는 과거 저장 형식은 해당 owner가 원본을
그대로 두고 정확한 제한·필요 조치를 표시한다. 실제 미정산 자원 보호는 유지한다. 이를 지원 baseline의
성공으로 계산하거나 fallback 실행으로 숨기지 않는다.

### 7.3 변경하는 PR에서 먼저 수행할 순서

1. 바꾸는 저장/입력/결과/소비 경계를 정하고, 위 baseline 중 영향받는 행과 원본 ID·digest·effect count·
   budget·workspace content·target ref의 전환 전 기대값을 PR에 고정한다. 미전환 consumer도 명시한다.
2. 전환 대상 신규 admission을 정식 제어로 멈추고 기존 writer를 drain한다. 정확한 process/descendant·
   외부 effect를 확인하며 unknown은 scope 보호와 함께 인계한다. lease 만료를 quiescence로 취급하지 않는다.
3. source identity/command receipt로 연결 가능한지 현재 owner에서 검증한다. 원본을 바꾸지 않고 새
   continuation/현재 projection을 명시적으로 연결한다. 이미 수락한 결과의 replay는 기존 receipt를 반환한다.
4. 해당 consumer를 같은 PR에서 한 경로로 교체한다. 같은 source를 old/new 두 runner가 읽는 dual-run,
   버전 분기 또는 shadow write를 두지 않는다. 다른 workflow의 미전환 consumer는 그 전환 PR까지 하나만 유지한다.
5. 현재 binary에서 읽기·원본 조회부터 재검증하고 현재 scope/권한/budget/resource로 새 작업을 admit한다.
   원 Tool/Git 완료를 다시 실행하지 않고 다음 경계부터 진행한다. 이전 token은 정산 권한과 진행 권한을 혼동하지 않는다.
6. 해당 경계 앞/뒤 crash와 reopen, 중복 command/late receipt, 상충 입력·현재 권한 변경을 넣어 §7.2의
   진행 결과와 보존값을 비교한다. 실패하면 해당 전환을 차단하고 원본/보호를 유지한다. 새 row를 쓴 뒤
   옛 binary로 무조건 되돌리거나 운영 DB를 초기화하는 rollback을 사용하지 않는다.
7. 그 PR의 source/문서/fixture·대체 코드 제거와 검증 evidence를 함께 마감한다. #355는 전체 연결을
   추가로 확인하는 단계이며 앞 PR의 저장·진행 보존 검증을 대신하거나 나중으로 미루는 곳이 아니다.

## 8. 검증·리뷰·통합 기준

#343은 문서 변경이다. 정본 링크/중복·상충 문장, 실제 source 결정 위치, 13단계의 비순환 의존성,
실패별 owner/action/wake, baseline별 원본/재개 oracle와 삭제-기능 보존 짝을 검토한다.
설계 PR에는 **독립 Reviewer가 검토한 exact tree와 판단·finding/해결 근거**를 남긴다.
작성자의 self-review나 이 표 작성 자체를 독립 설계 review로 계산하지 않는다.

후속 구현 PR의 검증은 다음 evidence를 구분한다. 해당 PR의 영향에 맞는 focused 범위를 쓰며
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
해당 PR을 미충족 상태로 남긴다. 이슈 하나당 PR 하나를 사용하고 기존 연결 PR을 이어간다.
#343 통합만으로 #344를 자동 실행하거나 관련 이슈를 일괄 종료하지 않는다.
