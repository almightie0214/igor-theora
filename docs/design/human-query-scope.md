# 사람 질문 조회를 Task 범위로 제한한다 (human-query-scope)

사람 질문·답 대기·입력 연결은 대상 Task의 실행 계보와 사건만 읽으며, 모든 소비 경로를 검증하고 운영 재활성화는 별도 사본 검증 뒤에 진행한다.

## 0. 결과

사용자의 처음 요청은 입력 활성화 뒤 UI와 엔진이 멈춘 원인을 수리하는 Goal 초안이다. UI·엔진·입력 trigger에 같은 원인 수정을 적용하고 human input 재활성화 전에 검증한다. 추가 승인 요청은 근본 원인의 재발 방지 교훈과 기계적 회귀 검사를 남기는 것이다. 최신 사용자 요청은 이 수리 Goal을 지금 등록하고, 기존 우선순위와 실제 의존관계로 전체 시작해 독립 작업을 병렬 처리하는 것이다. 구조 정리 Goal 전체 완료를 인위적 선행으로 추가하지 않는다. 등록되는 범위는 수리·검증이며 재활성화는 별도 Goal `human-input-activation`으로 지금 등록하고 이 수리 Goal 전체 리뷰를 선행으로 둔다. 실제 사본 검증은 그 후속 Task의 활성화 코드 변경 전 완료 조건이다. 순위를 맞추기 위해 실행 중인 작업을 중단하거나 독립 작업을 앞 Goal 전체 완료까지 세우지 않는다.

`defect_of`는 `advisor/input-cutover`다. 이 Task가 준비된 입력을 활성화했으나 실제 이력이 있는 DB에서 사람 질문 조회가 완료되지 않아 활성 입력의 UI·실행 계약을 사용할 수 없었다. 활성화 자체를 폐지하거나 질문·전달 의미를 변경하는 Goal이 아니다.

완료 상태:

1. 단일 Task·run·질문을 아는 호출은 전체 프로젝트 run을 먼저 귀속시키지 않는다. 대상의 루트 소유 Task를 먼저 정하고 그 계보와 관련 note만 읽는다. 무관 Task의 run·대형 요청 payload가 늘어도 대상 조회의 탐색 범위가 전체 이력으로 확장되지 않는다.
2. `HumanQuestions`, `HasHumanQuestion`, `BeginAnswerWait`, `TaskAnswerWait`, `AnswerWaitInput`, `AdvisorSources`, advisor 결과 입력 연결, Task 질문 표시·대화 reset, `operator_message` trigger가 같은 소유권·현재 실행 판정을 유지한다.
3. 최초 미답 질문 seq, Retry 뒤 attempt 번호 재사용, 새 prepare, 지연 자식 완료, lane·형제 제외, 같은 실행의 round·stop/start·재Open, 저장 실패의 전부 rollback이 기존과 같다. 질문 없는 tell·blocked tell·입력 비활성 상태도 유지한다.
4. 후보 gate와 독립 리뷰가 통과하고 운영자의 DB 사본 검증까지 완료되기 전에는 운영 입력을 다시 켜거나 활성화 코드를 가진 최신 바이너리로 운영을 전환하지 않는다. 실제 사본 검증은 구현자에게 접근 불가능한 파일을 필수 checks로 넘기지 않고 운영자가 맡는다 (§4).
5. 이 Goal의 코드 완료는 scoped 조회와 활성 fixture 회귀·gate·독립 리뷰·main 착륙으로 판정한다. 실제 사본의 네 API·입력 저장/전달·답 대기·재시작과 이벤트 기록 관찰은 후속 재활성화 Task가 코드 복원 전에 확인하고, 운영자가 착륙 뒤 실제 실행 판본과 입력 상태를 확인한다. 그 관찰을 실행하지 않고 운영 성능이나 재활성화가 완료됐다고 쓰지 않는다. API 정상만으로 엔진 쓰기 경로 완료를 대신하지 않는다.

검증 소유: 구현자는 기존 임시 DB·scripted provider 기반 회귀 검사를 보강하고, 엔진은 후보 gate·독립 리뷰·병합을 맡는다. 운영자는 운영 DB를 직접 테스트하지 않고 일관된 사본에서 활성 경로의 결과·질의 범위·수행 시간을 확인한다. 설계 작성 단계의 측정과 실행 이후 검증을 구분해 기록하며, 실행하지 않은 검사나 성능 개선을 성공으로 쓰지 않는다.

