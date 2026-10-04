# 공통 실행 재개와 호출 확인

실행·복구의 공통 의미와 보존 전환은 [단일 실행·복구 계약](execution-recovery-contract.md)을 따른다.
아래는 현재 원본 복원·claim·호출 확인의 구체적 계약이다. #344–347의 durable 교정/중단,
capability 기준 재시도와 operation/resource 범위 보호가 현재 경로다. 완료 evidence 읽기와
현재 실행권, 실제 effect 보호를 하나의 실행 전체 fence로 합치지 않는다.

Flow는 원 실행 ID와 receipt·usage를 보존하며 종료된 ID를 재활성화하지 않는다.
OS 단일 인스턴스 lock과 native child 종료 경계 뒤 startup은 남은 실행권을 종료한다.
아직 Stop되지 않은 Start는 현재 scope·Crew·retry 정책·누적 예산에 따라 새 ExecutionID로
이어간다. 결과 없는 restart는 retry 횟수·delay를 증가시키거나 의미적 실패로 처리하지 않으며 자동 복구가 예산을 충전하지 않는다.
신규 Flow 실행과 Studio admission은 ID를 공유하고 native 업무나 admission 전 중단은 1:0이다.
과거 Project별 Flow ID와 별도 Studio ID는 원 연결과 receipt bytes로 조회·정산한다.

Studio cursor는 기록 순서와 CAS이며 executor 교체 토큰이 아니다. 살아 있는 원 executor의
capacity 대기는 같은 ID로 이어갈 수 있지만, 대기 뒤 admission·dispatch를 Stop과 직렬화해
다시 검사한다. 종료된 loop를 다른 executor가 이어받지 않는다.

새 시도의 문맥은 원 checkpoint·응답 digest·paging ancestry·exact Tool receipt로 검증한다.
과거 모델·Tool 효과를 다시 실행하지 않으며 미완결 Tool의 unknown과 소비 기록을 구분한다.
원 늦은 응답·usage는 원 실행·예약과 같은 Start의 누적 budget에 정산한다. 현재 WorkUnit의
accepted result·producer pointer나 후속 시도의 cursor·예약을 바꾸지 않는다. 새 효과에는
새 시도의 현재 실행권과 별도 invocation이 필요하다. 원 요청 bytes·reservation binding은
변경하지 않는다. Bridge는 owner receipt를 Flow의 기존 checkpoint/events/receipts에 연결한다.

새 호출 선택 transaction은 현재 전역 rotation을 읽는다. 이미 확정된
invocation/dispatch/attempt는 선택 receipt를 그대로 재사용한다. 고정 계정과
pool 범위는 admission에 유지한다. 무설정 continuity는 설정 row를 생성하지 않는다.

`studio_http_responses`는 dispatch + record ID의 append-only 이력이다. 최초 응답과
독립적으로 검증된 사후 확인은 다른 kind/sequence/digest를 가진다. 확인은 trusted
adapter composition의 `ConfirmCall`만 받으며 model Tool이나 사용자 입력 API가 아니다.
종료와 각 usage 차원은 독립적이다. 알 수 없는 값은 0이 아니며, 이미 알려진 값과
모순되는 확인은 충돌이다. 원본 record와 invocation별 사용량 projection, 실행 이벤트,
필요한 Flow action은 같은 Studio transaction에서 저장한다.

Flow에 필요한 상태 전이만 기존 budget 반영 대기에 action으로 저장한다. action은
원래 reservation, 근거 record ID, 안정적인 command ID, outcome/evidence reference,
payload digest를 가진다. 같은 reservation은 저장된 순서대로 처리하며 이전 ack를
저장하기 전에 다음 action을 보내지 않는다. 응답 유실은 같은 command/payload를
재전송한다. ack는 reservation/outcome/reconcile 종류/evidence와 action digest 및
현재 pending 위치를 대조한다. 늦은 이전 ack는 후속 action을 지우지 않는다.
usage-only 보완과 같은 종료 사실의 반복 확인은 새 Flow action을 만들지 않는다.

