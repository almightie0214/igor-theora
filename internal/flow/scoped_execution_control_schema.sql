-- Current Project/Goal/Task hold state. Historical start/stop receipts remain in
-- the shared command journal; clearing a hold never deletes its last stop proof.
CREATE TABLE IF NOT EXISTS flow_execution_holds (
 project TEXT NOT NULL CHECK(length(project)>0),
 kind TEXT NOT NULL CHECK(kind IN ('project','goal','task')),
 goal_id TEXT NOT NULL,
 task_id TEXT NOT NULL,
 generation INTEGER NOT NULL CHECK(generation>0),
 active INTEGER NOT NULL CHECK(active IN (0,1)),
 stop_receipt BLOB NOT NULL,
 PRIMARY KEY(project,kind,goal_id,task_id)
);
-- Exact dispatch authorities fenced by a committed stop. Start clears the
-- target hold but never revives an already stopped epoch/token.
CREATE TABLE IF NOT EXISTS flow_execution_stopped_dispatches (
 project TEXT NOT NULL CHECK(length(project)>0),
 run_id TEXT NOT NULL CHECK(length(run_id)>0),
 PRIMARY KEY(project,run_id),
 FOREIGN KEY(project,run_id) REFERENCES flow_executions(project,id)
);
