---
description: Use when the Task adds or changes a SQLite table, column, trigger, or a config key.
---
# Change storage and configuration together with their design

## SQLite changes

1. Read DESIGN §5 and the relevant core/store code. `core/store/schema.sql` is the only schema source: tables, indexes and triggers live there, and the store applies it on open. The store uses WAL, foreign keys, a 5000 ms busy timeout, and one connection.
2. Change `schema.sql` and the consuming Go code in the same Task. Keep the SQL executable on a fresh temporary DB.
3. Never add migration code: no `ALTER` on open, no table rebuilds, no backfills, no `pragma_table_info` checks, no activation flags. An existing database is converted by a one-off script outside the binary, or reset; the store refuses a database whose `user_version` differs.
4. Put each domain fact in its own table owned by its store code. `events` is a log; do not store questions, answers, decisions, waits or usage in event JSON.
5. Test with a fresh temporary DB. Check the durable rows and constraints after open, including the failure path relevant to the Task. Never open, modify, or delete the operational `.theora/data/core.sqlite3` for a test.

관련 변경 테스트 이름으로 `-run` 범위를 좁히고, open 계약을 바꿨다면 다음처럼 검사한다. 구현자(lane 포함)의 `run`은 비어 있지 않은 `-run`을 정확히 한 번 요구하며 `...` 패키지·`-count` 등 허용 목록 밖 플래그를 거부한다. 전체·반복 검사는 엔진이 한다. 반복 검사가 필요하면 Task `checks`에 두며 엔진이 review에서 실행하므로 직접 돌릴 필요가 없다. 전체 검사는 review PASS 뒤 프로젝트 gate가 한다:

```text
go test ./core/store -run '^TestStoreOpen$'
```

## Config changes

1. Read DESIGN §11 and the key's consumers. Update the structures, validation, and `Default` in `core/config/config.go` together.
2. Test omitted/default values, explicit values and invalid input for the area. Do not add per-key ignore, rename or conversion code for old keys.
3. Test the save path as well as loading: saves validate the bytes to publish, write through a temporary file and rename, and must not rewrite the user's other values from `Default`.
4. A removed key needs no code. Test key handling with temporary files or byte input; never change the operational `.theora/config/theora.json`.

```text
go test ./core/config -run '^TestConfigParsing$'
```

## When saved settings take effect (DESIGN §11·§15)

The running child checks changed config bytes on wake and adopts validated settings without restarting. Open runs keep their starting snapshot, including model, fallback list, and limits; subsequently opened runs use the new values. Invalid reloads warn and keep the active settings.

- `roles.*` normally applies to the next run. Open runs keep their starting snapshot.
- Parallelism and shared paths apply at the next admission without stopping running Tasks. Backoff values apply at the next calculation.
- `models.shown` affects only the console. `project.*` and `judge` are not hot-loaded; changed values require restart and produce a warning. Role changes do not clear authentication pauses.

Test the actual consuming snapshot when the Task changes reload behavior; do not claim that saving a file instantly changes an already-open run.

Sources: DESIGN §3, §5, §11, §15; `core/store/schema.sql`; `core/config/config.go`, `roles.go`, and `context.go`.
