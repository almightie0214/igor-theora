//go:build theora_fixture && windows

package bridge

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestDevelopmentWorkspaceRecoverySurvivesAdmissionRetry(t *testing.T) {
	for _, failure := range []string{"admission", "receipt-read"} {
		t.Run(failure, func(t *testing.T) { testRecoveredAdmissionRetry(t, failure) })
	}
}

func testRecoveredAdmissionRetry(t *testing.T, failure string) {
	s, b, original, intent := workspaceRecoveryFixture(t)
	ctx := context.Background()
	if _, err := s.recoverWorkspace(ctx, sessionWorkspaceRecoveryCommand{Project: original.Project, Run: original.RunID}); err != nil {
		t.Fatal(err)
	}
	next := developmentClaim(t, s.rt, "retry-before-admission", map[flow.NodeID]flow.ExecutionResources{"implement": sessionResources(b)})
	receiptPath := filepath.Join(filepath.Dir(intent.Path), "receipt.json")
	if failure == "receipt-read" {
		if err := os.Rename(receiptPath, receiptPath+".retained"); err != nil {
			t.Fatal(err)
		}
	} else {
		b.AdmissionError = errors.New("injected admission configuration failure")
	}
	_, err := withAgentClaimLease(ctx, next, flowClaimLeaseDuration/3, s.rt.root.flow.RenewLease, func(ctx context.Context, c *claimSettlement) (flow.SettleReceipt, error) {
		return s.rt.agents.executeClaim(ctx, next, b, c)
	})
	if err == nil {
		t.Fatal("admission failure not reached")
	}
	if failure == "receipt-read" {
		if err = os.Rename(receiptPath+".retained", receiptPath); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = s.recoverWorkspace(ctx, sessionWorkspaceRecoveryCommand{Project: next.Project, Run: next.RunID}); err != nil {
		t.Fatal("second pre-admission failure stranded original workspace", err)
	}
	b.AdmissionError = nil
	last := developmentClaim(t, s.rt, "retry-after-recovery", map[flow.NodeID]flow.ExecutionResources{"implement": sessionResources(b)})
	if result := executeDevelopmentFixture(t, s.rt, last, b); len(result.Artifacts) != 1 {
		t.Fatal(result)
	}
	m, err := s.rt.agents.store.NodeRunManifest(ctx, string(last.Project), last.RunID)
	if err != nil || m.Admission.Execution.Workspace != intent.Path {
		t.Fatal("original workspace not reused", err)
	}
}
