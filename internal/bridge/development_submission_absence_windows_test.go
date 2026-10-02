//go:build theora_fixture && windows

package bridge

import (
	"context"
	"errors"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestDevelopmentAbsentSubmissionDoesNotReleaseRunningOperation(t *testing.T) {
	rt, b := developmentRuntimeFixture(t)
	repo, _, target := developmentRepository(t)
	bundle := publishDevelopmentFixture(t, rt, target)
	b.Development = &DevelopmentBinding{GitRepository: repo, IntegrationGitTarget: target, WorktreeRoot: t.TempDir(), Stage: flow.DevelopmentImplement}
	q := developmentClaim(t, rt, "running-unsealed", developmentResources(bundle, b.Development.WorktreeRoot, repo, target.RepositoryRefKey))
	if acquired, err := rt.root.flow.ReserveExecutionOperation(t.Context(), q, "seal-submission", repo); err != nil || !acquired {
		t.Fatal(acquired, err)
	}
	source, err := rt.root.flow.ReadExecutionOperationSource(t.Context(), q.Project, q.RunID, "seal-submission")
	if err != nil {
		t.Fatal(err)
	}
	if found, err := rt.agents.acceptSubmissionReceipt(t.Context(), source); found || !errors.Is(err, studio.ErrGitOwnerUnknown) {
		t.Fatal("running executor was released by absence", found, err)
	}
	if err := rt.root.flow.ValidateExecutionOperation(t.Context(), q, "seal-submission", repo); err != nil {
		t.Fatal("running operation protection changed", err)
	}
}

func TestDevelopmentUnsealedSubmissionReconcilesAsNotStarted(t *testing.T) {
	rt, b := developmentRuntimeFixture(t)
	repo, _, target := developmentRepository(t)
	bundle := publishDevelopmentFixture(t, rt, target)
	b.Development = &DevelopmentBinding{GitRepository: repo, IntegrationGitTarget: target, WorktreeRoot: t.TempDir(), Stage: flow.DevelopmentImplement}
	q := developmentClaim(t, rt, "unsealed-submission", developmentResources(bundle, b.Development.WorktreeRoot, repo, target.RepositoryRefKey))
	if _, err := rt.database.Exec(`CREATE TRIGGER reject_seal BEFORE INSERT ON studio_implementation_submissions BEGIN SELECT RAISE(ABORT,'pre-preservation failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := executeDevelopmentResult(context.Background(), rt, q, b); err == nil {
		t.Fatal("seal failure was not observed")
	}
	var before int
	if err := rt.database.QueryRow(`SELECT count(*) FROM studio_http_intents`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	reopenDevelopmentFlow(t, rt)
	if err := rt.agents.reconcileExecutionOperations(t.Context(), q.Project, nil); err != nil {
		t.Fatal(err)
	}
	var state string
	if err := rt.database.QueryRow(`SELECT state FROM flow_execution_operations WHERE run_id=? AND operation_id='seal-submission'`, q.RunID).Scan(&state); err != nil || state != "settled" {
		t.Fatal("absent durable boundary not reconciled", state, err)
	}
	var after, seals, checkpoints int
	if err := rt.database.QueryRow(`SELECT count(*) FROM studio_http_intents`).Scan(&after); err != nil || after != before {
		t.Fatal("negative observation repeated model work", before, after, err)
	}
	if err := rt.database.QueryRow(`SELECT count(*) FROM studio_implementation_submissions`).Scan(&seals); err != nil || seals != 0 {
		t.Fatal("negative observation fabricated seal", seals, err)
	}
	if err := rt.database.QueryRow(`SELECT count(*) FROM flow_completion_checkpoints WHERE source_execution=?`, q.RunID).Scan(&checkpoints); err != nil || checkpoints != 0 {
		t.Fatal("negative observation advanced completion", checkpoints, err)
	}
}
