CREATE TABLE IF NOT EXISTS studio_http_intents (
 dispatch TEXT PRIMARY KEY, owner BLOB NOT NULL CHECK(json_valid(owner) AND COALESCE(json_extract(owner,'$.Kind') IN ('studio','authoring'),0)), selection TEXT NOT NULL UNIQUE REFERENCES studio_selections(id),
 evidence BLOB NOT NULL
);
CREATE TABLE IF NOT EXISTS studio_http_responses (
 call_id TEXT NOT NULL REFERENCES studio_selections(id), dispatch TEXT NOT NULL,
 record_id TEXT NOT NULL, sequence INTEGER NOT NULL, kind TEXT NOT NULL,
 evidence BLOB NOT NULL, digest BLOB NOT NULL CHECK(length(digest)=32),
 PRIMARY KEY(dispatch,record_id), UNIQUE(dispatch,sequence)
);
CREATE TRIGGER IF NOT EXISTS studio_http_intents_no_update BEFORE UPDATE ON studio_http_intents BEGIN SELECT RAISE(ABORT,'immutable dispatch intent'); END;
CREATE TRIGGER IF NOT EXISTS studio_http_intents_no_delete BEFORE DELETE ON studio_http_intents BEGIN SELECT RAISE(ABORT,'immutable dispatch intent'); END;
CREATE TRIGGER IF NOT EXISTS studio_http_responses_no_update BEFORE UPDATE ON studio_http_responses BEGIN SELECT RAISE(ABORT,'immutable dispatch response'); END;
CREATE TRIGGER IF NOT EXISTS studio_http_responses_no_delete BEFORE DELETE ON studio_http_responses BEGIN SELECT RAISE(ABORT,'immutable dispatch response'); END;
CREATE TRIGGER IF NOT EXISTS studio_http_intents_closed_call BEFORE INSERT ON studio_http_intents
 WHEN EXISTS(SELECT 1 FROM studio_http_responses WHERE call_id=NEW.selection AND kind='pre_intent_no_send')
 BEGIN SELECT RAISE(ABORT,'call already closed without dispatch'); END;
CREATE TRIGGER IF NOT EXISTS studio_http_responses_parent BEFORE INSERT ON studio_http_responses
 WHEN (NEW.kind='pre_intent_no_send' AND EXISTS(SELECT 1 FROM studio_http_intents WHERE selection=NEW.call_id))
 OR (NEW.kind<>'pre_intent_no_send' AND NOT EXISTS(SELECT 1 FROM studio_http_intents WHERE selection=NEW.call_id AND dispatch=NEW.dispatch))
 BEGIN SELECT RAISE(ABORT,'call record intent mismatch'); END;
