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
	limited, err := r.PreviewExecutionScope(ctx, request)
	if err != nil || len(limited.ClaimCandidates) != 2 || limited.CandidateDigest != p.CandidateDigest {
		t.Fatal(limited, err)
	}
	request.Resources = map[GoalID]map[WorkID]ExecutionResources{
		b.ID:     {"a": {EffectKeys: []string{"shared-ref"}}},
		other.ID: {"other-node": {EffectKeys: []string{"shared-ref"}}},
	}
	conflict, err := r.PreviewExecutionScope(ctx, request)
	if err != nil || len(conflict.ClaimCandidates) != 1 || conflict.CandidateDigest == p.CandidateDigest {
		t.Fatal(conflict, err)
	}
	found := false
	for _, node := range conflict.Units {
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

func TestScopePreviewOutsideUnjoinedUnknownEffectAndNoReservation(t *testing.T) {
	r, b := previewFixture(t)
	ctx := context.Background()
	other := otherScopeGoal().Bundle
	if _, err := r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "other", Bundle: other}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, b.Project)
	claim, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: other.ID, CommandID: "outside", Resources: map[WorkID]ExecutionResources{currentFixtureWork(t, r, ExecutionRequest{Project: b.Project, Goal: other.ID, Task: other.Tasks[0].ID}, "other-node"): {EffectKeys: []string{"shared"}}}})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	// An observation does not mean the executor has physically joined.
	result := SettleCommand{Project: claim.Request.Project, RunID: claim.Request.RunID, CommandID: "outside-unknown", ResultID: "outside-unknown", Class: "effect_unknown", EffectState: "unknown"}
	if _, err = r.ObserveExecution(ctx, result); err != nil {
		t.Fatal(err)
	}
	request := ScopePreviewRequest{Project: b.Project, Selection: scopeUntil(DecisionSnapshot{Bundle: b}, "d"), Resources: map[GoalID]map[WorkID]ExecutionResources{b.ID: {currentFixtureWork(t, r, ExecutionRequest{Project: b.Project, Goal: b.ID, Task: "a"}, "a"): {EffectKeys: []string{"shared"}}}}}
	before := queryCounts(t, r)
	p, err := r.PreviewExecutionScope(ctx, request)
	if err != nil || len(p.ClaimCandidates) != 0 {
		t.Fatal(p, err)
	}
	if !runtimeExecutionLive(&r.store.runtime, ExecutionClaim{Project: claim.Request.Project, RunID: claim.Request.RunID}) {
		t.Fatal("observed executor lost live occupancy")
	}
	if !hasReason(p.Units[0].Reasons, "resource_wait") {
		t.Fatal(p.Units)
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
	request := ScopePreviewRequest{Project: b.Project, Selection: scopeUntil(DecisionSnapshot{Bundle: b}, "d")}
	if _, err := r.ApproveExecutionScope(context.Background(), scopeApprovalDraft(t, r, request, "selected-scope")); err != nil {
		t.Fatal(err)
	}
	if _, err := r.store.db.Exec("DELETE FROM flow_work_progress WHERE project=? AND workflow_id IN (SELECT workflow_id FROM flow_tasks WHERE id=?)", b.Project, other.Tasks[0].ID); err != nil {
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
	q := RuntimeQuery{Snapshot: s, Units: map[WorkID]WorkRuntimeEvidence{}}
	snapshot := scopePreviewSnapshot{Goals: []RuntimeQuery{q}, Observation: DecisionObservation{}}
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
		{"completion", func(s *scopePreviewSnapshot) { s.Goals[0].Snapshot.Units["a"] = succeeded() }},
		{"failed", func(s *scopePreviewSnapshot) { s.Goals[0].Snapshot.Units["a"] = WorkSnapshot{State: WorkFailed} }},
		{"park_reason", func(s *scopePreviewSnapshot) {
			s.Goals[0].Units["a"] = WorkRuntimeEvidence{Reasons: []DecisionReason{{Code: "unknown_effect"}}}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			next := scopePreviewSnapshot{Goals: []RuntimeQuery{{Snapshot: scopeFixture(), Units: map[WorkID]WorkRuntimeEvidence{}}}, Observation: snapshot.Observation}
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
	ctx := context.Background()
	now := time.Now()
	r.store.runtime.policy.Now = func() time.Time { return now }
	if _, err := r.store.db.Exec("UPDATE flow_work_progress SET retry_delay_ns=? WHERE project=? AND id='a'", int64(time.Minute), b.Project); err != nil {
		t.Fatal(err)
	}
	request := ScopePreviewRequest{Project: b.Project, Selection: scopeUntil(DecisionSnapshot{Bundle: b}, "d")}
	waiting, err := r.PreviewExecutionScope(ctx, request)
	if err != nil || len(waiting.ClaimCandidates) != 0 || !hasReason(waiting.Units[0].Reasons, "retry_wait") {
		t.Fatal(waiting, err)
	}
	now = now.Add(2 * time.Minute)
	ready, err := r.PreviewExecutionScope(ctx, request)
	if err != nil || len(ready.ClaimCandidates) != 1 || ready.CandidateDigest != waiting.CandidateDigest {
		t.Fatal(ready, err)
	}
}
