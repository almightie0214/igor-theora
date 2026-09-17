package flow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func selectResourceReady(ready []NodeDecision, scopes map[NodeID]ExecutionResources, held []ExecutionResources) (NodeDecision, bool, error) {
	for _, node := range ready {
		if _, ok := scopes[node.Node]; scopes != nil && !ok {
			return NodeDecision{}, false, invalid(InvalidScope, "resources", "missing ready Node scope")
		}
	}
	for _, node := range ready {
		available := true
		for _, scope := range held {
			if resourceScopesConflict(scopes[node.Node], scope) {
				available = false
				break
			}
		}
		if available {
			return node, true, nil
		}
	}
	return NodeDecision{}, false, nil
}

func resourceRuntime(t *testing.T) (Root, GoalBundle) {
	t.Helper()
	ctx := context.Background()
	r, err := Open(ctx, fileDatabase(t, storePath(t)))
	if err != nil {
		t.Fatal(err)
	}
	b := validBundle()
	g := &b.Tasks[0].Graph
	g.Edges = nil
	g.Nodes[1].Inputs = nil
	g.CompletionNodes = []NodeID{"n-a"}
	second := b.Tasks[0]
	second.ID, second.Key = "task-b", "z"
	second.Graph.Revision.ID = "exec-b"
	second.Graph.Nodes = append([]Node(nil), g.Nodes[1])
	second.Graph.CompletionNodes = []NodeID{"n-b"}
	g.Nodes = g.Nodes[:1]
	b.Tasks = append(b.Tasks, second)
	if _, err = r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	if err = r.Initialize(ctx, RuntimePolicy{Capacity: 3, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, b.Project)
	return r, b
}

func sharedResourceCommand(b GoalBundle, id string) ClaimCommand {
	scope := ExecutionResources{EffectKeys: []string{"database:shared", "ref:repository:refs/heads/main"}}
	return ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: id, Resources: map[NodeID]ExecutionResources{"n-a": scope, "n-b": scope}}
}

func TestResourceSettlementAndReopen(t *testing.T) {
	for _, mode := range []string{"settled", "unknown", "restart"} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			r, b := resourceRuntime(t)
			c := sharedResourceCommand(b, "claim")
			first, err := r.Claim(ctx, c)
			if err != nil || first.Request == nil {
				t.Fatalf("claim %+v %v", first, err)
			}
			q := *first.Request
			if mode != "restart" {
				result := successResult(q)
				result.EffectState = mode
				if _, err = r.Settle(ctx, result); err != nil {
					t.Fatal(err)
				}
				if _, err = r.Settle(ctx, result); err != nil {
					t.Fatal(err)
				}
			}
			reopened, err := Open(ctx, r.store.db)
			if err != nil {
				t.Fatal(err)
			}
			if err = reopened.Initialize(ctx, RuntimePolicy{Capacity: 3, LeaseDuration: time.Minute}); err != nil {
				t.Fatal(err)
			}
			assertResourceReplay(t, reopened, c, first)
			assertNoResourceEdges(t, reopened)
			c.CommandID = "next"
			next, err := reopened.Claim(ctx, c)
			if err != nil {
				t.Fatal(err)
			}
			assertResourceAdmissionAfterReopen(t, mode, q, next)
			if err = reopened.ValidateExecutionResources(ctx, q, q.Resources); !errors.Is(err, ErrStaleRun) {
				t.Fatalf("stale lease %v", err)
			}

		})
	}
}

func assertResourceReplay(t *testing.T, r Root, c ClaimCommand, first ClaimReceipt) {
	t.Helper()
	replay, err := r.Claim(context.Background(), c)
	if err != nil || !replay.Replayed || !reflect.DeepEqual(first.Request, replay.Request) {
		t.Fatalf("replay %+v %v", replay, err)
	}
}

func assertNoResourceEdges(t *testing.T, r Root) {
	t.Helper()
	var definition []byte
	if err := r.store.db.QueryRow("SELECT definition FROM flow_graphs WHERE kind='task'").Scan(&definition); err != nil {
		t.Fatal(err)
	}
	var stored GoalBundle
	if err := json.Unmarshal(definition, &stored); err != nil {
		t.Fatal(err)
	}
	if len(stored.Edges) != 0 || len(stored.Tasks[0].Graph.Edges) != 0 {
		t.Fatal("resource wait persisted dependency")
	}
}

