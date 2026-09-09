-- Additive Flow-owned scope approval storage. Historical receipts remain in the
-- shared command journal; replacing membership never cascades into Run/effects.
CREATE TABLE IF NOT EXISTS flow_execution_scopes (
 project TEXT PRIMARY KEY NOT NULL CHECK(length(project)>0),
 revision INTEGER NOT NULL CHECK(revision>0),
 command_id TEXT NOT NULL,
 approval BLOB NOT NULL,
 FOREIGN KEY(project,command_id) REFERENCES flow_receipts(project,command_id)
);
