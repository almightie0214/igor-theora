package studio

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func freshFixFixture(t *testing.T, charged bool, mode string) (*Store, FixCommand, RunManifest, LoopResult) {
	t.Helper()
	s, c, implementation, terminal := fixFixture(t, mode)
	if mode == "isolated_fixer" {
		s, c, implementation = conflictFixFixture(t, mode)
		var err error
		terminal, err = s.workSessionResult(t.Context(), implementation)
		if err != nil {
			t.Fatal(err)
		}
	}
	stopped := c.Request
	if charged {
		old := finishReplacementAttempt(t, s, c, "completed")
		var err error
		terminal, err = s.workSessionResult(t.Context(), old)
		if err != nil {
			t.Fatal(err)
		}
	}
	prepareFreshFixFixture(t, s, &c, implementation, stopped)
	return s, c, implementation, terminal
}

func prepareFreshFixFixture(t *testing.T, s *Store, c *FixCommand, implementation RunManifest, stopped WorkExecutionRequest) {
	t.Helper()
	c.Request.Material = cloneTaskMaterial(c.Request.Material)
	c.Request.WorkUnit, c.Request.RunID = "fresh-fix", "fresh-fix-run"
	c.Request.Material.WorkUnit = json.RawMessage(`{"ID":"fresh-fix","SourceWork":"fix"}`)
	c.Request.ContextKey = "fresh-fix-family"
	c.Request.ContextSourceRun, c.Request.WorkspaceSourceRun, c.Request.AccountingSourceRun = "", "", ""
	c.Request.Checkpoint, c.Request.RemainingWork = nil, ""
	binding := recoveryBinding(stopped)
	source := implementation.Admission.Origin.WorkExecution
	binding.Sources = append([]WorkRecoverySource{{WorkUnit: source.WorkUnit, Runs: []string{source.RunID}}}, binding.Sources...)
	c.Request.FreshRecovery = &binding
	c.Execution.Workspace = "fresh-fix-workspace"
	facts, _ := json.Marshal(c.Request.Material)
	p, err := s.PrepareWorkSession(t.Context(), PrepareWorkSessionCommand{Project: c.Request.Project, CommandID: "prepare-fresh-fix", WorkflowRun: c.Request.WorkflowRun, Purpose: c.Request.SessionPurpose, ContextKey: c.Request.ContextKey, Handoff: WorkSessionHandoff{Goal: c.Request.Goal, Task: c.Request.Task, Facts: facts}})
	if err != nil {
		t.Fatal(err)
	}
	bindFixtureSessionPreparation(&c.Request, p)
}

func TestFreshFixKeepsAssignmentAndAccountWithoutPriorProgress(t *testing.T) {
	for _, mode := range []string{"original_implementer_resume", "isolated_fixer"} {
		for _, charged := range []bool{false, true} {
			t.Run(mode+map[bool]string{false: "/unadmitted", true: "/charged"}[charged], func(t *testing.T) {
				s, c, old, terminal := freshFixFixture(t, charged, mode)
				m, err := s.AdmitFix(t.Context(), c)
				if err != nil {
					t.Fatal(err)
				}
				assertFreshFixAdmission(t, c, m, old, mode)
				r, _, err := s.beginLoop(t.Context(), LoopCommand{Run: m.ID, Lane: m.Admission.Lane})
				if err != nil {
					t.Fatal(err)
				}
				if r.Budget.Identity != terminal.Budget.Identity || r.Budget.InputTokens != terminal.Budget.InputTokens || r.Budget.Checkpoint != (ProgressCheckpoint{}) {
					t.Fatal("account or current progress mismatch", r.Budget, terminal.Budget)
				}
				replay, err := s.AdmitFix(t.Context(), c)
				if err != nil || !reflect.DeepEqual(replay, m) {
					t.Fatal("fresh Fix replay changed admission", err)
				}
			})
		}
	}
}

