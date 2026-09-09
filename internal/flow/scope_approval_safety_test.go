package flow

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestScopeApprovalShrinkReopenPreservesUnknownEffect(t *testing.T) {
	r, b := previewFixture(t)
	ctx := context.Background()
	if _, err := r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "other", Bundle: otherScopeGoal().Bundle}); err != nil {
		t.Fatal(err)
	}
	request := ScopePreviewRequest{Project: b.Project, Selection: ExecutionScopeSelection{Mode: ScopeProject}}
	if _, err := r.ApproveExecutionScope(ctx, scopeApprovalDraft(t, r, request, "all")); err != nil {
		t.Fatal(err)
	}
	approvePolicyFixture(t, r, b.Project)
	claim, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: "other-goal", CommandID: "claim", Resources: map[NodeID]ExecutionResources{"other-node": {EffectKeys: []string{"shared"}}}})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	expired := time.Now().Add(2 * time.Minute)
	r.store.runtime.policy.Now = func() time.Time { return expired }
	if err = r.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	request.Selection = scopeUntil(DecisionSnapshot{Bundle: b}, "d")
	c := scopeApprovalDraft(t, r, request, "shrink")
	before := queryCounts(t, r)
	receipt, err := r.ApproveExecutionScope(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	after := queryCounts(t, r)
	if after[2] != before[2] || after[3] != before[3] {
		t.Fatal(before, after)
	}
	assertScopeUnknownEffect(t, r, request, claim.Request.RunID)
	reopened := reopenScopeStore(t, r)
	active, err := reopened.QueryExecutionScope(ctx, b.Project)
	if err != nil || !reflect.DeepEqual(active, receipt) {
		t.Fatal(active, err)
	}
	assertScopeApprovalReplay(t, reopened, c, receipt)
	if err = reopened.Initialize(ctx, RuntimePolicy{Capacity: 2, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	assertScopeUnknownEffect(t, reopened, request, claim.Request.RunID)
	active, err = reopened.QueryExecutionScope(ctx, b.Project)
	if err != nil || !reflect.DeepEqual(active, receipt) {
		t.Fatal(active, err)
	}
}

func reopenScopeStore(t *testing.T, r Root) Root {
	t.Helper()
	var seq int
	var name, path string
	if err := r.store.db.QueryRow("PRAGMA database_list").Scan(&seq, &name, &path); err != nil {
		t.Fatal(err)
	}
	r.Shutdown()
	if err := r.store.db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(context.Background(), fileDatabase(t, path))
	if err != nil {
		t.Fatal(err)
	}
	return reopened
}

func assertScopeUnknownEffect(t *testing.T, r Root, request ScopePreviewRequest, run string) {
	t.Helper()
	p, err := r.PreviewExecutionScope(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.ExistingRuns) != 1 {
		t.Fatal(p.ExistingRuns)
	}
	existing := p.ExistingRuns[0]
	if existing.Run != run || existing.Included || existing.SlotState != "quarantined" {
		t.Fatal(existing)
	}
	var resources int
	if err = r.store.db.QueryRow("SELECT count(*) FROM flow_execution_resources WHERE run_id=?", run).Scan(&resources); err != nil || resources != 1 {
		t.Fatal(resources, err)
	}
}

func TestScopeApprovalShrinkPreservesRunningAndFrozenMembership(t *testing.T) {
	r, b := previewFixture(t)
	ctx := context.Background()
	other := otherScopeGoal().Bundle
	if _, err := r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "other", Bundle: other}); err != nil {
		t.Fatal(err)
	}
	request := ScopePreviewRequest{Project: b.Project, Selection: ExecutionScopeSelection{Mode: ScopeProject}}
	if _, err := r.ApproveExecutionScope(ctx, scopeApprovalDraft(t, r, request, "all")); err != nil {
		t.Fatal(err)
	}
	approvePolicyFixture(t, r, b.Project)
	claim, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: other.ID, CommandID: "claim"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	request.Selection = scopeUntil(DecisionSnapshot{Bundle: b}, "d")
	receipt, err := r.ApproveExecutionScope(ctx, scopeApprovalDraft(t, r, request, "shrink"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := r.PreviewExecutionScope(ctx, request)
	if err != nil || len(p.ExistingRuns) != 1 {
		t.Fatal(p, err)
	}
	run := p.ExistingRuns[0]
	if run.Run != claim.Request.RunID || run.Included || run.State != "running" || run.SlotState != "active" {
		t.Fatal(run)
	}
	// Reading a broader draft never changes the frozen active approval.
	request.Selection = ExecutionScopeSelection{Mode: ScopeProject}
	if _, err = r.PreviewExecutionScope(ctx, request); err != nil {
		t.Fatal(err)
	}
	active, err := r.QueryExecutionScope(ctx, b.Project)
	if err != nil || !reflect.DeepEqual(active, receipt) {
		t.Fatal(active, err)
	}
}

func TestScopeApprovalRejectsLossyEncoding(t *testing.T) {
	r, b := previewFixture(t)
	c := scopeApprovalDraft(t, r, ScopePreviewRequest{Project: b.Project, Selection: ExecutionScopeSelection{Mode: ScopeProject}}, "approve")
	bad := string([]byte{0xff})
	for _, change := range []func(*ApproveExecutionScopeCommand){
		func(c *ApproveExecutionScopeCommand) { c.Selection.Goals = []GoalID{GoalID(bad)} },
		func(c *ApproveExecutionScopeCommand) {
			c.Resources = map[GoalID]map[NodeID]ExecutionResources{GoalID(bad): {}}
		},
		func(c *ApproveExecutionScopeCommand) {
			c.Resources = map[GoalID]map[NodeID]ExecutionResources{b.ID: {NodeID(bad): {}}}
		},
		func(c *ApproveExecutionScopeCommand) {
			c.Resources = map[GoalID]map[NodeID]ExecutionResources{b.ID: {"a": {EffectKeys: []string{bad}}}}
		},
	} {
		invalid := c
		change(&invalid)
		if _, err := r.ApproveExecutionScope(context.Background(), invalid); err == nil {
			t.Fatal("accepted malformed UTF-8")
		}
	}
}

func TestScopeApprovalRollbackIsAtomic(t *testing.T) {
	r, b := previewFixture(t)
	ctx := context.Background()
	request := ScopePreviewRequest{Project: b.Project, Selection: ExecutionScopeSelection{Mode: ScopeProject}}
	c := scopeApprovalDraft(t, r, request, "approve")
	if _, err := r.store.db.Exec(`CREATE TRIGGER reject_scope BEFORE INSERT ON flow_execution_scopes BEGIN SELECT RAISE(ABORT,'injected'); END`); err != nil {
		t.Fatal(err)
	}
	before := queryCounts(t, r)
	if _, err := r.ApproveExecutionScope(ctx, c); err == nil {
		t.Fatal("injected write succeeded")
	}
	if after := queryCounts(t, r); after != before {
		t.Fatal(before, after)
	}
	active, err := r.QueryExecutionScope(ctx, b.Project)
	if err != nil || active.Revision != 0 {
		t.Fatal(active, err)
	}
	if _, err = r.store.db.Exec("DROP TRIGGER reject_scope"); err != nil {
		t.Fatal(err)
	}
	receipt, err := r.ApproveExecutionScope(ctx, c)
	if err != nil || receipt.Revision != 1 {
		t.Fatal(receipt, err)
	}
}

func TestScopeApprovalConcurrentCommandsFenceAndReplay(t *testing.T) {
	for _, same := range []bool{true, false} {
		t.Run(map[bool]string{true: "retransmit", false: "competing"}[same], func(t *testing.T) {
			r, b := previewFixture(t)
			ctx := context.Background()
			c := scopeApprovalDraft(t, r, ScopePreviewRequest{Project: b.Project, Selection: ExecutionScopeSelection{Mode: ScopeProject}}, "approve")
			other := c
			if !same {
				other.CommandID = "replace"
			}
			results := make(chan error, 2)
			start := make(chan struct{})
			for _, command := range []ApproveExecutionScopeCommand{c, other} {
				go func() { <-start; _, err := r.ApproveExecutionScope(ctx, command); results <- err }()
			}
			close(start)
			var accepted, stale int
			for range 2 {
				err := <-results
				switch {
				case err == nil:
					accepted++
				case errors.Is(err, ErrScopePreviewStale):
					stale++
				default:
					t.Fatal(err)
				}
			}
			if same && accepted != 2 || !same && (accepted != 1 || stale != 1) {
				t.Fatal(accepted, stale)
			}
			active, err := r.QueryExecutionScope(ctx, b.Project)
			if err != nil || active.Revision != 1 {
				t.Fatal(active, err)
			}
		})
	}
}

func TestScopeApprovalProjectNamespaceAndShutdown(t *testing.T) {
	r, b := previewFixture(t)
	ctx := context.Background()
	request := ScopePreviewRequest{Project: b.Project, Selection: ExecutionScopeSelection{Mode: ScopeProject}}
	c := scopeApprovalDraft(t, r, request, "shared-id")
	first, err := r.ApproveExecutionScope(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	other := b
	other.Project = "other-project"
	other = canonicalBundle(other)
	if _, err = r.Publish(ctx, PublishCommand{Project: other.Project, CommandID: "publish", Bundle: other}); err != nil {
		t.Fatal(err)
	}
	wrong := c
	wrong.Project = other.Project
	if _, err = r.ApproveExecutionScope(ctx, wrong); !errors.Is(err, ErrScopePreviewStale) {
		t.Fatal(err)
	}
	request.Project = other.Project
	second, err := r.ApproveExecutionScope(ctx, scopeApprovalDraft(t, r, request, c.CommandID))
	if err != nil || second.Revision != 1 {
		t.Fatal(second, err)
	}
	active, err := r.QueryExecutionScope(ctx, b.Project)
	if err != nil || !reflect.DeepEqual(active, first) {
		t.Fatal(active, err)
	}
	r.Shutdown()
	if _, err = r.ApproveExecutionScope(ctx, c); !errors.Is(err, ErrRuntimeUnavailable) {
		t.Fatal(err)
	}
}
