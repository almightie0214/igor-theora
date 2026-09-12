# Crew runtime과 Studio 소비 경계

Crew는 Agent·Role·Skill·Tool authority를, Studio는 실행 snapshot과 Lane을 소유한다.
Bridge는 owner를 연결하며 별도 Agent Profile을 구성하지 않는다.

## Composition과 shutdown

bridge.openRuntime은 directory lease와 SQLite, Flow 뒤 crew.Open을 호출한다.
Crew SQL은 Crew package 안에만 있다. crew.Root는 Publish, Query, QueryCurrent,
Resolve, Shutdown을 제공한다. 비활성 root와 종료한 root는 실행을 허용하지 않는다.
Crew는 빌린 DB를 닫지 않으며 Bridge는 진행 중 실행·정산을 drain한 뒤 owner를 종료한다.
이미 캡처한 immutable snapshot은 종료 뒤에도 값으로 보존된다.

## Exact snapshot 소비

ResolveRequest는 Project, Revision, ConfigDigest, Agent, Tools를 받는다. Resolve는
정확한 Agent와 그 Agent의 Role·Skill·계약·route 및 Tool 정책을 고정한다. 없는 Agent,
계약, route 또는 다른 config digest는 오류다. 요청 Tool은 저장된 ceiling의 부분집합이며
빈 목록은 deny-all이다. 모델 설정이 달라져도 Agent identity는 유지된다.
Material()은 detached copy이며 Digest()는 전체 canonical JSON의 SHA-256이다.
과거 설정·미정산 실행을 변환하거나 현재 설정으로 자동 보정하지 않는다.

신규 업무의 Role 선택은 Crew의 SelectRoleAgent가 identity 정렬 순서로 수행한다.
일반 staffing이나 load balancing이 아니다. 기존 업무는 기록된 Agent를 resolve하며
새 Agent가 등록됐다는 이유로 다시 선택하지 않는다. 세션·workspace 승계는 Studio,
업무 배정·claim·재시도·정산은 Flow가 검증한다.

Studio는 snapshot의 Role.Output으로 제출을 검사하고 Role의 model 요구와 저장된 route를
catalog에 대조한다. budget-conductor snapshot도 같은 현재 계약을 사용한다.
Crew resolve는 provider 가용성, OS 격리, process 승인 또는 Flow 실행권을 발급하지 않는다.

검증은 Crew snapshot/reopen·Role별 동일 Skill·Agent별 권한 검사와 Bridge의
TestRuntimeCrewRoleSnapshotsReopen 및 Studio admission 회귀로 수행한다.

Crew RestoreRequest는 Studio가 보존한 exact snapshot을 설정 이력과 대조하고 원 Agent resolve 요청을 재구성한다. snapshot digest가 다르면 원본 자료를 변환하지 않고 거부한다.