명시적 예산·사용자 중지·실제 terminal 판정은 유지한다. 계정 전환이나 재시작은
누적 소비를 초기화하지 않는다. 이미 계량된 완료 응답의 소비와 새 외부 동작의
예산 admission은 구분한다. 완료 이력은 Lane·identity·digest와 원 정산을 검증해 읽으며
현재 Tool 권한이나 무관한 unknown operation을 다시 요구하지 않는다. 새 Tool/process/Git
효과만 현재 claim·권한과 접촉할 resource를 직전에 검사한다. 실제 live operation만 같은 key의 충돌을 보호하며 과거 unknown 이력은 새 executor capacity나 durable lock이 아니다.

`flow_execution_operation_releases`는 원 claim·operation·local key와 Studio receipt digest에
결합된 로컬 자원 해제 근거다. process 종료와 descendant 정리, 또는 동기 파일 writer의
반환이 확인되면 원 효과를 unknown으로 남긴 채 해당 로컬 점유만 해제한다. 실행 중인
intent, 실행권 종료와 취소 요청만으로는 해제하지 않는다. 기존 operation identity의 재전송은
계속 금지한다. 인증된 local release 뒤에는 별도 새 process/Gate도 현재 claim·scope·권한과
다른 실제 점유를 검사해 진행할 수 있다. 원 unknown 결과를 성공이나 미실행으로 바꾸지 않는다.
이는 승인된 workspace 작업·계산의 자동 복구 범위다. trusted-local은 network·credential·Git
metadata를 격리하지 않으므로, 별도 owner에 기록되지 않은 arbitrary remote mutation의 중복이나
외부 효과 안전성은 보장하지 않는다. process 이름만으로 repository 전체를 계속 막지 않는다.
Git 게시의 미확정 intent는 원 결과 확인에 보존한다. 현재 round의 queue 순서는 유지하지만 retired 예약은 실제 writer 종료 뒤 해제한다. [Local bare CAS 계약](execution-recovery-contract.md#물리-점유와-미확정-이력)을 따른다.

정확한 늦은 file/process Tool receipt의 정산은 실행 claim을 발급하는 동작이 아니다. Flow의 기존
operation confirmation은 claim 전 원 operation·Studio receipt digest를 idempotently 대조하고 pause,
scope 철회 또는 다른 실행의 capacity 점유 중에도 그 operation만 settled로 바꿀 수 있다.
이 경로는 stale executor의 cursor·Tool·terminal 쓰기나 새 process dispatch 권한을 복원하지 않는다.
No-effect 판정은 원 실행권 종료와 effect 미착수 근거를 함께 요구한다. Intent 부재, 재기동 또는 새 ID만으로 미실행·성공을 합성하지 않는다. 원 unknown 행은 이력이며 그 자체로 새 실행의 durable hold가 되지 않는다.

현재 schema는 단일 계약이다. 이번 사용자 승인에 한정된 데이터 보존형 구조 전환은 [공통 계약](execution-recovery-contract.md#실행-identity와-데이터-보존형-구조-전환)을 따른다. 원 실행 이력·receipt bytes·digest·정확한 FK·예약 기록을 보존하며 구형 실행 분기는 없다. 영속 unknown을 live 점유로 취급하던 trigger는 제거하고 현재 runtime의 실제 writer가 경합을 소유한다. 계정·역할·credential 원본은 바꾸지 않는다.

호출의 immutable reservation binding과 현재 실행 claim은 별도 인자로 전달한다.
선택 저장 뒤 예약 저장 전에 중단돼도 현재 claim으로 원래 예약 명령을 완료하며,
선택 identity·route·policy 및 원래 binding은 바꾸지 않는다. 전송 직전 검증도
현재 claim을 명시적으로 받는다. Flow의 `WithExecutionClaim`은 기존 admission
mutex로 짧은 Studio 상태/intent transaction과 Stop을 직렬화한다. 원래 응답과
Tool 결과의 늦은 저장·정산은 이 실행 권한과 구분하며, 이전 실행자의 진행 cursor나
terminal 저장을 허용하지 않는다.

Context의 미전송 거절은 실제 context 원본을 참조하는 action으로 정산하고 공통
재개가 기존 controlled park를 완료한다. HTTP intent나 응답을 꾸며내지 않는다.
Loop 종료는 동일 Studio transaction에서 최신 계량·action 상태를 다시 읽고
checkpoint/종료 메타데이터만 병합한다. 사후 확인은 원본 Run의 immutable budget
identity를 따라 현재 누적 계정에 반영하며, 후속 Run의 head와 실행 권한을 바꾸지 않는다.

후속 Run으로 head가 이동한 뒤 도착한 원본 응답도 원본 Run의 budget identity로
현재 누적 계정에 반영한다. 원본 record/사용량의 동일 bytes replay는 계량과 action을
반복하지 않으며, 닫힌 이전 실행의 네트워크 지연을 후속 실행 시간에 다시 합산하지 않는다.
Tool intent 뒤 실행 전 claim이 회수되면 원래 Tool owner가 확인한 미실행 결과를
실패 receipt로 저장한다. 실제 파일·프로세스 효과에 진입한 경우의 불확실성은 유지한다.

## 체크포인트 이후 미완결 모델 시도의 재개

재개 여부는 HTTP phase나 오류 이름의 목록이 아니라 호출 목적 owner의 완료 근거로 판정한다. 일반 worker는 같은 invocation의 durable progress checkpoint를, token supervisor는 frozen assessment에 연결된 accepted assessment를 사용한다. 두 목적은 invocation 저장·전송·정산을 공유하지만 서로의 완료 근거를 대신 사용하지 않는다.

현재 Codex production adapter의 recovery capability는 명시적이다. 원 response 조회, 원격 cancel과 종료 조회 API는 지원하지 않는다. 원본 response의 늦은 append, trusted provider receipt의 늦은 usage append와 model-only 시도의 로컬 소비 포기는 지원한다. provider가 요청 내부에서 외부 mutation을 실행할 수 있는 capability는 지원하지 않으며, 그런 capability가 생기면 model-only 포기보다 원 효과 확인을 우선한다. 지원하지 않는 API를 polling하거나 remote exactly-once를 가정하지 않는다.

작업 또는 감독 모델 시도가 `ended` 결과와 자기 목적의 완료 근거를 만들지 못했고 현재 adapter가 model-only 로컬 포기를 지원하면 Studio는 원본 intent와, 있으면 response·실패 진단을 그대로 보존하고 `retry_disposition`을 추가한다. `abandoned`는 그 미완결 시도의 소비를 포기한다는 뜻이며 원격 종료·미실행·사용량 0의 확인이 아니다. intent만 남은 중단과 response header·stream·decode 어느 단계에서 끝난 중단도 같은 판정을 사용한다. strict token/cost cap처럼 불확실성 정책이 허용하지 않거나 recovery capability가 없으면 `recovery_decision`에 실제 이유와 다음 행동을 남기고 원 reservation·unknown meter를 유지한다.

selection은 저장됐지만 HTTP intent가 없는 중단은 원격 모델 시도가 아니다. Studio는 이를 `not_dispatched` call evidence로 투영하고 token supervisor는 같은 frozen assessment와 selection에서 request 준비를 이어 간다. Flow가 원 Run을 이미 닫아 같은 loop를 재개할 수 없으면 owner recovery는 settled call·native effect와 worker token accounting을 다시 확인하고, 원 result를 수정하지 않은 채 같은 누적 account의 정식 successor만 허용한다. nullable usage dimension은 원 meter에 그대로 남지만 그 사실만으로 외부 effect를 `effect_unknown`으로 바꾸지 않는다.

대기 기록은 영구 거부 캐시가 아니다. 현재 정책·adapter capability·원 evidence가 달라지면
같은 owner가 재평가하고 그 조합의 digest로 새 결정을 추가한다. 동일 관측은 중복 기록하지
않으며 이미 수락한 retry는 과거 결정을 회수한다. retry나 확정 종료로 해결된 대기 기록은
현재 대기 사유로 다시 표시하지 않는다.

Studio는 미확인 usage meter와 보수적인 재시도 charge를 남기고 기존 정산 action으로 Flow의 원래 reservation에 `abandoned`를 전달한다. Flow는 로컬 호출 점유만 해제한다. 새 모델 요청은 현재 claim과 계정·예산 admission을 다시 거쳐 새 invocation identity로 시작한다. 이전 checkpoint까지의 대화와 완료된 Tool receipt를 재생하므로 파일·작업 공간을 초기화하거나 완료 Tool을 중복 실행하지 않는다. 원격에서 이전 생성이 끝났다는 보장은 하지 않으며 사후 provider 확인은 별도 confirmation으로 추가할 수 있다.

이미 `ended` 모델 결과가 있거나 목적 owner의 완료 근거가 있으면 이 경로를 적용하지 않는다. 미정산 Tool·process·Git 효과에는 model-only 포기를 적용하지 않는다. live dispatch와 새 ID의 복구 시도는 동일한 판정·command receipt·정산 경로를 사용한다. 명시적인 token/cost 상한은 미확인 사용량을 0으로 간주해 우회하지 않는다. 감독 예산의 사용량 불확실성 처리는 [Agent Run 예산](agent-run-budget.md)의 모델 재시도 차감 정책을 따른다.

## 미완결 Tool 소비와 session 재관측

`studio_tool_consumptions`는 원 Run/response/call에 대한 처리 기록이다. 소비 당시 원 physical
receipt의 exact bytes·digest와 provider 형식의 중단 안내를 불변 저장한다. `EffectReceipt`와
`Consumption` 참조를 분리하며 원 physical receipt를 성공·확정 실패로 바꾸지 않는다. 다음
context, private-source 검증, progress·token 관측은 이미 소비한 기록을 재사용한다. 늦은 원
receipt가 갱신돼도 과거 context가 바뀌거나 중단 안내가 누적되지 않는다. 현재 물리 효과와
과거 소비는 Run log에서 구분된다. 실제로 소비하지 않은 unknown은 이 참조로 우회할 수 없다.

구현 산출물의 seal·원 제출 읽기·local Git 확정도 소비한 중단과 확인된 로컬 writer 종료를
인정한다. 과거 효과의 unknown만으로 안정된 workspace 확정을 영구 차단하지 않는다. 소비
기록이나 종료 근거가 없으면 계속 거절하며, 로컬 산출물 확정이 원 process의 외부 효과 정산이나
새 process/Gate·게시 권한을 뜻하지 않는다.

부가 briefing 조회 실패는 원 관측을 stale로 표시하거나 조회 불가를 전달한다. 필수
manifest/context의 손상과 실제 저장 실패는 별도로 거절한다. 기존 Bridge session은 fresh
capacity와 독립적으로 receipt를 수집하고, 조회 오류·미완결 복구·full capacity에서는 기존
timer로 재관측한다. idle admission 전체에 새 polling daemon을 붙이지 않는다. 재관측이나
예산 변경은 사용자 중지를 해제하지 않는다. Project·Goal·Task의 Start는 한 current execution을
만들고 `execution_start` receipt가 exact stopped result와 immutable target membership을 묶는다.
Stop된 Start는 명시적 새 Start 없이 재개하지 않는다. Stop되지 않은 Start의 자동 복구는 현재 정책과 누적 예산 안에서 새 ID를 사용한다. Wake·unpause·restart 자체가 새 실행권을 발급하지 않는다.

계정 선택·예약에서 현재 계정을 확보하지 못한 경우도 같은 명시적 Task 재개 경계를 사용한다.
Studio는 계정별 auth·catalog·quota·capacity·정산 확인 근거를 보존하고 availability waiter를
남기지 않는다. Flow는 원 `cancelled` 결과와 Task hold를 원자적으로 저장한다. catalog 갱신,
재인증, quota reset, capacity 반환, 원 hold 정산과 Bridge/Maestro 재기동은 원 Task를 자동으로
재개하지 않는다. 명시적 Task 실행 요청은 현재 Crew·권한·budget·effect/resource와 account
selection을 다시 검사하며, 여전히 계정을 확보하지 못하면 새 hold generation으로 다시 취소한다.
