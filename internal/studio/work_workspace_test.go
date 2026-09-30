package studio

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func workspaceSessionFixture(t *testing.T) (*Store, RunManifest, WorktreeReceipt, WorkWorkspaceCommand) {
	t.Helper()
	ctx := context.Background()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "workspace.sqlite"))
	c := manifestFixture(t, s)
	c.Crew = fixTestCrew(t, c.Crew, "implementer")
	wc, port := worktreeFixture(t)
	q := c.Origin.WorkExecution
	wc.Origin = WorktreeOrigin{Project: q.Project, Goal: q.Goal, Task: q.Task, WorkUnit: q.WorkUnit, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}
	w, err := AllocateWorktree(ctx, wc, port)
	if err != nil {
		t.Fatal(err)
	}
	c.Execution.Workspace, c.Execution.Scratch = w.Path, t.TempDir()
	m, err := admitSessionFixture(s, ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	next := *q
	next.RunID, next.ContinuationRun, next.ClaimToken = "continued", q.RunID, "current-claim"
	next.ContextSourceRun = q.RunID
	next.WorkspaceSourceRun, next.AccountingSourceRun = next.ContextSourceRun, next.ContextSourceRun
	next.Epoch++
	plan := WorkWorkspaceCommand{Request: next, GitRepository: w.GitRepository, WorktreeRoot: t.TempDir(), Execution: ExecutionScope{Workspace: t.TempDir(), Scratch: t.TempDir()}}
	return s, m, w, plan
}

func TestWorkWorkspaceRetainsSlotAndAdmission(t *testing.T) {
	s, old, w, command := workspaceSessionFixture(t)
	ctx := context.Background()
	for _, sameRun := range []bool{false, true} {
		q := command
		if sameRun {
			q.Request.RunID, q.Request.ContinuationRun = old.Admission.Origin.WorkExecution.RunID, ""
			q.Request.ContextSourceRun = q.Request.ContinuationRun
			q.Request.WorkspaceSourceRun, q.Request.AccountingSourceRun = q.Request.ContextSourceRun, q.Request.ContextSourceRun
		}
		p, err := s.PlanWorkWorkspace(ctx, q)
		want := []string{old.Admission.Execution.Scratch, filepath.Dir(w.Path)}
		if err != nil || p.Session == nil || p.Workspace == nil || *p.Workspace != w || !reflect.DeepEqual(p.WritePaths, want) {
			t.Fatal("lost original slot or admitted workspace", p, err)
		}
		if !reflect.DeepEqual(*p.Session, old) || p.Execution != old.Admission.Execution {
			t.Fatal("current claim/configuration rewrote original admission")
		}
		leaseErr := errors.New("current lease expired")
		err = s.ValidateWorkWorkspace(ctx, p, func(_ context.Context, paths []string) error {
			if !reflect.DeepEqual(paths, want) {
				t.Fatal("lease omitted the receipt slot", paths)
			}
			return leaseErr
		})
		if !errors.Is(err, leaseErr) {
			t.Fatal("ownership receipt substituted for current lease", err)
		}
	}
	// The unusable new target must not be observed when reopening existing work.
	got, err := s.OpenImplementationWorkspace(ctx, command, IntegrationGitTarget{}, nil, func(context.Context, []string) error { return nil })
	if err != nil || got != w {
		t.Fatal("continued work allocated from a fresh head", got, err)
	}
}

func TestWorkWorkspaceRechecksReceiptAndGitBeforeUse(t *testing.T) {
	for _, damage := range []string{"receipt", "registration"} {
		t.Run(damage, func(t *testing.T) {
			s, _, w, command := workspaceSessionFixture(t)
			ctx := context.Background()
			p, err := s.PlanWorkWorkspace(ctx, command)
			if err != nil {
				t.Fatal(err)
			}
			if damage == "receipt" {
				err = os.WriteFile(filepath.Join(filepath.Dir(w.Path), "receipt.json"), []byte("{}"), 0600)
			} else {
				worktreeGit(t, w.GitRepository, "worktree", "unlock", w.Path)
			}
			if err != nil {
				t.Fatal(err)
			}
			called := false
			err = s.ValidateWorkWorkspace(ctx, p, func(context.Context, []string) error { called = true; return nil })
			if err == nil || called {
				t.Fatal("used damaged retained allocation", err)
			}
			if _, err = s.PlanWorkWorkspace(ctx, command); err == nil {
				t.Fatal("damaged predecessor became fresh allocation")
			}
		})
	}
}

func TestWorkWorkspaceMissingPredecessorAndUnadmittedReplacement(t *testing.T) {
	s, old, _, command := workspaceSessionFixture(t)
	ctx := context.Background()
	command.Request.ContinuationRun = "missing"
	command.Request.ContextSourceRun = "missing"
	command.Request.WorkspaceSourceRun, command.Request.AccountingSourceRun = command.Request.ContextSourceRun, command.Request.ContextSourceRun
	if _, err := s.PlanWorkWorkspace(ctx, command); !errors.Is(err, ErrConflict) {
		t.Fatal("explicit missing predecessor accepted", err)
	}
	command.Request.ReplacedRuns = []string{old.Admission.Origin.WorkExecution.RunID}
	if _, err := s.PlanWorkWorkspace(ctx, command); !errors.Is(err, ErrConflict) {
		t.Fatal("replacement bypassed an explicit missing predecessor", err)
	}
	command.Request.ContinuationRun = ""
	command.Request.ContextSourceRun = ""
	command.Request.WorkspaceSourceRun, command.Request.AccountingSourceRun = command.Request.ContextSourceRun, command.Request.ContextSourceRun
	command.Request.ReplacedRuns = []string{"not-admitted"}
	p, err := s.PlanWorkWorkspace(ctx, command)
	if err != nil || p.Session != nil || !reflect.DeepEqual(p.WritePaths, []string{command.Execution.Scratch, command.WorktreeRoot}) {
		t.Fatal("unadmitted replacement could not start", p, err)
	}
}

func TestWorkWorkspaceRejectsUnsettledPredecessor(t *testing.T) {
	s, _, old, terminal := fixFixture(t, "original_implementer_resume")
	ctx := context.Background()
	terminal.Budget.UnsettledEffects = []string{"unknown-call"}
	raw, err := json.Marshal(terminal)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`UPDATE studio_loops SET result=? WHERE run_id=?`, raw, old.ID); err != nil {
		t.Fatal(err)
	}
	q := *old.Admission.Origin.WorkExecution
	q.RunID, q.ContinuationRun = "continued", q.RunID
	q.ContextSourceRun = q.ContinuationRun
	q.WorkspaceSourceRun, q.AccountingSourceRun = q.ContextSourceRun, q.ContextSourceRun
	if _, err := s.PlanWorkWorkspace(ctx, WorkWorkspaceCommand{Request: q}); err == nil {
		t.Fatal("unsettled work could select a workspace")
	}
}
