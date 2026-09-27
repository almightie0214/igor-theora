package studio

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
)

func TestSelectionLoweredCapRejectsConcurrentAdmissions(t *testing.T) {
	ctx := context.Background()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "selection.sqlite"))
	c, port := selectionFixture(t, s, true)
	// Model Flow's immutable capacity and atomic holds. Existing reservation replay
	// must survive the registry update, but new requests must not reach Reserve.
	var mu sync.Mutex
	used := uint64(0)
	receipts := map[string]ReservationResult{}
	port.Availability = func(context.Context, SelectionRoute) (SelectionCapacity, error) {
		mu.Lock()
		defer mu.Unlock()
		return SelectionCapacity{Available: used < 2, Used: used, Capacity: 2}, nil
	}
	port.Reserve = func(_ context.Context, b CallBinding, claim CallExecutionClaim) (ReservationResult, error) {
		mu.Lock()
		defer mu.Unlock()
		if old, ok := receipts[b.CommandID]; ok {
			return old, nil
		}
		result := ReservationResult{Binding: b, Reason: "capacity_wait"}
		if used < 2 {
			used++
			result.ReservationID = b.CommandID
			result.Reason = ""
		}
		receipts[b.CommandID] = result
		return result, nil
	}
	first, result, err := s.SelectCall(ctx, c, port)
	if err != nil || result.ReservationID == "" {
		t.Fatalf("initial hold: %+v %v", result, err)
	}
	a, err := s.Account(ctx, "account-a")
	if err != nil {
		t.Fatal(err)
	}
	a.Spec.Concurrency = 1
	if _, err = s.ConfigureOAuthOperations(ctx, OperatorAccountCommand{Command: "lower-cap", ID: a.ID, ExpectedRevision: a.Revision}, 1, a.Spec.Priority); err != nil {
		t.Fatal(err)
	}
	assertConcurrentCapRejections(t, s, c, port)
	replay, replayResult, err := s.SelectCall(ctx, c, port)
	if err != nil || replay.ID != first.ID || replayResult != result {
		t.Fatalf("existing binding changed: %+v %v", replayResult, err)
	}
	if used != 1 || len(receipts) != 1 {
		t.Fatalf("new reservation after cap decrease: holds=%d commands=%d", used, len(receipts))
	}
}

func assertConcurrentCapRejections(t *testing.T, s *Store, c SelectionCommand, port ReservationPort) {
	t.Helper()
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			next := c
			next.Invocation = fmt.Sprintf("next-invocation-%d", i)
			next.Dispatch = fmt.Sprintf("next-dispatch-%d", i)
			_, _, errs[i] = s.SelectCall(context.Background(), next, port)
		}(i)
	}
	wg.Wait()
	for _, err := range errs {
		if !errors.Is(err, ErrAccountUnavailable) {
			t.Errorf("cap mismatch must fail closed: %v", err)
		}
	}
}
