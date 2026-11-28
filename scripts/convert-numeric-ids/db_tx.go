package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
)

type stagedDB struct {
	targetPath string
	dstPath    string
	plan       *migrationPlan
}

type dbBackup struct {
	target string
	newDB  string
	moved  []string
	placed bool
}

// dbTransaction replaces one or more SQLite databases atomically and restores
// every already-replaced database (and its WAL/SHM sidecars) in reverse order
// if any later replacement fails.
type dbTransaction struct {
	hook    func(newDB, targetDB string) error
	backups []dbBackup
}

func stageProjectDatabase(ctx context.Context, dbPath string, publishedWiki map[string]bool) (*stagedDB, func(), error) {
	workDir, err := os.MkdirTemp(filepath.Dir(dbPath), ".convert-numeric-ids-*")
	if err != nil {
		return nil, nil, fmt.Errorf("create temp dir: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(workDir) }
	srcCopy := filepath.Join(workDir, "src.sqlite3")
	if err := copySQLiteFiles(dbPath, srcCopy); err != nil {
		cleanup()
		return nil, nil, err
	}
	dstPath := filepath.Join(workDir, "v4.sqlite3")
	plan, err := convertDatabase(ctx, srcCopy, dstPath, publishedWiki)
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	return &stagedDB{targetPath: dbPath, dstPath: dstPath, plan: plan}, cleanup, nil
}

// stageHomeDatabase prepares a v4 copy of <home>/data/core.sqlite3 on the same
// filesystem as the home DB so atomic replacement works across drives.
// When requireV3 is false (project+home run), an absent or already-v4 home DB
// is skipped so multiple projects sharing one home can be converted in turn.
func stageHomeDatabase(ctx context.Context, absHome string, requireV3 bool) (*stagedDB, func(), error) {
	homeDB := filepath.Join(absHome, "data", "core.sqlite3")
	if _, err := os.Stat(homeDB); errors.Is(err, os.ErrNotExist) {
		if requireV3 {
			return nil, nil, fmt.Errorf("open home database: %w", err)
		}
		return nil, nil, nil
	} else if err != nil {
		return nil, nil, fmt.Errorf("open home database: %w", err)
	}
	workDir, err := os.MkdirTemp(filepath.Dir(homeDB), ".convert-numeric-ids-*")
	if err != nil {
		return nil, nil, fmt.Errorf("create home temp dir: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(workDir) }
	srcCopy := filepath.Join(workDir, "src.sqlite3")
	if err := copySQLiteFiles(homeDB, srcCopy); err != nil {
		cleanup()
		return nil, nil, err
	}
	version, err := readSQLiteUserVersion(ctx, srcCopy)
	if err != nil {
		cleanup()
		return nil, nil, fmt.Errorf("read home database version: %w", err)
	}
	if version == 4 {
		cleanup()
		if requireV3 {
			return nil, nil, errors.New("home database is already converted (user_version=4)")
		}
		return nil, nil, nil
	}
	if version != 3 {
		cleanup()
		return nil, nil, fmt.Errorf("unsupported home schema user_version=%d (expected 3)", version)
	}
	dstPath := filepath.Join(workDir, "v4.sqlite3")
	plan, err := convertDatabase(ctx, srcCopy, dstPath, nil)
	if err != nil {
		cleanup()
		return nil, nil, fmt.Errorf("convert home database: %w", err)
	}
	return &stagedDB{targetPath: homeDB, dstPath: dstPath, plan: plan}, cleanup, nil
}

func readSQLiteUserVersion(ctx context.Context, path string) (int, error) {
	db, err := sql.Open("sqlite", sqliteDSN(path, "busy_timeout(5000)"))
	if err != nil {
		return 0, err
	}
	defer db.Close()
	var version int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return 0, err
	}
	return version, nil
}

func copySQLiteFiles(srcDB, dstDB string) error {
	for _, suffix := range []string{"", "-wal", "-shm"} {
		data, err := os.ReadFile(srcDB + suffix)
		if errors.Is(err, os.ErrNotExist) && suffix != "" {
			continue
		}
		if err != nil {
			return fmt.Errorf("copy database%s: %w", suffix, err)
		}
		if err := os.WriteFile(dstDB+suffix, data, 0600); err != nil {
			return fmt.Errorf("write temp database%s: %w", suffix, err)
		}
	}
	return nil
}

// replaceOne atomically replaces targetDB with newDB and stashes targetDB plus
// any v3 WAL/SHM sidecars under .v3bak until commit or rollback.
func (tx *dbTransaction) replaceOne(newDB, targetDB string) error {
	if tx.hook != nil {
		if err := tx.hook(newDB, targetDB); err != nil {
			return err
		}
	}
	b := dbBackup{target: targetDB, newDB: newDB}
	for _, path := range []string{targetDB, targetDB + "-wal", targetDB + "-shm"} {
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return errors.Join(fmt.Errorf("stat %s: %w", filepath.Base(path), err), restoreDBBackup(b))
		}
		if err := fileio.Rename(path, path+".v3bak"); err != nil {
			return errors.Join(fmt.Errorf("backup %s: %w", filepath.Base(path), err), restoreDBBackup(b))
		}
		b.moved = append(b.moved, path)
	}
	if err := fileio.Rename(newDB, targetDB); err != nil {
		return errors.Join(fmt.Errorf("replace database %s: %w", filepath.Base(targetDB), err), restoreDBBackup(b))
	}
	b.placed = true
	tx.backups = append(tx.backups, b)
	return nil
}

func (tx *dbTransaction) rollback() error {
	var err error
	for i := len(tx.backups) - 1; i >= 0; i-- {
		err = errors.Join(err, restoreDBBackup(tx.backups[i]))
	}
	tx.backups = nil
	return err
}

func (tx *dbTransaction) commit() {
	for _, b := range tx.backups {
		for _, path := range b.moved {
			_ = os.Remove(path + ".v3bak")
		}
	}
	tx.backups = nil
}

func restoreDBBackup(b dbBackup) error {
	var err error
	if b.placed {
		if moveErr := fileio.Rename(b.target, b.newDB); moveErr != nil {
			err = errors.Join(err, moveErr)
		}
	}
	for i := len(b.moved) - 1; i >= 0; i-- {
		path := b.moved[i]
		err = errors.Join(err, fileio.Rename(path+".v3bak", path))
	}
	return err
}

func sameFilePath(a, b string) bool {
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	if errA == nil && errB == nil {
		return os.SameFile(ia, ib)
	}
	pa, errA := gitops.PhysicalPath(a)
	if errA != nil {
		pa = filepath.Clean(a)
	}
	pb, errB := gitops.PhysicalPath(b)
	if errB != nil {
		pb = filepath.Clean(b)
	}
	return pa == pb
}