## 1. 부족한 것과 원인

1-1. `core/store/runs.go:221`의 `attributedRunsSQL`은 모든 루트에서 `run_owners`를 만든다. `core/store/human_question.go:22`의 `humanExecutionSQL`이 이를 먼저 계산하며 root마다 retry note의 JSON과 prepare 경계를 판정한다. `HumanQuestions`의 Task 조건은 최종 SELECT에만 있다 (`:60`). 관련 Task를 알면서도 전역 계보·무관 사건을 먼저 계산하는 책임 배치가 원인이다.

1-2. `cmd/theora/console_snapshot.go:376`은 각 Task마다 `consoleTaskQuestions`를 호출한다. `cmd/theora/console_inbox.go:234`의 소비자는 같은 Store 조회를 쓴다. 활성화로 전역 계산이 Task 수만큼 반복된다. UI만 생략·캐시하거나 질문을 숨기면 원인과 엔진 쓰기 경로는 남는다.

1-3. `core/store/task_input_wait.go:20,45,66,88`과 `core/store/advisor_flow.go:68`은 같은 전역 실행 CTE를 쓴다. `BeginAnswerWait`의 일부 조회는 immediate writer transaction 안이다. `core/store/task_chat.go:49`와 `core/store/design_checkpoint.go:69`도 미답 질문 판정을 같은 SQL에 의존한다. 특정 run·대화가 이미 있는 진입점까지 공통 수정해야 한다.

1-4. `core/store/task_input.go:9`의 `task_inputs_add` trigger는 새 event의 Task가 알려진 상태에서도 전역 `humanQuestionsSQL`을 먼저 만든다. `core/store/advisor.go:187`의 advisor 결과 입력 연결도 대상 부모 run이 있는데 전역 귀속을 만든다. 읽기만 고치면 같은 원인이 writer 잠금과 event/입력의 원자 저장에 남는다. 기존 trigger 재설치와 구 연결·재Open 계약을 재사용한다.

1-5. `core/store/human_question_test.go:15`, `human_question_execution_test.go:13,125`, `advisor_flow_test.go:16`, `task_input_test.go:18`은 질문 순서·실행 경계·원자성을 이미 검사한다. 무관 Task 이력 증가 시 대상 질의의 계획과 처리 범위를 검증하는 사례는 별도로 필요하다. 기존 공개 계약 안의 하위 사례에 추가하고 같은 성공/실패를 다른 이름으로 복제하지 않는다.

1-6. 정식 소스 롤백 Goal `input-cutover-rollback`은 완료됐고 현재 엔진 초기화에는 자동 입력 활성화 연결이 없다. 기존 활성화 코드를 복원하면 다른 Goal 완료에 따른 정상 재빌드로도 입력이 다시 켜질 수 있다. 전체 시작은 운영자의 후속 Task 선택 시점에 의존하는 검증 장벽이 아니므로 이 Goal에는 재활성화 Task를 넣지 않는다. 코드 수리와 실제 사본 검증을 구별하고, 재활성화는 별도 등록 경계로 유지한다.

관측 구분: 이전 진단은 5.6GB DB 사본에서 `consoleTasks → consoleTaskQuestions → HumanQuestions`가 90초 안에 끝나지 않고 CPU 대부분을 썼다고 보고했다. 이 초안 세션은 해당 CPU 측정을 재실행하지 않았다. 직접 보존된 롤백 증거는 `.theora/evidence/task-input-rollback-20261029-044634/`의 API 결과·DB 전후 비교다. 비활성 상태의 빠른 API 응답은 활성 조회 수리의 성능 증거가 아니다.

## 2. Task 소유 범위에서 시작하는 조회

공통 판정의 소유자는 `core/store`로 유지한다. 알려진 Task ref는 값 바인딩으로 루트 선택에 먼저 반영한다. run으로 들어오면 그 run에서 부모를 따라 실제 루트 소유 Task를 찾고 같은 Task의 실행 계보로 제한한다. 자식의 빈 goal/task 열이나 lane 자체의 표기를 Task 소유권으로 오인하지 않는다. 필요한 자손을 내려갈 때도 그 루트 범위를 유지한다. ID 목록을 Go로 전부 가져와 반복 조회하지 않는다.

