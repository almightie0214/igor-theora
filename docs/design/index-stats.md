# 인덱스에 통계를 붙여 쿼리 계획이 뒤집히지 않게 한다 (index-stats)

쓰기 연결이 schema를 바꾼 statement 뒤에는 같은 연결에서 바로 `ANALYZE`를 실행해, 새 인덱스가 `sqlite_stat1` 통계와 같은 transaction으로 공개되게 한다. 그리고 `Open`은 끝에 `ANALYZE`를 한 번 더 실행해, schema가 이미 최신이라 아무 DDL도 돌지 않는 DB(통계가 없거나 빈 표에 인덱스가 생긴 뒤 자료가 들어온 DB)도 Open 뒤에는 통계를 갖춘다. 첫 규칙은 statement를 실행하는 driver 연결 wrapper 한 곳에서 지키므로 인덱스를 만드는 자리(schema 스크립트·보충 변경·표 재구성·저장된 SQL 재실행)가 어디든, 지금 있든 뒤에 생기든 같다. 통계 없이 인덱스만 보이면 SQLite 플래너가 선택도를 모른 채 인덱스를 고르고, 그 결과 기존 조회의 계획이 뒤집혀 수 분짜리 전체 스캔이 된다. snapshot-reads Goal의 `events-kind-index` Task가 그렇게 콘솔을 멈추게 했으므로 이 Goal은 그 Task의 결함 수정(`defect_of`)이다.

## 0. 결과

사용자 결정(2026-10-26, 운영 세션): `events_kind` 인덱스가 착륙한 뒤 콘솔이 스켈레톤에서 멈춘 원인을 확인하고, 인덱스를 추가하는 변경이 통계 없이 들어가는 것을 `store.Open`에서 막기로 했다.

사건(2026-10-26, igor-theora DB 3.8 GB, events 65만 행·note 5.5만 행, Task 1,073개):

- 10:48 `events-kind-index` Task가 착륙해 11:17 바이너리 교체 뒤 쓰기 Open이 `events_kind(kind)` 인덱스를 만들었다. DB에 `sqlite_stat1`은 없었다.
- 그 뒤 콘솔 `/events`의 첫 `base`가 오지 않았다. UI goroutine 덤프: `consoleSnapshot → consoleActionInbox → HumanMaestroNotices → MaestroNotices`의 `Rows.Next`가 SQLite JSON 파싱(`json_extract`)에 머물렀고 UI 프로세스가 18분 동안 CPU 1,707초를 썼다.
- `EXPLAIN QUERY PLAN`: `MaestroNotices`의 상관 부질의(`limit_seq`: Task별 run의 `kind='note'` 사건 중 `$.maestro`가 `limit reached`인 것)가 `events_kind (kind=?)`를 골라 Task마다 note 5.5만 행을 전부 JSON 파싱했다. 같은 부질의는 전날까지 `events_run_kind (run_id=?, kind=?)`로 run별 수십 행만 읽었다.
- 측정(같은 DB, 읽기 전용 연결): 그대로 25초 안에 안 끝남(중단). `INDEXED BY events_run_kind` 강제 0.44초. `VACUUM INTO` 사본에 `ANALYZE` 뒤 0.31초이며 계획이 `events_run_kind`로 돌아왔다. `ANALYZE` 자체는 사본에서 0.09초(`analysis_limit=1000`이면 0.04초), `PRAGMA optimize=0x10002`는 이 빌드에서 `sqlite_stat1`을 만들지 않았다. 사본에서 `events_kind`와 `sqlite_stat1`을 지운 뒤 `BEGIN IMMEDIATE; <schema.sql>; ANALYZE; COMMIT;`을 한 번에 실행하면 0.67초(인덱스 생성 포함)에 끝나고 `events` 두 인덱스의 통계 행이 생긴다.
- 운영 복구: 사용자가 운영 DB에 `ANALYZE`를 한 번 실행했고 그 뒤 `/api/snapshot`이 0.9초가 됐다.

