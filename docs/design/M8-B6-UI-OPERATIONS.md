# M8 — B6-UI 최소 운영 UI와 Flow 실행 범위

> 상태: 분해 완료 · 구현 대기. 선행: M7-T14 및 M7/B6 독립 마감.
>
> 실행 기준: [공통 Task 계약](B3-B7-IMPLEMENTATION-PLAN.md). 이 milestone의 24개 Task를 문서·큐에 적힌 순서대로 수행한다.

## 목표와 완료 경계

현재 Project에서 모델·계정을 설정하고 Task를 publish한 뒤 전체/Goal/Task까지 범위를 preview·승인하며 실제 실행·이력·판단을 UI로 다룬다.

승인 v2는 시각/상호작용 reference다. Simulator·local storage는 실행 정본이 아니다. Full Design Room, 신규 Room request dispatch, mid-turn steering, sub-agent, 범용 Graph 편집기와 multi-project scheduler는 제외한다.

각 Task는 아래 자신의 완료 조건으로 검증한다. 마지막 Task는 앞선 산출물의 통합 evidence와 다음 milestone handoff를 제공한다. 구현 후 독립 마감 전까지 milestone 전체 완료로 표시하지 않는다.

## 중간 리뷰와 M11 보완

리뷰어는 해당 구현자와 독립된 세션이며 자기 검토를 독립 PASS로 기록하지 않는다. 입력은 해당 구간의 exact base/head/tree, 현재 public 계약, 변경 경로와 focused 검증·기존 review 근거다. 앞선 전체 코드·대화·로그를 반복 제출하지 않되 이번 변경의 영향을 받은 선행 경계를 검토한다.

Finding을 source에서 독립적으로 검증하고 실제 수정 작업을 M11의 해당 owner별 Task로 분리한다. 각 M11 Task에는 원 리뷰의 exact source/지적, 재현 조건, 수정 범위·선행, 수용 조건과 원 리뷰 링크를 연결한다. 수정 delta와 영향 경계의 독립 재검토, 필요한 focused 회귀와 fresh 구조 gate, reviewed tree 일치 및 non-force 통합·target-ref 확인을 마친 뒤 후속 M8 구간으로 진행한다. 전체 과거 suite 반복이나 중복 현황 문서 작성은 요구하지 않는다.

리뷰 수행 완료와 finding 해소를 구분한다. T23/T24는 독립 검토·지적 검증·M11 후속 명세 인계를 마치면 검토 작업을 완료할 수 있지만, finding이 있으면 무지적 PASS나 후속 M8 진입 승인을 기록하지 않는다. Coordinator는 해당 리뷰에서 실행을 정지한 채 M11 Task/Issue를 편성·검증·통합한다. M11 후속의 수정·독립 재검토가 끝나야 T08 또는 T21을 재개한다. 따라서 리뷰 Task를 미완료로 유지해 선행 M11 수정을 영구 차단하는 순환 의존성을 만들지 않는다. 지적이 없으면 빈 M11 Task 없이 다음 M8 구간으로 진행한다.

두 Task와 수정은 solo. 공용 큐와 통합은 기존 coordinator/AR 소유권을 따른다. T18의 실제 backend UI acceptance 및 coordinator 최종 독립 마감은 유지한다. 중간 review exact 근거를 재사용하면서 구간 간 연결·누락·후속 회귀·M9 인계를 판정한다.

M11은 [리뷰 지적 보완 단계](M11-REVIEW-FOLLOWUPS.md)이며, 현재 큐의 M7과 M8 사이에 놓는다. T23 뒤 확인된 M11 후속을 마쳐야 T08을, T24 뒤 추가된 M11 후속을 마쳐야 T21을 진행한다.

## 설계 정본

