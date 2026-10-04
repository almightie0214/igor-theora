package nativeprocess

import (
	"context"
	"fmt"
	"golang.org/x/sys/windows"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestChildHelper(t *testing.T) {
	mode := os.Getenv("THEORA_CHILD_HELPER")
	if mode == "" {
		return
	}
	dir := os.Getenv("THEORA_CHILD_DIR")
	_ = os.WriteFile(filepath.Join(dir, mode+".pid"), []byte(strconv.Itoa(os.Getpid())), 0600)
	switch mode {
	case "parent":
		if _, err := OpenHost(dir); err != nil {
			panic(err)
		}
		child := Command(os.Args[0], "-test.run=^TestChildHelper$")
		child.Env = helperEnv("child", dir)
		if err := child.Run(); err != nil {
			panic(err)
		}
	case "child", "exit":
		child := exec.Command(os.Args[0], "-test.run=^TestChildHelper$")
		child.Env = helperEnv("grandchild", dir)
		if err := child.Start(); err != nil {
			panic(err)
		}
		for {
			if _, err := os.Stat(filepath.Join(dir, "grandchild.pid")); err == nil {
				break
			}
			time.Sleep(time.Millisecond)
		}
		if mode == "exit" {
			return
		}
		fallthrough
	case "grandchild":
		for {
			f, err := os.OpenFile(filepath.Join(dir, mode+".writes"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
			if err != nil {
				panic(err)
			}
			_, _ = f.WriteString("x")
			_ = f.Close()
			time.Sleep(5 * time.Millisecond)
		}
	}
}
func helperEnv(mode, dir string) []string {
	return append(os.Environ(), "THEORA_CHILD_HELPER="+mode, "THEORA_CHILD_DIR="+dir)
}
func awaitPID(t *testing.T, dir, name string) windows.Handle {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		raw, err := os.ReadFile(filepath.Join(dir, name+".pid"))
		if err != nil {
			time.Sleep(10 * time.Millisecond)
			continue
		}
		pid, _ := strconv.Atoi(string(raw))
		if pid > 0 {
			h, e := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_TERMINATE, false, uint32(pid))
			if e == nil {
				t.Cleanup(func() { _ = windows.TerminateProcess(h, 1); _ = windows.CloseHandle(h) })
				return h
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("helper did not start", name)
	return 0
}
func assertExited(t *testing.T, h windows.Handle) {
	t.Helper()
	status, err := windows.WaitForSingleObject(h, 15000)
	if err != nil || status != windows.WAIT_OBJECT_0 {
		t.Fatalf("helper survived: %d %v", status, err)
	}
}
func TestParentDeathTerminatesChildAndGrandchild(t *testing.T) {
	dir := t.TempDir()
	parent := exec.Command(os.Args[0], "-test.run=^TestChildHelper$")
	parent.Env = helperEnv("parent", dir)
	if err := parent.Start(); err != nil {
		t.Fatal(err)
	}
	defer parent.Process.Kill()
	child := awaitPID(t, dir, "child")
	grandchild := awaitPID(t, dir, "grandchild")
	if err := parent.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = parent.Wait()
	assertExited(t, child)
	assertExited(t, grandchild)
	before, _ := os.ReadFile(filepath.Join(dir, "grandchild.writes"))
	time.Sleep(50 * time.Millisecond)
	after, _ := os.ReadFile(filepath.Join(dir, "grandchild.writes"))
	if string(before) != string(after) {
		t.Fatal("writer survived parent death")
	}
	// Reopening the same host drains an existing group before admitting work.
	host, err := OpenHost(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = host.Close(); err != nil {
		t.Fatal(err)
	}
	hostMu.Lock()
	currentHost = nil
	hostMu.Unlock()
}
func TestWaitDrainsDescendantsAfterDirectExit(t *testing.T) {
	dir := t.TempDir()
	child := Command(os.Args[0], "-test.run=^TestChildHelper$")
	child.Env = helperEnv("exit", dir)
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	grandchild := awaitPID(t, dir, "grandchild")
	if err := child.Wait(); err != nil {
		t.Fatal(err)
	}
	assertExited(t, grandchild)
}
func TestStreamingAndCancellation(t *testing.T) {
	command := Command("cmd.exe", "/d", "/c", "more")
	command.Stdin = strings.NewReader("streamed-input\r\n")
	output, err := command.Output()
	if err != nil || !strings.Contains(string(output), "streamed-input") {
		t.Fatalf("stdio: %q %v", output, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	command = CommandContext(ctx, os.Args[0], "-test.run=^TestChildHelper$")
	dir := t.TempDir()
	command.Env = helperEnv("child", dir)
	if err = command.Start(); err != nil {
		t.Fatal(err)
	}
	grandchild := awaitPID(t, dir, "grandchild")
	cancel()
	if err = command.Wait(); err == nil {
		t.Fatal("cancelled process succeeded")
	}
	assertExited(t, grandchild)
}
func TestLaunchFailureAndExitCode(t *testing.T) {
	if err := Command(filepath.Join(t.TempDir(), "missing.exe")).Run(); err == nil {
		t.Fatal("missing executable accepted")
	}
	err := Command("cmd.exe", "/d", "/c", "exit 7").Run()
	if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 7 {
		t.Fatal(fmt.Sprint(err))
	}
}