func TestResourceClaimsAtomicAndGlobal(t *testing.T) {
	ctx := context.Background()
	r, b := resourceRuntime(t)
	other := b
	other.Project = "other-project"
	if _, err := r.Publish(ctx, PublishCommand{Project: other.Project, CommandID: "publish", Bundle: other}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, other.Project)
	var wg sync.WaitGroup
	receipts := make(chan ClaimReceipt, 2)
	errs := make(chan error, 2)
	for i, bundle := range []GoalBundle{b, other} {
		wg.Add(1)
		go func(i int, bundle GoalBundle) {
			defer wg.Done()
			receipt, err := r.Claim(ctx, sharedResourceCommand(bundle, fmt.Sprint("race-", i)))
			receipts <- receipt
			errs <- err
		}(i, bundle)
	}
	wg.Wait()
	close(receipts)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	claimed, waiting := 0, 0
	for receipt := range receipts {
		if receipt.Request != nil {
			claimed++
		} else if receipt.Reason == "resource_wait" {
			waiting++
		}
	}
	if claimed != 1 || waiting != 1 {
		t.Fatalf("claimed=%d waiting=%d", claimed, waiting)
	}
}

func TestQuarantinedResourcesDoNotConsumeExecutionCapacity(t *testing.T) {
	for _, tc := range []struct {
		name       string
		secondPath func(string, string) string
		wantReason string
	}{
		{name: "independent", secondPath: func(_ string, b string) string { return b }},
		{name: "conflicting", secondPath: func(a, _ string) string { return a }, wantReason: "resource_wait"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			r, b := resourceRuntime(t)
			r.store.runtime.policy.Capacity = 1
			a, other := t.TempDir(), t.TempDir()
			c := ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "first", Resources: map[NodeID]ExecutionResources{
				"n-a": {WritePaths: []string{a}},
				"n-b": {WritePaths: []string{tc.secondPath(a, other)}},
			}}
			first, err := r.Claim(ctx, c)
			if err != nil || first.Request == nil {
				t.Fatal(first, err)
			}
			result := successResult(*first.Request)
			result.Class, result.EffectState = "effect_unknown", "unknown"
			if _, err = r.Settle(ctx, result); err != nil {
				t.Fatal(err)
			}
			c.CommandID = "second"
			second, err := r.Claim(ctx, c)
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantReason == "" && second.Request == nil {
				t.Fatalf("independent work did not reuse capacity: %+v", second)
			}
			if tc.wantReason != "" && (second.Request != nil || second.Reason != tc.wantReason) {
				t.Fatalf("quarantined resource protection lost: %+v", second)
			}
		})
	}
}

func TestStaleEpochOperationKeepsResourcesWithoutCapacity(t *testing.T) {
	ctx := context.Background()
	reopened, c, first := staleEpochOperationFixture(t)
	assertRetainedOperationProjection(t, reopened, *first.Request)
	c.CommandID = "second"
	second, err := reopened.Claim(ctx, c)
	if err != nil || second.Request == nil || second.Request.RunID == first.Request.RunID || second.Request.Node != "n-b" {
		t.Fatal("stale executor consumed capacity or operation lost scope", second, err)
	}
	var state string
	if err = reopened.store.db.QueryRow(`SELECT state FROM flow_execution_operations WHERE project=? AND run_id=? AND operation_id='process-a'`, first.Request.Project, first.Request.RunID).Scan(&state); err != nil || state != "active" {
		t.Fatal("original operation was not preserved", state, err)
	}
}

