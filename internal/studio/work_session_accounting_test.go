package studio

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
)

func TestSelectedPerspectiveContinuationKeepsOriginalAccountingAnchor(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "perspective-accounting.sqlite"))
	c := manifestFixture(t, s)
	a, first := admitWorkflowBudgetLoop(t, s, c)
	settleAccountingPerspective(t, s, a, first, 17)
	q := c.Origin.WorkExecution
	q.RunID, q.AccountingSourceRun = "B", a.Admission.Origin.WorkExecution.RunID
	c.Budget.PreviousRun = a.ID
	b, second := admitWorkflowBudgetLoop(t, s, c)
	second.Budget.InputTokens = 31
	if err := s.recordBudget(t.Context(), b.ID, *second.Budget); err != nil {
		t.Fatal(err)
	}
	if err := s.saveLoop(t.Context(), &second); err != nil {
		t.Fatal(err)
	}
	q.RunID, q.ContextSourceRun, q.WorkspaceSourceRun = "B-resume", b.Admission.Origin.WorkExecution.RunID, b.Admission.Origin.WorkExecution.RunID
	c.Budget.PreviousRun = b.ID
	resumed, third := admitWorkflowBudgetLoop(t, s, c)
	if resumed.Admission.Session != b.Admission.Session || resumed.Admission.Accounting == nil || resumed.Admission.Accounting.SourceExecution != a.Admission.Origin.WorkExecution.RunID || third.Budget.Identity != first.Budget.Identity || third.Budget.InputTokens != 31 {
		t.Fatal("ordinary B continuation changed Session or reset original accounting", resumed.Admission, third.Budget)
	}
	assertWorkflowTokens(t, s, q.WorkflowRun, 31, 0)
}

func TestFreshPerspectiveInheritsAdvancedOriginalAccount(t *testing.T) {
	for _, ordinary := range []bool{false, true} {
		name := "A-B-C"
		if ordinary {
			name = "A-A2-B"
		}
		t.Run(name, func(t *testing.T) {
			_, s := openJournal(t, filepath.Join(t.TempDir(), "advanced-account.sqlite"))
			c := manifestFixture(t, s)
			a, first := admitWorkflowBudgetLoop(t, s, c)
			settleAccountingPerspective(t, s, a, first, 17)
			b := admitAccountingPerspective(t, s, c, a, a, "middle", !ordinary)
			second, _, err := s.beginLoop(t.Context(), LoopCommand{Run: b.ID, Lane: c.Lane})
			if err != nil {
				t.Fatal(err)
			}
			if second.Budget.InputTokens != 17 || second.Budget.Identity != first.Budget.Identity {
				t.Fatal("middle reset accounting", second.Budget)
			}
			settleAccountingPerspective(t, s, b, second, 31)
			next := admitAccountingPerspective(t, s, c, a, b, "last", true)
			third, _, err := s.beginLoop(t.Context(), LoopCommand{Run: next.ID, Lane: c.Lane})
			if err != nil {
				t.Fatal(err)
			}
			if next.Admission.Session == b.Admission.Session || next.Admission.SessionSource != nil || next.Admission.Accounting.SourceExecution != a.Admission.Origin.WorkExecution.RunID || next.Admission.Accounting.PreviousRun != b.ID || third.Budget.InputTokens != 31 || third.Budget.Identity != first.Budget.Identity {
				t.Fatal("fresh perspective lost account predecessor", next.Admission, third.Budget)
			}
			third.Budget.InputTokens = 47
			if err = s.recordBudget(t.Context(), next.ID, *third.Budget); err != nil {
				t.Fatal(err)
			}
			assertWorkflowTokens(t, s, c.Origin.WorkExecution.WorkflowRun, 47, 0)
			if err = s.recordBudget(t.Context(), b.ID, *second.Budget); err == nil {
				t.Fatal("old account head wrote after transfer")
			}
		})
	}
}

