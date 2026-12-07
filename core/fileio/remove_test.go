package fileio_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Go leaves its module cache read-only; Theora deletes such caches after each run.
func TestRemoveAllReadOnlyTree(t *testing.T) {
	dir := filepath.Join(testdir.New(t), "cache")
	inner := filepath.Join(dir, "mod", "pkg@v1")
	if err := os.MkdirAll(inner, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(inner, "go.mod"), []byte("module x\n"), 0o444); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{inner, filepath.Dir(inner)} {
		if err := os.Chmod(d, 0o555); err != nil {
			t.Fatal(err)
		}
	}
	if err := fileio.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("still there: %v", err)
	}
}
