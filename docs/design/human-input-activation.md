# 검증한 Task 입력을 활성화한다 (human-input-activation)

공통 조회 수리 Goal 전체가 검토·착륙된 뒤 실제 데이터 사본의 활성 경로를 확인하고 Task 입력을 활성화한다.

## 0. 결과

사용자는 공통 조회 수리 Goal을 지금 등록해 전체 시작으로 병렬 처리하고, 재활성화 Task를 그 Goal의 후속에 두라고 지시했다. 이전 요청의 UI·엔진·입력 trigger 공통 원인 수리와 재활성화 전 검증 조건을 유지한다.

이 Goal은 `human-query-scope/goal-review`에 의존한다. 수리 SQL 하나가 아니라 UI·엔진·trigger의 통합 소비 계약과 근본 원인 교훈까지 Goal 전체에서 검토되어야 활성화할 수 있기 때문이다. 다른 구조 Goal 전체를 인위적 선행으로 추가하지 않는다.

완료 조건은 실제 사본에서 비트 1의 질문 조회·답 대기·입력 연결·event 기록이 정상 수행되고, 기존 원자 활성화와 초기화 연결이 검증된 공통 조회 위에 복원되며, gate·독립 리뷰를 통과한 코드가 엔진을 통해 main에 착륙한 상태다. 운영 입력 비트를 수동으로 먼저 켜지 않는다.

## 1. 부족한 것

1-1. `input-cutover-rollback`은 자동 초기화 활성화와 `ActivateTaskInputs` API를 되돌렸다. 현재 준비 상태는 의도된 동작이며 단순 비트 변경으로 복원해서는 안 된다.

1-2. 수리 Goal의 fixture·gate·Goal 리뷰 통과만으로 실제 규모의 사본 검증을 대신할 수 없다. 사용 가능한 일관된 원본 사본은 등록 프로젝트 루트 `C:/work/igor-theora`의 `.theora/evidence/human-query-scope/igor-theora-before-repair.sqlite3`(현재 5,599,129,600 bytes)이다. 원본의 실제 절대 경로는 `C:/work/igor-theora/.theora/evidence/human-query-scope/igor-theora-before-repair.sqlite3`다. 이 파일의 읽기만 명시적으로 허용하며 원본은 읽기 전용으로 사용하고 `{tmp}`의 별도 사본만 수정한다. 사본의 경로·크기·schema·현재 후보 revision을 먼저 확인한다.

1-3. 기존 `TestRestart/TaskInputsStayPrepared`와 입력 저장 계약은 준비 상태를 지킨다. 검증된 활성화라는 새 계약으로 전환할 때 원자 실패·구 writer·재Open·초기화 실패의 admission 중단을 함께 검사해야 한다.

## 2. 검증과 활성화

Task 실행자는 전체 수리 Goal이 done이고 실행 source에 수리의 통합 head가 포함됐는지 확인한다. 먼저 제공된 원본 사본을 `{tmp}`에 복사하고, 그 사본을 현재 source의 Store로 연다. 운영 DB·계정·설정·원본 사본을 수정하지 않는다. 이 관련 데이터의 읽기와 `{tmp}` 안의 진단 프로그램·복사본 생성은 이 Task의 허용된 검증 범위다. `read_file`로 SQLite binary를 읽으려 하지 말고 기존 `run` 도구와 설치된 Go·SQLite 경로를 사용한다. 새로운 제품 명령·운영 플래그·검증 래퍼·영속 readiness 상태를 추가하지 않는다.

사본의 비트만 1로 하고 대상별 질문 및 전체 snapshot, 질문 있는 tell INSERT, 답 대기, 대화 reset, advisor 답 연결, 별도 연결의 event 기록을 관찰한다. 실제 사본에 없는 질문·답 사례는 동일 사본의 독립 진단 Task/run이나 기존 fixture로 만들며 실제 provider를 부르지 않는다. 무관 이력 증가 전후의 query plan과 수행 시간, 질문·입력 신원 및 순서를 기록한다. 기존 15초 요청 경계 안에 네 HTTP 경로가 유효 JSON으로 완료되는지 기존 격리 홈·테스트 포트 fixture로 확인한다. 실제 데이터 조회와 HTTP fixture 관찰은 구분해서 보고한다. 비활성 경로의 빠른 응답이나 작은 fixture만으로 사본 검증을 대신하지 않는다.

