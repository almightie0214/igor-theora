package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"
)

const projectSourceSchemaSQL = `
CREATE TABLE IF NOT EXISTS studio_project_sources(
 source_id TEXT PRIMARY KEY,
 project TEXT NOT NULL,
 kind TEXT NOT NULL,
 lineage TEXT NOT NULL,
 revision BLOB NOT NULL CHECK(length(revision)=32),
 title TEXT NOT NULL,
 metadata BLOB NOT NULL,
 projection BLOB NOT NULL,
 projection_digest BLOB NOT NULL CHECK(length(projection_digest)=32),
 project_readable INTEGER NOT NULL CHECK(project_readable IN (0,1)),
 UNIQUE(project,kind,lineage,revision));
CREATE TABLE IF NOT EXISTS studio_project_source_heads(
 project TEXT NOT NULL,
 kind TEXT NOT NULL,
 lineage TEXT NOT NULL,
 source_id TEXT,
 revision BLOB NOT NULL CHECK(length(revision)=32),
 authority_epoch INTEGER NOT NULL CHECK(authority_epoch>0),
 state TEXT NOT NULL CHECK(state IN ('available','revoked')),
 PRIMARY KEY(project,kind,lineage),
 FOREIGN KEY(source_id) REFERENCES studio_project_sources(source_id));
CREATE TABLE IF NOT EXISTS studio_project_source_commands(
 project TEXT NOT NULL,
 command TEXT NOT NULL,
 payload_digest BLOB NOT NULL CHECK(length(payload_digest)=32),
 result BLOB NOT NULL,
 PRIMARY KEY(project,command));
CREATE TRIGGER IF NOT EXISTS studio_project_sources_no_update BEFORE UPDATE ON studio_project_sources BEGIN SELECT RAISE(ABORT,'immutable project source'); END;
CREATE TRIGGER IF NOT EXISTS studio_project_sources_no_delete BEFORE DELETE ON studio_project_sources BEGIN SELECT RAISE(ABORT,'immutable project source'); END;
CREATE TRIGGER IF NOT EXISTS studio_project_source_commands_no_update BEFORE UPDATE ON studio_project_source_commands BEGIN SELECT RAISE(ABORT,'immutable project source command'); END;
CREATE TRIGGER IF NOT EXISTS studio_project_source_commands_no_delete BEFORE DELETE ON studio_project_source_commands BEGIN SELECT RAISE(ABORT,'immutable project source command'); END;
`

const projectSourceFTSSchema = `CREATE VIRTUAL TABLE IF NOT EXISTS studio_project_source_fts USING fts5(source_id UNINDEXED,project UNINDEXED,kind,lineage UNINDEXED,title,metadata,projection,tokenize='unicode61')`

type ProjectSourceCommand struct {
	Project, Command, Kind, Lineage, Title string
	Revision                               [32]byte
	Metadata                               map[string]string
	Projection                             []byte
	ProjectReadable, Available             bool
	AuthorityEpoch                         int64
}

type ProjectSourceReceipt struct {
	Source         string
	Revision       [32]byte
	State          string
	AuthorityEpoch int64
}

func (s *Store) ProjectSource(ctx context.Context, command ProjectSourceCommand) (receipt ProjectSourceReceipt, err error) {
	if err = validateProjectSourceCommand(command); err != nil {
		return receipt, err
	}
	payload, err := json.Marshal(command)
	if err != nil {
		return receipt, err
	}
	digest := sha256.Sum256(payload)
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		found, replayErr := loadProjectSourceReplay(ctx, tx, command, digest, &receipt)
		if replayErr != nil || found {
			return replayErr
		}
		if command.Available {
			if err := publishProjectSource(ctx, tx, command, &receipt); err != nil {
				return err
			}
		} else if err := revokeProjectSource(ctx, tx, command, &receipt); err != nil {
			return err
		}
		if err := updateProjectSourceFTSTx(ctx, tx, command.Project, command.Kind, command.Lineage); err != nil {
			return err
		}
		raw, marshalErr := json.Marshal(receipt)
		if marshalErr != nil {
			return marshalErr
		}
		_, insertErr := tx.ExecContext(ctx, `INSERT INTO studio_project_source_commands VALUES(?,?,?,?)`, command.Project, command.Command, digest[:], raw)
		return insertErr
	})
	if err != nil {
		return ProjectSourceReceipt{}, err
	}
	return receipt, nil
}

func validateProjectSourceCommand(command ProjectSourceCommand) error {
	if !validKey(command.Project) || !validKey(command.Command) || !validKey(command.Kind) || !validKey(command.Lineage) || command.Revision == [32]byte{} || command.AuthorityEpoch < 0 {
		return ErrConflict
	}
	if !command.Available {
		return nil
	}
	return validateAvailableProjectSource(command)
}

func validateAvailableProjectSource(command ProjectSourceCommand) error {
	if len(command.Projection) == 0 || len(command.Projection) > MaxToolSourceBytes || !utf8.Valid(command.Projection) || len(command.Title) > 512 || !utf8.ValidString(command.Title) {
		return ErrConflict
	}
	if command.ProjectReadable && !projectReadableSourceKind(command.Kind) {
		return ErrConflict
	}
	for key, value := range command.Metadata {
		if !validKey(key) || len(value) > 2048 || !utf8.ValidString(value) || forbiddenProjectMetadata(key) {
			return ErrConflict
		}
	}
	return nil
}

func projectReadableSourceKind(kind string) bool {
	switch kind {
	case "knowledge", "journal", "work", "task", "artifact", "document", "error", "path":
		return true
	default:
		return false
	}
}

func forbiddenProjectMetadata(key string) bool {
	key = strings.ToLower(key)
	return strings.Contains(key, "credential") || strings.Contains(key, "secret") || strings.Contains(key, "provider_private") || strings.Contains(key, "confidential")
}