원인: 인덱스는 여러 자리가 만든다. `Open`의 schema 스크립트(`runs_task`·`events_run_kind`·`events_kind`), `fillNullSeq`(`goals_seq`·`tasks_seq`), `fillDesignFields`(`design_request_id`·`design_answer_source`), 그리고 `runs`·`task_edges`·`judge_usage`·`tasks` 재구성이 `DROP TABLE` 뒤 저장된 SQL이나 표 정의로 인덱스(PRIMARY KEY 포함)를 다시 만든다. `DROP TABLE`은 그 표의 통계도 지운다. 어느 자리도 통계를 만들지 않고, 자리를 목록으로 관리하면 동적으로 복원하는 SQL처럼 검색에 안 잡히는 자리가 남는다(r1·r2 리뷰가 그렇게 두 번 찾았다). 통계를 인덱스와 다른 commit으로 만들면 그 사이 reader(콘솔의 `OpenReadOnly`)가 통계 없는 인덱스로 조회를 시작할 수 있고, 시작된 조회는 새 통계로 바뀌지 않는다. 따라서 "schema를 바꾼 statement 뒤 같은 연결에서 바로 `ANALYZE`"를 statement 실행 경로 한 곳이 지켜야 자리와 무관하게 성립한다.

결과(착륙 뒤 참이어야 하는 것):

1. `openChanges`가 만드는 쓰기 연결은 항상 statement 실행을 감싼다(지금의 commit 알림 wrapper는 `commitNotifier`가 있을 때만 끼는데, 이 wrapper는 조건 없이 낀다). wrapper의 `ExecContext`는 statement 실행 전후에 `PRAGMA schema_version`을 읽고, 값이 바뀌었으면 같은 연결에서 바로 `ANALYZE`를 실행한다. `ANALYZE`는 wrapper를 거치지 않고 안쪽 연결로 실행하므로 `sqlite_stat1`이 처음 생겨 schema_version이 바뀌어도 되풀이되지 않는다. core/store는 준비문(`Prepare`)을 쓰지 않으므로 모든 statement가 이 경로를 지난다(DDL이든 DML이든 `database/sql`의 `Exec`·`ExecContext`·`Tx.ExecContext`가 `driver.ExecerContext`로 온다).
2. `Open`은 보충 변경 목록을 마친 뒤 마지막에 `ANALYZE`를 한 번 실행한다. schema 변경은 통계 필요의 한 경우일 뿐이므로(통계가 한 번도 없던 DB, 빈 표에 인덱스가 생긴 뒤 자료가 들어온 DB는 DDL 없이도 통계가 필요하다) 조건 없이 매 Open에 실행한다. 비용은 DB마다 Open 한 번에 `ANALYZE` 한 번(측정 0.09초, 인덱스 크기에 비례)이며 Open은 엔진 자식 시작·`theora` 명령마다 있다.
3. transaction 안의 DDL(`db.BeginTx`·`conn.BeginTx`의 tx든 `BEGIN IMMEDIATE` 문자열로 연 tx든)은 그 DDL statement 직후 같은 tx 안에서 `ANALYZE`가 실행되므로 인덱스와 통계가 한 commit으로 공개되고, rollback이면 둘 다 사라진다. 자동 commit DDL은 statement commit과 `ANALYZE` commit 사이가 남으므로, `Open`의 schema 스크립트는 `db.BeginTx` 뒤 `tx.ExecContext(schema)`와 `Commit`으로 실행한다(지금은 `db.Exec(schema)`로 statement마다 자동 commit). 그 밖의 자동 commit DDL은 `ALTER TABLE … ADD COLUMN`뿐이며 인덱스를 만들지 않아 통계 공개 순서와 무관하다(`ANALYZE`는 그래도 바로 뒤에 돈다).
4. reader가 보는 어느 commit에서도 인덱스가 있으면 행이 있는 표의 인덱스에는 통계가 함께 있다. `ANALYZE`는 빈 표의 인덱스에 `sqlite_stat1` 행을 만들지 않으며 이는 정상이다(빈 표는 어느 계획이든 비용이 없다).
5. 조회 쪽 코드는 바꾸지 않는다. `MaestroNotices`를 포함한 기존 조회의 계획은 통계로 바로잡히며 `INDEXED BY`를 쓰지 않는다. `OpenReadOnly`는 지금처럼 쓰지 않는다(§5.2). 통계는 그 프로젝트의 다음 쓰기 Open(엔진 자식·`theora` 명령) 뒤에 생기며 읽기 전용 연결은 그것을 읽는다. 이미 통계 없이 시작된 조회(이번 사건의 UI)는 끝나거나 프로세스가 끝나야 하며, 이 Goal은 착륙 뒤 만드는 인덱스에 대해 그런 조회가 시작되지 않게 한다.
6. `sqlite_stat1`은 이전 판독기가 무시하는 표 추가이므로 §5.2의 추가만 하는 변경이며 실행 계약 번호를 올리지 않는다. 비용: wrapper의 schema_version 읽기 두 번은 statement마다 드는 작은 조회이고, wrapper의 `ANALYZE`는 schema가 바뀐 statement 뒤에만 돈다(재구성처럼 한 tx에 DDL이 여럿이면 그 수만큼 돌며, 재구성은 DB마다 한 번뿐이다). 같은 연결의 두 읽기 사이에 다른 opener가 schema를 바꾸면 DML 뒤에도 한 번 돌 수 있으나 결과는 통계 갱신뿐이다.
7. DESIGN §5: `Open` 설명에 "schema 스크립트는 한 transaction으로 적용하고 보충 변경 뒤 `ANALYZE`를 한 번 실행한다"와 "쓰기 연결 wrapper는 schema를 바꾼 statement 뒤 같은 연결에서 `ANALYZE`를 실행해 인덱스와 통계를 같은 commit으로 공개한다. 통계 없는 인덱스는 플래너가 선택도를 모른 채 고르므로 기존 조회의 계획을 뒤집을 수 있다"를 적고, 예외 표에 `| sqlite_stat1 | schema를 바꾼 statement 뒤 같은 연결의 ANALYZE(wrapper)와 Open 끝의 ANALYZE 한 번 | 통계 표·행 갱신. 이전 판독기 무시. 새 인덱스는 같은 commit으로 공개, 기존 DB는 다음 Open에서 통계를 갖춤 |`를 더한다. §5.2 커밋 알림 단락에 wrapper가 조건 없이 끼고 알림 훅만 `commitNotifier`에 달려 있음을 적는다.

