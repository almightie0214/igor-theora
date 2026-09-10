# M9 — B7 운영 UI를 사용한 self-hosting cutover

> 상태: 분해 완료 · 구현 대기. 선행: M8-T18 및 M8/B6-UI 독립 마감.
>
> 실행 기준: [공통 Task 계약](B3-B7-IMPLEMENTATION-PLAN.md). 이 milestone의 5개 Task를 문서·큐에 적힌 순서대로 수행한다.

## 목표와 완료 경계

운영 UI로 등록·승인한 자기 repository Task A/B/C를 병렬 구현·개별 통합하고 승인 범위 안의 다음 자기 source Task D가 자동 시작함을 실제 evidence로 확인한다.

새 subsystem 구현을 섞지 않는 실제 사용 검증이다. 선행의 결함은 해당 owner의 작은 보완 Task로 돌린다. Native/live 미수행을 mock PASS로 대체하지 않으며 증원·재위임 evidence는 요구하지 않는다. Auto Relay는 외부 fallback으로 남긴다.

M9-T01 준비 점검에서 확인한 운영 연결부는 [M11-T05–T08 보완](M9-READINESS-FOLLOWUPS.md)으로 먼저 수정·검증한다. 해당 수정과 독립 연결부 검토 후 보존한 준비 초안을 현재 source/실제 운영 입력과 대조해 T01을 재개한다. 보완 Task의 선행은 준비 점검이며 T01 완료를 요구하지 않는다.

T01 재점검에서 확인한 모델 작업 도구 누락은 사용자 합의한 [M11-T09의 범용 process·일괄 patch·내부 SHA/캐시](M9-WORKSPACE-EDIT-READINESS.md)로 보완한다. 완료된 host/object staging 검증을 재사용하고 T09에서 정지하여 source 결과와 실제 live 입력을 대조한 뒤 미완료 T01을 재개한다.

각 Task는 아래 자신의 완료 조건으로 검증한다. 마지막 Task는 앞선 산출물의 통합 evidence와 다음 milestone handoff를 제공한다. 구현 후 독립 마감 전까지 milestone 전체 완료로 표시하지 않는다.


## 설계 정본

- [bootstrap-roadmap.md#첫-self-hosting-완료-조건](../bootstrap-roadmap.md#첫-self-hosting-완료-조건)
- [bootstrap-roadmap.md#b7--self-hosting-cutover](../bootstrap-roadmap.md#b7--self-hosting-cutover)
- [ui-design.md#10-b6-ui와-b7-acceptance](../ui-design.md#10-b6-ui와-b7-acceptance)

## Task별 완료 경계

### M9-T01

**Cutover 대상과 fallback 절차 준비**

준비 입력과 fallback은 [self-hosting cutover 준비](self-hosting-cutover-preparation.md)에 둔다. 대상 선정과 준비 검증은 운영 승인 receipt나 실제 실행 완료를 대신하지 않는다.

- 담당: 운영 검증 / Flow 입력.
- 선행: M8-T18 및 M8/B6-UI 독립 마감.
- 먼저 읽기: [정본 절](../bootstrap-roadmap.md#첫-self-hosting-완료-조건)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: 실제 가치가 있는 독립 자기 source Task A/B/C와 의존 후속 D, 범위 밖 후속 E를 정한다. Repository/target·시작 commit·모델/capacity·budget·profile 승인과 fallback checkpoint 절차를 문서화한다.
- 완료 조건: A/B/C 독립성 및 D의 exact output 요구를 확인하고 사전 동의된 비용/권한을 사용한다. Fallback은 effect 정산과 exact ref 확인 후 소유권을 넘기며 동시 writer를 만들지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M9-T02

**UI로 설정·Task publish·범위 승인**
현재 T02의 실제 운영 연결·위임 범위는 coordinator의 로컬 `C:/work/igor-theora/.relay/m6-coordinator/m9-t02-ui-access/access.json`을 먼저 읽는다. 정상 OAuth 로그인 및 사용자 승인한 초기 Crew 4역할/revision1은 등록·재조회 완료다. 해당 record의 기존 native browser page는 private session이 메모리에서 연결되어 있으므로 bearer를 prompt/file에서 요구하거나 추출하지 않는다. Worker는 위임된 정상 UI 조작과 자기 tmp의 evidence 기록을 수행하며 외부 DB 직접 접근·새 host 시작은 하지 않는다. 이는 준비 관측/접근 포인터이며 T02의 실제 설정·publish·scope receipt를 대신하지 않는다.

- 담당: Bridge UI 실사용.
- 선행: M9-T01.
- 먼저 읽기: [정본 절](../ui-design.md#10-b6-ui와-b7-acceptance)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: M8 화면에서 역할 모델·전역 account/rotation과 M8-T21의 실행 budget·concurrency·profile 승인을 설정하고 Goal/Task를 Flow publish한다. D까지 범위를 preview·승인한다.
- 완료 조건: UI receipt와 Flow revision/digest·scope membership을 대조한다. 직접 DB seed·AR queue 입력 없이 처리하고 secret은 evidence에서 제외한다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M9-T03

**실제 병렬 실행과 개별 준비 evidence**

- 담당: Flow / Studio 실사용.
- 선행: M9-T02.
- 먼저 읽기: [정본 절](../graph-execution.md#task-graph-병렬성)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: 승인된 A/B/C를 Igor Theora에서 실행하고 겹치는 Run 시간·별도 worktree/Lane·account reservation과 준비 event 순서를 기록한다.
- 완료 조건: 두 개 이상 Run의 실제 실행 중첩을 확인한다. 먼저 준비된 Task가 나머지 구현 종료를 기다리지 않고 검토/통합 경로로 진행하며 UI reason이 실제 receipt와 일치한다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M9-T04

**Exact integration과 다음 자기 Task 시작**

- 담당: Flow / Studio 실사용.
- 선행: M9-T03.
- 먼저 읽기: [정본 절](../graph-execution.md#b6-게시와-복구)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Candidate별 C/H/M·구조 report·독립 verdict·non-force publish·exact target 확인을 수집한다. Dependency 충족 뒤 D의 자동 claim/실제 시작과 E 미시작을 확인한다.
- 완료 조건: 코드 작성 종료를 Task 완료로 세지 않는다. Findings가 있으면 Fix 재검토 evidence를 보존하고 B6의 실제 conflict fixture 결과를 연결한다. D는 Igor Theora source 작업이며 승인 범위 밖 E는 claim되지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M9-T05

**Cutover 독립 판정과 운영 인계**

- 담당: 독립 Reviewer / 운영 검증.
- 선행: M9-T04.
- 먼저 읽기: [정본 절](../bootstrap-roadmap.md#첫-self-hosting-완료-조건)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: B7 evidence manifest와 UI/Run/Artifact/ref lineage를 정리하고 누락·잔여 작업·재개/fallback 방법을 독립 검토한다.
- 완료 조건: 로드맵의 13단계와 UI 설정/등록/승인/관찰을 evidence로 대조한다. M3–M8 구현 체크를 소급 조작하지 않는다. 모두 확인됐을 때만 cutover를 선언하며 미수행은 구체적으로 남긴다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.
