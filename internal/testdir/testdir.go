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

// New is used by package tests two levels below the repository root.
func New(t *testing.T) string {
	t.Helper()
	root, err := baseDir()
	if err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp(root, "test-")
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

// Home isolates both the application's home and the account profile.
func Home(t *testing.T) string {
	t.Helper()
	home := New(t)
	profile := New(t)
	t.Setenv("USERPROFILE", profile)
	t.Setenv("HOME", profile)
	t.Setenv("THEORA_HOME", home)
	return home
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
