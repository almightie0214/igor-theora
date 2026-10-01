//go:build theora_fixture && windows

package bridge

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func lateSubmissionScopeRejection(t *testing.T) (*bridgeRuntime, flow.ExecutionRequest, string, studio.RunManifest, studio.WorktreeReceipt, studio.LoopResult, error) {
	rt, b := developmentRuntimeFixture(t)
	repo, _, target := developmentRepository(t)
	bundle := publishDevelopmentFixture(t, rt, target)
	b.Development = &DevelopmentBinding{GitRepository: repo, IntegrationGitTarget: target, WorktreeRoot: t.TempDir(), Stage: flow.DevelopmentImplement}
	contract, _ := flow.DevelopmentContract(flow.DevelopmentImplement)
	b.Output, b.Outcome = contract.Outputs[0], string(contract.Outcomes[0])
	q := developmentClaim(t, rt, "submission-preflight", developmentResources(bundle, b.Development.WorktreeRoot, repo, target.RepositoryRefKey))
	material, err := rt.agents.developmentMaterial(t.Context(), q, b)
	if err != nil {
		t.Fatal(err)
	}
	m, w, authority, err := rt.agents.developmentModelScope(t.Context(), q, b, material)
	if err != nil {
		t.Fatal(err)
	}
	authority = rt.agents.bindToolEffectAuthority(q, b, authority)
	result, err := rt.agents.executeDevelopmentLoop(t.Context(), q, m, w, studio.LoopCommand{Lane: m.Admission.Lane, Run: m.ID, MaxOutputTokens: b.MaxOutputTokens, Progress: b.Progress, ProcessAuthority: authority})
	if err != nil || result.Output == nil {
		t.Fatal("normal model output did not finish", result.Outcome, err)
	}
	if err := os.WriteFile(filepath.Join(w.Path, "required.go"), []byte("package required\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cause := rt.agents.store.ValidateImplementationSubmissionScope(t.Context(), m, w, result, string(flow.DevelopmentImplement), rt.agents.developmentLease(q, w.Origin))
	if !errors.Is(cause, studio.ErrSubmissionNotStarted) {
		t.Fatal("scope rejection lacks owner no-start evidence", cause)
	}
	return rt, q, repo, m, w, result, cause
}

func TestSubmissionNoStartPreservesIndependentStudioToolUnknown(t *testing.T) {
	rt, q, _, m, _, _, cause := lateSubmissionScopeRejection(t)
	receipt, err := json.Marshal(studio.ToolResult{Run: m.ID, Invocation: "independent", Call: "unknown", Status: studio.ToolEffectUnknown})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rt.database.Exec("INSERT INTO studio_process_calls(run_id,call_id,receipt) VALUES(?,?,?)", m.ID, "unknown", receipt); err != nil {
		t.Fatal(err)
	}
	command := rt.agents.developmentFailureCommand(t.Context(), q, flow.DevelopmentImplement, agentResultCommand(q, m), cause)
	if command.Class != "effect_unknown" || command.EffectState != "unknown" {
		t.Fatal("no-start evidence cleared an independent Studio Tool effect", command.Class, command.EffectState)
	}
}

func TestDevelopmentSubmissionPreflightDoesNotInventUnknownEffect(t *testing.T) {
	rt, q, repo, m, w, result, cause := lateSubmissionScopeRejection(t)
	command := rt.agents.developmentFailureCommand(t.Context(), q, flow.DevelopmentImplement, agentResultCommand(q, m), cause)
	if command.Class != "parked" || command.EffectState != "settled" || command.Reason != "submission_not_started" {
		t.Fatal("pre-effect rejection invented an unknown effect", command.Class, command.EffectState, command.Reason)
	}
	var seals, operations int
	if err := rt.database.QueryRow(`SELECT count(*) FROM studio_implementation_submissions WHERE source_work_execution=?`, q.RunID).Scan(&seals); err != nil || seals != 0 {
		t.Fatal("scope rejection fabricated a seal", seals, err)
	}
	if err := rt.database.QueryRow(`SELECT count(*) FROM flow_execution_operations WHERE run_id=? AND operation_id='seal-submission'`, q.RunID).Scan(&operations); err != nil || operations != 0 {
		t.Fatal("scope rejection reserved a Git effect", operations, err)
	}
	// Revalidate after reservation as well: a racing scope rejection settles
	// only this proven no-start boundary, without manufacturing a submission.
	cause = rt.agents.withDevelopmentEffect(t.Context(), q, repo, "seal-submission", func() (bool, error) {
		_, err := rt.agents.store.SealImplementationSubmission(t.Context(), m, w, result, string(flow.DevelopmentImplement), rt.agents.developmentLease(q, w.Origin))
		return errors.Is(err, studio.ErrSubmissionNotStarted), err
	})
	command = rt.agents.developmentFailureCommand(t.Context(), q, flow.DevelopmentImplement, agentResultCommand(q, m), cause)
	if command.EffectState != "settled" || command.Reason != "submission_not_started" {
		t.Fatal("reserved no-start boundary became an unknown effect", command.EffectState, command.Reason)
	}
	if acquired, err := rt.root.flow.ReserveExecutionOperation(t.Context(), q, "file-independent", repo); err != nil || !acquired {
		t.Fatal(acquired, err)
	}
	command = rt.agents.developmentFailureCommand(t.Context(), q, flow.DevelopmentImplement, agentResultCommand(q, m), cause)
	if command.Class != "effect_unknown" || command.EffectState != "unknown" {
		t.Fatal("no-start seal cleared an independent unsettled effect", command.Class, command.EffectState)
	}
}
