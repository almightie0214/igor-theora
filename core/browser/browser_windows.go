package browser

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

const connectionRefused = windows.WSAECONNREFUSED

// Find gives the program of the browser that this computer has, empty for none.
func Find() string {
	for _, name := range []string{`Microsoft\Edge\Application\msedge.exe`, `Google\Chrome\Application\chrome.exe`, `Chromium\Application\chrome.exe`} {
		for _, folder := range []string{"ProgramFiles(x86)", "ProgramFiles", "LocalAppData"} {
			root := os.Getenv(folder)
			if info, err := os.Stat(filepath.Join(root, name)); root != "" && err == nil && info.Mode().IsRegular() {
				return filepath.Join(root, name)
			}
		}
	}
	return ""
}

// lead has a program about to start take what it is told from read and answer on write. What it returns takes back that
// programs inherit the two, for after the start.
func lead(cmd *exec.Cmd, read, write *os.File) (func(), error) {
	// A compatibility layer applied to the console can make Edge exit before
	// answering on the pipes. Leave the console and its other children alone.
	cmd.Env = slices.DeleteFunc(cmd.Environ(), func(entry string) bool {
		key, _, _ := strings.Cut(entry, "=")
		return strings.EqualFold(key, "__COMPAT_LAYER")
	})
	var given [2]windows.Handle
	free := func() {
		for _, h := range given {
			if h != 0 {
				windows.CloseHandle(h)
			}
		}
	}
	for i, f := range []*os.File{read, write} {
		if err := windows.DuplicateHandle(windows.CurrentProcess(), windows.Handle(f.Fd()), windows.CurrentProcess(), &given[i], 0, true, windows.DUPLICATE_SAME_ACCESS); err != nil {
			free()
			return nil, err
		}
	}
	cmd.Args = append(cmd.Args, fmt.Sprintf("--remote-debugging-io-pipes=%d,%d", given[0], given[1]))
	cmd.SysProcAttr = &syscall.SysProcAttr{AdditionalInheritedHandles: []syscall.Handle{syscall.Handle(given[0]), syscall.Handle(given[1])}}
	return free, nil
}

// held fails while a browser has a profile. Here the files that it has open keep the folder by themselves.
func held(string) error { return nil }
