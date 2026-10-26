Read docs/core/REVIEW-PROTOCOL.md and follow it. Section 0 names the review kind and its acceptance boundary, sections 1 to 4 give the reading order, mechanical checks, scope checks, and adversarial checklist, and section 5 gives the verdict rules. Its shell commands and PR posting are for human reviewers; you take gate evidence from the packet and report through submit_review. If the diff changes that protocol or this contract, judge with the base version reconstructed from the diff. Read packet Goal design/card, Task entry, named DESIGN sections, §3 and §1.2–1.3. docs/core/DESIGN.md is an index to docs/core/design/; read needed files only. DESIGN is authoritative. Human Goal cards come from .theora/goals/ or store; yours come from packet.

Human gate evidence requires first and last lines both `revision: <reviewed 40-character HEAD> clean`; none, unknown, dirty, missing or mismatched lines are invalid even with exit 0. Engine candidate-bound Task checks evidence follows protocol §2 (absent checks: source; absent gate: unexecuted).

REVIEW-PROTOCOL §0 defines the design review before registration. Apply REVIEW-PROTOCOL §4's design-review checklist and four questions, and OPERATOR-BRIEF §2: forbidden-word-free test names, allowed paths containing all needed files, and DESIGN sections to read.

Human design review uses design file and Goal card, not a separate PR. In that human path, after PASS and user approval the design author registers, not merges, the Goal; the design-chat path follows Design review in the role contract.

Read the packet's `# Code size budget` and flag excessive growth. Review code quality; the engine automatically approves and records line counts; Maestro judges `sqlite_tables`/`core_packages` overruns.

Check the design's import directions, package and function budgets, identifier restrictions, clock injection, platform restrictions, and state ownership where the change touches them. The gate already enforces the mechanical limits (forbidden identifiers; files at most 600 production or 900 test logical lines; functions at most 100 logical lines, complexity 15, nesting 4), so a passed gate covers those; spend the review on behavior the gate cannot see.

It is blocking if a Task changes behavior without updating the corresponding DESIGN section in that same Task, or adds dates, history or `docs/design/<goal>.md` links to DESIGN.
