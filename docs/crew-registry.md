# Crew identity와 설정 검증

## Public boundary

Registry는 Role과 Agent 목록만 가진다. Role은 ID, Output, RequiredCapabilities,
Skills를, Agent는 ID, Role reference, Tools를 가진다. 별도 Profile identity나
Agent별 Skill 변형은 없다. 같은 Role의 모든 Agent가 그 Role의 Skill resolution을 읽는다.
실제 개인 Tool 권한은 Agent.Tools의 ToolPolicy에 둔다.

기본 Role의 출력은 implementer/implementation_result, reviewer/findings_and_verdict,
fixer/revised_artifact, maestro-conductor/repair_proposal, budget-conductor/token_assessment다.
실제 소비되지 않던 Tendency 설정은 없다. 모델·추론은 Role route 설정에서 선택하고
실제 호출은 Studio가 수행한다. 모델 변경이 Agent identity를 바꾸지 않는다.

ValidateRegistry는 identity 중복·잘못된 UTF-8·공백·없는 Role reference·알 수 없는 출력·
잘못된 capability·Skill provenance/digest·Tool policy를 거부한다. 입력을 변경하지 않고
빈 registry를 허용한다. 여러 Agent가 같은 Role을 가져도 유효하다.

## Project 설정 revision 저장

Crew Store는 caller 소유 DB를 빌린다. Project별 Publish는 ExpectedRevision CAS와
command payload digest를 검증하고 설정·receipt를 한 transaction에 append한다.
설정 payload와 저장 row에는 고정 SchemaVersion field가 없다.
revision은 설정 변경의 CAS 이력이며 실행 계약의 여러 버전을 유지하는 장치가 아니다.
Query와 Resolve는 exact revision/digest를 검증하고 detached 값을 반환한다.
같은 command의 같은 payload는 원 receipt, 다른 payload는 conflict다.

현재 설정 하나만 읽고 쓴다. 없어진 Profiles/Materials 같은 필드는 strict decoder가
거부하며 자동 migration·dual read/write·미정산 자료 삭제를 하지 않는다. 새로운 빈
저장소는 owner가 초기화한다. 기존 자료의 변환이나 소비 0 보정은 지원하지 않는다.

일반 프로젝트 실행은 현재 Project revision이 없을 때만 Crew의 현재 기본 Registry와
target `GitRepository`와 별개인 신뢰된 `RoleContractRepository`의 production
`roles/<role>/agent.md` 계약을 `initialize-project-crew` command로 발행한다.
implementer, reviewer, fixer, maestro-conductor, budget-conductor Agent와 현재 Tool ceiling을
포함하고 provider/model route는 비워 둔다. 계약 파일이 없거나 유효하지 않으면 기동을 실패시키며,
기존 revision·route·receipt가 있으면 계약 repository를 다시 읽지도, 초기화하거나 덮어쓰지도 않는다.

## 선택 Role 계약 snapshot

LoadRoleContracts(repository, roles)는 신뢰한 repository의 선택된
roles/<role>/agent.md만 읽는다. os.Root confinement과 열린 descriptor의 regular-file
검사를 유지한다. UTF-8, 64 KiB 상한, exact bytes·digest·provenance를 검증한다.
Unix는 FIFO open 대기를 막는 O_NONBLOCK을 사용하며 Windows에 Unix flag를 적용하지 않는다.
본문이나 Skill의 자연어는 Tool 권한을 발급하지 않는다.

## Role Skill과 Tool policy

SkillReferences의 Common → Role → Project 순서로 resolution을 만들고 Role.Skills에
한 번 저장한다. exact reference 중복은 합치고 동일 Skill의 상충 reference는 거부한다.
metadata는 모두 보존하고 body는 명시적으로 선택한 것만 읽는다. 선택되지 않은 파일은
열지 않는다. Skill body 변경은 새 설정을 명시적으로 발행해야 한다.

Agent.Tools는 ToolCatalog, Authority, Scopes를 가진다. Common/Role/Agent grant의 합집합에
deny와 Project/Room/origin/활성 capability의 교집합을 적용한다. Role별 read-only ceiling과
budget-conductor의 Tool 0개 정책은 유지된다. Skill과 model capability는 grant가 아니다.

## Project 역할별 route 선호

RoleRoutePreference는 명시적 provider/model/protocol/effort/tier 및 route 정책 reference다.
Crew는 형식과 Role reference를, Studio는 실제 catalog와 계정·capability를 검증한다.
신규 업무의 SelectRoleAgent는 가장 앞선 Agent identity를 선택한다. 기존 업무는 Flow가
기록한 Agent 배정을 유지하며 이 선택 함수를 반복 호출해 직원을 교체하지 않는다.
exact runtime snapshot은 [Crew runtime](crew-runtime.md)을 따른다.

검증은 registry·Skill·Tool·snapshot·publish/reopen·UTF-8 회귀와
TestRoleAgentsShareSkillsAndKeepOwnAuthority, TestSelectRoleAgentUsesStableIdentityOrder다.

기본 Role의 model capability는 text/tool_call이며 budget-conductor는 text만 요구한다. Role.Output의 JSON 제출은 Studio의 application-level strict 검증 계약이다. provider-native structured_output capability와 구분하며, 명시적으로 그 native capability를 요구한 기존 설정/admission을 자동으로 낮추지 않는다. production 역할 파일은 roles/<role>/agent.md에서 로드한다.

각 owner의 저장소 초기화는 해당 table 존재 여부로 시작하고 현재 DDL에 선언된 table·index·trigger를 검증한다. `schemacheck`는 compiled DDL을 격리된 메모리 SQLite에서 해석해 정의를 얻은 뒤 실제 DB metadata만 읽어 비교한다. 다른 owner의 객체와 데이터는 변경하지 않으며, 누락된 기본 구조를 복원하거나 과거 형식을 변환하지 않는다. 독립 신규 storage의 멱등 생성은 각 owner의 기존 초기화 경로가 수행한다.
