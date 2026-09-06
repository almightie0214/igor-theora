//go:build linux && amd64

package studio

import (
	"context"
	"os"
	"os/exec"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

func TestProcessGroupZombiePinsIdentity(t *testing.T) {
	exe, _ := os.Executable()
	cmd := exec.Command(exe, "-test.run=^TestProcessChild$", "--", "studio-child")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Wait()
	var info unix.Siginfo
	if err := unix.Waitid(unix.P_PID, cmd.Process.Pid, &info, unix.WEXITED|unix.WNOWAIT, nil); err != nil {
		t.Fatal(err)
	}
	// Repeated observation still sees our unreaped child, reserving its PID.
	info = unix.Siginfo{}
	if err := unix.Waitid(unix.P_PID, cmd.Process.Pid, &info, unix.WEXITED|unix.WNOWAIT|unix.WNOHANG, nil); err != nil || info.Signo == 0 {
		t.Fatalf("lost unreaped child: %v %+v", err, info)
	}
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
}

func TestProcessGroupEscapeHelper(t *testing.T) {
	if len(os.Args) < 2 || os.Args[len(os.Args)-1] != "group-escape" {
		return
	}
	// A trusted-local child can create a new session outside the assigned group.
	if _, err := syscall.Setsid(); err != nil {
		os.Exit(8)
	}
	os.Exit(0)
}

func TestProcessGroupEscapeRemainsUnknown(t *testing.T) {
	exe, _ := os.Executable()
	// The intermediate child is not a group leader, so setsid is permitted.
	r := processReceipt{Workspace: t.TempDir(), Status: ToolEffectUnknown}
	executeProcess(context.Background(), processRequest{Executable: exe, Args: []string{"-test.run=^TestProcessEscapeParent$", "--", "escape-parent"}}, &r)
	if !r.Exited || r.ExitCode != 0 || r.DescendantsCleared || r.DescendantError == "" || r.Status != ToolEffectUnknown {
		t.Fatalf("escape evidence: %+v", r)
	}
}

func TestProcessEscapeParent(t *testing.T) {
	if len(os.Args) < 2 || os.Args[len(os.Args)-1] != "escape-parent" {
		return
	}
	exe, _ := os.Executable()
	cmd := exec.Command(exe, "-test.run=^TestProcessGroupEscapeHelper$", "--", "group-escape")
	if err := cmd.Run(); err != nil {
		os.Exit(8)
	}
	os.Exit(0)
}
