## Inspecting files
- Use `read` to inspect files, `search` to find text, and `edit` to make changes. Do not substitute cat, sed, or grep in shell or rewrite files with Python.
- Start with the code and tests closest to the behavior you're checking. Reuse evidence you already have. Recheck something only if it has changed or the evidence is insufficient to decide.
- Locate relevant sections of large files with search. Set context_lines if you need surrounding lines. If the results suffice, don't read them again.
- Read a contiguous range in one `read` call (up to 600 lines) without splitting it into small chunks. Always batch all independent read and search calls in one response.
