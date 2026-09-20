//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestProjectPublicationReceiptReconcilesOnWake(t *testing.T) {
	f := productPipelineFixture(t)
	const failure = "publication confirmation fault after local ref update"
	if _, err := f.server.runtime.database.Exec(`CREATE TRIGGER publication_confirmation_fault
BEFORE INSERT ON flow_receipts WHEN NEW.command_id LIKE 'development-confirm-%'
BEGIN SELECT RAISE(ABORT,'publication confirmation fault after local ref update'); END`); err != nil {
		t.Fatal(err)
	}
	registerGateRecoveryTask(t, f)
	intent := waitProductPublicationFault(t, f, failure)
	if head := developmentGit(t, f.target.GitRepository, "rev-parse", f.target.BranchRef); head != intent.Candidate.Binding.Commit {
		t.Fatal("fault preceded the actual local publication", head)
	}
	assertPublicationAcceptedOnce(t, f, intent, 0)
	before := publicationPreservedSnapshot(t, f, intent)
	if err := f.server.Close(); err != nil {
		t.Fatal(err)
	}
	reopenProductGateFixture(t, f)
	// A fresh publication would be refused by this foreign checkout fence.
	// It supplies no settlement evidence and recovery must leave it untouched.
	fence := filepath.Join(f.target.GitRepository, "worktrees")
	file, err := os.OpenFile(fence, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	fenceBytes := []byte("foreign checkout fence: preserve during receipt observation\n")
	if _, err = file.Write(fenceBytes); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err = file.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = f.server.runtime.database.Exec(`DROP TRIGGER publication_confirmation_fault`); err != nil {
		t.Fatal(err)
	}
	wakePublicationSession(t, f)
	waitProductCompletion(t, f, f.bundle)
	assertPublicationAcceptedOnce(t, f, intent, 1)
	if after := publicationPreservedSnapshot(t, f, intent); !reflect.DeepEqual(before, after) {
		t.Fatal("publication recovery changed original evidence or repeated an effect", before, after)
	}
	var receipt []byte
	if err := f.server.runtime.database.QueryRow(`SELECT evidence FROM flow_integration_settlements WHERE intent=?`, intent.Identity).Scan(&receipt); err != nil {
		t.Fatal(err)
	}
	wakePublicationSession(t, f)
	assertPublicationAcceptedOnce(t, f, intent, 1)
	var replay []byte
	if err := f.server.runtime.database.QueryRow(`SELECT evidence FROM flow_integration_settlements WHERE intent=?`, intent.Identity).Scan(&replay); err != nil || !bytes.Equal(receipt, replay) {
		t.Fatal("duplicate wake rewrote the publication receipt", err)
	}
	if after := publicationPreservedSnapshot(t, f, intent); !reflect.DeepEqual(before, after) {
		t.Fatal("duplicate wake changed evidence or usage")
	}
	if raw, err := os.ReadFile(fence); err != nil || !bytes.Equal(raw, fenceBytes) {
		t.Fatal("receipt observation modified a foreign checkout fence", err)
	}
	t.Log("actual local ref update -> Flow confirmation rollback -> owner close/reopen -> typed session wake -> one original publication acceptance; original intent/result/admission, Git refs/objects, Gate receipt, model/Tool counts and cumulative usage unchanged")
}

func waitProductPublicationFault(t *testing.T, f *sessionFixture, failure string) flow.IntegrationIntent {
	t.Helper()
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		pending, err := f.server.runtime.root.flow.PendingIntegrationIntents(t.Context(), "project")
		if err != nil {
			t.Fatal(err)
		}
		observation := f.server.development.observe()
		if len(pending) == 1 && observation.Active == 0 && strings.Contains(observation.LastError+observation.AdmissionError, failure) {
			return pending[0]
		}
		time.Sleep(50 * time.Millisecond)
	}
	logProductCompletionDiagnostics(t, f, f.bundle)
	t.Fatal("publication did not reach the injected owner boundary", failure)
	return flow.IntegrationIntent{}
}

