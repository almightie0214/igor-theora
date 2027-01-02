// Package store keeps Theora's state in the home database.
package store

import (
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/provider"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

//go:embed schema.sql
var schema string

type Store struct {
	db       *sql.DB
	home     string
	signal   changeSignal
	catalogs sync.Map // provider catalog key to *provider.Catalog
}

func (s *Store) Catalog(key string) *provider.Catalog {
	catalog, _ := s.catalogs.LoadOrStore(key, &provider.Catalog{})
	return catalog.(*provider.Catalog)
}

func Open(home string) (*Store, error) {
	dir, err := filepath.Abs(filepath.Join(home, "data"))
	if err != nil {
		return nil, err
	}
	if err := fileio.EnsurePrivateDirectory(dir); err != nil {
		return nil, err
	}
	db, err := connect(dir, "rwc")
	if err != nil {
		return nil, err
	}
	if err = enableWAL(db); err == nil {
		if _, err = db.Exec(schema); err == nil {
			err = addUsageSource(db)
		}
	}
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("open %s: %w", filepath.Join(dir, "theora.sqlite3"), err)
	}
	return newStore(db, home), nil
}

//go:embed usage_source.sql
var usageSource string

// Take the immediate transaction before testing for the column: a second
// console may open the same pre-upgrade home concurrently.
func addUsageSource(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var found bool
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM pragma_table_info('usage') WHERE name='host_cli')`).Scan(&found); err != nil {
		return err
	}
	if !found {
		if _, err := tx.Exec(usageSource); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// OpenExisting opens an existing database without initializing the schema.
func OpenExisting(home string) (*Store, error) {
	dir := filepath.Join(home, "data")
	if _, err := os.Stat(filepath.Join(dir, "theora.sqlite3")); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	db, err := connect(dir, "rw")
	if err != nil {
		return nil, err
	}
	// Another process may have created the file and not yet committed the schema.
	var tables int
	if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE name='tasks'").Scan(&tables); err != nil || tables == 0 {
		db.Close()
		return nil, err
	}
	return newStore(db, home), nil
}

func connect(dir, mode string) (*sql.DB, error) {
	path := filepath.ToSlash(filepath.Join(dir, "theora.sqlite3"))
	u := url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(path, "/"), RawQuery: "mode=" + mode + "&_txlock=immediate&_pragma=busy_timeout(5000)&_pragma=foreign_keys(on)"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

func enableWAL(db *sql.DB) error {
	// Concurrent first opens can return BUSY before SQLite invokes its busy handler.
	deadline := time.Now().Add(5 * time.Second)
	for {
		var mode string
		err := db.QueryRow("PRAGMA journal_mode=WAL").Scan(&mode)
		if err == nil && mode != "wal" {
			return fmt.Errorf("SQLite journal mode %q, expected WAL", mode)
		}
		locked, ok := errors.AsType[*sqlite.Error](err)
		if !ok || locked.Code()&0xff != sqlite3.SQLITE_BUSY || !time.Now().Before(deadline) {
			return err
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (s *Store) Load(providerID, account string) (codex.Quota, provider.State, bool) {
	var quota, state string
	err := s.db.QueryRow("SELECT quota, state FROM accounts WHERE provider = ? AND account = ?", providerID, account).Scan(&quota, &state)
	var q codex.Quota
	var st provider.State
	if err != nil || json.Unmarshal([]byte(quota), &q) != nil || json.Unmarshal([]byte(state), &st) != nil {
		return codex.Quota{}, provider.State{}, false
	}
	return q, st, true
}

func (s *Store) Save(providerID, account string, q codex.Quota, rejection *provider.State) error {
	q.Windows = slices.Clone(q.Windows)
	for i := range q.Windows {
		q.Windows[i].ResetsAt = q.Windows[i].ResetsAt.UTC()
	}
	quota, err := json.Marshal(q)
	if err != nil {
		return err
	}
	var state any
	if rejection != nil {
		data, err := json.Marshal(rejection)
		if err != nil {
			return err
		}
		state = string(data)
	}
	_, err = s.exec(`INSERT INTO accounts (provider, account, quota, state) VALUES (?1, ?2, ?3, coalesce(?4,'{}'))
		ON CONFLICT (provider, account) DO UPDATE SET quota = excluded.quota, state = coalesce(?4,accounts.state)`,
		providerID, account, string(quota), state)
	return err
}
