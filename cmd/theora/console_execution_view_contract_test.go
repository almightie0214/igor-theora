package main

import (
	"database/sql"
	"errors"
	"net/url"
	"path/filepath"
	"testing"
)

func execProjectionSQL(db *sql.DB, text string) error {
	_, err := db.Exec(text)
	return errors.Join(err, db.Close())
}

func openProjectionSQL(project string) (*sql.DB, error) {
	path, err := filepath.Abs(filepath.Join(project, ".theora", "data", "core.sqlite3"))
	if err != nil {
		return nil, err
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(path), OmitHost: true}
	u.RawQuery = url.Values{"_pragma": {"busy_timeout(5000)"}}.Encode()
	return sql.Open("sqlite", u.String())
}

func projectionSQL(t *testing.T, project, text string) {
	if err := projectionWrite(project, text); err != nil {
		t.Fatal(err)
	}
}

func projectionWrite(project, text string) error {
	db, err := openProjectionSQL(project)
	if err != nil {
		return err
	}
	return execProjectionSQL(db, text)
}