확인(착륙 뒤, 운영자):

- 운영 DB를 바꾸지 않는다. 엔진 부모 재시작 뒤 `sqlite_stat1`에 `events_kind`·`events_run_kind` 행이 있는지 읽기 전용으로 조회하고, `curl -o NUL -w "%{time_total}" http://127.0.0.1:7470/api/snapshot`이 1초 안쪽인지 본다(착륙 전 수동 `ANALYZE` 뒤 값 0.9초).
- 통계 재생성은 운영이 아니라 `VACUUM INTO` 사본에서 본다: 사본의 `sqlite_stat1`과 `events_kind`를 지운 뒤 새 바이너리의 쓰기 Open(`theora status --project <사본 프로젝트>` 또는 같은 효과의 명령) 한 번으로 둘이 함께 생기는지 확인한다.

## 1. 부족한 것

- 1-1 `core/store`에서 인덱스를 만드는 자리는 정적 `CREATE … INDEX` 세 곳과 표 재구성 네 곳(`rebuildRunsTable`·`rebuildEdgesTable`·`rebuildJudgeUsageTable`·`expandTaskStatus`)이며 어디도 통계를 만들지 않는다. 재구성은 `sqlite_master`에서 읽은 SQL이나 표 정의로 인덱스를 다시 만들므로 문자열 검색으로는 드러나지 않는다.
- 1-2 statement 실행 경로에 schema 변경을 보는 자리가 없고, `Open`에는 통계 존재를 보장하는 단계가 없다. schema가 이미 최신인 DB(이 사건의 운영 DB, 다른 프로젝트의 DB)는 DDL이 돌지 않으므로 schema 변경만 보는 방식으로는 통계가 영영 생기지 않는다. `changes.go`의 연결 wrapper는 commit 알림만 하고 `commitNotifier`가 있을 때만 낀다.
- 1-3 `Open`의 schema 스크립트가 statement마다 자동 commit이라 인덱스가 생긴 commit과 다음 commit 사이에 reader가 끼어든다.
- 1-4 DESIGN §5는 인덱스를 "전체 스캔을 피한다"로만 적고 통계와 공개 경계를 말하지 않아, 인덱스를 더하는 설계(snapshot-reads가 그랬다)가 계획 뒤집힘을 검토할 근거가 없다.
- 1-5 `TESTS.md` `StoreOpen`은 schema·pragma·재구성을 검사하지만 통계는 검사하지 않는다.