func TestFreshFixContinuesOnlyNewProgress(t *testing.T) {
	for _, mode := range []string{"original_implementer_resume", "isolated_fixer"} {
		for _, retry := range []bool{false, true} {
			t.Run(mode+map[bool]string{false: "/resume", true: "/retry"}[retry], func(t *testing.T) {
				s, c, _, _ := freshFixFixture(t, false, mode)
				first, err := s.AdmitFix(t.Context(), c)
				if err != nil {
					t.Fatal(err)
				}
				r, _, err := s.beginLoop(t.Context(), LoopCommand{Run: first.ID, Lane: first.Admission.Lane})
				if err != nil {
					t.Fatal(err)
				}
				r.Run, r.ManifestDigest, r.Outcome = first.ID, first.Digest, "budget_exhausted"
				r.Progress = ProgressCheckpoint{Step: 3, Report: "new fresh Fix progress", ContextView: "new-fix-view"}
				r.Budget.RemainingWork = "finish the newly admitted fix"
				r.Budget.InputTokens += 11
				if err = s.recordBudget(t.Context(), first.ID, *r.Budget); err != nil {
					t.Fatal(err)
				}
				if err = s.saveLoop(t.Context(), &r); err != nil {
					t.Fatal(err)
				}
				c.Request = *first.Admission.Origin.WorkExecution
				c.Request.RunID = "fresh-fix-next"
				c.Request.ContextSourceRun, c.Request.WorkspaceSourceRun = first.Admission.Origin.WorkExecution.RunID, first.Admission.Origin.WorkExecution.RunID
				c.Request.RemainingWork = r.Budget.RemainingWork
				c.Request.Checkpoint, _ = json.Marshal(r.Progress)
				if retry {
					c.Request.ReplacedRuns = []string{c.Request.ContextSourceRun}
				} else {
					c.Request.ContinuationRun = c.Request.ContextSourceRun
				}
				next, err := s.AdmitFix(t.Context(), c)
				if err != nil {
					t.Fatal(err)
				}
				continued, _, err := s.beginLoop(t.Context(), LoopCommand{Run: next.ID, Lane: next.Admission.Lane})
				if err != nil {
					t.Fatal(err)
				}
				visible := fixContextBudget(next, *continued.Budget)
				if visible.Checkpoint != r.Progress || visible.RemainingWork != r.Budget.RemainingWork || continued.Budget.InputTokens != r.Budget.InputTokens || next.Admission.Session != first.Admission.Session {
					t.Fatal("fresh Fix continuation reset current progress or account", continued, visible)
				}
				again, err := s.AdmitFix(t.Context(), c)
				if err != nil || !reflect.DeepEqual(again, next) {
					t.Fatal("continuation replay", err)
				}
			})
		}
	}
}

func TestFreshFixRejectsUnsafeAccounting(t *testing.T) {
	for _, damage := range []string{"unknown-effect", "native-effect", "pending-dispatch", "orphan-account", "missing-account", "missing-implementation", "limits"} {
		t.Run(damage, func(t *testing.T) {
			s, c, old, terminal := freshFixFixture(t, false, "original_implementer_resume")
			switch damage {
			case "missing-implementation":
				c.Request.FreshRecovery.Sources = c.Request.FreshRecovery.Sources[1:]
			case "limits":
				c.Budget.OutputTokens = &BudgetLimit{Value: 1000, Source: "policy", Principal: "operator", Reason: "increase"}
			default:
				if err := damageRecoverySource(s, AdmissionCommand{Origin: ExecutionOrigin{WorkExecution: &c.Request}}, old, terminal, damage); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := s.AdmitFix(t.Context(), c); !errors.Is(err, ErrConflict) {
				t.Fatal("unsafe account admitted", err)
			}
		})
	}
}

func assertFreshFixAdmission(t *testing.T, c FixCommand, m, old RunManifest, mode string) {
	t.Helper()
	q := m.Admission.Origin.WorkExecution
	if m.Admission.Fix == nil || m.Admission.Recovery == nil || m.Admission.Fix.Mode != mode || m.Admission.Fix.BudgetIdentity != m.Admission.Recovery.BudgetIdentity {
		t.Fatal("fix/recovery authority missing", m.Admission)
	}
	if m.Admission.Lane == old.Admission.Lane || m.Admission.Session == old.Admission.Session || len(q.Checkpoint) != 0 || m.Admission.Fix.Checkpoint != (ProgressCheckpoint{}) {
		t.Fatal("fresh Fix inherited private continuation", m.Admission)
	}
	if !reflect.DeepEqual(q.Material.Inputs, c.Request.Material.Inputs) {
		t.Fatal("accepted assignment changed")
	}
}
