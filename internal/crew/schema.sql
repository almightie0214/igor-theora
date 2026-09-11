CREATE TABLE crew_revisions (
 project TEXT NOT NULL,
 revision INTEGER NOT NULL CHECK(revision>0),
 schema_version INTEGER NOT NULL CHECK(schema_version>0),
 digest BLOB NOT NULL CHECK(length(digest)=32),
 content BLOB NOT NULL,
 PRIMARY KEY(project,revision)
);
CREATE TABLE crew_receipts (
 project TEXT NOT NULL,
 command TEXT NOT NULL,
 payload_digest BLOB NOT NULL CHECK(length(payload_digest)=32),
 revision INTEGER NOT NULL,
 PRIMARY KEY(project,command),
 FOREIGN KEY(project,revision) REFERENCES crew_revisions(project,revision)
);
CREATE TABLE crew_account_connections (
 project TEXT NOT NULL,
 account TEXT NOT NULL,
 PRIMARY KEY(project,account)
);