## 2. 변경

### 2.1 `schema-analyze` — 쓰기 연결이 schema를 바꾼 statement 뒤 ANALYZE를 실행한다

- `core/store/changes.go`: `openChanges`가 connector를 조건 없이 감싼다. 연결 wrapper(`changeConn`)의 `ExecContext`가 실행 전후 `PRAGMA schema_version`을 안쪽 연결의 `QueryContext`로 읽어 다르면 안쪽 연결에 `ANALYZE`를 실행한 뒤 원래 결과를 돌려준다. `ANALYZE` 오류는 statement 오류로 돌려준다. 기존 pre-update·commit·rollback 훅 등록은 지금처럼 `commitNotifier`가 있을 때만 한다. `changeDriverConn` 인터페이스와 `Close`는 그대로다.
- `core/store/store.go` `Open`: schema 적용을 `db.BeginTx`·`tx.ExecContext(schema)`·`tx.Commit()`으로 바꾼다(`retryLocked` 유지). 실패하면 rollback이라 인덱스도 통계도 없고 Open 오류다. 보충 변경 loop 다음에 `retryLocked`로 `ANALYZE` 한 번을 실행하며 실패는 Open 오류다.
- 다른 자리는 바꾸지 않는다. 재구성·`fillNullSeq`·`fillDesignFields`·`ensureExecutionSchema`의 DDL은 이미 transaction 안이라 wrapper의 `ANALYZE`가 같은 tx에 든다.
- DESIGN §5·§5.2를 결과 6으로 고친다.
- `TESTS.md` `StoreOpen`에 "Open 뒤에는 DDL이 돌지 않았어도 행이 있는 표의 인덱스마다 sqlite_stat1 행이 있고, 빈 새 DB의 Open은 통계 행 없이 성공하며, transaction 안에서 인덱스를 만들면 통계가 같은 commit에 들고 rollback이면 둘 다 없다"를 더한다. `TestStoreOpen`에 두 경우를 더한다. `IndexStats`: 현재 schema로 만든 DB에 Goal·Task·run·event를 넣고 `DROP TABLE sqlite_stat1`로 통계를 지운 뒤 다시 Open하면(DDL이 하나도 돌지 않는 경우) `sqlite_stat1.idx`에 `events_kind`·`events_run_kind`·`runs_task`가 있고, `checkOpenEventsKindIndex`의 인덱스 없는 fixture를 다시 Open해도 같으며, 빈 경로의 새 DB Open은 성공하고 `sqlite_stat1`에 행이 없어도 된다. `IndexStatsAtomic`: 행이 있는 Store에서 tx를 열어 `CREATE INDEX`를 실행하고 commit 전에 같은 tx로 `sqlite_stat1`에 그 인덱스가 있음을 읽은 뒤 rollback하면 인덱스도 통계 행도 없고, 같은 일을 commit하면 둘 다 있다.

## 3. 하지 않는 것

