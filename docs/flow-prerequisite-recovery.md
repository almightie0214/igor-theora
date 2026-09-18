# 진행 중 업무의 누락 선행 업무 복구

이 경로는 같은 Task의 Implementer B가 실제 작업 중 누락된 선행 업무를 발견한 경우다.
B 시작 전 계획 수정이나 완료된 B의 소급 변경은 다루지 않는다. 일반 Publish의 실행 후
전체 교체 제한과 기존 conflict 복구 계약은 유지한다.

```text
B의 일부 작업 → 정산된 중단 보고 → Flow의 B 차단 완료
→ 공통 Investigation에서 Conductor 조사·계획
→ Flow가 계획을 검증하고 C 등록·A→C→B 연결 변경·활성화를 원자 적용
→ 기존 scheduler가 C 실행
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
  Studio owner는 정산된 중단 시점의 정확한 HEAD와 tracked/untracked workspace 내용을 묶은 content
  identity를 함께 보존한다. 계획 적용 전 현재 owned workspace를 다시 관측해 이 identity와 다르면
  stale workspace로 거절하고 C나 Graph를 만들지 않는다.
- **C 계획 완료:** Maestro는 Flow의 공통 Investigation 등록 command를 통해 기존 Conductor를
  일반 scheduler/Studio 경로로 실행한다. 분석은 원 Goal/Task, B의 문제·재개 위치·checkpoint와
  고정 input을 읽는다. accepted `InvestigationPlan`은 source/result digest, 분석 admission revision,
  실제로 인용한 input evidence와 typed `Prerequisite` 계획을 가진다. 모델은 Flow 내부 Node ID나
  edge patch를 만들지 않는다. invalid submission, Tool 실패, owner 관측 대기와 semantic rejection은
  같은 Investigation correction/replan 경로를 사용한다. 기존 Lane·누적 계량은 이어가며 거절된
  초안을 완료 계획으로 사용하지 않는다.
- **변경 적용과 진행:** Maestro는 공통 Investigation command와 receipt만 영속한다. Flow는 exact
  command receipt를 먼저 조회하고 신규 적용만 현재 Graph revision, 원 업무 intent·위임 policy·scope,
  accepted Conductor 결과와 evidence, B 및 변경 의존성 범위의 실행·효과를 검사한다. 지원하는
  implementer/specification/implementation 관계에서 owner가 A와 B를 확정하고 C/finalizer 및 explicit
  prerequisite input을 만든다. Graph 변경, prerequisite 적용 기록, Investigation decision/command receipt,
  C와 B의 실행 가능 projection을 같은 Flow transaction에서 원자적으로 기록한다. 별도 prerequisite
  release command는 없다. B는 C finalizer의 accepted implementation input이 준비되기 전에는 dependency로
  admission되지 않는다.

정상 실행은 다음 peer 관측/dispatch에서 자동 진행하며 단계별 사용자 승인이나 모델의
계속 허가를 요구하지 않는다. 저장 실패 시 transaction을 rollback하고 같은 common command를
재전송한다. Flow 적용 후 응답이 유실되면 Maestro는 새 계획을 만들지 않고 봉인된 Investigation
command를 전송해 원 receipt를 회수한다. 같은 ID에 다른 payload는 거절한다. 별도 checkpoint framework,
중복 방지 framework, planner, scheduler 또는 step cap은 없다.

## 범위와 권한

현재 좁은 설계는 기존 **implementer** Role의 `specification`·`workspace` 입력과
`implementation` 결과 계약으로 C 하나를 구성한다. Conductor는 필요 이유, 업무, 완료 결과,
Role과 입출력을 제안한다. 모델이 임의 Node/Edge 언어, A/B identity나 Flow 정본을 제출하지 않는다.
Flow는 source 관계를 owner 기록에서 확정하고 기존 개발 graph validation/확장 저장/CAS를 재사용한다.

신규 Task 위임에 봉인된 `PrerequisiteRecovery` policy와 현재 실행 scope가 있어야 설계·적용한다.
Bridge는 공통 Investigation continuation과 동일하게 실제 Task delegation, 기존 작성자의 현재 Crew
권한, Studio의 실행·계량·workspace 근거를 확인한다. prerequisite proposal을 별도로 해석하거나
단계별 apply/release API를 조합하지 않는다. policy reference 자체는 승인 evidence가 아니다. 기존 DB에는 독립 owner
table만 멱등 초기화하며 기존 Task에 새 위임을 자동 추가하거나 과거 row를 변환하지 않는다.

현재 계약 이전에 만들어진 prerequisite row는 기존 bytes·Graph·effect·budget evidence로만 보존한다.
이를 현재 Investigation source로 투영하거나 현재 파일 상태를 과거 truth처럼 합성하지 않으며,
옛 prerequisite runner·호환 실행 분기·자동 row 보정도 두지 않는다. 현재 계약에서 실행 가능한 source는
공통 Investigation source와 exact workspace identity를 함께 기록한 현재 중단뿐이다.

Goal·수용 조건·target 변경, 지원하지 않는 Role·입출력·연결과 stale revision은 적용을 거절해
B 차단을 유지한다. 추가 Tool은 Crew의 `tool.request` 허용/거부 경계를 사용한다. Maestro가
새 권한을 승인하지 않으며 위임 밖 변경은 기존 사용자 판단 경계에 남는다.

## 같은 B의 연속성

B의 원 Node·Run·Artifact·고정 입력을 덮어쓰지 않는다. 다음 Run은 기존 Flow continuation에
원 Run/checkpoint를 연결한다. 새 Graph에 봉인된 `PrerequisiteContinuation` 근거로만 C의
결과 input 하나를 추가하며, Studio는 나머지 원 input이 동일한지 검증한다.

기존 WorkSession/AdmitWorkContinuation이 같은 Agent·Role·Lane·workspace/worktree와 누적
budget 계정을 이어간다. C의 finalizer가 만든 추가 input에는 실제 implementation reference와
sealed submission의 결과 설명·digest를 함께 보존한다. B는 이 accepted input을 읽고 하던 업무를
계속하며 과거 Run 입력은 그대로다.
C 결과나 Maestro 결정은 Review/Gate/게시 허가를 대신하지 않는다.

검증은 정식 API/Flow/Studio/Maestro pipeline의 provider wire fixture와 owner 집중 회귀를
구분한다. wire fixture는 실제 Git/worktree·Gate·Review Node·target 경로를 실행하지만 live
외부 provider의 의미 판단 품질을 검증한 것은 아니다.
