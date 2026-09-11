# 공통 실행 재개와 호출 확인

[Issue #231](https://github.com/almightie0214/igor-theora/issues/231)의 현재 계약이다.
Flow는 종료 결과 없는 실행의 identity와 자원 점유를 보존한다. 프로세스 종료나
lease 만료는 의미적 실패가 아니다. 기존 Claim transaction이 원래 요청 receipt를
읽고 승인 scope와 일시정지를 확인한 뒤 만료된 점유 토큰만 교체한다.
Bridge는 Studio의 project/node_run 연결로 기존 admission을 찾는다. admission이
없으면 최초 admission을 완료하고, 기존 loop가 있으면 같은 AgentRun을 재개한다.

Studio의 `studio_loops`는 상태, 처리 단계, CAS cursor, 관측한 Flow claim,
checkpoint 원본 참조와 digest, 대기 이유를 보유한다. 대화·응답·Tool 결과·usage의
새 정본 사본은 만들지 않는다. 원본 context에서 순서대로 deterministic replay하고
저장된 응답과 Tool 결과를 소비한다. 기존 durable intent identity는 중복 효과를
막는다. intent만 남으면 owner 확인을 기다리며 timeout이나 계정 변경으로 미실행을
추정하지 않는다. checkpoint보다 최신인 원본도 같은 소비 경로로 반영한다.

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
예산 admission은 구분한다. 확정할 수 없는 외부 효과는 대기 상태에 남긴다.

현재 schema를 직접 수정하며 schema bump, migration, 자동 보정 또는 구형 실행
분기는 없다. 개발 DB 재생성은 승인된 환경의 일회성 설정 재입력 작업이다.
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
