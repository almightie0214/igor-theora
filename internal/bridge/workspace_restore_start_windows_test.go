//go:build theora_fixture && windows

package bridge

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestProjectStartUsesCheckpointWithoutRepairingOldWorkspace(t *testing.T) {
	var assessments atomic.Int32
	var f *sessionFixture
	f = productPipelineFixture(t, func(r budgetplan.Request) budgetplan.Assessment {
		a := projectAssessment(r, 1000)
		if strings.Contains(string(r.Observation.Evidence), "development.implement") {
			switch assessments.Add(1) {
			case 1:
				return projectAssessment(r, 4)
			case 2:
				preserveRestoreFixtureSource(t, f)
				a.State, a.Remaining, a.Margin = "recovery_required", nil, 0
				a.Correction, a.Recovery = "Continue from retained code.", "Reopen the retained workspace."
			}
		}
		return a
	})
	if _, err := f.server.runtime.database.Exec(`CREATE TRIGGER pause_successor BEFORE INSERT ON flow_executions WHEN EXISTS(SELECT 1 FROM flow_executions prior WHERE prior.project=NEW.project AND prior.workflow_id=NEW.workflow_id AND prior.work_unit=NEW.work_unit) BEGIN SELECT RAISE(ABORT,'hold successor for explicit recovery'); END`); err != nil {
		t.Fatal(err)
	}
	bundle := registerBudgetTask(t, f)
	first := waitSessionRecoverySource(t, f, bundle)
	target := flow.ExecutionTarget{Project: "project", Goal: bundle.ID, Task: bundle.Tasks[0].ID}
	f.api(t, "/api/execution/control/stop", localExecutionStopCommand{Project: target.Project, Goal: target.Goal, Task: target.Task, Kind: flow.TargetTask, CommandID: "stop-before-restore-loss", Reason: "preserve work"}, nil)
	w, p, err := f.server.runtime.agents.store.PreservedWorkSessionWorkspace(t.Context(), first)
	if err != nil {
		t.Fatal("handoff did not retain checkpoint", err)
	}
	interruptWorkspaceRestore(t, w, p)
	if err := f.server.Close(); err != nil {
		t.Fatal(err)
	}
	reopenProductGateFixture(t, f)
	if pending, err := studio.WorkSessionWorkspaceRestorePending(first); err != nil || !pending {
		t.Fatal("pending directory was not detected after reopen", pending, err)
	}
	if _, err := f.server.runtime.database.Exec(`DROP TRIGGER pause_successor`); err != nil {
		t.Fatal(err)
	}
	command := sessionStartCommand(t, f.server, target, "resume-interrupted-restore")
	command.Checkpoints = []flow.ExecutionStartCheckpoint{{Goal: target.Goal, Task: target.Task, Reference: p.Reference}}
	f.api(t, "/api/execution/control/start", localExecutionStartCommand{
		Project: target.Project, Kind: flow.TargetTask, Goal: target.Goal, Task: target.Task,
		CommandID: command.CommandID, Mode: command.Mode, ExpectedHoldGeneration: command.ExpectedHoldGeneration,
		ExpectedScopeRevision: command.ExpectedScopeRevision, ExpectedGraphs: command.ExpectedGraphs,
		PreviewDigest: command.PreviewDigest, Reason: command.Reason,
		Checkpoints: command.Checkpoints,
	}, nil)
	waitProductCompletion(t, f, bundle)
	assertWorkspaceRestoreCompletion(t, f, bundle, first, w, p)
}

