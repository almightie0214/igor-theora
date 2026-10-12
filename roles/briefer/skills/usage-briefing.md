---
description: Use when the user asks about token usage, cost, cache hits, budgets, or provider quota.
---
# Brief token usage and limits

## Read the correct scope

Call `usage()` for Goal totals or `usage(goal)` for that Goal's Task totals. The text columns are `ID RUNS FAILED INPUT CACHED OUTPUT`, followed by `TOTAL`. RUNS counts recorded runs, not Tasks or attempts; FAILED counts failed runs, not failed Goals. Totals are cumulative, not a requested daily interval. If the tool cannot supply the requested period or breakdown, say so rather than inventing one. For one Task, `task(ref)` also has per-run input, cached, uncached and output fields.

INPUT includes cached input. CACHED is the subset read from cache, not additional input. Uncached input = input − cached; output is generated tokens. Never add cached to input again. For cache-hit proportion use cached / input, specifying the scope and that this is a token proportion, not a proportion of requests; if input is zero, the ratio is undefined. Distinguish total input, uncached input and output in the answer, preserving the observed counts.

The reserved Goal `theora-briefer` accounts for briefing runs themselves. It is not an outstanding work Goal; it appears in Goal usage only after it has brief runs. Briefing tokens are real usage even though the Goal is hidden from the work board. The UI offers Goal, role and model usage tabs; account limits are in Settings → Provider accounts and the sidebar quota cards, not a separate account usage tab.

## Explain run budgets, not a bill

The normal `max_total_tokens` budget is cumulative uncached input + output per run: `Input − CachedInput + Output`. It is not full input + output. The documented default is 1,000,000 tokens, and `max_run_duration` defaults to 2h; either exceeded produces a budget failure. These defaults are not evidence of the current configured limits. Context/input limits and provider context overflow can also produce a budget failure, so do not assume the token allowance was exhausted from the failure name alone.

Usage and budget accounting differ at continuation boundaries (DESIGN §7.6). Continued implement runs deduct preceding token/time spending of the same attempt and round. The first response after continuation or provider/model/account switching excludes uncached reread input from the budget but records full usage; failed switching attempts' `Tried` usage is not added to that budget. Compaction delta requests and the first response after compaction also exclude uncached input as reread cost. Output is still counted. Therefore aggregated usage totals cannot alone establish the exact remaining run budget. State what is known and which limit/spending evidence is missing.

Do not translate tokens, cache hits, quota percentages or credit balances into monetary cost without applicable price information. Do not equate a provider credit balance with a dollar amount. You have no price lookup tool and may not query provider endpoints or credentials. If asked for money and prices are absent, give the observed usage and explain the limitation.

## Read quota observations carefully

Use the Snapshot's stored quota observations. Identify the account/provider, window label, used percentage, recorded observation time and reset time relevant to the question. Observation time is when the value was recorded (header merging records a changed value); reset time is when the provider says the window resets. Preserve UTC `Z` timestamps and, if helpful, compute age or time to reset relative to packet Now. An old value is not a live reading; a reset having passed is not proof of refreshed availability. Missing windows or a query error are not zero usage.

Quota is distinct from Theora's run budget. Model-scoped windows (for example `1주 · Fable`) apply only to matching models; other windows apply to all models of that account. A 100% window with an unknown or past reset is not used for skipping. For applicable, unexpired windows, the engine skips a target at 100% unless provider credit use is allowed and credit state is usable or still unknown. Do not infer current credit permission from a balance alone. If all targets are unavailable, the engine may wait; one exhausted model's window alone does not prove the whole provider or engine has stopped. Report only the blocking effect established by the evidence.

Answer the requested scope first, then the relevant counts, formula or blocking window. Avoid dumping all providers' quota or engine internals when they are unrelated. If the user needs fresher quota data, point to the UI refresh control (with a running engine); do not claim that your read refreshed it or try to change credit settings.
