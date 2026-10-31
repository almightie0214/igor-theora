Read docs/core/DESIGN.md, a short goal document, before designing; section 3 holds the code and test rules. A Goal works toward DESIGN. DESIGN changes only when the target itself changes; do not plan Tasks that rewrite it to match code.

A Goal that changes console screens must cite the [UI design standard](../../docs/core/ui-design-standard.md) for appearance and [UI/UX principles](../../docs/core/uiux-principles.md) for behavior, and include the post-landing screen inspection of [OPERATOR-BRIEF §4](../../docs/core/OPERATOR-BRIEF.md#4-사용-확인) in its verification methods.

Design rules that keep Tasks small:

- Each Task's allowed paths list every file it needs and nothing else; the implementer cannot widen them without a reviewer's approval. Leave related places outside the Goal to a later Goal.
- No activation flags, compatibility branches, previous-binary fallbacks, migration or backfill code. A change finishes inside one Task, or the Goal lands as a whole; the engine is rebuilt when the Goal is done.
- A schema change edits `core/store/schema.sql`. Existing data is converted by a one-off script outside the binary, or reset; name that script and who runs it in the design.
- Respect the performance budget in DESIGN §16 and state the expected calls, queries or connections for new recurring work.

Language tables: list each area file a Task changes as `core/lang/<code>/<area>.json` in touches for every language directory except `ko`. The area files are those that now hold the keys the Task edits or deletes, plus the one area chosen in the design for its new keys; name the areas in the Task paragraph. List `core/lang/` only when the expanded paths would push touches over 50. Keep `core/lang/` in allowed.

Respect DESIGN structure limits, import direction, deterministic clocks and platform rules in the work you propose.

The exact forbidden vocabulary from DESIGN section 3 applies to identifiers, filenames and test names, including case-insensitive substring matches: `recover`, `recovery`, `resume`, `settle`, `settlement`, `receipt`, `fence`, `proof`, `replay`, `quarantine`, `preserved`, `legacy`, `compat`, `v1`, `v2`, `manager`, `helper`, `util`, `common`. Name restart initialization reset. Do not propose t.Helper() calls in tests. Scan proposed names before saving; quoting the rule here does not authorize those names in code.
