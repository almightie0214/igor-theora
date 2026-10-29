# Task 입력을 준비 상태로 되돌린다 (input-cutover-rollback)

입력 활성화 Task의 소스 변경을 되돌려 정상 엔진을 최신화·재시작해도 Task 입력이 준비 상태를 유지한다.

## 0. 결과

사용자는 임시 교체 보류 런타임 대신 깨끗한 롤백을 먼저 하고, 구조·테스트 정리 뒤 공통 조회를 고쳐 나머지를 진행하도록 지시했다. 이 Goal은 `advisor/input-cutover`의 두 구현 commit `566e80afc4fbde667485180109279d4aa02a8760`, `c1b7831fc6339d91ee9fd73702d23767b88ffafd`의 활성화 변경을 되돌린다. `defect_of`는 `advisor/input-cutover`다. 입력 전달 준비 코드·DB·질문·사건·Task 자료는 유지한다.

완료 조건은 엔진 초기화 뒤에도 비트 0이 유지되고, 기존 준비 판본의 입력 계약과 일반 Task 실행이 동작하며, 후보 gate·독립 리뷰를 거쳐 엔진이 main에 착륙시킨 상태다. 활성화 전 검증을 건너뛴 것이 근본 조회 결함을 드러낸 원인이므로, 재시작이 검증되지 않은 입력을 켜지 않는 회귀를 기존 `TestRestart`에 남긴다. 느린 SQL 자체는 이후 공통 조회 수리 Goal에서 고친다.

## 1. 부족한 것

1-1. `core/engine/reset.go:38`의 초기화는 `ActivateTaskInputs`를 호출해 운영 롤백으로 내린 비트를 다시 1로 만든다. `core/store/task_input.go:69`의 자동 전환 API와 그 활성화 전용 검사가 이 Task에서 도입됐다. 바이너리와 DB만 되돌리면 최신 소스 재빌드로 재활성화된다.

1-2. 활성화 Task는 준비 기간 fixture·문서·TESTS.md도 바꿨다. 소스 호출만 지우고 이 계약을 그대로 두면 준비 상태와 검사가 어긋난다. 두 원본 commit의 역변경 범위를 함께 적용하되 입력 준비의 기존 계약 검사는 유지한다.

1-3. 기존 `TestRestart`는 질문·기한과 재진입을 검사하지만 입력 비트 0이 초기화 뒤 유지되는지는 명시하지 않는다. 같은 계약에 한 사례를 추가해야 활성화가 무심코 다시 연결되는 일을 잡는다.

## 2. 변경

원본 두 commit을 역순으로 되돌린 변경을 소유 지점에 적용한다. `resetTaskRuns`의 분리와 자동 활성화 호출, 이 Task만 추가한 전환 API/전용 테스트를 되돌리고 원래의 준비 fixture·설계·TESTS.md를 맞춘다. 다른 Goal의 병합, 입력 큐·trigger·기존 저장 의미, 예산 체계와 상한 파일은 변경하지 않는다. 사용자가 요청한 전체 Task 되돌림에 딸린 활성화 전용 계약 제거를 명시적으로 허용하며 준비 상태의 고유 검증을 지우지 않는다.

정상 롤백 후보에는 임시 모드·held 필드·재빌드 훅·새 플래그가 없다. 재빌드·판본 의존성·부모 교체는 원래대로 동작한다. 운영 DB 비트 0과 기록 보존은 이미 중단 경계에서 백업·검증했으며 구현자는 운영 DB를 수정하지 않는다.

## 3. 검사와 운영

기존 `TestTaskInputStorage`, `TestTaskInputDelivery`, `TestHumanQuestionInput`, `TestAdvisorFlow`, `TestHumanAnswerWait`, `TestAdvisorRun`, `TestTaskChatContext`, `TestTaskStop`, `TestRestart`를 사용한다. `TestRestart/TaskInputsStayPrepared`는 초기화 전 0이 엔진 Reset 뒤에도 0인지를 검사한다. 원본 활성화 코드를 사용하는 대조 실행에서는 이 단언이 비트 1로 실패하고 롤백 후보에서는 통과해야 한다. 전체 검사는 gate가 한다.

