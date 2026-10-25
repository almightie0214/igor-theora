# 놓친 리뷰를 발견 자리에서 가리킨다 (review-miss)

리뷰가 통과시킨 결함은 뒤에서 추정하면 사양 변경과 섞여 셀 수 없다. 대신 결함이 발견되는 두 자리에서 그 결함을 통과시킨 리뷰 run을 가리키는 포인터를 남긴다. Goal review의 blocking finding은 엔진이 Task 병합 범위로 기계적으로 가리키고, 착륙 뒤 수정 Goal은 designer가 Goal 카드 필드 `defect_of`로 가리킨다. Retro는 포인터 수와 가리킨 리뷰 run을 지표로 낸다. 셈의 대상은 "결함 몇 개"가 아니라 "어느 통과 리뷰가 놓쳤는가"이며, 수정 범위가 얼마나 넓어졌는지와 무관하다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**처음 요청.** 사용자(2026-10-26 대화): Theora의 리뷰 쪽 설계가 구현 쪽보다 얕은지 점검한 결과, 리뷰가 놓친 결함을 재는 곳이 없음이 가장 큰 공백이었다. 사용자는 "놓친 결함은 세기 어렵다. 근본 원인을 해결하면 영향 범위가 커지고, 착륙 뒤 수정 Goal은 사양 변경인 경우가 많다"고 했고, 발견 자리에서 표시하는 방식에 동의했다.

**관측 근거** (store `.theora/data/core.sqlite3`, 2026-10-05~25 run 12,228건을 2026-10-26 세션이 직접 조회)
- Task 리뷰를 모두 통과한 Goal 107개 중 Goal review가 blocking을 낸 Goal 39개(36%). 지적은 대부분 동작 결함이다(실행 상태 CAS의 SQLITE_BUSY_SNAPSHOT 실패, 인증 토큰을 과거 값으로 덮는 writer, 긴 프로젝트 이름의 음수 슬라이스 panic 등).
- Retro 지표는 review_rejected·review_rounds·reraises처럼 리뷰어가 낸 것만 센다. 통과 뒤 드러난 결함은 어느 지표에도 없다.
- cause 판정 55건 중 미해결 4건(7%). 다음 reviewer의 prior 판정과 일치하는지 재는 곳이 없다.

**결과 (착륙 뒤 참이어야 하는 것)**
1. Goal review run이 blocking finding을 내면 그 결과 JSON에 `missed` 목록이 있다. 항목은 `{finding, task, review_run}`이다. `task`는 finding의 `file`을 바꾼 이 Goal의 Task 병합 범위(`expected_old..new`) 가운데 병합 commit `new`가 통합 이력에서 가장 뒤에 오는 Task(다른 후보 Task의 `new`를 조상으로 갖는 것)이고, `review_run`은 그 Task의 병합에 이른 attempt에서 pass한 마지막 독립 리뷰 run id다. 파일을 바꾼 Task가 없으면(이 Goal 밖 파일) 그 finding은 `missed`에 넣지 않는다. finding 자체·verdict·수정 round 흐름은 바뀌지 않는다.
2. Goal 카드에 선택 필드 `defect_of`(문자열 `<goal>/<task>`)가 있다. 등록·갱신 때 등록된 비예약 Goal의 done Task만 받고, 그 밖은 `defect_of_unknown`으로 거부한다. `goal show`는 값이 있을 때만 출력하고, `goal update`의 `goal.defect_of`는 설정·빈 문자열로 삭제한다. designer의 `save_draft`는 같은 ParseGoalSpec을 쓰므로 초안 카드에서 바로 적을 수 있다. designer 계약은 "착륙한 Task가 약속한 동작이 main에서 성립하지 않을 때만 적고 사양 변경이면 비운다"고 정하며, 설계 리뷰는 §0 결과와 이 판정을 함께 본다.
3. `store.RetroMetrics`가 세 지표를 더 낸다.
   - `review_missed@<goal>/<task>`: 기간 안에 끝난 Goal review의 `missed` 항목과 기간 안에 등록된 `defect_of` Goal이 가리킨 Task별 개수. Runs는 가리킨 `review_run`들이다.
   - `review_late@<goal>/<task>`: round 2 이상의 리뷰에서 reraises 없이 올라온 blocking finding 수. 직전 round에 review run이 있는 attempt만 센다. Runs는 그 review run이다.
   - `cause_agreement`: 기간 안의 cause run(stage `review`, `parent_run`이 implement run)이 낸 prior 항목 중, 그 cause run 뒤 같은 Task에서 다음 `prepare` run보다 먼저 시작한 첫 독립 review run(같은 실행 경계 안)의 prior가 같은 finding 번호에 같은 resolved 값을 준 비율(0~1, 소수 둘째 반올림). 비교 짝이 없으면 지표를 내지 않는다. Runs는 cause run이다.
