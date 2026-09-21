package flow

import (
	"context"
	"testing"
	"time"
)

func TestSettledPreflightFailureConnectsInvestigation(t *testing.T) {
	for _, reason := range []string{"executor_preflight_failed", "execution_investigation_required", "runtime_state_conflict"} {
		t.Run(reason, func(t *testing.T) { assertSettledInvestigation(t, reason) })
	}
}

func assertSettledInvestigation(t *testing.T, reason string) {
	t.Helper()
	ctx := context.Background()
	r, err := Open(ctx, fileDatabase(t, storePath(t)))
	if err != nil {
		t.Fatal(err)
	}
	bundle := validBundle()
	if _, err := r.Publish(ctx, PublishCommand{Project: bundle.Project, CommandID: "publish", Bundle: bundle}); err != nil {
		t.Fatal(err)
	}
	if err := r.Initialize(ctx, RuntimePolicy{Capacity: 1, LeaseDuration: time.Minute, Now: time.Now}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, bundle.Project)
	claim, err := r.Claim(ctx, ClaimCommand{Project: bundle.Project, Goal: bundle.ID, CommandID: "preflight"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	result := successResult(*claim.Request)
	result.Class, result.EffectState, result.Reason = "parked", "settled", reason
	result.Outcome, result.Outputs, result.RemainingWork = "", nil, "inspect the rejected input before execution"
	if _, err := r.Settle(ctx, result); err != nil {
		t.Fatal(err)
	}
	items, err := r.QueryInvestigations(ctx, bundle.Project)
	if err != nil || len(items) != 1 || items[0].Source.Run != claim.Request.RunID || items[0].Source.EffectState != "settled" || items[0].Source.Reason != result.Reason {
		t.Fatal("proven no-start error had no investigation owner", items, err)
	}
}
