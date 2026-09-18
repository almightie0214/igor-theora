package flow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func TestOriginalAuthorCorrectionRetainsRecordedFixerRole(t *testing.T) {
	r, source := settlementFixture(t)
	ctx := context.Background()
	if _, err := r.AssignWorkAgent(ctx, source, WorkAgent{Agent: "isolated-writer", Role: "fixer"}); err != nil {
		t.Fatal(err)
	}
	a, err := NewConflictFixAssignment(FixAssignmentConflict{Source: "conflict-source", Incident: "incident", Notification: "notification", AnalysisRun: "analysis", ProposalArtifact: "proposal", ProposalDigest: [32]byte{1}}, FixLineage{Project: string(source.Project), Goal: string(source.Goal), Task: string(source.Task), SourceRun: "analysis", PreviousRun: "studio-run", PreviousNodeRun: source.RunID, FinalizationNodeRun: "finalization", ImplementationDigest: [32]byte{2}}, 2, OriginalImplementerResume)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	m := ClaimMaterial{Work: WorkContract{Kind: "agent", Stage: DevelopmentFix, Role: "fixer", Output: "revised_artifact"}, Inputs: map[string]ClaimArtifact{"assignment": {Payload: raw}}}
	var work WorkContract
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		var err error
		work, err = resolveWorkContract(ctx, tx, source, m)
		return err
	})
	if err != nil || work.Agent != "isolated-writer" || work.Role != "fixer" || work.Output != "revised_artifact" {
		t.Fatal("original-author correction changed source Role", work, err)
	}
}

func TestReviewCorrectionRetainsRecordedFixerRole(t *testing.T) {
	r, source := settlementFixture(t)
	ctx := context.Background()
	if _, err := r.AssignWorkAgent(ctx, source, WorkAgent{Agent: "isolated-writer", Role: "fixer"}); err != nil {
		t.Fatal(err)
	}
	v := ReviewVerdict{Binding: reviewFixtureBinding(), Verdict: DevelopmentChangesRequested, Findings: []ReviewFinding{{ID: "f", Severity: "P2", Path: "x.go", StartLine: 1, EndLine: 1, Summary: "bug", Detail: "fix bug"}}}
	a, err := NewFixAssignment(v, FixLineage{Project: string(source.Project), Goal: string(source.Goal), Task: string(source.Task), SourceRun: "review", PreviousRun: "studio-fixer", PreviousNodeRun: source.RunID, FinalizationNodeRun: "finalization-run", ImplementationDigest: [32]byte{1}}, 2)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	m := ClaimMaterial{Work: WorkContract{Kind: "agent", Stage: DevelopmentFix, Role: "fixer", Output: "revised_artifact"}, Inputs: map[string]ClaimArtifact{"assignment": {Payload: raw}}}
	var work WorkContract
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		var err error
		work, err = resolveWorkContract(ctx, tx, source, m)
		return err
	})
	if err != nil || work.Agent != "isolated-writer" || work.Role != "fixer" || work.Output != "revised_artifact" {
		t.Fatal("Review correction changed original author", work, err)
	}
}

func TestWorkRequirementPreservesRawInputBinding(t *testing.T) {
	r, q := settlementFixture(t)
	ctx := context.Background()
	c := successResult(q)
	payload := []byte(" \n{\"canary\": \"<raw>& bytes\"}\r\n")
	c.Outputs[0].Payload, c.Outputs[0].Digest = payload, sha256.Sum256(payload)
	if _, err := r.Settle(ctx, c); err != nil {
		t.Fatal(err)
	}
	work, err := r.QueryAdmissionWork(ctx, q.Project)
	if err != nil || len(work) != 1 {
		t.Fatal(work, err)
	}
	input := work[0].Material.Inputs["in"]
	if string(input.Payload) != string(payload) || input.Digest != c.Outputs[0].Digest || input.Binding.ProducerRun != q.RunID {
		t.Fatal("raw material changed", input)
	}
	input.Payload[0] = '!'
	work, err = r.QueryAdmissionWork(ctx, q.Project)
	if err != nil || string(work[0].Material.Inputs["in"].Payload) != string(payload) {
		t.Fatal("input projection was not detached", err)
	}
}