운영자는 gate·독립 리뷰를 통과한 정상 롤백 후보로 최초 실행을 준비한다. 후보는 기존 main의 모든 선행을 포함한 실제 commit으로 식별하며 source·실행 revision을 위조하지 않는다. 다른 Task는 선택하지 않은 상태에서 이 Goal만 엔진으로 착륙시킨다. Goal 완료 뒤 엔진이 만드는 정식 main 바이너리도 비트를 켜지 않는지 확인한다. 직접 main commit/push/merge와 이력 reset은 하지 않는다.

그 뒤 G-486 → G-484 → G-481 → G-485를 새 착수·자원 우선순위로 진행한다. 구조 정리가 끝난 코드에서 `human-query-scope` 초안의 실제 경로·검사를 다시 맞추고 공통 SQL을 수리한다. 그 수리·사본 검증이 끝나기 전 사람 입력 활성화를 복원하지 않는다. 나머지 Goal은 기존 사용자 순서와 실제 의존·독립성을 따른다. 근본 원인의 검증된 교훈과 검사 소유권도 후속 수리에 남긴다.

## 4. 제외

공통 SQL 수리, 파일 구조 변경, 검사 최적화, 새 운영 설정, 임시 런타임 모드, 입력·이력 삭제, 원래 Goal/Task의 done 기록 초기화, 예산 파일 변경은 하지 않는다. 일반 Goal 전체를 되돌리는 CLI는 미완료 `advisor` 전체를 대상으로 쓰지 않는다.

## 5. Task

width: tasks 1 chain 1 start 1 review-deps 0

### 1. `prepared-input` — 자동 입력 활성화를 되돌린다

읽기: 이 설계 §0–§4, DESIGN §3·§5.1–§5.3·§15.1–§15.4. 부족한 것: 1-1–1-3. 원본 두 구현 commit의 역변경으로 자동 입력 활성화와 딸린 전용 API·테스트·fixture·문서를 준비 상태로 되돌린다. 기존 `TestRestart`에 `TaskInputsStayPrepared` 사례를 추가해 Reset 뒤에도 비트 0을 보장한다. TESTS.md에서 이 Task가 추가했던 두 InputCutover 계약만 제거하고 기존 준비 입력 검증을 유지한다. 엔진이 되돌린 초기화·입력 저장 API를 컴파일하고 기존 사람 답·지시·재시작의 동작을 검사한다. 후보 diff는 운영자가 제공한 정상 롤백 후보 commit과 원본 역변경을 근거로 읽되 그대로 믿지 않고 실제 소유 코드와 대조한다. 전체 검사는 gate가 한다.

checks: `[["go","test","./core/store","-run","^(TestTaskInputStorage|TestTaskInputDelivery|TestHumanQuestionInput|TestAdvisorFlow)$","-count=1"],["go","test","./core/engine","-run","^(TestHumanAnswerWait|TestAdvisorRun|TestAdvisorFlow|TestTaskChatContext|TestTaskStop|TestRestart)$","-count=1"]]`.

정상 롤백 참고 후보: `c2e40515cd788dbc10d8afb7440889b2f9eef27a`.

allowed: `core/engine/blocked_input_flow_test.go`, `core/engine/blocked_input_race_test.go`, `core/engine/contract_answer_cache_test.go`, `core/engine/contract_maestro_admission_test.go`, `core/engine/contract_maestro_test.go`, `core/engine/contract_rebuild_wait_test.go`, `core/engine/fixture_test.go`, `core/engine/input_cutover_test.go`, `core/engine/reset.go`, `core/engine/role_language_contract_test.go`, `core/store/task_input.go`, `core/store/task_input_cutover_test.go`, `docs/core/TESTS.md`, `docs/core/design/01-scope.md`, `docs/core/design/04-execution.md`, `docs/core/design/05-storage.md`, `docs/core/design/12-roles.md`, `docs/core/design/15-engine.md`, `core/engine/contracts_test.go`, `core/engine/contract_restart_test.go`.
touches: `core/engine/reset.go`, `core/store/task_input.go`, `docs/core/design/01-scope.md`, `docs/core/design/04-execution.md`, `docs/core/design/05-storage.md`, `docs/core/design/12-roles.md`, `docs/core/design/15-engine.md`. deps: 없음. switch_on_merge: false.

brief — 이유: 소스 초기화가 비활성 비트를 다시 켜므로 바이너리/DB 롤백만으로는 상태가 유지되지 않는다. 결과: 정상 재시작·최신화 뒤에도 준비 상태가 유지된다. 방법: 원본 활성화 Task의 소스·딸린 계약을 함께 역변경하고 기존 재시작 계약에 회귀를 남긴다.
