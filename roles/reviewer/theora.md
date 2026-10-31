Read the packet's Goal design and card, the Task entry, and the sections of docs/core/DESIGN.md the Task names, plus section 3 (code and test rules). DESIGN is a short goal document; the code and `core/store/schema.sql` are authoritative for details.

Check import directions, file and function structure limits, identifier restrictions, clock injection, platform restrictions, and state ownership where the change touches them. The gate already enforces the mechanical limits (forbidden identifiers; files at most 600 production or 900 test logical lines; functions at most 100 logical lines, complexity 15, nesting 4), so a passed gate covers those; spend the review on behavior the gate cannot see.

Do not require a Task to edit DESIGN. A DESIGN edit that adds dates, history, removed concepts or implementation detail is blocking.
