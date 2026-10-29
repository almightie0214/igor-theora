# Task 범위 사람 입력 조회: 활성 경로와 저장 경계를 함께 검증하기

## 문제와 놓친 전제

사람 입력이 꺼진 상태의 빠른 화면과 작은 임시 DB의 기능 검사만으로 활성화 준비를 판단하면, 실제 활성 질문 조회와 writer의 비용을 검사하지 못한다. `HumanQuestions`는 `task_inputs_active=0`이면 질문 SQL을 실행하지 않고 반환한다. 비활성 API가 빨랐다는 사실은 활성 계보 조회가 끝난다는 증거가 아니다. 작은 DB에서는 전역 계산도 완료되므로 질문 순서만 확인하는 테스트는 탐색 범위 결함을 구별하지 못한다.

결함의 원인은 UI 렌더링이나 질문 수가 아니라 **소유 Task를 이미 아는 호출에서 전역 실행 귀속을 먼저 계산한 책임 배치**다. 전역 `attributedRunsSQL`로 모든 root의 `run_owners`를 만든 다음 최종 SELECT에 Task 조건을 붙이면, 반환 행은 작아도 재귀와 retry note·prepare 경계 판정은 무관 실행까지 읽는다. root마다 상관 JSON 조회를 하고 큰 요청 이력이 섞인 events를 넓게 탐색하면 읽기 비용이 증폭된다. snapshot이 Task마다 같은 질문 조회를 반복하면 프로젝트 전체에서는 그 비용이 다시 반복된다.

이 문서는 소스와 저장소 회귀 검사가 드러내는 원인·해결·소유권을 기록한다. 실제 운영 사본의 수행 시간이나 성능 개선 배율은 측정하지 않았으며 그 수치를 제시하지 않는다. fixture의 실행 시간 역시 운영 DB 응답 시간의 보장이 아니다.

## 한 소유 지점에서 고친 범위

`core/store/runs.go`의 `scopedRunsSQL`은 `target_task`를 먼저 고정하고 `runs_task`로 root 후보를 제한한 뒤 자손을 따라간다. run으로 들어오는 호출은 `runTaskSQL`로 해당 run의 기본키에서 부모를 따라 루트 소유 Task를 구한다. lane의 예약 goal/task 열은 저장 위치이지 실제 소유 Task가 아니다. `runs_parent` 인덱스는 자손 탐색용 자동 인덱스를 만들기 위해 전체 runs를 다시 읽지 않게 하며, 기존 DB의 Open에서도 보충한다.

`core/store/human_question.go`의 `humanExecutionSQL`·`humanQuestionsSQL`은 제한된 계보 안에서 기존 retry·prepare 판정과 미답 질문 순서를 유지한다. attempt 번호는 Retry 후 재사용되므로 attempt만 비교하거나 최신 prepare 하나로 자르면 안 된다. interrupted-only 준비, 같은 실행의 round·stop/start·재Open은 질문·기한을 유지하고, 실제 새 실행과 폐기된 root의 늦은 자식 완료는 옛 질문을 되살리지 않는다.

같은 원인은 읽기뿐 아니라 writer에도 있었다. 다음 소비자가 동일한 Store 판정을 사용한다.

| 경계 | 소유 위치 | 유지해야 할 효과 |
| --- | --- | --- |
| UI Task 행·상세·받은편지함 | `cmd/theora/console_snapshot.go`, `console_inbox.go` → `HumanQuestions` | 같은 질문 신원·seq 순서·출처를 표시하고 최소 seq에 답한다. |
| 질문 유무·대기 시작·기한·답 후보 | `core/store/task_input_wait.go` | 현재 소유 실행의 질문을 찾고 같은 질문의 절대 기한을 재사용한다. immediate writer 안의 조회도 제한한다. |
| 검토자 원천·결과 입력 | `core/store/advisor_flow.go`, `advisor.go` | 이전 root·lane와 현재 부모의 허용된 원천만 잇고, 결과와 입력을 함께 저장한다. |
| 질문 표시·대화 reset | `core/store/task_chat.go`, `design_checkpoint.go` | 연결된 Task의 현재 미답만 재활성화하고 checkpoint·문맥 판본과 원자 저장한다. 일반 설계 대화에 Task 계보를 만들지 않는다. |
| `operator_message` 입력 연결 | `core/store/task_input.go`의 `task_inputs_add` | `NEW.run_id`에서 소유 Task를 구한 뒤 최소 미답을 **event INSERT와 같은 transaction**에서 답 입력에 연결한다. |

trigger는 `ensureTaskInputs`의 정의 비교·재설치 경계에서 갱신하므로 이미 열린 writer와 재Open writer도 같은 판정을 쓴다. UI 전용 캐시·질문 숨김·조회 생략·질문 상한은 writer 병목을 고치지 못한다. 질문 선조회와 입력 INSERT를 transaction 밖으로 나누면 비용을 줄이더라도 답 신원·원자성을 잃는다. 프로젝트 전체 사용량·시도 집계는 전역 귀속이 필요한 별도 소비자이므로 Task 하나로 잘라내지 않는다.

