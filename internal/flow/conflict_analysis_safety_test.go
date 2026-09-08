package flow

import (
	"context"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestConflictAnalysisRejectsUnsafeAdmission(t *testing.T) {
	for _, name := range []string{"project", "goal", "task", "notification", "source_revision", "revision", "budget", "effect", "active", "intent", "reservation", "exhausted", "ack"} {
		t.Run(name, func(t *testing.T) {
			r, c := analysisFixture(t)
			injectAnalysisFault(t, r, &c, name)
			before := developmentCounts(t, r)
			if _, err := r.RequestConflictAnalysis(context.Background(), c); err == nil {
				t.Fatal("unsafe admission accepted")
			}
			if !reflect.DeepEqual(before, developmentCounts(t, r)) {
				t.Fatal("rejection changed state")
			}
		})
	}
}

func injectAnalysisFault(t *testing.T, r Root, c *RequestConflictAnalysisCommand, name string) {
	t.Helper()
	switch name {
	case "project":
		c.Project = "foreign"
	case "goal":
		c.Goal = "foreign"
	case "task":
		c.Task = "foreign"
	case "notification":
		c.Notification = "foreign"
	case "source_revision":
		c.SourceRevision.Revision++
	case "revision":
		c.ExpectedRevision.Revision++
	case "budget":
		c.BudgetReference = "unapproved"
	case "effect":
		analysisSQL(t, r, `UPDATE flow_runs SET result=json_set(result,'$.EffectState','unknown') WHERE node_id='prepare_integration'`)
	case "active":
		analysisSQL(t, r, `UPDATE flow_runs SET state='running' WHERE node_id='prepare_integration'`)
	case "intent":
		analysisSQL(t, r, `INSERT INTO flow_integration_intents(identity,reservation,project,run_id,state,evidence) SELECT 'unknown',json_extract(evidence,'$.Reservation'),project,run_id,'unknown','{}' FROM flow_integration_conflicts`)
	case "reservation":
		analysisSQL(t, r, `UPDATE flow_integration_queue SET reserved=0`)
	case "exhausted":
		exhaustAnalysisBudget(t, r, *c)
	case "ack":
		_, err := r.AcknowledgeIntegrationConflict(context.Background(), AcknowledgeIntegrationConflictCommand{Project: c.Project, CommandID: "ack", Identity: c.Notification, Revision: c.SourceRevision, Incident: "other-incident"})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func analysisSQL(t *testing.T, r Root, statement string) {
	t.Helper()
	result, err := r.store.db.Exec(statement)
	if err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(statement, "CREATE") || strings.HasPrefix(statement, "DROP") {
		return
	}
	count, err := result.RowsAffected()
	if err != nil || count == 0 {
		t.Fatal("fault injection did not apply", count, err)
	}
}

func TestConflictAnalysisAtomicRollback(t *testing.T) {
	for _, table := range []string{"flow_graphs", "flow_nodes", "flow_events", "flow_integration_conflict_receipts", "flow_conflict_analyses", "flow_receipts"} {
		t.Run(table, func(t *testing.T) {
			r, c := analysisFixture(t)
			before := developmentCounts(t, r)
			analysisSQL(t, r, "CREATE TRIGGER fail_analysis BEFORE INSERT ON "+table+" BEGIN SELECT RAISE(ABORT,'injected failure'); END")
			if _, err := r.RequestConflictAnalysis(context.Background(), c); err == nil {
				t.Fatal("partial commit accepted")
			}
			if !reflect.DeepEqual(before, developmentCounts(t, r)) {
				t.Fatal("partial revision")
			}
			var count int
			if err := r.store.db.QueryRow("SELECT count(*) FROM flow_conflict_analyses").Scan(&count); err != nil || count != 0 {
				t.Fatal(count, err)
			}
			analysisSQL(t, r, "DROP TRIGGER fail_analysis")
			if _, err := r.RequestConflictAnalysis(context.Background(), c); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestConflictAnalysisConcurrentReplayAndBridgeRestart(t *testing.T) {
	r, c := analysisFixture(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	receipts := make(chan ConflictAnalysisReceipt, 2)
	errs := make(chan error, 2)
	for _, command := range []string{"first-analysis", "second-analysis"} {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			request := c
			request.CommandID = id
			receipt, err := r.RequestConflictAnalysis(ctx, request)
			receipts <- receipt
			errs <- err
		}(command)
	}
	wg.Wait()
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	first, second := <-receipts, <-receipts
	if first != second {
		t.Fatal(first, second)
	}
	q, err := r.Claim(ctx, ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "claim-analysis", ReplayClass: ReplaySideEffectFree})
	if err != nil || q.Request == nil {
		t.Fatal(q, err)
	}
	r = reopenDevelopmentDatabase(t, r)
	if err := r.Initialize(ctx, RuntimePolicy{Capacity: 8, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	replay, err := r.RequestConflictAnalysis(ctx, c)
	if err != nil || replay != first {
		t.Fatal(replay, err)
	}
	// Zero retries in the pinned policy parks the interrupted analysis rather than
	// inventing another diagnostic run or silently replenishing its budget.
	next, err := r.Claim(ctx, ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "after-restart"})
	if err != nil || next.Request != nil {
		t.Fatal(next, err)
	}
	var active int
	if err := r.store.db.QueryRow("SELECT count(*) FROM flow_runs WHERE node_id=? AND state='running'", first.Node).Scan(&active); err != nil || active != 0 {
		t.Fatal(active, err)
	}
	changed := c
	changed.CommandID = "changed"
	changed.Incident = "other"
	if _, err := r.RequestConflictAnalysis(ctx, changed); err == nil {
		t.Fatal("changed admission replay accepted")
	}
}