// A completed scope has no new claim to receipt. Await the actual session's
// completed projection; the caller separately checks the durable acceptance.
func wakePublicationSession(t *testing.T, f *sessionFixture) {
	t.Helper()
	f.api(t, "/api/development/wake", sessionWakeCommand{Project: "project"}, nil)
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		observation := f.server.development.observe()
		if observation.Active == 0 && observation.Reason == "scope_complete" {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("wake did not reach completed scope", f.server.development.observe())
}

func assertPublicationAcceptedOnce(t *testing.T, f *sessionFixture, intent flow.IntegrationIntent, want int) {
	t.Helper()
	var settlements, receipts, artifacts int
	if err := f.server.runtime.database.QueryRow(`SELECT
(SELECT count(*) FROM flow_integration_settlements WHERE intent=? AND outcome='ref_confirmed'),
(SELECT count(*) FROM flow_receipts WHERE command_id=?),
(SELECT count(*) FROM flow_artifacts WHERE producer_run_id=? AND output_port='publication')`, intent.Identity, "development-confirm-"+intent.Identity, intent.Request.RunID).Scan(&settlements, &receipts, &artifacts); err != nil || settlements != want || receipts != want || artifacts != want {
		t.Fatal("publication acceptance was partial, absent or duplicated", settlements, receipts, artifacts, want, err)
	}
	if want == 0 {
		return
	}
	var raw []byte
	if err := f.server.runtime.database.QueryRow(`SELECT evidence FROM flow_integration_settlements WHERE intent=?`, intent.Identity).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var accepted flow.IntegrationConfirmationReceipt
	if err := json.Unmarshal(raw, &accepted); err != nil {
		t.Fatal(err)
	}
	q := intent.Request
	if accepted.Evidence.RunID != q.RunID || accepted.Evidence.Epoch != q.Epoch || accepted.Evidence.ClaimToken != q.ClaimToken || accepted.Evidence.Binding != intent.Candidate.Binding || accepted.Artifacts["publication"].ProducerRun != q.RunID {
		t.Fatal("confirmation replaced the original request or reviewed candidate", accepted)
	}
}

type publicationPreservedEvidence struct {
	Intent, Result, ResultDigest, AdmissionReceipt, Gate []byte
	Records                                              map[string]string
	Counts                                               map[string]int
	SourceRefs, TargetRefs, SourceObjects, TargetObjects string
}

func publicationPreservedSnapshot(t *testing.T, f *sessionFixture, intent flow.IntegrationIntent) publicationPreservedEvidence {
	t.Helper()
	e := publicationPreservedEvidence{Records: map[string]string{}, Counts: map[string]int{}}
	q := intent.Request
	if err := f.server.runtime.database.QueryRow(`SELECT i.evidence,r.result,r.result_digest,c.result_identity
FROM flow_integration_intents i JOIN flow_runs r ON r.project=i.project AND r.id=i.run_id
JOIN flow_receipts c ON c.project=i.project AND c.command_id='development-publish-'||r.id
WHERE i.identity=?`, intent.Identity).Scan(&e.Intent, &e.Result, &e.ResultDigest, &e.AdmissionReceipt); err != nil {
		t.Fatal(err)
	}
	queries := map[string]string{
		"budgets":       `SELECT json_group_array(json_array(identity,head,hex(summary))) FROM (SELECT * FROM studio_budget_accounts ORDER BY identity)`,
		"admissions":    `SELECT json_group_array(json_array(run_id,hex(admission))) FROM (SELECT * FROM studio_runs ORDER BY run_id)`,
		"operations":    `SELECT json_group_array(json_array(run_id,operation_id,effect_key,state,hex(claim))) FROM (SELECT * FROM flow_execution_operations ORDER BY run_id,operation_id)`,
		"finalizations": `SELECT json_group_array(json_array(finalization_run,state,hex(receipt))) FROM (SELECT * FROM studio_implementation_finalizations ORDER BY finalization_run)`,
	}
	for name, query := range queries {
		var raw string
		if err := f.server.runtime.database.QueryRow(query).Scan(&raw); err != nil {
			t.Fatal(name, err)
		}
		e.Records[name] = raw
	}
	var artifacts string
	if err := f.server.runtime.database.QueryRow(`SELECT json_group_array(json_array(id,producer_run_id,output_port,content_type,hex(digest),hex(payload)))
FROM (SELECT * FROM flow_artifacts WHERE producer_run_id!=? ORDER BY id)`, q.RunID).Scan(&artifacts); err != nil {
		t.Fatal(err)
	}
	e.Records["original-artifacts"] = artifacts
	for _, table := range []string{"flow_runs", "studio_runs", "studio_http_intents", "studio_http_responses", "studio_tool_calls", "studio_process_calls", "studio_implementation_submissions", "studio_implementation_finalizations"} {
		var count int
		if err := f.server.runtime.database.QueryRow(`SELECT count(*) FROM ` + table).Scan(&count); err != nil {
			t.Fatal(table, err)
		}
		e.Counts[table] = count
	}
	var err error
	e.Gate, err = os.ReadFile(intent.Candidate.Binding.Gate.Path)
	if err != nil {
		t.Fatal(err)
	}
	repo := f.session.API.Development.GitRepository
	e.SourceRefs = developmentGit(t, repo, "for-each-ref", "--format=%(refname) %(objectname)")
	e.TargetRefs = developmentGit(t, f.target.GitRepository, "for-each-ref", "--format=%(refname) %(objectname)")
	e.SourceObjects = developmentGit(t, repo, "cat-file", "--batch-all-objects", "--batch-check=%(objectname) %(objecttype)")
	e.TargetObjects = developmentGit(t, f.target.GitRepository, "cat-file", "--batch-all-objects", "--batch-check=%(objectname) %(objecttype)")
	return e
}

func TestParallelPublicationReceiptReconcilesBeforeAdmission(t *testing.T) {
	rt, b, admission, candidate, base := pendingPublicationFixture(t)
	repo, target := b.Development.GitRepository, b.Development.IntegrationGitTarget
	if _, err := PublishAdmittedIntegration(t.Context(), &admission, repo, target); err != nil {
		t.Fatal(err)
	}
	config := resolvedTestConfig(t, filepath.Dir(rt.lease.file.Name()))
	if err := rt.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := openRuntime(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	q := admission.Intent.Request
	command := flow.DispatchCommand{Claim: flow.ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "parallel-invalid-pin"}, Concurrency: 1}
	bad := b
	development := *b.Development
	bad.Development = &development
	bad.Development.IntegrationGitTarget.Identity = "foreign-repository-identity"
	if batch, err := reopened.agents.DispatchReady(t.Context(), command, map[flow.NodeID]AgentBinding{q.Node: bad}); err == nil || errors.Is(err, flow.ErrIntegrationReconciliationRequired) || batch != nil {
		t.Fatal("invalid target was hidden as an ordinary unconfirmed ref", batch, err)
	}
	command.Claim.CommandID = "parallel-conflicting-targets"
	if batch, err := reopened.agents.DispatchReady(t.Context(), command, map[flow.NodeID]AgentBinding{q.Node: b, "implement": bad}); !errors.Is(err, studio.ErrConflict) || batch != nil {
		t.Fatal("conflicting Task targets selected by map iteration", batch, err)
	}
	command.Claim.CommandID = "parallel-publication-recovery"
	batch, err := reopened.agents.DispatchReady(t.Context(), command, map[flow.NodeID]AgentBinding{q.Node: b, "unrelated-node": bad})
	if err != nil {
		t.Fatal(err)
	}
	batch.Wait()
	if len(batch.Runs) != 0 {
		t.Fatal("publication receipt replay admitted replacement work", batch.Runs)
	}
	assertDevelopmentPublished(t, reopened, repo, base, target, candidate)
}

func TestProjectPublicationUnconfirmedRefAllowsUnrelatedWork(t *testing.T) {
	f := productPipelineFixture(t)
	const failure = "publication stopped after intent before Git"
	if _, err := f.server.runtime.database.Exec(`CREATE TRIGGER publication_dispatch_fault
BEFORE INSERT ON flow_execution_operations WHEN NEW.operation_id='publish'
BEGIN SELECT RAISE(ABORT,'publication stopped after intent before Git'); END`); err != nil {
		t.Fatal(err)
	}
	registerGateRecoveryTask(t, f)
	intent := waitProductPublicationFault(t, f, failure)
	var before []byte
	if err := f.server.runtime.database.QueryRow(`SELECT evidence FROM flow_integration_intents WHERE identity=?`, intent.Identity).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if err := f.server.Close(); err != nil {
		t.Fatal(err)
	}
	reopenProductGateFixture(t, f)
	if _, err := f.server.runtime.database.Exec(`DROP TRIGGER publication_dispatch_fault`); err != nil {
		t.Fatal(err)
	}
	draft := GoalDraft{Project: "project", RegistrationKey: strings.Repeat("91", 32), Title: "Unrelated work", Template: "development", Tasks: []GoalDraftTask{{Title: "independent", Content: "write another independent source record"}}}
	f.api(t, "/api/authoring/publish", draft, nil)
	var preview flow.ExecutionScopePreview
	f.api(t, "/api/flow/scope/preview", localScopePreview{Project: "project", Selection: flow.ExecutionScopeSelection{Mode: flow.ScopeProject}}, &preview)
	f.api(t, "/api/flow/scope/approve", localScopeApproval{Project: "project", CommandID: "include-independent", Selection: preview.Selection, ExpectedScopeRevision: preview.ScopeRevision, ExpectedGraphs: preview.Graphs, PreviewDigest: preview.CandidateDigest}, nil)
	var tasks flow.TaskListProjection
	f.api(t, "/api/flow/tasks/query", localQuery{Project: "project"}, &tasks)
	var other flow.GoalBundle
	for _, goal := range tasks.Goals {
		if goal.Bundle.ID != intent.Request.Goal {
			other = goal.Bundle
		}
	}
	if other.ID == "" {
		t.Fatal("independent authored Goal missing")
	}
	f.api(t, "/api/development/wake", sessionWakeCommand{Project: "project"}, nil)
	waitUnrelatedPublicationWork(t, f, other)
	assertPublicationAcceptedOnce(t, f, intent, 0)
	pending, err := f.server.runtime.root.flow.PendingIntegrationIntents(t.Context(), "project")
	if err != nil || len(pending) != 1 || !reflect.DeepEqual(pending[0], intent) {
		t.Fatal("unknown publication intent was cleared or changed", pending, err)
	}
	var after []byte
	if err := f.server.runtime.database.QueryRow(`SELECT evidence FROM flow_integration_intents WHERE identity=?`, intent.Identity).Scan(&after); err != nil || !bytes.Equal(before, after) {
		t.Fatal("original unknown intent bytes changed", err)
	}
	if head := developmentGit(t, f.target.GitRepository, "rev-parse", f.target.BranchRef); head != intent.Candidate.Binding.Head {
		t.Fatal("unknown publication was reissued", head)
	}
	t.Log("ordinary wake retained the unconfirmed target and original intent while independent model/finalizer work completed")
}

func waitUnrelatedPublicationWork(t *testing.T, f *sessionFixture, bundle flow.GoalBundle) {
	t.Helper()
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		state, err := f.server.runtime.root.flow.QueryRuntime(t.Context(), "project", bundle.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, node := range state.Snapshot.Bundle.Tasks[0].Graph.Development.Nodes {
			if node.Stage == flow.DevelopmentFinalize && state.Snapshot.Nodes[node.ID].State == flow.NodeSucceeded {
				return
			}
		}
		observation := f.server.development.observe()
		if observation.AdmissionError != "" {
			t.Fatal("pending target became a project-wide admission failure", observation.AdmissionError)
		}
		time.Sleep(30 * time.Millisecond)
	}
	logProductCompletionDiagnostics(t, f, bundle)
	t.Fatalf("unrelated work in %s did not complete its model/finalizer stages", bundle.ID)
}
