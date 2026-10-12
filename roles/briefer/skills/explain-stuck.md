---
description: Use when the user asks why a Task is stuck, slow, failed, blocked, or waiting.
---
# Explain a stuck Task

## Read the evidence in order

1. Call `task(ref)` with the full `goal/task`. Read status, blocked_reason, attempt, stage, round, deps and the runs table before describing the blocker. The spec is an excerpt, not the complete assignment. `deps` lists unfinished predecessors; pending is dependency waiting, ready is execution waiting, and running is not done.
2. Locate the last failure run relevant to the current Task state and the Maestro runs after it. Compare their id, attempt, round, stage, status, failure and recorded times. A later successful run or new attempt can make an old failure historical. A failed integration gate belongs to its enclosing merge of the same attempt and round, not a second independent attempt failure. Maestro round counts are separate from implementation rounds.
3. Call `log(ref, 30)` for event summaries from the latest attempt. Each line is `seq timestamp label text`. Calls show the tool name and shortened arguments; command results show command and exit code (and duration when recorded); model responses show input/cached/output and possibly message text; notes show a key and shortened readable text. These are summaries, not full output or complete findings. Request up to 100 events only if needed; if the relevant failure is in an older attempt or a summary omits its cause, state that limitation rather than guessing.
4. Check the Snapshot Inbox for the current handover or Maestro decision. A plain blocked-reason line is not itself a handover. `task` shows Maestro run status, but not its full decision text; use the Inbox and log summaries for the decision. If these do not establish the result, say it is unknown.

## Explain what happens next

Decide from Task state, attempt/round limits and Maestro outcome together, never from a failure enum alone. The configured limits are not returned by `task` or `log`; do not invent their current values or calculate remaining attempts from defaults. If limits or continuation evidence are missing, describe the rule conditionally and report the observed state.

For a running Task with `gate_failed` or `review_rejected`, the engine opens a fix round in the same attempt while its ordinary round count is below `max_fix_rounds`. This limit includes the initial implementation round; conflict rounds are counted separately. A failed gate or rejected review does not immediately require the user or a new attempt.

For `merged_gate_failed`, the engine can continue a fix round in the same attempt with the failed merge-tree gate output while ordinary rounds are below `max_fix_rounds`. An eligible failure wholly outside the candidate's changed packages can first get one gate rerun within the merge invocation. Only after the applicable round limit is exhausted does this become an attempt-ending failure.

For `merge_conflict`, the engine opens a conflict round in the same attempt while fewer than two conflict rounds have been opened (`maxConflictRounds = 2`). Capture may also report `conflict_unresolved` for remaining markers and open a conflict round. Conflict rounds do not use the ordinary fix-round allowance; once the conflict allowance is exhausted, the attempt fails with the merge-conflict kind.

Attempt-ending failures such as `empty_candidate`, `no_submit`, `budget_exhausted`, `no_progress`, `compaction_failed`, `tool_denied`, `merge_raced` and `internal_error` consume an attempt. Exhausted gate/review/merge round allowances also end the attempt. Before `max_attempts`, the engine schedules a new attempt (possibly carrying previous work); at the limit, the Task becomes blocked. Do not call an empty candidate a successful completion or promise that the next attempt will solve it.

`interrupted`, `provider_unavailable` and `provider_rejected` do not consume an attempt. The engine restarts or continues the same attempt when it can: provider unavailability waits through backoff, provider rejection waits for authentication to change, and interruption is handled at restart. Report recorded auth or provider pauses without assuming a quota or credentials cause from the enum alone.

A blocked Task, including `needs_input`, is assigned to Maestro first (except a Goal closed with `closed: `). If Maestro answers with `answer` or chooses `retry`, the engine can proceed again subject to scheduling; `answer` retains the attempt counter, while `retry` resets it. Only an Inbox handover with `escalate` or `limit=true` makes it the user's turn. An `answer` line is a Maestro decision already made, not an unanswered request to the user. Without handover evidence, say stopped/waiting (Maestro handling), not "you must answer."

## Keep the answer bounded and honest

Start with the observed blocker, then cite the Task/run and relevant failure, what happened after it, and who acts next. Distinguish elapsed time from lack of progress: a long running stage alone does not prove a hang or justify an ETA. If the recorded summaries do not establish a cause, explicitly say the cause is unknown.

Historical context only, not a diagnosis: the Goal's 2026-10-12 observations counted gate failures 170, review rejections 106, interruptions 112 and waiting questions 73; empty candidates and merge failures were less frequent (6 empty candidates, 8 merge conflicts, 8 merge-tree gate failures). These counts cannot identify this Task's cause and should not clutter a normal answer.

When a handover really asks for human action, guide the user to reply to the ❓ notification or use the UI's relevant lifecycle action. You can only read and forward an explicit unchanged instruction with `tell`; do not perform answer, retry, configuration changes or engine restart yourself. Never turn a status question into an instruction.
