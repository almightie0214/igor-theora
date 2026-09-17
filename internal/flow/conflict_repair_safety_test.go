package flow

import (
	"context"
	"database/sql"
	"reflect"
	"sync"
	"testing"
	"time"
)

func repairAssignment(t *testing.T, r Root, c ConflictRepairCommand) ConflictRepairCommand {
	t.Helper()
	ns, err := r.QueryIntegrationConflicts(context.Background(), c.Project, false)
	if err != nil {
		t.Fatal(err)
	}
	var implementation ClaimArtifact
	err = r.store.write(context.Background(), func(tx *sql.Tx) error {
		var err error
		implementation, err = repairImplementation(context.Background(), tx, ns[0])
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	c.Assignment = &ConflictFixAssignment{Mode: FixMode(c.Action), Lineage: FixLineage{Project: string(c.Project), Goal: string(c.Goal), Task: string(c.Task), SourceRun: c.AnalysisRun, PreviousRun: "studio-implementation-run", PreviousNodeRun: implementation.Binding.ProducerRun, FinalizationNodeRun: implementation.Binding.ProducerRun, ImplementationDigest: implementation.Digest}}
	return sealRepair(c)
}

func TestConflictRepairFixModes(t *testing.T) {
	for _, action := range []ConflictRepairAction{ConflictOriginalImplementer, ConflictIsolatedFixer} {
		t.Run(string(action), func(t *testing.T) {
			r, c := repairFixture(t, action)
			c = repairAssignment(t, r, c)
			ctx := context.Background()
			first, err := r.ApplyConflictRepair(ctx, c)
			if err != nil || len(first.Nodes) != 6 {
				t.Fatal(first, err)
			}
			assertConflictRepairInputs(t, r, c, first)
			r = reopenDevelopmentDatabase(t, r)
			if err := r.Initialize(ctx, RuntimePolicy{Capacity: 8, LeaseDuration: time.Minute}); err != nil {
				t.Fatal(err)
			}
			claim, err := r.Claim(ctx, ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "repair-claim"})
			if err != nil || claim.Request == nil || claim.Request.Node != first.Nodes[0] {
				t.Fatal(claim, err)
			}
			material, err := r.ReadConflictRepair(ctx, *claim.Request)
			if err != nil || !reflect.DeepEqual(material.Command.Assignment, c.Assignment) {
				t.Fatal(material, err)
			}
			if _, err := r.ReadFixAssignment(ctx, *claim.Request); err == nil {
				t.Fatal("conflict masquerades as accepted Review")
			}
			duplicate, err := r.Claim(ctx, ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "duplicate-repair-claim"})
			if err != nil || duplicate.Request != nil {
				t.Fatal(duplicate, err)
			}
			if _, err := r.ApplyConflictRepair(ctx, c); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func assertConflictRepairInputs(t *testing.T, r Root, c ConflictRepairCommand, receipt ConflictRepairReceipt) {
	t.Helper()
	b, err := r.QueryBundle(context.Background(), c.Project, c.Goal, 0)
	if err != nil {
		t.Fatal(err)
	}
	g := b.Tasks[0].Graph
	var count int
	for _, e := range g.Edges {
		if e.Kind == Consumes && e.Input == "implementation" && (e.To == receipt.Nodes[2] || e.To == receipt.Nodes[4]) {
			if e.From != receipt.Nodes[1] {
				t.Fatal("stale implementation in new round")
			}
			count++
		}
	}
	if count != 2 {
		t.Fatal("missing fresh implementation edges", count)
	}
}

func TestConflictRepairRejectsForgedCommands(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*ConflictRepairCommand)
	}{
		{"scope", func(c *ConflictRepairCommand) { c.ScopeReference = "foreign" }},
		{"authority", func(c *ConflictRepairCommand) { c.AuthorityReference = "foreign" }},
		{"budget", func(c *ConflictRepairCommand) { c.BudgetReference = "foreign" }},
		{"policy", func(c *ConflictRepairCommand) { c.PolicyReference = "foreign" }},
		{"revision", func(c *ConflictRepairCommand) { c.ExpectedRevision.Revision++ }},
		{"source-revision", func(c *ConflictRepairCommand) { c.SourceRevision.Revision++ }},
		{"source", func(c *ConflictRepairCommand) { c.Notification = "forged" }},
		{"incident", func(c *ConflictRepairCommand) { c.Incident = "forged" }},
		{"task", func(c *ConflictRepairCommand) { c.Task = "foreign" }},
		{"project", func(c *ConflictRepairCommand) { c.Project = "foreign" }},
		{"proposal", func(c *ConflictRepairCommand) { c.ProposalDigest[0]++ }},
		{"artifact", func(c *ConflictRepairCommand) { c.ProposalArtifact = "forged" }},
		{"analysis", func(c *ConflictRepairCommand) { c.AnalysisRun = "forged" }},
		{"head", func(c *ConflictRepairCommand) { c.ExpectedHead = "mutable" }},
		{"target", func(c *ConflictRepairCommand) { c.Target = "foreign" }},
		{"assignment", func(c *ConflictRepairCommand) { c.Action = ConflictIsolatedFixer }},
		{"redesign", func(c *ConflictRepairCommand) { c.Action = "redesign" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, c := repairFixture(t, ConflictReprepare)
			before := developmentCounts(t, r)
			tc.mutate(&c)
			c = sealRepair(c)
			if _, err := r.ApplyConflictRepair(context.Background(), c); err == nil {
				t.Fatal("forged command admitted")
			}
			if !reflect.DeepEqual(before, developmentCounts(t, r)) {
				t.Fatal("partial mutation")
			}
		})
	}
}

func TestConflictRepairAtomicRollback(t *testing.T) {
	for _, table := range []string{"flow_graphs", "flow_nodes", "flow_events", "flow_conflict_repairs", "flow_receipts"} {
		t.Run(table, func(t *testing.T) {
			r, c := repairFixture(t, ConflictReprepare)
			before := developmentCounts(t, r)
			analysisSQL(t, r, "CREATE TRIGGER fail_repair BEFORE INSERT ON "+table+" BEGIN SELECT RAISE(ABORT,'injected failure'); END")
			if _, err := r.ApplyConflictRepair(context.Background(), c); err == nil {
				t.Fatal("partial commit accepted")
			}
			if !reflect.DeepEqual(before, developmentCounts(t, r)) {
				t.Fatal("partial revision")
			}
			var count int
			if err := r.store.db.QueryRow("SELECT count(*) FROM flow_conflict_repairs").Scan(&count); err != nil || count != 0 {
				t.Fatal(count, err)
			}
			analysisSQL(t, r, "DROP TRIGGER fail_repair")
			if _, err := r.ApplyConflictRepair(context.Background(), c); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestConflictRepairConcurrentReplay(t *testing.T) {
	r, c := repairFixture(t, ConflictReprepare)
	ctx := context.Background()
	var wg sync.WaitGroup
	receipts := make(chan ConflictRepairReceipt, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out, err := r.ApplyConflictRepair(ctx, c)
			if err != nil {
				t.Error(err)
			}
			receipts <- out
		}()
	}
	wg.Wait()
	if !reflect.DeepEqual(<-receipts, <-receipts) {
		t.Fatal("duplicate branch")
	}
	c.Reason = "new-command-same-source"
	if _, err := r.ApplyConflictRepair(ctx, sealRepair(c)); err == nil {
		t.Fatal("second source repair admitted")
	}
}
