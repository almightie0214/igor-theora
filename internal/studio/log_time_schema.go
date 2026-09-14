package studio

// Record each new event's wall-clock time in the same owner transaction. Existing
// evidence stays untouched: absent timestamps mean unrecorded, never backfilled.
const logTimeSchema = `
CREATE TABLE IF NOT EXISTS studio_run_log_times (
 sequence INTEGER PRIMARY KEY REFERENCES studio_run_evidence(sequence),
 recorded_at TEXT NOT NULL
);
CREATE TRIGGER IF NOT EXISTS studio_run_log_record_time AFTER INSERT ON studio_run_evidence BEGIN
 INSERT INTO studio_run_log_times(sequence,recorded_at) VALUES(NEW.sequence,strftime('%Y-%m-%dT%H:%M:%fZ','now'));
END;
CREATE TRIGGER IF NOT EXISTS studio_run_log_times_no_update BEFORE UPDATE ON studio_run_log_times BEGIN SELECT RAISE(ABORT,'append-only log time'); END;
CREATE TRIGGER IF NOT EXISTS studio_run_log_times_no_delete BEFORE DELETE ON studio_run_log_times BEGIN SELECT RAISE(ABORT,'append-only log time'); END;
`
