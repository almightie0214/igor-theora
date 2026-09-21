//go:build theora_fixture && windows

package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestDevelopmentAdmissionFailureAfterSettledWorkspaceKeepsRecovery(t *testing.T) {
	rt, binding := developmentRuntimeFixture(t)
	repo, _, target := developmentRepository(t)
	bundle := publishDevelopmentFixture(t, rt, target)
	binding.Development = &DevelopmentBinding{GitRepository: repo, IntegrationGitTarget: target, WorktreeRoot: t.TempDir(), Stage: flow.DevelopmentImplement}
	binding.AdmissionError = errors.New("approved route missing")
	q := developmentClaim(t, rt, "admission-failure", developmentResources(bundle, binding.Development.WorktreeRoot, repo, target.RepositoryRefKey))
	_, err := withAgentClaimLease(context.Background(), q, flowClaimLeaseDuration/3, rt.root.flow.RenewLease, func(ctx context.Context, s *claimSettlement) (flow.SettleReceipt, error) {
		return rt.agents.executeClaim(ctx, q, binding, s)
	})
	if err == nil {
		t.Fatal("configuration error was lost")
	}
	source, err := rt.root.flow.ReadExecutionOperationSource(t.Context(), q.Project, q.RunID, "workspace")
	if err != nil {
		t.Fatal(err)
	}
	var stopped flow.SettleCommand
	if source.Operation.State != "settled" || json.Unmarshal(source.Result, &stopped) != nil || stopped.Class != "effect_unknown" || stopped.EffectState != "unknown" {
		t.Fatal("allocated workspace lost its recovery protection", source.Operation.State, stopped, err)
	}
}
