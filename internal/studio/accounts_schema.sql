CREATE TABLE IF NOT EXISTS studio_accounts (
 id TEXT NOT NULL, revision INTEGER NOT NULL, command TEXT NOT NULL UNIQUE,
 request BLOB NOT NULL, snapshot BLOB NOT NULL, PRIMARY KEY(id,revision)
);
CREATE TRIGGER IF NOT EXISTS studio_accounts_no_update BEFORE UPDATE ON studio_accounts BEGIN SELECT RAISE(ABORT,'immutable account history'); END;
CREATE TRIGGER IF NOT EXISTS studio_accounts_no_delete BEFORE DELETE ON studio_accounts BEGIN SELECT RAISE(ABORT,'immutable account history'); END;
CREATE TABLE IF NOT EXISTS studio_credentials (
 revision TEXT PRIMARY KEY, account TEXT NOT NULL, protected BLOB NOT NULL
);
CREATE TRIGGER IF NOT EXISTS studio_credentials_no_update BEFORE UPDATE ON studio_credentials BEGIN SELECT RAISE(ABORT,'immutable credential revision'); END;
CREATE TRIGGER IF NOT EXISTS studio_credentials_no_delete BEFORE DELETE ON studio_credentials BEGIN SELECT RAISE(ABORT,'immutable credential revision'); END;
