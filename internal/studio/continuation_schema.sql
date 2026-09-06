CREATE TABLE IF NOT EXISTS studio_context_views (
 run_id TEXT NOT NULL REFERENCES studio_runs(run_id),
 view_id TEXT NOT NULL,
 evidence BLOB NOT NULL,
 PRIMARY KEY(run_id,view_id)
);
CREATE TABLE IF NOT EXISTS studio_context_heads (
 run_id TEXT PRIMARY KEY REFERENCES studio_runs(run_id),
 view_id TEXT NOT NULL,
 FOREIGN KEY(run_id,view_id) REFERENCES studio_context_views(run_id,view_id)
);