func loadProjectSourceReplay(ctx context.Context, tx *sql.Tx, command ProjectSourceCommand, digest [32]byte, receipt *ProjectSourceReceipt) (bool, error) {
	var stored, raw []byte
	err := tx.QueryRowContext(ctx, `SELECT payload_digest,result FROM studio_project_source_commands WHERE project=? AND command=?`, command.Project, command.Command).Scan(&stored, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !equalProjectSourceDigest(stored, digest) || json.Unmarshal(raw, receipt) != nil {
		return false, ErrConflict
	}
	return true, nil
}

func publishProjectSource(ctx context.Context, tx *sql.Tx, command ProjectSourceCommand, receipt *ProjectSourceReceipt) error {
	epoch, err := nextProjectSourceEpoch(ctx, tx, command)
	if err != nil {
		return err
	}
	metadata, err := json.Marshal(command.Metadata)
	if err != nil {
		return err
	}
	projectionDigest := sha256.Sum256(command.Projection)
	var source string
	var storedMetadata, storedProjection, storedDigest []byte
	var title string
	var readable bool
	err = tx.QueryRowContext(ctx, `SELECT source_id,title,metadata,projection,projection_digest,project_readable FROM studio_project_sources WHERE project=? AND kind=? AND lineage=? AND revision=?`, command.Project, command.Kind, command.Lineage, command.Revision[:]).Scan(&source, &title, &storedMetadata, &storedProjection, &storedDigest, &readable)
	if err == nil {
		if title != command.Title || !equalProjectSourceDigest(storedDigest, projectionDigest) || string(storedMetadata) != string(metadata) || string(storedProjection) != string(command.Projection) || readable != command.ProjectReadable {
			return ErrConflict
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	} else {
		source, err = newID("source-")
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO studio_project_sources VALUES(?,?,?,?,?,?,?,?,?,?)`, source, command.Project, command.Kind, command.Lineage, command.Revision[:], command.Title, metadata, command.Projection, projectionDigest[:], command.ProjectReadable); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO studio_project_source_heads VALUES(?,?,?,?,?,?,'available') ON CONFLICT(project,kind,lineage) DO UPDATE SET source_id=excluded.source_id,revision=excluded.revision,authority_epoch=excluded.authority_epoch,state='available'`, command.Project, command.Kind, command.Lineage, source, command.Revision[:], epoch); err != nil {
		return err
	}
	*receipt = ProjectSourceReceipt{Source: source, Revision: command.Revision, State: "available", AuthorityEpoch: epoch}
	return nil
}

func revokeProjectSource(ctx context.Context, tx *sql.Tx, command ProjectSourceCommand, receipt *ProjectSourceReceipt) error {
	epoch, err := nextProjectSourceEpoch(ctx, tx, command)
	if err != nil {
		return err
	}
	var source string
	err = tx.QueryRowContext(ctx, `SELECT coalesce(source_id,'') FROM studio_project_source_heads WHERE project=? AND kind=? AND lineage=?`, command.Project, command.Kind, command.Lineage).Scan(&source)
	if errors.Is(err, sql.ErrNoRows) {
		if _, err = tx.ExecContext(ctx, `INSERT INTO studio_project_source_heads VALUES(?,?,?,?,?,?,'revoked')`, command.Project, command.Kind, command.Lineage, nil, command.Revision[:], epoch); err != nil {
			return err
		}
	} else if err != nil {
		return err
	} else if _, err = tx.ExecContext(ctx, `UPDATE studio_project_source_heads SET source_id=NULL,revision=?,authority_epoch=?,state='revoked' WHERE project=? AND kind=? AND lineage=?`, command.Revision[:], epoch, command.Project, command.Kind, command.Lineage); err != nil {
		return err
	}
	*receipt = ProjectSourceReceipt{Source: source, Revision: command.Revision, State: "revoked", AuthorityEpoch: epoch}
	return nil
}

func nextProjectSourceEpoch(ctx context.Context, tx *sql.Tx, command ProjectSourceCommand) (int64, error) {
	var current int64
	var revision []byte
	var state string
	err := tx.QueryRowContext(ctx, `SELECT authority_epoch,revision,state FROM studio_project_source_heads WHERE project=? AND kind=? AND lineage=?`, command.Project, command.Kind, command.Lineage).Scan(&current, &revision, &state)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	if command.AuthorityEpoch > 0 {
		wantState := "revoked"
		if command.Available {
			wantState = "available"
		}
		if command.AuthorityEpoch == current && equalProjectSourceDigest(revision, command.Revision) && state == wantState {
			return current, nil
		}
		if command.AuthorityEpoch <= current {
			return 0, ErrConflict
		}
		return command.AuthorityEpoch, nil
	}
	return current + 1, nil
}

func equalProjectSourceDigest(raw []byte, digest [32]byte) bool {
	return len(raw) == sha256.Size && string(raw) == string(digest[:])
}

func updateProjectSourceFTSTx(ctx context.Context, tx *sql.Tx, project, kind, lineage string) error {
	if _, err := tx.ExecContext(ctx, projectSourceFTSSchema); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM studio_project_source_fts WHERE project=? AND kind=? AND lineage=?`, project, kind, lineage); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO studio_project_source_fts
		SELECT s.source_id,s.project,s.kind,s.lineage,s.title,s.metadata,s.projection
		FROM studio_project_sources s JOIN studio_project_source_heads h ON h.project=s.project AND h.kind=s.kind AND h.lineage=s.lineage AND h.source_id=s.source_id
		WHERE s.project=? AND s.kind=? AND s.lineage=? AND s.project_readable=1 AND h.state='available'`, project, kind, lineage)
	return err
}