**이 증거를 확보하기 전에는 활성화 호출·API를 복원하거나 운영 비트를 켜지 않는다.** 데이터 접근 실패·timeout·결과 차이·환경 문제는 정확한 원문과 경로를 보고하고 현재 비활성 상태를 유지한다. 접근할 수 없는데 검증됐다고 제출하지 않는다. 검사 원문은 실제 argv·cwd·exit·source revision·사본 식별을 포함해 submit.summary에 직접 제시하고 읽을 수 있는 run output 참조도 남겨 독립 reviewer가 대조하게 한다. 사본 경로만 넘겨 확인을 대신하지 않는다.

사본 검증이 통과한 뒤에만 기존 원자 활성화 API와 엔진 초기화 연결을 복원한다. 과거 전달 위치 보충과 비트 1 저장을 같은 immediate transaction으로 처리하며, 구 writer의 늦은 입력·재Open·실패 rollback을 보존한다. 이미 G-484와 수리 Goal이 고친 조회를 옛 파일 전체 복원으로 되돌리지 않는다. 해당 API와 호출의 필요한 변경만 현재 소유 파일에서 적용한다. 초기화 실패는 admission 전에 중단한다. 기존 Restart·TaskInputStorage·TaskInputDelivery·HumanQuestionInput·HumanAnswerWait 계약에 준비와 검증된 활성화 경계를 반영한다. 전체 검사는 gate가 한다.

사본 검증 이후 SQL·trigger·소비 경로·schema가 바뀌면 최종 후보로 다시 확인한다. 자동 최신화는 이 Goal의 정상 gate·독립 리뷰·병합 뒤에만 활성화 코드를 실행할 수 있다. 운영자는 실제 실행 revision·비트·네 API·입력 저장/전달과 event 기록 오류를 착륙 후 확인한다.

## 3. 제외

공통 조회 수리를 다시 구현하거나 우선순위·상한·전역 설정·보안 예외를 바꾸지 않는다. 운영 DB 복원·events 삭제·원래 Task/attempt 초기화·실제 provider를 사용한 테스트·임시 런타임 모드는 만들지 않는다.

## 4. Task

width: tasks 1 chain 1 start 0 review-deps 1

### 1. `enable-input` — 검증한 입력 전환을 복원한다

규모: production 약 30–80줄 예상. 읽기: 이 설계 §0–§3, 공통 조회 수리 설계 §0·§2–§4, DESIGN §3·§5.1–§5.3·§15.1–§15.4. 부족한 것: 1-1–1-3. §2의 실제 사본 검증을 먼저 실행하고 증거를 확보한 뒤 기존 원자 활성화와 초기화 연결을 복원한다. 검증 실패·불가이면 활성화 코드와 운영 비트를 바꾸지 않고 정확한 미해결 조건을 보고한다. source의 현재 최적화·scoped 조회는 유지한다. 기존 공개 계약에 비트 전환·구 writer·재Open·rollback·초기화 실패의 admission 중단을 검사하고 TESTS.md 및 DESIGN §5·§15를 동기화한다. Task checks는 이식 가능한 source 회귀이며, 실제 사본 관찰 원문은 별도의 완료 근거로 reviewer에게 직접 제시한다. 전체 검사는 gate가 한다.

checks: `[["go","test","./core/store","-run","^(TestTaskInputStorage|TestTaskInputDelivery|TestHumanQuestionInput|TestAdvisorFlow)$","-count=1"],["go","test","./core/engine","-run","^(TestRestart|TestHumanAnswerWait|TestAdvisorFlow)$","-count=1"]]`.

allowed: `core/engine/reset.go`, `core/engine/contracts_test.go`, `core/engine/contract_restart_test.go`, `core/engine/input_cutover`, `core/store/task_input`, `docs/core/design/05-storage.md`, `docs/core/design/15-engine.md`, `docs/core/TESTS.md`.
touches: `core/engine/reset.go`, `core/store/task_input.go`, `docs/core/design/05-storage.md`, `docs/core/design/15-engine.md`.
deps: `human-query-scope/goal-review`. 소비하는 전체 Goal 계약: 모든 공통 조회 소비자의 수리·활성 회귀·교훈이 통합 head에서 검토된 상태. switch_on_merge: false.

brief — 이유: 작은 비활성 fixture나 부분 수리만 보고 입력을 켜면 같은 장애가 재발한다. 결과: 전체 수리와 실제 사본 검증을 마친 source에서 원자 입력 전환이 복원된다. 방법: 선행 Goal 전체 리뷰와 사본 원문 검증을 먼저 확인하고 기존 API·초기화 경계만 복원한다.
