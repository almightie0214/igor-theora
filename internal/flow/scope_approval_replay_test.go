package flow

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestScopeApprovalReplaySkipsResourceResolution(t *testing.T) {
	r, b := previewFixture(t)
	request := ScopePreviewRequest{Project: b.Project, Selection: ExecutionScopeSelection{Mode: ScopeProject}, Resources: map[GoalID]map[NodeID]ExecutionResources{b.ID: {"a": {WritePaths: []string{t.TempDir()}}}}}
	c := scopeApprovalDraft(t, r, request, "approve")
	want, err := r.ApproveExecutionScope(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	r = reopenScopeStore(t, r)
	calls := 0
	resolver := func(map[GoalID]map[NodeID]ExecutionResources) (map[GoalID]map[NodeID]ExecutionResources, error) {
		calls++
		return nil, errors.New("filesystem unavailable")
	}
	got, err := r.approveExecutionScope(context.Background(), c, resolver)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, err)
	}
	if calls != 0 {
		t.Fatal("receipt replay accessed filesystem", calls)
	}
	c.PreviewDigest[0] ^= 1
	if _, err = r.approveExecutionScope(context.Background(), c, resolver); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatal("identity conflict accessed filesystem", calls)
	}
	r.Shutdown()
	if _, err = r.approveExecutionScope(context.Background(), c, resolver); !errors.Is(err, ErrRuntimeUnavailable) {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatal("shutdown owner accessed filesystem", calls)
	}
}

func TestScopeApprovalRechecksReceiptAfterResolution(t *testing.T) {
	r, b := previewFixture(t)
	c := scopeApprovalDraft(t, r, ScopePreviewRequest{Project: b.Project, Selection: ExecutionScopeSelection{Mode: ScopeProject}}, "approve")
	var want ExecutionScopeReceipt
	calls := 0
	resolver := func(map[GoalID]map[NodeID]ExecutionResources) (map[GoalID]map[NodeID]ExecutionResources, error) {
		calls++
		// A competing delivery commits while this command is resolving resources.
		// This must run outside both owner locks, and its receipt wins even when the
		// original resolution fails after the filesystem has changed.
		var err error
		want, err = r.ApproveExecutionScope(context.Background(), c)
		if err != nil {
			t.Fatal(err)
		}
		return nil, errors.New("filesystem changed during concurrent approval")
	}
	got, err := r.approveExecutionScope(context.Background(), c, resolver)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, err)
	}
	if calls != 1 || got.Revision != 1 {
		t.Fatal(calls, got)
	}
}
