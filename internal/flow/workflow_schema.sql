-- Flow owns workflow identity and completion. Existing graph/node state is
-- the scheduling authority; these records have no parallel lifecycle state.
CREATE INDEX IF NOT EXISTS flow_node_attempt_lookup ON flow_runs(project,graph_id,node_id,graph_revision DESC,ordinal DESC);
CREATE TABLE IF NOT EXISTS flow_workflows (
 project TEXT NOT NULL, id TEXT NOT NULL, goal_id TEXT NOT NULL, task_id TEXT NOT NULL,
 graph_id TEXT NOT NULL, started_revision INTEGER NOT NULL, previous_checkpoint TEXT NOT NULL,
 last_checkpoint TEXT NOT NULL DEFAULT '', reason TEXT NOT NULL,
 PRIMARY KEY(project,id),
 FOREIGN KEY(project,task_id) REFERENCES flow_tasks(project,id)
);
CREATE TABLE IF NOT EXISTS flow_current_workflows (
 project TEXT NOT NULL, task_id TEXT NOT NULL, workflow_id TEXT NOT NULL,
 PRIMARY KEY(project,task_id),
 FOREIGN KEY(project,workflow_id) REFERENCES flow_workflows(project,id)
);
CREATE TABLE IF NOT EXISTS flow_work_units (
 project TEXT NOT NULL, workflow_id TEXT NOT NULL, id TEXT NOT NULL,
 parent_id TEXT NOT NULL, node_id TEXT NOT NULL, meaning TEXT NOT NULL,
 session_purpose TEXT NOT NULL,
 PRIMARY KEY(project,workflow_id,id),
 FOREIGN KEY(project,workflow_id) REFERENCES flow_workflows(project,id)
);
CREATE TABLE IF NOT EXISTS flow_workflow_attempts (
 project TEXT NOT NULL, attempt_id TEXT NOT NULL, workflow_id TEXT NOT NULL, work_unit TEXT NOT NULL,
 PRIMARY KEY(project,attempt_id),
 FOREIGN KEY(project,attempt_id) REFERENCES flow_runs(project,id),
 FOREIGN KEY(project,workflow_id,work_unit) REFERENCES flow_work_units(project,workflow_id,id)
);
CREATE TABLE IF NOT EXISTS flow_workflow_session_sources (
 project TEXT NOT NULL, workflow_id TEXT NOT NULL, purpose TEXT NOT NULL, attempt_id TEXT NOT NULL,
 PRIMARY KEY(project,workflow_id,purpose),
 FOREIGN KEY(project,attempt_id) REFERENCES flow_workflow_attempts(project,attempt_id)
);
CREATE TABLE IF NOT EXISTS flow_completion_checkpoints (
 project TEXT NOT NULL, id TEXT NOT NULL, workflow_id TEXT NOT NULL, work_unit TEXT NOT NULL,
 source_attempt TEXT NOT NULL, command_id TEXT NOT NULL, evidence BLOB NOT NULL,
 PRIMARY KEY(project,id), UNIQUE(project,workflow_id,work_unit), UNIQUE(project,command_id),
 FOREIGN KEY(project,workflow_id,work_unit) REFERENCES flow_work_units(project,workflow_id,id),
 FOREIGN KEY(project,source_attempt) REFERENCES flow_runs(project,id)
);
CREATE TRIGGER IF NOT EXISTS flow_work_units_no_update BEFORE UPDATE ON flow_work_units BEGIN SELECT RAISE(ABORT,'immutable work unit'); END;
CREATE TRIGGER IF NOT EXISTS flow_work_units_no_delete BEFORE DELETE ON flow_work_units BEGIN SELECT RAISE(ABORT,'immutable work unit'); END;
CREATE TRIGGER IF NOT EXISTS flow_completion_checkpoints_no_update BEFORE UPDATE ON flow_completion_checkpoints BEGIN SELECT RAISE(ABORT,'immutable completion checkpoint'); END;
CREATE TRIGGER IF NOT EXISTS flow_completion_checkpoints_no_delete BEFORE DELETE ON flow_completion_checkpoints BEGIN SELECT RAISE(ABORT,'immutable completion checkpoint'); END;