func admitAccountingPerspective(t *testing.T, s *Store, c AdmissionCommand, anchor, prior RunManifest, run string, fresh bool) RunManifest {
	t.Helper()
	q := *prior.Admission.Origin.WorkExecution
	q.RunID, q.ContextSourceRun, q.WorkspaceSourceRun, q.AccountingSourceRun = run, "", prior.Admission.Origin.WorkExecution.RunID, anchor.Admission.Origin.WorkExecution.RunID
	c.Origin.WorkExecution, c.Budget.PreviousRun = &q, prior.ID
	if !fresh {
		q.ContextSourceRun = prior.Admission.Origin.WorkExecution.RunID
		m, err := admitSessionFixture(s, t.Context(), c)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	preparation, err := s.PrepareWorkSession(t.Context(), PrepareWorkSessionCommand{Project: q.Project, CommandID: "fresh-" + run, WorkflowRun: q.WorkflowRun, Purpose: q.SessionPurpose, ContextKey: q.ContextKey, Fresh: true, Handoff: WorkSessionHandoff{Goal: q.Goal, Task: q.Task, Reason: "fresh judgment", Facts: json.RawMessage(`{"fact":"current task"}`), SourceExecution: q.WorkspaceSourceRun, WorkspaceSourceRun: q.WorkspaceSourceRun, AccountingSourceRun: q.AccountingSourceRun, WriterEnded: true}})
	if err != nil {
		t.Fatal(err)
	}
	bindFixtureSessionPreparation(&q, preparation)
	m, err := s.Admit(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestFreshAccountingPredecessorRejectsOtherPreparedSources(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "bound-account.sqlite"))
	c := manifestFixture(t, s)
	a, first := admitWorkflowBudgetLoop(t, s, c)
	settleAccountingPerspective(t, s, a, first, 17)
	b := admitAccountingPerspective(t, s, c, a, a, "ordinary", false)
	second, _, err := s.beginLoop(t.Context(), LoopCommand{Run: b.ID, Lane: c.Lane})
	if err != nil {
		t.Fatal(err)
	}
	settleAccountingPerspective(t, s, b, second, 31)
	for _, field := range []string{"execution", "workspace", "account"} {
		t.Run(field, func(t *testing.T) {
			q := *b.Admission.Origin.WorkExecution
			q.RunID, q.ContextSourceRun, q.WorkspaceSourceRun, q.AccountingSourceRun = "fresh-"+field, "", q.RunID, a.Admission.Origin.WorkExecution.RunID
			h := WorkSessionHandoff{Goal: q.Goal, Task: q.Task, Reason: "fresh judgment", Facts: json.RawMessage(`{}`), SourceExecution: q.WorkspaceSourceRun, WorkspaceSourceRun: q.WorkspaceSourceRun, AccountingSourceRun: q.AccountingSourceRun, WriterEnded: true}
			switch field {
			case "execution":
				h.SourceExecution = a.Admission.Origin.WorkExecution.RunID
			case "workspace":
				h.WorkspaceSourceRun = a.Admission.Origin.WorkExecution.RunID
			case "account":
				h.AccountingSourceRun = b.Admission.Origin.WorkExecution.RunID
			}
			p, err := s.PrepareWorkSession(t.Context(), PrepareWorkSessionCommand{Project: q.Project, CommandID: q.RunID, WorkflowRun: q.WorkflowRun, Purpose: q.SessionPurpose, ContextKey: q.ContextKey, Fresh: true, Handoff: h})
			if err != nil {
				t.Fatal(err)
			}
			bindFixtureSessionPreparation(&q, p)
			c.Origin.WorkExecution, c.Budget.PreviousRun = &q, b.ID
			if _, err = s.Admit(t.Context(), c); !errors.Is(err, ErrConflict) {
				t.Fatal("other prepared source authorized account transfer", err)
			}
			assertWorkflowTokens(t, s, q.WorkflowRun, 31, 0)
		})
	}
}

func settleAccountingPerspective(t *testing.T, s *Store, m RunManifest, loop LoopResult, input uint64) {
	t.Helper()
	loop.Run, loop.Outcome, loop.ManifestDigest = m.ID, "success", m.Digest
	loop.Budget.InputTokens = input
	if err := s.recordBudget(t.Context(), m.ID, *loop.Budget); err != nil {
		t.Fatal(err)
	}
	if err := s.saveLoop(t.Context(), &loop); err != nil {
		t.Fatal(err)
	}
}
