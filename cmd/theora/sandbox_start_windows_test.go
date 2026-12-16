package main_test

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/internal/testdir"
	"golang.org/x/sys/windows"
)

// Node opens the local pipe before loading the runtime. No global package,
// sandbox account or runtime file is changed to hold startup at the barrier.
func blockStartup(t *testing.T) (string, func() (*os.File, error)) {
	t.Helper()
	path := `\\.\pipe\theora-start-` + rand.Text()
	h, err := windows.CreateNamedPipe(windows.StringToUTF16Ptr(path),
		windows.PIPE_ACCESS_OUTBOUND|windows.FILE_FLAG_FIRST_PIPE_INSTANCE,
		windows.PIPE_REJECT_REMOTE_CLIENTS, 1, 4096, 4096, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	pipe := os.NewFile(uintptr(h), path)
	t.Cleanup(func() { pipe.Close() })
	preload := filepath.Join(testdir.New(t), "wait.cjs")
	testdir.Write(t, preload, fmt.Sprintf(`const fs = require('node:fs')
const fd = fs.openSync(%q, 'r')
const buffer = Buffer.alloc(128)
while (fs.readSync(fd, buffer, 0, buffer.length, null)) {}
fs.closeSync(fd)
`, path))
	env := "NODE_OPTIONS=" + `--require="` + filepath.ToSlash(preload) + `"`
	return env, func() (*os.File, error) {
		err := windows.ConnectNamedPipe(h, nil)
		if errors.Is(err, windows.ERROR_PIPE_CONNECTED) {
			err = nil
		}
		return pipe, err
	}
}
