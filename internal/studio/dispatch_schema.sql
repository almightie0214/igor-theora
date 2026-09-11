CREATE TABLE IF NOT EXISTS studio_http_intents (
 dispatch TEXT PRIMARY KEY, run_id TEXT NOT NULL, selection TEXT NOT NULL UNIQUE,
 evidence BLOB NOT NULL
);
CREATE TABLE IF NOT EXISTS studio_http_responses (
 dispatch TEXT NOT NULL REFERENCES studio_http_intents(dispatch),
 record_id TEXT NOT NULL, sequence INTEGER NOT NULL, kind TEXT NOT NULL,
 evidence BLOB NOT NULL, digest BLOB NOT NULL CHECK(length(digest)=32),
 PRIMARY KEY(dispatch,record_id), UNIQUE(dispatch,sequence)
);
CREATE TRIGGER IF NOT EXISTS studio_http_intents_no_update BEFORE UPDATE ON studio_http_intents BEGIN SELECT RAISE(ABORT,'immutable dispatch intent'); END;
CREATE TRIGGER IF NOT EXISTS studio_http_intents_no_delete BEFORE DELETE ON studio_http_intents BEGIN SELECT RAISE(ABORT,'immutable dispatch intent'); END;
CREATE TRIGGER IF NOT EXISTS studio_http_responses_no_update BEFORE UPDATE ON studio_http_responses BEGIN SELECT RAISE(ABORT,'immutable dispatch response'); END;
CREATE TRIGGER IF NOT EXISTS studio_http_responses_no_delete BEFORE DELETE ON studio_http_responses BEGIN SELECT RAISE(ABORT,'immutable dispatch response'); END;
