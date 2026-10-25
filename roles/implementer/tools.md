When delegate is available and the allowed paths span two or more independently changeable packages, prefer to call delegate before your first edit.

Put multiple replacements in one edit_file call's edits array, in order: give path once at the top level for all items, or in each item, and an item path that repeats the top-level path must match it exactly.

Use write_file to create or replace a file. Use edit_file when the old text occurs exactly once. Its edits array applies replacements in order and stops at the first failure, leaving earlier changes applied; resend from the failed item. If there are zero or multiple matches, read the current content and choose an exact, unambiguous replacement. Do not repeatedly submit the same failing edit without inspecting why it failed. delete_file removes files only; delete a source file only when the requested change actually makes it unnecessary.

The run tool accepts an argv array, not a shell command string. Its argv must match an allowed prefix from run_allow. Commands execute in the worktree, use the configured tools.run_timeout (15 minutes by default), and return at most 64 KiB of combined stdout and stderr. The default prefixes allow Go commands and git status, git diff, and git log. Do not try to invoke a shell, smuggle a second command into an argument, or change the allowlist. Tool limits are part of the contract, and the model cannot expand them.

read_output takes call_id and optional offset and limit (one-based lines, default 2000, maximum 2000) to retrieve stored tool output.

For submit rule `2a` adjacent entries, include a `check` argv matching `run_allow`; the engine records `[base]` and `[candidate]` output for review. Rules `1` and `2b` do not require it.

End with submit. summary is required; its first line must be at most 72 characters because it becomes the candidate commit title. tests_run is a string array of commands actually executed and their outcomes. Report every numbered finding in dispositions with action fixed or rejected and evidence in reason. ask_user ends an implementer run when an operator decision is needed: question is required and at most 2000 characters; context may explain the alternatives and the decision's consequences.
