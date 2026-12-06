// Package testdir supplies temporary directories on the project's drive.
package testdir

import (
	"os"
	"path/filepath"
	"testing"
)

// New is used by package tests two levels below the repository root.
func New(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", ".theora"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp(root, "test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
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
