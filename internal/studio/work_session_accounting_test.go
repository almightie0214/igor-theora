package studio

import (
 "path/filepath"
 "testing"
)

func TestSelectedPerspectiveContinuationKeepsOriginalAccountingAnchor(t *testing.T) {
 _,s := openJournal(t,filepath.Join(t.TempDir(),"perspective-accounting.sqlite"))
 c := manifestFixture(t,s)
 a,first := admitWorkflowBudgetLoop(t,s,c)
 first.Budget.InputTokens = 17
 if err := s.recordBudget(t.Context(),a.ID,*first.Budget); err != nil { t.Fatal(err) }
 if err := s.saveLoop(t.Context(),&first); err != nil { t.Fatal(err) }
 q := c.Origin.WorkExecution
 q.RunID,q.AccountingSourceRun = "B",a.Admission.Origin.WorkExecution.RunID
 c.Budget.PreviousRun = a.ID
 b,second := admitWorkflowBudgetLoop(t,s,c)
 second.Budget.InputTokens = 31
 if err := s.recordBudget(t.Context(),b.ID,*second.Budget); err != nil { t.Fatal(err) }
 if err := s.saveLoop(t.Context(),&second); err != nil { t.Fatal(err) }
 q.RunID,q.ContextSourceRun,q.WorkspaceSourceRun = "B-resume",b.Admission.Origin.WorkExecution.RunID,b.Admission.Origin.WorkExecution.RunID
 c.Budget.PreviousRun = b.ID
 resumed,third := admitWorkflowBudgetLoop(t,s,c)
 if resumed.Admission.Session != b.Admission.Session || resumed.Admission.Accounting == nil || resumed.Admission.Accounting.SourceExecution != a.Admission.Origin.WorkExecution.RunID || third.Budget.Identity != first.Budget.Identity || third.Budget.InputTokens != 31 { t.Fatal("ordinary B continuation changed Session or reset original accounting",resumed.Admission,third.Budget) }
 assertWorkflowTokens(t,s,q.WorkflowRun,31,0)
}
