package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
)

const preservedSourceSchema = `
CREATE TABLE IF NOT EXISTS studio_preserved_sources (
 source TEXT PRIMARY KEY, path TEXT NOT NULL UNIQUE, command TEXT NOT NULL,
 request BLOB NOT NULL, seal BLOB NOT NULL
);
CREATE TABLE IF NOT EXISTS studio_preserved_source_observations (
 source TEXT NOT NULL REFERENCES studio_preserved_sources(source), command TEXT NOT NULL,
 request BLOB NOT NULL, observation BLOB NOT NULL, PRIMARY KEY(source,command)
);
CREATE TABLE IF NOT EXISTS studio_preserved_source_accounts (
 project TEXT NOT NULL, workflow TEXT NOT NULL, identity TEXT NOT NULL,
 source TEXT NOT NULL REFERENCES studio_preserved_sources(source), native_head TEXT NOT NULL,
 budget BLOB NOT NULL, PRIMARY KEY(project,workflow,identity)
);
CREATE TABLE IF NOT EXISTS studio_preserved_source_links (
 source TEXT NOT NULL REFERENCES studio_preserved_sources(source), command TEXT NOT NULL,
 project TEXT NOT NULL, workflow TEXT NOT NULL, receipt BLOB NOT NULL,
 PRIMARY KEY(source,command)
);
`

// Source files are hashed in place, including the WAL. No original storage is
// opened through OpenStore and no lifecycle row is copied into active tables.
type PreservedSourceFile struct {
	Path    string
	Size    int64
	Digest  [32]byte
	Missing bool
}

type PreservedSourceCommand struct {
	Source, Command, Path string
	Digest                [32]byte
	OrchestrationDigest   [32]byte
}

type PreservedSourceAccount struct {
	Project, Workflow string
	Identity, Head    string
	Digest            [32]byte
	Summary           BudgetSummary
}

type PreservedSourceWorkspace struct {
	Execution    string
	Path         string
	Digest       [32]byte
	IndexDigest  [32]byte
	Head         string
	Repository   string
	Preservation WorkPreservation
}

type PreservedSourceEvidence struct {
	Kind, Identity string
	Digest         [32]byte
	Raw            []byte `json:",omitempty"`
}

type PreservedSourceSeal struct {
	Source, Path                    string
	Digest                          [32]byte
	Files                           []PreservedSourceFile
	Accounts                        []PreservedSourceAccount
	Workspaces                      []PreservedSourceWorkspace
	Evidence                        []PreservedSourceEvidence
	Limitations                     []string
	WriterEnded, WorkspacePreserved bool
	// Old Node progress is history; it is never converted into current work.
	ProgressContinuation bool
}

// PreservedSourceFingerprint retains original physical path and byte identity.
// Missing sidecars are part of the snapshot and must remain missing on replay.
func PreservedSourceFingerprint(path string) ([]PreservedSourceFile, [32]byte, error) {
	if !filepath.IsAbs(path) {
		return nil, [32]byte{}, ErrConflict
	}
	physical, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, [32]byte{}, err
	}
	if filepath.Clean(physical) != filepath.Clean(path) {
		return nil, [32]byte{}, ErrConflict
	}
	var files []PreservedSourceFile
	for _, suffix := range []string{"", "-wal", "-shm"} {
		item := PreservedSourceFile{Path: path + suffix}
		item.Digest, item.Size, err = preservedFileDigest(item.Path)
		if err != nil {
			if suffix == "" || !errors.Is(err, os.ErrNotExist) {
				return nil, [32]byte{}, err
			}
			item.Missing = true
		}
		files = append(files, item)
	}
	raw, _ := json.Marshal(files)
	return files, sha256.Sum256(raw), nil
}

func preservedFileDigest(path string) ([32]byte, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return [32]byte{}, 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	var digest [32]byte
	copy(digest[:], h.Sum(nil))
	return digest, n, err
}

func openPreservedNativeSource(ctx context.Context, path string) (*sql.DB, error) {
	p := filepath.ToSlash(path)
	if volume := filepath.VolumeName(path); len(volume) == 2 && volume[1] == ':' {
		p = "/" + p
	}
	u := url.URL{Scheme: "file", Path: p}
	query := u.Query()
	query.Set("mode", "ro")
	query.Add("_pragma", "query_only(1)")
	u.RawQuery = query.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err = db.PingContext(ctx); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return db, nil
}

// SealPreservedSource requires Bridge's live, exclusive original-directory lease
// guard. An acknowledgement or a saved PID is not writer termination evidence.
func (s *Store) SealPreservedSource(ctx context.Context, c PreservedSourceCommand, guard func(context.Context, string) error) (out PreservedSourceSeal, err error) {
	if !validKey(c.Source) || !validKey(c.Command) || guard == nil {
		return out, ErrConflict
	}
	request, _ := json.Marshal(c)
	var replay bool
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var prior, raw []byte
		e := tx.QueryRowContext(ctx, `SELECT request,seal FROM studio_preserved_sources WHERE source=?`, c.Source).Scan(&prior, &raw)
		if errors.Is(e, sql.ErrNoRows) {
			return nil
		}
		if e != nil {
			return e
		}
		if string(prior) != string(request) {
			return ErrConflict
		}
		replay = true
		return json.Unmarshal(raw, &out)
	})
	if err != nil || replay {
		return out, err
	}
	if err = guard(ctx, c.Path); err != nil {
		return out, err
	}
	files, digest, err := PreservedSourceFingerprint(c.Path)
	if err != nil || digest != c.Digest {
		return out, errors.Join(ErrConflict, err)
	}
	// Native reads run outside the active-owner write transaction.
	out, err = readPreservedNativeEvidence(ctx, c, files, s.db)
	if err != nil {
		return out, err
	}
	if err = guard(ctx, c.Path); err != nil {
		return out, err
	}
	_, after, e := PreservedSourceFingerprint(c.Path)
	if e != nil || after != digest {
		return out, errors.Join(ErrConflict, e)
	}
	raw, _ := json.Marshal(out)
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var prior, seal []byte
		e := tx.QueryRowContext(ctx, `SELECT request,seal FROM studio_preserved_sources WHERE source=?`, c.Source).Scan(&prior, &seal)
		if e == nil {
			if string(prior) != string(request) {
				return ErrConflict
			}
			return json.Unmarshal(seal, &out)
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		_, e = tx.ExecContext(ctx, `INSERT INTO studio_preserved_sources VALUES(?,?,?,?,?)`, c.Source, c.Path, c.Command, request, raw)
		return e
	})
	return out, err
}

// QueryPreservedSource is an effects-free historical query. It never opens the
// original DB, acquires authority, restores a workspace, or selects a Session.
func (s *Store) QueryPreservedSource(ctx context.Context, source string) (out PreservedSourceSeal, err error) {
	if !validKey(source) {
		return out, ErrConflict
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var raw []byte
		if e := tx.QueryRowContext(ctx, `SELECT seal FROM studio_preserved_sources WHERE source=?`, source).Scan(&raw); e != nil {
			return e
		}
		return json.Unmarshal(raw, &out)
	})
	return out, err
}

func preservedSourceLimitation(out *PreservedSourceSeal, reason string) {
	out.Limitations = append(out.Limitations, fmt.Sprintf("protected source: %s", reason))
}
