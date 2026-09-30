package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func fixTestCrew(t *testing.T, c CrewMaterial, role string) CrewMaterial {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(c.content), &m); err != nil {
		t.Fatal(err)
	}
	m["Role"].(map[string]any)["ID"] = role
	m["Agent"].(map[string]any)["Role"] = role
	contract := m["Contract"].(map[string]any)
	contract["Role"] = role
	raw, _ := json.Marshal(m)
	out, err := CaptureCrewMaterial(raw, sha256.Sum256(raw))
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func fixFixture(t *testing.T, mode string) (*Store, FixCommand, RunManifest, LoopResult) {
	t.Helper()
	ctx := context.Background()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "fix.sqlite"))
	c := manifestFixture(t, s)
	c.Crew = fixTestCrew(t, c.Crew, "implementer")
	old, err := admitSessionFixture(s, ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	result, _, err := s.beginLoop(ctx, LoopCommand{Run: old.ID, Lane: c.Lane})
	if err != nil {
		t.Fatal(err)
	}
	result.Run, result.ManifestDigest, result.Outcome = old.ID, old.Digest, "submitted"
	result.Progress = ProgressCheckpoint{Report: "private implementation context", ContextView: "private-view"}
	result.Budget.InputTokens = 123
	if err := s.recordBudget(ctx, old.ID, *result.Budget); err != nil {
		t.Fatal(err)
	}
	result.Budget.Checkpoint, result.Budget.CheckpointRun = result.Progress, old.ID
	if err = s.saveLoop(ctx, &result); err != nil {
		t.Fatal(err)
	}
	if mode == "isolated_fixer" {
		c.Crew = fixTestCrew(t, c.Crew, "fixer")
	}
	implementation := []byte("implementation")
	v := flow.ReviewVerdict{Verdict: flow.DevelopmentChangesRequested, Binding: flow.ReviewBinding{Candidate: flow.ReviewCandidateReference{Object: "candidate", Digest: [32]byte{1}}, Gate: flow.ReviewGateReference{Path: "gate", Digest: [32]byte{2}}, Head: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Commit: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Tree: "cccccccccccccccccccccccccccccccccccccccc"}, Findings: []flow.ReviewFinding{{ID: "f", Severity: "P2", Path: "x.go", StartLine: 1, EndLine: 1, Summary: "bug", Detail: "fix"}}}
	a, err := flow.NewFixAssignment(v, flow.FixLineage{Project: "p", Goal: "g", Task: "t", SourceRun: "review", PreviousRun: string(old.ID), PreviousExecution: old.Admission.Origin.WorkExecution.RunID, FinalizationExecution: "finalization-run", ImplementationDigest: sha256.Sum256(implementation)}, 2)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(a)
	q := *c.Origin.WorkExecution
	q.WorkUnit, q.RunID = "fix", "fix-run"
	q.ContextSourceRun = old.Admission.Origin.WorkExecution.RunID
	q.WorkspaceSourceRun, q.AccountingSourceRun = q.ContextSourceRun, q.ContextSourceRun
	q.Material = &TaskMaterial{GoalObjective: "goal", TaskObjective: "task", WorkUnit: json.RawMessage(`{"ID":"fix"}`), Inputs: map[string]InputMaterial{}}
	bindings := map[string]json.RawMessage{}
	for name, payload := range map[string][]byte{"assignment": raw, "implementation": implementation} {
		bindings[name] = json.RawMessage(`{}`)
		q.Material.Inputs[name] = InputMaterial{Binding: bindings[name], Digest: sha256.Sum256(payload), Payload: payload}
	}
	q.Inputs, _ = json.Marshal(bindings)
	bindFixtureSessionPreparation(&q, *old.Admission.SessionPreparation)
	return s, FixCommand{Request: q, Crew: c.Crew, Budget: c.Budget, Execution: c.Execution, PreviousLane: c.Lane}, old, result
}

