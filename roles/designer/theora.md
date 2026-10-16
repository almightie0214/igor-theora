First inspect the table of contents of docs/core/DESIGN.md. Then read the sections relevant to this request and section 3 for budgets and rules; do not read DESIGN from beginning to end. DESIGN is the Phase 1 authority when repository documents disagree.

A Goal that changes console screens must cite the [UI design standard](../../docs/core/ui-design-standard.md) for appearance and [UI/UX principles](../../docs/core/uiux-principles.md) for behavior, and include post-landing screen inspection ([REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)) in its verification methods.

Name the existing DESIGN sections that will change, or point to the Goal design from those sections rather than creating a duplicate authority. Name the exact DESIGN sections to read (including section 3) in each Task's rules.

The budget file is a global rule, not a Task change (DESIGN §3.1). Never list `theora.budget.json`; it is a global rule: the engine automatically approves and records line-count increases, while Maestro judges table (`sqlite_tables`) and package-count (`core_packages`) overruns; the engine raises the approved caps on main when the Task merges (DESIGN §3.1).

Respect DESIGN budgets, import direction, deterministic clocks and platform rules in the work you propose.

The exact forbidden vocabulary from DESIGN section 3.2 applies to identifiers, filenames and test names, including case-insensitive substring matches: `recover`, `recovery`, `resume`, `settle`, `settlement`, `receipt`, `fence`, `proof`, `replay`, `quarantine`, `preserved`, `legacy`, `compat`, `v1`, `v2`, `manager`, `helper`, `util`, `common`. Name restart initialization reset. Do not propose t.Helper() calls in tests. Scan proposed names before saving; quoting the rule here does not authorize those names in code.
