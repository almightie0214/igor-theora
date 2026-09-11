package crew

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// Publish atomically appends content and its command receipt. Retry an ambiguous
// commit with the same command: replay returns its original, not latest revision.
func (s *Store) Publish(ctx context.Context, c PublishCommand) (ConfigRevision, error) {
	content, digest, payload, err := preparePublish(c)
	if err != nil {
		return ConfigRevision{}, err
	}
	var result ConfigRevision
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if err := checkSchema(ctx, tx); err != nil {
			return err
		}
		revision, err := publishRevision(ctx, tx, c, content, digest, payload)
		if err != nil {
			return err
		}
		result, err = queryRevision(ctx, tx, c.Project, revision)
		return err
	})
	if err != nil {
		return ConfigRevision{}, err
	}
	return result, nil
}

func publishRevision(ctx context.Context, tx *sql.Tx, c PublishCommand, content []byte, digest, payload Digest) (uint64, error) {
	revision, err := publishReceiptRevision(ctx, tx, c, payload)
	if err == nil {
		return revision, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE(max(revision),0) FROM crew_revisions WHERE project=?", c.Project).Scan(&revision); err != nil {
		return 0, err
	}
	if revision != c.ExpectedRevision {
		return 0, ErrRevisionConflict
	}
	revision++
	if _, err := tx.ExecContext(ctx, "INSERT INTO crew_revisions VALUES(?,?,?,?,?)", c.Project, revision, c.SchemaVersion, digest[:], content); err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO crew_receipts VALUES(?,?,?,?)", c.Project, c.Command, payload[:], revision)
	return revision, err
}

func publishReceiptRevision(ctx context.Context, tx *sql.Tx, c PublishCommand, payload Digest) (uint64, error) {
	var stored []byte
	var revision uint64
	err := tx.QueryRowContext(ctx, "SELECT payload_digest,revision FROM crew_receipts WHERE project=? AND command=?", c.Project, c.Command).Scan(&stored, &revision)
	if err == nil && !bytes.Equal(stored, payload[:]) {
		return 0, ErrCommandConflict
	}
	return revision, err
}

// PublishReceipt resolves only a previously accepted exact command. Callers can
// return an ambiguous save's durable result before checking today's catalog.
// Missing commands return sql.ErrNoRows; this query never admits a new write.
func (r Root) PublishReceipt(ctx context.Context, c PublishCommand) (result ConfigRevision, err error) {
	if r.store == nil {
		return result, ErrRuntimeUnavailable
	}
	_, _, payload, err := preparePublish(c)
	if err != nil {
		return result, err
	}
	err = r.store.transaction(ctx, func(tx *sql.Tx) error {
		revision, e := publishReceiptRevision(ctx, tx, c, payload)
		if e != nil {
			return e
		}
		result, e = queryRevision(ctx, tx, c.Project, revision)
		return e
	})
	return
}

// Query reads an exact Project revision, never silently substitutes latest.
func (s *Store) Query(ctx context.Context, project ProjectKey, revision uint64) (ConfigRevision, error) {
	var result ConfigRevision
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		if err := checkSchema(ctx, tx); err != nil {
			return err
		}
		var err error
		result, err = queryRevision(ctx, tx, project, revision)
		return err
	})
	if err != nil {
		return ConfigRevision{}, err
	}
	return result, nil
}

func queryRevision(ctx context.Context, tx *sql.Tx, project ProjectKey, revision uint64) (ConfigRevision, error) {
	result := ConfigRevision{Project: project, Revision: revision}
	var digest, content []byte
	err := tx.QueryRowContext(ctx, "SELECT schema_version,digest,content FROM crew_revisions WHERE project=? AND revision=?", project, revision).Scan(&result.SchemaVersion, &digest, &content)
	if err != nil {
		return ConfigRevision{}, err
	}
	if result.SchemaVersion != ConfigSchemaVersion {
		return ConfigRevision{}, ErrUnsupportedSchema
	}
	result.Digest = sha256.Sum256(content)
	if !bytes.Equal(result.Digest[:], digest) {
		return ConfigRevision{}, errors.New("Crew content digest mismatch")
	}
	var decoded struct {
		Project       ProjectKey
		SchemaVersion int
		Registry      Registry
		Contracts     []RoleContract
		Routes        []RoleRoutePreference
		Materials     []ProfileMaterial
	}
	decoder := json.NewDecoder(bytes.NewReader(content))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&decoded); err != nil {
		return ConfigRevision{}, err
	}
	if decoded.Project != project || decoded.SchemaVersion != result.SchemaVersion {
		return ConfigRevision{}, errors.New("Crew content identity mismatch")
	}
	if err := ValidateRegistry(decoded.Registry); err != nil {
		return ConfigRevision{}, fmt.Errorf("Crew stored registry: %w", err)
	}
	if err := validateContracts(decoded.Contracts, decoded.Registry); err != nil {
		return ConfigRevision{}, fmt.Errorf("Crew stored contracts: %w", err)
	}
	if err := ValidateRoutePreferences(decoded.Routes, decoded.Registry); err != nil {
		return ConfigRevision{}, fmt.Errorf("Crew stored routes: %w", err)
	}
	if err := validateMaterials(decoded.Materials, decoded.Registry); err != nil {
		return ConfigRevision{}, fmt.Errorf("Crew stored materials: %w", err)
	}
	result.Materials = decoded.Materials
	result.Routes = decoded.Routes
	result.Contracts = decoded.Contracts
	result.Registry = decoded.Registry
	return result, nil
}
