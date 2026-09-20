//go:build theora_fixture && windows

package bridge

import (
	"context"
	"database/sql"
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
	if err := s.rt.agents.reconcileExecutionOperations(ctx, original.Project, s.operationBinding); err != nil {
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
	wantedState := "settled"
	if failure == "receipt-read" {
		wantedState = "unknown"
	}
	assertUnadmittedWorkspaceState(t, s, next, wantedState)
	if failure == "receipt-read" {
		if err = os.Rename(receiptPath+".retained", receiptPath); err != nil {
			t.Fatal(err)
		}
	}
	if err = s.rt.agents.reconcileExecutionOperations(ctx, next.Project, s.operationBinding); err != nil {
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

func assertUnadmittedWorkspaceState(t *testing.T, s *developmentSession, q flow.ExecutionRequest, wanted string) {
	t.Helper()
	source, err := s.rt.root.flow.ReadExecutionOperationSource(t.Context(), q.Project, q.RunID, "workspace")
	if err != nil || source.RunState != "suspended" || source.Operation.State != wanted {
		t.Fatal("original workspace effect state", source, err)
	}
	if _, err = s.rt.agents.store.NodeRunManifest(t.Context(), string(q.Project), q.RunID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("failed pre-admission Run acquired a model", err)
	}
}
