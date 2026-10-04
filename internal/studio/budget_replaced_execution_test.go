package studio

import (
	"database/sql"
	"testing"
)

func TestReplacedBudgetHeadRequiresExactSameStartLineage(t *testing.T) {
	s,c,_:=loopFixture(t)
	m,err:=s.Manifest(t.Context(),c.Lane,c.Run)
	if err!=nil{t.Fatal(err)}
	for _,field:=range []string{"project","goal","task","workflow","work","same-id","missing-source"}{
		t.Run(field,func(t *testing.T){
			a:=m.Admission
			q:=*a.Origin.WorkExecution
			a.Origin.WorkExecution=&q
			q.RunID="replacement"
			q.ReplacedRuns=[]string{m.Admission.Origin.WorkExecution.RunID}
			switch field {
			case "project": q.Project="foreign"
			case "goal": q.Goal="foreign"
			case "task": q.Task="foreign"
			case "workflow": q.WorkflowRun="foreign"
			case "work": q.WorkUnit="foreign"
			case "same-id": q.RunID=m.Admission.Origin.WorkExecution.RunID
			case "missing-source": q.ReplacedRuns=[]string{"foreign"}
			}
			if err:=s.transaction(t.Context(),func(tx *sql.Tx)error{
				accepted,err:=replacedExecutionBudgetHead(t.Context(),tx,a,m.ID)
				if accepted&&err==nil{t.Fatal("foreign or same-ID budget takeover accepted")}
				return nil
			});err!=nil{t.Fatal(err)}
		})
	}
}
