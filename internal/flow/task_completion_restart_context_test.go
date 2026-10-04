package flow

import (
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

func TestTaskCompletionNewStartRegistersAllAuthoredContextFamilies(t *testing.T) {
	original := prerequisiteBundle().Tasks[0].Workflow
	original.Units[0].ContextKey = "implementation:main"
	before := canonicalJSON(original)
	a := registeredSpecification(freshStartSpecification(original, "start-a"), "workflow-a")
	b := registeredSpecification(freshStartSpecification(original, "start-b"), "workflow-b")
	if len(a.Units) != len(original.Units) || len(a.Requirements) != len(original.Requirements) || len(a.Required) != len(original.Required) {
		t.Fatal("Start dropped authored work or dependencies", a)
	}
	for i, unit := range a.Units {
		if lineageNode(original, unit.AuthoredWork).ID == "" || unit.SourceWork != "" || unit.ID == b.Units[i].ID || unit.WorkflowRun == b.Units[i].WorkflowRun {
			t.Fatal("new Start reused old identity or recovery lineage", unit, b.Units[i])
		}
	}
	for _, edge := range original.Requirements {
		found := false
		for _, registered := range a.Requirements {
			if lineageNode(a, registered.From).AuthoredWork == edge.From && lineageNode(a, registered.To).AuthoredWork == edge.To {
				found = true
			}
		}
		if !found {
			t.Fatal("Start lost authored prerequisite", edge)
		}
	}
	if !reflect.DeepEqual(before, canonicalJSON(original)) {
		t.Fatal("Start rewrote original authored context")
	}
}

func TestTaskCompletionNewStartNormalizesContextWithoutBorrowingWorkflow(t *testing.T) {
	original := WorkflowSpecification{Units: []WorkUnit{{ID: "work", Key: "work", ExecutorKey: "opaque"}}}
	first := registeredSpecification(freshStartSpecification(original, "start-a"), "workflow-a")
	replay := registeredSpecification(freshStartSpecification(original, "start-a"), "workflow-a")
	next := registeredSpecification(freshStartSpecification(original, "start-b"), "workflow-b")
	if !reflect.DeepEqual(first, replay) || first.Units[0].ContextKey == "" {
		t.Fatal("same accepted Start lost deterministic context", first, replay)
	}
	if first.Units[0].ID == next.Units[0].ID || first.Units[0].WorkflowRun == next.Units[0].WorkflowRun {
		t.Fatal("different Start shared context selection identity", first, next)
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
	recovered := startFreshWorkflowRecovery(t, r, source)
	assertFreshWorkflowClaim(t, r, source, prior, recovered)
	selection, err := r.QueryWorkContextSelection(t.Context(), source.Project, source.WorkflowRun, source.SessionPurpose, source.ContextKey)
	if err != nil || selection.Session != "admitted-session" || selection.ContextSourceRun != source.RunID || selection.WorkspaceSourceRun != source.RunID {
		t.Fatal("fresh recovery rewrote the old Session selection", selection, err)
	}
}

func TestFreshStartAfterFixDoesNotInheritAcceptedImplementationAccounting(t *testing.T) {
	r, source := freshWorkflowStageFixture(t, DevelopmentFix)
	if _, err := r.ReadFixAssignment(t.Context(), source); err != nil {
		t.Fatal(err)
	}
	prior, err := r.QueryCurrentWorkflow(t.Context(), source.Project, source.Task)
	if err != nil {
		t.Fatal(err)
	}
	stop := successResult(source)
	stop.CommandID, stop.ResultID, stop.Class, stop.Outcome, stop.Outputs = "fresh-fix-stop", "fresh-fix-stop", "fatal_failure", "", nil
	if _, err = r.Settle(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	started := startFreshWorkflowRecovery(t, r, source)
	assertFreshWorkflowClaim(t, r, source, prior, started)
}
