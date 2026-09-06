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
CREATE TABLE IF NOT EXISTS studio_context_invocation_chunks (
 run_id TEXT NOT NULL REFERENCES studio_runs(run_id),
 reference TEXT NOT NULL,
 ordinal INTEGER NOT NULL,
 content BLOB NOT NULL,
 PRIMARY KEY(run_id,reference,ordinal)
);
CREATE TRIGGER IF NOT EXISTS studio_context_chunks_no_update BEFORE UPDATE ON studio_context_invocation_chunks BEGIN SELECT RAISE(ABORT,'immutable context payload'); END;
CREATE TRIGGER IF NOT EXISTS studio_context_chunks_no_delete BEFORE DELETE ON studio_context_invocation_chunks BEGIN SELECT RAISE(ABORT,'immutable context payload'); END;
