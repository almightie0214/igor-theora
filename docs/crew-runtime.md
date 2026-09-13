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

## 업무 한정 임시 Tool

현재 Agent 기본 권한에 없는 Tool 하나가 필요하면 Implementer/Fixer는 native
`tool.request`에 `tool`, `reason`, `impact`를 제출한다. 이 요청은 Tool 실행권이 아니다.
Crew가 현재 Role과 Agent, admission에 고정된 원 설정과 현재 설정의 deny·Project·Room·origin·
capability 상한, 최초 사용자/host 위임과 만료를 검사하여 영속 승인/거부 결과를 반환한다.
Reviewer의 코드 편집, 위임 밖의 Tool, host 권한 초과와 보안 fence 제거는 거부한다.
Maestro 판단·private peer, 업무 재배정·Role 변경·Graph 재설계는 이 경로에 없다.

신뢰된 `LocalAPIConfig.TemporaryTools`는 host가 허용할 수 있는 Tool 상한이다. 빈 목록은
임시 권한을 허용하지 않는다. 이 설정만으로 grant가 생기지 않는다. 인증된 운영자는
`POST /api/crew/tools/delegate`에 `Project`, 원 Flow `Run`, `Command`, Tool 하나,
`Reason`, 절대 `ExpiresAt`을 보내 최초 위임을 기록한다. Bridge는 요청된 Run의 Studio
manifest와 Crew snapshot, Flow의 현재 업무·scope를 조회하고 Project·Goal·Task·Node·Agent·
Role·원 목표/업무·실행 scope를 고정한다. 클라이언트가 경로, Role, Agent, scope digest를
직접 공급하지 않는다. 기존 mutation/Project/Origin 인증 경계는 유지한다.

위임과 grant는 정확한 Agent·Task 및 그 업무의 Run에 한정된다. 같은 Run의 재접속·대기
재개에는 저장된 권한을 재검사한다. 다른 Run으로의 이월은 하지 않으며 새 Run에는 별도
명시적 위임이 필요하다. 이는 Agent/Task 밖으로 권한이 새는 것을 막는 더 좁은 실행 경계다.
기존 Flow `AssignWorkAgent`, `QueryRuntime`, `QueryBundle`, `QueryExecutionScope`와
Studio `NodeRunManifest`를 소비하며 Flow lifecycle을 변경하지 않는다. 임시 grant 적용은
같은 Run 안에서 이루어지므로 새 Flow retry/resume 명령이나 임시 역할 계약을 만들지 않는다.

Crew `DelegateTool`/`RequestTool`/`RevokeTool`은 영속 명령 receipt를 반환한다.
동일 ID·동일 payload는 원 결과를 반환하고 다른 payload는 거부한다. 같은 위임의 중복
요청들은 하나의 grant identity와 최초 만료를 공유한다. 과거 성공 receipt 조회는 현재
권한 검사를 대신하지 않으며 grant를 되살리거나 만료를 연장하지 않는다. 최초 위임과
요청의 원 목표·필요 사유·영향·판단·grant 연결 및 현재 상태는
`POST /api/crew/tools/query`에서 조회한다. 인증된 host의 `POST /api/crew/tools/request`는
Crew 판단만 요청하며, 실행 적용은 Studio의 native 요청 처리 경계를 거친다.
회수는 `POST /api/crew/tools/revoke`의 `Project`, `Command`, `Delegation`, `Reason`으로
요청한다. 회수와 원 receipt는 한 transaction에서 보존한다.

Studio는 Crew의 유효성 검사 아래 `studio_temporary_tool_admissions`에 추가 Tool admission을
append-only로 저장한다. 같은 grant의 재적용은 첫 admission을 재사용한다.
각 요청의 정확한 payload에 묶인 결과 receipt는 해당 admission과 같은 transaction에서 저장한다.
응답 유실 뒤에는 현재 권한과 독립적으로 이 receipt를 반환하며 다른 요청의 성공을 대신 사용하지 않는다.
실제 사용은 현재 유효한 grant를 선택하되 효과가 시작된 뒤의 오류를 다른 grant로 재시도하지 않는다.
모델 요청마다 유효한 Tool 집합을 계산하고 목록이 달라지면 기존 보호 문맥을 새 호출에 다시 연결한다.
원 admission snapshot, Run, Agent Lane, workspace, 대화와 누적 사용량은 그대로 보존한다.
원 설정의 authority digest를 덮어쓰거나 Agent 권한을 영구 변경하지 않는다.
`/api/run/agent/query`는 이 추가 admission과 원 Crew 판단 evidence를 함께 제공한다.

실제 Tool의 새 실행은 Crew의 현재 grant·업무·scope 검사를 다시 통과해야 한다. 만료,
철회, 업무 종료와 scope 변경 뒤에는 새 사용을 거부한다. Crew 조회/사용은 만료·종료를
현재 상태로 정산한다. 회수는 이미 시작된 효과의 정산과 직렬화하며 실행된 파일/process
효과와 미정산 receipt를 지우지 않는다. process Tool은 기존 operator 승인, 실행 프로필,
workspace와 Flow 자원 검사를 추가로 통과해야 하며 임시 Tool grant로 이를 대체하지 않는다.

정식 Task 등록·scope 승인→Crew 위임→native 요청→실제 `workspace.patch`→같은 업무 완료는
`TestProjectTemporaryToolPipeline`이 기존 제품 파이프라인과 격리 Git/DB, provider wire fixture로
검증한다. Crew/Studio의 `TestTemporaryTool*`은 거부·중복·재시작·만료·철회와 응답 유실 경계를
검증한다. fixture provider를 실제 외부 provider 호출 근거로 표현하지 않는다. 두 owner는
독립 table/trigger를 기존 DB에도 멱등 초기화하며 기존 row의 변환·삭제·보정은 하지 않는다.
