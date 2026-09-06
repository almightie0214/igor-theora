package studio

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestProcessDescendantHelper(t *testing.T) {
	if len(os.Args) < 3 || os.Args[len(os.Args)-2] != "descendant-helper" {
		return
	}
	mode := os.Args[len(os.Args)-1]
	if os.Getenv("STUDIO_SECRET_CANARY") != "" {
		os.Exit(9)
	}
	if mode == "leaf" {
		time.Sleep(10 * time.Second)
		os.Exit(0)
	}
	exe, _ := os.Executable()
	cmd := exec.Command(exe, "-test.run=^TestProcessDescendantHelper$", "--", "descendant-helper", "leaf")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		os.Exit(8)
	}
	fmt.Fprintln(os.Stdout, cmd.Process.Pid)
	os.Exit(0)
}

func TestProcessDescendantCleanup(t *testing.T) {
	t.Setenv("STUDIO_SECRET_CANARY", "must-not-inherit")
	exe, _ := os.Executable()
	unrelated := exec.Command(exe, "-test.run=^TestProcessDescendantHelper$", "--", "descendant-helper", "leaf")
	unrelated.Env = []string{}
	if err := unrelated.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- unrelated.Wait() }()
	defer func() { _ = unrelated.Process.Kill(); <-done }()
	r := processReceipt{Workspace: t.TempDir(), Status: ToolEffectUnknown}
	executeProcess(context.Background(), processRequest{Executable: exe, Args: []string{"-test.run=^TestProcessDescendantHelper$", "--", "descendant-helper", "parent"}}, &r)
	if !r.Exited || !r.DrainComplete || len(r.Stdout) == 0 {
		t.Fatalf("descendant pipe not settled: %+v", r)
	}
	if runtime.GOOS == "windows" && !r.DescendantsCleared {
		t.Fatalf("Job not empty: %+v", r)
	}
	select {
	case err := <-done:
		done <- err
		t.Fatalf("unrelated process exited: %v", err)
	default:
	}
	// Cleanup evidence does not activate production dispatch or certify a sandbox.
	if r.Status != ToolEffectUnknown {
		t.Fatalf("premature success: %+v", r)
	}
}

func TestProcessBoundaryRiskHelper(t *testing.T) {
	if len(os.Args) < 3 || os.Args[len(os.Args)-2] != "boundary-risk" {
		return
	}
	root := os.Args[len(os.Args)-1]
	if os.Getenv("STUDIO_SECRET_CANARY") != "" {
		os.Exit(9)
	}
	for _, name := range []string{"other-workspace", "runtime-db", "integration-ref", "credential-store"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("trusted-local-can-access"), 0600); err != nil {
			os.Exit(8)
		}
	}
	os.Exit(0)
}

func TestProcessTrustedLocalBoundaryRisk(t *testing.T) {
	t.Setenv("STUDIO_SECRET_CANARY", "must-not-inherit")
	s, c := processFixture(t)
	outside := t.TempDir()
	c.Args = []string{"-test.run=^TestProcessBoundaryRiskHelper$", "--", "boundary-risk", outside}
	r, err := s.spawnProcess(context.Background(), c, func(context.Context, ProcessApproval) error { return nil })
	if err != nil || !r.Exited || r.ExitCode != 0 || r.Approval.Payload.RiskRevision != ProcessRiskRevision {
		t.Fatalf("risk receipt: %+v %v", r, err)
	}
	for _, name := range []string{"other-workspace", "runtime-db", "integration-ref", "credential-store"} {
		data, err := os.ReadFile(filepath.Join(outside, name))
		if err != nil || string(data) != "trusted-local-can-access" {
			t.Fatalf("synthetic risk canary %s: %v", name, err)
		}
	}
}
