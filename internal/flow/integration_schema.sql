-- Queue ownership spans NodeRuns; a settled Run does not release the target.
CREATE TABLE IF NOT EXISTS flow_integration_queue (
 identity TEXT PRIMARY KEY, target TEXT NOT NULL CHECK(length(target)>0),
 project TEXT NOT NULL, goal_id TEXT NOT NULL, task_id TEXT NOT NULL,
 graph_id TEXT NOT NULL, prepare_node TEXT NOT NULL, branch_id TEXT NOT NULL,
 round INTEGER NOT NULL CHECK(round>0), priority INTEGER NOT NULL,
 ready_sequence INTEGER NOT NULL REFERENCES flow_events(sequence),
 reserved INTEGER NOT NULL DEFAULT 0 CHECK(reserved IN (0,1)),
 UNIQUE(project,graph_id,prepare_node),
 FOREIGN KEY(project,goal_id) REFERENCES flow_goals(project,id),
 FOREIGN KEY(project,task_id) REFERENCES flow_tasks(project,id)
);
CREATE UNIQUE INDEX IF NOT EXISTS flow_one_integration_target
 ON flow_integration_queue(target) WHERE reserved=1;
CREATE INDEX IF NOT EXISTS flow_integration_order
 ON flow_integration_queue(target,priority DESC,ready_sequence,identity);
