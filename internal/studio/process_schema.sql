CREATE TABLE IF NOT EXISTS studio_process_calls (
    run_id TEXT NOT NULL,
    call_id TEXT NOT NULL,
    receipt BLOB NOT NULL,
    PRIMARY KEY(run_id, call_id)
);