4. 위 지표는 retro packet의 Metrics에 다른 지표와 같은 형식으로 실린다. 카드 작성·채택 흐름은 바뀌지 않는다.

**확인 방법**
- 리뷰 전 필수 (엔진이 후보에서 돌리는 gate의 affected 테스트, 각 Task 완료 조건)
  - `TestGoalDefectOf`(core/graph): `defect_of` 형식·빈 값·goal update 설정/삭제·모르는 키 거부.
  - `TestGoalCardDefectOf`(core/store): 등록된 done Task만 허용, 예약 Goal·미등록·미완료 거부(`defect_of_unknown`), goal show 출력 유무.
  - `TestGoalReviewMissed`(core/engine): 가짜 Git·provider로 Goal review 결과의 `missed` 계산(마지막 병합 Task 선택, Goal 밖 파일 제외, pass 리뷰 run 선택).
  - `TestRetroMissedMetrics`(core/store): 고정 run 기록에서 세 지표의 값·Runs.
  - 기준: 2026-10-26 main에서 설계자가 `go test ./core/graph ./core/store ./core/engine -run 'Retro|GoalReview|GoalCard' -count=1`을 실행해 exit 0을 확인한다(초안 등록 전).
- 착륙 뒤 운영 관찰: 다음 Goal review 거부 뒤 goal_review run result에 `missed`가 있는지, 다음 retro packet Metrics에 `review_missed`·`review_late`·`cause_agreement`가 보이는지 운영자가 확인하고 `.theora/evidence/review-miss/`에 남긴다.

## 1. 부족한 것

- 1-1 `core/graph/model.go`의 `Goal`에 결함 포인터 필드가 없고 `ParseGoalSpec`·`goal_patch.go`의 허용 키 목록에 `defect_of`가 없다. store `goals` 표와 `GoalCard`·`goal_show.go`도 모른다.
- 1-2 `core/engine/goal_review.go`의 `finishGoalReview`는 verdict·findings만 저장한다. `goalReviewPacket`은 Task별 병합 범위와 변경 파일을 이미 구하지만 finding과 Task를 잇지 않는다. 각 Task의 pass 리뷰 run은 `Store.Runs`로 읽을 수 있다.
- 1-3 `core/store/retro_tasks.go`의 `reviewMetrics`는 round·reraises만 센다. goal_review 결과·goals의 새 필드·cause run(`parent_run`이 있는 review run)을 읽는 경로가 없다. `retroHistory`는 runs·tasks·edges·notes를 읽고 goals는 읽지 않는다.
- 1-4 DESIGN §5(goals 표)·§10.3/§10.4(카드 형식)·§4.9(Goal review 결과)·§12.6(designer 카드 작성)·§12.8(지표 표)에 해당 문장이 없다.

## 2. 변경

- `defect_of`는 Goal 수준 선택 문자열이다. 형식은 deps의 교차 표기와 같은 `<goal>/<task>`이며 graph가 형식만, store가 존재·done·비예약을 검사한다. 저장은 `goals.defect_of TEXT NOT NULL DEFAULT ''`를 open에서 더한다(§5 예외 표 방식). `GoalCard`·`goal show`는 값이 있을 때만 `defect_of` 키를 `summary` 뒤에 쓴다. `goal update`의 `goal`에 `defect_of`를 더하고 빈 문자열은 삭제다.
- Goal review 결과의 `missed`는 `finishGoalReview`에서 계산한다. 입력은 packet을 만들 때 구한 Task별 `DiffRange`와 변경 파일 목록이므로 그 값을 attempt 상태에 들고 있다가 쓴다. 같은 파일을 여러 Task가 바꿨으면 각 Task `new` commit 사이의 조상 관계로 뒤에 병합된 Task를 고른다. 병합은 통합 head에 차례로 쌓이므로 하나가 나머지의 자손이며, run id나 시작 순서는 병합 순서가 아니므로 쓰지 않는다. `missed`는 verdict와 무관하게 결과를 저장할 때 계산하며 blocking이 없으면 빈 목록이다. `review_run`은 그 Task의 `MergedCommit`을 만든 merge run과 같은 attempt의 마지막 `review` succeeded run이다. 없으면 0을 적고 지표에서는 Runs에 넣지 않는다.
- Retro는 `retroHistory`에 goals(id·created_at·defect_of)와 goal_review 결과의 `missed`를 더 읽는다. `cause_agreement`는 runs만으로 계산한다: cause run 뒤 같은 Task에서 다음 `prepare` run보다 먼저 시작한 첫 독립 review run을 짝으로 삼아 prior를 번호로 맞춘다. attempt·round 번호는 retry로 다시 쓰이므로 짝짓기에 쓰지 않는다.
- 교훈 쌍 기록·reviewer 주입은 이 Goal이 아니라 `reviewer-lessons` Goal이 한다. 이 Goal은 포인터와 지표까지다.

## 3. 하지 않는 것

