CREATE TABLE IF NOT EXISTS studio_file_executions (
 run_id TEXT NOT NULL,
 call_id TEXT NOT NULL,
 request BLOB NOT NULL,
 workspace TEXT NOT NULL,
 PRIMARY KEY(run_id,call_id),
 FOREIGN KEY(run_id,call_id) REFERENCES studio_tool_calls(run_id,call_id)
);
CREATE TABLE IF NOT EXISTS studio_file_boundaries (
 run_id TEXT NOT NULL,
 call_id TEXT NOT NULL,
 sequence INTEGER NOT NULL,
 phase TEXT NOT NULL,
 path TEXT NOT NULL,
 PRIMARY KEY(run_id,call_id,sequence),
 FOREIGN KEY(run_id,call_id) REFERENCES studio_file_executions(run_id,call_id)
);
CREATE TABLE IF NOT EXISTS studio_file_returns (
 run_id TEXT NOT NULL,
 call_id TEXT NOT NULL,
 receipt BLOB NOT NULL,
 PRIMARY KEY(run_id,call_id),
 FOREIGN KEY(run_id,call_id) REFERENCES studio_file_executions(run_id,call_id)
);
CREATE TABLE IF NOT EXISTS studio_file_confirmations (
 run_id TEXT NOT NULL,
 call_id TEXT NOT NULL,
 original_digest BLOB NOT NULL,
 receipt BLOB NOT NULL,
 PRIMARY KEY(run_id,call_id),
 FOREIGN KEY(run_id,call_id) REFERENCES studio_file_returns(run_id,call_id)
);
CREATE TRIGGER IF NOT EXISTS studio_file_executions_no_update BEFORE UPDATE ON studio_file_executions BEGIN SELECT RAISE(ABORT,'immutable file evidence'); END;
CREATE TRIGGER IF NOT EXISTS studio_file_executions_no_delete BEFORE DELETE ON studio_file_executions BEGIN SELECT RAISE(ABORT,'immutable file evidence'); END;
CREATE TRIGGER IF NOT EXISTS studio_file_boundaries_no_update BEFORE UPDATE ON studio_file_boundaries BEGIN SELECT RAISE(ABORT,'immutable file evidence'); END;
CREATE TRIGGER IF NOT EXISTS studio_file_boundaries_no_delete BEFORE DELETE ON studio_file_boundaries BEGIN SELECT RAISE(ABORT,'immutable file evidence'); END;
CREATE TRIGGER IF NOT EXISTS studio_file_returns_no_update BEFORE UPDATE ON studio_file_returns BEGIN SELECT RAISE(ABORT,'immutable file evidence'); END;
CREATE TRIGGER IF NOT EXISTS studio_file_returns_no_delete BEFORE DELETE ON studio_file_returns BEGIN SELECT RAISE(ABORT,'immutable file evidence'); END;
CREATE TRIGGER IF NOT EXISTS studio_file_confirmations_no_update BEFORE UPDATE ON studio_file_confirmations BEGIN SELECT RAISE(ABORT,'immutable file evidence'); END;
CREATE TRIGGER IF NOT EXISTS studio_file_confirmations_no_delete BEFORE DELETE ON studio_file_confirmations BEGIN SELECT RAISE(ABORT,'immutable file evidence'); END;
