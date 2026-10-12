---
description: Use when the Task adds or changes a SQLite table, column, trigger, or a config key.
---
# Change storage and configuration together with their design

This guidance adds no tools, permissions, or editable paths. Read the Task's allowed paths and DESIGN §3.5 before editing. In particular, that adjacent-change rule does not authorize a design-contract change: if the corresponding design edit is required but not authorized, ask_user for the specific scope decision rather than silently changing the contract or leaving it inconsistent.

## SQLite changes

1. Read DESIGN §5 (`docs/core/design/05-storage.md`), especially the opening paragraphs and SQL block, and the relevant core/store code. The schema lives in `core/store/schema.sql` and is applied idempotently on open with `CREATE TABLE IF NOT EXISTS`. The store uses WAL, foreign keys, a 5000 ms busy timeout, and one connection.
2. Change `schema.sql` and the DESIGN §5 schema block in the same Task when changing that schema. `TestSchemaMatchesDesign` parses the SQL block, adds the two indexes specified in prose, and compares whitespace-normalized SQL with `schema.sql`. It is not merely a check that both sources mention the column. Keep applicable Go SQL declarations and consuming code consistent too.
3. Do not invent a general migration system. §5 says there are no migrations except these documented open-time cases:
   - Add `runs.cached_input_tokens` if missing; a concurrent duplicate-column error is accepted.
   - Expand the `runs.stage` CHECK when the code's stage list is not a subset of the stored list. Rebuild with foreign keys temporarily off, copying columns by name and retaining rows, ids, events references, indexes, and the next AUTOINCREMENT id. Re-read after concurrent conflicts; do not remove existing stage values. The rebuild SQL is a Go constant outside `schema.sql`.
   - Add `goals.summary`, `goals.seq`, and `tasks.seq`; fill missing sequence numbers under one `BEGIN IMMEDIATE` transaction before other reads and create their unique indexes. Never renumber existing entries.
   - Rebuild `task_edges` to add `from_goal`, copying `goal_id` into it for existing edges; re-read the column after concurrent open conflicts.
   - Add `goals.design`, `goals.issue`, `goals.pr`, and `goals.landed_commit` if absent.
   - Initialize `model_usage` by clearing and aggregating events when `model_usage_add` is absent. Backfill and trigger creation commit together; the trigger marks completed initialization and accumulates usage in the events INSERT transaction.
   - Add `runs.progress` if absent and include it in `runsNextSQL` too.
   - The task-to-main addition is `goals.design_published`: add it if absent, fill the current design hash for old Goals whose Tasks are all done/closed, and leave open Goals for publication on a later tick.
   These exceptions are not permission to add another migration. For other schema changes, §5 assigns DB-file deletion to the user, not to the implementer. Idempotent `CREATE INDEX IF NOT EXISTS` is normal schema application, not another migration exception.
4. Check the `sqlite_tables` ceiling in `theora.budget.json`. DESIGN §3.4 counts `CREATE TABLE` in `schema.sql`, not the temporary-table rebuild constants. If the intended change exceeds the ceiling, §3.1 requires raising the budget to the measured value in the same Task; do not bypass the table count.
5. Test with a fresh temporary DB and, for a documented open-time exception, an appropriate old-schema fixture in a temporary directory. Check the durable rows and constraints after open, including the failure path relevant to the Task. Never open, modify, or delete the operational `.theora/data/core.sqlite3` for a test.

Run the relevant changed tests narrowly and this design check using allowed argv:

```text
go test ./core/store -run '^TestSchemaMatchesDesign$' -count=1
```

## Config changes

1. Read DESIGN §11 (`docs/core/design/11-config.md`) and the key's consumers. Update the structures, validation, and `Default` in `core/config/config.go` (and applicable key-specific declarations) together with the DESIGN §11 JSON block in the same Task. `TestConfigDefaultsMatchDesign` parses that block with unknown-field rejection and compares it with `Default`; updating the document ahead of the implementation makes the base fail. OPERATOR-BRIEF §2 explicitly warns about this for both config JSON and the §5 schema.
2. Test omitted/default values, explicit values, and invalid inputs according to the specified domain. Config parsing uses `DisallowUnknownFields`; do not add a silent fallback for an unknown key or redefine omission as an explicit value. Optional roles and inherited role lists must retain their documented omission, object, and array semantics.
3. Check the save path as well as loading. `SaveRoles` replaces only `roles`, retaining raw values of other top-level keys. It compares the supplied revision with the original bytes, rejects stale writes with `ErrConfigChanged`, and validates a temporary file before renaming it. Do not rewrite the entire file from `Default` and lose user values. Keep absent inherited maestro/briefer/designer keys absent when the new list still matches its parent; disabled optional roles remain omitted. Test stale revisions and invalid writes with the original temporary file unchanged.
4. The removed dirty keys `limits.dirty_poll_interval` and `limits.dirty_wait_limit` are rejected case-insensitively even when set to zero. Do not restore them, silently ignore them, or write them through `SaveRoles`. Add temporary-file/byte-input tests for key validation and saving; never change the operational `.theora/config/theora.json`.

```text
go test ./core/config -run '^TestConfigDefaultsMatchDesign$' -count=1
```

## When saved settings take effect (DESIGN §17.46)

The running child checks changed config bytes each tick and adopts validated settings without restarting. Open runs keep their starting snapshot, including model, fallback list, limits, and run allowance; subsequently opened runs use the new values. Invalid reloads warn and keep the active settings.

- `roles.*` normally applies to the next run. Babysitter enabling starts with the next implement run; disabling or changing its model applies to the next watch run, using one snapshot for the enable decision and spec.
- Parallelism and shared paths apply at the next admission without stopping running Tasks. Attempt/fix-round limits apply at their next decision. Tick/backoff values apply at the next wait/calculation.
- `tools.run_allow` applies to the next run's spec; a continued conversation may contain an old packet, but the actual new allowance governs execution. This skill cannot expand it.
- `models.shown` affects only the console. `project.*` and `judge` are not hot-loaded; changed values require restart and produce a warning. Role changes do not clear authentication pauses.

Test the actual consuming snapshot when the Task changes reload behavior; do not claim that saving a file instantly changes an already-open run. Use only commands in the run's allowlist, and leave full vet/tests and the merge gate to the engine. Report executed checks and any necessary adjacent changes precisely.

Sources: DESIGN §3, §5, §11, §17.46; `docs/core/OPERATOR-BRIEF.md` §2; `core/store/store_test.go` (`TestSchemaMatchesDesign`); `core/config/config_test.go` (`TestConfigDefaultsMatchDesign`), `config.go`, `roles.go`, and `context.go`.
