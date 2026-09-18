package flow

import (
	"context"
	"crypto/sha256"
	"testing"
	"time"
)

func occupyIndependentIntegrationSlots(t *testing.T, r Root) {
	t.Helper()
	for _, project := range []ProjectKey{"sibling-one", "sibling-two"} {
		integrationReady(t, r, project, string(project), 0)
		claim, err := r.Claim(context.Background(), ClaimCommand{Project: project, Goal: "goal-id", CommandID: "active"})
		if err != nil || claim.Request == nil {
			t.Fatal(claim, err)
		}
	}
}

func TestIntegrationReleaseAfterSafePredecessorRecovery(t *testing.T) {
	ctx := context.Background()
	r := integrationRoot(t)
	b := integrationBundle("p", "repo:refs/heads/main", 0)
	b.Tasks[0].Graph.Nodes[0].Policy = &RetryPolicy{Revision: 1, MaxRetries: 1, OnExhausted: ExhaustedPark}
	if _, err := r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, b.Project)
	first, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "seed-first", ReplayClass: ReplaySideEffectFree})
	if err != nil || first.Request == nil {
		t.Fatal(first, err)
	}
	r = reopenDevelopmentDatabase(t, r)
	if err := r.Initialize(ctx, RuntimePolicy{Capacity: 8, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	if err := r.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	retry, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "seed-retry", ReplayClass: ReplaySideEffectFree})
	if err != nil || retry.Request == nil || retry.Request.Ordinal != first.Request.Ordinal {
		t.Fatal(retry, err)
	}
	settleRecoveredSeed(t, r, b, *retry.Request)
	prepare, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "prepare"})
	if err != nil || prepare.Request == nil {
		t.Fatal(prepare, err)
	}
	_, sample := conflictFixture(t, false)
	var payload struct {
		Conflict         ConflictReference
		ConflictEvidence IntegrationConflictEvidence
	}
	if err := decodeReviewJSON(sample.Outputs[0].Payload, &payload); err != nil {
		t.Fatal(err)
	}
	payload.ConflictEvidence.PreparationRun = prepare.Request.RunID
	result := developmentStageResult(*prepare.Request, DevelopmentPrepare, DevelopmentConflict, "conflict")
	result.Outputs[0].Payload = canonicalJSON(payload)
	result.Outputs[0].Digest = sha256.Sum256(result.Outputs[0].Payload)
	result.Outputs[0].Sources = []string{prepare.Request.Inputs["implementation"].ID, prepare.Request.Inputs["target"].ID}
	settleConflict(t, r, result)
	r = reopenDevelopmentDatabase(t, r)
	// Common conflict acceptance already owns release; reopening must preserve
	// that receipt rather than requesting a second release of an unreserved round.
	out := automaticConflictRelease(t, r, conflictReleaseCommand(t, r))
	if !out.Released || len(out.Quarantined) != 0 {
		t.Fatal(out)
	}
}

func TestIntegrationReleaseRetainsInterruptedUnknown(t *testing.T) {
	for _, replay := range []ReplayClass{ReplayUnknown, ReplaySideEffectFree} {
		t.Run(string(replay), func(t *testing.T) {
			ctx := context.Background()
			r := integrationRoot(t)
			integrationReady(t, r, "p", "repo:refs/heads/main", 0)
			claim, err := r.Claim(ctx, ClaimCommand{Project: "p", Goal: "goal-id", CommandID: "prepare", ReplayClass: replay})
			if err != nil || claim.Request == nil {
				t.Fatal(claim, err)
			}
			q := *claim.Request
			if replay == ReplaySideEffectFree {
				reserveUnresolvedIntegrationCall(t, r, q)
			}
			r = reopenDevelopmentDatabase(t, r)
			if err := r.Initialize(ctx, RuntimePolicy{Capacity: 8, LeaseDuration: time.Minute}); err != nil {
				t.Fatal(err)
			}
			if err := r.Recover(ctx); err != nil {
				t.Fatal(err)
			}
			out, err := r.SettleIntegrationReservation(ctx, SettleIntegrationReservationCommand{Project: q.Project, CommandID: "release", Reservation: q.Integration.Identity, SourceRun: q.RunID, ExpectedRevision: q.ExecutionGraph})
			if err == nil || out.Released {
				t.Fatal(out, err)
			}
		})
	}
}

func reserveUnresolvedIntegrationCall(t *testing.T, r Root, q ExecutionRequest) {
	t.Helper()
	ctx := context.Background()
	route := CallRoute{Provider: "provider", Group: "quota", Account: "account", Model: "model"}
	if err := r.ConfigureCallRoute(ctx, route, CallLimits{Provider: 4, Group: 4, Account: 4, Model: 4}); err != nil {
		t.Fatal(err)
	}
	out, err := r.ReserveCall(ctx, ReserveCallCommand{Project: q.Project, CommandID: "reserve", RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken, AgentRun: "agent", Invocation: "invocation", Dispatch: "dispatch", Route: route}, (ReserveCallCommand{Project: q.Project, CommandID: "reserve", RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken, AgentRun: "agent", Invocation: "invocation", Dispatch: "dispatch", Route: route}).ExecutionClaim())
	if err != nil || out.ReservationID == "" {
		t.Fatal(out, err)
	}
}

func settleRecoveredSeed(t *testing.T, r Root, b GoalBundle, q ExecutionRequest) {
	t.Helper()
	c := successResult(q)
	c.CommandID, c.ResultID = "seed-result", "seed-result"
	c.Outputs = nil
	for _, port := range b.Tasks[0].Graph.Nodes[0].Outputs {
		data := []byte("fixture")
		c.Outputs = append(c.Outputs, ArtifactOutput{Port: port.Name, Type: port.Type, Payload: data, Digest: sha256.Sum256(data)})
	}
	if _, err := r.Settle(context.Background(), c); err != nil {
		t.Fatal(err)
	}
}
