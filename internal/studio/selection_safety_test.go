package studio

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
)

func TestSelectionRaceWaitRefreshAndUnknownBlocks(t *testing.T) {
	ctx := context.Background()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "selection.sqlite"))
	c, port := selectionFixture(t, s, false)
	reserve := port.Reserve
	port.Reserve = func(_ context.Context, b CallBinding, claim CallExecutionClaim) (ReservationResult, error) {
		return ReservationResult{Binding: b, Reason: "capacity_wait"}, nil
	}
	first, _, err := s.SelectCall(ctx, c, port)
	if err != nil {
		t.Fatal(err)
	}
	c.Attempt = 1
	port.Reserve = reserve
	next, _, err := s.SelectCall(ctx, c, port)
	if err != nil || next.Cursor != 2 || next.ID == first.ID {
		t.Fatalf("refresh: %+v %v", next, err)
	}
	c.Attempt = 2
	if _, _, err = s.SelectCall(ctx, c, port); !errors.Is(err, ErrConflict) {
		t.Fatalf("bound invocation replaced: %v", err)
	}
	c.Invocation = "unknown"
	c.Dispatch = "unknown"
	c.Attempt = 0
	port.Reserve = func(context.Context, CallBinding, CallExecutionClaim) (ReservationResult, error) {
		return ReservationResult{}, errors.New("unknown commit")
	}
	if _, _, err = s.SelectCall(ctx, c, port); err == nil {
		t.Fatal("expected unknown")
	}
	c.Attempt = 1
	if _, _, err = s.SelectCall(ctx, c, port); !errors.Is(err, ErrConflict) {
		t.Fatalf("unknown replaced: %v", err)
	}
}

func TestSelectionCapacityWaitUsesImmediateAlternative(t *testing.T) {
	ctx := context.Background()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "selection.sqlite"))
	c, port := selectionFixture(t, s, false)
	reservations := map[string]ReservationResult{}
	accounts := []string{}
	port.Reserve = func(_ context.Context, b CallBinding, _ CallExecutionClaim) (ReservationResult, error) {
		accounts = append(accounts, b.Route.Account)
		if old, ok := reservations[b.CommandID]; ok {
			return old, nil
		}
		result := ReservationResult{Binding: b, Reason: "capacity_wait"}
		if b.Route.Account == "account-b" {
			result.ReservationID, result.Reason = "reserved-b", ""
		}
		reservations[b.CommandID] = result
		return result, nil
	}

	selected, result, err := s.selectAvailableCall(ctx, c, port)
	if err != nil || result.ReservationID != "reserved-b" || selected.Binding.Route.Account != "account-b" {
		t.Fatalf("alternative: %+v %+v %v", selected, result, err)
	}
	if !reflect.DeepEqual(accounts, []string{"account-a", "account-b"}) {
		t.Fatal("selection did not exhaust each account once", accounts)
	}
	var attempts int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_selections WHERE invocation=?`, c.Invocation).Scan(&attempts); err != nil || attempts != 2 {
		t.Fatal("durable attempts", attempts, err)
	}
}

func TestSelectionConcurrentReplayAdvancesOnce(t *testing.T) {
	ctx := context.Background()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "selection.sqlite"))
	c, port := selectionFixture(t, s, false)
	port.Reserve = func(_ context.Context, b CallBinding, claim CallExecutionClaim) (ReservationResult, error) {
		return ReservationResult{Binding: b, ReservationID: "same"}, nil
	}
	var wg sync.WaitGroup
	results := make([]SelectionReceipt, 8)
	reservations := make([]ReservationResult, 8)
	errs := make([]error, 8)
	start := make(chan struct{})
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			results[i], reservations[i], errs[i] = s.SelectCall(ctx, c, port)
		}(i)
	}
	close(start)
	wg.Wait()
	for i, result := range results {
		if errs[i] != nil || result.Cursor != 1 || result.ID != results[0].ID {
			t.Fatalf("duplicate: %+v %v", result, errs[i])
		}
		if reservations[i].Binding != result.Binding || reservations[i].ReservationID != "same" {
			t.Fatalf("reservation identity: %+v", reservations[i])
		}
	}
	var count int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_selections`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("cursor writes: %d %v", count, err)
	}
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_selection_reservations`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("reservation writes: %d %v", count, err)
	}
}
