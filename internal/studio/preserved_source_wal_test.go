package studio

import (
	"database/sql"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestPreservedSourceNativeReaderRetainsUncheckpointedWAL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "original.sqlite3")
	p := filepath.ToSlash(path)
	if volume := filepath.VolumeName(path); len(volume) == 2 && volume[1] == ':' {
		p = "/" + p
	}
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: p}).String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(`PRAGMA journal_mode=WAL; PRAGMA wal_autocheckpoint=0; CREATE TABLE native_probe(value TEXT NOT NULL); INSERT INTO native_probe VALUES('original WAL evidence')`); err != nil {
		t.Fatal(err)
	}
	files, before, err := PreservedSourceFingerprint(path)
	if err != nil {
		t.Fatal(err)
	}
	if files[1].Missing || files[1].Size == 0 {
		t.Fatal("native WAL fixture was checkpointed")
	}
	snapshot, cleanup, err := flow.PreservedSourceNativeSnapshot(t.Context(), path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	reader, err := openPreservedNativeSource(t.Context(), snapshot)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	var value string
	if err = reader.QueryRow(`SELECT value FROM native_probe`).Scan(&value); err != nil {
		t.Fatal(err)
	}
	if err = reader.Close(); err != nil {
		t.Fatal(err)
	}
	_, after, err := PreservedSourceFingerprint(path)
	if err != nil || before != after || value != "original WAL evidence" {
		t.Fatal("native reader changed or discarded original WAL bytes", before, after, err)
	}
}
