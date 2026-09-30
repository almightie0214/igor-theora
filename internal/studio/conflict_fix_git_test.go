package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type conflictGitFixture struct {
	Fix       FixCommand
	Workspace WorktreeReceipt
	Lease     WorktreeLeasePort
}

func conflictGitAdmission(t *testing.T, mode string, implementation ImplementationCommand, proposal []byte) (*Store, conflictGitFixture, RunManifest, LoopResult) {
	t.Helper()
	ctx := context.Background()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "repair.sqlite"))
	admission := manifestFixture(t, s)
	admission.Crew = fixTestCrew(t, admission.Crew, "implementer")
	w := implementation.Worktree
	admission.Execution.Workspace = w.Path
	q := admission.Origin.WorkExecution
	q.Task, q.WorkUnit, q.RunID = w.Origin.Task, w.Origin.WorkUnit, w.Origin.RunID
	q.Material.WorkUnit, _ = json.Marshal(map[string]string{"ID": q.WorkUnit})
	old, err := admitSessionFixture(s, ctx, admission)
	if err != nil {
		t.Fatal(err)
	}
	terminal, _, err := s.beginLoop(ctx, LoopCommand{Run: old.ID, Lane: old.Admission.Lane})
	if err != nil {
		t.Fatal(err)
	}
	terminal.Run, terminal.ManifestDigest, terminal.Outcome = old.ID, old.Digest, "submitted"
	terminal.Progress = ProgressCheckpoint{Report: "private resolver context"}
	terminal.Budget.InputTokens = 123
	if err = s.recordBudget(ctx, old.ID, *terminal.Budget); err != nil {
		t.Fatal(err)
	}
	terminal.Budget.Checkpoint, terminal.Budget.CheckpointRun = terminal.Progress, old.ID
	if err = s.saveLoop(ctx, &terminal); err != nil {
		t.Fatal(err)
	}
	if mode == "isolated_fixer" {
		admission.Crew = fixTestCrew(t, admission.Crew, "fixer")
	}
	next := *q
	next.WorkUnit, next.RunID = "fix", "fix-run"
	implementation.SourceAgentRun = old.ID
	implementationRef, err := CaptureImplementation(ctx, implementation, WorktreeLeasePort{Validate: func(context.Context, WorktreeOrigin, string) error { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(implementationRef)
	next.Material = &TaskMaterial{GoalObjective: "goal", TaskObjective: "resolve conflict", Inputs: map[string]InputMaterial{}}
	assignment := FixAssignmentMaterial{Mode: mode, Round: 2, Conflict: &FixAssignmentConflictSource{Source: "prepare-run", Incident: "incident", Notification: "notification", AnalysisRun: "analysis", ProposalArtifact: "proposal", ProposalDigest: sha256.Sum256(proposal)}}
	assignment.Lineage.Project, assignment.Lineage.Goal, assignment.Lineage.Task = next.Project, next.Goal, next.Task
	assignment.Lineage.SourceRun, assignment.Lineage.PreviousRun, assignment.Lineage.PreviousExecution = "analysis", string(old.ID), q.RunID
	assignment.Lineage.FinalizationExecution, assignment.Lineage.ImplementationDigest = q.RunID, sha256.Sum256(raw)
	assignmentRaw, _ := json.Marshal(assignment)
	for name, payload := range map[string][]byte{"implementation": raw, "assignment": assignmentRaw} {
		next.Material.Inputs[name] = InputMaterial{Binding: json.RawMessage(`{}`), Payload: payload, Digest: sha256.Sum256(payload)}
	}
	next.Inputs = json.RawMessage(`{"implementation":{},"assignment":{}}`)
	next.Material.WorkUnit, _ = json.Marshal(map[string]any{"ID": next.WorkUnit})
	return s, conflictGitFixture{Fix: FixCommand{Request: next, Crew: admission.Crew, Budget: admission.Budget, Execution: admission.Execution, PreviousLane: old.Admission.Lane}}, old, terminal
}

func TestConflictFixActualResolutionAndFreshCandidate(t *testing.T) {
	for _, mode := range []string{"original_implementer_resume", "isolated_fixer"} {
		t.Run(mode, func(t *testing.T) { testConflictResolution(t, mode) })
	}
}

func testConflictResolution(t *testing.T, mode string) {
	ctx := context.Background()
	candidate, port, implementation := candidateFixture(t, "conflict")
	_, err := PrepareCandidate(ctx, candidate, port)
	var failure *PreparationFailure
	if !errors.As(err, &failure) || failure.Evidence.Kind != "integration_conflict" {
		t.Fatal("missing actual conflict", err)
	}
	proposal, _ := json.Marshal(failure.Evidence)
	s, c, old, terminal := conflictGitAdmission(t, mode, implementation, proposal)
	c.Workspace, c.Lease = implementation.Worktree, port
	if mode == "isolated_fixer" {
		q := c.Fix.Request
		origin := WorktreeOrigin{Project: q.Project, Goal: q.Goal, Task: q.Task, WorkUnit: q.WorkUnit, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}
		c.Workspace, err = AllocateWorktree(ctx, WorktreeCommand{Origin: origin, GitRepository: candidate.Workspace.GitRepository, Root: candidateTempDir(t), BaseCommit: implementation.Commit}, port)
		if err != nil {
			t.Fatal(err)
		}
		c.Fix.Execution.Workspace = c.Workspace.Path
	}
	m := assertConflictAdmission(t, s, c, old, terminal, mode)
	fixed := resolveConflictCheckout(t, s, c, m, candidate.Workspace.BaseCommit, implementation.Commit)
	assertConflictReprepare(t, s, c, candidate, fixed, m)
	assertConflictTerminal(t, s, old, terminal)
}

func assertConflictAdmission(t *testing.T, s *Store, c conflictGitFixture, old RunManifest, terminal LoopResult, mode string) RunManifest {
	t.Helper()
	m := admitConflictFix(t, s, c)
	assertConflictFixIsolation(t, m, old, c, mode)
	assertConflictFixReplay(t, s, c, m)
	next := beginConflictFixContinuation(t, s, m, terminal)
	completeConflictFixLoop(t, s, m, &next)
	return m
}

func admitConflictFix(t *testing.T, s *Store, c conflictGitFixture) RunManifest {
	t.Helper()
	m, err := s.AdmitFix(context.Background(), c.Fix)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func assertConflictFixIsolation(t *testing.T, m, old RunManifest, c conflictGitFixture, mode string) {
	t.Helper()
	same := m.Admission.Lane == old.Admission.Lane
	if m.ID == old.ID || m.Admission.Fix == nil || m.Admission.Fix.Mode != mode || same != (mode == "original_implementer_resume") || (len(m.Admission.Origin.WorkExecution.Checkpoint) > 0) != same {
		t.Fatal("generic Fix Run/Lane isolation")
	}
	if m.Admission.Execution.Workspace != c.Workspace.Path || (m.Admission.Execution.Workspace == old.Admission.Execution.Workspace) != same {
		t.Fatal("generic Fix workspace isolation")
	}
	if m.Admission.Fix.AssignmentDigest != c.Fix.Request.Material.Inputs["assignment"].Digest {
		t.Fatal("Fix admission did not bind the real assignment artifact", m.Admission.Fix)
	}
}

func assertConflictFixReplay(t *testing.T, s *Store, c conflictGitFixture, m RunManifest) {
	t.Helper()
	ctx := context.Background()
	reopened, err := OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	again, err := reopened.AdmitFix(ctx, c.Fix)
	if err != nil || !reflect.DeepEqual(m, again) {
		t.Fatal("reopen replay", err)
	}
}

func beginConflictFixContinuation(t *testing.T, s *Store, m RunManifest, terminal LoopResult) LoopResult {
	t.Helper()
	next, _, err := s.beginLoop(context.Background(), LoopCommand{Run: m.ID, Lane: m.Admission.Lane})
	if err != nil || next.Budget.InputTokens != 123 || next.Budget.Identity != terminal.Budget.Identity {
		t.Fatal("budget reset", next.Budget, err)
	}
	return next
}

func completeConflictFixLoop(t *testing.T, s *Store, m RunManifest, next *LoopResult) {
	t.Helper()
	ctx := context.Background()
	output := &LoopOutput{Contract: "implementation_result", Summary: "resolved authenticated conflict", Reference: "fresh implementation"}
	if err := s.validateCorrectionSubmission(ctx, m.Admission.Lane, m.ID, output); err != nil {
		t.Fatal("conflict proposal was treated as admitted Review findings", err)
	}
	next.Run, next.ManifestDigest, next.Outcome, next.Output = m.ID, m.Digest, "completed", output
	next.Progress = ProgressCheckpoint{Step: 1, Report: "repair checkpoint"}
	if err := s.saveLoop(ctx, next); err != nil {
		t.Fatal(err)
	}
}

func resolveConflictCheckout(t *testing.T, s *Store, c conflictGitFixture, resolver RunManifest, head, oldCommit string) ImplementationReference {
	ctx := context.Background()
	// Deterministic local resolver: merge in the owned repair checkout, resolve the
	// real unmerged file, and commit. No provider or target-ref mutation is used.
	_, err := worktreeCommand(ctx, c.Workspace.Path, "-c", "user.name=fixture", "-c", "user.email=fixture@localhost", "merge", "--no-commit", head)
	if err == nil {
		t.Fatal("expected checkout conflict")
	}
	candidateWrite(t, c.Workspace.Path, "source.txt", "implementation plus target conflict resolved\n")
	candidateCommit(t, c.Workspace.Path)
	commit := strings.TrimSpace(worktreeGit(t, c.Workspace.Path, "rev-parse", "HEAD"))
	command := ImplementationCommand{Worktree: c.Workspace, Commit: commit, SourceAgentRun: resolver.ID, Finalization: ImplementationFinalization{WorkUnit: "finalize", RunID: "finalize-fix-run", Epoch: c.Fix.Request.Epoch}}
	badWorkspace := c.Workspace
	badWorkspace.Owner = "forged"
	if _, err := s.CaptureFixImplementation(ctx, resolver, badWorkspace, command, c.Lease); err == nil {
		t.Fatal("generic Fix capture accepted forged workspace ownership")
	}
	fixed, err := s.CaptureFixImplementation(ctx, resolver, c.Workspace, command, c.Lease)
	if err != nil {
		t.Fatal(err)
	}
	captured, err := ReadImplementation(ctx, c.Workspace.GitRepository, fixed)
	if err != nil || captured.Provenance.RunID != c.Fix.Request.RunID || captured.Provenance.WorkUnit != c.Fix.Request.WorkUnit || captured.Provenance.SourceAgentRun != resolver.ID || captured.Provenance.FinalizationRunID != command.Finalization.RunID || captured.Provenance.WorktreeOwner != c.Workspace.Owner || captured.Commit == oldCommit || captured.Corrections != nil {
		t.Fatal("stale implementation lineage", err)
	}
	return fixed
}

func assertConflictReprepare(t *testing.T, s *Store, c conflictGitFixture, candidate CandidateCommand, fixed ImplementationReference, resolver RunManifest) {
	ctx := context.Background()
	candidateWrite(t, candidate.Workspace.GitRepository, "latest.txt", "head advanced during repair\n")
	candidateWrite(t, candidate.Workspace.GitRepository, "go.mod", "module fixture\n\ngo 1.26\n")
	copyGateChecker(t, candidate.Workspace.GitRepository)
	candidateCommit(t, candidate.Workspace.GitRepository)
	candidate.Workspace.BaseCommit = strings.TrimSpace(worktreeGit(t, candidate.Workspace.GitRepository, "rev-parse", "HEAD"))
	candidate.Workspace.Origin.RunID = "reprepare-run"
	candidate.Workspace.Root = candidateTempDir(t)
	candidate.Implementation = fixed
	candidate.IntegrationGitTarget = candidateTargetFixture(t, candidate.Workspace.GitRepository, candidate.IntegrationBranchRef)
	ref, err := PrepareCandidate(ctx, candidate, c.Lease)
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := ReadCandidate(ctx, candidate.Workspace.GitRepository, ref)
	if err != nil || prepared.Head != candidate.Workspace.BaseCommit || prepared.Implementation != fixed {
		t.Fatal("not freshly prepared", err)
	}
	if got := worktreeGit(t, candidate.Workspace.GitRepository, "show", prepared.Commit+":source.txt"); !strings.Contains(got, "resolved") {
		t.Fatal("resolution lost")
	}
	if got := strings.TrimSpace(worktreeGit(t, candidate.Workspace.GitRepository, "rev-parse", candidate.IntegrationBranchRef)); got != prepared.Head {
		t.Fatal("repair published without review")
	}
	assertConflictIndependentReview(t, s, c, candidate, ref, resolver)
}

func assertConflictTerminal(t *testing.T, s *Store, old RunManifest, terminal LoopResult) {
	ctx := context.Background()
	stored, err := s.Manifest(ctx, old.Admission.Lane, old.ID)
	if err != nil || !reflect.DeepEqual(stored, old) {
		t.Fatal("terminal manifest changed", err)
	}
	var raw []byte
	if err = s.db.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, old.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var result LoopResult
	if json.Unmarshal(raw, &result) != nil || !reflect.DeepEqual(result, terminal) {
		t.Fatal("terminal result changed")
	}
}
