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
-- Existing ciphertext remains readable; revision metadata survives payload disposal.
DROP TRIGGER IF EXISTS studio_credentials_no_delete;
CREATE TABLE IF NOT EXISTS studio_credential_metadata (
 revision TEXT PRIMARY KEY, account TEXT NOT NULL, kind TEXT NOT NULL,
 principal TEXT NOT NULL, generation INTEGER NOT NULL
);
INSERT OR IGNORE INTO studio_credential_metadata
 SELECT revision,account,'legacy','',0 FROM studio_credentials;
CREATE TRIGGER IF NOT EXISTS studio_credential_metadata_no_update BEFORE UPDATE ON studio_credential_metadata BEGIN SELECT RAISE(ABORT,'immutable credential metadata'); END;
CREATE TRIGGER IF NOT EXISTS studio_credential_metadata_no_delete BEFORE DELETE ON studio_credential_metadata BEGIN SELECT RAISE(ABORT,'immutable credential metadata'); END;
CREATE TRIGGER IF NOT EXISTS studio_credentials_metadata AFTER INSERT ON studio_credentials BEGIN
 INSERT OR IGNORE INTO studio_credential_metadata VALUES(NEW.revision,NEW.account,'legacy','',0);
END;
-- A claimed revision is uncertain until atomic rotation commits. No TTL/reclaim.
CREATE TABLE IF NOT EXISTS studio_refresh_claims (
 credential TEXT PRIMARY KEY, account TEXT NOT NULL, generation INTEGER NOT NULL,
 principal TEXT NOT NULL, command TEXT NOT NULL UNIQUE,
 state TEXT NOT NULL CHECK(state IN ('refresh_unknown','committed')), winner TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS studio_principals (
 ref TEXT PRIMARY KEY, provider TEXT NOT NULL, issuer TEXT NOT NULL,
 subject TEXT NOT NULL, workspace TEXT NOT NULL, account TEXT NOT NULL UNIQUE,
 UNIQUE(provider,issuer,subject,workspace)
);
CREATE TRIGGER IF NOT EXISTS studio_principals_no_update BEFORE UPDATE ON studio_principals BEGIN SELECT RAISE(ABORT,'immutable principal'); END;
CREATE TRIGGER IF NOT EXISTS studio_principals_no_delete BEFORE DELETE ON studio_principals BEGIN SELECT RAISE(ABORT,'immutable principal'); END;
