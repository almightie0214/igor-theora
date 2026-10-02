package flow

import (
	"database/sql"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestTaskCompletionRestartContextFitsAdmissionAfterRepeatedRecovery(t *testing.T) {
	for _, initial := range []string{"short-family", strings.Repeat("a", 192), strings.Repeat("b", 256)} {
		t.Run(fmt.Sprint(len(initial)), func(t *testing.T) {
			key := initial
			seen := map[string]bool{key: true}
			for recovery := 0; recovery < 8; recovery++ {
				prior := WorkflowSpecification{WorkflowRun: "workflow", Units: []WorkUnit{{ID: "source", ContextKey: key, SessionPurpose: "implementation"}}}
				next := WorkflowSpecification{Units: []WorkUnit{{ID: "next"}}}
				restartContextFamilies(&next, prior, map[WorkID]WorkID{"source": "next"}, fmt.Sprintf("%064x", recovery))
				key = next.Units[0].ContextKey
				if key == "" || len(key) > 256 || seen[key] {
					t.Fatalf("fresh context is not a new admissible family: recovery=%d length=%d", recovery, len(key))
				}
				seen[key] = true
			}
		})
	}
}

func TestTaskCompletionRestartGroupsOnlyReplacementContextFamilies(t *testing.T) {
	r, c, _ := taskCompletionRestartFixture(t, func(b *GoalBundle) {
		g := &b.Tasks[0].Workflow
		for i := range g.Units {
			switch g.Units[i].ID {
			case "seed", "B-finalize":
				g.Units[i].ContextKey = "implementation:main"
			case WorkID(DevelopmentReview):
				g.Units[i].ContextKey = "independent-review"
			}
		}
		g.Units = append(g.Units, WorkUnit{ID: "sibling", Key: "zz-sibling", ContextKey: "implementation:main", ExecutorKey: "opaque", Policy: &RetryPolicy{Revision: 1, OnExhausted: ExhaustedPark}, Outcomes: []string{"ok"}})
	})
	prior := lineageTask(mustQueryBundle(t, r, c.Project, c.Goal), c.Task).Workflow
	out, err := r.RecoverTaskCompletion(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	current := lineageTask(mustQueryBundle(t, r, c.Project, c.Goal), c.Task).Workflow
	families := assertRestartContextFamilies(t, prior, current)
	if len(families) < 2 || lineageNode(current, out.WorkUnit).ContextKey != families["implementation:main"] {
		t.Fatal("fixture did not exercise shared and independent families", families)
	}
	r = reopenDevelopmentDatabase(t, r)
	replay, err := r.RecoverTaskCompletion(t.Context(), c)
	after := lineageTask(mustQueryBundle(t, r, c.Project, c.Goal), c.Task).Workflow
	if err != nil || !reflect.DeepEqual(replay, out) || !reflect.DeepEqual(after, current) {
		t.Fatal("recovery replay changed context identity", replay, err)
	}
}

func assertRestartContextFamilies(t *testing.T, prior, current WorkflowSpecification) map[string]string {
	t.Helper()
	families := make(map[string]string)
	for _, original := range prior.Units {
		if !reflect.DeepEqual(lineageNode(current, original.ID), original) {
			t.Fatal("recovery rewrote retained work", original.ID)
		}
	}
	for _, unit := range current.Units {
		if lineageNode(prior, unit.ID).ID != "" {
			continue
		}
		original := lineageNode(prior, unit.SourceWork)
		if original.ID == "" || original.ContextKey == "" {
			continue
		}
		if unit.ContextKey == "" || unit.ContextKey == original.ContextKey {
			t.Fatal("replacement retained old context family", unit.ID, unit.ContextKey)
		}
		if key := families[original.ContextKey]; key != "" && key != unit.ContextKey {
			t.Fatal("one original family split across fresh contexts", original.ContextKey)
		}
		for family, key := range families {
			if family != original.ContextKey && key == unit.ContextKey {
				t.Fatal("independent families merged", family, original.ContextKey)
			}
		}
		families[original.ContextKey] = unit.ContextKey
	}
	return families
}

func TestTaskCompletionRestartNormalizesOriginalContextBeforeNewIdentity(t *testing.T) {
	r, c, _ := taskCompletionRestartFixture(t)
	q := ExecutionRequest{Project: c.Project, Goal: c.Goal, Task: c.Task, WorkflowRun: c.ExpectedWorkflowRun, WorkUnit: c.SourceWork, RunID: c.SourceRun}
	if err := r.store.write(t.Context(), func(tx *sql.Tx) error {
		b, g, err := loadTaskRecoverySnapshot(t.Context(), tx, q)
		if err != nil {
			return err
		}
		digest := commandDigest("task_completion_recovery", c)
		first, p, err := buildTaskCompletionRestart(t.Context(), tx, q, b, g, digest, false)
		if err != nil {
			return err
		}
		for i := range g.Units {
			if g.Units[i].ID == c.SourceWork {
				g.Units[i].ContextKey, g.Units[i].SessionPurpose = "", ""
			}
		}
		again, _, err := buildTaskCompletionRestart(t.Context(), tx, q, b, g, digest, false)
		if err != nil {
			return err
		}
		key := lineageNode(lineageTask(first, c.Task).Workflow, p.AddUnits[0].ID).ContextKey
		if key == "" || key != lineageNode(lineageTask(again, c.Task).Workflow, p.AddUnits[0].ID).ContextKey {
			t.Fatal("empty context key did not normalize to the original family")
		}
		c.CommandID += "-another-decision"
		other, plan, err := buildTaskCompletionRestart(t.Context(), tx, q, b, g, commandDigest("task_completion_recovery", c), false)
		if err == nil && key == lineageNode(lineageTask(other, c.Task).Workflow, plan.AddUnits[0].ID).ContextKey {
			t.Fatal("different recovery commands shared a context family")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestMaterialSuccessorsRetainExistingContextFamilies(t *testing.T) {
	prior := registeredSpecification(prerequisiteBundle().Tasks[0].Workflow, "workflow")
	next := registeredSpecification(prior, prior.WorkflowRun)
	root, _ := registerMaterialSuccessors(&next, "B", "new-material")
	if root == "B" {
		t.Fatal("fixture did not register a successor")
	}
	for _, unit := range next.Units {
		if unit.SourceWork != "" && unit.ContextKey != lineageNode(prior, unit.SourceWork).ContextKey {
			t.Fatal("ordinary material successor changed context family", unit.ID)
		}
	}
}

func TestWorkflowFreshStartLeavesOldSelectedContext(t *testing.T) {
	r, source := settlementFixture(t)
	selectInitialContextFixture(t, r, source)
	_, err := r.BindWorkContext(t.Context(), BindWorkContextCommand{Project: source.Project, CommandID: "bind-old-context", Request: source, Session: "admitted-session", WorkspaceSourceRun: source.RunID, AccountingSourceRun: source.RunID})
	if err != nil {
		t.Fatal(err)
	}
	prior, err := r.QueryCurrentWorkflow(t.Context(), source.Project, source.Task)
	if err != nil {
		t.Fatal(err)
	}
	stop := successResult(source)
	stop.CommandID, stop.ResultID = "unrestorable", "unrestorable"
	stop.Class, stop.Reason, stop.Outcome, stop.Outputs = "fatal_failure", "portable_source_unavailable", "", nil
	if _, err = r.Settle(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	recovered, err := r.RecoverTaskCompletion(t.Context(), startFreshWorkflowRecovery(t, r, source))
	if err != nil {
		t.Fatal(err)
	}
	assertFreshWorkflowClaim(t, r, source, prior, recovered)
	selection, err := r.QueryWorkContextSelection(t.Context(), source.Project, source.WorkflowRun, source.SessionPurpose, source.ContextKey)
	if err != nil || selection.Session != "admitted-session" || selection.ContextSourceRun != source.RunID || selection.WorkspaceSourceRun != source.RunID {
		t.Fatal("fresh recovery rewrote the old Session selection", selection, err)
	}
}

func TestFreshFixRecoveryIncludesAcceptedImplementationAccounting(t *testing.T) {
	r, source := freshWorkflowStageFixture(t, DevelopmentFix)
	assignment, err := r.ReadFixAssignment(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	stop := successResult(source)
	stop.CommandID, stop.ResultID, stop.Class, stop.Outcome, stop.Outputs = "fresh-fix-stop", "fresh-fix-stop", "fatal_failure", "", nil
	if _, err = r.Settle(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	c := startFreshWorkflowRecovery(t, r, source)
	binding, err := r.QueryTaskCompletionRecoveryBinding(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	if len(binding.Sources) != 2 || binding.Sources[0].WorkUnit != "seed" || binding.Sources[0].Runs[0] != assignment.Lineage.PreviousExecution || binding.Sources[1].WorkUnit != string(source.WorkUnit) {
		t.Fatal("missing accepted implementation accounting", binding)
	}
	recovered, err := r.RecoverTaskCompletion(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "claim-fresh-fix"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	got, err := r.ReadFixAssignment(t.Context(), *claim.Request)
	if err != nil || !reflect.DeepEqual(got, assignment) || !reflect.DeepEqual(claim.Request.Inputs, source.Inputs) || recovered.Stage != DevelopmentFix {
		t.Fatal("fresh Fix changed accepted assignment", got, err)
	}
}
