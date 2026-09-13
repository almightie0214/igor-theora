package incident

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

// ProcessStore owns only Maestro's separate directory and incident database.
type ProcessStore struct {
	Incidents *ConflictIncidents
	db        *sql.DB
	lease     *os.File
}

func OpenProcessStore(ctx context.Context, directory string) (out *ProcessStore, err error) {
	if err = os.MkdirAll(directory, 0700); err != nil {
		return nil, err
	}
	directory, err = filepath.EvalSymlinks(directory)
	if err != nil {
		return nil, err
	}
	out = &ProcessStore{}
	defer func() {
		if err != nil {
			err = errors.Join(err, out.Close())
		}
	}()
	out.lease, err = os.OpenFile(filepath.Join(directory, "process.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return out, err
	}
	if err = lockProcessStore(out.lease); err != nil {
		return out, err
	}
	out.db, err = sql.Open("sqlite", processDatabaseDSN(filepath.Join(directory, "maestro.sqlite3")))
	if err != nil {
		return out, err
	}
	out.db.SetMaxOpenConns(1)
	out.Incidents, err = OpenConflictIncidents(ctx, out.db)
	return out, err
}

func processDatabaseDSN(path string) string {
	volume := filepath.VolumeName(path)
	path = filepath.ToSlash(path)
	if len(volume) == 2 && volume[1] == ':' {
		path = "/" + path
	}
	return (&url.URL{Scheme: "file", Path: path}).String()
}

func (s *ProcessStore) Close() error {
	var err error
	if s.db != nil {
		err = s.db.Close()
	}
	if s.lease != nil {
		err = errors.Join(err, s.lease.Close())
	}
	return err
}
