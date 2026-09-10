# M9 — B7 실제 파이프라인 cutover

실행 계약은 [공통 Task 계약](B3-B7-IMPLEMENTATION-PLAN.md), 진행·완료 상태는 [T02 #104](https://github.com/almightie0214/igor-theora/issues/104), [T03 #105](https://github.com/almightie0214/igor-theora/issues/105), [T04 #106](https://github.com/almightie0214/igor-theora/issues/106), [T05 #107](https://github.com/almightie0214/igor-theora/issues/107)를 따른다. 선행은 M8 운영 UI의 독립 마감이다.

## 목표와 완료 경계

사용자는 2026-09-10 정규 AR Task와 제품 개선을 반복 테스트베드로 사용하지 않고, 전용 repository/worktree에서 작은 샘플 A/B/C를 병렬 구현한 뒤 D 조합과 E 데모까지 실제 Theora 파이프라인으로 실행하도록 요청했다. 이어 이 범위의 검증을 T02–T04 완료 기준으로 채택하고 T05 독립 판정과 운영 인계를 진행하도록 승인했다.

이 승인에 따라 현재 M9는 **샘플 A/B/C → D → E 전체**를 대상으로 한다. 기존 자기 source D와 범위 밖 E를 요구하던 검증 시나리오는 이 범위로 대체한다. E의 실제 실행은 승인 범위 초과가 아니다. 일반적인 scope fence와 범위 밖 Task의 admission 금지 계약은 유지한다.

기존 UI 설정·등록 경험과 [M8 실제 backend UI acceptance](https://github.com/almightie0214/igor-theora/pull/177)를 재사용하고, 샘플의 설정·publish·scope·관측은 정상 owner API receipt로 검증한다. 이를 모든 단계를 UI에서 연속 수행한 실행으로 기록하지 않는다. UI 설정/관찰 근거와 이번 owner API 실행 근거를 구분하며, 완료 기록을 위해 검증된 설정·실행·source 테스트를 반복하지 않는다.

실제 모델, 별도 worktree, owner 권한과 영속 receipt, candidate별 구조 검사·독립 Review, non-force 게시·exact ref 확인은 그대로 요구한다. Native/live 실행을 fixture로 대신하지 않는다. 선행 결함 수정은 해당 owner에 국한한다. Auto Relay는 외부 fallback이며 증원·재위임은 이번 완료 조건이 아니다.

### 판정과 운영 활성화

T05의 cutover 판정은 승인된 범위에서 정상 개발 파이프라인을 검증하고 운영 기준으로 인계하는 것이다. 이전 `effect_unknown` 실행의 복구, 무인 장애 복구의 완전성, 과거 자원의 이관·격리 해제를 뜻하지 않는다. 새 source의 검증 결과로 원 실행을 성공 처리하거나 원 자료를 초기화하지 않는다.

새 실행 또는 fallback 이관은 해당 scope·target·자원의 정상 owner 상태와 기존 동의를 확인한다. Unknown 자원은 현재 lifecycle owner의 정산 전까지 격리하며, 두 scheduler가 같은 target/workspace를 쓰지 않는다. 이번 마감 자체로 정규 AR 또는 원 M9 실행을 자동 재개하지 않는다. [운영 준비와 인계 경계](self-hosting-cutover-preparation.md)를 따른다.

## 설계 정본

- [로드맵의 13단계](../bootstrap-roadmap.md#첫-self-hosting-완료-조건)
- [UI acceptance](../ui-design.md#10-b6-ui와-b7-acceptance)
- [실행 scope](../execution-scopes.md)
- [실제 개발 session](../development-session.md)
- [모델 작업 도구의 현재 계약](M9-WORKSPACE-EDIT-READINESS.md)

## Task별 완료 경계

### M9-T01

**Cutover 대상과 fallback 절차 준비**

- 담당: 운영 검증 / Flow 입력. 선행: M8 독립 마감.
- 산출물: A/B/C 독립성과 D/E dependency, repository/target·시작 commit·모델/capacity·budget·profile 승인, fallback checkpoint 절차.
- 완료 조건: 현재 승인된 샘플 범위와 exact output을 대조한다. 기존 준비 근거는 재사용하며 대상 변경만으로 과거 실행 상태를 수정하지 않는다. 준비 문서는 운영 승인·실행 receipt를 대신하지 않는다.

### M9-T02

**설정·Task publish·범위 승인**

- 담당: Bridge 운영 / Crew·Flow·Studio owner 입력. 선행: M9-T01.
- 산출물: 기존 UI 설정 근거와 샘플의 실제 역할 모델·account·budget·concurrency, Flow publish, E까지 preview·scope 승인 및 Run별 process/profile receipt.
- 완료 조건: 적용한 Crew/Flow 설정과 revision/digest·scope membership을 정상 owner 응답으로 대조한다. UI에서 수행한 단계와 owner API에서 수행한 단계를 명시하며 직접 DB seed·AR queue 입력·secret 노출은 허용하지 않는다.
- 과거 `m9-t02-ui-access/access.json`은 당시 UI 연결·설정의 근거다. 저장된 host PID/Origin이나 미설정 flag를 현재의 연결·완료 상태로 간주하거나 token을 복구하지 않는다.

### M9-T03

**실제 병렬 실행과 개별 준비 evidence**

- 담당: Flow / Studio 실사용. 선행: M9-T02.
- 산출물: A/B/C의 겹치는 Run 구간, 별도 worktree/Lane·account reservation, 준비 event 순서와 owner runtime projection.
- 완료 조건: 두 개 이상 구현 Run의 실제 중첩과, 먼저 준비된 Task가 나머지 구현 종료를 기다리는 batch barrier 없이 준비·검토·통합 경로로 전진함을 확인한다. UI 관측과 API projection은 각 근거의 범위대로 표시한다.

### M9-T04

**Exact integration과 후속 Task 실행**

- 담당: Flow / Studio 실사용. 선행: M9-T03.
- 산출물: candidate별 C/H/M·tree·구조 report·독립 verdict·non-force publish·exact ref confirmation. A/B/C 통합 뒤 D, D 통합 뒤 E의 자동 claim/실행과 최종 테스트 결과.
- 완료 조건: 코드 작성 종료를 Task 완료로 세지 않는다. 실제 findings가 있으면 Fix 재검토 근거를 보존한다. 이번 정상 샘플에 없는 conflict/fix 분기는 기존 B6와 도구 개발 fixture 근거를 구분해 재사용한다. 샘플에서 수행하지 않은 복구를 live 성공으로 표시하지 않는다.

### M9-T05

**Cutover 독립 판정과 운영 인계**

- 담당: 독립 Reviewer / 운영 검증. 선행: M9-T04.
- 산출물: T02–T04의 owner 설정·Run·Artifact·ref lineage와 로드맵 13단계의 evidence manifest, source/target identity, 미정산 자원·재개/fallback 경계를 독립 검토한 판정.
- 완료 조건: 현재 승인된 샘플 범위, 재사용한 UI/fixture 근거와 실제 live 근거가 일치해야 한다. 원 실패/격리 상태를 보존하고 알려진 운영 한계를 명시한다. M3–M8 완료를 소급 수정하거나 milestone 집계를 중복 관리하지 않는다.
- 진행·완료는 해당 Issue, 코드·리뷰·검증·통합 근거는 PR에 기록한다. AR에 필요한 최소 TASKS projection만 기존 조율 소유자가 반영한다. 검증된 결과의 기록 변경으로 실행·테스트·독립 source 리뷰를 반복하지 않는다.