- 인덱스를 만드는 자리마다 `ANALYZE`를 적는 방식(r2)은 하지 않는다. 자리 목록은 검색 방법에 의존해 두 round 연속 빠뜨렸다. 실행 경로 한 곳이 schema 변경을 보는 쪽이 자리와 무관하다.
- `core/policy`에 자리 검사(문자열·AST)를 더하지 않는다. 위와 같은 이유로 자리 자체를 세지 않는다.
- `PRAGMA optimize`를 쓰지 않는다. 이 빌드에서 전체 표 mask(`0x10002`)로도 통계를 만들지 않았다(§0 측정).
- `analysis_limit`을 두지 않는다. 전체 `ANALYZE`가 0.09초라 근사 통계로 바꿀 이유가 없다.
- 개별 조회에 `INDEXED BY`·`NOT INDEXED`를 넣지 않는다. 한 조회만 막는 수정이며 다음 인덱스에서 되풀이된다.
- `OpenReadOnly`에 wrapper·통계 생성·쓰기를 더하지 않는다(읽기 전용 연결은 DDL을 실행하지 않는다).
- `Open` 전체를 하나의 transaction으로 감싸지 않는다. 보충 변경들이 FK OFF 같은 transaction 밖 설정과 각자 transaction을 쓴다.
- 자동 commit DDL을 오류로 막지 않는다. 남은 자동 commit DDL은 열 추가뿐이고 인덱스를 만들지 않는다. 뒤에 누가 자동 commit으로 인덱스를 만들면 그 statement와 `ANALYZE` 사이(같은 연결의 연속 두 commit)만 남으며, §5의 "인덱스를 만드는 DDL은 transaction 안에서 실행한다" 문장이 리뷰 기준이다.
- 운영 중 주기적 재분석·닫을 때 분석은 하지 않는다. 통계는 Open마다(엔진 자식 시작·CLI 실행) 새로 쓰이므로 그 사이 자료 분포 변화는 다음 Open이 반영한다.
- Open 끝의 `ANALYZE`에 "통계가 없을 때만" 같은 조건을 두지 않는다. 조건을 세면 빈 표에 인덱스가 생긴 뒤 자료가 들어온 경우처럼 빠지는 경우가 생기고, 비용은 Open당 0.09초다.
- 빈 표의 인덱스에 통계를 흉내 내어 넣지 않는다.
- `events_kind` 인덱스를 지우거나 바꾸지 않는다. 통계가 있으면 플래너가 맞게 고른다(§0 측정).
- 이미 통계 없이 시작된 조회를 끊는 일은 하지 않는다(screen-read-cancel Goal의 범위이며, 그 Goal도 진행 중 step은 끊지 않는다).

## 4. Task

Task가 하나이므로 그 Task의 독립 리뷰가 Goal 리뷰다.

1. **`schema-analyze` — 쓰기 연결이 schema를 바꾼 statement 뒤 ANALYZE를 실행한다** (production 약 22줄 + 테스트 2종 + 문서). 읽기: 이 설계 §0~3, DESIGN §5(`Open`의 멱등 적용·예외 표·기본 인덱스), §5.2 추가만 하는 변경·읽기 전용 연결·커밋 알림. 코드: `core/store/changes.go`, `core/store/store.go`, `core/store/contract_store_open_test.go`. 부족한 것: 1-1~1-5. 완료 조건: §0 결과 1~6이 반영되고, `TestStoreOpen`에 `IndexStats`·`IndexStatsAtomic` 경우가 있으며 기존 `RunsRebuild*`·`EventsKindIndex`·`CommitSignals` 검사가 바뀐 경로에서 통과하고 gate가 통과한다. 리뷰 전 필수 검사는 Task 카드의 `checks`와 같은 `go test ./core/store -run '^(TestStoreOpen|TestCommitSignals)$' -count=1`이다. 전체 검사는 gate가 한다. 변경 허용 경로: `core/store/changes.go`, `core/store/store.go`, `core/store/contract_store_open_test.go`, `docs/core/design/05-storage.md`, `docs/core/TESTS.md`.

설계자 확인: 위 리뷰 전 필수 검사 명령을 적힌 그대로 2026-10-26 main `df9d2ab0`에서 실행해 exit 0이었다(4.0 s).
