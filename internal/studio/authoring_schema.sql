CREATE TABLE IF NOT EXISTS studio_authoring_revisions (
 project TEXT NOT NULL, case_id TEXT NOT NULL, revision INTEGER NOT NULL CHECK(revision>0),
 principal TEXT NOT NULL, command TEXT NOT NULL, request BLOB NOT NULL,
 snapshot BLOB NOT NULL, digest BLOB NOT NULL CHECK(length(digest)=32),
 PRIMARY KEY(project,case_id,revision), UNIQUE(project,principal,command)
);
CREATE TRIGGER IF NOT EXISTS studio_authoring_revisions_no_update BEFORE UPDATE ON studio_authoring_revisions BEGIN SELECT RAISE(ABORT,'immutable authoring revision'); END;
CREATE TRIGGER IF NOT EXISTS studio_authoring_revisions_no_delete BEFORE DELETE ON studio_authoring_revisions BEGIN SELECT RAISE(ABORT,'immutable authoring revision'); END;
CREATE TABLE IF NOT EXISTS studio_authoring_task_keys (
 project TEXT NOT NULL, case_id TEXT NOT NULL, task_key TEXT NOT NULL, revision INTEGER NOT NULL,
 PRIMARY KEY(project,case_id,task_key),
 FOREIGN KEY(project,case_id,revision) REFERENCES studio_authoring_revisions(project,case_id,revision)
);
CREATE TRIGGER IF NOT EXISTS studio_authoring_task_keys_no_update BEFORE UPDATE ON studio_authoring_task_keys BEGIN SELECT RAISE(ABORT,'immutable authoring Task key'); END;
CREATE TRIGGER IF NOT EXISTS studio_authoring_task_keys_no_delete BEFORE DELETE ON studio_authoring_task_keys BEGIN SELECT RAISE(ABORT,'immutable authoring Task key'); END;
CREATE TABLE IF NOT EXISTS studio_authoring_preparations (
 project TEXT NOT NULL, case_id TEXT NOT NULL, revision INTEGER NOT NULL,
 target TEXT NOT NULL, authority TEXT NOT NULL, compiler TEXT NOT NULL, template TEXT NOT NULL,
 decision TEXT NOT NULL UNIQUE, snapshot BLOB NOT NULL,
 PRIMARY KEY(project,case_id,revision,target,authority,compiler,template),
 FOREIGN KEY(project,case_id,revision) REFERENCES studio_authoring_revisions(project,case_id,revision)
);
CREATE TABLE IF NOT EXISTS studio_authoring_decisions (
 decision TEXT PRIMARY KEY REFERENCES studio_authoring_preparations(decision),
 principal TEXT NOT NULL, command_digest BLOB NOT NULL CHECK(length(command_digest)=32)
);
CREATE TRIGGER IF NOT EXISTS studio_authoring_preparations_no_update BEFORE UPDATE ON studio_authoring_preparations BEGIN SELECT RAISE(ABORT,'immutable authoring preparation'); END;
CREATE TRIGGER IF NOT EXISTS studio_authoring_preparations_no_delete BEFORE DELETE ON studio_authoring_preparations BEGIN SELECT RAISE(ABORT,'immutable authoring preparation'); END;
CREATE TRIGGER IF NOT EXISTS studio_authoring_decisions_no_update BEFORE UPDATE ON studio_authoring_decisions BEGIN SELECT RAISE(ABORT,'immutable authoring Decision'); END;
CREATE TRIGGER IF NOT EXISTS studio_authoring_decisions_no_delete BEFORE DELETE ON studio_authoring_decisions BEGIN SELECT RAISE(ABORT,'immutable authoring Decision'); END;
CREATE TABLE IF NOT EXISTS studio_authoring_registrations (
 project TEXT NOT NULL, case_id TEXT NOT NULL, decision TEXT NOT NULL REFERENCES studio_authoring_preparations(decision),
 PRIMARY KEY(project,case_id)
);
CREATE TRIGGER IF NOT EXISTS studio_authoring_registrations_no_update BEFORE UPDATE ON studio_authoring_registrations BEGIN SELECT RAISE(ABORT,'immutable authoring registration'); END;
CREATE TRIGGER IF NOT EXISTS studio_authoring_registrations_no_delete BEFORE DELETE ON studio_authoring_registrations BEGIN SELECT RAISE(ABORT,'immutable authoring registration'); END;
CREATE TABLE IF NOT EXISTS studio_authoring_calls (
 project TEXT NOT NULL, principal TEXT NOT NULL, request_id TEXT NOT NULL,
 case_id TEXT NOT NULL, revision INTEGER NOT NULL, request BLOB NOT NULL,
 PRIMARY KEY(project,principal,request_id),
 FOREIGN KEY(project,case_id,revision) REFERENCES studio_authoring_revisions(project,case_id,revision)
);
CREATE TABLE IF NOT EXISTS studio_authoring_call_links (
 project TEXT NOT NULL, principal TEXT NOT NULL, request_id TEXT NOT NULL,
 call_id TEXT NOT NULL UNIQUE REFERENCES studio_selections(id),
 PRIMARY KEY(project,principal,request_id),
 FOREIGN KEY(project,principal,request_id) REFERENCES studio_authoring_calls(project,principal,request_id)
);
CREATE TRIGGER IF NOT EXISTS studio_authoring_calls_no_update BEFORE UPDATE ON studio_authoring_calls BEGIN SELECT RAISE(ABORT,'immutable authoring request'); END;
CREATE TRIGGER IF NOT EXISTS studio_authoring_calls_no_delete BEFORE DELETE ON studio_authoring_calls BEGIN SELECT RAISE(ABORT,'immutable authoring request'); END;
CREATE TRIGGER IF NOT EXISTS studio_authoring_call_links_no_update BEFORE UPDATE ON studio_authoring_call_links BEGIN SELECT RAISE(ABORT,'immutable authoring call link'); END;
CREATE TRIGGER IF NOT EXISTS studio_authoring_call_links_no_delete BEFORE DELETE ON studio_authoring_call_links BEGIN SELECT RAISE(ABORT,'immutable authoring call link'); END;
