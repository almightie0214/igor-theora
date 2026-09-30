package flow

import (
	"context"
	"reflect"
	"sync"
	"testing"
)

func TestPrerequisiteInvestigationConcurrentApplyReplaysOneMutation(t *testing.T) {
	r, blocked := prerequisiteBlocked(t)
	c := acceptPrerequisiteInvestigation(t, r, blocked)
	var group sync.WaitGroup
	results := make(chan InvestigationDecision, 8)
	errs := make(chan error, 8)
	for range 8 {
		group.Add(1)
		go func() {
			defer group.Done()
			out, err := r.ApplyInvestigation(context.Background(), c)
			if err != nil {
				errs <- err
				return
			}
			results <- out
		}()
	}
	group.Wait()
	close(results)
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	var first InvestigationDecision
	for result := range results {
		if first.Action == "" {
			first = result
		}
		if result != first || !result.Resumed {
			t.Fatal("non-idempotent decision", result, first)
		}
	}
	items, err := r.QueryPrerequisites(context.Background(), c.Project)
	if err != nil || len(items) != 1 || items[0].Applied == nil {
		t.Fatal(items, err)
	}
	var count int
	if err = r.store.db.QueryRow(`SELECT count(*) FROM flow_work_progress WHERE project=? AND id=?`, c.Project, items[0].Applied.WorkUnit).Scan(&count); err != nil || count != 1 {
		t.Fatal("duplicate prerequisite node", count, err)
	}
}

func TestPrerequisiteInvestigationRejectsUnsafePlan(t *testing.T) {
	for name, change := range map[string]func(*InvestigationPlan){
		"stale revision": func(p *InvestigationPlan) { p.ExpectedWorkflowRun += "-foreign" },
		"wrong role":     func(p *InvestigationPlan) { p.Prerequisite.Role = "reviewer" },
		"wrong input":    func(p *InvestigationPlan) { p.Prerequisite.Input = "unknown" },
		"wrong output":   func(p *InvestigationPlan) { p.Prerequisite.Output = "unknown" },
		"foreign evidence": func(p *InvestigationPlan) {
			p.Evidence = []string{"foreign-artifact"}
		},
	} {
		t.Run(name, func(t *testing.T) {
			r, blocked := prerequisiteBlocked(t)
			c := acceptPrerequisiteInvestigationWith(t, r, blocked, change)
			d, err := r.ApplyInvestigation(context.Background(), c)
			if err != nil || d.Action != "revise_plan" || d.Resumed {
				t.Fatal(d, err)
			}
			items, err := r.QueryPrerequisites(context.Background(), c.Project)
			if err != nil || len(items) != 1 || items[0].Applied != nil {
				t.Fatal("unsafe graph edit escaped", items, err)
			}
		})
	}
}

func TestPrerequisiteInvestigationRequiresTypedPlan(t *testing.T) {
	r, blocked := prerequisiteBlocked(t)
	c := acceptPrerequisiteInvestigationWith(t, r, blocked, func(p *InvestigationPlan) {
		p.Prerequisite = nil
	})
	d, err := r.ApplyInvestigation(context.Background(), c)
	if err != nil || d.Action != "revise_plan" || d.Resumed {
		t.Fatal(d, err)
	}
	items, err := r.QueryPrerequisites(context.Background(), c.Project)
	if err != nil || len(items) != 1 || items[0].Applied != nil {
		t.Fatal("generic continuation escaped prerequisite owner", items, err)
	}
}

func TestPrerequisiteInvestigationRejectsChangedAdmissionFacts(t *testing.T) {
	for _, kind := range []string{"unknown-effect", "running-descendant", "scope"} {
		t.Run(kind, func(t *testing.T) {
			r, blocked := prerequisiteBlocked(t)
			c := acceptPrerequisiteInvestigation(t, r, blocked)
			switch kind {
			case "unknown-effect":
				allowNativeObservationCorruption(t, r)
				if _, err := r.store.db.Exec(`UPDATE flow_execution_observations SET result=json_set(result,'$.EffectState','unknown') WHERE run_id=?`, blocked.RunID); err != nil {
					t.Fatal(err)
				}
			case "running-descendant":
				if _, err := r.store.db.Exec(`UPDATE flow_work_progress SET state='running' WHERE id=?`, WorkID(DevelopmentPrepare)); err != nil {
					t.Fatal(err)
				}
			case "scope":
				if _, err := r.store.db.Exec(`UPDATE flow_execution_scopes SET approval=json_set(approval,'$.Members',json('[]'))`); err != nil {
					t.Fatal(err)
				}
			}
			d, err := r.ApplyInvestigation(context.Background(), c)
			if err != nil || d.Action != "revise_plan" || d.Resumed {
				t.Fatal(d, err)
			}
			items, err := r.QueryPrerequisites(context.Background(), c.Project)
			if err != nil || len(items) != 1 || items[0].Applied != nil {
				t.Fatal("changed admission facts escaped", items, err)
			}
		})
	}
}

func TestPrerequisiteInvestigationApplyIsAtomic(t *testing.T) {
	r, blocked := prerequisiteBlocked(t)
	c := acceptPrerequisiteInvestigation(t, r, blocked)
	before := developmentCounts(t, r)
	if _, err := r.store.db.Exec(`CREATE TRIGGER abort_prerequisite_apply BEFORE UPDATE OF applied ON flow_prerequisites BEGIN SELECT RAISE(ABORT,'apply receipt failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ApplyInvestigation(context.Background(), c); err == nil {
		t.Fatal("injected persistence failure hidden")
	}
	if after := developmentCounts(t, r); !reflect.DeepEqual(after, before) {
		t.Fatal("partial graph mutation escaped transaction", before, after)
	}
	if _, err := r.store.db.Exec(`DROP TRIGGER abort_prerequisite_apply`); err != nil {
		t.Fatal(err)
	}
	if out, err := r.ApplyInvestigation(context.Background(), c); err != nil || !out.Resumed {
		t.Fatal(out, err)
	}
}

func TestPrerequisiteInvestigationPreservesUnrelatedRunningWork(t *testing.T) {
	b := prerequisiteBundle()
	g := &b.Tasks[0].Workflow
	g.Units = append(g.Units, WorkUnit{ID: "z-sibling", Key: "z-sibling", ExecutorKey: "sibling", Policy: g.Units[0].Policy, Outcomes: []string{"done"}, Inputs: []Port{developmentPort("specification", "task_specification")}})
	g.Requirements = append(g.Requirements, WorkDependency{From: "seed", To: "z-sibling", Kind: Consumes, Input: "specification", Output: "specification"}, WorkDependency{From: "z-sibling", To: WorkID(DevelopmentPublish), Kind: RequiresSuccess})
	r, blocked := prerequisiteBlockedBundle(t, b)
	sibling, err := r.Claim(context.Background(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "sibling"})
	if err != nil || sibling.Request == nil || sibling.Request.WorkUnit != "z-sibling" {
		t.Fatal(sibling, err)
	}
	c := acceptPrerequisiteInvestigation(t, r, blocked)
	if out, err := r.ApplyInvestigation(context.Background(), c); err != nil || !out.Resumed {
		t.Fatal(out, err)
	}
	result := successResult(*sibling.Request)
	result.CommandID, result.ResultID, result.Outcome, result.Outputs = "sibling-result", "sibling-result", "done", nil
	if _, err = r.Settle(context.Background(), result); err != nil {
		t.Fatal("unrelated work claim lost", err)
	}
}
