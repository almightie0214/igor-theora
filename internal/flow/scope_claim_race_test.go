package flow

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestScopeClaimReplacementRacePreservesEarlierRun(t *testing.T) {
	for i := 0; i < 6; i++ {
		r, b := resourceRuntime(t)
		ctx := context.Background()
		request := ScopePreviewRequest{Project: b.Project, Selection: scopeUntil(DecisionSnapshot{Bundle: b}, "task-b")}
		replacement := scopeApprovalDraft(t, r, request, "replace")
		start := make(chan struct{})
		done := make(chan error, 1)
		go func() { <-start; _, err := r.ApproveExecutionScope(ctx, replacement); done <- err }()
		close(start)
		claim := scopeClaim(t, r, b, "racing")
		err := <-done
		if err != nil {
			// Claim-first changes the preview meaning, so the old approval must be stale.
			if !errors.Is(err, ErrScopePreviewStale) || claim.Request == nil || claim.Request.ScopeRevision != 1 {
				t.Fatal(claim, err)
			}
			approveUntil(t, r, b, "fresh-replace", "task-b")
		}
		current, err := r.QueryExecutionScope(ctx, b.Project)
		if err != nil || current.Revision != 2 {
			t.Fatal(current, err)
		}
		if claim.Request == nil {
			t.Fatal(claim)
		}
		if claim.Request.ScopeRevision == 2 && claim.Request.Task != "task-b" {
			t.Fatal("excluded claim after replacement", claim)
		}
		if _, err := r.ReadClaimMaterial(ctx, *claim.Request); err != nil {
			t.Fatal("prior Run lost authority", err)
		}
		replay := scopeClaim(t, r, b, "racing")
		if !reflect.DeepEqual(replay.Request, claim.Request) {
			t.Fatal(replay)
		}
		next := scopeClaim(t, r, b, "after-replacement")
		if next.Request != nil && next.Request.Task != "task-b" {
			t.Fatal(next)
		}
	}
}

func TestScopeClaimFiltersBeforeResourceValidation(t *testing.T) {
	r, b := resourceRuntime(t)
	approved := approveUntil(t, r, b, "task-b-only", "task-b")
	// The excluded higher-priority task has no resource declaration. It must not
	// block the included candidate or acquire its slot/resources.
	claim, err := r.Claim(context.Background(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "filtered", Resources: map[WorkID]ExecutionResources{"n-b": {}}})
	if err != nil || claim.Request == nil || claim.Request.Task != "task-b" || claim.Request.ScopeRevision != approved.Revision {
		t.Fatal(claim, err)
	}
}
