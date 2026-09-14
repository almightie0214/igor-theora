-- Durable outbox and a separate immutable delivery receipt. Ack is not repair
-- admission, effect settlement, or Maestro store ownership.
CREATE TABLE IF NOT EXISTS flow_integration_conflicts (
 identity TEXT PRIMARY KEY, project TEXT NOT NULL, run_id TEXT NOT NULL,
 result_id TEXT NOT NULL, sequence INTEGER NOT NULL UNIQUE REFERENCES flow_events(sequence),
 evidence BLOB NOT NULL, UNIQUE(project,run_id),
 FOREIGN KEY(project,run_id) REFERENCES flow_runs(project,id)
);
CREATE TABLE IF NOT EXISTS flow_integration_conflict_receipts (
 identity TEXT PRIMARY KEY REFERENCES flow_integration_conflicts(identity),
 evidence BLOB NOT NULL
);

-- One analysis admission per immutable conflict, independent of delivery/command IDs.
CREATE TABLE IF NOT EXISTS flow_conflict_analyses (
 identity TEXT PRIMARY KEY REFERENCES flow_integration_conflicts(identity),
 project TEXT NOT NULL, task_id TEXT NOT NULL, digest BLOB NOT NULL,
 evidence BLOB NOT NULL,
 FOREIGN KEY(project,task_id) REFERENCES flow_tasks(project,id)
);

-- One sealed repair per source conflict, including non-executing decisions.
CREATE TABLE IF NOT EXISTS flow_conflict_repairs (
 identity TEXT PRIMARY KEY REFERENCES flow_integration_conflicts(identity),
 project TEXT NOT NULL, task_id TEXT NOT NULL, digest BLOB NOT NULL,
 evidence BLOB NOT NULL,
 FOREIGN KEY(project,task_id) REFERENCES flow_tasks(project,id)
);

-- Queue ownership spans NodeRuns; a settled Run does not release the target.
CREATE TABLE IF NOT EXISTS flow_integration_queue (
 identity TEXT PRIMARY KEY, integration_git_target_key TEXT NOT NULL CHECK(length(integration_git_target_key)>0),
 project TEXT NOT NULL, goal_id TEXT NOT NULL, task_id TEXT NOT NULL,
 graph_id TEXT NOT NULL, prepare_node TEXT NOT NULL, branch_id TEXT NOT NULL,
 round INTEGER NOT NULL CHECK(round>0), priority INTEGER NOT NULL,
 ready_sequence INTEGER NOT NULL REFERENCES flow_events(sequence),
 reserved INTEGER NOT NULL DEFAULT 0 CHECK(reserved IN (0,1)),
 UNIQUE(project,graph_id,prepare_node),
 FOREIGN KEY(project,goal_id) REFERENCES flow_goals(project,id),
 FOREIGN KEY(project,task_id) REFERENCES flow_tasks(project,id)
);
CREATE UNIQUE INDEX IF NOT EXISTS flow_one_integration_git_target
 ON flow_integration_queue(integration_git_target_key) WHERE reserved=1;
CREATE INDEX IF NOT EXISTS flow_integration_order
 ON flow_integration_queue(integration_git_target_key,priority DESC,ready_sequence,identity);

-- Scheduling release never deletes retained per-Run resource quarantine.
CREATE TABLE IF NOT EXISTS flow_integration_releases (
 reservation TEXT PRIMARY KEY REFERENCES flow_integration_queue(identity),
 source_run TEXT NOT NULL, evidence BLOB NOT NULL
);

-- Append-only effect settlement; the original intent remains immutable.
CREATE TABLE IF NOT EXISTS flow_integration_settlements (
 intent TEXT PRIMARY KEY REFERENCES flow_integration_intents(identity),
 outcome TEXT NOT NULL CHECK(outcome IN ('head_changed','ref_confirmed')), evidence BLOB NOT NULL
);

-- Created before mutation; no replay or Run retry can grant a second dispatch.
CREATE TABLE IF NOT EXISTS flow_integration_intents (
 identity TEXT PRIMARY KEY,
 reservation TEXT NOT NULL UNIQUE REFERENCES flow_integration_queue(identity),
 project TEXT NOT NULL, run_id TEXT NOT NULL,
 state TEXT NOT NULL CHECK(state='unknown'), evidence BLOB NOT NULL,
 UNIQUE(project,run_id),
 FOREIGN KEY(project,run_id) REFERENCES flow_runs(project,id)
);
CREATE TABLE IF NOT EXISTS flow_gate_confirmations (
 project TEXT NOT NULL, run_id TEXT NOT NULL, result_digest BLOB NOT NULL, evidence BLOB NOT NULL,
 PRIMARY KEY(project,run_id), FOREIGN KEY(project,run_id) REFERENCES flow_runs(project,id)
);
