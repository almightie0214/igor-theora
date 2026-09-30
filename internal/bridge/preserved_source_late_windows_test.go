//go:build theora_fixture && windows

package bridge

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func originalNativeSourceCommand(t *testing.T, binary, dir, command string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), binary, "-test.run=^"+command+"$", "-test.count=1")
	cmd.Env = append(os.Environ(), "U5_SOURCE_DIR="+dir)
	raw, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatal("original native fixture owner", command, string(raw), err)
	}
}

func TestPreservedSourceNativeLateConfirmationReconcilesOnlyOriginalHold(t *testing.T) {
	root, _ := filepath.Abs("../..")
	binary := filepath.Join(root, ".theora", "scratch", "issue-394", "u5-native-original-test.exe")
	if _, err := os.Stat(binary); err != nil {
		t.Skip("original native source fixture executable unavailable")
	}
	dir := filepath.Join(root, ".theora", "scratch", "issue-394", fmt.Sprintf("u5-native-late-%d", time.Now().UnixNano()))
	originalNativeSourceCommand(t, binary, dir, "TestCapturePreservedOriginalNative")
	t.Setenv("THEORA_PRESERVED_SOURCE_FIXTURE", filepath.Join(dir, "bridge.sqlite3"))
	rt, c, initial := activatedNativeSourceFixture(t)
	if initial.Seal.Accounts[0].Summary.CostMicros != nil {
		t.Fatal("initial original unavailable cost became zero")
	}
	originalNativeSourceCommand(t, binary, dir, "TestConfirmPreservedOriginalNative")
	reconciled, err := rt.root.ReconcilePreservedSource(t.Context(), PreservedSourceReconciliationCommand{Source: c.Source, Command: "native-confirmed", Path: c.Path, Project: c.Project})
	if err != nil || len(reconciled.Effects.Released) != 1 {
		t.Fatal("original native confirmation not reconciled", reconciled.Effects.Released, err)
	}
	status, err := rt.root.flow.QueryPreservedSource(t.Context(), c.Source)
	if err != nil || len(status.HeldResources) != 0 || status.Connection.Digest != initial.Connection.Digest {
		t.Fatal("late source evidence changed current connection or held sibling", err)
	}
	budgets, err := rt.root.studio.QueryWorkflowBudgets(t.Context(), string(c.Project), []string{c.Workflow})
	if err != nil {
		t.Fatal(err)
	}
	if budgets[c.Workflow].Cost.Unknown || budgets[c.Workflow].Reasoning.Unknown {
		t.Fatal("explicit native no-dispatch account observation remained unsettled")
	}
	var count int
	if err = rt.database.QueryRow(`SELECT count(*) FROM studio_runs`).Scan(&count); err != nil || count != 0 {
		t.Fatal("historical reconciliation admitted new model", count, err)
	}
}