func assertWorkspaceRestoreCompletion(t *testing.T, f *sessionFixture, bundle flow.GoalBundle, first studio.RunManifest, w studio.WorktreeReceipt, p studio.WorkPreservation) {
	t.Helper()
	authors, _ := projectTokenManifests(t, f, bundle)
	if len(authors) != 2 {
		t.Fatal("missing resumed attempt", len(authors))
	}
	for _, next := range authors {
		if next.ID == first.ID {
			continue
		}
		if next.Admission.Session == first.Admission.Session || next.Admission.Origin.WorkExecution.WorkflowRun == first.Admission.Origin.WorkExecution.WorkflowRun || next.Admission.Execution.Workspace == w.Path {
			t.Fatal("Start reused interrupted workspace", next.Admission)
		}
		if next.Admission.Origin.WorkExecution.StartCommit != p.Commit {
			t.Fatal("new workspace did not select full checkpoint", next.Admission.Origin.WorkExecution)
		}
	}
	if pending, err := studio.WorkSessionWorkspaceRestorePending(first); err != nil || !pending {
		t.Fatal("Start changed old pending restore", pending, err)
	}
	replay, err := studio.ReadWorkflowPreservation(t.Context(), w, p.Workflow, p.ContextKey, p.Command)
	if err != nil || replay != p {
		t.Fatal("restoration changed preserved checkpoint", replay, p, err)
	}
	var completions int
	if err = f.server.runtime.database.QueryRow(`SELECT count(*) FROM flow_completion_checkpoints WHERE source_execution=?`, first.Admission.Origin.WorkExecution.RunID).Scan(&completions); err != nil || completions != 0 {
		t.Fatal("restore fabricated source completion", completions, err)
	}
}

// Capture through Studio's existing checkpoint owner while the ordinary Flow
// claim still holds the workspace. The test injects no completion/receipt rows.
func preserveRestoreFixtureSource(t *testing.T, f *sessionFixture) {
	t.Helper()
	runs, err := f.server.runtime.agents.store.QueryExecution(t.Context(), "project", 0, 100)
	if err != nil || len(runs.Runs) != 1 {
		t.Error("missing active preservation source", runs, err)
		return
	}
	run := runs.Runs[0]
	m, err := f.server.runtime.agents.store.Manifest(t.Context(), run.Lane, run.ID)
	if err != nil {
		t.Error(err)
		return
	}
	w, err := f.server.runtime.agents.store.WorkSessionWorkspace(t.Context(), m)
	if err != nil {
		t.Error(err)
		return
	}
	source, err := f.server.runtime.root.flow.ReadExecutionOperationSource(t.Context(), "project", m.Admission.Origin.WorkExecution.RunID, "workspace")
	if err != nil {
		t.Error(err)
		return
	}
	q := source.Request
	_, err = studio.PreserveWorkflowWork(t.Context(), w, q.WorkflowRun, q.ContextKey, "snapshot-"+q.RunID, f.server.runtime.agents.developmentLease(q, w.Origin))
	if err != nil {
		t.Error("capture retained workspace with current claim", err)
	}
}

func interruptWorkspaceRestore(t *testing.T, w studio.WorktreeReceipt, p studio.WorkPreservation) {
	t.Helper()
	if err := os.RemoveAll(w.Path); err != nil {
		t.Fatal(err)
	}
	interrupted := errors.New("fixture interrupts before registration publication")
	lease := studio.WorktreeLeasePort{Validate: func(_ context.Context, origin studio.WorktreeOrigin, path string) error {
		if origin != w.Origin {
			return studio.ErrConflict
		}
		files, err := filepath.Glob(filepath.Join(filepath.Dir(w.Path), "work-checkpoint-*", "restore", "git-file-*"))
		if err != nil {
			return err
		}
		if len(files) > 0 {
			// Simulate a process exit during a staging write. The active call's
			// temporary file is cleaned on return, but an interrupted one remains.
			if err = os.WriteFile(filepath.Join(filepath.Dir(files[0]), "git-file-interrupted-fixture"), []byte("gitdir: "), 0600); err != nil {
				return err
			}
			return interrupted
		}
		return nil
	}}
	if err := studio.RestoreWorkflowWorkspace(t.Context(), w, p.Workflow, p.ContextKey, p.Command, lease); !errors.Is(err, interrupted) {
		t.Fatal("restore did not reach injected interruption", err)
	}
	if _, err := os.Lstat(filepath.Join(w.Path, ".git")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("interrupted staging exposed a final registration", err)
	}
}
