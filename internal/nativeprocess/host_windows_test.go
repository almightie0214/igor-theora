package nativeprocess

import (
	"errors"
	"golang.org/x/sys/windows"
	"io"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"unsafe"
)

func TestHostCloseWaitsForProcessSignal(t *testing.T) {
	host, err := OpenHost(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = host.Close(); hostMu.Lock(); currentHost = nil; hostMu.Unlock() }()
	command := Command("cmd.exe", "/d", "/c", "ping -n 20 127.0.0.1 >nul")
	if err = command.Start(); err != nil {
		t.Fatal(err)
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(command.Process.Pid))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	var member uint32
	if result, _, callErr := windows.NewLazySystemDLL("kernel32.dll").NewProc("IsProcessInJob").Call(uintptr(h), uintptr(host.job), uintptr(unsafe.Pointer(&member))); result == 0 || member == 0 {
		t.Fatal("missing host membership", member, callErr)
	}
	var info jobAccounting
	err = windows.QueryInformationJobObject(host.job, windows.JobObjectBasicAccountingInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil)
	t.Log("before", info, err)

	if err = host.Close(); err != nil {
		t.Fatal(err)
	}
	name, _ := windows.UTF16PtrFromString(host.name)
	opened, _, openErr := windows.NewLazySystemDLL("kernel32.dll").NewProc("OpenJobObjectW").Call(4, 0, uintptr(unsafe.Pointer(name)))
	t.Log("job after closed host before child Wait", opened, openErr)
	if opened != 0 {
		_ = windows.CloseHandle(windows.Handle(opened))
	}
	status, err := windows.WaitForSingleObject(h, 0)
	_ = command.Wait()
	if err != nil || status != windows.WAIT_OBJECT_0 {
		t.Fatal("close returned before process signal", status, err)
	}
}

func TestInheritedSessionHelper(t *testing.T) {
	raw := os.Getenv("THEORA_HANDLE_TEST")
	if raw == "" {
		return
	}
	h, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		panic(err)
	}
	input := os.NewFile(uintptr(h), "session-fixture")
	data, err := io.ReadAll(input)
	if err != nil {
		panic(err)
	}
	_, _ = os.Stdout.Write(data)
	os.Exit(0)
}
func TestInheritedSessionAndNestedJob(t *testing.T) {
	host, err := OpenHost(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = host.Close(); hostMu.Lock(); currentHost = nil; hostMu.Unlock() }()
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer read.Close()
	var before uint32
	if err = getHandleFlags(windows.Handle(read.Fd()), &before); err != nil {
		t.Fatal(err)
	}
	command := Command(os.Args[0], "-test.run=^TestInheritedSessionHelper$")
	command.Env = append(os.Environ(), "THEORA_HANDLE_TEST="+strconv.FormatUint(uint64(read.Fd()), 10))
	command.SysProcAttr = &syscall.SysProcAttr{AdditionalInheritedHandles: []syscall.Handle{syscall.Handle(read.Fd())}}
	go func() { _, _ = write.WriteString("isolated-session"); _ = write.Close() }()
	output, err := command.Output()
	if err != nil || string(output) != "isolated-session" {
		t.Fatalf("session handle: %q %v", output, err)
	}
	var flags uint32
	if err = getHandleFlags(windows.Handle(read.Fd()), &flags); err != nil || flags != before {
		t.Fatal("handle inheritance not restored", flags, err)
	}
	delayed := Command("cmd.exe", "/c", "exit 0")
	if err = host.Close(); err != nil {
		t.Fatal(err)
	}
	if err = delayed.Run(); err == nil {
		t.Fatal("launch after host close allowed")
	}
}
func TestCombinedOutputAndCleanupFailure(t *testing.T) {
	output, err := Command("cmd.exe", "/d", "/c", "echo first & echo second 1>&2").CombinedOutput()
	if err != nil || !strings.Contains(string(output), "first") || !strings.Contains(string(output), "second") {
		t.Fatalf("combined: %q %v", output, err)
	}
	command := Command("cmd.exe", "/d", "/c", "exit 0")
	if err = command.Start(); err != nil {
		t.Fatal(err)
	}
	_ = windows.CloseHandle(command.platform.job)
	if err = command.Wait(); !errors.Is(err, ErrCleanupIncomplete) {
		t.Fatal("unconfirmed cleanup hidden", err)
	}
}
func TestBreakawayLaunchFailsClosed(t *testing.T) {
	command := Command("cmd.exe", "/d", "/c", "exit 0")
	command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_BREAKAWAY_FROM_JOB}
	if err := command.Start(); err == nil || command.Process != nil {
		t.Fatal("breakaway child created", err)
	}
}

func TestHostReopenDrainsExistingChildren(t *testing.T) {
	dir := t.TempDir()
	old, err := OpenHost(dir)
	if err != nil {
		t.Fatal(err)
	}
	command := Command(os.Args[0], "-test.run=^TestChildHelper$")
	command.Env = helperEnv("child", dir)
	if err = command.Start(); err != nil {
		t.Fatal(err)
	}
	child := awaitPID(t, dir, "child")
	grandchild := awaitPID(t, dir, "grandchild")
	// Simulate a replacement host's address space while retaining the old
	// kernel Job, so this exercises the existing-name path rather than creation.
	hostMu.Lock()
	currentHost = nil
	hostMu.Unlock()
	next, err := OpenHost(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = next.Close(); _ = old.Close(); hostMu.Lock(); currentHost = nil; hostMu.Unlock() }()
	assertExited(t, child)
	assertExited(t, grandchild)
	if err = command.Wait(); errors.Is(err, ErrCleanupIncomplete) {
		t.Fatal(err)
	}
	if err = Command("cmd.exe", "/c", "exit 0").Run(); err != nil {
		t.Fatal("replacement launch", err)
	}
}
