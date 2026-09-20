package studio

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func gateOperationCommand(c StructuralGateCommand) GateOperationCommand {
	return GateOperationCommand{Project: c.Workspace.Origin.Project, Repository: c.Workspace.GitRepository, Scratch: c.Execution.Scratch, GoExecutable: c.GoExecutable, Candidate: c.Candidate}
}

func stoppedGateOperation(t *testing.T, cause error) (GateOperationCommand, StructuralGateReference) {
	t.Helper()
	s, c, authority := structuralGateFixture(t, gateFixtureSource)
	checks := 0
	authority.Current = func(context.Context, ProcessApproval) error {
		checks++
		if checks == 2 {
			return cause
		}
		return nil
	}
	ref, err := s.ExecuteStructuralGate(context.Background(), c, authority)
	if err != nil {
		t.Fatal(err)
	}
	return gateOperationCommand(c), ref
}

func TestGateOperationReplaysStoppedReceiptWithoutPass(t *testing.T) {
	command, ref := stoppedGateOperation(t, context.Canceled)
	before, err := os.ReadFile(ref.Path)
	if err != nil {
		t.Fatal(err)
	}
	observed, err := ObserveGateOperation(context.Background(), command)
	if err != nil || observed.Receipt == nil || observed.Intent == nil || observed.Reference != ref || !observed.EffectsSettled {
		t.Fatal(observed, err)
	}
	if observed.Receipt.Outcome != StructuralGateOperationalFailure || !observed.Cancelled {
		t.Fatal("stopped process became a pass", observed.Receipt.Outcome)
	}
	again, err := ObserveGateOperation(context.Background(), command)
	if err != nil || observed.Digest != again.Digest || again.Reference != ref {
		t.Fatal("receipt replay changed", again, err)
	}
	after, err := os.ReadFile(ref.Path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("lookup changed receipt", err)
	}
	assertGateOperationRejectsForeignSources(t, command)
}

func assertGateOperationRejectsForeignSources(t *testing.T, command GateOperationCommand) {
	t.Helper()
	for _, field := range []string{"project", "repository", "candidate", "toolchain"} {
		bad := command
		switch field {
		case "project":
			bad.Project = "foreign"
		case "repository":
			bad.Repository = t.TempDir()
		case "candidate":
			bad.Candidate.Object = "foreign"
		case "toolchain":
			bad.GoExecutable = filepath.Join(t.TempDir(), "go")
		}
		if _, err := ObserveGateOperation(context.Background(), bad); err == nil {
			t.Fatal("foreign source accepted", field)
		}
	}
}

func TestGateOperationIntentCannotProveStoppedChild(t *testing.T) {
	command, ref := stoppedGateOperation(t, context.Canceled)
	if err := os.Remove(ref.Path); err != nil {
		t.Fatal(err)
	}
	observed, err := ObserveGateOperation(context.Background(), command)
	if err != nil || observed.Intent == nil || observed.Receipt != nil || observed.EffectsSettled {
		t.Fatal("intent was treated as no-effect proof", observed, err)
	}
	if _, err := os.Stat(ref.Path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("observation recreated missing result", err)
	}
	if _, err := ConfirmStructuralGateStopped(context.Background(), command.Scratch, command.Repository, command.Candidate); err == nil {
		t.Fatal("missing process receipt confirmed")
	}
}

func TestGateOperationRetainsUnknownDescendantEvidence(t *testing.T) {
	command, ref := stoppedGateOperation(t, context.Canceled)
	artifact, err := ReadStructuralGate(ref)
	if err != nil {
		t.Fatal(err)
	}
	artifact.Build = processReceipt{PID: 12, Activated: true, Exited: true, DrainComplete: true}
	if err = os.Remove(ref.Path); err != nil {
		t.Fatal(err)
	}
	if _, err = retainStructuralGate(filepath.Dir(ref.Path), artifact); err != nil {
		t.Fatal(err)
	}
	observed, err := ObserveGateOperation(context.Background(), command)
	if err != nil || observed.Receipt == nil || observed.EffectsSettled {
		t.Fatal("sealed result erased unknown descendants", observed, err)
	}
	if _, err = ConfirmStructuralGateStopped(context.Background(), command.Scratch, command.Repository, command.Candidate); err == nil {
		t.Fatal("unknown descendants released")
	}
}

func TestGateOperationReplaysActualCompletedProcess(t *testing.T) {
	requireStructuralGateCheckerExecution(t)
	s, c, authority := structuralGateFixture(t, gateFixtureSource)
	ref, err := s.ExecuteStructuralGate(context.Background(), c, authority)
	if err != nil {
		t.Fatal(err)
	}
	observed, err := ObserveGateOperation(context.Background(), gateOperationCommand(c))
	if err != nil || observed.Receipt == nil || observed.Reference != ref || !observed.EffectsSettled {
		t.Fatal(observed, err)
	}
	if !observed.Receipt.Build.Activated || !observed.Receipt.Check.Activated || observed.Receipt.Outcome != StructuralGatePass || observed.Cancelled {
		t.Fatal("actual process result not retained", observed.Receipt)
	}
}

func TestGateOperationTimeoutAndErrorTextAreNotCancellation(t *testing.T) {
	for _, test := range []struct {
		name  string
		cause error
	}{
		{"timeout", context.DeadlineExceeded},
		{"error-text", errors.New(context.Canceled.Error())},
	} {
		t.Run(test.name, func(t *testing.T) {
			command, _ := stoppedGateOperation(t, test.cause)
			observed, err := ObserveGateOperation(context.Background(), command)
			if err != nil || observed.Receipt == nil || observed.Cancelled || !observed.EffectsSettled {
				t.Fatal("operational failure relabeled as cancellation", observed, err)
			}
		})
	}
}
