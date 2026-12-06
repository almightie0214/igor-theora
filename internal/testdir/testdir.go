// Package testdir supplies temporary directories that support protected DACLs.
package testdir

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/fileio"
	"golang.org/x/sys/windows"
)

var baseDir = sync.OnceValues(func() (string, error) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".theora"))
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	probe, err := os.MkdirTemp(root, "probe-")
	if err != nil {
		return "", err
	}
	err = fileio.CreateDirectory(filepath.Join(probe, "p"), "")
	if cleanupErr := os.RemoveAll(probe); cleanupErr != nil {
		return "", errors.Join(err, cleanupErr)
	}
	if !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return root, err
	}

	// An srt kept root denies protected DACLs, and the worker redirects TEMP.
	profile, err := windows.GetCurrentProcessToken().GetUserProfileDirectory()
	if err != nil {
		return "", err
	}
	root = filepath.Join(profile, "AppData", "Local", "Temp", "theora-test")
	return root, os.MkdirAll(root, 0700)
})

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
