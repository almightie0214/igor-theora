CREATE TABLE IF NOT EXISTS studio_tool_calls (
 run_id TEXT NOT NULL REFERENCES studio_runs(run_id),
 call_id TEXT NOT NULL,
 request_digest BLOB NOT NULL,
 receipt BLOB NOT NULL,
 source BLOB,
 PRIMARY KEY(run_id,call_id)
);
