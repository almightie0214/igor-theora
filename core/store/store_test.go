package store_test

import (
	"database/sql"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/provider"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestOpenSchema(t *testing.T) {
	home := filepath.Join(t.TempDir(), "한글 #1%")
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
	db, err := sql.Open("sqlite", filepath.Join(home, "data", "theora.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var mode string
	if err := db.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("journal_mode = %q, %v", mode, err)
	}
	rows, err := db.Query("SELECT name FROM sqlite_master WHERE type='table' ORDER BY name")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, name)
	}
	want := []string{"acceptance", "accounts", "decisions", "events", "goals", "handoffs", "landings", "models", "pair_metrics", "pieces", "sessions", "usage", "verdicts", "wheels"}
	if err := rows.Err(); err != nil || !slices.Equal(tables, want) {
		t.Fatalf("tables = %v, %v", tables, err)
	}
}

func TestAccountRoundTrip(t *testing.T) {
	home := t.TempDir()
	db, err := store.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	until := time.Now().UTC().Add(time.Hour)
	q := codex.Quota{Plan: "plan", CreditState: "usable", Credits: "5", Windows: []codex.QuotaWindow{
		{Label: "1h", UsedPercent: 99.5, ResetsAt: until, Severity: "warning"},
	}}
	state := provider.State{Rejected: "denied", RejectedStatus: 401, RejectedRevision: "revision",
		Exhausted: "empty", ExhaustedStatus: 429, ExhaustedUntil: until, Unsupported: map[string]time.Time{"m": until}}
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
	if !ok || !reflect.DeepEqual(got, q) || !reflect.DeepEqual(s, state) {
		t.Fatalf("round trip: %+v, %+v, %v", got, s, ok)
	}
	if _, _, ok := db.Load("other", "a"); ok {
		t.Fatal("account found under another provider")
	}
}