retry 경계와 prepare의 새 실행 여부는 대상 Task의 후보 run·note를 먼저 고른 뒤 계산한다. `events_run_kind`, `runs_task`, 기본키와 기존 인덱스를 우선 사용한다. prepare를 무조건 가장 최근 하나로 잘라 interrupted-only 준비를 새 실행으로 오인하거나, attempt만으로 오래된 질문을 되살리지 않는다.

질문·기한·advisor 원천은 같은 범위의 판정을 재사용한다. 조회 결과의 순서와 누락/오류를 보존한다. 대화 reset은 해당 chat의 Task와 질문 출처를 먼저 정하고 일반 설계 대화에는 Task 질문 계보를 만들지 않는다. advisor 답 연결도 부모의 루트 귀속을 제한된 범위에서 구한다.

trigger는 `NEW.run_id`의 소유 Task를 기존 쓰기 transaction 안에서 확정한다. 그 Task의 가장 작은 미답 질문과 입력 연결을 같은 event INSERT에서 계산한다. 질문 해소와 event/입력 저장을 transaction 밖의 선조회로 갈라놓지 않는다. 기존 `ensureTaskInputs`의 정의 비교·재설치를 사용하며 이미 열려 있는 구 writer의 성공 INSERT에도 새 판정이 적용돼야 한다. 원천 unique·멱등성과 실패 시 event/입력 동시 rollback을 유지한다.

`attributedRunsSQL`의 다른 소비자인 프로젝트 전체 사용량·시도 집계는 실제로 전체 집합을 요구한다. 그 의미를 단일 Task로 잘라내지 않는다. 공통 함수를 바꾸면 이 소비자들의 귀속·사용량 결과도 기존 검사로 확인한다. 대상 Task 조회에는 전역 helper를 그대로 호출한 뒤 마지막 WHERE만 붙이는 우회를 남기지 않는다.

UI의 Store 호출은 같은 수리를 받는다. 대상별 조회를 고친 후에도 전체 snapshot의 Task 수 반복 비용이 남는지 실제 사본으로 확인한다. 추가 최적화가 필요하면 기존 Store 소유자에서 후보를 제한하며 UI 전용 캐시·별도 빠른 질문 판정·임의 질문 상한을 만들지 않는다.

## 3. 검증

### 3.1 저장소 회귀와 처리 범위

기존 `TestHumanQuestionInput`, `TestTaskInputStorage`, `TestTaskInputDelivery`, `TestAdvisorFlow`, `TestTaskQuestionStorage`의 소유 사례에 보강한다. 각 검증은 한 소유 위치에서 실행하고 `docs/core/TESTS.md`를 그 책임에 맞춘다.

- 같은 Task의 질문 2개·답 1개, 다른 Task의 더 작은 seq, retry로 재사용된 attempt 번호, interrupted-only prepare와 실제 새 실행 prepare, 늦게 끝난 옛 자식, 자기/이전 루트·lane와 진행 중 형제, 질문 없는 일반 tell을 구별한다.
- 비트 0/1, 이미 열린 writer·재Open, 입력 먼저 도착, 본 요청 뒤 기한 종료, stop/start·같은 round/다음 round·같은 대화 reset을 확인한다.
- event INSERT·입력 연결·질문 표시·대화 reset의 실패를 기존 실패 주입 경계에서 검사한다. 중간 상태가 남지 않고 다른 연결의 재조회에도 같은 결과여야 한다.
- 작은 대상 Task를 고정하고 무관 Task의 root·자식·retry note·큰 model_request 이력을 추가한다. 결과 불변과 실제 production 질의의 `EXPLAIN QUERY PLAN`을 함께 확인한다. Task/run 후보가 제한되기 전에 전역 root 집합을 물질화하거나 무관 events를 JSON 순회하는 계획은 실패다. 자식 탐색용 자동 인덱스를 만들기 위해 전체 runs를 다시 읽는 계획도 함께 확인하며, 그런 경우에만 기존 schema 보충 경계에 필요한 parent_run 인덱스를 추가한다. 작은 fixture의 벽시계 timeout만으로 범위 제한을 증명하지 않는다.
- trigger와 일반 조회, writer transaction의 조회도 같은 범위 검사를 받는다. WHERE 문자열의 존재만 검사하거나 별도 빠른 테스트용 SQL로 production 질의를 대신하지 않는다. 새 SQL 계측 프레임워크나 임의 비용 상한을 만들지 않는다.

