-- Flow owns registered immutable work and its direct current progress.
CREATE TABLE IF NOT EXISTS flow_workflows (
 project TEXT NOT NULL, id TEXT NOT NULL, goal_id TEXT NOT NULL, task_id TEXT NOT NULL,
 previous_checkpoint TEXT NOT NULL, last_checkpoint TEXT NOT NULL DEFAULT '', reason TEXT NOT NULL,
 specification BLOB NOT NULL,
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
 parent_id TEXT NOT NULL, meaning TEXT NOT NULL, session_purpose TEXT NOT NULL,
 definition BLOB NOT NULL, requirements BLOB NOT NULL,
 PRIMARY KEY(project,workflow_id,id),
 FOREIGN KEY(project,workflow_id) REFERENCES flow_workflows(project,id)
);
CREATE TABLE IF NOT EXISTS flow_work_progress (
 project TEXT NOT NULL, workflow_id TEXT NOT NULL, id TEXT NOT NULL,
 state TEXT NOT NULL, current_execution TEXT, accepted_run_id TEXT, reason BLOB NOT NULL,
 retry_count INTEGER NOT NULL DEFAULT 0 CHECK(retry_count>=0),
 retry_delay_ns INTEGER NOT NULL DEFAULT 0 CHECK(retry_delay_ns>=0),
 PRIMARY KEY(project,workflow_id,id),
 FOREIGN KEY(project,workflow_id,id) REFERENCES flow_work_units(project,workflow_id,id),
 FOREIGN KEY(project,current_execution) REFERENCES flow_executions(project,id),
 FOREIGN KEY(project,accepted_run_id) REFERENCES flow_executions(project,id)
);
CREATE VIEW IF NOT EXISTS flow_work_records AS SELECT p.*,w.task_id,
 json_extract(u.definition,'$.Key') AS work_key FROM flow_work_progress p
 JOIN flow_work_units u ON u.project=p.project AND u.workflow_id=p.workflow_id AND u.id=p.id
 JOIN flow_workflows w ON w.project=p.project AND w.id=p.workflow_id;
CREATE TABLE IF NOT EXISTS flow_workflow_session_sources (
 project TEXT NOT NULL, workflow_id TEXT NOT NULL, context_key TEXT NOT NULL,
 execution_id TEXT NOT NULL, session_id TEXT NOT NULL DEFAULT '', selection_revision INTEGER NOT NULL DEFAULT 0,
 workspace_source TEXT NOT NULL DEFAULT '', accounting_source TEXT NOT NULL DEFAULT '',
	 context_source TEXT NOT NULL DEFAULT '',
	 purpose TEXT NOT NULL,selection_command TEXT NOT NULL,preparation TEXT NOT NULL,handoff_digest BLOB NOT NULL,
 PRIMARY KEY(project,workflow_id,purpose,context_key),
 FOREIGN KEY(project,execution_id) REFERENCES flow_executions(project,id)
);
CREATE TABLE IF NOT EXISTS flow_work_context_admissions (
 project TEXT NOT NULL,execution_id TEXT NOT NULL,selection BLOB NOT NULL,
 PRIMARY KEY(project,execution_id),
 FOREIGN KEY(project,execution_id) REFERENCES flow_executions(project,id)
);
CREATE TRIGGER IF NOT EXISTS flow_work_context_admissions_no_update BEFORE UPDATE ON flow_work_context_admissions BEGIN SELECT RAISE(ABORT,'immutable work context admission'); END;
CREATE TRIGGER IF NOT EXISTS flow_work_context_admissions_no_delete BEFORE DELETE ON flow_work_context_admissions BEGIN SELECT RAISE(ABORT,'retained work context admission'); END;
CREATE TABLE IF NOT EXISTS flow_completion_checkpoints (
 project TEXT NOT NULL, id TEXT NOT NULL, workflow_id TEXT NOT NULL, work_unit TEXT NOT NULL,
 source_execution TEXT NOT NULL, command_id TEXT NOT NULL, evidence BLOB NOT NULL,
 PRIMARY KEY(project,id), UNIQUE(project,workflow_id,work_unit), UNIQUE(project,command_id),
 FOREIGN KEY(project,workflow_id,work_unit) REFERENCES flow_work_units(project,workflow_id,id),
 FOREIGN KEY(project,source_execution) REFERENCES flow_executions(project,id)
);
CREATE TRIGGER IF NOT EXISTS flow_work_units_no_update BEFORE UPDATE ON flow_work_units BEGIN SELECT RAISE(ABORT,'immutable work unit'); END;
CREATE TRIGGER IF NOT EXISTS flow_work_units_no_delete BEFORE DELETE ON flow_work_units BEGIN SELECT RAISE(ABORT,'immutable work unit'); END;
CREATE TRIGGER IF NOT EXISTS flow_completion_checkpoints_no_update BEFORE UPDATE ON flow_completion_checkpoints BEGIN SELECT RAISE(ABORT,'immutable completion checkpoint'); END;
CREATE TRIGGER IF NOT EXISTS flow_completion_checkpoints_no_delete BEFORE DELETE ON flow_completion_checkpoints BEGIN SELECT RAISE(ABORT,'immutable completion checkpoint'); END;

-- Typed branch exclusions retain the exact accepted source evidence. A generic
-- skipped/failed work state is not authority to remove a required obligation.
CREATE TABLE IF NOT EXISTS flow_work_exclusions (
 project TEXT NOT NULL,workflow_id TEXT NOT NULL,id TEXT NOT NULL,
 source_work TEXT NOT NULL,source_execution TEXT NOT NULL,source_digest BLOB NOT NULL CHECK(length(source_digest)=32),
 PRIMARY KEY(project,workflow_id,id),
 FOREIGN KEY(project,workflow_id,id) REFERENCES flow_work_units(project,workflow_id,id),
 FOREIGN KEY(project,workflow_id,source_work) REFERENCES flow_work_units(project,workflow_id,id),
 FOREIGN KEY(project,source_execution) REFERENCES flow_executions(project,id)
);
CREATE TRIGGER IF NOT EXISTS flow_work_exclusions_no_update BEFORE UPDATE ON flow_work_exclusions BEGIN SELECT RAISE(ABORT,'immutable typed branch exclusion'); END;
CREATE TRIGGER IF NOT EXISTS flow_work_exclusions_no_delete BEFORE DELETE ON flow_work_exclusions BEGIN SELECT RAISE(ABORT,'immutable typed branch exclusion'); END;
