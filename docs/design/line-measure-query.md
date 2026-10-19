# 병합의 줄 수 조회가 다른 run의 DB 쓰기를 막지 않게 한다 (line-measure-query)

사용자 요청(2026-10-20): 설계 대화 18의 턴 92(run 7726)가 `stream observer: internal_error: record note: append event: context deadline exceeded`로 실패한 원인을 추적했고, 그 원인인 조회를 고친다. 쓰기 연결을 여러 개로 늘리는 방안은 문제가 없을 때만 함께 하기로 했으며, 검토 결과 하지 않는다(§3).

## 0. 결과

- 병합 단계의 `UnpublishedLineMeasures` 조회가 events 전체를 후보 note마다 다시 훑지 않는다. 같은 결과(미완료 Task의 `merge_validated` 중 아직 `line_step`으로 종결되지 않은 commit별 첫 검증)를 events 두 번 훑기 안에 낸다.
- 그래서 병합 중에도 다른 run(설계자 stream note, 구현자 이벤트, run 종료 기록)의 쓰기가 30초 쓰기 기한에 걸리지 않는다.
- 확인: `TestRunEvents`(`core/store`)의 새 표 줄이 종결·미종결·done Task·같은 commit 중복 검증 사례에서 조회 결과를 단언한다. 착륙 뒤 운영자가 운영 DB 사본에서 조회 시간과 다음 병합 단계 시간을 잰다(§4).

### 관측 (2026-10-20, main 3e38dc2b 코드, 운영 DB 1.8 GB·events 339,973행·note 8,509행)

1. 03:01:59 chat-switch merge run 7725 시작. `publishMerge`(`core/engine/main_merge.go:66`)가 `publishLineSteps` → `UnpublishedLineMeasures`를 부른다. 03:02:52에 끝나고 `merge_validated` note를 쓴다.
2. push 뒤 `main_merge.go:86`이 같은 조회를 다시 부른다. 기록된 사실은 merge run의 다음 note가 03:03:47이라는 것이고, 그 사이 이 조회가 쓰기 Store의 유일한 연결(`core/store/changes.go:96` `SetMaxOpenConns(1)`)을 쥐었다는 것은 코드 경로와 재측정(6)에 근거한 추정이다.
3. 03:02:52 설계 턴 run 7726 시작. 03:03:47에 `design_stream` note 쓰기(`core/engine/designer.go:159`, 기한 30초)의 기한 초과로 `internal_error`가 기록됐고, 같은 초에 merge run이 다음 note(`line_step`)를 썼다. 첫 stream note 쓰기의 시작 시각은 기록에 없다(기한으로 보아 03:03:17 무렵).
4. 같은 패턴: 2026-10-19 05:45:45 capture run 7325 `begin run finish: context deadline exceeded`가 merge run 7318 종료와 같은 초다.
5. 최근 merge 단계 8건이 102~188초다(7725: 108초).
6. 읽기 전용 실측: 현재 조회 53.8초·0행(설계 리뷰 재측정 42.4초). `EXPLAIN QUERY PLAN`은 `SCAN e` 아래에 두 `CORRELATED SCALAR SUBQUERY`가 각각 `SCAN n`(events 전체)을 돈다. 바깥 조건(미완료 Task의 `merge_validated.measure`)만 걸면 0.2초·0행이다.
7. 후보를 먼저 거르고 `line_step` note를 한 번 모아 대조하는 형태(§2)의 실측: 0.22초·0행. 미완료 조건을 빼 후보 268개로 늘려도 0.46초·3행.

## 1. 부족한 것

1-1. `UnpublishedLineMeasures`의 두 `NOT EXISTS`가 후보 판정 전에 note 행마다 평가되어 events 전체를 반복해 훑는다. 쓰기 Store의 단일 연결 위에서 돌아 그동안 모든 쓰기가 멈춘다.
1-2. 이 조회의 결과를 검사하는 테스트가 없다(`line_step`·`merge_validated`를 쓰는 `_test.go` 0개).
1-3. DESIGN §5 첫 문단은 단일 연결의 이유만 적고, 그 연결에서 도는 조회가 모든 쓰기를 세운다는 제약을 적지 않는다.

## 2. 변경

- `core/store/line_steps.go` `UnpublishedLineMeasures`의 SQL만 바꾼다. 의미는 그대로다.
  - `validations` CTE(`AS MATERIALIZED`): 지금의 바깥 조건 그대로(`kind='note'`, `json_valid`, Task `status!='done'`, `merge_validated.measure IS NOT NULL`)로 seq·commit·measure·goal·task를 뽑는다.
  - `steps` CTE(`AS MATERIALIZED`): `kind='note' AND json_valid(payload) AND json_extract(payload,'$.line_step') IS NOT NULL`인 note에서 `line_step.commit`, `line_step.validation_seq`, keys가 비었는지(`EXISTS (SELECT 1 FROM json_each(payload,'$.line_step.keys'))`)를 뽑는다.
  - 결과: `validations`에서 같은 commit의 keyed step이 없고, 자기 seq를 가리키는 빈 step이 없는 행을 `GROUP BY commit_id`, `MIN(seq)`, `ORDER BY MIN(seq)`로 낸다(지금과 같은 열·순서).
  - Go 쪽 scan·`LineMeasure` 조립·호출부(`core/engine/line_steps.go`, `main_merge.go`)는 바꾸지 않는다.
- DESIGN §5(`docs/core/design/05-storage.md`) 첫 문단 끝에 한 문장: 쓰기 Store의 조회도 그 연결을 쥐므로 그동안 다른 쓰기가 기다린다. 그래서 쓰기 Store의 조회는 events를 행마다 다시 훑는 상관 조회를 두지 않고 후보를 먼저 거른다.

