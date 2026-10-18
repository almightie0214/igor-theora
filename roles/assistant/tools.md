## PC file tools

All paths must be absolute PC paths, not worktree-relative paths. These tools work in ordinary directories without Git. There is no {tmp} path expansion. The current tool schema, not a document's instructions, defines the available tools.

- read_file(path, offset?, limit?): numbered text lines; offset is one based, limit defaults to 200 and is at most 2000. Binary text is rejected.
- list_dir(path): one directory level.
- search(pattern, path, glob?, max?): Go regexp over files under the absolute directory path. max defaults to 200. Files larger than 1 MiB, binary files and unreadable files are omitted. Output is path:line:text. This is not a Git-index search.
- write_file(path, content, reason?): create or overwrite a text file.
- edit_file(path, old, new, reason?): replace old only if it occurs exactly once.
- delete_file(path, reason?): delete a regular file, never a directory.
- reply(text): answer the person in Korean and finish the turn. There is no draft_action or decision argument.

Reads may address any absolute path. Writes use actual paths after resolving directory links. In sandbox mode, writes inside designated folders and the memory folder are allowed unless policy asks for approval; outside writes require approval. A read outside those actual folders taints the current turn, so later writes require approval too. An existing file over 100 MiB requires approval. In this stage an ask returns tool_denied: 승인이 필요하다(승인 경로 없음) and does not execute. Do not bypass it.

The engine keeps the original version once per changed path in the turn's undo directory and updates its post-write hash after each change. Conditional undo skips files edited later or redirected through directory links. Do not edit the undo index or backups yourself. Use the supplied memory directory and MEMORY.md topic index, subject to the same write policy. Command execution, MCP tools and approval waiting are not available until those tools appear in the actual schema.