func TestWorkRequirementPinsAssignmentAndContinuation(t *testing.T) {
	r, q := settlementFixture(t)
	ctx := context.Background()
	if _, err := r.AssignWorkAgent(ctx, q, WorkAgent{Agent: "original", Role: "implementer"}); err != nil {
		t.Fatal(err)
	}
	c := successResult(q)
	c.Class, c.Outputs = "parked", nil
	c.Checkpoint, c.RemainingWork = []byte("checkpoint"), "remaining"
	if _, err := r.Settle(ctx, c); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ResumeParked(ctx, ResumeParkedCommand{Project: q.Project, CommandID: "resume", ExpectedRun: q.RunID, BudgetReference: "continued-budget"}); err != nil {
		t.Fatal(err)
	}
	work, err := r.QueryAdmissionWork(ctx, q.Project)
	if err != nil || len(work) != 1 {
		t.Fatal(work, err)
	}
	w := work[0]
	if w.Assignment == nil || w.Assignment.SourceRun != q.RunID || w.Request.ContinuationRun != q.RunID {
		t.Fatal("lost owner lineage", w)
	}
	if string(w.Request.Checkpoint) != "checkpoint" || w.Request.RemainingWork != "remaining" || w.Request.BudgetReference != "continued-budget" {
		t.Fatal("lost continuation material", w.Request)
	}
}

func expectedAdmissionWork(work []WorkRequirement) map[GoalID]map[NodeID][32]byte {
	out := make(map[GoalID]map[NodeID][32]byte)
	for _, w := range work {
		if out[w.Request.Goal] == nil {
			out[w.Request.Goal] = make(map[NodeID][32]byte)
		}
		out[w.Request.Goal][w.Request.Node] = w.Digest
	}
	return out
}

func TestWorkRequirementRequiresInitializedRuntime(t *testing.T) {
	ctx := context.Background()
	r, err := Open(ctx, fileDatabase(t, storePath(t)))
	if err != nil {
		t.Fatal(err)
	}
	b := validBundle()
	if _, err = r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	if _, err = r.QueryAdmissionWork(ctx, b.Project); !errors.Is(err, ErrRuntimeUnavailable) {
		t.Fatal(err)
	}
	if _, err = r.PlanWorkSession(ctx, b.Project, b.ID, b.Tasks[0].Graph.Nodes[0].ID); !errors.Is(err, ErrRuntimeUnavailable) {
		t.Fatal(err)
	}
}

func TestWorkRequirementSharedDetachedProjection(t *testing.T) {
	ctx := context.Background()
	r, b := previewFixture(t)
	approveClaimFixture(t, r, b.Project)
	before := queryCounts(t, r)
	work, err := r.QueryAdmissionWork(ctx, b.Project)
	if err != nil || len(work) != 1 {
		t.Fatal(work, err)
	}
	w := work[0]
	if w.Request.RunID != "" || w.Request.ClaimToken != "" || w.Request.Epoch != 0 || w.Digest == [32]byte{} {
		t.Fatal("preclaim created execution authority", w)
	}
	plan, err := r.PlanWorkSession(ctx, b.Project, w.Request.Goal, w.Request.Node)
	if err != nil || !reflect.DeepEqual(plan.Request, w.Request) || !reflect.DeepEqual(plan.Material, w.Material) {
		t.Fatal("planning projections disagree", err)
	}
	if queryCounts(t, r) != before {
		t.Fatal("query changed owner state")
	}
	work[0].Material.Node.Outcomes[0] = "caller-mutation"
	again, err := r.QueryAdmissionWork(ctx, b.Project)
	if err != nil || again[0].Digest != w.Digest || again[0].Material.Node.Outcomes[0] == "caller-mutation" {
		t.Fatal("query leaked mutable storage", err)
	}
}

func TestWorkRequirementClaimAuthenticationAndReplay(t *testing.T) {
	ctx := context.Background()
	r, b := previewFixture(t)
	approveClaimFixture(t, r, b.Project)
	work, err := r.QueryAdmissionWork(ctx, b.Project)
	if err != nil {
		t.Fatal(err)
	}
	c := ProjectClaimCommand{Project: b.Project, CommandID: "prepared", ExpectedWork: expectedAdmissionWork(work)}
	claim, err := r.ClaimProject(ctx, c)
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	q := *claim.Request
	got, err := r.QueryWorkRequirement(ctx, q)
	if err != nil || !reflect.DeepEqual(got.Material, work[0].Material) {
		t.Fatal("claim changed work material", err)
	}
	if _, err = r.AssignWorkAgent(ctx, q, WorkAgent{Agent: "employee", Role: "implementer"}); err != nil {
		t.Fatal(err)
	}
	got, err = r.QueryWorkRequirement(ctx, q)
	want := &WorkAssignment{WorkAgent: WorkAgent{Agent: "employee", Role: "implementer"}, SourceRun: q.RunID}
	if err != nil || !reflect.DeepEqual(got.Assignment, want) {
		t.Fatal(got, err)
	}
	q.ClaimToken = "forged"
	if _, err = r.QueryWorkRequirement(ctx, q); !errors.Is(err, ErrStaleRun) {
		t.Fatal("unauthenticated work query", err)
	}
	replay, err := r.ClaimProject(ctx, c)
	if err != nil || !replay.Replayed {
		t.Fatal("exact replay rechecked preparation", replay, err)
	}
}

