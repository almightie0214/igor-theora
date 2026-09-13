# 진행 중 업무의 누락 선행 업무 복구

이 경로는 같은 Task의 Implementer B가 실제 작업 중 누락된 선행 업무를 발견한 경우다.
B 시작 전 계획 수정이나 완료된 B의 소급 변경은 다루지 않는다. 일반 Publish의 실행 후
전체 교체 제한과 기존 conflict 복구 계약은 유지한다.

```text
B의 일부 작업 → 정산된 중단 보고 → Flow의 B 차단 완료
→ Maestro가 요청한 Conductor 설계 → 완료 설계 봉인
→ Flow의 C 등록·A→C→B 연결 변경과 적용 receipt
→ Flow의 임시 차단 해제 → 기존 scheduler가 C 실행
→ C 완료 → 같은 B가 C 결과를 받아 기존 업무 계속
→ 새 결과의 Prepare / Gate / 독립 Review / 게시 / 실제 target 확인
```

## 처리와 완료 기록

- **B 차단 완료:** Studio는 정상 native Tool/HTTP 정산과 Loop 결과를 보존한다. Bridge는
  `implementation_result.blocked`를 완료된 구현으로 취급하지 않고, 효과가 정산된 결과만
  `parked / missing_prerequisite`로 Flow에 전달한다. Flow의 기존 settlement transaction이
  NodeRun 중단, slot 해제, checkpoint와 `flow_prerequisites`의 원 B 기록을 함께 쓴다.
  미정산 효과를 차단 완료로 표시하지 않는다. 복구 위임이 없더라도 정산된 B 중단은 보존한다.
  선행 A의 Node ID는 worker에게 요구하지 않고 Flow가 정본 specification 연결에서 확정한다.
  원 worker의 summary도 중단 이유·재개 위치와 함께 전달해 Conductor가 B의 일부 완료 작업을 읽는다.
- **C 설계 완료:** Maestro는 Flow의 분석 등록 command를 통해 기존 Conductor를 일반
  scheduler/Studio 경로로 실행한다. 분석은 원 Goal/Task, B의 문제·재개 위치·checkpoint를
  읽는다. accepted proposal만 `maestro_prerequisite_designs`에 변경 ID와 함께 봉인한다.
  아직 완료되지 않은 모델 초안을 적용 자료로 저장하지 않는다. 재시작하면 원 B 차단 기록과
  기존 분석의 owner 상태/receipt를 확인한다. 완료 응답·수락 근거가 있으면 이를 회수하고,
  미정산 원격 호출은 기존 owner가 정산한 뒤 설계를 계속한다.
  source binding이 잘못된 응답은 정산된 분석 park로 보존한다. Flow는 그 실패와 효과·checkpoint를
  확인한 `RedesignRun`만 관측하고, Maestro의 좁은 재설계 명령이 기존 resume projection으로
  다음 분석 Run을 자동 준비한다. 기존 Lane·누적 계량은 이어가며 거절된 초안을 완료 설계로
  사용하지 않는다. 실행 중·미정산·자원 예산 park 또는 이미 완료된 설계는 이 권한으로 재개하지 않는다.
  최초 분석 등록 receipt는 보존한다. 완료 설계의 revision은 Flow가 accepted Run의 고정 admission에서
  조회한 값과 대조하며, 적용 시점의 현재 Graph revision 검사는 별도로 유지한다.
- **변경 적용 완료:** Flow는 exact command receipt를 먼저 조회한다. 신규 적용만 현재
  Graph revision, 원 업무 intent·위임 policy·scope, accepted Conductor 결과와 정확한 설계,
  B 및 변경 의존성 범위의 실행·효과를 검사한다. C와 연결 수정, Graph/Node projection,
  적용 완료 기록과 command receipt를 기존 Flow transaction 안에서 원자적으로 쓴다.
  C와 B는 적용 중 parked이며 적용 receipt만으로 실행하지 않는다.
- **차단 해제 완료:** Flow가 적용된 C와 B를 pending으로 되돌리고 해제 receipt를 함께
  기록한다. 이 명령은 B의 즉시 실행 허가가 아니다. C의 accepted 결과를 기다리는 기존
  dependency와 Artifact input 검사가 B admission을 제어한다.

정상 실행은 다음 peer 관측/dispatch에서 자동 진행하며 단계별 사용자 승인이나 모델의
계속 허가를 요구하지 않는다. 저장 실패 시 transaction을 rollback하고 같은 command를
재전송한다. Flow 적용 후 응답이 유실되면 Maestro는 새 설계를 만들지 않고 봉인된 command를
전송해 원 receipt를 회수한다. 같은 ID에 다른 payload는 거절한다. 별도 checkpoint framework,
중복 방지 framework, planner, scheduler 또는 step cap은 없다.

## 범위와 권한

현재 좁은 설계는 기존 **implementer** Role의 `specification`·`workspace` 입력과
`implementation` 결과 계약으로 C 하나를 구성한다. Conductor는 필요 이유, 업무, 완료 결과,
Role, 입출력, 기존 A와 B 연결을 제안한다. 모델이 임의 Node/Edge 언어를 제출하거나 Flow
정본을 수정하지 않는다. Flow는 기존 개발 graph validation/확장 저장/CAS를 재사용한다.

신규 Task 위임에 봉인된 `PrerequisiteRecovery` policy와 현재 실행 scope가 있어야 설계·적용한다.
Bridge는 실제 Task delegation, 기존 작성자의 현재 Crew 권한, Studio의 실행·계량·workspace
근거를 확인한다. policy reference 자체는 승인 evidence가 아니다. 기존 DB에는 독립 owner
table만 멱등 초기화하며 기존 Task에 새 위임을 자동 추가하거나 과거 row를 변환하지 않는다.

Goal·수용 조건·target 변경, 지원하지 않는 Role·입출력·연결과 stale revision은 적용을 거절해
B 차단을 유지한다. 추가 Tool은 Crew의 `tool.request` 허용/거부 경계를 사용한다. Maestro가
새 권한을 승인하지 않으며 위임 밖 변경은 기존 사용자 판단 경계에 남는다.

## 같은 B의 연속성

B의 원 Node·Run·Artifact·고정 입력을 덮어쓰지 않는다. 다음 Run은 기존 Flow continuation에
원 Run/checkpoint를 연결한다. 새 Graph에 봉인된 `PrerequisiteContinuation` 근거로만 C의
결과 input 하나를 추가하며, Studio는 나머지 원 input이 동일한지 검증한다.

기존 WorkSession/AdmitWorkContinuation이 같은 Agent·Role·Lane·workspace/worktree와 누적
budget 계정을 이어간다. C의 새 캡처 결과에는 실제 implementation reference와 `Resolution`
설명을 함께 보존한다. B는 새 input을 읽고 하던 업무를 계속하며 과거 Run 입력은 그대로다.
C 결과나 Maestro 결정은 Review/Gate/게시 허가를 대신하지 않는다.

검증은 정식 API/Flow/Studio/Maestro pipeline의 provider wire fixture와 owner 집중 회귀를
구분한다. wire fixture는 실제 Git/worktree·Gate·Review Node·target 경로를 실행하지만 live
외부 provider의 의미 판단 품질을 검증한 것은 아니다.
