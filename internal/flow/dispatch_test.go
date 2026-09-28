package flow

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestDispatchReadyOverlapsAndIsolatesCancellation(t *testing.T) {
	r, b := resourceRuntime(t)
	ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	entered := make(chan ExecutionRequest, 2)
	release := make(chan struct{})
	batch, err := r.DispatchReady(ctx, DispatchCommand{Claim: ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "parallel"}}, func(ctx context.Context, q ExecutionRequest) (SettleReceipt, error) {
		entered <- q
		select {
		case <-ctx.Done():
		case <-release:
		}
		c := successResult(q)
		c.CommandID, c.ResultID = "settle-"+q.RunID, "result-"+q.RunID
		if q.Node == "n-b" {
			c.Outcome, c.Outputs = "done", nil
		}
		if ctx.Err() != nil {
			c.Class, c.Outcome, c.Outputs = "parked", "", nil
			c.RemainingWork = "cancelled run"
		}
		return r.Settle(context.WithoutCancel(ctx), c)
	})
	if err != nil {
		t.Fatal(err)
	}
	defer batch.Cancel()
	if len(batch.Runs) != 2 || batch.Runs[0].Request.Node != "n-a" || batch.Runs[1].Request.Node != "n-b" {
		t.Fatalf("ready order: %+v", batch)
	}
	for range 2 {
		select {
		case <-entered:
		case <-ctx.Done():
			t.Fatal("execution intervals did not overlap")
		}
	}
	batch.Runs[0].Cancel()
	first := <-batch.Runs[0].Done
	if first.Err != nil || first.Receipt.RunID != batch.Runs[0].Request.RunID {
		t.Fatalf("first: %+v", first)
	}
	select {
	case <-batch.Runs[1].Done:
		t.Fatal("cancel closed sibling")
	default:
	}
	close(release)
	second := <-batch.Runs[1].Done
	if second.Err != nil || second.Receipt.RunID != batch.Runs[1].Request.RunID {
		t.Fatalf("second: %+v", second)
	}
	batch.Wait()
}

func TestDispatchReadyDrainsBeyondFormerRuntimeCapacity(t *testing.T) {
	r, b := resourceRuntime(t)
	batch, err := r.DispatchReady(context.Background(), DispatchCommand{
		Claim: ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "drain-ready"},
	}, func(_ context.Context, q ExecutionRequest) (SettleReceipt, error) {
		return SettleReceipt{RunID: q.RunID}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	batch.Wait()
	if len(batch.Runs) != 2 {
		t.Fatalf("ready frontier stopped at former capacity: %+v", batch)
	}
}

func TestExecutionStopObserverUnsubscribeKeepsNewerObserver(t *testing.T) {
	r, _ := resourceRuntime(t)
	first, second := 0, 0
	unsubscribeFirst := r.ObserveExecutionStops(func(ExecutionStopEvent) { first++ })
	unsubscribeSecond := r.ObserveExecutionStops(func(ExecutionStopEvent) { second++ })
	unsubscribeFirst()
	r.notifyExecutionStop(ExecutionStopEvent{})
	if first != 0 || second != 1 {
		t.Fatal("older unsubscribe removed the current observer", first, second)
	}
	unsubscribeSecond()
	r.notifyExecutionStop(ExecutionStopEvent{})
	if second != 1 {
		t.Fatal("unsubscribed observer received a stop", second)
	}
}

func TestDispatchReadyFailureDoesNotCancelSibling(t *testing.T) {
	r, b := resourceRuntime(t)
	failure := errors.New("executor failure")
	batch, err := r.DispatchReady(context.Background(), DispatchCommand{Claim: ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "wave"}}, func(ctx context.Context, q ExecutionRequest) (SettleReceipt, error) {
		if q.Node == "n-a" {
			return SettleReceipt{}, failure
		}
		c := successResult(q)
		c.CommandID, c.ResultID, c.Outcome, c.Outputs = "second-result", "second-result", "done", nil
		return r.Settle(ctx, c)
	})
	if err != nil {
		t.Fatal(err)
	}
	batch.Wait()
	if len(batch.Runs) != 2 {
		t.Fatalf("ready frontier: %d", len(batch.Runs))
	}
	if !errors.Is((<-batch.Runs[0].Done).Err, failure) {
		t.Fatal("lost executor failure")
	}
	if result := <-batch.Runs[1].Done; result.Err != nil || result.Receipt.RunID != batch.Runs[1].Request.RunID {
		t.Fatalf("sibling failure: %+v", result)
	}
}

func TestDispatchReadyPartialAdmissionStillDrains(t *testing.T) {
	r, b := resourceRuntime(t)
	if _, err := r.store.db.Exec(`CREATE TRIGGER reject_second_dispatch BEFORE INSERT ON flow_runs WHEN NEW.node_id='n-b' BEGIN SELECT RAISE(ABORT,'injected'); END`); err != nil {
		t.Fatal(err)
	}
	batch, err := r.DispatchReady(context.Background(), DispatchCommand{Claim: ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "partial"}}, func(ctx context.Context, q ExecutionRequest) (SettleReceipt, error) {
		return r.Settle(ctx, successResult(q))
	})
	if err == nil || len(batch.Runs) != 1 {
		t.Fatalf("partial admission: %+v %v", batch, err)
	}
	batch.Wait()
	if result := <-batch.Runs[0].Done; result.Err != nil || result.Receipt.RunID != batch.Runs[0].Request.RunID {
		t.Fatalf("orphaned claim: %+v", result)
	}
}

func TestDispatchReadyResourceReplayAndPolicy(t *testing.T) {
	r, b := resourceRuntime(t)
	c := DispatchCommand{Claim: sharedResourceCommand(b, "dispatch")}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	execute := func(ctx context.Context, q ExecutionRequest) (SettleReceipt, error) {
		<-ctx.Done()
		return SettleReceipt{RunID: q.RunID}, ctx.Err()
	}
	batch, err := r.DispatchReady(ctx, c, execute)
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Runs) != 1 || batch.Reason != "resource_wait" {
		t.Fatalf("resource admission: %+v", batch)
	}
	batch.Cancel()
	batch.Wait()
	replay, err := r.DispatchReady(ctx, c, execute)
	if err != nil || len(replay.Runs) != 0 || replay.Reason != "replayed" {
		t.Fatalf("replay dispatched: %+v %v", replay, err)
	}
	if _, err := r.DispatchReady(ctx, c, nil); err == nil {
		t.Fatal("nil executor")
	}
	cancel()
	c.Claim.CommandID = "cancelled"
	if _, err := r.DispatchReady(ctx, c, execute); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled admission: %v", err)
	}
}
