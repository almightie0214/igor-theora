//go:build windows && amd64

package studio

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestBudgetCancelBeforeResumeDoesNotExecuteChild(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	workspace := t.TempDir()
	canary := filepath.Join(workspace, "must-not-run")
	c := processRequest{Executable: exe, Args: []string{"-test.run=^TestProcessContainmentCanary$", "--", "containment-canary", canary}}
	r := processReceipt{Workspace: workspace, Status: ToolEffectUnknown}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	executeProcessWithAssignment(ctx, c, &r, func(job windows.Handle, pi windows.ProcessInformation, _ *processPipes) error {
		err := windows.AssignProcessToJobObject(job, pi.Process)
		cancel()
		return err
	})
	if r.PID == 0 || r.Activated || !r.Exited || r.Status != ToolEffectUnknown {
		t.Fatalf("%+v", r)
	}
	if _, err = os.Stat(canary); !os.IsNotExist(err) {
		t.Fatalf("canceled child executed: %v", err)
	}
}
