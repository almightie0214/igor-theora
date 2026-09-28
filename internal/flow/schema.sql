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
 state TEXT NOT NULL, graph_id TEXT, graph_revision INTEGER,
 PRIMARY KEY(project,id), UNIQUE(project,goal_id,task_key),
 CHECK((graph_id IS NULL) = (graph_revision IS NULL)),
 FOREIGN KEY(project,goal_id) REFERENCES flow_goals(project,id),
 FOREIGN KEY(project,graph_id,graph_revision) REFERENCES flow_graphs(project,id,revision) DEFERRABLE INITIALLY DEFERRED
);
CREATE TABLE flow_graphs (
 project TEXT NOT NULL, id TEXT NOT NULL, revision INTEGER NOT NULL CHECK(revision>0),
 kind TEXT NOT NULL CHECK(kind IN ('task','execution')),
 goal_id TEXT NOT NULL, task_id TEXT,
 content_digest BLOB NOT NULL CHECK(length(content_digest)=32),
 definition BLOB NOT NULL,
 PRIMARY KEY(project,id,revision),
 CHECK((kind='task' AND task_id IS NULL) OR (kind='execution' AND task_id IS NOT NULL)),
 FOREIGN KEY(project,goal_id) REFERENCES flow_goals(project,id),
 FOREIGN KEY(project,task_id) REFERENCES flow_tasks(project,id)
);
CREATE TABLE flow_nodes (
 project TEXT NOT NULL, graph_id TEXT NOT NULL, graph_revision INTEGER NOT NULL,
 id TEXT NOT NULL, node_key TEXT NOT NULL, task_id TEXT NOT NULL,
 state TEXT NOT NULL, accepted_run_id TEXT, reason BLOB NOT NULL,
 retry_count INTEGER NOT NULL DEFAULT 0 CHECK(retry_count>=0),
 retry_delay_ns INTEGER NOT NULL DEFAULT 0 CHECK(retry_delay_ns>=0),
 PRIMARY KEY(project,graph_id,graph_revision,id),
 UNIQUE(project,graph_id,graph_revision,node_key),
 FOREIGN KEY(project,graph_id,graph_revision) REFERENCES flow_graphs(project,id,revision),
 FOREIGN KEY(project,task_id) REFERENCES flow_tasks(project,id),
 FOREIGN KEY(project,accepted_run_id) REFERENCES flow_runs(project,id) DEFERRABLE INITIALLY DEFERRED
);
CREATE TABLE flow_epochs (
 epoch INTEGER PRIMARY KEY AUTOINCREMENT, started_utc TEXT NOT NULL
);
CREATE TABLE flow_runs (
 project TEXT NOT NULL, id TEXT NOT NULL,
 graph_id TEXT NOT NULL, graph_revision INTEGER NOT NULL, node_id TEXT NOT NULL,
 task_graph_id TEXT NOT NULL, task_graph_revision INTEGER NOT NULL,
 ordinal INTEGER NOT NULL CHECK(ordinal>0), epoch INTEGER NOT NULL,
 claim_token TEXT NOT NULL UNIQUE, state TEXT NOT NULL,
 fixed_inputs BLOB NOT NULL, fixed_policy BLOB NOT NULL,
 replay_class TEXT NOT NULL, result_id TEXT, result_digest BLOB, result BLOB, checkpoint BLOB,
 PRIMARY KEY(project,id),
 UNIQUE(project,graph_id,graph_revision,node_id,ordinal),
 UNIQUE(project,result_id),
 CHECK(result_digest IS NULL OR length(result_digest)=32),
 FOREIGN KEY(epoch) REFERENCES flow_epochs(epoch),
 FOREIGN KEY(project,graph_id,graph_revision,node_id) REFERENCES flow_nodes(project,graph_id,graph_revision,id),
 FOREIGN KEY(project,task_graph_id,task_graph_revision) REFERENCES flow_graphs(project,id,revision)
);
CREATE UNIQUE INDEX flow_one_active_run ON flow_runs(project,graph_id,graph_revision,node_id) WHERE state='running';
CREATE TABLE flow_execution_observations (
 project TEXT NOT NULL, run_id TEXT NOT NULL, result_id TEXT NOT NULL,
 result_digest BLOB NOT NULL CHECK(length(result_digest)=32),
 result BLOB NOT NULL, receipt BLOB NOT NULL,
 PRIMARY KEY(project,run_id), UNIQUE(project,result_id),
 FOREIGN KEY(project,run_id) REFERENCES flow_runs(project,id)
);
CREATE TABLE flow_slots (
 slot INTEGER PRIMARY KEY CHECK(slot>0), project TEXT NOT NULL, run_id TEXT NOT NULL,
 epoch INTEGER NOT NULL, claim_token TEXT NOT NULL,
 state TEXT NOT NULL CHECK(state IN ('active','quarantined')),
 lease_duration_ns INTEGER NOT NULL CHECK(lease_duration_ns>0), lease_observed_utc TEXT NOT NULL,
 UNIQUE(project,run_id),
 FOREIGN KEY(project,run_id) REFERENCES flow_runs(project,id),
 FOREIGN KEY(epoch) REFERENCES flow_epochs(epoch)
);
CREATE TABLE flow_artifacts (
 project TEXT NOT NULL, id TEXT NOT NULL, content_type TEXT NOT NULL CHECK(length(content_type)>0),
 digest BLOB NOT NULL CHECK(length(digest)=32),
 payload BLOB NOT NULL CHECK(length(payload)<=1048576),
 producer_run_id TEXT NOT NULL, output_port TEXT NOT NULL,
 PRIMARY KEY(project,id), UNIQUE(project,producer_run_id,output_port),
 FOREIGN KEY(project,producer_run_id) REFERENCES flow_runs(project,id)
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
 FOREIGN KEY(project,run_id) REFERENCES flow_runs(project,id)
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
