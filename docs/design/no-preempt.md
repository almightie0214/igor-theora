# 우선순위를 빈자리 배정에만 쓴다 (no-preempt)

우선순위가 바뀌거나 더 높은 순위의 Task가 준비되어도 실행 중인 Task는 자리를 양보하지 않으며, 다음 빈자리만 기존 후보 순서와 슬롯·touches 규칙에 따라 배정한다.

## 0. 결과

**원래 요청과 결정.** 사용자는 https://github.com/almightie0214/igor-theora/issues/945 의 단순화 작업에서 `simplify-exec-control`을 등록한 다음 작업을 검토하고 문제가 없으면 등록하라고 요청했다. 해당 이슈 §4의 진행 순서 2 → 1 → 4 → 9 → 8에 따라 이번 대상은 4번 `no-preempt`다. 사용자가 승인한 방향은 자리 양보 제거, 우선순위는 다음 빈자리 배정에만 사용하기다. 별도 하위 초안 이슈는 조회 결과 없었으므로 우산 이슈의 4번을 현재 코드에 맞춰 구체화한다.

**관찰 가능한 결과.**

1. 높은 순위 후보의 등록·선택·순위 변경이나 병렬 수 감소 때문에 기존 worker를 취소하거나 Task를 paused로 만들지 않는다. 실행 중 implement와 gate·review·merge 및 fix round는 기존 흐름으로 계속한다.
2. 빈자리에서 시작 가능한 후보는 기존 순서(Goal과 미완료 선행의 순위, 같은 순위의 process continued, 뒤쪽 사슬 길이, 최초 요청·등록 순서)로 고른다. 높은 순위 후보가 실제 점유의 touches에 막혔다고 아직 없는 자리를 예약하지 않는다. 빈자리에서 실행 가능한 독립 후보는 시작할 수 있다.
3. 종료 중인 worker도 실제 합류·수거 전에는 점유다. 병렬 수를 낮춰 점유가 상한을 넘으면 새 Task만 기다리고, 자연 종료로 새 상한 아래 빈자리가 생긴 뒤 시작한다. 공유 슬롯 취득·반납, 비교 쌍의 원자적 시작, 설계 발행 확인과 실행 선택 재검사는 유지한다.
4. 사용자 정지는 기존 선택 해제 → 취소 → 합류·정리 → paused 경로를 유지한다. 시작 시에는 기존 자료와 같은 attempt를 잇는다. 이미 저장된 selected paused Task도 기존 admission 대상이며 상태나 실행 선택을 일괄 수정하지 않는다.

**범위 해석.** 이 Goal의 ‘멈추지 않는다’는 우선순위에 의한 선점을 없앤다는 뜻이다. provider 오류, gate·검토 실패, 기존 예산·attempt 한도, 엔진 종료·안전한 바이너리 교체까지 없애는 약속이 아니다. 사람 답 대기 해제 뒤 다음 빈자리 우선권은 우산 이슈 6번이 새 경계를 만들 때 다룬다.

**확인 방법과 시점.**

- 검토 전: 구현자가 attempt worktree에서 아래 Task의 checks가 후보 gate를 통해 통과하도록 한다. 검토자는 후보 revision에 묶인 `Gate results:`와 테스트의 상태·run·선택 단언을 확인한다. 전체 검사는 gate가 한다.
- 설계자가 Windows 프로젝트 checkout의 main `327f9bfdcf76dc4fbfcfb0619935bb136ac22c4f`에서 checks의 두 argv를 그대로 실행했고 각각 exit 0이었다. 원문은 이 대화의 도구 결과다. 이는 변경 전 검사 실행 가능성 확인이며 변경 후 요구 동작의 통과 증거는 아니다.
- 자동 검사는 fake provider·주입 시계·채널 동기화·임시 DB로 실제 worker 유지, 자연 종료 뒤 시작 순서, 사용자 정지의 저장 상태를 확인한다. 실운영 DB·설정은 변경하지 않는다. 화면·문구·입력 장치를 바꾸지 않으므로 이 Goal의 필수 확인에 별도 사람 브라우저 조작은 없다. 착륙 후 자동 재빌드·교체는 기존 절차이며 별도 사용자 재시작을 요구하지 않는다.
- 기존 동작의 결함 수정이 아니라 승인된 스케줄링 사양 변경이므로 `defect_of`는 두지 않는다.

