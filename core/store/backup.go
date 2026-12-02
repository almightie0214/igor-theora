package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
)

// Backup snapshots committed data, including WAL contents, without upgrading it.
// Existing output files and source sidecar paths are rejected.
func Backup(dbPath, outPath string) (path string, err error) {
	db, err := openSnapshotSource(dbPath, "ro")
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	var version int
	if err = db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return "", err
	}
	if outPath == "" {
		outPath = defaultBackupPath(dbPath, version)
	}
	path, err = filepath.Abs(outPath)
	if err != nil {
		return "", err
	}
	if err = validateBackupDestination(dbPath, path); err != nil {
		return "", err
	}
	return path, backupDB(context.Background(), db, path)
}

func validateBackupDestination(source, destination string) error {
	source, err := filepath.EvalSymlinks(source)
	if err != nil {
		return err
	}
	source, err = filepath.Abs(source)
	if err != nil {
		return err
	}
	directory, err := filepath.EvalSymlinks(filepath.Dir(destination))
	if err != nil {
		return err
	}
	target := filepath.Join(directory, filepath.Base(destination))
	if runtime.GOOS == "windows" {
		source, target = strings.ToLower(source), strings.ToLower(target)
	}
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if target == source+suffix {
			return fmt.Errorf("backup output is a SQLite sidecar of the source database: %s", destination)
		}
	}
	return nil
}

func defaultBackupPath(path string, version int) string {
	return fmt.Sprintf("%s.bak-v%d-%s", path, version, time.Now().UTC().Format("20060102T150405.000000000Z"))
}

func backupDB(ctx context.Context, db *sql.DB, path string) error {
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		if err == nil {
			return fmt.Errorf("backup output already exists: %s", path)
		}
		return err
	}
	temp, err := emptySnapshotFile(path)
	if err != nil {
		return err
	}
	defer os.Remove(temp)
	if _, err := db.ExecContext(ctx, "VACUUM INTO ?", temp); err != nil {
		return fmt.Errorf("snapshot database: %w", err)
	}
	if _, err := inspectBackup(ctx, temp); err != nil {
		return err
	}
	if err := syncSnapshot(temp); err != nil {
		return err
	}
	return fileio.Replace(temp, path, false)
}

func emptySnapshotFile(path string) (string, error) {
	f, err := os.CreateTemp(filepath.Dir(path), ".theora-db-*")
	if err != nil {
		return "", err
	}
	err = errors.Join(f.Chmod(0600), f.Close())
	if err != nil {
		return "", errors.Join(err, os.Remove(f.Name()))
	}
	return f.Name(), nil
}

func syncSnapshot(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

// This deliberately does not use Open or OpenReadOnly: backups may have any schema version.
func openSnapshotSource(path, mode string) (*sql.DB, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return nil, fmt.Errorf("not a non-empty database file: %s", abs)
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(abs), OmitHost: true}
	u.RawQuery = url.Values{"mode": {mode}, "_pragma": {"busy_timeout(5000)"}}.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	return db, nil
}

func inspectBackup(ctx context.Context, path string) (version int, err error) {
	db, err := openSnapshotSource(path, "ro")
	if err != nil {
		return 0, err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	if err = quickCheck(ctx, db); err != nil {
		return 0, fmt.Errorf("invalid backup %q: %w", path, err)
	}
	err = db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version)
	return version, err
}

// RestoreReport identifies the restored schema and the previous database's safety snapshot.
type RestoreReport struct {
	Version    int
	BackupPath string
	Restored   bool
}

// Restore requires all database users (engine and console included) to be stopped.
// The backup is validated and staged before the existing database is touched.
func Restore(dbPath, backupPath string) (report RestoreReport, err error) {
	ctx := context.Background()
	if report.Version, err = inspectBackup(ctx, backupPath); err != nil {
		return report, err
	}
	abs, err := filepath.Abs(dbPath)
	if err != nil {
		return report, err
	}
	if err = distinctRestorePaths(abs, backupPath); err != nil {
		return report, err
	}
	if err = os.MkdirAll(filepath.Dir(abs), 0700); err != nil {
		return report, err
	}
	staged, err := emptySnapshotFile(abs)
	if err != nil {
		return report, err
	}
	defer os.Remove(staged)
	if err = os.Remove(staged); err != nil {
		return report, err
	}
	if _, err = Backup(backupPath, staged); err != nil {
		return report, err
	}
	if report.Version, err = inspectBackup(ctx, staged); err != nil {
		return report, err
	}
	report.BackupPath, err = prepareRestore(ctx, abs)
	if err != nil {
		return report, err
	}
	defer func() {
		if err != nil {
			err = fmt.Errorf("restore failed (safety backup: %s): %w", report.BackupPath, err)
		}
	}()
	for _, suffix := range []string{"-wal", "-shm"} {
		if err = os.Remove(abs + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			return report, err
		}
	}
	if err = fileio.Replace(staged, abs, true); err != nil {
		return report, err
	}
	report.Restored = true
	return report, nil
}

func distinctRestorePaths(dbPath, backupPath string) error {
	destination, err := os.Stat(dbPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	source, err := os.Stat(backupPath)
	if err != nil {
		return err
	}
	if os.SameFile(destination, source) {
		return errors.New("restore source and destination are the same file")
	}
	return nil
}

func prepareRestore(ctx context.Context, path string) (backup string, err error) {
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	db, err := openSnapshotSource(path, "rw")
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	var version int
	if err = db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return "", err
	}
	backup = defaultBackupPath(path, version)
	if err = backupDB(ctx, db, backup); err != nil {
		return backup, err
	}
	// Preserve the original main file even if replacement fails after sidecar removal.
	var busy, log, checkpointed int
	err = db.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &log, &checkpointed)
	if err == nil && busy != 0 {
		err = errors.New("database is busy; stop all engine and console processes before restore")
	}
	return backup, err
}
