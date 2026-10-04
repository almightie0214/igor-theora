# M9 운영 준비와 인계 경계

> 이 문서의 epoch/token·same-ID takeover·unknown durable hold 설명은 당시 설계 기록이다. 현재 실행권·물리 점유·보존 전환은 [단일 실행·복구 계약](../execution-recovery-contract.md)을 따른다. 당시 receipt와 검증 기록은 현재 candidate의 통과 근거가 아니다.

현재 대상과 수용 기준은 [M9 승인 범위](M9-B7-SELF-HOSTING-CUTOVER.md#목표와-완료-경계)를 따른다. 사용자가 승인한 전용 샘플 A/B/C → D → E 전체가 이번 검증 대상이다. 원 `selfhost-a..e` 제품 개선 시나리오와 실행 이력은 Git 및 기존 운영 evidence에 보존하며 자동 재개하지 않는다.

## 실행 입력

- A는 `sumPositive`, B는 `normalizeLabel`, C는 `escapeText`, D는 세 함수를 조합한 `makeReport`, E는 최종 demo다. 각 Task는 module/test 두 파일만 작성한다. A/B/C의 write set은 겹치지 않고 D/E는 확인된 선행 결과를 소비한다.
- Graph는 A/B/C 각각에서 D로, D에서 E로 이어지는 `requires_success` dependency를 사용한다. 별도 physical source repository, Studio가 할당한 worktree/Lane과 scratch, 공통 전용 bare target을 사용한다.
- 역할은 Astra medium Implement/Fix, high Reviewer/Conductor이며 실제 승인·관측된 account/catalog와 Crew receipt로 연결한다. Reviewer는 read-only다. 새 JavaScript runtime이나 모델 대체 경로를 추가하지 않는다.
- 활성 worker concurrency는 3이며 `MaxSteps`는 미지정이다. 현재 실행에는 시간 예산을 두지 않으며 토큰 감독·배분을 적용한다. Project/account concurrency와 기존 격리 슬롯을 포함한 physical capacity를 구분한다.
- 정상 owner API로 publish, E까지 scope preview/approval, coding scope와 exact candidate Gate의 profile 승인을 수행한다. Process는 trusted-local-windows로 host 사용자 권한을 가지며 OS sandbox가 아니다. Routine 명령마다 재승인을 요구하지 않고 정상 scope/profile 경계를 유지한다.
- 완료 근거는 T02–T05 Issue와 연결 PR을 따른다. 로컬 원자료 root는 `C:/work/theora-pipeline-sample-20260910/verified`이며 `evidence/verification-plan.json`, `session-config.json`, `scope-approved.json`, `completion.json`, `integration-settlements.json`, `reviews.json`, `snapshot.json`에서 적용값과 identity를 확인한다. 이 경로는 실행 지시 또는 자동 재시작 설정이 아니다.

## 원자료와 현재 자원

기존 `C:/work/igor-theora-selfhost`의 원 M9 실행 및 sample-only data의 앞선 시도는 현재 성공 샘플과 다른 실행이다. 과거 테스트 실패와 실제 미정산 effect를 구분한다. 최신 source 검증이 원 호출·workspace·계정 hold의 정산 증거가 될 수 없다.

마지막 관측의 active/quarantine 수는 PR의 인계 근거에 기록한다. 후속 실행은 실제 owner 상태를 다시 관측하며, 과거 access record의 PID·Origin·계정 준비 flag를 현재 상태로 해석하지 않는다. 인증 정보는 정상 계정 owner API만 사용하고 DB/credential 복사·token 추출·상태 seed·migration을 하지 않는다.

## Fallback checkpoint와 단일 writer

전환은 `Theora owns → paused/draining → reconciled checkpoint → released → AR owns` 순서다. Unknown이 남으면 `paused/quarantined`에서 멈춘다. 이 설계의 채택만으로 전환이 실행되지 않는다.

1. 현재 control/scope revision을 사용해 정상 `/api/flow/control` pause receipt를 받는다. Pause는 신규 admission fence이며 진행 중 effect의 종료 증거가 아니다.
2. control/scope/progress, `/api/execution/query`, `/api/development/query`로 Run·Lane·worktree·epoch·dispatch·checkpoint·target/ref와 active/draining/quarantine 상태를 관측한다. 비원자 query를 원자 snapshot으로 표현하지 않는다.
3. 원 host의 정상 종료 경로로 admission·HTTP·Tool/process를 join하고 store/lease를 닫는다. 실제 process의 exit·Wait·drain·descendant와 provider/tool effect 정산은 각각 owner receipt로 확인한다. Parent 종료·timeout·slot release만으로 무효과나 안전한 replay를 주장하지 않는다.
4. 미확정 Git publish는 정식 실행/wake의 owner reconciliation이 원 intent의 reservation·Run·target/H/M/tree에 묶인 `bridge.ReconcileIntegrationIntent`로 확인한다. Exact M/tree·정산 근거만 Flow confirmation으로 인정하고 다른/missing/symbolic ref를 blind publish로 보정하지 않는다. 사용자가 intent ID를 조합하는 단계별 복구 endpoint는 사용하지 않는다.
5. `flow.Root.SettleIntegrationReservation`의 scheduling release와 private workspace/provider effect 정산을 구분한다. 이 Git 전용 경로로 일반 `effect_unknown` 실행을 해제하지 않는다. 지원되는 owner 정산·재개 경로가 없으면 보존된 격리 상태에서 후속 수리 대상으로 남긴다.
6. Source baseline, target OID/tree, C/H/M·gate/review/publication reference, scope/control/policy/Crew/profile, effect/hold, 남은 작업·budget을 checkpoint로 넘긴다. 비밀은 제외한다. Old host의 종료·lease 해제와 이관할 모든 자원의 settled 상태를 확인한 뒤에만 다음 writer가 같은 target/workspace를 사용한다.
7. AR은 exact ref/checkpoint를 확인해 미완료 작업만 이어받는다. 이미 확인된 publication은 반복하지 않으며 AR queue mutation은 relay 소유다. AR에서 Theora로 돌아올 때도 같은 절차를 따른다. 원 M9/정규 AR 재개는 이번 마감에 포함하지 않는다.
