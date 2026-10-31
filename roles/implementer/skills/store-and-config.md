---
description: Use when the Task adds or changes a SQLite table, column, trigger, or a config key.
---
# Change storage and configuration together with their design

## SQLite changes

1. Read DESIGN §5 (`docs/core/design/05-storage.md`), especially the opening paragraphs and SQL block, and the relevant core/store code. The schema lives in `core/store/schema.sql` and is applied idempotently on open with `CREATE TABLE IF NOT EXISTS`. The store uses WAL, foreign keys, a 5000 ms busy timeout, and one connection.
2. Change `schema.sql` and the DESIGN §5 schema block in the same Task when changing that schema. Compare the SQL block and prose indexes with `schema.sql`; keep the documented SQL executable on a fresh temporary DB. Keep applicable Go SQL declarations and consuming code consistent too.
3. Do not invent a general migration system. The documented open-time additions, rebuilds, and backfills are listed in DESIGN §5.1. Check that table and the corresponding implementation before changing one; it is not permission to add another exception. For other schema changes, §5 assigns DB-file deletion to the user, not to the implementer. Idempotent `CREATE INDEX IF NOT EXISTS` is normal schema application.
4. Keep new tables within the Task's design and existing store ownership; table count does not require code-size budget approval.
5. Test with a fresh temporary DB and, for a documented open-time exception, an appropriate old-schema fixture in a temporary directory. Check the durable rows and constraints after open, including the failure path relevant to the Task. Never open, modify, or delete the operational `.theora/data/core.sqlite3` for a test.
6. `chat_marks`는 단일 TABLE이며 `Open`은 초기·전용 표만 있는 DB·VIEW·TABLE을 같은 immediate transaction에서 판정·이전한다. 전용 `telegram_messages`·`briefings`를 다시 만들지 않는다. 유효 다섯 표식과 실제 대상 `delivery` 출처·메타를 보존하고 전송 행·잘못된 key·출처 불명 턴을 출처로 승격하지 않는다. 이 변경의 owning contract는 `TestNoticeDataChange`다. 직전 지원 판본 검사는 고정한 준비 Open 설치 fixture의 새 연결·일반 쓰기·닫기·최종 재Open을 쓰며 실제 이전 바이너리 실행과 구분한다. 엔진·공유 UI·자동 복귀 대상의 준비 포함 관측은 DB의 중간 판본 선실행 이력과 다른 선행 조건이다 (§5.1–§5.2·§5.5·§15.2·§15.6).

Run the relevant changed tests narrowly and the open contract:

```text
go test ./core/store -run '^TestStoreOpen$' -count=1
```

## Config changes

1. Read DESIGN §11 (`docs/core/design/11-config.md`) and the key's consumers. Update the structures, validation, and `Default` in `core/config/config.go` (and applicable key-specific declarations) together with the DESIGN §11 JSON block in the same Task. Compare that block with `Default`, parse it and check that `Unknown` is empty; do not update the documented default ahead of the implementation. OPERATOR-BRIEF §2 explicitly warns about this for both config JSON and the §5 schema.
2. 생략/기본값·명시 값·무효 입력을 지정된 영역에 맞게 검사한다. `theora.json`은 모르는 키를 경로별 WARN과 함께 버리는 일반 규칙을 쓰므로 키별 거부·무시·변환 코드를 더하지 않는다. `roles.maestro`·`roles.briefer`도 모르는 키로 버린다. 네 선택 역할(curator·retro·checker·librarian)은 키 생략이면 꺼짐이다. 명시 항목의 provider·model·effort는 직접 필수 입력이며, object의 생략 `service_tier`만 reviewer 첫 항목을 상속한다. 명시 tier(빈 값·default 포함)와 배열은 상속하지 않는다.
3. 로드뿐 아니라 저장 경로도 검사한다. `SaveRole`은 잠금 안에서 현재 해석된 대상 역할과 `before`를 비교하고 불일치하면 `ErrConfigChanged`로 거부한다. 역할 키 하나만 교체하며 다른 아는 역할·최상위 키의 값 원문을 보존하고 모르는 키는 버린다. 게시할 바이트 자체를 검증한 뒤 임시 파일·rename으로 저장하며 `Default`로 전체를 다시 써 사용자 값을 잃지 않는다. 선택 역할은 빈 목록이면 키를 삭제하고 비지 않으면 항상 쓴다. 길이 1은 object로 쓰고 reviewer 첫 항목과 비교해 상속을 끊어야 할 때 tier `default`를 명시한다. 길이 2 이상은 비상속 배열로 쓴다. 저장→재Load의 꺼짐·tier·배열 의미와 stale `before`·무효 입력·삭제된 역할 쓰기 거부 시 원본 임시 설정 파일 무변경을 검사한다.
4. A removed key needs no code; it becomes an unknown key. Test key handling with temporary files or byte input; never change the operational `.theora/config/theora.json`.

```text
go test ./core/config -run '^TestConfigParsing$' -count=1
```

## When saved settings take effect (DESIGN §11.6·§15.5)

The running child checks changed config bytes on wake and adopts validated settings without restarting. Open runs keep their starting snapshot, including model, fallback list, and limits; subsequently opened runs use the new values. Invalid reloads warn and keep the active settings.

- `roles.*` normally applies to the next run. Open runs keep their starting snapshot.
- Parallelism and shared paths apply at the next admission without stopping running Tasks. Attempt/fix-round limits apply at their next decision. Backoff values apply at the next calculation.
- `models.shown` affects only the console. `project.*` and `judge` are not hot-loaded; changed values require restart and produce a warning. Role changes do not clear authentication pauses.

Test the actual consuming snapshot when the Task changes reload behavior; do not claim that saving a file instantly changes an already-open run.

Sources: DESIGN §3, §5, §11, §15.5; `docs/core/OPERATOR-BRIEF.md` §2; `core/store/contract_store_open_test.go`; `core/config/contracts_test.go`, `config.go`, `roles.go`, and `context.go`.
