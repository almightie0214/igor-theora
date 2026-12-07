package testdir

import (
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/almightie0214/igor-theora/core/fileio"
	"golang.org/x/sys/windows"
)

var baseDir = sync.OnceValues(func() (string, error) {
	root, err := repoBase()
	if err != nil {
		return "", err
	}
	probe, err := os.MkdirTemp(root, "probe-")
	if err != nil {
		return "", err
	}
	err = fileio.CreateDirectory(filepath.Join(probe, "p"), "")
	if cleanupErr := fileio.RemoveAll(probe); cleanupErr != nil {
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
