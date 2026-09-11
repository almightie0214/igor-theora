CREATE TABLE studio_runs (
 run_id TEXT PRIMARY KEY,
 project TEXT NOT NULL,
 node_run TEXT NOT NULL,
 lane TEXT NOT NULL REFERENCES studio_lanes(id),
 admission BLOB NOT NULL,
 UNIQUE(project,node_run)
);
CREATE TABLE studio_run_evidence (
 sequence INTEGER PRIMARY KEY AUTOINCREMENT,
 run_id TEXT NOT NULL REFERENCES studio_runs(run_id),
 command TEXT NOT NULL CHECK(length(command)>0),
 kind TEXT NOT NULL CHECK(length(kind) BETWEEN 1 AND 64),
 invocation TEXT NOT NULL CHECK(length(invocation)>0),
 reference TEXT NOT NULL CHECK(length(reference)>0),
 digest BLOB NOT NULL CHECK(length(digest)=32),
 UNIQUE(run_id,command)
);
CREATE TABLE studio_process_approvals (
 id TEXT PRIMARY KEY,
 project TEXT NOT NULL,
 command TEXT NOT NULL CHECK(length(command)>0),
 payload BLOB NOT NULL,
 UNIQUE(project,command)
);
CREATE TABLE studio_process_revocations (
 project TEXT NOT NULL,
 command TEXT NOT NULL CHECK(length(command)>0),
 approval TEXT NOT NULL REFERENCES studio_process_approvals(id),
 approver TEXT NOT NULL,
 PRIMARY KEY(project,command)
);
CREATE TRIGGER studio_runs_no_update BEFORE UPDATE ON studio_runs BEGIN SELECT RAISE(ABORT,'immutable admission'); END;
CREATE TRIGGER studio_runs_no_delete BEFORE DELETE ON studio_runs BEGIN SELECT RAISE(ABORT,'immutable admission'); END;
CREATE TRIGGER studio_run_evidence_no_update BEFORE UPDATE ON studio_run_evidence BEGIN SELECT RAISE(ABORT,'append-only evidence'); END;
CREATE TRIGGER studio_run_evidence_no_delete BEFORE DELETE ON studio_run_evidence BEGIN SELECT RAISE(ABORT,'append-only evidence'); END;
CREATE TRIGGER studio_approvals_no_update BEFORE UPDATE ON studio_process_approvals BEGIN SELECT RAISE(ABORT,'immutable approval'); END;
CREATE TRIGGER studio_approvals_no_delete BEFORE DELETE ON studio_process_approvals BEGIN SELECT RAISE(ABORT,'immutable approval'); END;
CREATE TRIGGER studio_revocations_no_update BEFORE UPDATE ON studio_process_revocations BEGIN SELECT RAISE(ABORT,'append-only revocation'); END;
CREATE TRIGGER studio_revocations_no_delete BEFORE DELETE ON studio_process_revocations BEGIN SELECT RAISE(ABORT,'append-only revocation'); END;

CREATE TABLE studio_quota_settlements (
 dispatch TEXT PRIMARY KEY REFERENCES studio_http_responses(dispatch),
 run_id TEXT NOT NULL REFERENCES studio_runs(run_id),
 observation BLOB NOT NULL
);
CREATE TRIGGER studio_quota_settlements_no_update BEFORE UPDATE ON studio_quota_settlements BEGIN SELECT RAISE(ABORT,'immutable quota settlement'); END;
CREATE TRIGGER studio_quota_settlements_no_delete BEFORE DELETE ON studio_quota_settlements BEGIN SELECT RAISE(ABORT,'immutable quota settlement'); END;