### 3.2 UI·엔진 통합

`TestConsoleInbox`, `TestConsoleData`, `TestConsoleScreen`에서 활성 사람 질문을 가진 임시 프로젝트와 무관 이력을 함께 만든다. projects/snapshot/project-board/usage와 받은편지함의 질문 신원·최소 seq·출처가 일관돼야 한다. 질문이 없는 Task와 다른 프로젝트의 상태는 변하지 않는다.

`TestHumanAnswerWait`, `TestAdvisorFlow`, `TestTaskChatContext`, `TestTaskStop`, `TestRestart`의 scripted provider·가짜 시계·채널 경계를 재사용한다. 대기/답/지시/재Open 뒤 다음 실제 본 요청에 입력이 한 번 전달되고, 요청 저장 실패에는 모델을 보내지 않으며, unrelated Task의 event 기록이 완료되는지 확인한다. 실제 provider 호출이나 sleep/polling으로 테스트를 만들지 않는다.

전체 검사는 gate가 한다. 아래 checks는 등록 직전 현행 main에서 같은 argv로 exit 0을 직접 확인해야 한다. 등록 준비 시 이 명령들의 현행 main 실행 원문과 exit를 증거에 남기며, 실패하면 원인을 해결하기 전 등록하지 않는다. 후보 gate의 revision에 묶인 원문만 독립 리뷰 근거로 쓴다.

## 4. 등록·병렬 실행과 재활성화 전 검증

정식 소스 롤백은 이미 main에 착륙했고 입력 비트 0이 유지된다. 사용자는 이 수리 Goal을 지금 등록하고 프로젝트 전체 시작으로 병렬 처리하라고 승인했다. 기존 우선순위의 상대 순서와 실제 deps·touches·슬롯을 유지한다. 상위 Goal 전체 완료를 임의의 선행으로 추가하지 않는다. 원래 실행 중인 작업을 우선순위 때문에 중단하지 않는다.

1. `task-scope`는 기존 공통 Store 소유자에서 SQL·trigger·advisor/대화 경로를 수리한다. 구조 정리와 실제로 같은 파일을 바꾸면 기존 touches 충돌 판정과 엔진의 동기화·충돌 round로 처리한다. 이동한 파일·선언을 수정해야 하면 실제 소유 경로를 찾아 결정 기록과 함께 반영한다.
2. `boundary-checks`는 첫 Task가 착륙한 Task 범위 판정을 소비해 기존 fixture의 활성 UI·엔진·writer 경계를 검증하고 교훈을 남긴다. 운영 DB 사본 제공이나 별도의 운영자 선택을 이 Task의 필수 checks로 요구하지 않는다. 전체 시작으로 선택돼도 앞 Task의 진짜 계약이 착륙하기 전 실행되지 않게 deps를 유지한다.
3. 이 Goal에는 `enable-input`을 등록하지 않는다. 따라서 이 Goal과 프로젝트 전체 시작이 완료돼도 자동 활성화 연결을 복원하지 않는다. native gate·독립 리뷰·Goal 전체 리뷰의 통과와 운영자가 수행하는 실제 DB 사본 검증은 서로 다른 증거다.
4. 운영자는 검증된 실제 source/candidate로 일관된 운영 DB 사본에서 비트 1을 켜고 대상별 질문 결과·전체 snapshot·질문 있는 tell INSERT·답 대기·대화 reset·advisor 답 연결·별도 연결의 event 기록을 검증한다. 운영 자격·DB를 테스트에 쓰지 않는다. 원래 재현과 같은 호출·입력, 무관 이력 증가 전후 plan·수행 시간과 네 API의 기존 15초 요청 경계 내 JSON 응답을 candidate revision과 함께 남긴다. 비활성 경로의 빠른 응답으로 이를 대신하지 않는다.
5. 사용자 요청에 따라 별도 재활성화 Goal `human-input-activation`을 지금 등록하고 `human-query-scope/goal-review`를 선행으로 둔다. 전체 수리·회귀·교훈의 통합 검토가 끝나기 전에는 후속이 시작되지 않는다. 후속 Task는 실제 사본 검증을 먼저 마치고 원문을 제시한 뒤에만 기존 원자 전환·실패 rollback·초기화 admission 경계를 복원해야 한다. SQL·trigger·소비 경로·schema가 사본 검증 뒤 바뀌었으면 최종 후보로 다시 검증한다.

