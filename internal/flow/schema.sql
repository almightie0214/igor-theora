-- Flow owns these records. Definition payloads encode typed nodes, edges, ports,
-- completion and policy snapshots; projections are separate mutable records.
CREATE TABLE flow_goals (
 project TEXT NOT NULL CHECK(length(project)>0), id TEXT NOT NULL,
 goal_key TEXT NOT NULL, objective TEXT NOT NULL, state TEXT NOT NULL,
 graph_id TEXT, graph_revision INTEGER,
 PRIMARY KEY(project,id), UNIQUE(project,goal_key),
 CHECK((graph_id IS NULL) = (graph_revision IS NULL)),
 FOREIGN KEY(project,graph_id,graph_revision) REFERENCES flow_graphs(project,id,revision) DEFERRABLE INITIALLY DEFERRED
);
CREATE TABLE flow_tasks (
 project TEXT NOT NULL, id TEXT NOT NULL, goal_id TEXT NOT NULL,
 task_key TEXT NOT NULL, objective TEXT NOT NULL, priority INTEGER NOT NULL DEFAULT 0,
 state TEXT NOT NULL, workflow_id TEXT,
 PRIMARY KEY(project,id), UNIQUE(project,goal_id,task_key),
 FOREIGN KEY(project,goal_id) REFERENCES flow_goals(project,id),
 FOREIGN KEY(project,workflow_id) REFERENCES flow_workflows(project,id) DEFERRABLE INITIALLY DEFERRED
);
CREATE TABLE flow_graphs (
 project TEXT NOT NULL, id TEXT NOT NULL, revision INTEGER NOT NULL CHECK(revision>0),
 kind TEXT NOT NULL CHECK(kind='task'),
 goal_id TEXT NOT NULL, task_id TEXT,
 content_digest BLOB NOT NULL CHECK(length(content_digest)=32),
 definition BLOB NOT NULL,
 PRIMARY KEY(project,id,revision),
 CHECK(task_id IS NULL),
 FOREIGN KEY(project,goal_id) REFERENCES flow_goals(project,id),
 FOREIGN KEY(project,task_id) REFERENCES flow_tasks(project,id)
);
CREATE TABLE flow_epochs (
 epoch INTEGER PRIMARY KEY AUTOINCREMENT, started_utc TEXT NOT NULL
);
CREATE TABLE flow_executions (
 sequence INTEGER PRIMARY KEY AUTOINCREMENT,
 project TEXT NOT NULL, id TEXT NOT NULL,
 workflow_id TEXT NOT NULL, work_unit TEXT NOT NULL,
 task_graph_id TEXT NOT NULL, task_graph_revision INTEGER NOT NULL,
 epoch INTEGER NOT NULL, claim_token TEXT NOT NULL UNIQUE,
 fixed_inputs BLOB NOT NULL, fixed_policy BLOB NOT NULL, replay_class TEXT NOT NULL,
 origin BLOB NOT NULL,
 UNIQUE(project,id),
 FOREIGN KEY(epoch) REFERENCES flow_epochs(epoch),
 FOREIGN KEY(project,workflow_id,work_unit) REFERENCES flow_work_units(project,workflow_id,id),
 FOREIGN KEY(project,task_graph_id,task_graph_revision) REFERENCES flow_graphs(project,id,revision)
);
CREATE TABLE flow_work_results (
 project TEXT NOT NULL, execution_id TEXT NOT NULL,
 observation_digest BLOB NOT NULL CHECK(length(observation_digest)=32), decision_reason TEXT NOT NULL,
 command_id TEXT NOT NULL,
 PRIMARY KEY(project,execution_id),
 FOREIGN KEY(project,execution_id,observation_digest) REFERENCES flow_execution_observations(project,run_id,result_digest)
);
CREATE TABLE flow_execution_checkpoints (
 project TEXT NOT NULL, execution_id TEXT NOT NULL, digest BLOB NOT NULL CHECK(length(digest)=32),receipt BLOB NOT NULL,
 PRIMARY KEY(project,execution_id,digest),
 FOREIGN KEY(project,execution_id) REFERENCES flow_executions(project,id)
);
CREATE TABLE flow_execution_checkpoint_heads (
 project TEXT NOT NULL, execution_id TEXT NOT NULL, digest BLOB NOT NULL,
 PRIMARY KEY(project,execution_id),
 FOREIGN KEY(project,execution_id,digest) REFERENCES flow_execution_checkpoints(project,execution_id,digest)
);
CREATE TRIGGER flow_executions_no_update BEFORE UPDATE ON flow_executions BEGIN SELECT RAISE(ABORT,'immutable execution origin'); END;
CREATE TRIGGER flow_executions_no_delete BEFORE DELETE ON flow_executions BEGIN SELECT RAISE(ABORT,'immutable execution origin'); END;
CREATE TRIGGER flow_work_results_no_update BEFORE UPDATE ON flow_work_results BEGIN SELECT RAISE(ABORT,'immutable accepted work result'); END;
CREATE TRIGGER flow_work_results_no_delete BEFORE DELETE ON flow_work_results BEGIN SELECT RAISE(ABORT,'immutable accepted work result'); END;
CREATE TRIGGER flow_execution_checkpoints_no_update BEFORE UPDATE ON flow_execution_checkpoints BEGIN SELECT RAISE(ABORT,'immutable execution checkpoint'); END;
CREATE TRIGGER flow_execution_checkpoints_no_delete BEFORE DELETE ON flow_execution_checkpoints BEGIN SELECT RAISE(ABORT,'immutable execution checkpoint'); END;
CREATE VIEW flow_execution_records AS SELECT e.sequence AS execution_sequence,e.project,e.id,e.workflow_id,e.work_unit,
 e.task_graph_id,e.task_graph_revision,COALESCE(c.epoch,o.epoch,e.epoch) AS epoch,
 COALESCE(c.claim_token,o.claim_token,e.claim_token) AS claim_token,e.fixed_inputs,e.fixed_policy,e.replay_class,e.origin,
 CASE WHEN a.decision_reason='result_accepted' THEN 'succeeded'
 WHEN a.decision_reason IN ('fatal_failure','retry_wait','retry_exhausted') THEN 'failed'
 WHEN a.execution_id IS NOT NULL THEN 'suspended'
 WHEN o.run_id IS NOT NULL THEN 'observed'
 WHEN c.state='active' AND p.current_execution=e.id AND p.state='running' THEN 'running'
 ELSE 'interrupted' END AS state,
 CASE WHEN a.execution_id IS NOT NULL THEN o.result_id END AS result_id,
 CASE WHEN a.execution_id IS NOT NULL THEN o.result_digest END AS result_digest,
 CASE WHEN a.execution_id IS NOT NULL THEN json_set(o.result,'$.DecisionReason',a.decision_reason,'$.CommandID',a.command_id) END AS result,
 checkpoint.receipt AS checkpoint
 FROM flow_executions e
 LEFT JOIN flow_work_results a ON a.project=e.project AND a.execution_id=e.id
 LEFT JOIN flow_claims c ON c.project=e.project AND c.run_id=e.id
 LEFT JOIN flow_work_progress p ON p.project=e.project AND p.workflow_id=e.workflow_id AND p.id=e.work_unit
 LEFT JOIN flow_execution_observations o ON o.project=e.project AND o.run_id=e.id
 LEFT JOIN flow_execution_checkpoint_heads head ON head.project=e.project AND head.execution_id=e.id
 LEFT JOIN flow_execution_checkpoints checkpoint ON checkpoint.project=head.project AND checkpoint.execution_id=head.execution_id AND checkpoint.digest=head.digest;
