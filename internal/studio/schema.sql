CREATE TABLE studio_rooms (
 id TEXT PRIMARY KEY,
 project TEXT NOT NULL,
 command TEXT NOT NULL,
 UNIQUE(project,command)
);
CREATE TABLE studio_lanes (
 id TEXT PRIMARY KEY,
 room TEXT NOT NULL REFERENCES studio_rooms(id),
 agent TEXT NOT NULL,
 role_revision TEXT NOT NULL,
 command TEXT NOT NULL,
 UNIQUE(room,command)
);
CREATE TABLE studio_journal (
 sequence INTEGER PRIMARY KEY AUTOINCREMENT,
 lane TEXT NOT NULL REFERENCES studio_lanes(id),
 command TEXT NOT NULL,
 visibility TEXT NOT NULL CHECK(visibility IN ('private','shared')),
 body TEXT NOT NULL,
 UNIQUE(lane,command)
);
CREATE INDEX studio_lanes_room ON studio_lanes(room);
CREATE INDEX studio_journal_lane_sequence ON studio_journal(lane,sequence);
CREATE TRIGGER studio_rooms_no_update BEFORE UPDATE ON studio_rooms BEGIN SELECT RAISE(ABORT,'immutable Room'); END;
CREATE TRIGGER studio_rooms_no_delete BEFORE DELETE ON studio_rooms BEGIN SELECT RAISE(ABORT,'immutable Room'); END;
CREATE TRIGGER studio_lanes_no_update BEFORE UPDATE ON studio_lanes BEGIN SELECT RAISE(ABORT,'immutable Lane'); END;
CREATE TRIGGER studio_lanes_no_delete BEFORE DELETE ON studio_lanes BEGIN SELECT RAISE(ABORT,'immutable Lane'); END;
CREATE TRIGGER studio_journal_no_update BEFORE UPDATE ON studio_journal BEGIN SELECT RAISE(ABORT,'append-only journal'); END;
CREATE TRIGGER studio_journal_no_delete BEFORE DELETE ON studio_journal BEGIN SELECT RAISE(ABORT,'append-only journal'); END;