실행하지 않은 검사·성능 개선·재활성화를 완료로 쓰지 않는다. 원문과 후보 revision을 `.theora/evidence/human-query-scope/`에 남긴다. 구현자는 source의 fixture 검사를, 후속 재활성화 Task는 제공된 원본의 임시 사본 검증과 코드 복원 전 경계를 소유하고 운영자는 실제 전환 상태를 확인한다. main 직접 commit/push/merge는 하지 않는다.

## 5. 제외

DB/이력 삭제·VACUUM, 새 표·캐시·connection pool, 타임아웃·질문/이력 상한 증액, 질문 숨김·실행 경계 단순화, 사용량 전체 집계의 의미 변경은 하지 않는다. 검증된 원인·반례·검사 소유권은 Task 2의 교훈 문서에 남긴다. 기존 인덱스로 좁힐 수 없다는 실제 plan 근거가 있을 때만 소유 조회에 필요한 인덱스와 schema 보충을 같은 Task에서 수정한다. G-484의 Open/통계·다른 알림 최적화, G-486의 검사 중복 제거, G-485의 파일 구조 개편은 각각의 Goal에 남긴다.

## 6. Task

width: tasks 2 chain 2 start 1 review-deps 0

### 1. `task-scope` — 사람 입력 조회의 탐색 범위를 좁힌다

규모: production 약 220–300줄 예상. 읽기: 이 설계 §0–§5, DESIGN §3·§5.1–§5.4·§7.3·§15.4·§20.11. 부족한 것: 1-1–1-5. §2의 대상 Task/루트 선행 선택을 공통 Store 판정과 모든 사람 입력 소비자에 적용한다. trigger·advisor 답 연결·Task 대화 reset도 같은 원인에서 고친다. 전역 집계를 잘라내지 않고 기존 귀속 의미를 유지한다. 검증은 §3.1의 기존 공개 계약에 무관 이력 증가·실행 경계·원자 rollback·구 writer/재Open·질의 plan 사례를 보강한다. 구현 전에 같은 공통 SQL을 호출하는 경로를 다시 조사하고 누락된 같은 원인 경로는 결정 기록과 함께 포함한다. 약 300줄을 넘는 별도 책임이 드러나면 무조건 국소 수정하지 않고 Task 경계를 재검토한다. DESIGN §5와 TESTS.md의 소유 검증을 함께 고친다. 전체 검사는 gate가 한다.

checks: `[["go","test","./core/store","-run","^(TestHumanQuestionInput|TestTaskInputStorage|TestTaskInputDelivery|TestAdvisorFlow|TestTaskQuestionStorage)$","-count=1"]]`.

allowed: `core/store/human_question`, `core/store/task_input`, `core/store/task_chat`, `core/store/design_checkpoint`, `core/store/advisor`, `core/store/runs.go`, `core/store/schema.sql`, `core/store/store.go`, `docs/core/design/05-storage.md`, `docs/core/TESTS.md`.
touches: `core/store/human_question.go`, `core/store/task_input_wait.go`, `core/store/task_input.go`, `core/store/task_chat.go`, `core/store/design_checkpoint.go`, `core/store/advisor_flow.go`, `core/store/advisor.go`, `docs/core/design/05-storage.md`.
deps: 없음. switch_on_merge: false.

brief — 이유: Task를 이미 아는 읽기와 writer가 전역 run/event를 먼저 계산해 같은 병목을 만든다. 결과: 필요한 계보와 사건만 읽고 질문·전달·실행 경계의 기존 결과를 유지한다. 방법: Store의 현재 실행 판정과 trigger의 후보 선택을 같은 소유 지점에서 고친다.