## 1. 부족한 것

근거는 현재 main을 직접 읽었다. 설계 저장 직전에 HEAD가 위 revision과 같음을 다시 확인했다. 사용자의 미추적 `benchmarks/frontier/`는 이 작업과 무관하며 건드리지 않는다.

1-1. **순수 admission 계산이 시작 대신 멈춤과 예약을 만들 수 있다.** `core/graph/priority.go:68-120`의 `PriorityOccupant`·`AdmissionPlan`·`PriorityAdmission`은 점유의 취소 가능 여부·시작 시각을 받아 Start·Hold·Stop을 함께 정한다. 같은 파일 `123-171`은 touches·순위·시작 시각으로 멈출 대상을 고른다. 원인은 우선순위를 후보 정렬뿐 아니라 기존 점유를 회수할 권한으로 쓰는 구조다.

1-2. **엔진이 그 계산을 사용자 정지 표시로 실행한다.** `core/engine/execution.go:132-178`은 열린 implement를 취소 대상으로 분류하고 `j.userStop = true`와 cancel을 적용한다. `core/engine/scheduler.go:162-195`는 설계 발행 확인과 이 효과를 한 ready 경로에 묶는다. `core/engine/run_control.go:11-24`의 groups·generation, `core/engine/types.go:244-254`의 started와 `349-350`의 hook, `core/engine/scheduler.go:365-381`의 launch 시각이 이 경로를 지원한다. 이 Goal은 이 중 자리 양보에만 쓰는 자료와 hook을 제거한다.

1-3. **같은 원인이 단계 재진입과 공유 한도에서도 작동한다.** `core/engine/contract_scheduling_test.go:200-253`은 gate 실패 뒤 fix implement를 우선 후보 때문에 끊어 paused로 만드는 동작을 요구한다. 같은 파일 `283-330`은 병렬 수를 4에서 2로 낮춘 뒤 높은 순위 후보를 위해 세 worker를 끊는다. `core/engine/contract_execution_test.go:286-310`도 공유 슬롯 한도를 이유로 기존 worker를 양보시킨다. 단순히 한 진입점만 막지 않고 동일한 admission 취소 소유권을 제거해야 한다.

1-4. **사용자 정지와 안전 교체를 함께 지우면 필요한 기능을 잃는다.** 재사용할 경계는 `core/engine/task_stop.go:16-39`의 선택 해제 취소, `71-110`의 합류 후 UserStopped 처리, `core/engine/execution.go:181-202`의 같은 attempt 재시작이다. `core/engine/attempt.go:216-239`는 stage 잠금과 implement 진입 wake를 갖고, `271-286`은 교체 대기의 held 구현을 처리한다. 구현 진입 wake의 현재 주석은 자리 양보만 설명하지만 stage 추적·교체 안전 판정에도 필요한 사건이므로 동작은 남기고 이유를 바로잡는다.

1-5. **기존 테스트와 현행 문서가 선점을 약속한다.** `core/graph/contracts_test.go:43-58,298-396`의 자리 양보 표, `core/engine/contracts_test.go:157-165`와 `core/engine/contract_task_stop_test.go:109-219,241-279`의 PriorityPause 전용 사례가 있다. 현행 문서의 관련 자리는 `docs/core/design/01-scope.md:27`(§1.3), `docs/core/design/04-execution.md:63`(§4.3-1), `185-194`(§4.5), `365,373`(§4.10), `docs/core/design/15-engine.md:68,123`(§15.3·§15.5), `docs/core/TESTS.md:99,110`(TaskAdmission·TaskStop)이다. 같은 Task에서 현재 규칙으로 고쳐 써야 한다.

**재사용.** `core/graph/ready.go:64-79`의 `Startable`은 실제 점유와 앞에서 고른 후보의 touches만으로 시작 목록을 고른다. `core/engine/run_control.go:157-180`은 active 없는 continued를 점유에서 빼고 후보를 정렬한다. `core/engine/compare.go:172-234`는 비교 그룹과 슬롯 수를 dispatch에서 적용한다. 이 경계들로 돌아가며 새 큐나 예약 상태를 만들지 않는다.

