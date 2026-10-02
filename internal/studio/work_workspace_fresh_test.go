package studio

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
)

func TestFreshRecoveryWorkspaceUsesOrdinarySourceFreePlanAndRetainsAdmission(t *testing.T) {
	s, old, oldWorkspace, command := workspaceSessionFixture(t)
	q := *old.Admission.Origin.WorkExecution
	recovery := recoveryBinding(q)
	q.RunID, q.WorkUnit, q.ContextKey = "fresh-run", "fresh-work", "fresh-family"
	q.ContextSourceRun, q.WorkspaceSourceRun, q.AccountingSourceRun = "", "", ""
	q.Material = cloneTaskMaterial(q.Material)
	q.Material.WorkUnit = json.RawMessage(`{"ID":"fresh-work"}`)
	command.Request = q
	ordinary, err := s.PlanWorkWorkspace(t.Context(), command)
	if err != nil || ordinary.Session != nil || ordinary.Workspace != nil {
		t.Fatal("source-free work did not plan a fresh allocation", ordinary, err)
	}
	command.Request.FreshRecovery = &recovery
	fresh, err := s.PlanWorkWorkspace(t.Context(), command)
	if err != nil || !reflect.DeepEqual(fresh, ordinary) {
		t.Fatal("recovery workspace differs from ordinary source-free planning", fresh, err)
	}
	admitted, workspace := admitFreshWorkspaceFixture(t, s, old, oldWorkspace, &command)
	assertFreshWorkspaceReentry(t, s, command, admitted, workspace)
}

func admitFreshWorkspaceFixture(t *testing.T, s *Store, old RunManifest, oldWorkspace WorktreeReceipt, command *WorkWorkspaceCommand) (RunManifest, WorktreeReceipt) {
	t.Helper()
	q := command.Request
	w, err := AllocateWorktree(t.Context(), WorktreeCommand{
		Origin:        WorktreeOrigin{Project: q.Project, Goal: q.Goal, Task: q.Task, WorkUnit: q.WorkUnit, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken},
		GitRepository: oldWorkspace.GitRepository, Root: command.WorktreeRoot, BaseCommit: oldWorkspace.BaseCommit,
	}, WorktreeLeasePort{Validate: func(context.Context, WorktreeOrigin, string) error { return nil }})
	if err != nil || w.Path == oldWorkspace.Path {
		t.Fatal("fresh allocation reused the old checkout", w, err)
	}
	captured, err := CaptureCrewMaterial(old.Admission.Crew, old.Admission.CrewDigest)
	if err != nil {
		t.Fatal(err)
	}
	execution := command.Execution
	execution.Workspace, execution.ScopeDigest = w.Path, old.Admission.Execution.ScopeDigest
	c := AdmissionCommand{Lane: old.Admission.Lane, Origin: ExecutionOrigin{Kind: OriginWorkExecution, WorkExecution: &command.Request}, Crew: captured, Execution: execution, ContextView: "fresh-view", Budget: old.Admission.Budget}
	prepareFreshRecoverySession(t, s, &c)
	admitted, err := s.AdmitFreshWork(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	if admitted.Admission.Session == old.Admission.Session || admitted.Admission.SessionSource != nil {
		t.Fatal("fresh admission retained the old conversation")
	}
	return admitted, w
}

func prepareFreshRecoverySession(t *testing.T, s *Store, c *AdmissionCommand) {
	t.Helper()
	q := c.Origin.WorkExecution
	q.ContextKey = "fresh-" + q.RunID
	q.ContextSourceRun, q.WorkspaceSourceRun = "", ""
	facts, err := json.Marshal(q.Material)
	if err != nil {
		t.Fatal(err)
	}
	preparation, err := s.PrepareWorkSession(t.Context(), PrepareWorkSessionCommand{Project: q.Project, CommandID: "prepare-" + q.RunID, WorkflowRun: q.WorkflowRun, Purpose: q.SessionPurpose, ContextKey: q.ContextKey, Handoff: WorkSessionHandoff{Goal: q.Goal, Task: q.Task, Facts: facts}})
	if err != nil {
		t.Fatal(err)
	}
	bindFixtureSessionPreparation(q, preparation)
}

func assertFreshWorkspaceReentry(t *testing.T, s *Store, command WorkWorkspaceCommand, admitted RunManifest, workspace WorktreeReceipt) {
	t.Helper()
	// Configuration changes after an admission response was lost cannot choose
	// a second allocation or replace the immutable Session/start state.
	command.Execution = ExecutionScope{Workspace: t.TempDir(), Scratch: t.TempDir()}
	command.WorktreeRoot = t.TempDir()
	retained, err := s.PlanWorkWorkspace(t.Context(), command)
	if err != nil || retained.Session == nil || !reflect.DeepEqual(*retained.Session, admitted) {
		t.Fatal("fresh admission replay lost its Session", retained, err)
	}
	if retained.Workspace == nil || *retained.Workspace != workspace || retained.Execution != admitted.Admission.Execution {
		t.Fatal("fresh admission replay lost its workspace or start state", retained)
	}
	wantPaths := []string{admitted.Admission.Execution.Scratch, filepath.Dir(workspace.Path)}
	if !reflect.DeepEqual(retained.WritePaths, wantPaths) {
		t.Fatal(retained.WritePaths, wantPaths)
	}
	leaseErr := errors.New("current claim expired")
	_, err = s.OpenImplementationWorkspace(t.Context(), command, IntegrationGitTarget{}, nil, func(context.Context, []string) error { return leaseErr })
	if !errors.Is(err, leaseErr) {
		t.Fatal("fresh re-entry bypassed current authority", err)
	}
}

func TestFreshWorkspacePlanningDoesNotBypassRecoveryAdmissionSafety(t *testing.T) {
	for _, damage := range []string{"unknown-effect", "live", "cross-task", "pending-dispatch"} {
		t.Run(damage, func(t *testing.T) {
			s, fix, old, terminal := fixFixture(t, "original_implementer_resume")
			c := recoveryCommand(t, old, fix.Crew)
			if err := damageRecoverySource(s, c, old, terminal, damage); err != nil {
				t.Fatal(err)
			}
			// A path plan is not execution or proof that recovery is safe.
			// The admission owner must reject even if the caller already planned.
			_, _ = s.PlanWorkWorkspace(t.Context(), WorkWorkspaceCommand{Request: *c.Origin.WorkExecution, Execution: c.Execution})
			if _, err := s.AdmitFreshWork(t.Context(), c); !errors.Is(err, ErrConflict) {
				t.Fatal("planning allowed unsafe recovery admission", err)
			}
		})
	}
}
