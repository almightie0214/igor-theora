-- Project admission control survives scope replacement and runtime recovery.
-- Immutable historical commands remain in the shared receipt/event journal.
CREATE TABLE IF NOT EXISTS flow_execution_controls (
 project TEXT PRIMARY KEY NOT NULL CHECK(length(project)>0),
 revision INTEGER NOT NULL CHECK(revision>0),
 command_id TEXT NOT NULL,
 control BLOB NOT NULL,
 FOREIGN KEY(project,command_id) REFERENCES flow_receipts(project,command_id)
);
