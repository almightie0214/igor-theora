package flow

import (
	"context"
	"crypto/sha256"
	"testing"
)

func TestConflictRepairFixedCandidateKeepsReviewAndPublishFences(t *testing.T) {
	for _, action := range []ConflictRepairAction{ConflictOriginalImplementer, ConflictIsolatedFixer} {
		t.Run(string(action), func(t *testing.T) {
			r, c := repairFixture(t, action)
			c = repairAssignment(t, r, c)
			receipt, err := r.ApplyConflictRepair(context.Background(), c)
			if err != nil {
				t.Fatal(err)
			}
			claim, err := r.Claim(context.Background(), ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "fix", ReplayClass: ReplaySideEffectFree})
			if err != nil || claim.Request == nil {
				t.Fatal(claim, err)
			}
			result := successResult(*claim.Request)
			result.CommandID, result.ResultID = "fixed-result", "fixed-result"
			result.Outcome = string(DevelopmentFixed)
			payload := []byte(`{"Object":"new-implementation","Digest":[1]}`)
			result.Outputs = []ArtifactOutput{{Port: "implementation", Type: "flow.development.implementation", Version: 1, Payload: payload, Digest: sha256.Sum256(payload)}}
			plan, err := r.PlanDevelopment(context.Background(), result)
			if err != nil {
				t.Fatal(err)
			}
			settled, err := r.SettleDevelopment(context.Background(), result, DevelopmentExpansionApplication{Plan: plan})
			if err != nil {
				t.Fatal(err)
			}
			if settled.Artifacts["implementation"].ProducerRun != claim.Request.RunID {
				t.Fatal("new Artifact lost producer")
			}
			assertConflictRepairInputs(t, r, c, receipt)
			runtime, err := r.QueryRuntime(context.Background(), c.Project, c.Goal)
			if err != nil {
				t.Fatal(err)
			}
			if runtime.Tasks[c.Task] == TaskSucceeded || runtime.Snapshot.Nodes[receipt.Nodes[4]].State != NodeParked {
				t.Fatal("repair authorization bypassed review/publish")
			}
			// Target reservation remains owned by the historical conflict until the
			// effect-aware settlement API releases it. Do not bypass that next owner.
			next, err := r.Claim(context.Background(), ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "next"})
			if err != nil || next.Request != nil {
				t.Fatal("unsettled target reservation bypassed", next, err)
			}
			assertFixedRepairReenters(t, r, c)
		})
	}
}