func gateFixFixture(t *testing.T) (*Store, FixCommand, RunManifest, LoopResult) {
	t.Helper()
	s, c, old, result := fixFixture(t, "original_implementer_resume")
	var assignment FixAssignmentMaterial
	if err := json.Unmarshal(c.Request.Material.Inputs["assignment"].Payload, &assignment); err != nil {
		t.Fatal(err)
	}
	assignment.Review = nil
	assignment.Gate = json.RawMessage(`{"Outcome":"hard_violation"}`)
	raw, _ := json.Marshal(assignment)
	input := c.Request.Material.Inputs["assignment"]
	input.Payload, input.Digest = raw, sha256.Sum256(raw)
	c.Request.Material.Inputs["assignment"] = input
	return s, c, old, result
}

func TestFixAdmissionRoutesAndCumulativeBudget(t *testing.T) {
	for _, mode := range []string{"original_implementer_resume"} {
		t.Run(mode, func(t *testing.T) {
			s, c, old, terminal := fixFixture(t, mode)
			ctx := context.Background()
			m, err := s.AdmitFix(ctx, c)
			if err != nil {
				t.Fatal(err)
			}
			if m.ID == old.ID || m.Admission.Fix.Mode != mode {
				t.Fatal("terminal run reopened")
			}
			same := m.Admission.Lane == old.Admission.Lane
			if same != (mode == "original_implementer_resume") {
				t.Fatal("lane routing")
			}
			if (len(m.Admission.Origin.WorkExecution.Checkpoint) > 0) != same {
				t.Fatal("private checkpoint isolation")
			}
			again, err := s.AdmitFix(ctx, c)
			if err != nil || !reflect.DeepEqual(m, again) {
				t.Fatal("replay", err)
			}
			next, _, err := s.beginLoop(ctx, LoopCommand{Run: m.ID, Lane: m.Admission.Lane})
			if err != nil || next.Budget.InputTokens != 123 || next.Budget.Identity != terminal.Budget.Identity {
				t.Fatal("usage reset", next, err)
			}
			before, _ := s.Manifest(ctx, c.PreviousLane, old.ID)
			if !reflect.DeepEqual(before, old) {
				t.Fatal("predecessor mutated")
			}
		})
	}
}

func TestFixAdmissionRejectsReviewerAndUnknownEffect(t *testing.T) {
	s, c, _, _ := fixFixture(t, "original_implementer_resume")
	c.Crew = fixTestCrew(t, c.Crew, "reviewer")
	if _, err := s.AdmitFix(context.Background(), c); err == nil {
		t.Fatal("reviewer fixes")
	}
	s, c, old, result := fixFixture(t, "original_implementer_resume")
	result.Budget.UnsettledEffects = []string{"unknown"}
	raw, _ := json.Marshal(result)
	if _, err := s.db.Exec(`UPDATE studio_loops SET result=? WHERE run_id=?`, raw, old.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AdmitFix(context.Background(), c); err == nil {
		t.Fatal("unknown effect discarded")
	}
}

func TestGateFixAssignmentRequiresOneTypedSource(t *testing.T) {
	_, c, _, _ := gateFixFixture(t)
	if _, err := fixAssignment(c.Request); err != nil {
		t.Fatal("Gate-backed assignment rejected", err)
	}
	var assignment FixAssignmentMaterial
	if err := json.Unmarshal(c.Request.Material.Inputs["assignment"].Payload, &assignment); err != nil {
		t.Fatal(err)
	}
	assignment.Review = json.RawMessage(`{"Findings":[]}`)
	raw, _ := json.Marshal(assignment)
	input := c.Request.Material.Inputs["assignment"]
	input.Payload, input.Digest = raw, sha256.Sum256(raw)
	c.Request.Material.Inputs["assignment"] = input
	if _, err := fixAssignment(c.Request); err == nil {
		t.Fatal("assignment with Review and Gate sources accepted")
	}
}
