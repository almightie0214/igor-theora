package flow

import (
	"context"
	"database/sql"
	"reflect"
	"testing"
	"time"
)

func TestScopePreviewSharedCapacityAndResources(t *testing.T) {
	r, b := previewFixture(t)
	approvePolicyFixture(t, r, b.Project)
	ctx := context.Background()
	other := otherScopeGoal().Bundle
	if _, err := r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "other", Bundle: other}); err != nil {
		t.Fatal(err)
	}
	request := ScopePreviewRequest{Project: b.Project, Selection: ExecutionScopeSelection{Mode: ScopeProject}}
	p, err := r.PreviewExecutionScope(ctx, request)
	if err != nil || len(p.ClaimCandidates) != 2 || len(p.Parallel) == 0 {
		t.Fatal(p, err)
	}
	r.store.runtime.policy.Capacity = 1
	limited, err := r.PreviewExecutionScope(ctx, request)
	if err != nil || len(limited.ClaimCandidates) != 1 || limited.CandidateDigest != p.CandidateDigest {
		t.Fatal(limited, err)
	}
	r.store.runtime.policy.Capacity = 2
	request.Resources = map[GoalID]map[NodeID]ExecutionResources{
		b.ID:     {"a": {EffectKeys: []string{"shared-ref"}}},
		other.ID: {"other-node": {EffectKeys: []string{"shared-ref"}}},
	}
	conflict, err := r.PreviewExecutionScope(ctx, request)
	if err != nil || len(conflict.ClaimCandidates) != 1 || conflict.CandidateDigest == p.CandidateDigest {
		t.Fatal(conflict, err)
	}
	found := false
	for _, node := range conflict.Nodes {
		found = found || hasReason(node.Reasons, "resource_wait")
	}
	if !found {
		t.Fatal("missing physical resource wait")
	}
	delete(request.Resources, other.ID)
	if _, err := r.PreviewExecutionScope(ctx, request); err == nil {
		t.Fatal("incomplete resource map accepted")
	}
}

func TestScopePreviewOutsideUnknownEffectAndNoReservation(t *testing.T) {
	r, b := previewFixture(t)
	ctx := context.Background()
	other := otherScopeGoal().Bundle
	if _, err := r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "other", Bundle: other}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, b.Project)
	claim, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: other.ID, CommandID: "outside", Resources: map[NodeID]ExecutionResources{"other-node": {EffectKeys: []string{"shared"}}}})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	// Model the persisted quarantine evidence without changing current membership.
	if _, err = r.store.db.Exec("UPDATE flow_slots SET state='quarantined' WHERE run_id=?", claim.Request.RunID); err != nil {
		t.Fatal(err)
	}
	request := ScopePreviewRequest{Project: b.Project, Selection: scopeUntil(DecisionSnapshot{Bundle: b}, "d"), Resources: map[GoalID]map[NodeID]ExecutionResources{b.ID: {"a": {EffectKeys: []string{"shared"}}}}}
	before := queryCounts(t, r)
	p, err := r.PreviewExecutionScope(ctx, request)
	if err != nil || len(p.ExistingRuns) != 1 || p.ExistingRuns[0].Included || p.ExistingRuns[0].SlotState != "quarantined" || len(p.ClaimCandidates) != 0 {
		t.Fatal(p, err)
	}
	if !hasReason(p.Nodes[0].Reasons, "resource_wait") {
		t.Fatal(p.Nodes)
	}
	if after := queryCounts(t, r); after != before {
		t.Fatal(before, after)
	}
	var resources int
	if err = r.store.db.QueryRow("SELECT count(*) FROM flow_execution_resources").Scan(&resources); err != nil || resources != 1 {
		t.Fatal(resources, err)
	}
}

func TestScopePreviewTargetIgnoresUnrelatedBrokenProjection(t *testing.T) {
	r, b := previewFixture(t)
	other := otherScopeGoal().Bundle
	if _, err := r.Publish(context.Background(), PublishCommand{Project: b.Project, CommandID: "other", Bundle: other}); err != nil {
		t.Fatal(err)
	}
	approvePolicyFixture(t, r, b.Project)
	request := ScopePreviewRequest{Project: b.Project, Selection: scopeUntil(DecisionSnapshot{Bundle: b}, "d")}
	if _, err := r.ApproveExecutionScope(context.Background(), scopeApprovalDraft(t, r, request, "selected-scope")); err != nil {
		t.Fatal(err)
	}
	if _, err := r.store.db.Exec("DELETE FROM flow_nodes WHERE project=? AND task_id=?", b.Project, other.Tasks[0].ID); err != nil {
		t.Fatal(err)
	}
	p, err := r.PreviewExecutionScope(context.Background(), request)
	if err != nil || len(p.Decision.Required) != 3 || len(p.Graphs) != 2 {
		t.Fatal(p, err)
	}
	if work, err := r.QueryAdmissionWork(context.Background(), b.Project); err != nil || len(work) == 0 {
		t.Fatal(work, err)
	}
	if _, err = r.PreviewExecutionScope(context.Background(), ScopePreviewRequest{Project: b.Project, Selection: ExecutionScopeSelection{Mode: ScopeProject}}); err == nil {
		t.Fatal("project-wide preview accepted broken projection")
	}
}

