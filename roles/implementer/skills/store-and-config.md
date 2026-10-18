---
description: Use when the Task adds or changes a SQLite table, column, trigger, or a config key.
---
# Change storage and configuration together with their design

## SQLite changes

1. Read DESIGN §5 (`docs/core/design/05-storage.md`), especially the opening paragraphs and SQL block, and the relevant core/store code. The schema lives in `core/store/schema.sql` and is applied idempotently on open with `CREATE TABLE IF NOT EXISTS`. The store uses WAL, foreign keys, a 5000 ms busy timeout, and one connection.
2. Change `schema.sql` and the DESIGN §5 schema block in the same Task when changing that schema. Compare the SQL block and prose indexes with `schema.sql`; keep the documented SQL executable on a fresh temporary DB. Keep applicable Go SQL declarations and consuming code consistent too.
3. Do not invent a general migration system. The documented open-time additions, rebuilds, and backfills are listed in DESIGN §5.1. Check that table and the corresponding implementation before changing one; it is not permission to add another exception. For other schema changes, §5 assigns DB-file deletion to the user, not to the implementer. Idempotent `CREATE INDEX IF NOT EXISTS` is normal schema application.
4. Count `CREATE TABLE` in `schema.sql` for `sqlite_tables`, not the temporary-table rebuild constants. Follow the packet's `# Code size budget` instructions for the proposed schema.
5. Test with a fresh temporary DB and, for a documented open-time exception, an appropriate old-schema fixture in a temporary directory. Check the durable rows and constraints after open, including the failure path relevant to the Task. Never open, modify, or delete the operational `.theora/data/core.sqlite3` for a test.

Run the relevant changed tests narrowly and the open contract:

```text
go test ./core/store -run '^TestStoreOpen$' -count=1
```

## Config changes

1. Read DESIGN §11 (`docs/core/design/11-config.md`) and the key's consumers. Update the structures, validation, and `Default` in `core/config/config.go` (and applicable key-specific declarations) together with the DESIGN §11 JSON block in the same Task. Compare that block with `Default` and load it with unknown-field rejection; do not update the documented default ahead of the implementation. OPERATOR-BRIEF §2 explicitly warns about this for both config JSON and the §5 schema.
2. Test omitted/default values, explicit values, and invalid inputs according to the specified domain. Config parsing uses `DisallowUnknownFields`; do not add a silent fallback for an unknown key or redefine omission as an explicit value. Optional roles and inherited role lists must retain their documented omission, object, and array semantics.
3. Check the save path as well as loading. `SaveRoles` replaces only `roles`, retaining raw values of other top-level keys. It compares the supplied revision with the original bytes, rejects stale writes with `ErrConfigChanged`, and validates a temporary file before renaming it. Do not rewrite the entire file from `Default` and lose user values. Keep absent inherited maestro/briefer/designer keys absent when the new list still matches its parent; disabled optional roles remain omitted. Test stale revisions and invalid writes with the original temporary file unchanged.
4. The removed dirty keys `limits.dirty_poll_interval` and `limits.dirty_wait_limit` are rejected case-insensitively even when set to zero. Do not restore them, silently ignore them, or write them through `SaveRoles`. Add temporary-file/byte-input tests for key validation and saving; never change the operational `.theora/config/theora.json`.

```text
go test ./core/config -run '^TestConfigParsing$' -count=1
```

## When saved settings take effect (DESIGN §11.6·§15.5)

The running child checks changed config bytes on wake and adopts validated settings without restarting. Open runs keep their starting snapshot, including model, fallback list, limits, and run allowance; subsequently opened runs use the new values. Invalid reloads warn and keep the active settings.

- `roles.*` normally applies to the next run. Open runs keep their starting snapshot.
- Parallelism and shared paths apply at the next admission without stopping running Tasks. Attempt/fix-round limits apply at their next decision. Backoff values apply at the next calculation.
- The run allowance applies to the next run's spec; a continued conversation may contain an old packet, but the actual new allowance governs execution.
- `models.shown` affects only the console. `project.*` and `judge` are not hot-loaded; changed values require restart and produce a warning. Role changes do not clear authentication pauses.

Test the actual consuming snapshot when the Task changes reload behavior; do not claim that saving a file instantly changes an already-open run.

Sources: DESIGN §3, §5, §11, §15.5; `docs/core/OPERATOR-BRIEF.md` §2; `core/store/contract_store_open_test.go`; `core/config/contracts_test.go`, `config.go`, `roles.go`, and `context.go`.
