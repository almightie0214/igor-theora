# runs.parent_run 열 보충을 open에서 뺀다 (drop-parent-run-migration)

## 0. 결과

사용자 요청(2026-10-21): "지금 엔진 왜 자꾸 멈추는중이야?" 원인을 설명한 뒤 "바이너리에서 마이그레이션용 코드는 삭제하고 운영 DB에 직접 컬럼 추가하도록 해."

- `store.Open`은 `runs.parent_run`을 보충하지 않는다. 새 DB는 `schema.sql`·`runs_next`의 정의로 열을 가진다. 운영 DB에는 운영자가 열을 직접 추가했다.
- DESIGN §5.1 보충 표에 `runs.parent_run` 행이 없다. §5 schema와 §5.x의 `parent_run` 설명은 그대로다.
- 바뀌지 않는 것: lane 실행·저장·조회 동작, 읽기 schema 검사(`checkReadSchema`)의 열 목록.
- 확인:
  1. `go test ./core/store ./core/engine -count=1` exit 0.
  2. 전체 검사는 gate가 한다.

### 관측 (2026-10-21, main f78fe4bd)

- 02:15·02:16에 새 자식 `theora-f78fe4bdbe74.exe`가 두 번 `database schema does not support project reads: SQL logic error: no such column: parent_run`으로 exit 1, 이어 run 부모도 종료했다.
- 자식은 `checkChildExecution`(`cmd/theora/execution_contract.go`)에서 `store.OpenReadOnly`로 계약을 먼저 읽는다. `checkReadSchema`의 `runColumns`에 `parent_run`이 들어 있어, 열을 보충하는 `store.Open`에 닿기 전에 실패했다.
- 운영자가 `.theora/backups/core-before-parent_run-20261021.sqlite3` 백업 뒤 운영 DB에 `ALTER TABLE runs ADD COLUMN parent_run INTEGER`를 실행했다(integrity_check ok). 그래서 보충 코드가 더 할 일이 없다.

## 1. 부족한 것

1. 운영 DB에 열이 생겼으므로 `addRunParentColumn`은 전환 한 번만을 위한 코드로 남는다.
2. 그 보충을 검사하는 테스트 부분(열을 지우고 다시 open)과 DESIGN §5.1 표 행도 같이 남는다.

## 2. Task

### drop-migration — parent_run 보충 함수·검사·표 행을 지운다

읽을 것: 이 설계 §0, DESIGN §5.1 표.

- `core/store/lanes.go`: `addRunParentColumn` 함수를 지운다. 쓰지 않게 된 import가 있으면 뺀다.
- `core/store/store.go`: `Open`의 보충 목록에서 `addRunParentColumn`을 뺀다.
- `core/engine/contract_lanes_test.go` `checkLaneReset`: `ALTER TABLE runs DROP COLUMN parent_run`부터 다시 open한 뒤 `f.runs("t1")` 검사까지를 지운다. lane run 시작과 `Reset` 뒤 interrupted 검사는 남긴다.
- `docs/core/design/05-storage.md` §5.1 표: `runs.parent_run` 행을 지운다. 그 외 줄은 바꾸지 않는다.
- 새 Test 함수·TESTS.md 항목은 만들지 않는다.
- 크기: production 약 13줄 삭제.