CREATE TABLE flow_execution_observations (
 project TEXT NOT NULL, run_id TEXT NOT NULL, result_id TEXT NOT NULL,
 epoch INTEGER NOT NULL,claim_token TEXT NOT NULL,
 result_digest BLOB NOT NULL CHECK(length(result_digest)=32),
 result BLOB NOT NULL, receipt BLOB NOT NULL,
 PRIMARY KEY(project,run_id), UNIQUE(project,result_id), UNIQUE(project,run_id,result_digest),
 FOREIGN KEY(project,run_id) REFERENCES flow_executions(project,id)
);
CREATE TABLE flow_claims (
 project TEXT NOT NULL, run_id TEXT NOT NULL,
 epoch INTEGER NOT NULL, claim_token TEXT NOT NULL,
 state TEXT NOT NULL CHECK(state IN ('active','quarantined')),
 lease_duration_ns INTEGER NOT NULL CHECK(lease_duration_ns>0), lease_observed_utc TEXT NOT NULL,
 PRIMARY KEY(project,run_id),
 FOREIGN KEY(project,run_id) REFERENCES flow_executions(project,id),
 FOREIGN KEY(epoch) REFERENCES flow_epochs(epoch)
);
CREATE TABLE flow_artifacts (
 project TEXT NOT NULL, id TEXT NOT NULL, content_type TEXT NOT NULL CHECK(length(content_type)>0),
 digest BLOB NOT NULL CHECK(length(digest)=32),
 payload BLOB NOT NULL CHECK(length(payload)<=1048576),
 producer_run_id TEXT NOT NULL, output_port TEXT NOT NULL,
 PRIMARY KEY(project,id), UNIQUE(project,producer_run_id,output_port),
 FOREIGN KEY(project,producer_run_id) REFERENCES flow_executions(project,id)
);
CREATE TABLE flow_artifact_sources (
 project TEXT NOT NULL, artifact_id TEXT NOT NULL, source_id TEXT NOT NULL,
 PRIMARY KEY(project,artifact_id,source_id),
 FOREIGN KEY(project,artifact_id) REFERENCES flow_artifacts(project,id),
 FOREIGN KEY(project,source_id) REFERENCES flow_artifacts(project,id)
);
CREATE TABLE flow_events (
 sequence INTEGER PRIMARY KEY AUTOINCREMENT,
 project TEXT NOT NULL, entity_id TEXT NOT NULL, command_id TEXT, run_id TEXT, evidence BLOB NOT NULL,
 FOREIGN KEY(project,run_id) REFERENCES flow_executions(project,id)
);
CREATE TABLE flow_receipts (
 project TEXT NOT NULL, command_id TEXT NOT NULL,
 payload_digest BLOB NOT NULL CHECK(length(payload_digest)=32), result_identity BLOB NOT NULL,
 PRIMARY KEY(project,command_id)
);
CREATE TRIGGER flow_graphs_no_update BEFORE UPDATE ON flow_graphs BEGIN SELECT RAISE(ABORT,'immutable graph revision'); END;
CREATE TRIGGER flow_graphs_no_delete BEFORE DELETE ON flow_graphs BEGIN SELECT RAISE(ABORT,'immutable graph revision'); END;
CREATE TRIGGER flow_artifacts_no_update BEFORE UPDATE ON flow_artifacts BEGIN SELECT RAISE(ABORT,'immutable artifact'); END;
CREATE TRIGGER flow_artifacts_no_delete BEFORE DELETE ON flow_artifacts BEGIN SELECT RAISE(ABORT,'immutable artifact'); END;
CREATE TRIGGER flow_events_no_update BEFORE UPDATE ON flow_events BEGIN SELECT RAISE(ABORT,'append-only event'); END;
CREATE TRIGGER flow_events_no_delete BEFORE DELETE ON flow_events BEGIN SELECT RAISE(ABORT,'append-only event'); END;
CREATE TRIGGER flow_receipts_no_update BEFORE UPDATE ON flow_receipts BEGIN SELECT RAISE(ABORT,'immutable receipt'); END;
CREATE TRIGGER flow_receipts_no_delete BEFORE DELETE ON flow_receipts BEGIN SELECT RAISE(ABORT,'immutable receipt'); END;
CREATE TRIGGER flow_execution_observations_no_update BEFORE UPDATE ON flow_execution_observations BEGIN SELECT RAISE(ABORT,'immutable execution observation'); END;
CREATE TRIGGER flow_execution_observations_no_delete BEFORE DELETE ON flow_execution_observations BEGIN SELECT RAISE(ABORT,'immutable execution observation'); END;
