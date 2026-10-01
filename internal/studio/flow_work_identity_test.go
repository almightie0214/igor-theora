package studio

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func longFlowWorkIdentity(stage string) string {
	return strings.Repeat(strings.Repeat("a", 64)+"-", 4) + stage
}

func setWorkIdentity(t *testing.T, q *WorkExecutionRequest, identity string) {
	t.Helper()
	q.WorkUnit = identity
	q.Material = cloneTaskMaterial(q.Material)
	q.Material.WorkUnit, _ = json.Marshal(map[string]string{"ID": identity})
	q.TaskGraph = json.RawMessage(`{"ID":"tasks","Revision":1}`)
}

func TestLongFlowWorkIdentityCaptureAdmissionAndRecovery(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "work-identity.sqlite"))
	c := manifestFixture(t, s)
	setWorkIdentity(t, c.Origin.WorkExecution, longFlowWorkIdentity("implement"))
	q, err := CaptureWorkExecutionRequest(*c.Origin.WorkExecution)
	if err != nil {
		t.Fatal("Flow work identity rejected during capture", err)
	}
	c.Origin.WorkExecution = &q
	m, err := admitSessionFixture(s, t.Context(), c)
	if err != nil {
		t.Fatal("Flow work identity rejected during admission", err)
	}
	stored, err := s.WorkExecutionManifest(t.Context(), q.Project, q.RunID)
	if err != nil || stored.Admission.Origin.WorkExecution.WorkUnit != q.WorkUnit {
		t.Fatal("admission changed owner identity", err)
	}
	recovery := recoveryBinding(q)
	evidence, err := s.QueryWorkRecovery(t.Context(), recovery)
	if err != nil || !evidence.FreshEligible {
		t.Fatal("long source identity rejected by recovery", evidence, err)
	}
	next := recoveryCommand(t, m, c.Crew)
	setWorkIdentity(t, next.Origin.WorkExecution, longFlowWorkIdentity("fresh-implement"))
	prepareFreshRecoverySession(t, s, &next)
	restarted, err := s.AdmitFreshWork(t.Context(), next)
	if err != nil {
		t.Fatal("fresh admission lost long recovery lineage", err)
	}
	if restarted.Admission.Origin.WorkExecution.FreshRecovery.SourceWorkUnit != q.WorkUnit {
		t.Fatal("recovery shortened source identity")
	}
}

func TestFlowWorkIdentityPreservesTextIntegrityAndLocalKeyLimits(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "identity-validation.sqlite"))
	c := manifestFixture(t, s)
	for _, invalid := range []string{"", " padded", "padded ", "line\nfeed", "carriage\rreturn", "zero\x00byte", string([]byte{0xff})} {
		q := *c.Origin.WorkExecution
		setWorkIdentity(t, &q, invalid)
		if _, err := CaptureWorkExecutionRequest(q); !errors.Is(err, ErrConflict) {
			t.Fatalf("invalid work identity %q accepted: %v", invalid, err)
		}
		binding := recoveryBinding(q)
		if err := validateWorkRecoveryBinding(binding); !errors.Is(err, ErrConflict) {
			t.Fatalf("invalid recovery identity %q accepted: %v", invalid, err)
		}
	}
	q := *c.Origin.WorkExecution
	setWorkIdentity(t, &q, longFlowWorkIdentity("implement"))
	q.SelectedSession = strings.Repeat("k", 256)
	if _, err := CaptureWorkExecutionRequest(q); err != nil {
		t.Fatal("bounded Session rejected", err)
	}
	q.SelectedSession += "k"
	if _, err := CaptureWorkExecutionRequest(q); !errors.Is(err, ErrConflict) {
		t.Fatal("Studio key limit widened", err)
	}
	if validKey(longFlowWorkIdentity("command")) {
		t.Fatal("Studio-owned key accepted an unbounded command")
	}
}