func staleEpochOperationFixture(t *testing.T) (Root, ClaimCommand, ClaimReceipt) {
	t.Helper()
	ctx := context.Background()
	r, b := resourceRuntime(t)
	r.store.runtime.policy.Capacity = 1
	c := ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "first", Resources: map[NodeID]ExecutionResources{
		"n-a": {WritePaths: []string{t.TempDir()}, OperationKeys: []string{"repo-a"}},
		"n-b": {WritePaths: []string{t.TempDir()}, OperationKeys: []string{"repo-b"}},
	}}
	first, err := r.Claim(ctx, c)
	if err != nil || first.Request == nil {
		t.Fatal(first, err)
	}
	if ok, reserveErr := r.ReserveExecutionOperation(ctx, *first.Request, "process-a", "repo-a"); !ok || reserveErr != nil {
		t.Fatal(ok, reserveErr)
	}
	reopened, err := Open(ctx, r.store.db)
	if err != nil {
		t.Fatal(err)
	}
	if err = reopened.Initialize(ctx, RuntimePolicy{Capacity: 1, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	return reopened, c, first
}

func assertRetainedOperationProjection(t *testing.T, r Root, q ExecutionRequest) {
	t.Helper()
	projection, err := r.QueryExecution(context.Background(), q.Project, q.Goal, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, run := range projection.Runs {
		if run.Run == q.RunID && (len(run.Operations) != 1 || run.Operations[0].OwnerState != "retained") {
			t.Fatal("stale operation reported current authority", run.Operations)
		}
	}
}

func TestResourceClaimRollback(t *testing.T) {
	ctx := context.Background()
	r, b := resourceRuntime(t)
	if _, err := r.store.db.Exec("CREATE TRIGGER reject_resource_claim BEFORE INSERT ON flow_receipts WHEN NEW.command_id='claim' BEGIN SELECT RAISE(ABORT,'injected'); END"); err != nil {
		t.Fatal(err)
	}
	c := sharedResourceCommand(b, "claim")
	if _, err := r.Claim(ctx, c); err == nil {
		t.Fatal("expected rollback")
	}
	for _, table := range []string{"flow_runs", "flow_slots", "flow_execution_resources"} {
		var count int
		if err := r.store.db.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil || count != 0 {
			t.Fatalf("partial %s %d %v", table, count, err)
		}
	}
	if _, err := r.store.db.Exec("DROP TRIGGER reject_resource_claim"); err != nil {
		t.Fatal(err)
	}
	first, err := r.Claim(ctx, c)
	if err != nil || first.Request == nil {
		t.Fatalf("retry %+v %v", first, err)
	}
	c.Resources["n-a"] = ExecutionResources{EffectKeys: []string{"different"}}
	if _, err = r.Claim(ctx, c); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("mutated command %v", err)
	}
}

func TestResourceAuthorityAndExpiry(t *testing.T) {
	ctx := context.Background()
	r, b := resourceRuntime(t)
	root := t.TempDir()
	c := sharedResourceCommand(b, "claim")
	c.Resources["n-a"] = ExecutionResources{WritePaths: []string{root}}
	receipt, err := r.Claim(ctx, c)
	if err != nil || receipt.Request == nil {
		t.Fatalf("claim %+v %v", receipt, err)
	}
	q := *receipt.Request
	wanted := ExecutionResources{WritePaths: []string{filepath.Join(root, "new", "file.go")}}
	if err = r.ValidateExecutionResources(ctx, q, wanted); err != nil {
		t.Fatal(err)
	}
	for _, scope := range []ExecutionResources{{WritePaths: []string{t.TempDir()}}, {EffectKeys: []string{"undeclared"}}} {
		if err = r.ValidateExecutionResources(ctx, q, scope); err == nil {
			t.Fatal("unclaimed resource accepted")
		}
	}
	forged := q
	forged.Resources = wanted
	if err = r.ValidateExecutionResources(ctx, forged, wanted); !errors.Is(err, ErrStaleRun) {
		t.Fatalf("forged resources %v", err)
	}
	r.store.runtime.deadlines[q.RunID] = time.Now().Add(-time.Second)
	if err = r.ValidateExecutionResources(ctx, q, wanted); !errors.Is(err, ErrStaleRun) {
		t.Fatalf("expired lease %v", err)
	}
}

func TestExplicitEmptyResourceMapCannotReplayUnscopedClaim(t *testing.T) {
	r, b := resourceRuntime(t)
	c := ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "claim"}
	first, err := r.Claim(context.Background(), c)
	if err != nil || first.Request == nil {
		t.Fatalf("claim %+v %v", first, err)
	}
	c.Resources = map[NodeID]ExecutionResources{}
	if _, err = r.Claim(context.Background(), c); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("empty map changed command contract: %v", err)
	}
	c.CommandID = "explicit-empty"
	if _, err = r.Claim(context.Background(), c); err == nil {
		t.Fatal("empty explicit map admitted ready Node")
	}
}

