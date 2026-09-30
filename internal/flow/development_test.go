package flow

import (
	"crypto/sha256"
	"errors"
	"testing"
)

func TestDevelopmentOutcomesNeverCompleteBeforePublish(t *testing.T) {
	cases := []struct {
		stage   DevelopmentStage
		outcome DevelopmentOutcome
		next    DevelopmentStage
		reason  string
	}{
		{DevelopmentImplement, DevelopmentSubmitted, DevelopmentFinalize, ""},
		{DevelopmentFinalize, DevelopmentFinalized, DevelopmentPrepare, ""},
		{DevelopmentPrepare, DevelopmentClean, DevelopmentGate, ""},
		{DevelopmentPrepare, DevelopmentConflict, "", "integration_conflict"},
		{DevelopmentGate, DevelopmentGatePassed, DevelopmentReview, ""},
		{DevelopmentGate, DevelopmentGateViolation, DevelopmentFix, "expansion_unavailable"},
		{DevelopmentReview, DevelopmentReviewPassed, DevelopmentPublish, "integration_readiness_required"},
		{DevelopmentReview, DevelopmentChangesRequested, DevelopmentFix, "expansion_unavailable"},
		{DevelopmentFix, DevelopmentSubmitted, DevelopmentFinalize, ""},
		{DevelopmentPublish, DevelopmentHeadChanged, DevelopmentPrepare, "expansion_unavailable"},
		{DevelopmentPublish, DevelopmentRefConfirmed, "", "publish_unavailable"},
	}
	for _, tc := range cases {
		t.Run(string(tc.stage)+"/"+string(tc.outcome), func(t *testing.T) {
			c := developmentResult(t, tc.stage, tc.outcome)
			got, err := DecideDevelopmentResult(tc.stage, c)
			if err != nil {
				t.Fatal(err)
			}
			if got.TaskState == TaskSucceeded || got.Next != tc.next || got.ParkReason != tc.reason {
				t.Fatalf("decision: %+v", got)
			}
			if tc.reason != "" && got.TaskState != TaskParked {
				t.Fatalf("not parked: %+v", got)
			}
		})
	}
}

func developmentResult(t *testing.T, stage DevelopmentStage, outcome DevelopmentOutcome) SettleCommand {
	t.Helper()
	contract, err := DevelopmentContract(stage)
	if err != nil {
		t.Fatal(err)
	}
	c := SettleCommand{Class: "success", EffectState: "settled", ReplayClass: ReplaySideEffectFree, Outcome: string(outcome)}
	for _, p := range contract.Outputs {
		payload := []byte(`{"evidence":"fixture"}`)
		c.Outputs = append(c.Outputs, ArtifactOutput{Port: p.Name, Type: p.Type, Payload: payload, Digest: sha256.Sum256(payload)})
	}
	return c
}

func TestDevelopmentRejectsInvalidContractResults(t *testing.T) {
	base := developmentResult(t, DevelopmentReview, DevelopmentReviewPassed)
	cases := []struct {
		name   string
		mutate func(*SettleCommand)
	}{
		{"wrong outcome", func(c *SettleCommand) { c.Outcome = string(DevelopmentClean) }},
		{"missing report", func(c *SettleCommand) { c.Outputs = nil }},
		{"wrong digest", func(c *SettleCommand) { c.Outputs[0].Digest = [32]byte{} }},
		{"operational failure", func(c *SettleCommand) { c.Class = "retryable_failure" }},
		{"unknown effect", func(c *SettleCommand) { c.EffectState = "unknown" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := base
			c.Outputs = append([]ArtifactOutput(nil), base.Outputs...)
			tc.mutate(&c)
			if _, err := DecideDevelopmentResult(DevelopmentReview, c); err == nil {
				t.Fatal("accepted invalid result")
			}
		})
	}
	if _, err := DevelopmentContract("unknown"); !errors.Is(err, ErrDevelopmentContract) {
		t.Fatal(err)
	}
}

// A parked Publish leaf keeps the existing B2 completion/dependency owner
// closed without changing branch skip or incoming AND semantics.
func TestDevelopmentPublishParkKeepsDependentTaskClosed(t *testing.T) {
	task := Task{ID: "development", Workflow: WorkflowSpecification{
		Units:    []WorkUnit{{ID: "review"}, {ID: "publish"}},
		Required: []WorkID{"publish"},
	}}
	for _, outcome := range []DevelopmentOutcome{DevelopmentReviewPassed, DevelopmentChangesRequested} {
		result := developmentResult(t, DevelopmentReview, outcome)
		decision, err := DecideDevelopmentResult(DevelopmentReview, result)
		if err != nil {
			t.Fatal(err)
		}
		nodes := map[WorkID]WorkSnapshot{
			"review":  {State: WorkSucceeded, Outcome: string(outcome), HasHistory: true},
			"publish": {State: WorkParked},
		}
		state := completeTask(task, nil, nodes, nil)
		if state != decision.TaskState || state != TaskParked {
			t.Fatalf("completion: %s, decision: %+v", state, decision)
		}
		reasons := taskDependencies([]TaskEdge{{From: task.ID, To: "next", Kind: RequiresSuccess}}, "next", map[TaskID]TaskState{task.ID: state})
		if len(reasons) != 1 || reasons[0].Code != "waiting_dependency" {
			t.Fatalf("dependent admission: %+v", reasons)
		}
	}
}

func TestDevelopmentContractPortsAndCompletion(t *testing.T) {
	for _, stage := range []DevelopmentStage{DevelopmentImplement, DevelopmentFinalize, DevelopmentPrepare, DevelopmentGate, DevelopmentReview, DevelopmentFix, DevelopmentPublish} {
		c, err := DevelopmentContract(stage)
		if err != nil {
			t.Fatal(err)
		}
		if c.Stage != stage || c.CompletionLeaf != (stage == DevelopmentPublish) || len(c.Inputs) == 0 || len(c.Outputs) == 0 {
			t.Fatalf("contract: %+v", c)
		}
		for _, p := range append(c.Inputs, c.Outputs...) {
			if p.Type == "" || p.Name == "" {
				t.Fatalf("port: %+v", p)
			}
		}
		c.Outputs[0].Type = "changed"
		again, _ := DevelopmentContract(stage)
		if again.Outputs[0].Type == "changed" {
			t.Fatal("shared mutable contract")
		}
	}
}