func TestLongFlowWorkIdentityWorkspaceCaptureAndCandidate(t *testing.T) {
	command, lease := worktreeFixture(t)
	command.Origin.WorkUnit = longFlowWorkIdentity("implement")
	w, err := AllocateWorktree(t.Context(), command, lease)
	if err != nil {
		t.Fatal("worktree rejected Flow work identity", err)
	}
	observed, err := ObserveWorkspaceOperation(t.Context(), workspaceOperationCommand(w))
	if err != nil || observed.State != WorkspaceOperationCompleted {
		t.Fatal("workspace observation lost owner identity", observed, err)
	}
	reopened, err := AllocateWorktree(t.Context(), command, lease)
	if err != nil || reopened != w {
		t.Fatal("workspace replay changed owner identity", err)
	}
	capture := ImplementationCommand{Worktree: w, Commit: w.BaseCommit, SourceAgentRun: "source-agent", Finalization: ImplementationFinalization{WorkUnit: longFlowWorkIdentity("finalize"), RunID: "finalize-run", Epoch: 1}}
	reference, err := CaptureImplementation(t.Context(), capture, lease)
	if err != nil {
		t.Fatal("capture rejected finalization identity", err)
	}
	artifact, err := ReadImplementation(t.Context(), w.GitRepository, reference)
	if err != nil || artifact.Provenance.WorkUnit != command.Origin.WorkUnit || artifact.Provenance.FinalizationWorkUnit != capture.Finalization.WorkUnit {
		t.Fatal("implementation provenance changed", artifact.Provenance, err)
	}
	assertLongWorkCandidate(t, capture, reference, lease)
}

func assertLongWorkCandidate(t *testing.T, capture ImplementationCommand, reference ImplementationReference, lease WorktreeLeasePort) {
	t.Helper()
	w := capture.Worktree
	origin := w.Origin
	origin.WorkUnit, origin.RunID, origin.ClaimToken = longFlowWorkIdentity("prepare"), "prepare-run", "prepare-claim"
	branch := strings.TrimSpace(worktreeGit(t, w.GitRepository, "symbolic-ref", "HEAD"))
	command := CandidateCommand{Workspace: WorktreeCommand{Origin: origin, GitRepository: w.GitRepository, Root: candidateTempDir(t), BaseCommit: w.BaseCommit}, IntegrationBranchRef: branch, IntegrationGitTarget: candidateTargetFixture(t, w.GitRepository, branch), Implementation: reference, Strategy: CandidateStrategy}
	prepared, err := PrepareCandidate(t.Context(), command, lease)
	if err != nil {
		t.Fatal("candidate preparation rejected work identity", prepared, err)
	}
	candidate, err := ReadCandidate(t.Context(), w.GitRepository, prepared)
	if err != nil || candidate.Preparation.WorkUnit != origin.WorkUnit {
		t.Fatal("candidate provenance changed", err)
	}
}

func TestLongFlowWorkIdentityFinalizationRecovery(t *testing.T) {
	s, w, m, result, lease := submissionResultSourceFixture(t, nil)
	submission, err := s.SealImplementationSubmission(t.Context(), m, w, result, "implement", lease)
	if err != nil {
		t.Fatal(err)
	}
	finalization := ImplementationFinalization{WorkUnit: longFlowWorkIdentity("finalize"), RunID: "long-work-finalization", Epoch: 2}
	recovery := ImplementationRecoveryCommand{Worktree: w, Submission: submission, Finalization: finalization}
	if _, err = s.BeginImplementationFinalization(t.Context(), submission, finalization); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ObserveImplementationRecovery(t.Context(), recovery); err != nil {
		t.Fatal("recovery rejected original finalization work identity", err)
	}
	completed, err := s.CompleteImplementationRecovery(t.Context(), recovery, lease)
	if err != nil {
		t.Fatal("original finalization could not complete", err)
	}
	replay, err := s.CompleteImplementationRecovery(t.Context(), recovery, WorktreeLeasePort{})
	if err != nil || !replay.Replayed || replay.Reference != completed.Reference || replay.FinalizationWorkUnit != finalization.WorkUnit {
		t.Fatal("finalization replay changed owner identity", replay, err)
	}
}
