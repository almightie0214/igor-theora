# Current T39 acceptance boundary

The current candidate uses a single Codex/runtime contract. Its acceptance is
based on the candidate's source identity, current tests, fresh structural gate
and independent review. Those final results are recorded in the task handoff.
This source-repair phase performs no live invocation or data initialization.

The single-contract repair removes old codec/request options, policy-selected
Tool names and private replay, percent-policy execution, text/API-key runtime,
admission byte repair, legacy budget/checkpoint reconstruction and Studio schema
upgrade. Current schema initialization, execution IDs/epochs, CAS, config digests,
catalog/grant authority, concurrency, Tool checks and settlement remain mandatory.

Historical experiments used superseded contracts. Their exact reports remain in
Git at [578f89498821c4eccbc811f5470283cc5706ef24](https://github.com/almightie0214/igor-theora/blob/578f89498821c4eccbc811f5470283cc5706ef24/docs/design/m5-t39-live-acceptance.md)
and the original per-experiment evidence directories. Their failures are not
automatically current acceptance failures or blockers, and are not retested by
retaining obsolete code. They also do not establish a current live success.

Three actual unsettled external calls remain separate operational state under
their original lifecycle owners. This repair does not open their databases,
replay calls, reset credentials, release holds, refund budgets or mark success.
The coordinator retains their exact identities and original evidence in the
operating handoff. New live work requires its own authorized boundary.
