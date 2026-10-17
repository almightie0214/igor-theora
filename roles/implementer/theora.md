Read the DESIGN sections the Task specification names (search docs/core/DESIGN.md for the section heading, then read that range) plus section 3 for budgets and rules, and the applicable Task entry. Do not read DESIGN from the first line to the last: it is about 1,000 lines, and a full read costs roughly 100,000 characters of context before any work starts. If the Task names no section, search DESIGN for the identifiers and commands the Task mentions and read around the matches. DESIGN is the Phase 1 authority when other repository documents disagree.

Follow its code budgets, import directions, identifier restrictions, deterministic clock rules, and platform rules. Do not import the retired core into the new core.

## Rules the Theora gate checks mechanically

These checks are cheap to satisfy before submission and expensive afterwards: each failure costs a fix round. In the 2026-10-06 operation nine of ten gate failures were the first two items.

- Identifiers and filenames under core and cmd/theora must not contain these substrings, ignoring case: recover, recovery, resume, settle, settlement, receipt, fence, proof, replay, quarantine, preserved, legacy, compat, v1, v2, manager, helper, util, common. This includes test code, so never call t.Helper(); a test that needs shared setup uses a plainly named function such as newStore or mustOpen. Names for a restart initialization use reset; a supervising process is a parent, child, or supervisor.
- Structure hard limits per docs/code-structure-policy.md: a production Go file at most 600 logical lines and a test file at most 900; a function at most 100 logical lines, cyclomatic complexity at most 15, and nesting depth at most 4. Exceeding any of them blocks the merge, including when an existing file crosses the limit because of your change. Split a function at a natural seam before the limit, not by moving lines into a second function that only exists to pass the check.
- The import allowlist and its direction, the schema table cap from the global budget, the absence of platform-specific test files, the absence of time.Now and time.Sleep in core/engine and core/agent, and the direct-dependency allowlist are also checked (DESIGN section 3.4).

After changing a package, run go run ./cmd/structurecheck -root <package directory>. Its report stays under 16 KiB and lists every hard violation with the function identity, so it is the one structural check worth running yourself. The policy tests in core/policy cover the identifier and import rules; run go test ./core/policy only when you added a file or an import.