### 2. `boundary-checks` — 활성 사람 입력의 통합 경계를 검증한다

규모: production 추가 없음 예상. 읽기: 이 설계 §0·§2–§5, DESIGN §3·§4.3-2·§4.5–§4.7·§15.1–§15.4·§18.5–§18.8·§19.1–§19.3·§20.11. 부족한 것: 1-2·1-3·1-5·1-6. `task-scope`가 착륙한 Store의 Task 범위 현재 실행 판정을 소비해 §3.2의 기존 UI/엔진 계약을 보강한다. 이 Task는 전체 시작으로 선택할 수 있으며 실제 선행의 scoped Store 계약을 기다린다. 사본 검증은 후속 human-input-activation Task의 코드 복원 전 완료 조건으로 수행한다. 구현자 checks는 저장소 fixture만 쓰며 운영 DB·숨은 사본 경로를 요구하지 않는다. 후보 gate·독립 리뷰와 자동 goal-review 뒤 후속 재활성화 Task의 사본 검증·코드 복원 전 조건을 OPERATOR-BRIEF의 사용 확인에 연결한다. source/runtime의 포함 관계와 재활성화 전 검증 순서를 DESIGN §15에 현행 계약으로 반영하고 사건 날짜·측정 이력은 넣지 않는다. 사용자 추가 요청에 따라 수리로 검증된 근본 원인과 재발 방지 교훈을 docs/solutions/performance/task-scoped-human-input.md에 남긴다. OFF 경로의 작은 fixture 통과를 활성화 준비로 오인한 이유, 늦은 Task 필터와 전역 재귀/상관 JSON의 비용 증폭, UI·writer·trigger의 같은 원인, DB 비트와 자동 재빌드까지 포함하는 rollback 경계, 이 문제를 다시 잡는 각 기존 테스트의 소유 위치를 기록한다. 미검증 성능 수치나 단순한 주의 문구로 끝내지 않고 활성 경로·무관 이력 증가·원자 저장 회귀가 기존 검사에서 실패하도록 연결한다. 새 역할·운영 설정·readiness 비트·검증 래퍼는 만들지 않는다. 전체 검사는 gate가 한다.

checks: `[["go","test","./core/engine","-run","^(TestHumanAnswerWait|TestAdvisorRun|TestAdvisorFlow|TestTaskChatContext|TestTaskStop|TestRestart)$","-count=1"],["go","test","./cmd/theora","-run","^(TestConsoleInbox|TestConsoleData|TestConsoleScreen)$","-count=1"]]`.

allowed: `core/engine/answer_wait`, `core/engine/advisor_flow_test.go`, `core/engine/advisor_test.go`, `core/engine/task_chat_context_test.go`, `core/engine/task_input_restart_test.go`, `core/engine/contract_task_stop_test.go`, `core/engine/contract_restart_test.go`, `cmd/theora/console_inbox_contract_test.go`, `cmd/theora/console_inbox_dismiss_contract_test.go`, `cmd/theora/console_project_data_contract_test.go`, `cmd/theora/screen_rows_contract_test.go`, `docs/core/design/15-engine.md`, `docs/core/OPERATOR-BRIEF.md`, `docs/core/TESTS.md`, `docs/solutions/performance/task-scoped-human-input.md`.
touches: `docs/core/design/15-engine.md`, `docs/core/OPERATOR-BRIEF.md`, `docs/solutions/performance/task-scoped-human-input.md`.
deps: `task-scope`. 소비 계약: 첫 Task가 수정한 Store의 Task별 현재 실행·미답 질문·원자 입력 연결 동작. switch_on_merge: false.

brief — 이유: 단일 조회가 빨라져도 UI·대기·입력 writer와 운영 교체의 경계를 함께 확인하지 않으면 같은 장애를 다시 활성화할 수 있다. 결과: 모든 소비자가 같은 질문/답을 유지하고 운영 재활성화 전에 필요한 활성 소비 계약과 교훈이 검증된다. 방법: 기존 임시 DB·scripted provider·HTTP 계약에 활성 소비 회귀를 보강하고 별도 재활성화의 사본 검증 경계를 문서화한다.
