package maestro

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestRealMaestroConsoleStopUsesBridgeControlPipe(t *testing.T) {
	bridge := buildRealBridge(t)
	binary := filepath.Join(t.TempDir(), "maestro.exe")
	build := exec.Command("go", "build", "-o", binary, "../../cmd/maestro")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build real Maestro: %v\n%s", err, output)
	}
	output := newSafeBuffer()
	command := exec.Command(binary, "--bridge-bin", bridge, "--data-dir", t.TempDir())
	command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_CONSOLE, HideWindow: true}
	// Avoid bytes.Buffer's promoted ReaderFrom bypassing safeBuffer.Write.
	command.Stderr = NewStderrSink(output)
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() { result <- command.Wait() }()
	var child windows.Handle
	settled := false
	t.Cleanup(func() {
		if !settled {
			_ = command.Process.Kill()
			_ = awaitRunResult(t, result)
		}
		settleConsoleTestChild(t, child)
	})
	spawn := waitForGenerationEvent(t, output, 1, "bridge_spawned")
	var err error
	child, err = windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_TERMINATE, false, uint32(spawn["pid"].(float64)))
	if err != nil {
		t.Fatal(err)
	}
	waitForGenerationEvent(t, output, 1, "bridge_ready")
	signalOwnedConsole(t, command.Process.Pid)
	err = awaitRunResult(t, result)
	settled = true
	if err != nil {
		t.Fatalf("console stop: %v\n%s", err, output.Bytes())
	}
	assertConsoleShutdown(t, output)
}

func signalOwnedConsole(t *testing.T, pid int) {
	t.Helper()
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, binary, "-test.run=^TestOwnedConsoleSignalHelper$")
	command.Env = append(os.Environ(), "IGOR_TEST_CONSOLE_PID="+strconv.Itoa(pid))
	command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("signal owned console: %v\n%s", err, output)
	}
}

// Only the explicitly spawned helper attaches to Maestro's private console;
// the test runner and the user's console never receive this signal.
func TestOwnedConsoleSignalHelper(t *testing.T) {
	value := os.Getenv("IGOR_TEST_CONSOLE_PID")
	if value == "" {
		return
	}
	pid, err := strconv.Atoi(value)
	if err != nil {
		t.Fatal(err)
	}
	kernel := windows.NewLazySystemDLL("kernel32.dll")
	_, _, _ = kernel.NewProc("FreeConsole").Call()
	attached, _, err := kernel.NewProc("AttachConsole").Call(uintptr(pid))
	if attached == 0 {
		t.Fatal(err)
	}
	defer kernel.NewProc("FreeConsole").Call()
	handler := syscall.NewCallback(func(uint32) uintptr { return 1 })
	registered, _, err := kernel.NewProc("SetConsoleCtrlHandler").Call(handler, 1)
	if registered == 0 {
		t.Fatal(err)
	}
	if err := windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, 0); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
}

func settleConsoleTestChild(t *testing.T, child windows.Handle) {
	t.Helper()
	if child == 0 {
		return
	}
	defer windows.CloseHandle(child)
	status, err := windows.WaitForSingleObject(child, 10000)
	if err != nil || status != windows.WAIT_OBJECT_0 {
		_ = windows.TerminateProcess(child, 1)
		_, _ = windows.WaitForSingleObject(child, 10000)
		t.Errorf("owned Bridge was not settled: status %d, error %v", status, err)
	}
}

func assertConsoleShutdown(t *testing.T, output *safeBuffer) {
	t.Helper()
	records := decodeLogLines(t, output.Bytes())
	if len(findLogEvents(t, records, "bridge_spawned")) != 1 {
		t.Fatal("operator stop restarted Bridge")
	}
	findLogEvent(t, records, "maestro_stopped")
	for _, record := range records {
		if record["component"] == "bridge" && record["event"] == "bridge_stopped" && record["reason"] == "maestro_stop" {
			return
		}
	}
	t.Fatalf("Bridge did not use the control pipe on console stop: %s", output.Bytes())
}