func TestWorkRequirementStaleOwnerObservations(t *testing.T) {
	for _, change := range []string{"scope", "control", "policy", "graph", "node-state"} {
		t.Run(change, func(t *testing.T) {
			ctx := context.Background()
			r, b := previewFixture(t)
			approveClaimFixture(t, r, b.Project)
			work, err := r.QueryAdmissionWork(ctx, b.Project)
			if err != nil {
				t.Fatal(err)
			}
			c := ProjectClaimCommand{Project: b.Project, CommandID: "stale", ExpectedWork: expectedAdmissionWork(work)}
			changeWorkObservation(t, r, b, change)
			before := queryCounts(t, r)
			if _, err = r.ClaimProject(ctx, c); !errors.Is(err, ErrWorkRequirementStale) {
				t.Fatal("changed work was admitted", err)
			}
			if queryCounts(t, r) != before {
				t.Fatal("stale preparation wrote state")
			}
		})
	}
}

func changeWorkObservation(t *testing.T, r Root, b GoalBundle, change string) {
	t.Helper()
	ctx := context.Background()
	caller := ExecutionPolicyCaller{Project: b.Project, Principal: "operator", Operator: true, AuthorityRevision: "test", CrewCeiling: ExecutionLimits{Concurrency: 2}, ProjectCeiling: ExecutionLimits{Concurrency: 2}}
	switch change {
	case "scope":
		approveUntil(t, r, b, "changed-scope", "a")
	case "control":
		scope, err := r.QueryExecutionScope(ctx, b.Project)
		if err != nil {
			t.Fatal(err)
		}
		_, err = r.SetExecutionPaused(ctx, caller, SetExecutionPausedCommand{Project: b.Project, CommandID: "pause", ExpectedScopeRevision: scope.Revision, Paused: true, Reason: "test"})
		if err != nil {
			t.Fatal(err)
		}
	case "policy":
		p, err := r.QueryExecutionPolicy(ctx, caller, b.Project, 0)
		if err != nil {
			t.Fatal(err)
		}
		caller.CrewCeiling, caller.ProjectCeiling = p.CrewCeiling, p.ProjectCeiling
		_, err = r.UpdateExecutionPolicy(ctx, caller, UpdateExecutionPolicyCommand{Project: b.Project, CommandID: "policy-change", ExpectedRevision: p.Revision, Limits: p.Limits, Reason: "new approval"})
		if err != nil {
			t.Fatal(err)
		}
	case "graph":
		old := b.Graph.Revision
		b.Graph.Revision++
		b.Description = "changed objective"
		for i := range b.Tasks {
			b.Tasks[i].Graph.Revision.Revision++
		}
		if _, err := r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "graph-change", ExpectedCurrentRevision: old, Bundle: b}); err != nil {
			t.Fatal(err)
		}
	case "node-state":
		// The expected digest is itself an exact observation, not a caller grant.
		_, err := r.store.db.ExecContext(ctx, `UPDATE flow_nodes SET state='parked' WHERE project=? AND id='a'`, b.Project)
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestPreparedWorkKeepsResourceWaitSeparate(t *testing.T) {
	ctx := context.Background()
	r, b, other := projectTwoGoals(t)
	work, err := r.QueryAdmissionWork(ctx, b.Project)
	if err != nil {
		t.Fatal(err)
	}
	wanted := expectedAdmissionWork(work)
	first, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "occupy", Resources: map[NodeID]ExecutionResources{"a": {EffectKeys: []string{"shared"}}}})
	if err != nil || first.Request == nil {
		t.Fatal(first, err)
	}
	delete(wanted, b.ID)
	c := ProjectClaimCommand{Project: b.Project, CommandID: "wait", ExpectedWork: wanted, Resources: map[GoalID]map[NodeID]ExecutionResources{other.ID: {"other-node": {EffectKeys: []string{"shared"}}}, b.ID: {}}}
	wait, err := r.ClaimProject(ctx, c)
	if err != nil || wait.Request != nil || wait.Reason != "resource_wait" {
		t.Fatal("resource occupancy became stale", wait, err)
	}
}
