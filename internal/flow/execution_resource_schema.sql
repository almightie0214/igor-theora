-- Resource lifetime follows the execution slot, including quarantine. Slot
-- deletion is already guarded by exact Run/epoch/token and settled evidence.
CREATE TABLE IF NOT EXISTS flow_execution_resources (
 project TEXT NOT NULL, run_id TEXT NOT NULL, resources BLOB NOT NULL,
 PRIMARY KEY(project,run_id),
 FOREIGN KEY(project,run_id) REFERENCES flow_slots(project,run_id) ON DELETE CASCADE
);
