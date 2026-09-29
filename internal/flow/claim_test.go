package flow

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestAtomicClaim(t *testing.T) {
	ctx := context.Background()
	r, err := Open(ctx, fileDatabase(t, storePath(t)))
	if err != nil {
		t.Fatal(err)
	}
	b := validBundle()
	if _, err = r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	if err = r.Initialize(ctx, RuntimePolicy{LeaseDuration: 30 * time.Second}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, b.Project)
	var wg sync.WaitGroup
	results := make(chan ClaimReceipt, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			receipt, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: fmt.Sprint("claim", i)})
			if err != nil {
				t.Error(err)
				return
			}
			results <- receipt
		}(i)
	}
	wg.Wait()
	close(results)
	winners := 0
	for receipt := range results {
		if receipt.Request != nil {
			winners++
		}
	}
	if winners != 1 {
		t.Fatalf("winners=%d", winners)
	}
	for _, table := range []string{"flow_executions", "flow_claims"} {
		var count int
		if err := r.store.db.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil || count != 1 {
			t.Fatalf("%s=%d: %v", table, count, err)
		}
	}
	b.Graph.Revision = 2
	b.Tasks[0].Workflow.WorkflowRun = "exec-replacement"
	if _, err = r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "replace", ExpectedCurrentRevision: 1, Bundle: b}); !errors.Is(err, ErrRevisionLocked) {
		t.Fatalf("revision lock: %v", err)
	}
}
