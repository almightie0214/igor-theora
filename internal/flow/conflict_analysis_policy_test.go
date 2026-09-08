package flow

import (
	"context"
	"database/sql"
	"errors"
	"testing"
)

// Consume the Task budget with a distinct retained notification in a transaction
// fixture so this exercises exhaustion, not same-notification replay rejection.
func exhaustAnalysisBudget(t *testing.T, r Root, c RequestConflictAnalysisCommand) {
	t.Helper()
	ns, err := r.QueryIntegrationConflicts(context.Background(), c.Project, false)
	if err != nil {
		t.Fatal(err)
	}
	n := ns[0]
	analysisSQL(t, r, `INSERT INTO flow_integration_conflicts(identity,project,run_id,result_id,sequence,evidence) SELECT 'previous-conflict',project,id,'prior', (SELECT min(sequence) FROM flow_events), '{}' FROM flow_runs WHERE node_id='seed'`)
	analysisSQL(t, r, `INSERT INTO flow_conflict_analyses(identity,project,task_id,digest,evidence) VALUES('previous-conflict','p','task-id',zeroblob(32),'{}')`)
	err = r.store.write(context.Background(), func(tx *sql.Tx) error {
		q := ExecutionRequest{Project: c.Project, Goal: c.Goal, Task: c.Task}
		_, g, s, err := loadDevelopmentSnapshot(context.Background(), tx, q, 8)
		if err != nil {
			return err
		}
		return validateConflictAnalysisAdmission(context.Background(), tx, c, n, g, s)
	})
	if !errors.Is(err, ErrConflictAnalysis) {
		t.Fatal("budget was not rejected", err)
	}
}

func TestConflictAnalysisPolicyAndForgedInitialMaterial(t *testing.T) {
	for _, name := range []string{"missing", "zero", "reference", "retry", "forged"} {
		t.Run(name, func(t *testing.T) {
			r, c := analysisFixture(t)
			if name == "missing" {
				ns, err := r.QueryIntegrationConflicts(context.Background(), c.Project, false)
				if err != nil {
					t.Fatal(err)
				}
				err = r.store.write(context.Background(), func(tx *sql.Tx) error {
					_, g, s, err := loadDevelopmentSnapshot(context.Background(), tx, ExecutionRequest{Project: c.Project, Goal: c.Goal, Task: c.Task}, 8)
					if err != nil {
						return err
					}
					g.Development.ConflictAnalysis = nil
					return validateConflictAnalysisAdmission(context.Background(), tx, c, ns[0], g, s)
				})
				if !errors.Is(err, ErrConflictAnalysis) {
					t.Fatal(err)
				}
				return
			}
			b := integrationBundle("new-project", "other-target", 0)
			p := &ConflictAnalysisPolicy{ExecutorKey: "conductor", BudgetReference: "policy", MaxAnalyses: 1, Retry: RetryPolicy{Revision: 1, OnExhausted: ExhaustedPark}}
			b.Tasks[0].Graph.Development.ConflictAnalysis = p
			switch name {
			case "zero":
				p.MaxAnalyses = 0
			case "reference":
				p.BudgetReference = ""
			case "retry":
				p.Retry.Revision = 0
			case "forged":
				b.Tasks[0].Graph.Nodes[0].ConflictAnalysis = &ConflictAnalysisMaterial{}
			}
			if _, err := r.Publish(context.Background(), PublishCommand{Project: b.Project, CommandID: "invalid-publish", Bundle: b}); err == nil {
				t.Fatal("invalid policy or forged analysis accepted")
			}
		})
	}
}
