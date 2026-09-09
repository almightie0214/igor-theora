package flow

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func scopeApprovalDraft(t *testing.T, r Root, request ScopePreviewRequest, id string) ApproveExecutionScopeCommand {
	t.Helper()
	p, err := r.PreviewExecutionScope(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	return ApproveExecutionScopeCommand{Project: request.Project, CommandID: id, Selection: request.Selection, Resources: request.Resources, ExpectedScopeRevision: p.ScopeRevision, ExpectedGraphs: p.Graphs, PreviewDigest: p.CandidateDigest}
}

func TestScopeApprovalDurableReplayAndReplacement(t *testing.T) {
	r, b := previewFixture(t)
	ctx := context.Background()
	request := ScopePreviewRequest{Project: b.Project, Selection: ExecutionScopeSelection{Mode: ScopeProject}}
	c := scopeApprovalDraft(t, r, request, "approve")
	before := queryCounts(t, r)
	first, err := r.ApproveExecutionScope(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if first.Revision != 1 || len(first.Members) != 7 || first.Change.Kind != "add" {
		t.Fatal(first)
	}
	assertScopeApprovalReplay(t, r, c, first)
	request.Selection = scopeUntil(DecisionSnapshot{Bundle: b}, "d")
	replacement := scopeApprovalDraft(t, r, request, "replace")
	if replacement.ExpectedScopeRevision != 1 {
		t.Fatal(replacement)
	}
	second, err := r.ApproveExecutionScope(ctx, replacement)
	if err != nil || second.Revision != 2 || len(second.Change.Removed) != 4 {
		t.Fatal(second, err)
	}
	assertScopeApprovalReplay(t, r, c, first)
	active, err := r.QueryExecutionScope(ctx, b.Project)
	if err != nil || !reflect.DeepEqual(active, second) {
		t.Fatal(active, err)
	}
	after := queryCounts(t, r)
	if after[2] != before[2] || after[3] != before[3] || after[4] != before[4] {
		t.Fatal("approval created Run", before, after)
	}
	changed := c
	changed.PreviewDigest[0] ^= 1
	if _, err = r.ApproveExecutionScope(ctx, changed); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatal(err)
	}
}

func assertScopeApprovalReplay(t *testing.T, r Root, c ApproveExecutionScopeCommand, want ExecutionScopeReceipt) {
	t.Helper()
	got, err := r.ApproveExecutionScope(context.Background(), c)
	if err != nil || !reflect.DeepEqual(want, got) {
		t.Fatal(got, err)
	}
}

func prepareStaleRunFixture(t *testing.T, r Root, b GoalBundle, kind string) uint64 {
	t.Helper()
	if kind == "run" {
		approveClaimFixture(t, r, b.Project)
		return 1
	}
	return 0
}

func TestScopeApprovalStaleAndCapacity(t *testing.T) {
	for _, kind := range []string{"scope", "graph", "digest", "publish", "run", "capacity"} {
		t.Run(kind, func(t *testing.T) {
			r, b := previewFixture(t)
			ctx := context.Background()
			request := ScopePreviewRequest{Project: b.Project, Selection: ExecutionScopeSelection{Mode: ScopeProject}}
			expectedRevision := prepareStaleRunFixture(t, r, b, kind)
			c := scopeApprovalDraft(t, r, request, "approve")
			switch kind {
			case "scope":
				c.ExpectedScopeRevision++
			case "graph":
				c.ExpectedGraphs[0].Graph.Revision++
			case "digest":
				c.PreviewDigest[0] ^= 1
			case "publish":
				_, err := r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "other", Bundle: otherScopeGoal().Bundle})
				if err != nil {
					t.Fatal(err)
				}
			case "run":
				_, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "claim"})
				if err != nil {
					t.Fatal(err)
				}
			case "capacity":
				r.store.runtime.policy.Capacity = 1
			}
			receipt, err := r.ApproveExecutionScope(ctx, c)
			if kind == "capacity" {
				if err != nil || receipt.Revision != 1 {
					t.Fatal(receipt, err)
				}
				return
			}
			if !errors.Is(err, ErrScopePreviewStale) {
				t.Fatal(err)
			}
			active, err := r.QueryExecutionScope(ctx, b.Project)
			if err != nil || active.Revision != expectedRevision {
				t.Fatal(active, err)
			}
		})
	}
}
