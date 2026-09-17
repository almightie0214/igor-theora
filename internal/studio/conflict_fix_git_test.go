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

func conflictGitAdmission(t *testing.T, mode string, implementation ImplementationCommand, proposal []byte) (*Store, ConflictFixCommand, RunManifest, LoopResult) {
	t.Helper()
	ctx := context.Background()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "repair.sqlite"))
	admission := manifestFixture(t, s)
	admission.Crew = fixTestCrew(t, admission.Crew, "implementer")
	w := implementation.Worktree
	admission.Execution.Workspace = w.Path
	q := admission.Origin.NodeRun
	q.Task, q.Node, q.RunID = w.Origin.Task, w.Origin.Node, w.Origin.RunID
	q.Material.Node, _ = json.Marshal(map[string]string{"ID": q.Node})
	old, err := s.Admit(ctx, admission)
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
	next.Node, next.RunID = "fix", "fix-run"
	implementationRef, err := CaptureImplementation(ctx, implementation, WorktreeLeasePort{Validate: func(context.Context, WorktreeOrigin, string) error { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(implementationRef)
	next.Material = &TaskMaterial{GoalObjective: "goal", TaskObjective: "resolve conflict", Inputs: map[string]InputMaterial{}}
	for name, payload := range map[string][]byte{"implementation": raw, "assignment": proposal} {
		next.Material.Inputs[name] = InputMaterial{Binding: json.RawMessage(`{}`), Payload: payload, Digest: sha256.Sum256(payload)}
	}
	next.Inputs = json.RawMessage(`{"implementation":{},"assignment":{}}`)
	lineage := map[string]any{"Project": next.Project, "Goal": next.Goal, "Task": next.Task, "SourceRun": "analysis", "PreviousRun": old.ID, "PreviousNodeRun": q.RunID, "FinalizationNodeRun": q.RunID, "ImplementationDigest": sha256.Sum256(raw)}
	next.Material.Node, _ = json.Marshal(map[string]any{"ID": next.Node, "ConflictRepair": map[string]any{"Command": map[string]any{"Project": next.Project, "Goal": next.Goal, "Task": next.Task, "Action": mode, "AnalysisRun": "analysis", "Digest": [32]byte{9}, "ProposalDigest": sha256.Sum256(proposal), "Assignment": map[string]any{"Mode": mode, "Lineage": lineage}}, "Implementation": json.RawMessage(`{}`), "ImplementationDigest": sha256.Sum256(raw)}})
	return s, ConflictFixCommand{Fix: FixCommand{Request: next, Crew: admission.Crew, Budget: admission.Budget, Execution: admission.Execution, PreviousLane: old.Admission.Lane}, SourceAgentRun: old.ID, Finalization: ImplementationFinalization{Node: next.Node, RunID: next.RunID, Epoch: next.Epoch}}, old, terminal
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
		origin := WorktreeOrigin{Project: q.Project, Goal: q.Goal, Task: q.Task, Node: q.Node, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}
		c.Workspace, err = AllocateWorktree(ctx, WorktreeCommand{Origin: origin, GitRepository: candidate.Workspace.GitRepository, Root: candidateTempDir(t), BaseCommit: implementation.Commit}, port)
		if err != nil {
			t.Fatal(err)
		}
		c.Fix.Execution.Workspace = c.Workspace.Path
	}
	m := assertConflictAdmission(t, s, c, old, mode)
	assertConflictParkResume(t, s, c, m)
	fixed := resolveConflictCheckout(t, c, candidate.Workspace.BaseCommit, implementation.Commit)
	assertConflictReprepare(t, s, c, candidate, fixed, m)
	assertConflictTerminal(t, s, old, terminal)
}

func assertConflictAdmission(t *testing.T, s *Store, c ConflictFixCommand, old RunManifest, mode string) RunManifest {
	ctx := context.Background()
	m, err := s.AdmitConflictFix(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	same := m.Admission.Lane == old.Admission.Lane
	if m.ID == old.ID || same != (mode == "original_implementer_resume") || (len(m.Admission.Origin.NodeRun.Checkpoint) > 0) != same {
		t.Fatal("Run/Lane isolation")
	}
	reopened, err := OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	again, err := reopened.AdmitConflictFix(ctx, c)
	if err != nil || !reflect.DeepEqual(m, again) {
		t.Fatal("reopen replay", err)
	}
	next, _, err := s.beginLoop(ctx, LoopCommand{Run: m.ID, Lane: m.Admission.Lane})
	if err != nil || next.Budget.InputTokens != 123 {
		t.Fatal("budget reset", next.Budget, err)
	}
	next.Run, next.ManifestDigest, next.Outcome = m.ID, m.Digest, "parked"
	next.Progress = ProgressCheckpoint{Step: 1, Report: "repair checkpoint"}
	if err = s.saveLoop(ctx, &next); err != nil {
		t.Fatal(err)
	}
	return m
}

func resolveConflictCheckout(t *testing.T, c ConflictFixCommand, head, oldCommit string) ImplementationReference {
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
	fixed, err := CaptureConflictImplementation(ctx, c, commit)
	if err != nil {
		t.Fatal(err)
	}
	captured, err := ReadImplementation(ctx, c.Workspace.GitRepository, fixed)
	if err != nil || captured.Provenance.RunID != c.Fix.Request.RunID || captured.Commit == oldCommit {
		t.Fatal("stale implementation lineage", err)
	}
	return fixed
}

func assertConflictReprepare(t *testing.T, s *Store, c ConflictFixCommand, candidate CandidateCommand, fixed ImplementationReference, resolver RunManifest) {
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
