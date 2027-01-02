package main_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func linkBrowser(dir string) ([]string, error) {
	program := filepath.Join(dir, `Microsoft\Edge\Application\msedge.exe`)
	if err := os.MkdirAll(filepath.Dir(program), 0o700); err != nil {
		return nil, err
	}
	return []string{"ProgramFiles(x86)=" + dir}, os.Link(binaryPath("model-theora"), program)
}

func pause(seconds int64) { time.Sleep(time.Duration(seconds) * time.Second) }

func loadPart(path string) error {
	_, err := os.ReadFile(path)
	return err
}

func becomeBrowser(path string) error {
	cmd := exec.Command(path, os.Args[1:]...)
	cmd.Stderr = os.Stderr
	pipes := make([]syscall.Handle, 2)
	for _, arg := range os.Args {
		if given, ok := strings.CutPrefix(arg, "--remote-debugging-io-pipes="); ok {
			if _, err := fmt.Sscanf(given, "%d,%d", &pipes[0], &pipes[1]); err != nil {
				return err
			}
		}
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{AdditionalInheritedHandles: pipes}
	if err := cmd.Start(); err != nil {
		return err
	}
	for _, pipe := range pipes { // The end of the browser shows as their end.
		syscall.CloseHandle(pipe)
	}
	return cmd.Wait()
}
