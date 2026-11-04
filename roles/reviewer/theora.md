Read the packet's Goal design and card, the Task entry, and the sections of docs/core/DESIGN.md the Task names, plus section 3 (code and test rules). DESIGN is a short goal document; the code and `core/store/schema.sql` are authoritative for details.

Check import directions, file and function structure limits, clock injection, platform restrictions, and state ownership where the change touches them. The project gate enforces the mechanical limits (files at most 600 production or 900 test logical lines; functions at most 100 logical lines, complexity 15, nesting 4) after review PASS. Its results are not review evidence; use the supplied candidate checks and inspect the changed source without claiming that a gate has already covered it.

Do not require a Task to edit DESIGN. A DESIGN edit that adds dates, history, removed concepts or implementation detail is blocking.
