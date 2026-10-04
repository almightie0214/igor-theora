//go:build windows && amd64

package studio

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestProcessBreakawayHelper(t *testing.T) {
	if len(os.Args) < 2 || os.Args[len(os.Args)-1] != "breakaway-helper" {
		return
	}
	exe, _ := os.Executable()
	cmd := exec.Command(exe, "-test.run=^TestProcessChild$", "--", "studio-child")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_BREAKAWAY_FROM_JOB}
	if err := cmd.Start(); err == nil {
		_ = cmd.Wait()
		os.Exit(8)
	}
	os.Exit(0)
}

func TestProcessJobUnknownOnQueryFailure(t *testing.T) {
	r := processReceipt{Status: ToolEffectUnknown}
	settleProcessJob(0, &r)
	if r.DescendantsCleared || r.DescendantError == "" || r.Status != ToolEffectUnknown {
		t.Fatalf("lost unknown: %+v", r)
	}
}

func TestProcessJobBreakawayDenied(t *testing.T) {
	exe, _ := os.Executable()
	r := processReceipt{Workspace: t.TempDir(), Status: ToolEffectUnknown}
	executeProcess(context.Background(), processRequest{Executable: exe, Args: []string{"-test.run=^TestProcessBreakawayHelper$", "--", "breakaway-helper"}}, &r)
	if !r.Exited || r.ExitCode != 0 || !r.DescendantsCleared || !r.DrainComplete {
		t.Fatalf("breakaway evidence: %+v", r)
	}
}

func TestProcessAndDescendantsShareHiddenConsole(t *testing.T) {
	if len(os.Args) > 1 && strings.HasPrefix(os.Args[len(os.Args)-1], "hidden-console-") {
		console, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetConsoleWindow").Call()
		visible, _, _ := windows.NewLazySystemDLL("user32.dll").NewProc("IsWindowVisible").Call(console)
		if console == 0 || visible != 0 {
			os.Exit(9)
		}
		if os.Args[len(os.Args)-1] == "hidden-console-parent" {
			exe, _ := os.Executable()
			cmd := exec.Command(exe, "-test.run=^TestProcessAndDescendantsShareHiddenConsole$", "--", "hidden-console-child")
			cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
			if err := cmd.Run(); err != nil {
				os.Exit(8)
			}
		}
		os.Stdout.WriteString("stdout captured")
		os.Stderr.WriteString("stderr captured")
		os.Exit(0)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	r := processReceipt{Workspace: t.TempDir(), Status: ToolEffectUnknown}
	executeProcess(t.Context(), processRequest{Executable: exe, Args: []string{"-test.run=^TestProcessAndDescendantsShareHiddenConsole$", "--", "hidden-console-parent"}}, &r)
	if !r.Exited || r.ExitCode != 0 || string(r.Stdout) != "stdout capturedstdout captured" || string(r.Stderr) != "stderr capturedstderr captured" || !r.DescendantsCleared {
		t.Fatalf("parent and descendant must share a hidden console while preserving stdio and containment: %+v", r)
	}
}

func TestProcessContainmentCanary(t *testing.T) {
	if len(os.Args) < 3 || os.Args[len(os.Args)-2] != "containment-canary" {
		return
	}
	if err := os.WriteFile(os.Args[len(os.Args)-1], []byte("executed"), 0600); err != nil {
		os.Exit(8)
	}
	os.Exit(0)
}

func TestProcessJobAssignmentFailure(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	workspace := t.TempDir()
	canary := filepath.Join(workspace, "child-executed")
	c := processRequest{Executable: exe, Args: []string{"-test.run=^TestProcessContainmentCanary$", "--", "containment-canary", canary}}
	r := processReceipt{Workspace: workspace, Status: ToolEffectUnknown}
	var handles []windows.Handle
	var assignErr error
	executeProcessWithAssignment(context.Background(), c, &r, func(job windows.Handle, pi windows.ProcessInformation, p *processPipes) error {
		handles = []windows.Handle{job, pi.Process, pi.Thread, windows.Handle(p.input.Fd()), windows.Handle(p.output.Fd()), windows.Handle(p.diagnostic.Fd())}
		for _, f := range p.readers {
			handles = append(handles, windows.Handle(f.Fd()))
		}
		// Use the real API with an invalid Job handle, after suspended child creation.
		assignErr = windows.AssignProcessToJobObject(0, pi.Process)
		return assignErr
	})
	if !errors.Is(assignErr, windows.ERROR_INVALID_HANDLE) {
		t.Fatalf("assignment failure: %v", assignErr)
	}
	assertFailedContainment(t, r, canary, handles)
}

func assertFailedContainment(t *testing.T, r processReceipt, canary string, handles []windows.Handle) {
	t.Helper()
	if r.PID == 0 || !r.Exited || r.ExitCode != 1 {
		t.Fatalf("owned child termination not observed: %+v", r)
	}
	if r.Status != ToolEffectUnknown || r.Error != "containment or resume failed" {
		t.Fatalf("unsafe receipt: %+v", r)
	}
	if _, err := os.Stat(canary); !os.IsNotExist(err) {
		t.Fatalf("suspended child executed: %v", err)
	}
	if len(handles) != 8 {
		t.Fatalf("missing owned handles: %d", len(handles))
	}
	for _, h := range handles {
		var flags uint32
		result, _, err := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetHandleInformation").Call(uintptr(h), uintptr(unsafe.Pointer(&flags)))
		if result != 0 || !errors.Is(err, windows.ERROR_INVALID_HANDLE) {
			t.Fatalf("handle %v not closed: %v", h, err)
		}
	}
}

// Child creation must itself establish containment, before any callback or resume.
func TestProcessChildBornInJob(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	workspace := t.TempDir()
	canary := filepath.Join(workspace, "must-not-execute")
	receipt := processReceipt{Workspace: workspace, Status: ToolEffectUnknown}
	inJob, called := int32(0), false
	executeProcessWithAssignment(t.Context(), processRequest{Executable: exe, Args: []string{"-test.run=^TestProcessContainmentCanary$", "--", "containment-canary", canary}}, &receipt, func(job windows.Handle, pi windows.ProcessInformation, _ *processPipes) error {
		called = true
		result, _, queryErr := windows.NewLazySystemDLL("kernel32.dll").NewProc("IsProcessInJob").Call(uintptr(pi.Process), uintptr(job), uintptr(unsafe.Pointer(&inJob)))
		if result == 0 {
			return queryErr
		}
		return errors.New("fixture interruption before resume")
	})
	if !called || inJob == 0 {
		t.Error("child exists outside its kill-on-close Job after CreateProcess")
	}
	if receipt.Activated || !receipt.Exited {
		t.Fatalf("interrupted child cleanup: %+v", receipt)
	}
	if _, err := os.Stat(canary); !os.IsNotExist(err) {
		t.Fatalf("child executed before containment boundary: %v", err)
	}
}