## 2. 빈자리 admission 한 길

1. 기존 ready·실행 선택 필터·`controlCandidates`·`orderExecution`으로 후보와 실제 점유를 구한다. 우선순위와 미완료 선행 순위 전파, continued 정렬은 바꾸지 않는다. `PriorityGroups`의 반환 계약도 이번 삭제에 필요 없이 넓혀 바꾸지 않는다.
2. 정렬된 후보에 `graph.Startable(candidates, occupied, shared)`을 적용한다. 시작에 쓸 슬롯 수는 `max(0, limit - len(occupied))`다. limit은 지금과 같이 `Deps.Slots.Available()`이 있으면 그 값을 쓰며 없으면 프로젝트 설정이다. 종료 신호를 받은 worker도 수거 전에는 점유에 포함한다.
3. `designSelection`이 슬롯 안에 들어오는 비교 그룹을 고르고, 그 Goal의 설계가 main에 발행됐는지 확인하는 기존 반복은 남긴다. 발행 확인 실패·불일치 Goal은 이번 후보에서 빼고 같은 점유와 슬롯으로 다시 계산한다. 선택 해제·슬롯 취득 거부 후 미검증 뒤 후보를 대신 dispatch하지 않는 기존 경계도 남긴다.
4. 최종 선택 목록과 빈자리 수를 기존 `startCandidates`로 보낸다. `Startable` 목록을 먼저 단순 길이로 잘라 비교 쌍을 분리하지 않는다. `compareGroups`, 선택 generation 재검사, `Take(n)`·`Give(n)`은 계속 기존 소유자가 담당한다.
5. `PriorityAdmission`·`priorityStops`·`PriorityOccupant`·`AdmissionPlan`과 엔진의 `admissionPlan`·`holdAdmission`·`priorityHoldsCurrent`를 제거한다. 호출부는 시작 목록과 빈자리 수만 전달한다. 자리 양보 전용 `control.groups`·`control.generation`, `job.started`, `beforePriorityPause`와 관련 초기화도 제거한다. 저장된 execution generation이나 비교 그룹 generation 검사는 지우지 않는다.
6. ready의 선점용 stage snapshot 잠금은 필요 없어지지만 `stageMu` 자체와 사용자 정지·run 전이·바이너리 교체의 잠금은 유지한다. `openStage`의 implement 진입 wake와 종료 wake, 캐시 유지·교체 사건도 유지하고 주석은 남은 이유만 적는다. 새로운 goroutine·타이머·재시도·DB 표·설정은 없다.

## 3. 검증과 문서 변경

**동작 검증.** 기존 `TestTaskAdmission`에 필요한 표 줄로 아래를 검사하고 별도 중복 최상위 계약을 만들지 않는다.

- 한 슬롯을 낮은 순위 구현이 사용 중일 때 높은 순위 후보를 선택·상향해도 기존 provider ctx가 취소되지 않고 Task는 running, implement run은 열린 상태, attempt와 저장 선택은 유지된다. worker가 자연 완료된 뒤 높은 순위 후보가 다른 대기 후보보다 먼저 시작한다.
- 빈 슬롯이 있지만 높은 순위 후보는 실행 중 Task의 touches에 막힌 경우, 그 후보는 기다리고 독립적인 다음 후보는 빈자리를 쓴다. 선점용 Hold가 빈자리나 touches를 미리 예약하지 않는다.
- 병렬 수를 낮춰 점유가 새 상한보다 많거나 같은 동안 기존 worker는 계속하며 새 후보는 시작하지 않는다. 자연 종료 후 실제 점유가 상한보다 작아졌을 때만 빈자리를 배정한다. 공유 슬롯 사례도 취소 대신 같은 결과를 확인하고 실제 슬롯 취득·반납 누계를 본다.
- gate 실패 후 fix implement로 돌아와도 높은 순위 후보 때문에 끊기지 않는다. fix가 끝나 같은 attempt가 완료된 뒤에 다음 후보를 시작한다. gate·검토·병합은 기존 계약 테스트가 보호한다.
- 비교 쌍의 슬롯 부족·그룹 취득 거절·선택 변경·dispatch 실패와 반환 누수는 기존 `SharedSlotReservations` 사례를 유지한다. 설계 admission 실패·hash 불일치와 fetch 중 선택 변경도 `DesignAdmissionIsolation`의 기존 검사를 유지한다.

