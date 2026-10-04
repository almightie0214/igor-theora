package nativeprocess

import (
	"fmt"
	"golang.org/x/sys/windows"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRapidDescendantHelper(t *testing.T) {
	if os.Getenv("THEORA_CHILD_HELPER") != "rapid" {
		return
	}
	root := os.Getenv("THEORA_CHILD_DIR")
	for i := 0; i < 50; i++ {
		dir := filepath.Join(root, fmt.Sprint(i))
		if err := os.Mkdir(dir, 0700); err != nil {
			return
		}
		child := exec.Command(os.Args[0], "-test.run=^TestChildHelper$")
		child.Env = helperEnv("grandchild", dir)
		if err := child.Start(); err != nil {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	for {
		time.Sleep(time.Second)
	}
}

func TestCloseDuringDescendantSpawnsStopsWriters(t *testing.T) {
	dir := t.TempDir()
	host, err := OpenHost(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = host.Close(); hostMu.Lock(); currentHost = nil; hostMu.Unlock() }()
	command := Command(os.Args[0], "-test.run=^TestRapidDescendantHelper$")
	command.Env = helperEnv("rapid", dir)
	if err = command.Start(); err != nil {
		t.Fatal(err)
	}
	first := awaitPID(t, filepath.Join(dir, "0"), "grandchild")
	second := awaitPID(t, filepath.Join(dir, "1"), "grandchild")
	if err = host.Close(); err != nil {
		t.Fatal(err)
	}
	for _, handle := range []windows.Handle{first, second} {
		state, e := windows.WaitForSingleObject(handle, 0)
		if e != nil || state != windows.WAIT_OBJECT_0 {
			t.Fatal("observed descendant not joined", state, e)
		}
	}
	before := writerSnapshot(t, dir)
	time.Sleep(50 * time.Millisecond)
	after := writerSnapshot(t, dir)
	if before != after {
		t.Fatal("files changed after host close")
	}
	_ = command.Wait()
	if err = Command("cmd.exe", "/c", "exit 0").Run(); err != nil {
		t.Fatal("standalone launch after host close", err)
	}
	next, err := OpenHost(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = next.Close(); err != nil {
		t.Fatal(err)
	}
}

func writerSnapshot(t *testing.T, dir string) string {
	t.Helper()
	var result strings.Builder
	err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		result.WriteString(path)
		if !entry.IsDir() {
			info, e := entry.Info()
			if e != nil {
				return e
			}
			fmt.Fprint(&result, info.Size())
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return result.String()
}