- 결함을 자동으로 분류하거나 LLM·Jev로 사양 변경과 구별하지 않는다. `defect_of`는 designer가 적고 설계 리뷰가 본다.
- Goal review의 verdict·finding 형식·수정 round·Task 리뷰 흐름은 바꾸지 않는다.
- 리뷰어 교훈·digest·계약 통합은 `reviewer-lessons` Goal이다. 완료 조건 검사 원문은 `check-results` Goal이다.
- 기존 goal_review 결과를 소급해 `missed`를 채우지 않는다. 지표는 착륙 뒤 run부터 쌓인다.
- 콘솔 화면에 새 표시를 더하지 않는다. retro packet·`theora retro` 출력에 지표가 실리는 것으로 충분하다.

## 4. Task

1. **`defect-of` — Goal 카드가 수정 대상 Task를 `defect_of`로 가리킨다** (production 약 80~120줄 + 문서). 읽기: 이 설계 §0~3, DESIGN §10.3·§10.4, §5 goals 표와 예외 표, §12.6 designer 카드 문단, §3. 코드: `core/graph/model.go`·`spec.go`·`goal_patch.go`, `core/store/schema.sql`·open 예외 열·`goal_card.go`·`goal_update.go`·Goal 쓰기, `cmd/theora/goal_show.go`. 부족한 것: 1-1, 1-4(§5·§10·§12.6). 완료 조건: `TestGoalDefectOf`(core/graph)·`TestGoalCardDefectOf`(core/store)가 §0 결과 2를 검사하고 TESTS.md에 계약 줄이 있다. DESIGN §5·§10.3·§10.4·§12.6에 현재 동작을 적는다. 전체 검사는 gate가 한다. 변경 허용 경로: `core/graph/`, `core/store/`, `cmd/theora/goal_show.go`, `cmd/theora/goal_show_contract_test.go`, `roles/designer/agent.md`, `docs/core/design/05-storage.md`, `docs/core/design/10-cli.md`, `docs/core/design/12-roles.md`, `docs/core/TESTS.md`. touches: `core/graph/model.go`, `core/graph/spec.go`, `core/graph/goal_patch.go`, `core/store/schema.sql`, `core/store/goal_card.go`, `core/store/goal_update.go`, `cmd/theora/goal_show.go`, `roles/designer/agent.md`, `docs/core/design/05-storage.md`, `docs/core/design/10-cli.md`, `docs/core/design/12-roles.md`, `docs/core/TESTS.md`. deps: 없음.
2. **`missed-pointer` — Goal review 지적이 통과시킨 Task 리뷰 run을 가리킨다** (production 약 60~90줄 + 문서). 읽기: 이 설계 §0~3, DESIGN §4.9 Goal 전체 리뷰, §4.3-6 merge 결과, §3. 코드: `core/engine/goal_review.go`(`goalReviewPacket`·`taskMergeRange`·`finishGoalReview`·`goalReviewResult`). 부족한 것: 1-2, 1-4(§4.9). 완료 조건: `TestGoalReviewMissed`(core/engine)가 §0 결과 1을 검사하고 TESTS.md에 계약 줄이 있다. DESIGN §4.9에 `missed` 계산 규칙을 적는다. 전체 검사는 gate가 한다. 변경 허용 경로: `core/engine/goal_review.go`, `core/engine/contract_goal_review_test.go`, `core/engine/attempt.go`, `docs/core/design/04-execution.md`, `docs/core/TESTS.md`. touches: `core/engine/goal_review.go`, `core/engine/attempt.go`, `core/engine/contract_goal_review_test.go`, `docs/core/design/04-execution.md`, `docs/core/TESTS.md`. deps: 없음.
3. **`retro-missed` — Retro가 놓친 리뷰·늦은 지적·cause 일치율을 낸다** (production 약 120~180줄 + 문서). 읽기: 이 설계 §0~3, DESIGN §12.8 운영 지표 표, §12.3-1, §3. 코드: `core/store/retro_metrics.go`(`retroHistory` 읽기)·`retro_tasks.go`·새 `retro_review.go`. 부족한 것: 1-3, 1-4(§12.8). 완료 조건: `TestRetroMissedMetrics`(core/store)가 §0 결과 3의 세 지표를 고정 기록으로 검사하고 TESTS.md에 계약 줄이 있다. DESIGN §12.8 지표 표에 세 지표의 기간·계산을 적는다. 전체 검사는 gate가 한다. 변경 허용 경로: `core/store/retro_metrics.go`, `core/store/retro_tasks.go`, `core/store/retro_review.go`, `core/store/contract_retro_metrics_test.go`, `docs/core/design/12-roles.md`, `docs/core/TESTS.md`. touches: `core/store/retro_metrics.go`, `core/store/retro_tasks.go`, `core/store/retro_review.go`, `core/store/contract_retro_metrics_test.go`, `docs/core/design/12-roles.md`, `docs/core/TESTS.md`. deps: `defect-of`, `missed-pointer`.
