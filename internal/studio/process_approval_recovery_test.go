package studio

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"
)

func TestProcessApprovalConcurrentReceipt(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "concurrent.sqlite"))
	caller, c := profileApprovalCommand()
	var wg sync.WaitGroup
	results := make([]ProcessApproval, 4)
	for i := range results {
		wg.Go(func() {
			var err error
			results[i], err = s.ApproveProcess(context.Background(), caller, c)
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	for _, a := range results {
		if a.ID == "" || !reflect.DeepEqual(a, results[0]) {
			t.Fatal("concurrent replay created different approval")
		}
	}
}

func TestProcessApprovalAdmissionRejectsMissingRiskDigest(t *testing.T) {
	ctx := context.Background()
	db, s := openJournal(t, filepath.Join(t.TempDir(), "missing-risk.sqlite"))
	admit := manifestFixture(t, s)
	_, c := profileApprovalCommand()
	c.ScopeDigest = admit.Execution.ScopeDigest
	if err := validateApproval(c); err != nil {
		t.Fatal("invalid control approval", err)
	}
	// Isolate the legacy notice omission: lifetime and bindings remain valid,
	// and no revocation exists to short-circuit admission's notice validation.
	c.RiskDigest = [32]byte{}
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO studio_process_approvals VALUES(?,?,?,?)`, "missing-risk", c.Project, c.Command, raw); err != nil {
		t.Fatal(err)
	}
	admit.Execution.Profile, admit.Execution.Platform = c.Profile, c.Platform
	admit.Execution.Revision, admit.Execution.ApprovalID = c.ProfileRevision, "missing-risk"
	if _, err := s.Admit(ctx, admit); !errors.Is(err, ErrProcessProfileStale) {
		t.Fatal("expected missing risk digest to reject admission with ErrProcessProfileStale", err)
	}
}

func TestProcessApprovalLegacyHistoryFailsClosed(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "legacy.sqlite")
	db, s := openJournal(t, path)
	admit := manifestFixture(t, s)
	caller, c := profileApprovalCommand()
	c.ScopeDigest = admit.Execution.ScopeDigest
	c.RiskDigest = [32]byte{} // Pre-notice persisted receipt, not a new command.
	c.ExpiresAt = time.Now().Add(-time.Second).UTC()
	raw, _ := json.Marshal(c)
	if _, err := db.Exec(`INSERT INTO studio_process_approvals VALUES(?,?,?,?)`, "legacy", c.Project, c.Command, raw); err != nil {
		t.Fatal(err)
	}
	if err := s.RevokeProcess(ctx, caller, c.Project, "legacy", "revoke"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	_, s = openJournal(t, path)
	status, err := s.ProcessApprovalByCommand(ctx, caller, c.Project, c.Command)
	if err != nil || !status.Expired || !status.ProfileStale || len(status.Revocations) != 1 || !reflect.DeepEqual(status.Approval.Payload, c) {
		t.Fatal("legacy history not preserved", status, err)
	}
	admit.Execution.Profile, admit.Execution.Platform = c.Profile, c.Platform
	admit.Execution.Revision, admit.Execution.ApprovalID = c.ProfileRevision, "legacy"
	if _, err := s.Admit(ctx, admit); err == nil {
		t.Fatal("legacy revoked receipt admitted")
	}
}