## 3. 하지 않는 것

- **쓰기 연결을 여러 개로 늘리지 않는다.** 연결이 여럿이면 이번처럼 긴 읽기가 도는 동안 다른 연결의 쓰기는 병행할 수 있다(WAL). 그러나 SQLite 쓰기는 여전히 한 번에 하나이고, 지금 코드는 단일 연결을 동기화 수단으로 쓴다: (a) 읽기로 시작한 deferred transaction(`BeginTx(ctx, nil)`, store에 약 50곳, 예: `core/store/actions.go:39`)이 쓰기로 올라갈 때 다른 연결의 commit이 끼면 busy handler 없이 `SQLITE_BUSY_SNAPSHOT`으로 실패한다(`core/store/run_control.go:55`가 이 위험을 피하려고 쓰기 문장을 먼저 둔다). (b) 커밋 알림의 `pending` map(`core/store/changes.go:26`, DESIGN §5.2 "풀의 유일한 연결")은 유일한 연결을 잠금으로 삼으므로 연결 수만 늘리면 map 접근과 알림 가시성 보장이 깨진다. (c) 쓰기 잠금 경합의 대기는 Go 연결 풀(호출자 기한)이 아니라 SQLite `busy_timeout`(5초)이 맡게 된다. 이 셋을 다 고치는 것은 store 전체 transaction 감사이며, 이번 결함은 긴 읽기이므로 조회를 고치는 것으로 충분하다.
- 읽기 전용 연결을 쓰기 Store에 따로 두는 구조도 지금 하지 않는다. 다른 긴 조회가 측정되면 그때 정한다.
- `publishLineSteps`의 호출 횟수(merge당 두세 번)·note 형식·쓰기 기한 30초는 바꾸지 않는다. 조회가 1초 안쪽이면 그대로 둬도 된다.
- events에 새 열·인덱스를 더하지 않는다(1.8 GB 표의 schema 변경 없이 해결된다).
- 조회 시간 상한이나 `EXPLAIN` 모양을 테스트로 고정하지 않는다(DESIGN §3.3: 계약은 외부 관찰 약속). 속도는 §4 운영 확인으로 본다.

## 4. Task

1. **`measure-query` — 미발행 줄 수 조회를 후보 먼저 거르는 형태로 바꾼다** (production 약 15줄, SQL만). 읽기: 이 설계 §0~3, DESIGN §5 첫 문단과 §5.4의 `merge_validated`·`line_step` note 항목(`docs/core/design/05-storage.md` 213행 부근), DESIGN §3.3, `core/store/line_steps.go`, `core/engine/line_steps.go`(`publishLineSteps`가 쓰는 note 모양), `core/store/contract_run_events_test.go`. 부족한 것: 1-1·1-2·1-3. 완료 조건 테스트: `TestRunEvents`(`core/store`) 표에 줄 `UnpublishedLineMeasures`를 더한다 — 미완료 Task 둘의 run에 (a) 아무 `line_step`도 없는 commit A의 `merge_validated`(measure 있음) 두 번(seq 다름), (b) 같은 commit B의 keys 있는 `line_step`이 있는 commit B 검증, (c) 자기 seq를 `validation_seq`로 가리키는 keys 빈 `line_step`이 있는 commit C 검증, (d) measure 없는 `merge_validated`, (e) done Task run의 commit D 검증(measure 있음), (f) JSON이 아닌 note payload 하나를 두면 결과는 commit A 한 행이고 `EventSeq`는 A의 첫 seq, `Lines`·`Package`·`Task`가 그 measure·run 값이다. keys 빈 `line_step`이 다른 seq를 가리키면 그 commit은 결과에 남는다는 사례도 같은 줄에 둔다. 새 최상위 테스트는 없다. `docs/core/TESTS.md` core/store 절 RunEvents 줄의 문장에 "착륙 검증 중 미발행 줄 수 조회"를 반영한다. 기존 `core/store`·`core/engine` 테스트 통과. 변경 허용 경로: `core/store/line_steps.go`, `core/store/contract_run_events_test.go`, `docs/core/design/05-storage.md`, `docs/core/TESTS.md`. touches: `core/store/line_steps.go`, `core/store/contract_run_events_test.go`, `docs/core/design/05-storage.md`, `docs/core/TESTS.md`. deps: 없음.

   brief — 왜: 병합의 미발행 줄 수 조회가 note마다 events 전체를 다시 훑어 54초씩 쓰기 Store의 유일한 연결을 쥐고, 그동안 다른 run의 쓰기가 30초 기한에 걸려 internal_error로 끝난다. 무엇을: 같은 결과를 후보 먼저 거르고 line_step note를 한 번 모아 대조하는 SQL로 내고, 그 결과를 표 테스트로 고정한다. 어떻게: `UnpublishedLineMeasures`의 SQL을 `validations`·`steps` 두 MATERIALIZED CTE와 대조로 바꾸고 Go 조립은 그대로 둔다; `TestRunEvents`에 사례 줄을 더하고 DESIGN §5에 쓰기 Store 조회 제약 한 문장을 적는다. 리뷰 전 필수 검사는 `go test ./core/store ./core/engine -count=1`이다.

## 5. 착륙 뒤 운영자 확인

- 운영 DB를 읽기 전용으로 열어 새 `UnpublishedLineMeasures` SQL 시간을 잰다(1초 안쪽 기대). 결과 행이 착륙 전 조회 결과와 같은지 본다.
- 착륙 뒤 첫 merge 몇 건의 단계 시간(`runs.finished_at - started_at`)을 착륙 전 102~188초와 비교한다.
- `run.log`에서 `context deadline exceeded`가 merge와 겹쳐 다시 나는지 본다.
