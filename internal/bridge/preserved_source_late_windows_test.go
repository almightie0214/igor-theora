//go:build theora_fixture && windows

package bridge

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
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

func pendingNativeSourceFixture(t *testing.T) (*bridgeRuntime, Config, PreservedSourceActivationCommand, string, string) {
	t.Helper()
	root, _ := filepath.Abs("../..")
	binary := filepath.Join(root, ".theora", "scratch", "issue-394", "u5-native-resume-original-test.exe")
	if _, err := os.Stat(binary); err != nil {
		t.Skip("original pending native fixture executable unavailable")
	}
	dir := filepath.Join(root, ".theora", "scratch", "issue-394", fmt.Sprintf("u5-native-pending-%d", time.Now().UnixNano()))
	t.Setenv("U5_PENDING_LOOP", "1")
	originalNativeSourceCommand(t, binary, dir, "TestCapturePreservedOriginalNative")
	config := resolvedTestConfig(t, filepath.Join(t.TempDir(), "current"))
	rt, err := openRuntime(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := rt.Close(); err != nil {
			t.Error(err)
		}
	})
	policy := flow.RetryPolicy{Revision: 1, OnExhausted: flow.ExhaustedPark}
	b := flow.GoalBundle{Project: "p", ID: "g", Key: "goal", Objective: "fresh work", Graph: flow.GraphRevision{ID: "tg", Revision: 1}, Tasks: []flow.Task{{ID: "t", Key: "task", Objective: "fresh work", Workflow: flow.WorkflowSpecification{WorkflowRun: "current-fresh", Units: []flow.WorkUnit{{ID: "sibling", Key: "work", ExecutorKey: "opaque", Policy: &policy, Outcomes: []string{"done"}}}, Required: []flow.WorkID{"sibling"}}}}}
	if _, err = rt.root.flow.Publish(t.Context(), flow.PublishCommand{Project: "p", CommandID: "publish-current", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	current, err := rt.root.flow.QueryCurrentWorkflow(t.Context(), "p", "t")
	if err != nil {
		t.Fatal(err)
	}
	c := PreservedSourceActivationCommand{Source: "native-source", Command: "activate", Path: filepath.Join(dir, "bridge.sqlite3"), Project: "p", Workflow: current.ID, Task: "t", AccountingContext: "work:sibling"}
	return rt, config, c, binary, dir
}

func protectPendingNativeSourceWithoutLink(t *testing.T, rt *bridgeRuntime, c PreservedSourceActivationCommand) studio.PreservedSourceSeal {
	t.Helper()
	raw, _ := json.Marshal(c)
	if err := rt.root.flow.BeginPreservedSourceConnection(t.Context(), flow.PreservedSourceIntentCommand{Source: c.Source, Command: c.Command, Project: c.Project, Workflow: c.Workflow, Task: c.Task, AccountingContext: c.AccountingContext, ActivationDigest: sha256.Sum256(raw)}); err != nil {
		t.Fatal(err)
	}
	lease, guard, err := preservedSourceLease(c.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	files, digest, err := studio.PreservedSourceFingerprint(c.Path)
	if err != nil {
		t.Fatal(err)
	}
	command := flow.PreservedSourceCommand{Source: c.Source, Command: c.Command + "/protect", Path: c.Path, Digest: digest}
	for _, file := range files {
		command.Files = append(command.Files, flow.PreservedSourceFile{Path: file.Path, Size: file.Size, Digest: file.Digest, Missing: file.Missing})
	}
	if _, err = rt.root.flow.ProtectPreservedSource(t.Context(), command, guard); err != nil {
		t.Fatal(err)
	}
	seal, err := rt.root.studio.SealPreservedSource(t.Context(), studio.PreservedSourceCommand{Source: c.Source, Command: c.Command + "/seal", Path: c.Path, Digest: digest}, guard)
	if err != nil {
		t.Fatal(err)
	}
	return seal
}

func initialProtectedNativeSource(t *testing.T, rt *bridgeRuntime, c PreservedSourceActivationCommand, linked bool) studio.PreservedSourceSeal {
	t.Helper()
	var initial studio.PreservedSourceSeal
	if linked {
		out, err := rt.root.ActivatePreservedSource(t.Context(), c)
		if !errors.Is(err, ErrPreservedSourceProtected) || out.Connection != nil {
			t.Fatal("nonterminal source connected", err)
		}
		initial = out.Seal
	} else {
		initial = protectPendingNativeSourceWithoutLink(t, rt, c)
	}
	if initial.WriterEnded || !initial.WorkspacePreserved {
		t.Fatal("native pending loop proof", initial.Limitations)
	}
	status, err := rt.root.flow.QueryPreservedSource(t.Context(), c.Source)
	if err != nil || status.Connection != nil || len(status.HeldResources) == 0 {
		t.Fatal("partial source protection lost", err)
	}
	return initial
}

func terminateNativeSourceAndReopen(t *testing.T, rt *bridgeRuntime, config Config, c PreservedSourceActivationCommand, binary, dir string, initial studio.PreservedSourceSeal) *bridgeRuntime {
	t.Helper()
	originalNativeSourceCommand(t, binary, dir, "TestConfirmPreservedOriginalNative")
	observation, err := rt.root.ReconcilePreservedSource(t.Context(), PreservedSourceReconciliationCommand{Source: c.Source, Command: "terminal-native", Path: c.Path, Project: c.Project})
	if err != nil || !observation.Observation.WriterEnded || observation.Observation.Digest == initial.Digest {
		t.Fatal("native termination proof absent", err)
	}
	if err = rt.Close(); err != nil {
		t.Fatal(err)
	}
	rt, err = openRuntime(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := rt.Close(); err != nil {
			t.Error(err)
		}
	})
	return rt
}

func assertResumedNativeSource(t *testing.T, rt *bridgeRuntime, c PreservedSourceActivationCommand, initial studio.PreservedSourceSeal) {
	t.Helper()
	changed := c
	changed.AccountingContext = "different"
	if _, err := rt.root.ActivatePreservedSource(t.Context(), changed); err == nil {
		t.Fatal("changed activation accepted")
	}
	out, err := rt.root.ActivatePreservedSource(t.Context(), c)
	if err != nil || out.Connection == nil {
		t.Fatal("identical activation did not resume", err)
	}
	if out.Seal.Digest != initial.Digest || out.Seal.WriterEnded || out.Connection.SealDigest != initial.Digest {
		t.Fatal("immutable initial seal replaced")
	}
	lease, _, err := preservedSourceLease(c.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	replay, err := rt.root.ActivatePreservedSource(t.Context(), c)
	if err != nil || replay.Connection.Digest != out.Connection.Digest {
		t.Fatal("receipt replay reopened original", err)
	}
	scope, err := rt.root.flow.QueryExecutionScope(t.Context(), c.Project)
	if err != nil || scope.Active {
		t.Fatal("resume implicitly started", err)
	}
}

func TestPreservedSourcePartialActivationResumesAfterNativeTermination(t *testing.T) {
	for _, linked := range []bool{true, false} {
		t.Run(fmt.Sprintf("accounting_link_%t", linked), func(t *testing.T) {
			rt, config, c, binary, dir := pendingNativeSourceFixture(t)
			initial := initialProtectedNativeSource(t, rt, c, linked)
			rt = terminateNativeSourceAndReopen(t, rt, config, c, binary, dir, initial)
			assertResumedNativeSource(t, rt, c, initial)
		})
	}
}

func TestPreservedSourceResumeRequiresOriginalWorkspaceSeal(t *testing.T) {
	rt, _, c, binary, dir := pendingNativeSourceFixture(t)
	raw, err := os.ReadFile(filepath.Join(dir, "native-capture.json"))
	if err != nil {
		t.Fatal(err)
	}
	var capture struct{ Process struct{ Workspace string } }
	if err = json.Unmarshal(raw, &capture); err != nil {
		t.Fatal(err)
	}
	allocation := filepath.Join(filepath.Dir(capture.Process.Workspace), "receipt.json")
	if err = os.Rename(allocation, allocation+".unavailable"); err != nil {
		t.Fatal(err)
	}
	initial, err := rt.root.ActivatePreservedSource(t.Context(), c)
	if !errors.Is(err, ErrPreservedSourceProtected) || initial.Seal.WorkspacePreserved || len(initial.Seal.Workspaces) != 0 {
		t.Fatal("unavailable original code admitted", err)
	}
	if err = os.Rename(allocation+".unavailable", allocation); err != nil {
		t.Fatal(err)
	}
	originalNativeSourceCommand(t, binary, dir, "TestConfirmPreservedOriginalNative")
	observed, err := rt.root.ReconcilePreservedSource(t.Context(), PreservedSourceReconciliationCommand{Source: c.Source, Command: "terminal-native", Path: c.Path, Project: c.Project})
	if err != nil || !observed.Observation.WorkspacePreserved || !observed.Observation.WriterEnded {
		t.Fatal("valid late observation absent", err)
	}
	out, err := rt.root.ActivatePreservedSource(t.Context(), c)
	if !errors.Is(err, ErrPreservedSourceProtected) || out.Connection != nil || out.Seal.Digest != initial.Seal.Digest {
		t.Fatal("late workspace replaced immutable code provenance", err)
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
