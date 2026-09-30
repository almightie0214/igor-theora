package flow

import (
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func nativePreservedFlowFixture(t *testing.T) PreservedSourceCommand {
	t.Helper()
	path := os.Getenv("THEORA_PRESERVED_SOURCE_FIXTURE")
	if path == "" {
		path, _ = filepath.Abs("../../.theora/scratch/issue-394/u5-native-original-attempt3/bridge.sqlite3")
	}
	if _, err := os.Stat(path); err != nil {
		t.Skip("original native capture fixture unavailable")
	}
	c := PreservedSourceCommand{Source: "native-source", Command: "protect", Path: path}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		file := PreservedSourceFile{Path: path + suffix}
		raw, err := os.ReadFile(file.Path)
		if err != nil {
			if suffix == "" || !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
			file.Missing = true
		} else {
			file.Size = int64(len(raw))
			file.Digest = sha256.Sum256(raw)
		}
		c.Files = append(c.Files, file)
	}
	c.Digest = commandSourceFilesDigest(c.Files)
	return c
}

func commandSourceFilesDigest(files []PreservedSourceFile) [32]byte {
	return sha256.Sum256(canonicalJSON(files))
}

func TestPreservedSourceNativeReservationsFenceOnlyConflicts(t *testing.T) {
	c := nativePreservedFlowFixture(t)
	r, b := resourceRuntime(t)
	guard := func(context.Context, string) error { return nil }
	protected, err := r.ProtectPreservedSource(t.Context(), c, guard)
	if err != nil || protected.Holds != 2 || len(protected.Workflows) != 1 {
		t.Fatal(protected, err)
	}
	var count int
	if err = r.store.db.QueryRow(`SELECT count(*) FROM flow_executions`).Scan(&count); err != nil || count != 0 {
		t.Fatal("copied original execution lifecycle", count, err)
	}
	blocked := filepath.Dir(c.Path)
	claim := ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "sibling", Resources: map[WorkID]ExecutionResources{"n-a": {WritePaths: []string{blocked}}, "n-b": {WritePaths: []string{t.TempDir()}}}}
	sibling, err := r.Claim(t.Context(), claim)
	if err != nil || sibling.Request == nil || sibling.Request.WorkUnit != "n-b" {
		t.Fatal("independent sibling blocked", sibling, err)
	}
	claim.CommandID = "original-conflict"
	next, err := r.Claim(t.Context(), claim)
	if err != nil || next.Request != nil {
		t.Fatal("original resource protection lost", next, err)
	}
	if err = verifyPreservedSourceFiles(c); err != nil {
		t.Fatal("original bytes changed", err)
	}
	status, err := r.QueryPreservedSource(t.Context(), c.Source)
	if err != nil || status.Connection != nil || len(status.HeldResources) != 2 {
		t.Fatal("protection treated as admission", status, err)
	}
}

func TestPreservedSourceProtectionReplayDoesNotRequireOriginalOwner(t *testing.T) {
	c := nativePreservedFlowFixture(t)
	r, _ := resourceRuntime(t)
	first, err := r.ProtectPreservedSource(t.Context(), c, func(context.Context, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	called := 0
	unavailable := func(context.Context, string) error { called++; return os.ErrNotExist }
	replay, err := r.ProtectPreservedSource(t.Context(), c, unavailable)
	if err != nil || called != 0 || !reflect.DeepEqual(first, replay) {
		t.Fatal("receipt replay reread original owner", replay, called, err)
	}
	conflict := c
	conflict.Digest = sha256.Sum256([]byte("different source payload"))
	if _, err = r.ProtectPreservedSource(t.Context(), conflict, unavailable); err == nil || called != 0 {
		t.Fatal("conflicting payload accepted", called, err)
	}
	if err = r.PreservedSourceConnectionFailed(t.Context(), c.Source, "native writer termination unavailable"); err != nil {
		t.Fatal(err)
	}
	status, err := r.QueryPreservedSource(t.Context(), c.Source)
	if err != nil || status.Failure == "" || len(status.HeldResources) != 2 {
		t.Fatal("failure lost physical protection", status, err)
	}
}

func TestPreservedSourcePartialConnectionHoldsTargetFamilyOnly(t *testing.T) {
	r, b := resourceRuntime(t)
	workflow, err := r.QueryCurrentWorkflow(t.Context(), b.Project, b.Tasks[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	intent := PreservedSourceIntentCommand{Source: "not-yet-sealed", Command: "connect-source", Project: b.Project, Workflow: workflow.ID, Task: b.Tasks[0].ID, ActivationDigest: sha256.Sum256([]byte("protected source intent"))}
	if err = r.BeginPreservedSourceConnection(t.Context(), intent); err != nil {
		t.Fatal(err)
	}
	claimed, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "independent-pending-sibling", Resources: map[WorkID]ExecutionResources{"n-a": {WritePaths: []string{t.TempDir()}}, "n-b": {WritePaths: []string{t.TempDir()}}}})
	if err != nil || claimed.Request == nil || claimed.Request.WorkUnit != "n-b" {
		t.Fatal("partial source target admitted or unrelated sibling blocked", claimed, err)
	}
	var copied int
	if err = r.store.db.QueryRow(`SELECT count(*) FROM flow_executions WHERE workflow_id=?`, workflow.ID).Scan(&copied); err != nil || copied != 0 {
		t.Fatal("partial connection became current admission", copied, err)
	}
}

func TestPreservedSourcePendingIntentFencesPreexistingTargetClaim(t *testing.T) {
	r, b := resourceRuntime(t)
	command := ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "before-source-intent", Resources: map[WorkID]ExecutionResources{"n-a": {WritePaths: []string{t.TempDir()}}, "n-b": {WritePaths: []string{t.TempDir()}}}}
	claimed, err := r.Claim(t.Context(), command)
	if err != nil || claimed.Request == nil {
		t.Fatal(claimed, err)
	}
	q := *claimed.Request
	if err = r.BeginPreservedSourceConnection(t.Context(), PreservedSourceIntentCommand{Source: "pending-original", Command: "connect-original", Project: q.Project, Workflow: q.WorkflowRun, Task: q.Task, AccountingContext: q.ContextKey, ActivationDigest: sha256.Sum256([]byte("source connection requested"))}); err != nil {
		t.Fatal(err)
	}
	if _, err = r.ReadClaimMaterial(t.Context(), q); !errors.Is(err, ErrExecutionHeld) {
		t.Fatal("preexisting target material retained authority", err)
	}
	if err = r.ValidateExecutionResources(t.Context(), q, q.Resources); !errors.Is(err, ErrExecutionHeld) {
		t.Fatal("preexisting target physical authority retained", err)
	}
	called := 0
	err = r.WithExecutionClaim(t.Context(), ExecutionClaim{Project: q.Project, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}, func() error { called++; return nil })
	if !errors.Is(err, ErrExecutionHeld) || called != 0 {
		t.Fatal("preexisting target admission callback executed", called, err)
	}
	replay, err := r.Claim(t.Context(), command)
	if err != nil || !replay.Replayed || replay.Request.RunID != q.RunID {
		t.Fatal("authentic historical claim receipt replay lost", replay, err)
	}
}
