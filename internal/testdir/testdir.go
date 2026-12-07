// Package testdir supplies temporary directories for isolated test homes.
package testdir

import (
	"github.com/almightie0214/igor-theora/core/fileio"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func repoBase() (string, error) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".theora"))
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	return root, nil
}

// Temp makes a test folder that outlives a single test, such as one TestMain fills.
// The caller removes it.
func Temp() (string, error) {
	root, err := baseDir()
	if err != nil {
		return "", err
	}
	return os.MkdirTemp(root, "test-")
}

// New is used by package tests two levels below the repository root.
func New(t *testing.T) string {
	t.Helper()
	dir, err := Temp()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := fileio.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	return dir
}

// Home makes an empty application home and user profile for one test. The test hands
// them to the code it runs; the process environment stays as it is, so tests can run in parallel.
func Home(t *testing.T) (home, profile string) {
	t.Helper()
	return New(t), New(t)
}

// Worker builds cmd/theora-worker to exe for package tests two levels below the repository root.
func Worker(t *testing.T, exe string) {
	t.Helper()
	build := exec.CommandContext(t.Context(), "go", "build", "-o", exe, "./cmd/theora-worker")
	build.Dir = filepath.Join("..", "..")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build worker: %v: %s", err, out)
	}
}
