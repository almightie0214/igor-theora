package bridge

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const testSpawnID = "0123456789abcdef0123456789abcdef"

func TestOpenPreparesSQLiteAndHoldsExclusiveLease(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "nested", "bridge-data")
	config := resolvedTestConfig(t, dataDir)

	bridgeRuntime, err := openRuntime(context.Background(), config)
	if err != nil {
		t.Fatalf("openRuntime() error = %v", err)
	}
	t.Cleanup(func() {
		if err := bridgeRuntime.Close(); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	})

	assertInitializedDatabase(t, bridgeRuntime, dataDir)

	secondResult := make(chan error, 1)
	go func() {
		secondRuntime, err := openRuntime(context.Background(), config)
		if secondRuntime != nil {
			_ = secondRuntime.Close()
		}
		secondResult <- err
	}()
	select {
	case err = <-secondResult:
		if !errors.Is(err, errDataDirectoryInUse) {
			t.Fatalf("second openRuntime() error = %v, want errDataDirectoryInUse", err)
		}
	case <-time.After(time.Second):
		_ = bridgeRuntime.Close()
		err = <-secondResult
		t.Fatalf("second openRuntime() blocked instead of failing closed: %v", err)
	}

	if err := bridgeRuntime.Close(); err != nil {
		t.Fatalf("first Close() error = %v", err)
	}
	reopened, err := openRuntime(context.Background(), config)
	if err != nil {
		t.Fatalf("openRuntime() after release error = %v", err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatalf("reopened Close() error = %v", err)
	}
}

func assertInitializedDatabase(t *testing.T, bridgeRuntime *bridgeRuntime, dataDir string) {
	t.Helper()
	info, err := os.Stat(dataDir)
	if err != nil {
		t.Fatalf("stat data directory: %v", err)
	}
	if !info.IsDir() {
		t.Fatalf("data path mode = %v, want directory", info.Mode())
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("data directory permissions = %o, want no group/world access", info.Mode().Perm())
	}
	if _, err := os.Stat(filepath.Join(dataDir, "bridge.sqlite3")); err != nil {
		t.Fatalf("stat SQLite database: %v", err)
	}
	var userVersion int
	if err := bridgeRuntime.database.QueryRowContext(context.Background(), "PRAGMA user_version").Scan(&userVersion); err != nil {
		t.Fatalf("query user_version: %v", err)
	}
	var tables int
	if err := bridgeRuntime.database.QueryRowContext(context.Background(), "SELECT count(*) FROM sqlite_schema WHERE type = 'table' AND name NOT LIKE 'sqlite_%'").Scan(&tables); err != nil {
		t.Fatalf("query schema: %v", err)
	}
	if tables == 0 {
		t.Fatal("Flow initialization did not create its schema")
	}
}

func TestOpenWritesBoundedLeaseMetadataWithoutDeletingLockFile(t *testing.T) {
	config := resolvedTestConfig(t, t.TempDir())
	lockPath := filepath.Join(config.DataDir, "bridge.lock")
	if err := os.WriteFile(lockPath, []byte("stale diagnostic, not ownership\n"), 0o600); err != nil {
		t.Fatalf("seed stale lock file: %v", err)
	}
	bridgeRuntime, err := openRuntime(context.Background(), config)
	if err != nil {
		t.Fatalf("openRuntime() error = %v", err)
	}
	if err := bridgeRuntime.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	metadata, err := os.ReadFile(lockPath)
	if err != nil {
		t.Fatalf("read lease metadata: %v", err)
	}
	if len(metadata) > leaseMetadataLimit {
		t.Fatalf("lease metadata length = %d, want at most %d", len(metadata), leaseMetadataLimit)
	}
	if !strings.Contains(string(metadata), config.SpawnID) {
		t.Fatalf("lease metadata does not contain spawn identity: %q", metadata)
	}
}

func TestSQLiteDSNEscapesPathSyntax(t *testing.T) {
	dsn := sqliteDSN(filepath.Join("root", "literal?query#fragment", "bridge.sqlite3"))
	if strings.Contains(dsn, "?query") || strings.Contains(dsn, "#fragment") {
		t.Fatalf("sqliteDSN() = %q, path syntax was not escaped", dsn)
	}
	if !strings.Contains(dsn, "%3F") || !strings.Contains(dsn, "%23") {
		t.Fatalf("sqliteDSN() = %q, want escaped query and fragment delimiters", dsn)
	}
}

func TestOpenTreatsDatabasePathCharactersLiterally(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "literal#fragment")
	config := resolvedTestConfig(t, dataDir)
	bridgeRuntime, err := openRuntime(context.Background(), config)
	if err != nil {
		t.Fatalf("openRuntime() error = %v", err)
	}
	if err := bridgeRuntime.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "bridge.sqlite3")); err != nil {
		t.Fatalf("stat literal SQLite path: %v", err)
	}
}

func TestOpenReleasesLeaseAfterSQLiteProbeFailure(t *testing.T) {
	dataDir := t.TempDir()
	databasePath := filepath.Join(dataDir, "bridge.sqlite3")
	if err := os.Mkdir(databasePath, 0o700); err != nil {
		t.Fatalf("create invalid database path: %v", err)
	}
	config := resolvedTestConfig(t, dataDir)

	if _, err := openRuntime(context.Background(), config); err == nil {
		t.Fatal("openRuntime() succeeded with a directory at the database path")
	}
	if err := os.Remove(databasePath); err != nil {
		t.Fatalf("remove invalid database path: %v", err)
	}

	bridgeRuntime, err := openRuntime(context.Background(), config)
	if err != nil {
		t.Fatalf("openRuntime() after failed partial initialization = %v", err)
	}
	if err := bridgeRuntime.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
}

func TestOpenHonorsCanceledInitialization(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "canceled")
	config := resolvedTestConfig(t, dataDir)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := openRuntime(ctx, config)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("openRuntime() error = %v, want context.Canceled", err)
	}
	if _, statErr := os.Stat(filepath.Join(dataDir, "bridge.sqlite3")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("SQLite database exists after canceled initialization: %v", statErr)
	}
}

func TestRuntimeCloseIsIdempotentAndClosesDatabase(t *testing.T) {
	config := resolvedTestConfig(t, t.TempDir())
	bridgeRuntime, err := openRuntime(context.Background(), config)
	if err != nil {
		t.Fatalf("openRuntime() error = %v", err)
	}
	if err := bridgeRuntime.Close(); err != nil {
		t.Fatalf("first Close() error = %v", err)
	}
	if err := bridgeRuntime.Close(); err != nil {
		t.Fatalf("second Close() error = %v", err)
	}
	if err := bridgeRuntime.database.PingContext(context.Background()); err == nil {
		t.Fatal("database remains usable after Close()")
	}
}

func resolvedTestConfig(t *testing.T, dataDir string) Config {
	t.Helper()
	config, err := ResolveConfig(dataDir, testSpawnID)
	if err != nil {
		t.Fatalf("ResolveConfig() error = %v", err)
	}
	return config
}
