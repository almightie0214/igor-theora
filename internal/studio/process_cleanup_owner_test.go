package studio

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/internal/nativeprocess"
)

func TestFreshNativeOwnersPreserveCleanupErrorAcrossPersistence(t *testing.T) {
	for _, joined := range []bool{false, true} {
		for _, fail := range []bool{false, true} {
			t.Run(fmt.Sprintf("joined=%v/store-fails=%v", joined, fail), func(t *testing.T) {
				r := processReceipt{PID: 123, Activated: true, Exited: joined, DescendantsCleared: joined, DrainComplete: joined, Status: ToolEffectUnknown, StopReason: "cancelled"}
				t.Run("process", func(t *testing.T) { assertFreshProcessRetention(t, r, fail) })
				t.Run("gate", func(t *testing.T) { assertFreshGateRetention(t, r, fail) })
				t.Run("git", func(t *testing.T) { assertFreshGitRetention(t, r, fail) })
			})
		}
	}
}

func assertCleanupBoundary(t *testing.T, r processReceipt, err error, failed bool) {
	t.Helper()
	if errors.Is(err, nativeprocess.ErrCleanupIncomplete) == processWriterEnded(r) {
		t.Fatal("fresh owner lost physical cleanup distinction", err)
	}
	if failed && err == nil {
		t.Fatal("receipt persistence failure disappeared")
	}
	if !processWriterEnded(r) {
		classified := classifyToolError(errors.Join(toolPersistenceError(errors.New("receipt write failed")), err))
		if !errors.Is(classified, nativeprocess.ErrCleanupIncomplete) || classified.Code != ToolCodeInvestigationRequired {
			t.Fatal("Tool classifier hid live cleanup error", classified)
		}
	}
}

func assertFreshProcessRetention(t *testing.T, r processReceipt, fail bool) {
	t.Helper()
	s, c := processFixture(t)
	r.Run, r.Invocation, r.Call = c.Run, c.Invocation, c.Call
	before, _ := json.Marshal(r)
	if _, err := s.db.Exec(`INSERT INTO studio_process_calls VALUES(?,?,?)`, c.Run, c.Call, before); err != nil {
		t.Fatal(err)
	}
	if fail {
		if _, err := s.db.Exec(`CREATE TRIGGER fail_native_receipt BEFORE UPDATE ON studio_process_calls BEGIN SELECT RAISE(ABORT,'fixture persistence failure'); END`); err != nil {
			t.Fatal(err)
		}
	}
	_, err := s.retainProcessExecution(t.Context(), c, r, nil)
	assertCleanupBoundary(t, r, err, fail)
}

func ownerRetentionSlot(t *testing.T, fail bool) string {
	t.Helper()
	slot := t.TempDir()
	if fail {
		return filepath.Join(slot, "absent")
	}
	return slot
}

func assertFreshGateRetention(t *testing.T, r processReceipt, fail bool) {
	t.Helper()
	a := StructuralGateArtifact{Build: r, Outcome: StructuralGateOperationalFailure}
	ref, err := retainExecutedStructuralGate(ownerRetentionSlot(t, fail), a)
	assertCleanupBoundary(t, r, err, fail)
	if !fail {
		stored, err := ReadStructuralGate(ref)
		if err != nil || stored.Build.PID != r.PID || stored.Build.Status != ToolEffectUnknown {
			t.Fatal("gate history lost original unknown receipt", err)
		}
	}
}

func assertFreshGitRetention(t *testing.T, r processReceipt, fail bool) {
	t.Helper()
	step := gitOwnerStep{Slot: ownerRetentionSlot(t, fail), Name: "native-test"}
	_, err := retainExecutedGitOwnerStep(step, gitOwnerProcessIntent{Step: step, Process: r}, r)
	assertCleanupBoundary(t, r, err, fail)
}
