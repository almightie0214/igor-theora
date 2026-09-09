package flow

import (
	"context"
	"reflect"
	"testing"
	"time"
)

func previewFixture(t *testing.T) (Root, GoalBundle) {
	t.Helper()
	ctx := context.Background()
	r, err := Open(ctx, fileDatabase(t, storePath(t)))
	if err != nil {
		t.Fatal(err)
	}
	b := scopeFixture().Bundle
	if _, err = r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	if err = r.Initialize(ctx, RuntimePolicy{Capacity: 2, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	return r, b
}

func TestScopePreviewReadOnlyAndDigest(t *testing.T) {
	r, b := previewFixture(t)
	approvePolicyFixture(t, r, b.Project)
	ctx := context.Background()
	request := ScopePreviewRequest{Project: b.Project, Selection: scopeUntil(DecisionSnapshot{Bundle: b}, "d")}
	before := queryCounts(t, r)
	p, err := r.PreviewExecutionScope(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(requiredScopeIDs(p.Decision), []TaskID{"a", "b", "d"}) || len(p.Graphs) != 1 || p.ScopeRevision != 0 || p.Change.Kind != "add" || len(p.Change.Added) != 3 || len(p.ClaimCandidates) != 1 {
		t.Fatalf("preview: %+v", p)
	}
	if p.CandidateDigest == ([32]byte{}) {
		t.Fatal("missing digest")
	}
	again, err := r.PreviewExecutionScope(ctx, request)
	if err != nil || !reflect.DeepEqual(p, again) {
		t.Fatalf("unstable preview: %+v %v", again, err)
	}
	if after := queryCounts(t, r); before != after {
		t.Fatalf("preview wrote state: %v -> %v", before, after)
	}
}

func TestScopePreviewCapacityAndRunDigest(t *testing.T) {
	r, b := previewFixture(t)
	ctx := context.Background()
	request := ScopePreviewRequest{Project: b.Project, Selection: scopeUntil(DecisionSnapshot{Bundle: b}, "d")}
	approveClaimFixture(t, r, b.Project)
	p, err := r.PreviewExecutionScope(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	// Slot availability is observational, not a change to the approved work.
	r.store.runtime.policy.Capacity = 1
	capacity, err := r.PreviewExecutionScope(ctx, request)
	if err != nil || capacity.CandidateDigest != p.CandidateDigest || capacity.Observation.Capacity != 1 {
		t.Fatal(capacity, err)
	}
	claim, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "claim"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	running, err := r.PreviewExecutionScope(ctx, request)
	if err != nil || running.CandidateDigest == p.CandidateDigest || len(running.ExistingRuns) != 1 || !running.ExistingRuns[0].Included {
		t.Fatal(running, err)
	}
}

func TestScopePreviewFailedAndParkedReasons(t *testing.T) {
	for _, state := range []NodeState{NodeFailed, NodeParked} {
		t.Run(string(state), func(t *testing.T) {
			r, b := previewFixture(t)
			reason := canonicalJSON([]DecisionReason{{Code: "operator_recovery_required"}})
			if _, err := r.store.db.Exec("UPDATE flow_nodes SET state=?,reason=? WHERE project=? AND id='b'", state, reason, b.Project); err != nil {
				t.Fatal(err)
			}
			p, err := r.PreviewExecutionScope(context.Background(), ScopePreviewRequest{Project: b.Project, Selection: scopeUntil(DecisionSnapshot{Bundle: b}, "d")})
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, n := range p.Nodes {
				if n.Ref.Task == "b" {
					found = n.State == state && hasReason(n.Reasons, "operator_recovery_required")
				}
			}
			if !found || len(p.Decision.Required) != 3 {
				t.Fatalf("hidden prerequisite: %+v", p)
			}
		})
	}
}

func TestScopePreviewMatchesClaimNodeKeyOrder(t *testing.T) {
	for _, tc := range []struct {
		name     string
		capacity int
		resource bool
		wait     string
	}{
		{"capacity", 1, false, "capacity_wait"},
		{"resource", 2, true, "resource_wait"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, b := previewNodeKeyFixture(t, tc.capacity)
			approveClaimFixture(t, r, b.Project)
			var resources map[NodeID]ExecutionResources
			request := ScopePreviewRequest{Project: b.Project, Selection: ExecutionScopeSelection{Mode: ScopeProject}}
			if tc.resource {
				resources = map[NodeID]ExecutionResources{"a": {EffectKeys: []string{"shared"}}, "z": {EffectKeys: []string{"shared"}}}
				request.Resources = map[GoalID]map[NodeID]ExecutionResources{b.ID: resources}
			}
			p, err := r.PreviewExecutionScope(context.Background(), request)
			if err != nil {
				t.Fatal(err)
			}
			claim, err := r.Claim(context.Background(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "claim", Resources: resources})
			if err != nil || claim.Request == nil {
				t.Fatal(claim, err)
			}
			if claim.Request.Node != "z" {
				t.Fatalf("Claim did not use Node.Key: %+v", claim.Request)
			}
			if len(p.ClaimCandidates) != 1 || p.ClaimCandidates[0].Node != claim.Request.Node {
				t.Fatalf("preview candidates %+v differ from Claim %s", p.ClaimCandidates, claim.Request.Node)
			}
			if p.Nodes[0].Node != "a" || !hasReason(p.Nodes[0].Reasons, tc.wait) {
				t.Fatalf("missing losing candidate wait: %+v", p.Nodes)
			}
		})
	}
}

func previewNodeKeyFixture(t *testing.T, capacity int) (Root, GoalBundle) {
	t.Helper()
	ctx := context.Background()
	r, err := Open(ctx, fileDatabase(t, storePath(t)))
	if err != nil {
		t.Fatal(err)
	}
	b := scopeFixture().Bundle
	b.Tasks = b.Tasks[:1]
	b.Edges = nil
	g := &b.Tasks[0].Graph
	first := g.Nodes[0]
	first.ID, first.Key = "a", "z"
	second := first
	second.ID, second.Key = "z", "a"
	g.Nodes = []Node{first, second}
	g.CompletionNodes = []NodeID{"a", "z"}
	if _, err = r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	if err = r.Initialize(ctx, RuntimePolicy{Capacity: capacity, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	return r, b
}

func hasReason(reasons []DecisionReason, code string) bool {
	for _, reason := range reasons {
		if reason.Code == code {
			return true
		}
	}
	return false
}