- [execution-scopes.md](../execution-scopes.md)
- [ui-design.md](../ui-design.md)
- [provider-accounts-and-rotation.md](../provider-accounts-and-rotation.md)
- [bridge-and-goal-authoring.md#기존-task-직접-입력](../bridge-and-goal-authoring.md#기존-task-직접-입력)
- [mockups/README.md](../mockups/README.md)

## Task별 완료 경계

### M8-T01

**실행 범위 dependency closure 판정**

- 담당: Flow.
- 선행: M7-T14 및 M7/B6 독립 마감.
- 먼저 읽기: [정본 절](../execution-scopes.md#3-기본-동작은-task까지-실행)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Project 전체/복수 Goal/복수 종료점의 미완료 선행 집합과 유효 completion 재사용을 순수 계산한다.
- 완료 조건: 공통 선행은 한 번 포함한다. D까지/D만, 이미 완료·실행 중 선행을 구분하고 미지원 cross-Goal/Project dependency를 거부한다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M8-T02

**일관된 scope preview와 digest**

- 담당: Flow.
- 선행: M8-T01.
- 먼저 읽기: [정본 절](../execution-scopes.md#4-preview와-승인)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: 하나의 snapshot에서 대상·자동 선행·기존 실행·대기 이유·Graph/scope revision과 candidate digest를 반환한다.
- 완료 조건: Preview가 Run/예약을 만들지 않는다. Failed/parked 선행을 숨기지 않고 capacity 변동과 실행 의미 변경을 구분한다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M8-T03

**Scope 승인·교체의 durable receipt**

- 담당: Flow.
- 선행: M8-T02.
- 먼저 읽기: [정본 절](../execution-scopes.md#4-preview와-승인)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Project별 active scope revision과 command receipt를 저장하고 expected Graph/scope revision·preview digest를 검증한다.
- 완료 조건: 동일 재전송은 같은 receipt다. Stale preview는 새 preview를 요구하고 scope 축소/reopen이 기존 Run·unknown effect를 삭제하거나 자동 취소하지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M8-T19

**Flow 실행 budget·concurrency 설정 command**

- 담당: Flow.
- 선행: M8-T03.
- 먼저 읽기: [정본 절](../provider-accounts-and-rotation.md#1-소유권과-설정-범위)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Project 실행 budget·concurrency의 승인된 설정 revision과 idempotent update/query receipt를 만든다. Crew/Project 권한 상한 안에서 새 admission의 policy를 고정하고 기존 Flow budget·capacity 정본을 소비한다.
- 완료 조건: 재전송·stale revision·잘못된 권한을 검증한다. 기존 Run snapshot/소비/미정산 예약을 덮어쓰거나 자동 충전하지 않는다. Capacity 축소는 현재 예약을 지우지 않고 새 admission만 제한하며 다른 Goal도 공통 한도를 따른다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M8-T22

**Flow pause/resume의 durable admission fence**

- 담당: Flow.
- 선행: M8-T19.
- 먼저 읽기: [정본 절](../execution-scopes.md#6-완료와-중단)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Project/scope의 pause 상태와 idempotent pause/resume command를 저장한다. Pause와 claim을 같은 Flow transaction 순서로 판정하고 새 admission 중지·기존 Run의 drain을 구분한다.
- 완료 조건: Pause/claim 경합과 reopen에서 이미 claim된 Run·unknown effect를 숨기거나 성공 처리하지 않는다. Resume는 승인·budget·park·effect 조건을 다시 검사하고 Node별 park를 일괄 해제하지 않는다. M8-T04와 모든 production claim이 이 fence를 소비한다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M8-T04

**Scope membership의 claim fencing**

- 담당: Flow.
- 선행: M8-T22.
- 먼저 읽기: [정본 절](../execution-scopes.md#5-실행-범위는-claim-경계다)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: 모든 production claim 경로의 transaction에 scope membership/revision, M8-T19 실행 정책과 M8-T22 pause fence를 dependency·capacity와 함께 검사한다.
- 완료 조건: F publish와 다음 claim의 경쟁에서 범위 밖 G가 시작되지 않는다. 승인 후 새 업무는 자동 포함되지 않고 정상 Fix/Review expansion은 재승인 없이 이어진다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M8-T05

**현재 Project 복수 Goal의 admission**

- 담당: Flow.
- 선행: M8-T04.
- 먼저 읽기: [정본 절](../execution-scopes.md#7-병렬-관계와-여러-goal)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: 복수 Goal의 ready 후보를 공통 capacity에서 priority/stable identity로 선택하고 scope 완료와 Goal 완료를 분리한다.
- 완료 조건: B/C 실행 중 B만 통합되면 허용된 D가 전진한다. Goal별 무제한 loop·열 배리어가 없고 제외 Task의 lifecycle을 변경하지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M8-T20

**Studio 실행 프로필 선택·명시 승인 command**

- 담당: Studio.
- 선행: M8-T05.
- 먼저 읽기: [정본 절](../agents-and-runtime.md#실행-권한-경계)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: M5-T01의 지원 프로필을 조회·선택하고 Project 운영자의 profile revision·scope·위험 고지 digest·명시 승인 identity를 durable command receipt로 보존한다. Agent가 승인한 것으로 스스로 선언할 수 없게 caller authority를 검증한다.
- 완료 조건: 미지원/미선택·잘못된 Project/caller·stale profile 승인을 거부한다. Trusted-local의 잔여 위험과 제공 제한을 조회하고 새 Run manifest가 exact approval을 고정한다. 승인/회수·재접속은 이전 Run 기록을 rewrite하지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M8-T06

**Bridge local API와 owner command 경계**

- 담당: Bridge.
- 선행: M8-T20.
- 먼저 읽기: [정본 절](../ui-design.md#9-api-보안과-상태)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: 기본 loopback의 API/session/origin·mutation authority를 마련하고 설정된 Project와 owner command/query를 연결한다. M5-T08의 Studio rotation-policy command 및 M8-T19/T20/T22의 설정·프로필 승인·pause/resume를 포함한다.
- 완료 조건: 외부 origin/무권한 mutation을 거부한다. Goal/Task 최초 입력도 Flow publish command를 사용하며 direct DB seed/API별 별도 scheduler가 없다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M8-T07

**실행 projection과 재접속 cursor**

- 담당: Bridge query composition.
- 선행: M8-T06.
- 먼저 읽기: [정본 절](../ui-design.md#9-api-보안과-상태)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Flow/Crew/Studio/Maestro query를 통해 실행 상태·이력·resource reason을 묶고 revision/event cursor 기반 재연결을 제공한다.
- 완료 조건: 끊긴 뒤 snapshot/cursor를 재대조해 중복 event를 처리한다. Bridge가 owner lifecycle을 쓰지 않고 실제 stale 상태와 조회 실패를 표시할 수 있다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M8-T23

**실행 제어와 Bridge API/projection 연결부 리뷰 및 M11 후속 인계**

- 담당: 독립 Reviewer / Flow·Studio·Bridge의 해당 owner.
- 선행: M8-T07. 위치 T07 뒤/T08 앞.
- 범위: 실제 실행 순서 T01→T02→T03→T19→T22→T04→T05→T20→T06→T07.
- 먼저 읽기: M8 중간 리뷰 계약, execution-scopes.md, provider-accounts-and-rotation.md, 해당 Task의 public command/query·receipt와 기존 검증 근거.
- 산출물: scope dependency closure/preview/digest/승인·교체, budget/concurrency·복수 Goal capacity, pause/resume admission fence, Studio 실행 profile 선택·명시 승인, Bridge local API의 owner command·보안 경계와 execution projection/reconnect cursor 연결 검토 및 source로 확인한 finding의 M11 후속 명세.
- 완료 조건: stale/중복 command와 경합·reopen, scope 밖 claim·pause 뒤 새 admission 차단, 기존 Run snapshot·usage provenance·unknown effect 보존, profile 승인 권한과 secret 비노출, projection consistency/cursor 재접속을 실제 owner API/receipt와 대조한다. UI 자체 scheduler나 direct table write 없이 연결되고 확인된 finding이 해소돼야 T08을 진행한다.
- 인계: Issue에 진행 상태, PR에 검토·수정·검증·exact tree·통합 근거를 기록하고 서로 연결한다. 기존 검증 근거를 재사용한다.

### M8-T08

**운영 화면 shell과 theme token**

- 담당: Bridge UI.
- 선행: M8-T23 및 그 리뷰에서 등록된 M11 후속의 검증 완료.
- 먼저 읽기: [정본 절](../ui-design.md#2-화면-구조)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: 승인된 v2의 작업/설정 영역과 반응형 shell·theme token·키보드 focus 구조를 실제 API 연결 가능한 형태로 만든다.
- 완료 조건: 색상 없이도 상태/선택이 구분되고 좁은 화면에서 작업 영역을 사용할 수 있다. Simulator 버튼·가짜 실행 성공·불필요한 연결 장식을 제품에 넣지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M8-T09

**Goal·Task 입력과 목록 projection**

- 담당: Bridge UI.
- 선행: M8-T08.
- 먼저 읽기: [정본 절](../bridge-and-goal-authoring.md#기존-task-직접-입력)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: 정리된 Goal/Task draft를 검증해 Flow publish command로 등록하고 같은 owner projection의 목록·검색·접기를 표시한다.
- 완료 조건: Command pending/accepted/rejected를 구분한다. 중복 제출은 중복 Task를 만들지 않고 필터/접기가 active scope를 바꾸지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M8-T10

**Task Graph 선택과 관계 표시**

- 담당: Bridge UI.
- 선행: M8-T09.
- 먼저 읽기: [정본 절](../ui-design.md#3-클릭-선택과-실행)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: 실제 Task/Edge projection을 Graph로 표시하고 단일 클릭 종료점 선택+상세, modifier/키보드 복수 선택과 선행/후속/병렬 관계를 연결한다.
- 완료 조건: 선택만으로 실행하지 않는다. NodeRun 내부 단계와 Task Graph를 구분하고 source overlap 위험과 물리 resource 대기를 다른 이유로 표시한다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M8-T11

**대형 Graph viewport와 전체화면**

- 담당: Bridge UI.
- 선행: M8-T10.
- 먼저 읽기: [정본 절](../ui-design.md#6-대형-graph-확대와-전체화면)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: 실제 bounding box·두 축 scroll, zoom/100%/맞춤/선택 이동과 fullscreen·fallback·Esc를 구현한다.
- 완료 조건: 14개/28개를 제품 상한으로 쓰지 않는다. 상세/보기 변경 후 위치를 보존하고 modal 우선 Esc·복귀가 scope/Run을 바꾸지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M8-T12

**실행 preview·승인과 pause 화면**

- 담당: Bridge UI.
- 선행: M8-T11.
- 먼저 읽기: [정본 절](../ui-design.md#4-실행-범위-미리보기)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: 전체/Goal/Task까지의 초안을 Flow preview로 확인하고 승인/교체 receipt·stale 오류·기존 실행을 표시한다. Pause/resume는 M8-T22의 established owner command와 drain/query 결과를 사용한다.
- 완료 조건: D까지/D만·공통 선행·범위 밖 기존 Run을 구분한다. Optimistic success나 종료점 event 뒤 scheduler 정지로 경계를 흉내 내지 않고 park/effect 조건을 우회하지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M8-T13

**Task 상세·과거 Run·검토 이력**

- 담당: Bridge UI.
- 선행: M8-T12.
- 먼저 읽기: [정본 절](../ui-design.md#7-task-상세와-agent-lane)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: 현재/과거 NodeRun selector와 개요·전체 로그·checkpoint·manifest·C/H/M·gate/findings/ref receipt 탭을 연결한다.
- 완료 조건: Retry와 review round를 구분한다. 과거 receipt가 현재 Run으로 표시되지 않고 실제 owner evidence까지 탐색할 수 있다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M8-T14

**기존 Lane 메시지 접수와 안전한 전달**

- 담당: Studio / Bridge UI 소비.
- 선행: M8-T13.
- 먼저 읽기: [정본 절](../ui-design.md#7-task-상세와-agent-lane)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: 기존 NodeRun/Lane 메시지의 journal 접수·전달 대기·invocation 수신/거부 receipt를 만들고 화면에 연결한다.
- 완료 조건: Retry/재접속에 중복 전달이 없고 종료 Run에는 전달했다고 표시하지 않는다. Goal/input/authority 변경은 Flow 새 admission으로 넘기며 봉인 verdict·mid-turn state를 덮어쓰지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M8-T24

**운영 UI와 owner API 연결부 리뷰 및 M11 후속 인계**

- 담당: 독립 Reviewer / Bridge UI·Flow·Studio의 해당 owner.
- 선행: M8-T14 및 M8-T23. 위치 T14 뒤/T21 앞.
- 범위: T08→T09→T10→T11→T12→T13→T14, T23에서 확인한 backend 계약 소비 경계.
- 먼저 읽기: M8 중간 리뷰 계약, ui-design.md, mockups/README.md, 해당 UI/API source와 focused browser·owner receipt 근거.
- 산출물: UI 입력·Task 등록/목록, Graph 선택/관계/viewport·전체화면, scope preview/승인·pause, Task/과거 Run·review 이력, 기존 Lane 메시지 접수/안전 전달이 실제 backend에 연결되는지 독립 검토하고 source로 확인한 finding을 M11 후속 명세로 인계한다. 기존 M11 Task와 중복 여부를 대조하고 새 지적에는 다음 고유 ID를 사용한다.
- 완료 조건: mock/local storage를 정본으로 사용하지 않고 사용자 조작→owner command/receipt→projection·재접속을 대조한다. 승인 scope/disabled 이유, stale/중복 입력, 기존 Run 이력 보존과 메시지의 안전한 전달 상태를 focused browser·통합 검증으로 확인한다. 수정 delta의 독립 재검토·gate·통합을 마친 뒤 T21로 진행한다.
- 인계: T23 및 이번 exact 검토 근거를 PR/Issue에 연결하고 T18/최종 마감 입력으로 제공한다. 아직 후속인 설정 UI T21/T15/T16/T17 구현을 이 Task에 당겨 요구하지 않는다.

### M8-T21

**Project 실행 설정과 프로필 승인 화면**

- 담당: Bridge UI / Flow·Studio command 소비.
- 선행: M8-T24 및 그 리뷰에서 추가된 M11 후속의 검증 완료.
- 먼저 읽기: [정본 절](../ui-design.md#8-설정-페이지)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: M8-T19/T20의 command/query로 실행 budget·concurrency와 지원 profile 선택·trusted-local 명시 승인을 별도 Project 설정 화면에 연결한다. 적용 시점·잔여 위험·pending/accepted/rejected receipt를 표시한다.
- 완료 조건: UI만으로 설정·승인하고 재접속 뒤 exact owner revision/receipt를 대조한다. Secret·권한 상한과 기존 Run snapshot/미정산 usage를 보존하며 승인 없는 profile로 조용히 실행하지 않는다. 이 화면이 M9-T02의 실행 설정을 공급한다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M8-T15

**Project 역할 모델 설정 화면**

- 담당: Bridge UI / Crew command 소비.
- 선행: M8-T21.
- 먼저 읽기: [정본 절](../provider-accounts-and-rotation.md#3-역할별-모델-배정)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Implementer/Reviewer/Fixer/Conductor의 model/capability·pool/고정 account를 Crew 설정 command로 편집하고 Studio catalog validation을 보여준다.
- 완료 조건: 미지원 model·비활성/미허용 account 오류와 적용 revision을 표시한다. 기존 Run snapshot을 바꾸지 않고 실행 프로필의 명시 승인 및 budget/concurrency 설정을 역할 권한과 구분한다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M8-T16

**전역 account와 write-only credential 화면**

- 담당: Bridge UI / Studio command 소비.
- 선행: M8-T15.
- 먼저 읽기: [정본 절](../provider-accounts-and-rotation.md#7-credential와-실행-이력)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: 현재 [계정 로그인 계약](../studio-accounts.md#product-login-and-global-account-selection)에 따라 로그인·다시 로그인·전역 로그아웃과 역할별 자동·고정·pool 선택을 제공한다.
- 완료 조건: Secret이 read-back/browser storage/log에 남지 않는다. Disable과 cancel을 구분하고 미정산 account/group을 history 없이 삭제·이동하지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M8-T17

**Rotation 설정과 실제 resource 상태 화면**

- 담당: Bridge UI / Studio command·Flow query 소비.
- 선행: M8-T16.
- 먼저 읽기: [정본 절](../ui-design.md#8-설정-페이지)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: M5-T08이 제공한 Studio versioned rotation-policy update/query command를 사용해 provider별 정책을 편집하고 expected policy revision·validation·receipt를 표시한다. Fixed-account 예외, Flow reservation·usage/cooldown·unknown effect와 선택/전환 이유를 조회한다.
- 완료 조건: UI에서 policy 변경·중복 제출·stale revision·재접속을 검증한다. 새 호출의 policy 적용과 기존 Run이 허용한 routing 제약/현재 invocation binding을 구분한다. 미보고 quota·shared group·다른 Project 사용을 정확히 표시하고 강제 slot 해제를 제공하지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M8-T18

**실제 backend UI acceptance와 B7 인계**

- 담당: Bridge / Flow 검증.
- 선행: M8-T17.
- 먼저 읽기: [정본 절](../ui-design.md#10-b6-ui와-b7-acceptance)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: 기존 작은 fixture를 실제 backend와 묶어 등록·Graph/목록·범위 경합·이력·설정·메시지·재접속을 검증한다.
- 완료 조건: F 이후 G 차단, 복수 Goal 공통 capacity, scope/pause restart와 설정/승인/rotation owner receipt를 확인한다. 기존 Run snapshot과 unknown effect를 보존한다. 시각 목업과 실제 evidence를 구분하고 focused browser 검증·구조 gate를 B7에 인계한다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.