## 이 문제를 다시 잡는 기존 계약

새 테스트 계약이나 계측 프레임워크를 만들지 않고 기존 top-level 계약의 사례를 보강한다. 아래 표의 실패 조건은 코드 모양이 아니라 결과·실제 production 질의 계획·영속 저장 경계에 대응한다. 전체 계약 목록의 정본은 [TESTS.md](../../core/TESTS.md)다.

| 소유 계약과 파일 | 판별 입력·실패 조건 |
| --- | --- |
| Store `TestHumanQuestionInput` — `core/store/human_question_scope_test.go` | 작은 대상 Task·더 작은 다른 Task 질문 seq를 고정한 채 무관 root·중첩 자식·retry note·큰 `model_request` 이력을 단계적으로 늘린다. 질문·기한·답 후보의 결과가 바뀌거나, 실제 목록/유무/wait writer/질문 표시/reset/trigger INSERT의 `EXPLAIN QUERY PLAN`이 재귀 전에 Task 후보를 제한하지 않거나 전체 사건 scan·자동 자식 인덱스를 사용하면 실패한다. 작은 fixture timeout만으로는 이 결함을 잡지 못한다. |
| 같은 계약 — `core/store/human_question_test.go`, `human_question_execution_test.go` | 질문 2개·답 1개의 순서, 구 trigger 교체 뒤 이미 열린 writer·재Open·중첩 자식의 소유권, 실제 Retry→AttemptStarted 번호 재사용·새 prepare·늦은 자식 완료와 실행 연속성을 검사한다. 답 INSERT 실패 시 별도 연결에서도 source event·Task mutation·입력이 남거나 질문이 사라지면 실패한다. |
| Store `TestTaskInputStorage` — `core/store/task_input_test.go`, `task_input_wait_test.go` | 비트 0/1·구 writer·백필과 입력 연결·대기 기록을 검사한다. 입력 연결 실패에 event가 남거나 실패한 대기의 기한이 남으면 실패한다. 요청 위치 보충은 후보 Task의 첫 literal만 소비 근거로 삼고 무관 큰 요청 이력의 JSON을 읽지 않아야 한다. |
| Store `TestTaskInputDelivery` — `core/store/task_input_delivery_test.go` | 본 요청 저장과 소비 표식 갱신 각각의 실패를 주입한다. 요청/소비의 중간 상태, 다른 Task 입력 소비, 이중 소비, 재Open 뒤 저장 원문 유실은 실패다. |
| Store `TestAdvisorFlow` — `core/store/advisor_flow_test.go` | 무관 이력 뒤 원천 결과 불변과 실제 원천 조회·기존 요청 재사용·답 INSERT 계획을 검사한다. 중첩 lane 답이 루트 Task로 연결되지 않거나 입력 INSERT 실패에 run 종료·사용량·결과 note·입력 일부가 별도 연결에 남으면 실패한다. |
| Store `TestTaskQuestionStorage` — `core/store/task_chat_test.go` | 현재 미답/기답/폐기/다른 Task·종류를 구별한다. 표시·질문 재활성화·마지막 대화 갱신 실패에 표식·checkpoint·판본 일부가 남거나 오래된 요약이 reset을 덮으면 실패한다. |
| 엔진 `TestHumanAnswerWait`, `TestRestart`, `TestTaskStop` — `core/engine/answer_wait*_test.go`, `contract_restart_test.go`, `contract_task_stop_test.go` | 무관 계보·더 작은 다른 Task 질문 seq가 있는 활성 입력에서 실제 Tell/trigger·본 요청의 답 블록 한 개·영속 기한·다음 dispatch와 대기 중 별도 writer의 event commit을 관찰한다. 실제 Store Close/Open 뒤에도 질문과 기한을 잇는다. 대기/만료/답/stop·start/재시작이 질문·attempt·round·worktree를 버리거나 기한을 늘리거나 답으로 user_stop·선택 해제를 풀면 실패한다. 준비 비트 0은 Reset 뒤에도 0이어야 한다. |
| 엔진 `TestAdvisorRun`, `TestAdvisorFlow` — `core/engine/advisor_test.go`, `advisor_flow_test.go`, `advisor_lifetime_test.go` | scripted provider의 실제 요청·결과와 자식 합류를 관찰한다. 검토자 지연 중 무관 Task의 기록 완료를 기다려 독립 진행을 확인하며, 다른 Task 원천 혼입·확정 결과의 재판정·입력 중복/유실은 실패다. |
| 엔진 `TestTaskChatContext` — `core/engine/task_chat_context_test.go` | reset 뒤 실제 설계자 본 요청에서 현재 미답의 Task·질문 seq·원문과 자료 분류를 확인한다. 미답 원문·seq·오염 정보가 빠지거나 기답/폐기 질문 원문이 reset 뒤 되살아나면 실패한다. |
| UI `TestConsoleInbox`, `TestConsoleData`, `TestConsoleScreen` — `cmd/theora/console_inbox_contract_test.go`, `console_project_data_contract_test.go`, `screen_rows_contract_test.go` | 활성 임시 프로젝트의 질문·다른 Task/프로젝트·질문 없는 Task와 무관 이력을 함께 둔다. 실제 HTTP와 화면 projection의 질문 신원·최소 seq·출처가 다르거나 답·숨김이 다른 출처의 상태를 바꾸면 실패한다. |