func TestResourceWaitReceiptAndIndependentCandidate(t *testing.T) {
	ctx := context.Background()
	r, b := resourceRuntime(t)
	c := sharedResourceCommand(b, "first")
	first, err := r.Claim(ctx, c)
	if err != nil || first.Request == nil {
		t.Fatalf("first %+v %v", first, err)
	}
	c.CommandID = "wait"
	wait, err := r.Claim(ctx, c)
	if err != nil || wait.Request != nil || wait.Reason != "resource_wait" {
		t.Fatalf("wait %+v %v", wait, err)
	}
	if _, err = r.Settle(ctx, successResult(*first.Request)); err != nil {
		t.Fatal(err)
	}
	replay, err := r.Claim(ctx, c)
	if err != nil || !replay.Replayed || replay.Request != nil || replay.Reason != "resource_wait" {
		t.Fatalf("replayed wait %+v %v", replay, err)
	}
	c.CommandID = "new-admission"
	next, err := r.Claim(ctx, c)
	if err != nil || next.Request == nil {
		t.Fatalf("new admission %+v %v", next, err)
	}
}

func TestResourceSelectionSkipsBlockedCandidate(t *testing.T) {
	ready := []NodeDecision{{Node: "a"}, {Node: "b"}}
	shared := ExecutionResources{EffectKeys: []string{"db"}}
	scopes := map[NodeID]ExecutionResources{"a": shared, "b": {EffectKeys: []string{"independent"}}}
	next, ok, err := selectResourceReady(ready, scopes, []ExecutionResources{shared})
	if err != nil || !ok || next.Node != "b" {
		t.Fatalf("head-of-line block %+v %v %v", next, ok, err)
	}
	delete(scopes, "b")
	if _, _, err = selectResourceReady(ready, scopes, nil); err == nil {
		t.Fatal("missing scope accepted")
	}
}

func TestPhysicalResourceAliases(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(root, "real")
	if err := os.Mkdir(real, 0700); err != nil {
		t.Fatal(err)
	}
	canonical, err := physicalWritePath(filepath.Join(real, "new", "file.go"))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		alias, err := physicalWritePath(strings.ToUpper(filepath.Join(real, "new", "file.go")))
		if err != nil || alias != canonical {
			t.Fatalf("case alias %q %q %v", alias, canonical, err)
		}
	}
	for _, path := range []string{"relative/file", "\x00"} {
		if _, err := physicalWritePath(path); err == nil {
			t.Fatalf("invalid path accepted %q", path)
		}
	}
	link := filepath.Join(root, "alias")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	alias, err := physicalWritePath(filepath.Join(link, "new", "file.go"))
	if err != nil || alias != canonical {
		t.Fatalf("symlink alias %q %q %v", alias, canonical, err)
	}
}

func TestExecutionResourceClaims(t *testing.T) {
	for _, shared := range []bool{false, true} {
		t.Run(map[bool]string{false: "isolated-worktrees", true: "shared-workspace"}[shared], func(t *testing.T) {
			r, b := resourceRuntime(t)
			root := t.TempDir()
			a := ExecutionResources{WritePaths: []string{filepath.Join(root, "a", "src")}}
			other := filepath.Join(root, "b", "src")
			if shared {
				other = filepath.Join(root, "a")
			}
			scopes := map[NodeID]ExecutionResources{"n-a": a, "n-b": {WritePaths: []string{other}}}
			c := ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "a", Resources: scopes}
			first, err := r.Claim(context.Background(), c)
			if err != nil || first.Request == nil {
				t.Fatalf("first %+v %v", first, err)
			}
			c.CommandID = "b"
			second, err := r.Claim(context.Background(), c)
			if err != nil {
				t.Fatal(err)
			}
			if shared {
				if second.Request != nil || second.Reason != "resource_wait" {
					t.Fatalf("overlapping physical paths claimed: %+v", second)
				}
			} else if second.Request == nil {
				t.Fatalf("independent worktree blocked: %+v", second)
			}
		})
	}
}

func assertResourceAdmissionAfterReopen(t *testing.T, mode string, q ExecutionRequest, next ClaimReceipt) {
	t.Helper()
	switch mode {
	case "settled":
		if next.Request == nil {
			t.Fatal("settled resource not released", next)
		}
	case "unknown":
		if next.Request != nil || next.Reason != "resource_wait" {
			t.Fatal("unknown effect lost", next)
		}
	default:
		assertResumedIdentity(t, q, next, nil)
	}
}
