package store_test

import (
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/provider"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestOpenSchema(t *testing.T) {
	home := filepath.Join(testdir.New(t), "한글 #1%")
	var stores [2]*store.Store
	var wg sync.WaitGroup
	for i := range stores {
		wg.Go(func() {
			s, err := store.Open(home)
			if err != nil {
				t.Error(err)
				return
			}
			t.Cleanup(func() { s.Close() })
			stores[i] = s
		})
	}
	wg.Wait()
	if t.Failed() {
		return
	}
	if err := stores[0].Save("p", "a", codex.Quota{Plan: "shared"}, provider.State{}); err != nil {
		t.Fatal(err)
	}
	if q, _, ok := stores[1].Load("p", "a"); !ok || q.Plan != "shared" {
		t.Fatalf("second handle: %v, %v", q, ok)
	}
}

func TestAccountRoundTrip(t *testing.T) {
	home := testdir.New(t)
	db, err := store.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	until := time.Now().UTC().Add(time.Hour)
	q := codex.Quota{Plan: "plan", CreditState: "usable", Credits: "5", Windows: []codex.QuotaWindow{
		{Label: "1h", UsedPercent: 99.5, ResetsAt: until, Severity: "warning"},
	}}
	state := provider.State{Rejected: "denied", RejectedStatus: 401, RejectedRevision: "revision"}
	if err := db.Save("p", "a", q, state); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = store.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	got, s, ok := db.Load("p", "a")
	if !ok || !reflect.DeepEqual(got, q) || s != state {
		t.Fatalf("round trip: %+v, %+v, %v", got, s, ok)
	}
	if _, _, ok := db.Load("other", "a"); ok {
		t.Fatal("account found under another provider")
	}
	list, err := db.Accounts()
	want := []store.AccountSnapshot{{
		Provider: "p", Account: "a", Plan: "plan", Credits: "5", CreditState: "usable", State: state,
		Windows: []store.AccountWindow{{Label: "1h", RemainingPercent: new(0.5), ResetsAt: new(until.Format(time.RFC3339Nano)), Severity: "warning"}},
	}}
	if err != nil || !reflect.DeepEqual(list, want) {
		t.Fatalf("account report: %+v, %v", list, err)
	}
}