func TestScopePreviewSnapshotSurvivesConcurrentPublish(t *testing.T) {
	r, b := previewFixture(t)
	ctx := context.Background()
	if _, err := r.store.db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		t.Fatal(err)
	}
	tx, err := r.store.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	clock := r.store.runtime
	clock.policy.Now = func() time.Time {
		other := otherScopeGoal().Bundle
		if _, err := r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "concurrent", Bundle: other}); err != nil {
			t.Fatal(err)
		}
		return time.Now()
	}
	snapshot, err := loadScopePreviewSnapshot(ctx, tx, b.Project, ExecutionScopeSelection{Mode: ScopeProject}, &clock)
	if err != nil || len(snapshot.Goals) != 1 {
		t.Fatal(snapshot, err)
	}
	p, err := buildScopePreview(ScopePreviewRequest{Project: b.Project, Selection: ExecutionScopeSelection{Mode: ScopeProject}}, snapshot)
	if err != nil || len(p.Graphs) != 1 || len(p.Decision.Required) != 7 {
		t.Fatal(p, err)
	}
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	fresh, err := r.PreviewExecutionScope(ctx, ScopePreviewRequest{Project: b.Project, Selection: ExecutionScopeSelection{Mode: ScopeProject}})
	if err != nil || len(fresh.Graphs) != 2 || fresh.CandidateDigest == p.CandidateDigest {
		t.Fatal(fresh, err)
	}
}

func TestScopePreviewDigestSemanticFencesAndCanonicalSelection(t *testing.T) {
	s := scopeFixture()
	q := RuntimeQuery{Snapshot: s, Nodes: map[NodeID]NodeRuntimeEvidence{}}
	snapshot := scopePreviewSnapshot{Goals: []RuntimeQuery{q}, Observation: DecisionObservation{Capacity: 2}}
	request := ScopePreviewRequest{Project: s.Bundle.Project, Selection: scopeUntil(s, "d", "e")}
	base, err := buildScopePreview(request, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	request.Selection = scopeUntil(s, "e", "d", "e")
	duplicate, err := buildScopePreview(request, snapshot)
	if err != nil || duplicate.CandidateDigest != base.CandidateDigest {
		t.Fatal(duplicate, err)
	}
	for _, tc := range []struct {
		name   string
		change func(*scopePreviewSnapshot)
	}{
		{"graph", func(s *scopePreviewSnapshot) { s.Goals[0].Snapshot.Bundle.Graph.Revision++ }},
		{"scope", func(s *scopePreviewSnapshot) {
			s.Revision = 1
			s.Members = []ScopeTaskRef{{Goal: q.Snapshot.Bundle.ID, Task: "g"}}
		}},
		{"completion", func(s *scopePreviewSnapshot) { s.Goals[0].Snapshot.Nodes["a"] = succeeded() }},
		{"failed", func(s *scopePreviewSnapshot) { s.Goals[0].Snapshot.Nodes["a"] = NodeSnapshot{State: NodeFailed} }},
		{"park_reason", func(s *scopePreviewSnapshot) {
			s.Goals[0].Nodes["a"] = NodeRuntimeEvidence{Reasons: []DecisionReason{{Code: "unknown_effect"}}}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			next := scopePreviewSnapshot{Goals: []RuntimeQuery{{Snapshot: scopeFixture(), Nodes: map[NodeID]NodeRuntimeEvidence{}}}, Observation: snapshot.Observation}
			tc.change(&next)
			p, err := buildScopePreview(request, next)
			if err != nil || p.CandidateDigest == base.CandidateDigest {
				t.Fatal(p, err)
			}
			if tc.name == "scope" && (p.Change.Kind != "replace" || !reflect.DeepEqual(p.Change.Removed, next.Members)) {
				t.Fatal(p.Change)
			}
		})
	}
}

func TestScopePreviewRetryElapsedDoesNotChangeDigest(t *testing.T) {
	r, b := previewFixture(t)
	approvePolicyFixture(t, r, b.Project)
	ctx := context.Background()
	now := time.Now()
	r.store.runtime.policy.Now = func() time.Time { return now }
	if _, err := r.store.db.Exec("UPDATE flow_nodes SET retry_delay_ns=? WHERE project=? AND id='a'", int64(time.Minute), b.Project); err != nil {
		t.Fatal(err)
	}
	request := ScopePreviewRequest{Project: b.Project, Selection: scopeUntil(DecisionSnapshot{Bundle: b}, "d")}
	waiting, err := r.PreviewExecutionScope(ctx, request)
	if err != nil || len(waiting.ClaimCandidates) != 0 || !hasReason(waiting.Nodes[0].Reasons, "retry_wait") {
		t.Fatal(waiting, err)
	}
	now = now.Add(2 * time.Minute)
	ready, err := r.PreviewExecutionScope(ctx, request)
	if err != nil || len(ready.ClaimCandidates) != 1 || ready.CandidateDigest != waiting.CandidateDigest {
		t.Fatal(ready, err)
	}
}
