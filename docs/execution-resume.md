# 공통 실행 재개와 호출 확인

실행·복구의 공통 의미와 보존 전환은 [단일 실행·복구 계약](execution-recovery-contract.md)을 따른다.
아래는 현재 원본 복원·claim·호출 확인의 구체적 계약이다. #344–347의 durable 교정/중단,
capability 기준 재시도와 operation/resource 범위 보호가 현재 경로다. 완료 evidence 읽기와
현재 실행권, 실제 effect 보호를 하나의 실행 전체 fence로 합치지 않는다.

[Issue #231](https://github.com/almightie0214/igor-theora/issues/231)의 현재 계약이다.
Flow는 종료 결과 없는 실행의 identity와 자원 점유를 보존한다. 프로세스 종료나
lease 만료는 의미적 실패가 아니다. 기존 Claim transaction이 원래 요청 receipt를
읽고 승인 scope와 일시정지를 확인한 뒤 만료된 점유 토큰만 교체한다.
Bridge는 Studio의 project/node_run 연결로 기존 admission을 찾는다. admission이
없으면 최초 admission을 완료하고, 기존 loop가 있으면 같은 AgentRun을 재개한다.

Studio의 `studio_loops`는 상태, 처리 단계, CAS cursor, 관측한 Flow claim,
checkpoint 원본 참조와 digest, 대기 이유를 보유한다. 대화·응답·Tool 결과·usage의
새 정본 사본은 만들지 않는다. 가장 최근 완료 progress checkpoint를 원 응답 digest·intent·
selection binding, 현재 head의 context/paging ancestry와 exact Tool receipt로 인증한다.
그 checkpoint의 invocation ordinal·완료 호출 목록과 마지막 응답 suffix를 복원하며,
과거 turn의 model/tool 효과는 실행하지 않는다. checkpoint가 없는 최초 turn만 초기
context에서 복원한다. 현재 head/직전 context에 대한 새 응답 소비 검증은 그대로 유지한다.
기존 durable intent identity는 중복 효과를
막는다. 미완결 Tool은 원 효과를 unknown으로 보존하면서 중단 사실을 context로 소비한다.
timeout이나 계정 변경으로 미실행을 추정하지 않는다. checkpoint보다 최신인 원본도 같은
소비 경로로 반영하며, 첫 progress 이전에도 initial manifest/context에서 복원한다.
아직 새 progress가 없는 재개 boundary는 기존 checkpoint 참조와 digest를 보존한다.
복원 시작 view와 새 호출의 갱신 기준은 구분한다. 저장 이력 복원이 끝나면 현재 head를 읽고 다음 호출을 준비한다. 준비 중 head만 바뀌면 최신 head를 다시 읽어 같은 준비를 재시도하며, 같은 invocation의 요청과 wire가 이미 동일하게 저장됐으면 그 view를 재사용한다. 고정 Flow claim과 Studio cursor는 매 저장 transaction에서 확인한다. 실행 권한 상실이나 요청 identity 불일치는 head 경쟁으로 재시도하지 않는다. 이미 예약된 같은 호출의 재개 검사에서는 현재 실행 권한을 먼저 검증한 뒤, 원래 예약의 옛 epoch/token과 현재 실행자의 token을 동일성 조건으로 혼동하지 않는다. 원래 reservation binding은 수정하지 않으며 invocation·dispatch·route·active 상태는 계속 대조한다.

Flow의 claim/epoch/lease/slot은 실행 권한의 정본이다. Studio cursor는 그 권한을
대체하지 않는다. 현재 토큰의 중복 진입은 loop 상태 CAS가 막고, 이전 실행자는
새 호출·Tool 착수와 cursor 쓰기 전에 원래 토큰을 검증한다. 이전 응답의 사후
정산은 원래 reservation binding을 사용하며 새 효과 권한을 주지 않는다.
Bridge는 loop receipt를 Flow의 기존 checkpoint/events/receipts에 연결한다.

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
효과만 현재 claim·권한과 접촉할 resource를 직전에 검사한다. unknown operation은 해당
자원의 실제 충돌만 보호하며 stale/quarantined 로컬 slot은 새 executor capacity를 소비하지 않는다.

`flow_execution_operation_releases`는 원 claim·operation·local key와 Studio receipt digest에
결합된 로컬 자원 해제 근거다. process 종료와 descendant 정리, 또는 동기 파일 writer의
반환이 확인되면 원 효과를 unknown으로 남긴 채 해당 로컬 점유만 해제한다. 실행 중인
intent, lease 만료와 취소 요청만으로는 해제하지 않는다. 기존 operation identity의 재전송은
계속 금지한다. 인증된 local release 뒤에는 별도 새 process/Gate도 현재 claim·scope·권한과
다른 실제 점유를 검사해 진행할 수 있다. 원 unknown 결과를 성공이나 미실행으로 바꾸지 않는다.
이는 승인된 workspace 작업·계산의 자동 복구 범위다. trusted-local은 network·credential·Git
metadata를 격리하지 않으므로, 별도 owner에 기록되지 않은 arbitrary remote mutation의 중복이나
외부 효과 안전성은 보장하지 않는다. process 이름만으로 repository 전체를 계속 막지 않는다.
Git 게시의 미확정 intent는 기존 target reservation과 원 결과 확인 경로를 유지한다.

정확한 늦은 file/process Tool receipt의 정산은 실행 claim을 발급하는 동작이 아니다. Flow의 기존
operation confirmation은 claim 전 원 operation·Studio receipt digest를 idempotently 대조하고 pause,
scope 철회 또는 다른 실행의 capacity 점유 중에도 그 operation만 settled로 바꿀 수 있다.
이 경로는 stale executor의 cursor·Tool·terminal 쓰기나 새 process dispatch 권한을 복원하지 않는다.
이전 Bridge epoch의 operation에 대응하는 Studio intent가 exact AgentRun/call에 없을 때에만
예약 뒤 effect 전 crash를 no-effect로 정산한다. 현재 epoch의 intent 부재는 진행 중일 수 있으므로 해제하지 않는다.

현재 schema를 직접 수정하며 schema bump, migration, 자동 보정 또는 구형 실행
분기는 없다. 독립 consumption/release 관계는 기존 DB에도 owner가 멱등 초기화한다.
점유 insert/update trigger는 같은 Flow 초기화 transaction에서 현재 판정으로 교체하며,
실패하면 이전 정의를 포함해 rollback한다. operation·receipt·usage 원본 행은 수정하지 않는다.
계정·역할·credential 원본을 보존하며 실행·진단 이력을 현재 형식으로 변환하지 않는다.

호출의 immutable reservation binding과 현재 실행 claim은 별도 인자로 전달한다.
선택 저장 뒤 예약 저장 전에 중단돼도 현재 claim으로 원래 예약 명령을 완료하며,
선택 identity·route·policy 및 원래 binding은 바꾸지 않는다. 전송 직전 검증도
현재 claim을 명시적으로 받는다. Flow의 `WithExecutionClaim`은 기존 admission
mutex로 짧은 Studio 상태/intent transaction과 takeover를 직렬화한다. 원래 응답과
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

이미 `ended` 모델 결과가 있거나 목적 owner의 완료 근거가 있으면 이 경로를 적용하지 않는다. 미정산 Tool·process·Git 효과에는 model-only 포기를 적용하지 않는다. live dispatch와 같은 Run의 재기동 복구는 동일한 판정·command receipt·정산 경로를 사용한다. 명시적인 token/cost 상한은 미확인 사용량을 0으로 간주해 우회하지 않는다. 감독 예산의 사용량 불확실성 처리는 [Agent Run 예산](agent-run-budget.md)의 모델 재시도 차감 정책을 따른다.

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
사용자가 다시 Start할 때만 current owner 근거로 continuation 또는 fresh 실행을 선택한다.
일반 wake, Project unpause, scope 변경과 server restart는 새 execution authority를 만들지 않는다.

계정 선택·예약에서 현재 계정을 확보하지 못한 경우도 같은 명시적 Task 재개 경계를 사용한다.
Studio는 계정별 auth·catalog·quota·capacity·정산 확인 근거를 보존하고 availability waiter를
남기지 않는다. Flow는 원 `cancelled` 결과와 Task hold를 원자적으로 저장한다. catalog 갱신,
재인증, quota reset, capacity 반환, 원 hold 정산과 Bridge/Maestro 재기동은 원 Task를 자동으로
재개하지 않는다. 명시적 Task 실행 요청은 현재 Crew·권한·budget·effect/resource와 account
selection을 다시 검사하며, 여전히 계정을 확보하지 못하면 새 hold generation으로 다시 취소한다.
