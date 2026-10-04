package nativeprocess

import (
	"golang.org/x/sys/windows"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestSuspendedParentHelper(t *testing.T) {
	if os.Getenv("THEORA_CHILD_HELPER") != "suspended-parent" {
		return
	}
	dir := os.Getenv("THEORA_CHILD_DIR")
	if _, err := OpenHost(dir); err != nil {
		panic(err)
	}
	child := Command(os.Args[0], "-test.run=^TestChildHelper$")
	child.Env = helperEnv("grandchild", dir)
	files, err := child.stdio()
	if err != nil {
		panic(err)
	}
	job, err := newJob()
	if err != nil {
		panic(err)
	}
	pi, err := child.create(job, files)
	if err != nil {
		panic(err)
	}
	defer windows.CloseHandle(pi.Process)
	defer windows.CloseHandle(pi.Thread)
	_ = os.WriteFile(filepath.Join(dir, "suspended.pid"), []byte(strconv.Itoa(int(pi.ProcessId))), 0600)
	for {
		time.Sleep(time.Second)
	}
}

func TestParentDeathBeforeResumeLeavesNoWriter(t *testing.T) {
	dir := t.TempDir()
	parent := exec.Command(os.Args[0], "-test.run=^TestSuspendedParentHelper$")
	parent.Env = helperEnv("suspended-parent", dir)
	if err := parent.Start(); err != nil {
		t.Fatal(err)
	}
	defer parent.Process.Kill()
	child := awaitPID(t, dir, "suspended")
	if err := parent.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = parent.Wait()
	assertExited(t, child)
	if _, err := os.Stat(filepath.Join(dir, "grandchild.pid")); !os.IsNotExist(err) {
		t.Fatal("suspended child ran", err)
	}
}