`TestTaskStop`은 사용자 정지의 실제 합류·자료 유지·같은 attempt 재시작·마지막 시작 의도·게시 확인을 계속 검사한다. 이 테스트의 `PriorityPause` 하위 묶음과 거기에만 쓰는 fixture·주입 hook은 삭제한다. `TestTaskReadiness`의 `PriorityAdmission`·`PriorityStopOrder`·`PriorityEmptyMatchesStartable` 하위 묶음과 그 전용 fixture를 삭제하고, touches·shared paths·비교 격리·사슬 길이와 선택 순위 검사는 유지한다. 삭제 기능의 소스 문자열 부재 테스트는 추가하지 않는다. worker 유지 검사는 채널로 provider 진입과 자연 완료를 제어하고 Tick 뒤 DB 상태·run·ctx를 단언하며 sleep·음성 시간 창을 쓰지 않는다.

**현행 문서.** 구현 Task가 DESIGN §1.3, §4.3-1, §4.5, §4.10, §15.3, §15.5를 해당 장 안에서 고쳐 쓴다. §4.3-1의 설계 확인 탈락 후 재계산은 남기되 선점 취소의 stage snapshot 설명은 뺀다. §4.5는 실제 점유와 빈자리·touches·비교 그룹으로 설명한다. §4.10은 우선순위의 적용 대상을 다음 시작 후보로 제한하고 선점 paused 문단을 없애되 사용자 정지 문단은 남긴다. §15.3의 구현 진입 wake는 교체 안전 등 남은 소비자의 이유로 적고 §15.5의 상한 감소는 자연 종료로 수렴한다고 쓴다. TESTS.md의 TaskAdmission·TaskStop 문장을 같은 계약으로 맞춘다. DESIGN에 변경 경위·날짜·이 설계 파일 링크는 쓰지 않는다.

**진행 중 Goal과 경계.** `simplify-exec-control`과는 사양상 독립이다. 그 Goal의 설계 §4-1은 자리 양보를 명시적으로 제외한다(`docs/design/simplify-exec-control.md:101`). 이 Goal은 계약 번호 제거·열 삭제를 구현하지 않는다. 겹치는 production·DESIGN 파일을 touches에 적어 동시 편집을 배제하고, 어느 쪽이 먼저 착륙해도 남은 현재 동작에만 이 삭제를 적용한다. 이미 다른 Goal이 지운 분기를 되살리지 않으며 현재 사용자 정지·선택 검사를 새로 우회하지 않는다. 다른 Goal의 완료 Task나 설계는 수정하지 않는다.

## 4. 하지 않는 것

4-1. 우산 이슈 6번의 사람 답 대기·자동 재개·다음 빈자리 우선권과 paused 사유 필드. 이번에는 새로운 예외 우선권을 선구현하지 않는다.
4-2. 토큰·시간·코드 예산과 attempt 한도 제거, advisor·새 관점·명령 승인 변경.
4-3. 실행 계약·DB 열·CLI 제거와 냉기동 초기화 변경. `simplify-exec-control`의 소유다.
4-4. 우선순위 화면·문구·버튼·드래그, 정렬 키와 선행 순위 전파, 프로젝트 간 공정성 정책 변경.
4-5. 기존 paused 행·실행 선택 일괄 수정과 운영 DB·설정 변경. 사용자 정지·안전 교체·provider 실패·캐시 유지는 그대로다.
4-6. docs/wiki 편집과 과거 docs/design 파일 재작성. 위키는 정리자가 갱신하고 과거 설계는 결정 기록으로 남긴다.

## 5. Task

