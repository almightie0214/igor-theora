package browser

import (
	"os"
	"os/exec"
	"syscall"
)

const connectionRefused = syscall.ECONNREFUSED

// Find gives the program of the browser that this computer has, empty for none.
func Find() string {
	for _, name := range []string{"microsoft-edge", "google-chrome", "chromium", "chromium-browser"} {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	return ""
}

// lead has a program about to start take what it is told from read and answer on write.
func lead(cmd *exec.Cmd, read, write *os.File) (func(), error) {
	cmd.ExtraFiles = []*os.File{read, write} // It knows them as 3 and 4.
	return func() {}, nil
}