일반 엔진 입력의 요청 저장 실패·모델 미송신과 재Open 전달은 `TestTaskInputDelivery`(`core/engine/task_input_test.go`, `task_input_restart_test.go`)가 소유한다. 사람 답 대기의 실패 경계는 `TestHumanAnswerWait/answer request storage fails`(`core/engine/answer_wait_scope_test.go`)가 소유한다. 실제 Tell이 대기를 해소한 뒤 `delivered_run` 갱신을 실패시켜 다음 모델 미송신·답 미소비·부분 요청 부재·internal_error를 함께 확인하므로, 일반 입력의 첫 요청 검사와 다른 전이를 검증한다. 본 요청의 실제 입력과 저장된 소비 표식을 함께 보아야 단순 callback 실행을 전달 성공으로 오인하지 않는다. 무관 이력에 대한 **범위 제한의 기계적 증거**는 Store의 production 계획 검사이고, UI·엔진 fixture는 그 판정을 소비하는 통합 결과를 검증한다. 두 검증을 성능 수치 하나로 대체하지 않는다.

## rollback은 DB 비트와 source/runtime을 함께 다룬다

DB 비트 0은 현재 소비를 끌 뿐이다. 초기화가 자동으로 비트를 켜는 코드가 소스에 남아 있으면 재시작·재빌드로 다시 1이 될 수 있다. 자동 재빌드는 교체 시점의 **head 전체**를 담으므로 입력 작업을 명시적으로 선택하지 않았어도 다른 Goal 완료가 중간 활성화 코드를 설치할 수 있다. 별도 UI나 빠른 실패 복귀 바이너리도 저장소를 열고 쓰므로 엔진 자식 한 판본만 보아서는 충분하지 않다.

현재 Open·엔진 초기화에는 자동 활성화 연결이 없다. 이 수리 Goal도 그 연결을 복원하지 않는다. 운영자는 입력을 되돌릴 때 DB 비트, 자동 활성화 소스 연결, 실행 엔진·별도 UI·설치 후보·복귀 판본을 함께 확인한다. 저장 자료·이력을 삭제하거나 timeout을 늘리는 것은 원인 수리가 아니다.

소스에 수리 commit이 있다는 것과 살아 있는 runtime이 그것을 포함한다는 것은 다르다. 후보 검사는 source/candidate에 대한 증거이며 runtime 포함 판정은 실제 binary revision의 조상 관계로 확인한다. 최신 main이나 옆 파일의 version은 실행 판본의 대체물이 아니다.

## 검증 순서와 남은 확인

1. 구현자는 운영 자료 없이 저장소 fixture에서 활성 경로·무관 이력·실패 원자성을 검증한다. 엔진이 후보 gate·독립 리뷰·main 착륙을 맡고 자동 `goal-review`가 전체 수리·회귀·교훈을 검토한다. 통과 전에는 이 문서가 있다는 이유로 완료라고 하지 않는다.
2. 별도 `human-input-activation`은 `human-query-scope/goal-review`를 선행으로 소비한다. **코드 복원 전에** 검증된 실제 source/candidate와 일관된 임시 사본에서 비트 1의 네 API·tell INSERT·다음 본 요청 전달·답 대기·reset·검토자 답 연결·별도 연결 event 기록·재시작을 확인한다. 무관 이력 증가 전후의 결과·production 계획·수행 시간과 네 API의 기존 15초 요청 경계 내 JSON 응답 원문을 남긴다. SQL·trigger·소비 경로·schema가 변하면 최종 후보로 다시 검증한다. OFF 경로의 빠른 응답으로 대신하지 않는다.
3. 후속 Task가 사본 검증 원문을 제시한 뒤 기존 원자 전환·실패 rollback·초기화 admission 경계를 복원한다. 새 역할·운영 설정·readiness 비트·검증 래퍼는 만들지 않는다.
4. 착륙 뒤 운영자는 실제 판본 포함 관계·비트·API·writer·전달·대기·재시작을 별도로 관찰한다. 이 문서 작성에서는 실제 사본 검증과 운영 관찰을 실행하지 않았다. 저장소 fixture·gate 성공을 그 완료로 바꾸지 않는다.

검사·전환의 구체적 소유와 증거 항목은 [OPERATOR-BRIEF §6](../../core/OPERATOR-BRIEF.md#6-사용-확인과-마무리), 현행 초기화·교체 계약은 [DESIGN §15](../../core/design/15-engine.md)에 둔다. 증거는 후보 revision·환경·입력/비트·명령·응답·계획·시간·영속 결과를 구별하여 `.theora/evidence/human-query-scope/`에 남긴다.
