CREATE TABLE IF NOT EXISTS studio_rotation (
 provider TEXT NOT NULL, revision INTEGER NOT NULL, principal TEXT NOT NULL,
 command TEXT NOT NULL, request BLOB NOT NULL, snapshot BLOB NOT NULL,
 PRIMARY KEY(provider,revision), UNIQUE(principal,command)
);
CREATE TRIGGER IF NOT EXISTS studio_rotation_no_update BEFORE UPDATE ON studio_rotation BEGIN SELECT RAISE(ABORT,'immutable rotation'); END;
CREATE TRIGGER IF NOT EXISTS studio_rotation_no_delete BEFORE DELETE ON studio_rotation BEGIN SELECT RAISE(ABORT,'immutable rotation'); END;
CREATE TABLE IF NOT EXISTS studio_selections (
 id TEXT PRIMARY KEY, run_id TEXT NOT NULL, invocation TEXT NOT NULL,
 dispatch TEXT NOT NULL, provider TEXT NOT NULL, policy_revision INTEGER NOT NULL,
 cursor INTEGER NOT NULL, request BLOB NOT NULL, receipt BLOB NOT NULL,
 attempt INTEGER NOT NULL,
 UNIQUE(invocation,attempt), UNIQUE(dispatch,attempt), UNIQUE(provider,policy_revision,cursor)
);
CREATE TABLE IF NOT EXISTS studio_selection_reservations (
 selection TEXT PRIMARY KEY REFERENCES studio_selections(id), receipt BLOB NOT NULL
);
CREATE TRIGGER IF NOT EXISTS studio_selections_no_update BEFORE UPDATE ON studio_selections BEGIN SELECT RAISE(ABORT,'immutable selection'); END;
CREATE TRIGGER IF NOT EXISTS studio_selections_no_delete BEFORE DELETE ON studio_selections BEGIN SELECT RAISE(ABORT,'immutable selection'); END;
CREATE TRIGGER IF NOT EXISTS studio_selection_reservations_no_update BEFORE UPDATE ON studio_selection_reservations BEGIN SELECT RAISE(ABORT,'immutable reservation binding'); END;
CREATE TRIGGER IF NOT EXISTS studio_selection_reservations_no_delete BEFORE DELETE ON studio_selection_reservations BEGIN SELECT RAISE(ABORT,'immutable reservation binding'); END;
