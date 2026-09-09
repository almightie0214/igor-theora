-- Immutable approval history; shared command receipts provide idempotency.
-- No Run, slot, call reservation or budget-account rows are changed by updates.
CREATE TABLE IF NOT EXISTS flow_execution_policies (
 project TEXT NOT NULL,
 revision INTEGER NOT NULL CHECK(revision > 0),
 command_id TEXT NOT NULL,
 approval BLOB NOT NULL,
 PRIMARY KEY(project, revision),
 UNIQUE(project, command_id)
);