1. **`vacant-slots` — 자리 양보를 없애고 빈자리만 배정한다** (production 약 −200~−250줄, +50줄 이내 예상; 실제 diff로 확인) — 읽기: 이 설계 §0~§4, DESIGN §3, §1.3, §4.3-1, §4.5, §4.7, §4.10, §15.3, §15.4, §15.5. 부족한 것: 1-1~1-5.
   - 구현: §2대로 선점 판단·취소·Hold 예약과 전용 메타데이터를 걷어내고 기존 Startable·designSelection·startCandidates를 잇는다. 사용자 정지의 paused·같은 attempt 재시작과 stageMu·implement wake·안전 교체는 유지한다. DESIGN 변경 절은 §1.3·§4.3-1·§4.5·§4.10·§15.3·§15.5이며 같은 Task에서 장 안에 현재 규칙으로 고쳐 쓴다.
   - 완료 조건 테스트: `TestTaskAdmission`에서 §3의 실행 중 구현 유지와 자연 완료 뒤 우선 배정, touches 대기 후보와 독립 후보의 빈자리 이용, 병렬 수 감소·공유 슬롯의 자연 수렴, fix implement 유지, 기존 설계 admission 실패·선택 변경·비교 그룹 취득 실패·반환을 확인한다. ctx·DB Task/runs·저장 선택과 실제 슬롯 수를 단언해 응답이나 호출 순서만 보는 검사로 대신하지 않는다. `TestTaskStop`은 사용자 정지·자료·재시작·게시 확인을 유지하고 `PriorityPause` 하위 묶음 및 전용 fixture·hook을 삭제한다. `TestTaskReadiness`는 Startable·shared·비교 격리·순서를 유지하고 자리 양보 세 하위 묶음을 삭제한다. `TestExecutionSelection`, `TestTaskAttempt`, `TestRestart`, `TestRebuild`는 선택·단계·복원·안전 교체의 기존 약속을 유지한다. 최상위 계약은 삭제·개명하지 않는다. TESTS.md의 TaskAdmission·TaskStop 문장만 새 약속으로 고친다.
   - 변경 허용 경로: `core/graph/priority.go`, `core/graph/contracts_test.go`, `core/engine/execution.go`, `core/engine/run_control.go`, `core/engine/scheduler.go`, `core/engine/types.go`, `core/engine/attempt.go`, `core/engine/contracts_test.go`, `core/engine/contract_scheduling_test.go`, `core/engine/contract_execution_test.go`, `core/engine/contract_task_stop_test.go`, `docs/core/design/01-scope.md`, `docs/core/design/04-execution.md`, `docs/core/design/15-engine.md`, `docs/core/TESTS.md`.
   - touches: `core/graph/priority.go`, `core/engine/execution.go`, `core/engine/run_control.go`, `core/engine/scheduler.go`, `core/engine/types.go`, `core/engine/attempt.go`, `docs/core/design/01-scope.md`, `docs/core/design/04-execution.md`, `docs/core/design/15-engine.md`, `docs/core/TESTS.md`.
   - deps: 없음.
   - checks:
     - `["go","test","./core/graph","-run","^(TestTaskReadiness|TestExecutionSelection)$","-count=1"]`
     - `["go","test","./core/engine","-run","^(TestTaskAdmission|TestTaskStop|TestTaskAttempt|TestRestart|TestRebuild)$","-count=1"]`
   - 검토 전 의무: 위 checks가 attempt worktree의 후보 gate에서 실행되어 해당 revision의 `Gate results:`로 전달되어야 한다. 전체 검사는 gate가 한다. 구조 상한·import 방향·주입 시계·플랫폼 중립·금지 이름 규칙을 지키고 실제 검사를 실행한 원문만 보고한다. 운영 DB·설정과 다른 Goal의 결과는 변경하지 않는다.

   brief — 이유: 우선순위가 기존 구현 worker를 사용자 정지 경로로 취소하면서 시작·보류·재시작 규칙을 한 벌 더 만든다. 무엇을: 실행 중 작업은 유지하고 우선순위는 다음 실제 빈자리의 후보 순서만 정한다. 어떻게: 기존 후보 정렬·Startable·설계 발행 검사·비교 그룹 dispatch를 재사용하고 선점 계산과 취소 효과의 소유 지점을 제거한다.
