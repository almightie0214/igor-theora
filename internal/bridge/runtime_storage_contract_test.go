package bridge

import (
	"context"
	"crypto/sha256"
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestRuntimeInitializesAndReopensOnlyPairedCurrentOwnerStores(t *testing.T) {
	dir := t.TempDir()
	config := resolvedTestConfig(t, dir)
	runtime, err := openRuntime(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	if err = runtime.Close(); err != nil {
		t.Fatal(err)
	}
	runtime, err = openRuntime(t.Context(), config)
	if err != nil {
		t.Fatal("exact-current pair did not reopen", err)
	}
	if err = runtime.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRuntimeRejectsStudioOnlyStoreWithoutMutation(t *testing.T) {
	dir := t.TempDir()
	databasePath := filepath.Join(dir, "bridge.sqlite3")
	db, err := openDatabase(context.Background(), databasePath)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err = studio.InitializeStorage(t.Context(), tx); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	before := fileDigest(t, databasePath)
	if runtime, err := openRuntime(t.Context(), resolvedTestConfig(t, dir)); err == nil {
		runtime.Close()
		t.Fatal("partial Studio-only store opened")
	}
	if after := fileDigest(t, databasePath); after != before {
		t.Fatal("failed startup mutated the owner database")
	}
}

func TestRuntimeRejectsPartialOwnerPairWithoutMutation(t *testing.T) {
	dir := t.TempDir()
	databasePath := filepath.Join(dir, "bridge.sqlite3")
	db, err := openDatabase(context.Background(), databasePath)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err = flow.InitializeStorage(t.Context(), tx); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	before := fileDigest(t, databasePath)
	if runtime, err := openRuntime(t.Context(), resolvedTestConfig(t, dir)); err == nil {
		runtime.Close()
		t.Fatal("partial Flow-only store opened")
	}
	if after := fileDigest(t, databasePath); after != before {
		t.Fatal("failed startup mutated the owner database")
	}
}

func fileDigest(t *testing.T, path string) [32]byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return sha256.Sum256(raw)
}
